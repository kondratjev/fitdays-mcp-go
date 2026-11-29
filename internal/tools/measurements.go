package tools

import (
	"context"
	"sort"
	"time"

	"github.com/kondratjev/fitdays-mcp-go/internal/api"
	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type latestWeightInput struct {
	SUID           *int64 `json:"suid,omitempty" jsonschema:"Profile id; defaults to the active profile"`
	IncludeDeleted bool   `json:"include_deleted,omitempty" jsonschema:"Include tombstoned rows (default false)"`
	IncludeExtData *bool  `json:"include_ext_data,omitempty" jsonschema:"Include parsed extension data (default true)"`
}

type weightHistoryInput struct {
	SUID           *int64 `json:"suid,omitempty" jsonschema:"Profile id; defaults to the active profile"`
	Since          string `json:"since,omitempty" jsonschema:"Earliest measured time (RFC3339 or date)"`
	Until          string `json:"until,omitempty" jsonschema:"Latest measured time (RFC3339 or date)"`
	Limit          int    `json:"limit,omitempty" jsonschema:"Maximum rows, default 100, max 1000"`
	Offset         int    `json:"offset,omitempty" jsonschema:"Rows to skip after sorting newest first"`
	IncludeDeleted bool   `json:"include_deleted,omitempty" jsonschema:"Include tombstoned rows (default false)"`
	IncludeExtData *bool  `json:"include_ext_data,omitempty" jsonschema:"Include parsed extension data (default false)"`
}

type refreshSyncInput struct {
	Days int `json:"days,omitempty" jsonschema:"History window in days; defaults to the configured sync window"`
}

func registerMeasurementTools(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_latest_weight",
		Description: "Read-only. Call check_auth_status first. Return the newest measurement for the active profile, full metrics and extension data.",
		Annotations: readOnly(),
	}, bind(s, handleLatestWeight))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_weight_history",
		Description: "Read-only. Call check_auth_status first. Return measurements newest first, filtered by profile and time window.",
		Annotations: readOnly(),
	}, bind(s, handleWeightHistory))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "refresh_sync",
		Description: "Read-only upstream refresh; bypasses the five-minute cache. Returns per-collection counts and the cache timestamp.",
		Annotations: readOnly(),
	}, bind(s, handleRefreshSync))
}

func handleLatestWeight(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in latestWeightInput) (*mcp.CallToolResult, any, error) {
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	suid := resolveSUID(snapshot, in.SUID)
	latest := fitdays.Latest(filterSUID(snapshot.Measurements, suid), time.Time{}, time.Time{}, in.IncludeDeleted)
	if latest != nil {
		latest = withAnalysis(s, ctx, snapshot, latest)
	}
	if latest != nil && !includeExt(in.IncludeExtData, true) {
		copy := *latest
		copy.Ext = nil
		latest = &copy
	}
	return api.ToolResult(latest, false)
}

// withAnalysis returns a copy enriched from the 2.0 server analysis, which
// carries body composition that the weight row itself does not.
func withAnalysis(s *api.Server, ctx context.Context, snapshot *fitdays.Snapshot, m *fitdays.Measurement) *fitdays.Measurement {
	if snapshot.Account.Backend != "v2" || m == nil || m.DataID == "" {
		return m
	}
	data, err := s.Analysis(ctx, m.DataID)
	if err != nil {
		return m
	}
	copy := *m
	fitdays.ApplyAnalysis(&copy, data)
	return &copy
}

func handleWeightHistory(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in weightHistoryInput) (*mcp.CallToolResult, any, error) {
	since, until, err := parseWindow(in.Since, in.Until)
	if err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	suid := resolveSUID(snapshot, in.SUID)
	rows := fitdays.Filter(filterSUID(snapshot.Measurements, suid), since, until, in.IncludeDeleted)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].MeasuredAt.After(rows[j].MeasuredAt) })
	total := len(rows)
	rows = page(rows, in.Limit, in.Offset)
	if !includeExt(in.IncludeExtData, false) {
		for i := range rows {
			rows[i].Ext = nil
		}
	}
	return api.ToolResult(map[string]any{
		"suid":         suid,
		"measurements": rows,
		"count":        len(rows),
		"total":        total,
		"truncated":    truncated(snapshot, since),
	}, false)
}

func handleRefreshSync(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in refreshSyncInput) (*mcp.CallToolResult, any, error) {
	snapshot, err := s.Refresh(ctx, in.Days)
	if err != nil {
		return snapshotError(err)
	}
	counts := map[string]int{"weight": len(snapshot.Measurements)}
	for _, name := range []string{"height", "girth", "balance", "gravity", "heart_rate", "impedance", "jump_rope", "products"} {
		counts[name] = len(snapshot.Collections[name])
	}
	active := 0
	for _, m := range snapshot.Measurements {
		if !m.Deleted {
			active++
		}
	}
	return api.ToolResult(map[string]any{
		"synced_at": snapshot.FetchedAt,
		"days":      snapshot.SyncDays,
		"counts":    counts,
		"weights": map[string]int{
			"active": active, "deleted": len(snapshot.Measurements) - active, "total": len(snapshot.Measurements),
		},
	}, false)
}

func filterSUID(ms []fitdays.Measurement, suid int64) []fitdays.Measurement {
	out := make([]fitdays.Measurement, 0, len(ms))
	for _, m := range ms {
		if m.SUID == suid {
			out = append(out, m)
		}
	}
	return out
}

func resolveSUID(snapshot *fitdays.Snapshot, requested *int64) int64 {
	if requested != nil {
		return *requested
	}
	if snapshot.Account.ActiveSUID != 0 {
		return snapshot.Account.ActiveSUID
	}
	if len(snapshot.Users) > 0 {
		return snapshot.Users[0].SUID
	}
	return 0
}

func page[T any](rows []T, limit, offset int) []T {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= len(rows) {
		return []T{}
	}
	end := offset + limit
	if end > len(rows) {
		end = len(rows)
	}
	return rows[offset:end]
}

func parseWindow(since, until string) (time.Time, time.Time, error) {
	var from, to time.Time
	if since != "" {
		t, ok := fitdays.ParseTime(since)
		if !ok {
			return from, to, errInvalidTime("since")
		}
		from = t
	}
	if until != "" {
		t, ok := fitdays.ParseTime(until)
		if !ok {
			return from, to, errInvalidTime("until")
		}
		to = t
	}
	return from, to, nil
}

type invalidTimeError string

func (e invalidTimeError) Error() string { return "invalid " + string(e) }
func errInvalidTime(field string) error  { return invalidTimeError(field) }

func includeExt(v *bool, fallback bool) bool {
	if v == nil {
		return fallback
	}
	return *v
}

func truncated(snapshot *fitdays.Snapshot, since time.Time) bool {
	if since.IsZero() || snapshot.SyncDays <= 0 {
		return false
	}
	return since.Before(snapshot.FetchedAt.AddDate(0, 0, -snapshot.SyncDays))
}

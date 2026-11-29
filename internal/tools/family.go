package tools

import (
	"context"
	"sort"
	"time"

	"github.com/kondratjev/fitdays-mcp-go/internal/api"
	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type familyInput struct {
	Since string `json:"since,omitempty" jsonschema:"Window start (RFC3339 or date); defaults to the last 90 days"`
	Until string `json:"until,omitempty" jsonschema:"Window end (RFC3339 or date)"`
}

type familyProfile struct {
	SUID            int64      `json:"suid"`
	Nickname        string     `json:"nickname,omitempty"`
	Active          bool       `json:"active"`
	TargetWeightKg  float64    `json:"target_weight_kg,omitempty"`
	Measurements    int        `json:"measurements"`
	FirstWeightKg   *float64   `json:"first_weight_kg,omitempty"`
	LatestWeightKg  *float64   `json:"latest_weight_kg,omitempty"`
	ChangeKg        *float64   `json:"change_kg,omitempty"`
	RemainingKg     *float64   `json:"remaining_kg,omitempty"`
	Achieved        bool       `json:"achieved"`
	FirstMeasuredAt *time.Time `json:"first_measured_at,omitempty"`
	LastMeasuredAt  *time.Time `json:"last_measured_at,omitempty"`
}

func registerFamilyTools(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_family_overview",
		Description: "Read-only. Call check_auth_status first. One row per family profile with measurement count, first/latest weight, change and progress toward the target. Default window: last 90 days.",
		Annotations: readOnly(),
	}, bind(s, handleFamilyOverview))
}

func handleFamilyOverview(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in familyInput) (*mcp.CallToolResult, any, error) {
	since, until, err := parseWindow(in.Since, in.Until)
	if err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	if since.IsZero() {
		since = snapshot.FetchedAt.AddDate(0, 0, -90)
	}
	if until.IsZero() {
		until = snapshot.FetchedAt
	}
	active := resolveSUID(snapshot, nil)
	profiles := make([]familyProfile, 0, len(snapshot.Users))
	for _, user := range snapshot.Users {
		if user.Deleted {
			continue
		}
		rows := fitdays.Filter(filterSUID(snapshot.Measurements, user.SUID), since, until, false)
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].MeasuredAt.Before(rows[j].MeasuredAt) })
		item := familyProfile{
			SUID:           user.SUID,
			Nickname:       user.Nickname,
			Active:         user.SUID == active,
			TargetWeightKg: user.TargetWeight,
		}
		for _, m := range rows {
			if m.WeightKg <= 0 {
				continue
			}
			first, last := m.WeightKg, m.WeightKg
			item.Measurements++
			if item.FirstWeightKg == nil {
				item.FirstWeightKg = &first
				at := m.MeasuredAt.UTC()
				item.FirstMeasuredAt = &at
			}
			item.LatestWeightKg = &last
			at := m.MeasuredAt.UTC()
			item.LastMeasuredAt = &at
		}
		if item.FirstWeightKg != nil && item.LatestWeightKg != nil {
			change := *item.LatestWeightKg - *item.FirstWeightKg
			item.ChangeKg = &change
			if item.TargetWeightKg > 0 {
				remaining := *item.LatestWeightKg - item.TargetWeightKg
				item.RemainingKg = &remaining
				item.Achieved = remaining <= 0
			}
		}
		profiles = append(profiles, item)
	}
	sort.SliceStable(profiles, func(i, j int) bool { return profiles[i].SUID < profiles[j].SUID })
	return api.ToolResult(map[string]any{
		"since":     since.UTC(),
		"until":     until.UTC(),
		"profiles":  profiles,
		"count":     len(profiles),
		"truncated": truncated(snapshot, since),
	}, false)
}

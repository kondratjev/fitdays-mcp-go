package tools

import (
	"context"
	"sort"

	"github.com/kondratjev/fitdays-mcp-go/internal/api"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type waterInput struct {
	SUID   *int64 `json:"suid,omitempty" jsonschema:"Profile id; defaults to the active profile"`
	Since  string `json:"since,omitempty" jsonschema:"Earliest drink time (RFC3339 or date)"`
	Until  string `json:"until,omitempty" jsonschema:"Latest drink time (RFC3339 or date)"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Maximum rows, default 100, max 1000"`
	Offset int    `json:"offset,omitempty" jsonschema:"Rows to skip"`
}

func handleWaterHistory(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in waterInput) (*mcp.CallToolResult, any, error) {
	since, until, err := parseWindow(in.Since, in.Until)
	if err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	if snapshot.Account.Backend != "v2" {
		return api.ErrorResult("backend_unsupported", "water history requires the FitDays 2.0 backend", "Use setup_credentials with backend v2 after migrating in the app.")
	}
	suid := resolveSUID(snapshot, in.SUID)
	items := make([]map[string]any, 0)
	totalML := 0.0
	daily := map[string]float64{}
	for _, row := range snapshot.Collections["drink_water"] {
		if rowSUID, ok := rowProfile(row); ok && rowSUID != suid {
			continue
		}
		at, hasTime := rowTime(row)
		if hasTime {
			if !since.IsZero() && at.Before(since) {
				continue
			}
			if !until.IsZero() && at.After(until) {
				continue
			}
		}
		ml := waterML(row)
		item := map[string]any{
			"suid":     suid,
			"water_ml": ml,
		}
		if hasTime {
			item["measured_at"] = at.UTC()
			daily[at.UTC().Format("2006-01-02")] += ml
		}
		items = append(items, item)
		totalML += ml
	}
	goal := snapshot.Account.DailyWaterTarget
	days := make([]map[string]any, 0, len(daily))
	dates := make([]string, 0, len(daily))
	for date := range daily {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	for _, date := range dates {
		day := map[string]any{"date": date, "water_ml": round1(daily[date])}
		if goal > 0 {
			day["goal_ml"] = round1(goal)
			day["progress_pct"] = round1(daily[date] / goal * 100)
		}
		days = append(days, day)
	}
	total := len(items)
	items = page(items, in.Limit, in.Offset)
	result := map[string]any{
		"suid":      suid,
		"items":     items,
		"count":     len(items),
		"total":     total,
		"total_ml":  round1(totalML),
		"daily_ml":  daily,
		"days":      days,
		"truncated": truncated(snapshot, since),
	}
	if goal > 0 {
		result["daily_goal_ml"] = round1(goal)
	}
	return api.ToolResult(result, false)
}

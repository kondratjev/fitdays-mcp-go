package tools

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/kondratjev/fitdays-mcp-go/internal/api"
	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var analyticsMetricNames = []string{
	"weight_kg", "weight_lb", "bmi", "body_fat_pct", "body_fat_kg",
	"subcutaneous_fat_pct", "visceral_fat", "muscle_pct", "muscle_mass_kg",
	"skeletal_muscle_pct", "skeletal_muscle_kg", "bone_mass_kg", "body_water_pct",
	"body_water_kg", "protein_pct", "protein_kg", "lean_body_mass_kg", "bmr",
	"body_age", "body_score", "whr", "smi", "obesity_degree", "heart_rate", "impedance",
}

type trendInput struct {
	Metric         string `json:"metric" jsonschema:"Metric to trend (see tool description)"`
	SUID           *int64 `json:"suid,omitempty" jsonschema:"Profile id; defaults to the active profile"`
	Since          string `json:"since,omitempty" jsonschema:"Earliest measured time (RFC3339 or date)"`
	Until          string `json:"until,omitempty" jsonschema:"Latest measured time (RFC3339 or date)"`
	Bucket         string `json:"bucket,omitempty" jsonschema:"Bucket: day, week or month (default week)"`
	IncludeDeleted bool   `json:"include_deleted,omitempty" jsonschema:"Include tombstoned rows (default false)"`
}

type summaryInput struct {
	SUID           *int64 `json:"suid,omitempty" jsonschema:"Profile id; defaults to the active profile"`
	Since          string `json:"since,omitempty" jsonschema:"Window start (RFC3339 or date)"`
	Until          string `json:"until,omitempty" jsonschema:"Window end (RFC3339 or date)"`
	IncludeDeleted bool   `json:"include_deleted,omitempty" jsonschema:"Include tombstoned rows (default false)"`
}

type goalInput struct {
	SUID           *int64   `json:"suid,omitempty" jsonschema:"Profile id; defaults to the active profile"`
	Since          string   `json:"since,omitempty" jsonschema:"Window start (RFC3339 or date)"`
	Until          string   `json:"until,omitempty" jsonschema:"Window end (RFC3339 or date)"`
	TargetWeightKg *float64 `json:"target_weight_kg,omitempty" jsonschema:"Override the profile target weight in kg"`
}

type compareInput struct {
	SUID *int64 `json:"suid,omitempty" jsonschema:"Profile id; defaults to the active profile"`
	From string `json:"from" jsonschema:"Reference time (RFC3339 or date)"`
	To   string `json:"to" jsonschema:"Comparison time (RFC3339 or date)"`
}

type metricStat struct {
	Min   *float64 `json:"min"`
	Max   *float64 `json:"max"`
	Avg   *float64 `json:"avg"`
	Count int      `json:"count"`
}

func registerAnalyticsTools(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_trend",
		Description: "Read-only. Call check_auth_status first. Metric trend with day/week/month buckets, first/last/change/min/max/avg and slope per week. Metric: " + strings.Join(analyticsMetricNames, ", ") + ".",
		Annotations: readOnly(),
	}, bind(s, handleTrend))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_body_composition_summary",
		Description: "Read-only. Call check_auth_status first. Latest body composition, window statistics and deltas; legacy ext reference ranges when available.",
		Annotations: readOnly(),
	}, bind(s, handleSummary))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_goal_progress",
		Description: "Read-only. Call check_auth_status first. Progress from the first measurement in the window toward the profile or override target weight.",
		Annotations: readOnly(),
	}, bind(s, handleGoal))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "compare_measurements",
		Description: "Read-only. Call check_auth_status first. Last measurement at or before each time and per-metric delta.",
		Annotations: readOnly(),
	}, bind(s, handleCompare))
}

func handleTrend(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in trendInput) (*mcp.CallToolResult, any, error) {
	if !validMetric(in.Metric) {
		return api.ErrorResult("invalid_metric", "unknown metric "+in.Metric, "Use one of: "+strings.Join(analyticsMetricNames, ", ")+".")
	}
	bucket := in.Bucket
	if bucket == "" {
		bucket = "week"
	}
	if bucket != "day" && bucket != "week" && bucket != "month" {
		return api.ErrorResult("invalid_bucket", "unknown bucket "+bucket, "Use day, week or month.")
	}
	if _, _, err := parseWindow(in.Since, in.Until); err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	since, until, err := analyticsWindow(snapshot, in.Since, in.Until)
	if err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	suid := resolveSUID(snapshot, in.SUID)
	rows := filterSUID(snapshot.Measurements, suid)
	var trend fitdays.Trend
	if in.IncludeDeleted {
		trend = fitdays.BuildTrendIncludingDeleted(rows, in.Metric, since, until, bucket)
	} else {
		trend = fitdays.BuildTrend(rows, in.Metric, since, until, bucket)
	}
	return api.ToolResult(trendResponse{Trend: trend, Truncated: truncated(snapshot, since)}, false)
}

type trendResponse struct {
	fitdays.Trend
	Truncated bool `json:"truncated"`
}

func handleSummary(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in summaryInput) (*mcp.CallToolResult, any, error) {
	if _, _, err := parseWindow(in.Since, in.Until); err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	since, until, err := analyticsWindow(snapshot, in.Since, in.Until)
	if err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	suid := resolveSUID(snapshot, in.SUID)
	rows := fitdays.Filter(filterSUID(snapshot.Measurements, suid), since, until, in.IncludeDeleted)
	latest := fitdays.Latest(rows, time.Time{}, time.Time{}, true)
	if latest != nil {
		latest = withAnalysis(s, ctx, snapshot, latest)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].MeasuredAt.Before(rows[j].MeasuredAt) })

	summaryMetrics := []string{"weight_kg", "bmi", "body_fat_pct", "muscle_pct", "body_water_pct"}
	stats := map[string]metricStat{}
	deltas := map[string]*float64{}
	for _, name := range summaryMetrics {
		values := make([]float64, 0, len(rows))
		for _, m := range rows {
			if v, ok := m.Metric(name); ok {
				values = append(values, v)
			}
		}
		stat := metricStat{Count: len(values)}
		if len(values) > 0 {
			min, max := values[0], values[0]
			sum := 0.0
			for _, v := range values {
				min = math.Min(min, v)
				max = math.Max(max, v)
				sum += v
			}
			avg := sum / float64(len(values))
			stat.Min, stat.Max, stat.Avg = &min, &max, &avg
		}
		stats[name] = stat
		if latest != nil && len(rows) > 1 {
			if current, ok := latest.Metric(name); ok {
				if first, ok := rows[0].Metric(name); ok {
					delta := current - first
					deltas[name] = &delta
				}
			}
		}
	}

	result := map[string]any{"suid": suid, "latest": latest, "stats": stats, "deltas": deltas, "truncated": truncated(snapshot, since)}
	if reference := legacyReference(snapshot, latest); reference != nil {
		result["reference"] = reference
	}
	return api.ToolResult(result, false)
}

func handleGoal(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in goalInput) (*mcp.CallToolResult, any, error) {
	if _, _, err := parseWindow(in.Since, in.Until); err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	suid := resolveSUID(snapshot, in.SUID)
	target := 0.0
	if in.TargetWeightKg != nil {
		target = *in.TargetWeightKg
	} else {
		for _, user := range snapshot.Users {
			if user.SUID == suid {
				target = user.TargetWeight
				break
			}
		}
	}
	if target == 0 {
		return api.ErrorResult("missing_target", "no target weight for the profile", "Pass target_weight_kg or set a target in FitDays.")
	}
	since, until, err := analyticsWindow(snapshot, in.Since, in.Until)
	if err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	return api.ToolResult(goalResponse{
		GoalProgress: fitdays.BuildGoal(filterSUID(snapshot.Measurements, suid), target, since, until),
		Truncated:    truncated(snapshot, since),
	}, false)
}

type goalResponse struct {
	fitdays.GoalProgress
	Truncated bool `json:"truncated"`
}

func handleCompare(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in compareInput) (*mcp.CallToolResult, any, error) {
	if in.From == "" || in.To == "" {
		return api.ErrorResult("missing_time", "from and to are required", "Pass two RFC3339 timestamps or dates.")
	}
	from, ok := compareTime(in.From)
	if !ok {
		return api.ErrorResult("invalid_time", "invalid from", "Use RFC3339 or YYYY-MM-DD.")
	}
	to, ok := compareTime(in.To)
	if !ok {
		return api.ErrorResult("invalid_time", "invalid to", "Use RFC3339 or YYYY-MM-DD.")
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	suid := resolveSUID(snapshot, in.SUID)
	out, err := fitdays.Compare(filterSUID(snapshot.Measurements, suid), from, to)
	if err != nil {
		return api.ErrorResult("no_measurement", err.Error(), "Widen the times or sync more history.")
	}
	return api.ToolResult(out, false)
}

// compareTime treats a date-only reference as the end of that day so a
// measurement taken during the day is included.
func compareTime(value string) (time.Time, bool) {
	raw := strings.TrimSpace(value)
	at, ok := fitdays.ParseTime(raw)
	if !ok {
		return time.Time{}, false
	}
	if _, err := time.Parse("2006-01-02", raw); err == nil {
		at = at.Add(24*time.Hour - time.Nanosecond)
	}
	return at, true
}

func analyticsWindow(snapshot *fitdays.Snapshot, since, until string) (time.Time, time.Time, error) {
	from, to, err := parseWindow(since, until)
	if err != nil {
		return from, to, err
	}
	now := snapshot.FetchedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if to.IsZero() {
		to = now
	}
	if from.IsZero() {
		from = now.AddDate(0, 0, -90)
	}
	return from, to, nil
}

func validMetric(name string) bool {
	for _, metric := range analyticsMetricNames {
		if metric == name {
			return true
		}
	}
	return false
}

func legacyReference(snapshot *fitdays.Snapshot, latest *fitdays.Measurement) map[string]any {
	if snapshot.Account.Backend != "legacy" || latest == nil || latest.Ext == nil {
		return nil
	}
	min, hasMin := fitdays.Number(latest.Ext["weightMin"])
	max, hasMax := fitdays.Number(latest.Ext["weightMax"])
	standard, hasStandard := fitdays.Number(latest.Ext["weightStandard"])
	if !hasMin && !hasMax && !hasStandard {
		return nil
	}
	ref := map[string]any{}
	if hasMin {
		ref["min"] = min
	}
	if hasMax {
		ref["max"] = max
	}
	if hasStandard {
		ref["standard"] = standard
	}
	if weight := latest.WeightKg; weight > 0 {
		switch {
		case hasMin && weight < min:
			ref["status"] = "below"
		case hasMax && weight > max:
			ref["status"] = "above"
		default:
			ref["status"] = "within"
		}
	}
	return ref
}

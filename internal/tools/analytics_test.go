package tools

import (
	"context"
	"testing"
)

func TestTrendTool(t *testing.T) {
	cs, _, _ := measurementTools(t, analyticsPayload())
	out := callJSON(t, cs, "get_trend", map[string]any{
		"metric": "weight_kg", "since": "2025-01-01T00:00:00Z",
	})
	if out["metric"] != "weight_kg" {
		t.Fatalf("trend = %v", out)
	}
	points, _ := out["points"].([]any)
	if len(points) != 3 {
		t.Fatalf("points = %v", out)
	}
	if out["slope_per_week"] != float64(-1) {
		t.Fatalf("slope = %v", out["slope_per_week"])
	}
	if out["last"] != float64(78) {
		t.Fatalf("last = %v", out)
	}
	old := callJSON(t, cs, "get_trend", map[string]any{
		"metric": "weight_kg", "since": "2000-01-01T00:00:00Z",
	})
	if old["truncated"] != true {
		t.Fatalf("expected truncated trend, got %v", old)
	}
}

func TestTrendToolSinglePointNulls(t *testing.T) {
	cs, _, _ := measurementTools(t, analyticsPayload())
	out := callJSON(t, cs, "get_trend", map[string]any{
		"metric": "weight_kg", "since": "2025-08-31T00:00:00Z", "until": "2025-09-01T00:00:00Z",
	})
	if out["change"] != nil || out["slope_per_week"] != nil {
		t.Fatalf("single point should have null change/slope: %v", out)
	}
}

func TestTrendToolInvalidMetric(t *testing.T) {
	cs, _, _ := measurementTools(t, analyticsPayload())
	res, err := cs.CallTool(context.Background(), toolCall("get_trend", map[string]any{"metric": "bogus"}))
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Fatalf("expected error, got %s", contentText(res))
	}
}

func TestSummaryTool(t *testing.T) {
	cs, _, _ := measurementTools(t, analyticsPayload())
	out := callJSON(t, cs, "get_body_composition_summary", map[string]any{"since": "2025-01-01T00:00:00Z"})
	latest, _ := out["latest"].(map[string]any)
	if latest["weight_kg"] != float64(78) {
		t.Fatalf("latest = %v", out)
	}
	stats, _ := out["stats"].(map[string]any)
	weight, _ := stats["weight_kg"].(map[string]any)
	if weight["min"] != float64(78) || weight["max"] != float64(80) || weight["avg"] != float64(79) {
		t.Fatalf("stats = %v", stats)
	}
	deltas, _ := out["deltas"].(map[string]any)
	if deltas["weight_kg"] != float64(-2) {
		t.Fatalf("deltas = %v", deltas)
	}
	ref, _ := out["reference"].(map[string]any)
	if ref["status"] != "within" {
		t.Fatalf("reference = %v", ref)
	}
	old := callJSON(t, cs, "get_body_composition_summary", map[string]any{"since": "2000-01-01T00:00:00Z"})
	if old["truncated"] != true {
		t.Fatalf("expected truncated summary, got %v", old)
	}
}

func TestSummarySingleMeasurementNullDelta(t *testing.T) {
	payload := analyticsPayload()
	payload["weight_list"] = []any{
		map[string]any{"suid": 7, "uid": 1, "measured_time": 1756000000, "weight_g": 80000, "bmi": 25},
	}
	cs, _, _ := measurementTools(t, payload)
	out := callJSON(t, cs, "get_body_composition_summary", map[string]any{"since": "2025-01-01T00:00:00Z"})
	if delta, exists := out["deltas"].(map[string]any)["weight_kg"]; exists && delta != nil {
		t.Fatalf("expected null delta, got %v", out["deltas"])
	}
	until := callJSON(t, cs, "get_body_composition_summary", map[string]any{"until": "2025-09-07T00:00:00Z"})
	stats := until["stats"].(map[string]any)["weight_kg"].(map[string]any)
	if stats["count"] != float64(0) {
		t.Fatalf("default since should anchor to now, got %v", until)
	}
}

func TestGoalTool(t *testing.T) {
	cs, _, _ := measurementTools(t, analyticsPayload())
	out := callJSON(t, cs, "get_goal_progress", map[string]any{"since": "2025-01-01T00:00:00Z"})
	if out["target"] != float64(70) || out["percent"] != float64(20) || out["weekly_rate"] != float64(-1) {
		t.Fatalf("goal = %v", out)
	}
	override := callJSON(t, cs, "get_goal_progress", map[string]any{
		"since": "2025-01-01T00:00:00Z", "target_weight_kg": 75,
	})
	if override["target"] != float64(75) || override["percent"] != float64(40) {
		t.Fatalf("override = %v", override)
	}
	old := callJSON(t, cs, "get_goal_progress", map[string]any{"since": "2000-01-01T00:00:00Z"})
	if old["truncated"] != true {
		t.Fatalf("expected truncated goal, got %v", old)
	}
}

func TestCompareTool(t *testing.T) {
	cs, _, _ := measurementTools(t, analyticsPayload())
	out := callJSON(t, cs, "compare_measurements", map[string]any{
		"from": "2025-08-24T01:46:40Z", "to": "2025-09-07T01:46:40Z",
	})
	delta, _ := out["delta"].(map[string]any)
	if delta["weight_kg"] != float64(-2) {
		t.Fatalf("compare = %v", out)
	}
}

func TestCompareDateOnlyUsesEndOfDay(t *testing.T) {
	cs, _, _ := measurementTools(t, analyticsPayload())
	out := callJSON(t, cs, "compare_measurements", map[string]any{
		"from": "2025-08-24", "to": "2025-09-07",
	})
	delta, _ := out["delta"].(map[string]any)
	if delta["weight_kg"] != float64(-2) {
		t.Fatalf("compare = %v", out)
	}
}

func TestAnalyticsWindowWithoutData(t *testing.T) {
	cs, _, _ := measurementTools(t, analyticsPayload())
	out := callJSON(t, cs, "get_body_composition_summary", map[string]any{
		"since": "2030-01-01T00:00:00Z",
	})
	if out["latest"] != nil {
		t.Fatalf("latest = %v", out)
	}
}

func analyticsPayload() map[string]any {
	base := int64(1756000000)
	day := int64(7 * 86400)
	weights := make([]any, 0, 3)
	for i, weight := range []float64{80, 79, 78} {
		weights = append(weights, map[string]any{
			"suid": 7, "measured_time": base + int64(i)*day, "weight_kg": weight,
			"bmi": 25 - float64(i), "bfr": 20, "rom": 40, "vwc": 50,
			"ext_data": map[string]any{"weightMin": 60, "weightMax": 90, "weightStandard": 70},
		})
	}
	return map[string]any{
		"account":     map[string]any{"uid": 1, "active_suid": 7},
		"users":       []any{map[string]any{"suid": 7, "target_weight": 70}},
		"weight_list": weights,
	}
}

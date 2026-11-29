package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestFamilyOverview(t *testing.T) {
	cs, _, _ := measurementTools(t, analyticsPayload())
	out := callJSON(t, cs, "get_family_overview", map[string]any{"since": "2025-01-01T00:00:00Z"})
	profiles, _ := out["profiles"].([]any)
	if len(profiles) != 1 {
		t.Fatalf("profiles = %v", out)
	}
	profile := profiles[0].(map[string]any)
	if profile["active"] != true || profile["measurements"] != float64(3) || profile["latest_weight_kg"] != float64(78) {
		t.Fatalf("profile = %v", profile)
	}
	if profile["change_kg"] != float64(-2) || profile["remaining_kg"] != float64(8) || profile["achieved"] != false {
		t.Fatalf("profile = %v", profile)
	}
}

func TestExportMeasurements(t *testing.T) {
	cs, _, _ := measurementTools(t, analyticsPayload())
	out := callJSON(t, cs, "export_data", map[string]any{
		"dataset": "measurements", "since": "2025-01-01T00:00:00Z",
	})
	content, _ := out["content"].(string)
	if out["dataset"] != "measurements" || out["format"] != "csv" || out["count"] != float64(3) {
		t.Fatalf("export = %v", out)
	}
	if !strings.HasPrefix(content, "suid,measured_at,weight_kg") || !strings.Contains(content, ",78,") {
		t.Fatalf("csv = %q", content)
	}
	js := callJSON(t, cs, "export_data", map[string]any{
		"dataset": "measurements", "format": "json", "since": "2025-01-01T00:00:00Z", "limit": 2,
	})
	if js["count"] != float64(2) || js["total"] != float64(3) || js["truncated"] != true {
		t.Fatalf("json export = %v", js)
	}
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "export_data", Arguments: map[string]any{"dataset": "unknown"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(contentText(res), "invalid_dataset") {
		t.Fatalf("error = %s", contentText(res))
	}
}

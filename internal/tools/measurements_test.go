package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kondratjev/fitdays-mcp-go/internal/config"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestLatestWeight(t *testing.T) {
	cs, _, _ := measurementTools(t, measurementPayload())
	latest := callJSON(t, cs, "get_latest_weight", map[string]any{})
	if latest["weight_kg"] != float64(80) {
		t.Fatalf("latest = %v", latest)
	}
	if _, ok := latest["ext"]; !ok {
		t.Fatalf("default should include ext: %v", latest)
	}

	latest = callJSON(t, cs, "get_latest_weight", map[string]any{"include_ext_data": false})
	if _, ok := latest["ext"]; ok {
		t.Fatalf("ext should be omitted: %v", latest)
	}

	deleted := callJSON(t, cs, "get_latest_weight", map[string]any{"include_deleted": true})
	if deleted["weight_kg"] != float64(79) {
		t.Fatalf("deleted latest = %v", deleted)
	}

	other := callJSON(t, cs, "get_latest_weight", map[string]any{"suid": 8})
	if other["weight_kg"] != float64(70) {
		t.Fatalf("other suid = %v", other)
	}
}

func TestWeightHistory(t *testing.T) {
	cs, cfg, _ := measurementTools(t, measurementPayload())
	history := callJSON(t, cs, "get_weight_history", map[string]any{"limit": 1})
	rows := history["measurements"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["weight_kg"] != float64(80) {
		t.Fatalf("history = %v", history)
	}

	offset := callJSON(t, cs, "get_weight_history", map[string]any{"limit": 1, "offset": 1})
	rows = offset["measurements"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["weight_kg"] != float64(81) {
		t.Fatalf("offset history = %v", offset)
	}

	all := callJSON(t, cs, "get_weight_history", map[string]any{"include_deleted": true})
	rows = all["measurements"].([]any)
	if len(rows) != 3 || rows[0].(map[string]any)["weight_kg"] != float64(79) {
		t.Fatalf("all history = %v", all)
	}
	for _, row := range rows {
		if _, ok := row.(map[string]any)["ext"]; ok {
			t.Fatalf("ext should default off: %v", row)
		}
	}

	other := callJSON(t, cs, "get_weight_history", map[string]any{"suid": 8})
	rows = other["measurements"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["weight_kg"] != float64(70) {
		t.Fatalf("other history = %v", other)
	}

	old := callJSON(t, cs, "get_weight_history", map[string]any{"since": "2000-01-01T00:00:00Z"})
	if old["truncated"] != true {
		t.Fatalf("old since should be truncated: %v", old)
	}
	recent := callJSON(t, cs, "get_weight_history", map[string]any{"since": time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)})
	if recent["truncated"] != false {
		t.Fatalf("recent since should not be truncated: %v", recent)
	}

	cfgPath := cfg.Path()
	if cfgPath == "" {
		t.Fatal("missing config path")
	}
}

func TestRefreshSync(t *testing.T) {
	cs, _, calls := measurementTools(t, measurementPayload())
	first := callJSON(t, cs, "get_weight_history", map[string]any{})
	if first["measurements"] == nil {
		t.Fatalf("history = %v", first)
	}
	before := calls.Load()
	_ = callJSON(t, cs, "get_weight_history", map[string]any{})
	if calls.Load() != before {
		t.Fatalf("cached call hit upstream: %d -> %d", before, calls.Load())
	}

	out := callJSON(t, cs, "refresh_sync", map[string]any{"days": 30})
	if out["synced_at"] == nil || out["days"] != float64(30) {
		t.Fatalf("refresh = %v", out)
	}
	counts, _ := out["counts"].(map[string]any)
	if counts["weight"] != float64(4) || counts["height"] != float64(1) {
		t.Fatalf("counts = %v", out)
	}
	weights, _ := out["weights"].(map[string]any)
	if weights["active"] != float64(3) || weights["deleted"] != float64(1) || weights["total"] != float64(4) {
		t.Fatalf("weights = %v", out)
	}
	if calls.Load() != before+1 {
		t.Fatalf("refresh made %d upstream calls", calls.Load()-before)
	}
}

func TestHistoryInvalidTimeDoesNotFetch(t *testing.T) {
	cs, _, calls := measurementTools(t, measurementPayload())
	for _, args := range []map[string]any{{"since": "not-a-time"}, {"until": "not-a-time"}} {
		res, err := cs.CallTool(context.Background(), toolCall("get_weight_history", args))
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Fatalf("expected invalid time error for %v", args)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("validation triggered %d upstream calls", calls.Load())
	}
}

func measurementTools(t *testing.T, payload map[string]any) (*mcp.ClientSession, *config.Config, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/sync/syncFromServer" {
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		writeJSON(w, map[string]any{"code": 0, "data": payload})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("FITDAYS_API_BASE", srv.URL+"/api")
	cfg, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.PutProfile("default", config.Profile{
		Email: "u@example.com", ResolvedBackend: "legacy", Token: "tok", APIBase: srv.URL + "/api",
	})
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	_, cs, loaded, _ := testToolsWithConfig(t, cfg)
	return cs, loaded, &calls
}

func measurementPayload() map[string]any {
	return map[string]any{
		"account":     map[string]any{"uid": 1, "active_suid": 7},
		"users":       []any{map[string]any{"suid": 7}, map[string]any{"suid": 8}},
		"height_list": []any{map[string]any{"suid": 7, "height": 180, "measured_time": 1756000000}},
		"weight_list": []any{
			map[string]any{"suid": 7, "measured_time": 1756000000, "weight_kg": 80, "ext_data": `{"bodyScore":88}`},
			map[string]any{"suid": 7, "measured_time": 1756090000, "weight_kg": 79, "is_deleted": 1},
			map[string]any{"suid": 7, "measured_time": 1755900000, "weight_kg": 81},
			map[string]any{"suid": 8, "measured_time": 1756000000, "weight_kg": 70},
		},
	}
}

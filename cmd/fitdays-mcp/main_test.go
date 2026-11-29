package main

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var expectedTools = []string{
	"check_auth_status", "setup_credentials", "list_users", "list_devices",
	"get_account", "get_latest_weight", "get_weight_history",
	"get_body_composition_summary", "get_trend", "get_goal_progress",
	"compare_measurements", "get_auxiliary_history", "get_raw_collection",
	"refresh_sync", "get_nutrition_history", "get_water_history",
	"get_body_composition_detail",
	"get_family_overview", "export_data",
}

func TestBuildServerTools(t *testing.T) {
	t.Setenv("FITDAYS_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	s, err := buildServer()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ss, err := s.MCP().Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	list, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, tool := range list.Tools {
		got[tool.Name] = true
	}
	if len(list.Tools) != len(expectedTools) {
		t.Fatalf("tools = %d, want %d", len(list.Tools), len(expectedTools))
	}
	for _, name := range expectedTools {
		if !got[name] {
			t.Errorf("missing tool %s", name)
		}
	}
}

func TestHealthz(t *testing.T) {
	rec := httptest.NewRecorder()
	healthz(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != 200 || rec.Body.String() != `{"status":"ok"}` {
		t.Fatalf("healthz = %d %q", rec.Code, rec.Body.String())
	}
}

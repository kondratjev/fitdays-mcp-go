package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/kondratjev/fitdays-mcp-go/internal/api"
	"github.com/kondratjev/fitdays-mcp-go/internal/config"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var allToolNames = []string{
	"check_auth_status", "setup_credentials", "list_users", "list_devices",
	"get_account", "get_latest_weight", "get_weight_history", "get_trend",
	"get_body_composition_summary", "get_goal_progress", "compare_measurements",
	"get_auxiliary_history", "get_raw_collection", "refresh_sync",
	"get_nutrition_history", "get_water_history", "get_body_composition_detail",
	"get_family_overview", "export_data",
}

func TestToolsListAndAnnotations(t *testing.T) {
	_, cs, _, _ := testTools(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 19 {
		t.Fatalf("tool count = %d", len(res.Tools))
	}
	names := map[string]bool{}
	for _, tool := range res.Tools {
		names[tool.Name] = true
		if tool.Name == "setup_credentials" {
			if tool.Annotations == nil || tool.Annotations.ReadOnlyHint {
				t.Fatalf("setup_credentials annotations = %+v", tool.Annotations)
			}
			continue
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatalf("%s annotations = %+v", tool.Name, tool.Annotations)
		}
	}
	for _, name := range allToolNames {
		if !names[name] {
			t.Fatalf("missing tool %s", name)
		}
	}
}

func TestAuthStatusEmpty(t *testing.T) {
	_, cs, _, _ := testTools(t)
	status := callJSON(t, cs, "check_auth_status", map[string]any{})
	if status["configured"] != false {
		t.Fatalf("status = %v", status)
	}
	if hint, _ := status["hint"].(string); hint == "" {
		t.Fatalf("missing hint: %v", status)
	}
}

func TestSetupAndAccountTools(t *testing.T) {
	srv := fakeFitDays(t)
	defer srv.Close()
	t.Setenv("FITDAYS_API_BASE", srv.URL+"/api")
	_, cs, cfg, _ := testTools(t)

	status := callJSON(t, cs, "check_auth_status", map[string]any{})
	if status["configured"] != false {
		t.Fatalf("pre-setup status = %v", status)
	}
	setup := callJSON(t, cs, "setup_credentials", map[string]any{
		"email": "u@example.com", "password": "secret", "backend": "legacy",
	})
	if setup["backend"] != "legacy" {
		t.Fatalf("setup = %v", setup)
	}
	status = callJSON(t, cs, "check_auth_status", map[string]any{})
	if status["configured"] != true || status["token_present"] != true {
		t.Fatalf("post-setup status = %v", status)
	}

	users := callJSON(t, cs, "list_users", map[string]any{})
	list, _ := users["users"].([]any)
	if len(list) != 1 {
		t.Fatalf("users = %v", users)
	}
	user := list[0].(map[string]any)
	if user["target_weight"] != float64(70) || user["nickname"] != "Ann" {
		t.Fatalf("user = %v", user)
	}
	account := callJSON(t, cs, "get_account", map[string]any{})
	acct, _ := account["account"].(map[string]any)
	if acct["weight_unit"] != "kg" || account["active_suid"] != float64(7) {
		t.Fatalf("account = %v", account)
	}
	devices := callJSON(t, cs, "list_devices", map[string]any{})
	if list, _ := devices["devices"].([]any); len(list) != 1 {
		t.Fatalf("devices = %v", devices)
	}
	if _, err := config.Load(cfg.Path()); err != nil {
		t.Fatal(err)
	}
}

func testTools(t *testing.T) (*api.Server, *mcp.ClientSession, *config.Config, context.Context) {
	t.Helper()
	cfg, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	return testToolsWithConfig(t, cfg)
}

func testToolsWithConfig(t *testing.T, cfg *config.Config) (*api.Server, *mcp.ClientSession, *config.Config, context.Context) {
	t.Helper()
	server := api.NewWithConfig(mcp.NewServer(&mcp.Implementation{Name: "test", Version: "test"}, nil), cfg)
	RegisterAll(server)
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := server.MCP().Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "client", Version: "test"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return server, cs, cfg, ctx
}

func callJSON(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) map[string]any {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("%s returned error: %s", name, contentText(res))
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(contentText(res)), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func contentText(res *mcp.CallToolResult) string {
	for _, c := range res.Content {
		if text, ok := c.(*mcp.TextContent); ok {
			return text.Text
		}
	}
	return ""
}

func toolCall(name string, args map[string]any) *mcp.CallToolParams {
	return &mcp.CallToolParams{Name: name, Arguments: args}
}

func fakeFitDays(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/users/login":
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"token": "tok", "uid": 1}})
		case "/api/sync/syncFromServer":
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
				"account": map[string]any{"uid": 1, "active_suid": 7, "weight_unit": "kg", "ruler_unit": "cm", "kitchen_unit": "g"},
				"users":   []any{map[string]any{"suid": 7, "uid": 1, "nickname": "Ann", "target_weight": 70}},
				"devices": []any{map[string]any{"device_id": "d1", "name": "Scale", "device_type": 1}},
				"weight_list": []any{
					map[string]any{"suid": 7, "measured_time": 1756000000, "weight_kg": 72},
				},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	b, _ := json.Marshal(v)
	_, _ = fmt.Fprint(w, string(b))
}

func TestSnapshotErrorClassification(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"unknown profile", errors.New(`unknown profile "bob"`), "unknown_profile"},
		{"other error", errors.New("sync timeout"), "sync_failed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, _, err := snapshotError(tc.err)
			if err != nil {
				t.Fatalf("snapshotError: %v", err)
			}
			if !res.IsError {
				t.Fatal("IsError = false, want true")
			}
			var payload struct {
				Error struct{ Code, Message string }
			}
			if err := json.Unmarshal([]byte(contentText(res)), &payload); err != nil {
				t.Fatalf("decode result: %v", err)
			}
			if payload.Error.Code != tc.want || payload.Error.Message != tc.err.Error() {
				t.Fatalf("result = %+v, want code %s and message %q", payload.Error, tc.want, tc.err.Error())
			}
		})
	}
}

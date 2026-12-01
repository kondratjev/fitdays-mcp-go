package main

import (
	"context"
	"encoding/json"
	"net/http"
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

func TestHTTPHandlerRoutes(t *testing.T) {
	t.Setenv("FITDAYS_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	s, err := buildServer()
	if err != nil {
		t.Fatal(err)
	}
	handler := newHTTPHandler(s)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz status = %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown route status = %d", rec.Code)
	}

	for _, user := range []string{"alice", ""} {
		name := user
		if name == "" {
			name = "default"
		}
		t.Run(name, func(t *testing.T) {
			cs := connectHTTP(t, handler, user)
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
				Name: "check_auth_status", Arguments: map[string]any{},
			})
			if err != nil {
				t.Fatal(err)
			}
			var status struct {
				Profile    string `json:"profile"`
				Configured bool   `json:"configured"`
			}
			if err := json.Unmarshal([]byte(toolText(res)), &status); err != nil {
				t.Fatal(err)
			}
			if status.Profile != name || status.Configured {
				t.Fatalf("status = %+v, want profile %q", status, name)
			}
		})
	}
}

func connectHTTP(t *testing.T, handler http.Handler, user string) *mcp.ClientSession {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	transport := &mcp.StreamableClientTransport{
		Endpoint:             srv.URL + "/mcp",
		HTTPClient:           &http.Client{Transport: userTransport{user: user}},
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(context.Background(), transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

type userTransport struct{ user string }

func (u userTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if u.user != "" {
		r = r.Clone(r.Context())
		r.Header.Set("X-MCP-User", u.user)
	}
	return http.DefaultTransport.RoundTrip(r)
}

func toolText(res *mcp.CallToolResult) string {
	for _, c := range res.Content {
		if text, ok := c.(*mcp.TextContent); ok {
			return text.Text
		}
	}
	return ""
}

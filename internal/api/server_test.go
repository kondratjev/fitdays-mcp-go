package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kondratjev/fitdays-mcp-go/internal/config"
	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestProfileIsolation(t *testing.T) {
	a, aCount := fakeLegacy(t, 70)
	defer a.Close()
	b, bCount := fakeLegacy(t, 80)
	defer b.Close()

	cfg := testConfig(t)
	seedProfile(cfg, "a", a.URL)
	seedProfile(cfg, "b", b.URL)
	s := testServer(cfg)

	sa, err := s.Snapshot(WithUser(context.Background(), "a"), false)
	if err != nil {
		t.Fatal(err)
	}
	sb, err := s.Snapshot(WithUser(context.Background(), "b"), false)
	if err != nil {
		t.Fatal(err)
	}
	if got := sa.Measurements[0].WeightKg; got != 70 {
		t.Fatalf("a weight = %v", got)
	}
	if got := sb.Measurements[0].WeightKg; got != 80 {
		t.Fatalf("b weight = %v", got)
	}
	if aCount.Load() != 1 || bCount.Load() != 1 {
		t.Fatalf("calls = %d/%d", aCount.Load(), bCount.Load())
	}
}

func TestCacheAndRefresh(t *testing.T) {
	srv, count := fakeLegacy(t, 72)
	defer srv.Close()
	cfg := testConfig(t)
	seedProfile(cfg, "default", srv.URL)
	s := testServer(cfg)
	ctx := context.Background()

	if _, err := s.Snapshot(ctx, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Snapshot(ctx, false); err != nil {
		t.Fatal(err)
	}
	if count.Load() != 1 {
		t.Fatalf("cache calls = %d", count.Load())
	}
	if _, err := s.Refresh(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if count.Load() != 2 {
		t.Fatalf("refresh calls = %d", count.Load())
	}
	cached, err := s.Snapshot(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if cached.SyncDays != 2200 {
		t.Fatalf("custom refresh replaced default cache: syncDays=%d", cached.SyncDays)
	}
	if count.Load() != 2 {
		t.Fatalf("post-refresh cache calls = %d", count.Load())
	}
}

func TestConcurrentSnapshotSingleflight(t *testing.T) {
	release := make(chan struct{})
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		<-release
		writePayload(w, "legacy", 72)
	}))
	defer srv.Close()
	cfg := testConfig(t)
	seedProfile(cfg, "default", srv.URL)
	s := testServer(cfg)

	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Snapshot(context.Background(), false)
			errs <- err
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	// All concurrent misses share one upstream call; the follow-up is cached.
	if count.Load() != 1 {
		t.Fatalf("upstream calls = %d", count.Load())
	}
	if _, err := s.Snapshot(context.Background(), false); err != nil {
		t.Fatal(err)
	}
}

func TestSetup(t *testing.T) {
	var loginPassword string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/users/login" {
			t.Errorf("path = %s", r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		loginPassword, _ = body["password"].(string)
		writeEnvelope(w, map[string]any{"token": "tok", "uid": 1})
	}))
	defer srv.Close()
	t.Setenv("FITDAYS_API_BASE", srv.URL+"/api")

	cfg := testConfig(t)
	s := testServer(cfg)
	p, err := s.Setup(context.Background(), "default", SetupInput{
		Email: "u@example.com", Password: "secret", Region: "eu", Backend: "legacy",
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.Token != "tok" || p.ResolvedBackend != "legacy" || p.Email != "u@example.com" {
		t.Fatalf("profile = %+v", p)
	}
	if p.LegacyPasswordDigest != fitdays.LegacyPasswordDigest("secret") || p.LegacyPasswordDigest == "secret" {
		t.Fatalf("digest = %q", p.LegacyPasswordDigest)
	}
	if p.PlusClientID == "" {
		t.Fatal("plus client id not generated")
	}
	if loginPassword != p.LegacyPasswordDigest {
		t.Fatalf("login password = %q", loginPassword)
	}
	data, err := os.ReadFile(cfg.Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "secret") {
		t.Fatalf("plaintext password persisted: %s", data)
	}
	status := s.AuthStatus(context.Background())
	if !status.Configured || !status.TokenPresent || status.Backend != "legacy" {
		t.Fatalf("status = %+v", status)
	}
}

func TestAuthStatusEmpty(t *testing.T) {
	cfg := testConfig(t)
	s := testServer(cfg)
	status := s.AuthStatus(context.Background())
	if status.Configured || status.Hint == "" || status.ConfigPath != cfg.Path() {
		t.Fatalf("status = %+v", status)
	}
	if _, err := s.Snapshot(context.Background(), false); err == nil || !strings.Contains(err.Error(), "setup_credentials") {
		t.Fatalf("error = %v", err)
	}
}

func TestCanceledWaiterDoesNotAbortLeader(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		writePayload(w, "legacy", 72)
	}))
	defer srv.Close()
	cfg := testConfig(t)
	seedProfile(cfg, "default", srv.URL)
	s := testServer(cfg)

	ctx1, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() {
		_, err := s.Snapshot(ctx1, false)
		first <- err
	}()
	<-started
	cancel()
	if err := <-first; err == nil {
		t.Fatal("expected canceled leader")
	}

	second := make(chan error, 1)
	go func() {
		_, err := s.Snapshot(context.Background(), false)
		second <- err
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)
	if err := <-second; err != nil {
		t.Fatalf("waiter failed: %v", err)
	}
}

func TestRefreshDifferentDaysNotShared(t *testing.T) {
	release := make(chan struct{})
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		<-release
		writePayload(w, "legacy", 72)
	}))
	defer srv.Close()
	cfg := testConfig(t)
	seedProfile(cfg, "default", srv.URL)
	s := testServer(cfg)

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, days := range []int{7, 30} {
		wg.Add(1)
		go func(d int) {
			defer wg.Done()
			_, err := s.Refresh(context.Background(), d)
			errs <- err
		}(days)
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if count.Load() != 2 {
		t.Fatalf("upstream calls = %d", count.Load())
	}
}

func TestEnvBackendOverridesResolved(t *testing.T) {
	var logins atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/account/login":
			logins.Add(1)
			writeEnvelope(w, map[string]any{"account": map[string]any{"token": "plus-token", "account_id": "42"}})
		case "/api/sync/sync_from_server":
			writeEnvelope(w, map[string]any{"weights": []any{}, "devices": []any{}, "bind_device": []any{}})
		case "/api/sync/sync_increments":
			writeEnvelope(w, map[string]any{"users": []any{map[string]any{"uid": 42, "account_id": "42", "nickname": "Me"}}})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	t.Setenv("FITDAYS_BACKEND", "plus")
	t.Setenv("FITDAYS_API_BASE", srv.URL)

	code, sign := fitdays.PlusPasswordDigests("pw")
	cfg := testConfig(t)
	cfg.PutProfile("default", config.Profile{
		Email:           "u@example.com",
		PlusAccessCode:  code,
		PlusAccessSign:  sign,
		PlusClientID:    "cid",
		ResolvedBackend: "legacy",
		Token:           "legacy-token",
		APIBase:         "http://127.0.0.1:1/api",
	})
	s := testServer(cfg)
	if _, err := s.Snapshot(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if logins.Load() != 1 {
		t.Fatalf("plus logins = %d", logins.Load())
	}
	p := cfg.GetProfile("default")
	if p == nil || p.ResolvedBackend != "plus" || p.Token != "plus-token" {
		t.Fatalf("profile = %+v", p)
	}
}

func TestSetupIgnoresStaleBase(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(w, map[string]any{"token": "tok", "uid": 1})
	}))
	defer srv.Close()
	t.Setenv("FITDAYS_API_BASE", srv.URL+"/api")
	cfg := testConfig(t)
	cfg.PutProfile("default", config.Profile{
		Email:                "u@example.com",
		LegacyPasswordDigest: fitdays.LegacyPasswordDigest("pw"),
		APIBase:              "http://127.0.0.1:1/api",
	})
	s := testServer(cfg)
	if _, err := s.Setup(context.Background(), "default", SetupInput{
		Email: "u@example.com", Password: "secret", Backend: "legacy",
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRedactStruct(t *testing.T) {
	rec := fitdays.AuxRecord{Collection: "account", Raw: map[string]any{
		"token":         "secret-token",
		"refresh_token": "refresh",
		"value":         1,
	}}
	res, _, err := ToolResult(rec, false)
	if err != nil {
		t.Fatal(err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if strings.Contains(text, "secret-token") || strings.Contains(text, "refresh") {
		t.Fatalf("struct output leaked: %s", text)
	}
}

func TestRedactAndToolResult(t *testing.T) {
	data := map[string]any{
		"ok":    true,
		"token": "secret-token",
		"nested": map[string]any{
			"refresh_token": "refresh",
			"access_code":   "code",
			"list": []any{map[string]any{
				"access_sign": "sign",
				"password":    "pw",
				"value":       1,
			}},
		},
	}
	redacted := Redact(data).(map[string]any)
	if _, ok := redacted["token"]; ok {
		t.Fatal("token not redacted")
	}
	nested := redacted["nested"].(map[string]any)
	for _, k := range []string{"refresh_token", "access_code"} {
		if _, ok := nested[k]; ok {
			t.Fatalf("%s not redacted", k)
		}
	}
	res, _, err := ToolResult(data, false)
	if err != nil {
		t.Fatal(err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if strings.Contains(text, "secret-token") || strings.Contains(text, "refresh") || strings.Contains(text, "sign") {
		t.Fatalf("tool output leaked: %s", text)
	}
	errRes, _, err := ErrorResult("missing_profile", "no profile", "run setup_credentials")
	if err != nil || !errRes.IsError {
		t.Fatalf("error result = %+v %v", errRes, err)
	}
	if !strings.Contains(errRes.Content[0].(*mcp.TextContent).Text, "missing_profile") {
		t.Fatalf("error shape = %s", errRes.Content[0].(*mcp.TextContent).Text)
	}
}

func testConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func testServer(cfg *config.Config) *Server {
	return NewWithConfig(mcp.NewServer(&mcp.Implementation{Name: "test", Version: "test"}, nil), cfg)
}

func seedProfile(cfg *config.Config, name, base string) {
	cfg.PutProfile(name, config.Profile{
		Email:                name + "@example.com",
		LegacyPasswordDigest: fitdays.LegacyPasswordDigest("pw"),
		ResolvedBackend:      "legacy",
		Token:                "tok",
		UID:                  1,
		ActiveSUID:           1,
		APIBase:              base + "/api",
	})
}

func TestAnalysisCache(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/app/module/weight/measureRecord/analysis" {
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		writeEnvelope(w, map[string]any{"recordId": "w1", "summary": "ok"})
	}))
	defer srv.Close()
	t.Setenv("FITDAYS_API_BASE", srv.URL)
	cfg := testConfig(t)
	cfg.PutProfile("default", config.Profile{
		Email: "u@example.com", ResolvedBackend: "v2", Token: "tok", APIBase: srv.URL, V2PasswordHash: "x",
	})
	server := testServer(cfg)
	first, err := server.Analysis(context.Background(), "w1")
	if err != nil || first["summary"] != "ok" {
		t.Fatalf("analysis = %v, %v", first, err)
	}
	if _, err := server.Analysis(context.Background(), "w1"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("analysis calls = %d, want 1", calls.Load())
	}
}

func TestCacheTTLFromEnv(t *testing.T) {
	t.Setenv("FITDAYS_CACHE_TTL", "30m")
	server := testServer(testConfig(t))
	if server.cacheTTL != 30*time.Minute {
		t.Fatalf("cache ttl = %v", server.cacheTTL)
	}
}

func fakeLegacy(t *testing.T, weight float64) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		writePayload(w, "legacy", weight)
	}))
	return srv, &count
}

func writePayload(w http.ResponseWriter, backend string, weight float64) {
	if backend == "plus" {
		writeEnvelopeData(w, map[string]any{
			"weights": []any{map[string]any{"uid": 1, "measure_time": 1756000000, "weight_kg": weight}},
		})
		return
	}
	writeEnvelopeData(w, map[string]any{
		"account": map[string]any{"uid": 1, "active_suid": 1},
		"users":   []any{map[string]any{"suid": 1, "nickname": "Ann"}},
		"weight_list": []any{
			map[string]any{"suid": 1, "measured_time": 1756000000, "weight_kg": weight},
		},
	})
}

func writeEnvelope(w http.ResponseWriter, data map[string]any) {
	writeEnvelopeData(w, data)
}

func writeEnvelopeData(w http.ResponseWriter, data map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprintf(w, `{"code":0,"data":%s}`, mustJSON(data))
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestNewWithConfigNilDefaults(t *testing.T) {
	s := NewWithConfig(mcp.NewServer(&mcp.Implementation{Name: "test", Version: "test"}, nil), nil)
	if s.cfg.Region != "eu" || s.cfg.Backend != "auto" || s.cfg.SyncDays != 2200 {
		t.Fatalf("defaults = %+v", s.cfg)
	}
	if s.cfg.Profiles == nil || s.cacheTTL != defaultCacheTTL {
		t.Fatalf("profiles = %v, ttl = %v", s.cfg.Profiles, s.cacheTTL)
	}
	status := s.AuthStatus(context.Background())
	if status.Profile != "default" || status.ConfigPath != "" {
		t.Fatalf("status = %+v", status)
	}
	if _, err := s.Snapshot(context.Background(), false); err == nil || !strings.Contains(err.Error(), "unknown profile") {
		t.Fatalf("error = %v", err)
	}
}

func TestCacheTTLInvalidEnvIgnored(t *testing.T) {
	for _, raw := range []string{"nope", "-5s", "0s"} {
		t.Run(raw, func(t *testing.T) {
			t.Setenv("FITDAYS_CACHE_TTL", raw)
			if got := testServer(testConfig(t)).cacheTTL; got != defaultCacheTTL {
				t.Fatalf("ttl = %v, want %v", got, defaultCacheTTL)
			}
		})
	}
}

func TestEnvAutoRedetectsResolvedBackend(t *testing.T) {
	var logins atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/users/login":
			logins.Add(1)
			writeEnvelope(w, map[string]any{"token": "fresh-token", "uid": 1, "active_suid": 7})
		case "/api/sync/syncFromServer":
			writeEnvelope(w, map[string]any{"account": map[string]any{"uid": 1}, "users": []any{}, "devices": []any{}, "weight_list": []any{}})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	t.Setenv("FITDAYS_BACKEND", "auto")
	t.Setenv("FITDAYS_API_BASE", srv.URL+"/api")

	cfg := testConfig(t)
	cfg.PutProfile("default", config.Profile{
		Email:                "u@example.com",
		LegacyPasswordDigest: fitdays.LegacyPasswordDigest("pw"),
		ResolvedBackend:      "legacy",
		Token:                "stale-token",
		APIBase:              "http://127.0.0.1:1/api",
	})
	s := testServer(cfg)
	if _, err := s.Snapshot(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if logins.Load() != 1 {
		t.Fatalf("logins = %d, want 1", logins.Load())
	}
	p := cfg.GetProfile("default")
	if p == nil || p.Token != "fresh-token" {
		t.Fatalf("profile = %+v", p)
	}
}

package fitdays

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/kondratjev/fitdays-mcp-go/internal/httpx"
)

func TestLegacyClientErrorsDoNotLeakURL(t *testing.T) {
	httpc := httpx.New()
	httpc.MaxAttempts = 1
	c := NewClient(httpc, Credentials{Email: "a@example.com", Region: "eu"},
		Session{APIBase: "http://127.0.0.1:1/api", Token: "secret", UID: 1})
	_, _, err := c.Sync(context.Background(), 1)
	if err == nil {
		t.Fatal("expected transport error")
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("error leaked token: %v", err)
	}
}

func TestLegacyRedirectRejectsHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"code": 302, "data": map[string]any{"domain": "http://example.com"}})
	}))
	defer srv.Close()

	c := NewClient(httpx.New(), Credentials{Email: "a@example.com", Region: "eu"},
		Session{APIBase: srv.URL + "/api", Token: "secret", UID: 1})
	_, _, err := c.Sync(context.Background(), 1)
	if err == nil || !strings.Contains(err.Error(), "insecure") {
		t.Fatalf("error = %v", err)
	}
}

func TestLegacyClientLoginAndSync(t *testing.T) {
	var loginBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verifyLegacyQuery(t, r)
		switch r.URL.Path {
		case "/api/users/login":
			if err := json.NewDecoder(r.Body).Decode(&loginBody); err != nil {
				t.Errorf("login body: %v", err)
			}
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
				"token": "tok", "uid": 1, "active_suid": 7,
			}})
		case "/api/sync/syncFromServer":
			if got := r.URL.Query().Get("token"); got != "tok" {
				t.Errorf("sync token = %q", got)
			}
			if got := r.URL.Query().Get("uid"); got != "1" {
				t.Errorf("sync uid = %q", got)
			}
			var body struct {
				StartTime int64 `json:"start_time"`
				EndTime   int64 `json:"end_time"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("sync body: %v", err)
			}
			if body.StartTime <= body.EndTime {
				t.Errorf("bounds = %d..%d, want newest first", body.StartTime, body.EndTime)
			}
			if body.StartTime-body.EndTime != 30*86400 {
				t.Errorf("window = %d", body.StartTime-body.EndTime)
			}
			writeJSON(w, map[string]any{"code": 0, "data": legacySnapshotData()})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	creds := Credentials{Email: "a@example.com", Region: "eu", LegacyPasswordDigest: LegacyPasswordDigest("secret")}
	c := NewClient(httpx.New(), creds, Session{APIBase: srv.URL + "/api"})

	sess, err := c.Login(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sess.Token != "tok" || sess.UID != 1 || sess.ActiveSUID != 7 || sess.Backend != "legacy" {
		t.Fatalf("session = %+v", sess)
	}
	if loginBody["email"] != "a@example.com" || loginBody["password"] != creds.LegacyPasswordDigest {
		t.Fatalf("login body = %+v", loginBody)
	}

	snap, after, err := c.Sync(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Measurements) != 1 || snap.Measurements[0].WeightKg != 72.5 {
		t.Fatalf("snapshot = %+v", snap.Measurements)
	}
	if after.Token != "tok" || after.ActiveSUID != 7 {
		t.Fatalf("session after sync = %+v", after)
	}
	if c.Session().Token != "tok" {
		t.Fatalf("persisted token = %q", c.Session().Token)
	}
}

func TestLegacyClientRedirect(t *testing.T) {
	var second *httptest.Server
	second = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/users/login" {
			t.Errorf("redirect path = %s", r.URL.Path)
		}
		verifyLegacyQuery(t, r)
		writeJSON(w, map[string]any{"code": 200, "data": map[string]any{
			"account": map[string]any{"token": "redirected", "uid": 2},
		}})
	}))
	defer second.Close()

	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"code": 302, "data": map[string]any{"domain": second.URL}})
	}))
	defer first.Close()

	c := NewClient(httpx.New(), Credentials{Email: "a@example.com", Region: "us"}, Session{APIBase: first.URL + "/api"})
	sess, err := c.Login(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sess.Token != "redirected" || sess.APIBase != second.URL+"/api" {
		t.Fatalf("session = %+v", sess)
	}
	if c.Session().APIBase != second.URL+"/api" {
		t.Fatalf("persisted base = %q", c.Session().APIBase)
	}
}

func TestLegacyClientRelogin(t *testing.T) {
	var mu sync.Mutex
	logins, syncs := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/users/login":
			mu.Lock()
			logins++
			mu.Unlock()
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"token": "fresh", "uid": 1}})
		case "/api/sync/syncFromServer":
			mu.Lock()
			syncs++
			n := syncs
			mu.Unlock()
			token := r.URL.Query().Get("token")
			if n == 1 {
				if token != "old" {
					t.Errorf("first sync token = %q", token)
				}
				writeJSON(w, map[string]any{"code": 10001, "msg": "token invalid"})
				return
			}
			if token != "fresh" {
				t.Errorf("second sync token = %q", token)
			}
			writeJSON(w, map[string]any{"code": 0, "data": legacySnapshotData()})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := NewClient(httpx.New(), Credentials{Email: "a@example.com", Region: "eu"},
		Session{APIBase: srv.URL + "/api", Token: "old", UID: 1})
	_, sess, err := c.Sync(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Token != "fresh" || c.Session().Token != "fresh" {
		t.Fatalf("session = %+v", sess)
	}
	mu.Lock()
	defer mu.Unlock()
	if logins != 1 || syncs != 2 {
		t.Fatalf("logins = %d, syncs = %d", logins, syncs)
	}
}

func verifyLegacyQuery(t *testing.T, r *http.Request) {
	t.Helper()
	q := r.URL.Query()
	if q.Get("app_ver") != "1.27.6" || q.Get("capp_ver") != "1.27.6" {
		t.Errorf("versions = %q / %q", q.Get("app_ver"), q.Get("capp_ver"))
	}
	params := map[string]string{}
	for k := range q {
		if k == "sign" || k == "capp_ver" {
			continue
		}
		params[k] = q.Get(k)
	}
	if len(params) != 11 {
		t.Errorf("signed params = %d: %v", len(params), params)
	}
	if got, want := q.Get("sign"), SignLegacy(params); got != want {
		t.Errorf("sign = %q, want %q", got, want)
	}
	if r.Header.Get("User-Agent") != legacyUserAgent {
		t.Errorf("user agent = %q", r.Header.Get("User-Agent"))
	}
}

func legacySnapshotData() map[string]any {
	return map[string]any{
		"account": map[string]any{"uid": 1, "active_suid": 7, "weight_unit": "kg"},
		"users":   []any{map[string]any{"suid": 7, "nickname": "Ann"}},
		"weight_list": []any{map[string]any{
			"measured_time": 1756000000, "weight_kg": 72.5, "suid": 7,
		}},
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func TestLegacyRedirectRejectsUntrustedHTTPS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"code": 302, "data": map[string]any{"domain": "https://example.com"}})
	}))
	defer srv.Close()

	c := NewClient(httpx.New(), Credentials{Email: "a@example.com", Region: "eu"},
		Session{APIBase: srv.URL + "/api", Token: "secret", UID: 1})
	_, _, err := c.Sync(context.Background(), 1)
	if err == nil || !strings.Contains(err.Error(), "untrusted") {
		t.Fatalf("error = %v", err)
	}
}

func TestTrustedRedirectHosts(t *testing.T) {
	for domain, want := range map[string]bool{
		"https://online-eu.fitdays.cn": true,
		"https://plus-us.fitdays.cn":   true,
		"https://fitdays.cn":           true,
		"https://example.com":          false,
		"https://fitdays.cn.evil.com":  false,
		"http://127.0.0.1:8080":        true,
	} {
		if got := trustedRedirect(domain); got != want {
			t.Errorf("trustedRedirect(%q) = %v, want %v", domain, got, want)
		}
	}
}

func TestRegionalBases(t *testing.T) {
	tests := []struct {
		region string
		legacy string
		plus   string
		v2     string
	}{
		{"eu", "https://online-eu.fitdays.cn/api", "https://plus-eu.fitdays.cn", "https://eu-api.fitdays.com"},
		{"us", "https://online-us.fitdays.cn/api", "https://plus-us.fitdays.cn", "https://us-api.fitdays.com"},
		{"cn", "https://online.fitdays.cn/api", "https://plus-cn.fitdays.cn", "https://cn-api.fitdays.com"},
		{"global", "https://online-eu.fitdays.cn/api", "https://plus.fitdays.cn", "https://eu-api.fitdays.com"},
		{"", "https://online-eu.fitdays.cn/api", "https://plus-eu.fitdays.cn", "https://eu-api.fitdays.com"},
	}
	for _, tc := range tests {
		t.Run("region "+tc.region, func(t *testing.T) {
			if got := LegacyBase(tc.region); got != tc.legacy {
				t.Errorf("LegacyBase(%q) = %q, want %q", tc.region, got, tc.legacy)
			}
			if got := PlusBase(tc.region); got != tc.plus {
				t.Errorf("PlusBase(%q) = %q, want %q", tc.region, got, tc.plus)
			}
			if got := V2Base(tc.region); got != tc.v2 {
				t.Errorf("V2Base(%q) = %q, want %q", tc.region, got, tc.v2)
			}
		})
	}
}

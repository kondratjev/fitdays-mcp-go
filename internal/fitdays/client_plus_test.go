package fitdays

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/kondratjev/fitdays-mcp-go/internal/httpx"
)

func TestPlusLogin(t *testing.T) {
	const clientID = "0123456789abcdef0123456789abcdef"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/account/login" {
			t.Errorf("path = %s", r.URL.Path)
		}
		verifyPlusRequest(t, r, "", "", clientID)
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("body: %v", err)
		}
		code, sign := PlusPasswordDigests("p@ss word~/*")
		if body["type"] != float64(1) || body["vcode"] != "" ||
			body["account"] != "p@example.com" || body["access_code"] != code || body["access_sign"] != sign {
			t.Errorf("login body = %+v", body)
		}
		writeJSON(w, map[string]any{"code": "0", "data": map[string]any{
			"account": map[string]any{"token": "ptok", "account_id": "acc1"},
		}})
	}))
	defer srv.Close()

	creds := plusCreds("eu", "plus", srv.URL)
	creds.PlusClientID = clientID
	c := NewClient(httpx.New(), creds, Session{})
	sess, err := c.Login(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sess.Backend != "plus" || sess.Token != "ptok" || sess.AccountID != "acc1" || sess.ClientID != clientID {
		t.Fatalf("session = %+v", sess)
	}
	if sess.APIBase != srv.URL {
		t.Fatalf("base = %q", sess.APIBase)
	}
}

func TestPlusSync(t *testing.T) {
	var mu sync.Mutex
	syncs, increments := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verifyPlusRequest(t, r, "acc1", "ptok", "cid")
		switch r.URL.Path {
		case "/api/sync/sync_from_server":
			mu.Lock()
			syncs++
			mu.Unlock()
			var body struct {
				StartTime int64 `json:"start_time"`
				EndTime   int64 `json:"end_time"`
				Count     int   `json:"count"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("sync body: %v", err)
			}
			if body.StartTime >= body.EndTime || body.EndTime-body.StartTime != 30*86400 || body.Count != 0 {
				t.Errorf("sync bounds = %+v", body)
			}
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
				"weights": []any{
					map[string]any{"uid": 7, "measure_time": 1756000000, "weight_kg": 72.5, "data_id": "1"},
					map[string]any{"uid": 7, "measure_time": 1755900000, "weight_kg": 70, "data_id": "2"},
				},
				"weight_delete_list": []any{2},
			}})
		case "/api/sync/sync_increments":
			mu.Lock()
			increments++
			mu.Unlock()
			var body struct {
				SyncTime          int64 `json:"sync_time"`
				FromDataMigration bool  `json:"from_data_migration"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("increments body: %v", err)
			}
			if body.SyncTime == 0 || body.FromDataMigration {
				t.Errorf("increments bounds = %+v", body)
			}
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
				"users": []any{map[string]any{"uid": 7, "account_id": "acc1", "nickname": "Ann"}},
			}})
		default:
			t.Errorf("path = %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := NewClient(httpx.New(), plusCreds("eu", "plus", srv.URL), Session{
		Backend: "plus", APIBase: srv.URL, Token: "ptok", AccountID: "acc1", ClientID: "cid",
	})
	snap, sess, err := c.Sync(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Measurements) != 2 || !snap.Measurements[1].Deleted {
		t.Fatalf("measurements = %+v", snap.Measurements)
	}
	if len(snap.Users) != 1 || snap.Users[0].SUID != 7 || snap.Account.ActiveSUID != 7 {
		t.Fatalf("users = %+v account = %+v", snap.Users, snap.Account)
	}
	if sess.Backend != "plus" || sess.Token != "ptok" || sess.AccountID != "acc1" {
		t.Fatalf("session = %+v", sess)
	}
	mu.Lock()
	defer mu.Unlock()
	if syncs != 1 || increments != 1 {
		t.Fatalf("syncs = %d, increments = %d", syncs, increments)
	}
}

func TestPlusLoginFrozen(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verifyPlusRequest(t, r, "", "", "cid")
		writeJSON(w, map[string]any{"code": 11008, "msg": "frozen"})
	}))
	defer srv.Close()

	c := NewClient(httpx.New(), plusCreds("eu", "plus", srv.URL), Session{})
	_, err := c.Login(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != 11008 {
		t.Fatalf("error = %v", err)
	}
	if !strings.Contains(err.Error(), "migration") {
		t.Fatalf("message = %v", err)
	}
}

func TestPlusReloginOn10000(t *testing.T) {
	var mu sync.Mutex
	logins, syncs := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/account/login":
			mu.Lock()
			logins++
			mu.Unlock()
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
				"account": map[string]any{"token": "fresh", "account_id": "acc1"},
			}})
		case "/api/sync/sync_from_server":
			mu.Lock()
			syncs++
			n := syncs
			mu.Unlock()
			if n == 1 {
				writeJSON(w, map[string]any{"code": 10000, "msg": "token invalid"})
				return
			}
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"weights": []any{}}})
		case "/api/sync/sync_increments":
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"users": []any{}}})
		default:
			t.Errorf("path = %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := NewClient(httpx.New(), plusCreds("eu", "plus", srv.URL), Session{
		Backend: "plus", APIBase: srv.URL, Token: "old", AccountID: "acc1", ClientID: "cid",
	})
	_, sess, err := c.Sync(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Token != "fresh" {
		t.Fatalf("session = %+v", sess)
	}
	mu.Lock()
	defer mu.Unlock()
	if logins != 1 || syncs != 2 {
		t.Fatalf("logins = %d, syncs = %d", logins, syncs)
	}
}

func TestAutoFallbackToPlus(t *testing.T) {
	var mu sync.Mutex
	legacyCalls, plusCalls := 0, 0
	legacy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		legacyCalls++
		mu.Unlock()
		writeJSON(w, map[string]any{"code": 11000, "msg": "account migrated"})
	}))
	defer legacy.Close()
	plus := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		plusCalls++
		mu.Unlock()
		verifyPlusRequest(t, r, "", "", "cid")
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
			"account": map[string]any{"token": "ptok", "account_id": "acc1"},
		}})
	}))
	defer plus.Close()

	creds := plusCreds("eu", "auto", plus.URL)
	c := NewClient(httpx.New(), creds, Session{APIBase: legacy.URL + "/api"})
	sess, err := c.Login(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sess.Backend != "plus" || sess.Token != "ptok" {
		t.Fatalf("session = %+v", sess)
	}
	mu.Lock()
	defer mu.Unlock()
	if legacyCalls != 1 || plusCalls != 1 {
		t.Fatalf("legacy = %d, plus = %d", legacyCalls, plusCalls)
	}
}

func TestAutoFallbackOnUpgradeRequired(t *testing.T) {
	legacy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"code": 11050, "msg": "upgrade to 2.0"})
	}))
	defer legacy.Close()
	plus := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verifyPlusRequest(t, r, "", "", "cid")
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
			"account": map[string]any{"token": "ptok", "account_id": "acc1"},
		}})
	}))
	defer plus.Close()

	c := NewClient(httpx.New(), plusCreds("eu", "auto", plus.URL), Session{APIBase: legacy.URL + "/api"})
	sess, err := c.Login(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sess.Backend != "plus" || sess.Token != "ptok" {
		t.Fatalf("session = %+v", sess)
	}
}

func TestAutoFallbackAfterLegacySyncUpgrade(t *testing.T) {
	var mu sync.Mutex
	legacyLogins, legacySyncs, plusLogins, plusSyncs, plusIncrements := 0, 0, 0, 0, 0
	legacy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/users/login":
			mu.Lock()
			legacyLogins++
			mu.Unlock()
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"token": "ltok", "uid": 1}})
		case "/api/sync/syncFromServer":
			mu.Lock()
			legacySyncs++
			mu.Unlock()
			writeJSON(w, map[string]any{"code": 11050, "msg": "upgrade to 2.0"})
		default:
			t.Errorf("legacy path = %s", r.URL.Path)
		}
	}))
	defer legacy.Close()
	plus := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/account/login":
			mu.Lock()
			plusLogins++
			mu.Unlock()
			verifyPlusRequest(t, r, "", "", "cid")
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
				"account": map[string]any{"token": "ptok", "account_id": "acc1"},
			}})
		case "/api/sync/sync_from_server":
			mu.Lock()
			plusSyncs++
			mu.Unlock()
			verifyPlusRequest(t, r, "acc1", "ptok", "cid")
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
				"weights": []any{}, "weight_delete_list": []any{},
			}})
		case "/api/sync/sync_increments":
			mu.Lock()
			plusIncrements++
			mu.Unlock()
			verifyPlusRequest(t, r, "acc1", "ptok", "cid")
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"users": []any{}}})
		default:
			t.Errorf("plus path = %s", r.URL.Path)
		}
	}))
	defer plus.Close()

	c := NewClient(httpx.New(), plusCreds("eu", "auto", plus.URL), Session{APIBase: legacy.URL + "/api"})
	snap, sess, err := c.Sync(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Backend != "plus" || sess.Token != "ptok" || snap == nil {
		t.Fatalf("session = %+v snapshot = %+v", sess, snap)
	}
	mu.Lock()
	defer mu.Unlock()
	if legacyLogins != 1 || legacySyncs != 1 || plusLogins != 1 || plusSyncs != 1 || plusIncrements != 1 {
		t.Fatalf("legacy logins/syncs = %d/%d, plus logins/syncs/increments = %d/%d/%d",
			legacyLogins, legacySyncs, plusLogins, plusSyncs, plusIncrements)
	}
}

func TestAutoGlobalSkipsLegacy(t *testing.T) {
	var mu sync.Mutex
	legacyCalls := 0
	legacy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		legacyCalls++
		mu.Unlock()
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"token": "legacy"}})
	}))
	defer legacy.Close()
	plus := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verifyPlusRequest(t, r, "", "", "cid")
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
			"account": map[string]any{"token": "ptok", "account_id": "acc1"},
		}})
	}))
	defer plus.Close()

	creds := plusCreds("global", "auto", plus.URL)
	c := NewClient(httpx.New(), creds, Session{APIBase: legacy.URL + "/api"})
	sess, err := c.Login(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sess.Backend != "plus" {
		t.Fatalf("session = %+v", sess)
	}
	mu.Lock()
	defer mu.Unlock()
	if legacyCalls != 0 {
		t.Fatalf("legacy calls = %d", legacyCalls)
	}
}

func TestPlusIncrementsFailureKeepsWeights(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verifyPlusRequest(t, r, "acc1", "ptok", "cid")
		switch r.URL.Path {
		case "/api/sync/sync_from_server":
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
				"weights": []any{map[string]any{"uid": 7, "measure_time": 1756000000, "weight_kg": 72.5, "data_id": "1"}},
			}})
		case "/api/sync/sync_increments":
			writeJSON(w, map[string]any{"code": 500, "msg": "increments unavailable"})
		default:
			t.Errorf("path = %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := NewClient(httpx.New(), plusCreds("eu", "plus", srv.URL), Session{
		Backend: "plus", APIBase: srv.URL, Token: "ptok", AccountID: "acc1", ClientID: "cid",
	})
	snap, _, err := c.Sync(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Measurements) != 1 {
		t.Fatalf("measurements = %+v", snap.Measurements)
	}
	if got, _ := snap.Raw["increments_error"].(string); !strings.Contains(got, "500") {
		t.Fatalf("increments_error = %v", snap.Raw["increments_error"])
	}
}

func TestAutoNoFallbackOnAPIError(t *testing.T) {
	var mu sync.Mutex
	plusCalls := 0
	legacy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"code": 500, "msg": "server"})
	}))
	defer legacy.Close()
	plus := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		plusCalls++
		mu.Unlock()
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"token": "ptok"}})
	}))
	defer plus.Close()

	creds := plusCreds("eu", "auto", plus.URL)
	creds.LegacyPasswordDigest = "digest"
	c := NewClient(httpx.New(), creds, Session{APIBase: legacy.URL + "/api"})
	if _, err := c.Login(context.Background()); err == nil {
		t.Fatal("expected legacy error")
	}
	mu.Lock()
	defer mu.Unlock()
	if plusCalls != 0 {
		t.Fatalf("plus calls = %d", plusCalls)
	}
}

func TestExplicitBackendOverridesSaved(t *testing.T) {
	var mu sync.Mutex
	legacyCalls := 0
	legacy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		legacyCalls++
		mu.Unlock()
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"token": "legacy"}})
	}))
	defer legacy.Close()
	plus := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verifyPlusRequest(t, r, "", "", "cid")
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
			"account": map[string]any{"token": "ptok", "account_id": "acc1"},
		}})
	}))
	defer plus.Close()

	c := NewClient(httpx.New(), plusCreds("eu", "plus", plus.URL), Session{
		Backend: "legacy", APIBase: legacy.URL + "/api", Token: "old",
	})
	sess, err := c.Login(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sess.Backend != "plus" || sess.Token != "ptok" {
		t.Fatalf("session = %+v", sess)
	}
	mu.Lock()
	defer mu.Unlock()
	if legacyCalls != 0 {
		t.Fatalf("legacy calls = %d", legacyCalls)
	}
}

func TestAutoNoFallbackOnHTTP500(t *testing.T) {
	var mu sync.Mutex
	plusCalls := 0
	legacy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		writeJSON(w, map[string]any{"code": 11000, "msg": "migrated"})
	}))
	defer legacy.Close()
	plus := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		plusCalls++
		mu.Unlock()
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"token": "ptok"}})
	}))
	defer plus.Close()

	creds := plusCreds("eu", "auto", plus.URL)
	creds.LegacyPasswordDigest = "digest"
	c := NewClient(httpx.New(), creds, Session{APIBase: legacy.URL + "/api"})
	if _, err := c.Login(context.Background()); err == nil {
		t.Fatal("expected legacy HTTP error")
	}
	mu.Lock()
	defer mu.Unlock()
	if plusCalls != 0 {
		t.Fatalf("plus calls = %d", plusCalls)
	}
}

func TestPlusRedirectRejectsHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"code": 302, "data": map[string]any{"domain": "http://example.com"}})
	}))
	defer srv.Close()

	c := NewClient(httpx.New(), plusCreds("eu", "plus", srv.URL), Session{})
	_, err := c.Login(context.Background())
	if err == nil || !strings.Contains(err.Error(), "insecure") {
		t.Fatalf("error = %v", err)
	}
}

func plusCreds(region, backend, base string) Credentials {
	code, sign := PlusPasswordDigests("p@ss word~/*")
	return Credentials{
		Email:          "p@example.com",
		Region:         region,
		Backend:        backend,
		PlusAccessCode: code,
		PlusAccessSign: sign,
		PlusClientID:   "cid",
		PlusAPIBase:    base,
	}
}

func verifyPlusRequest(t *testing.T, r *http.Request, accountID, token, clientID string) {
	t.Helper()
	q := r.URL.Query()
	if q.Get("os_type") != "2" || q.Get("bapp_ver") != "1.0.0" || q.Get("source") != "0" {
		t.Errorf("query = %v", q)
	}
	headers := map[string]string{}
	for _, k := range []string{
		"account-id", "app-ver", "client-id", "country", "device-model",
		"package-name", "request-id", "timestamp", "token", "user-agent",
	} {
		headers[k] = r.Header.Get(k)
	}
	if headers["account-id"] != accountID || headers["token"] != token || headers["client-id"] != clientID {
		t.Errorf("identity headers = %+v", headers)
	}
	if headers["app-ver"] != "1.14.4" || headers["package-name"] != "cn.icomon.fitdayspro" ||
		headers["user-agent"] != "FitdaysPlus-1.14.4" {
		t.Errorf("protocol headers = %+v", headers)
	}
	if headers["country"] == "" || headers["device-model"] == "" || headers["request-id"] == "" || headers["timestamp"] == "" {
		t.Errorf("missing headers = %+v", headers)
	}
	if got, want := r.Header.Get("sign"), SignPlus(headers); got != want {
		t.Errorf("sign = %q, want %q", got, want)
	}
	if r.Header.Get("timezone") == "" {
		t.Error("missing timezone header")
	}
}

func TestPlusRedirectRejectsUntrustedHTTPS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"code": 302, "data": map[string]any{"domain": "https://example.com"}})
	}))
	defer srv.Close()

	c := NewClient(httpx.New(), plusCreds("eu", "plus", srv.URL), Session{})
	_, err := c.Login(context.Background())
	if err == nil || !strings.Contains(err.Error(), "untrusted") {
		t.Fatalf("error = %v", err)
	}
}

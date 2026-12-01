package fitdays

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kondratjev/fitdays-mcp-go/internal/httpx"
)

func TestV2Login(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/app/account/login" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.Header.Get("X-Wl-App") != v2App {
			t.Fatalf("X-Wl-App = %q", r.Header.Get("X-Wl-App"))
		}
		var body struct {
			Type        int `json:"type"`
			Credentials struct {
				Identifier     string `json:"identifier"`
				PasswordHash   string `json:"passwordHash"`
				PasswordHashV1 string `json:"passwordHashV1"`
			} `json:"credentials"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Type != 1 || body.Credentials.Identifier != "a@b.c" ||
			body.Credentials.PasswordHash != "0123456789abcdef0123456789abcdef" ||
			body.Credentials.PasswordHashV1 != "legacy" {
			t.Fatalf("unexpected login body: %+v", body)
		}
		// The live API returns HTTP 502 with a valid JSON envelope on some errors.
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"accessInfo":  map[string]any{"accessToken": "tok", "refreshToken": "ref"},
				"accountInfo": map[string]any{"accountId": 42, "activeAccountUserId": 7},
			},
		})
	}))
	defer srv.Close()

	c := NewClient(httpx.New(), Credentials{
		Email:                "a@b.c",
		Region:               "eu",
		Backend:              "v2",
		V2PasswordHash:       "0123456789abcdef0123456789abcdef",
		LegacyPasswordDigest: "legacy",
		V2APIBase:            srv.URL,
	}, Session{})
	sess, err := c.Login(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sess.Backend != "v2" || sess.Token != "tok" || sess.RefreshToken != "ref" ||
		sess.AccountID != "42" || sess.ActiveSUID != 7 {
		t.Fatalf("session = %+v", sess)
	}
}

func TestV2Sync(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Access-Token") != "tok" {
			t.Fatalf("token = %q", r.Header.Get("X-Access-Token"))
		}
		var data any
		switch r.URL.Path {
		case "/api/app/account/getInfo":
			data = map[string]any{"accountId": 42, "activeAccountUserId": 7, "email": "a@b.c"}
		case "/api/app/account/user/getList":
			data = map[string]any{"list": []any{map[string]any{"accountUserId": 7, "nickname": "A", "targetWeight": 70}}}
		case "/api/app/device/getList":
			data = map[string]any{"list": []any{map[string]any{"iotDeviceId": "d1", "remarkName": "Scale"}}}
		case "/api/app/module/weight/measureRecord/getList":
			data = map[string]any{"list": []any{map[string]any{
				"recordId":        "w1",
				"accountUserId":   7,
				"measureTime":     1756000000000,
				"weight":          72.5,
				"bodyComposition": map[string]any{"bmi": 23.1, "bodyFatPercent": 18.2, "musclePercent": 40.1},
			}}}
		default:
			data = map[string]any{"list": []any{}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
	}))
	defer srv.Close()

	c := NewClient(httpx.New(), Credentials{Region: "eu", Backend: "v2"}, Session{
		Backend: "v2", APIBase: srv.URL, Token: "tok", ClientID: "client",
	})
	snap, sess, err := c.syncV2(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Backend != "v2" || snap.Account.ActiveSUID != 7 {
		t.Fatalf("session/snapshot = %+v / %+v", sess, snap)
	}
	if len(snap.Measurements) != 1 {
		t.Fatalf("measurements = %d", len(snap.Measurements))
	}
	m := snap.Measurements[0]
	if m.WeightKg != 72.5 || m.BMI != 23.1 || m.BodyFatPct != 18.2 || m.MusclePct != 40.1 {
		t.Fatalf("measurement = %+v", m)
	}
	if len(snap.Users) != 1 || snap.Users[0].TargetWeight != 70 || len(snap.Devices) != 1 {
		t.Fatalf("users/devices = %+v / %+v", snap.Users, snap.Devices)
	}
}

func TestV2AutoFallback(t *testing.T) {
	legacy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":11050,"msg":"upgrade required"}`))
	}))
	defer legacy.Close()
	plus := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":11010,"msg":"account does not exist"}`))
	}))
	defer plus.Close()
	v2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/api/app/account/login") {
			t.Fatalf("v2 path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"accessInfo":{"accessToken":"v2tok"},"accountInfo":{"accountId":42}}}`))
	}))
	defer v2.Close()

	c := NewClient(httpx.New(), Credentials{
		Email:                "a@b.c",
		Region:               "eu",
		Backend:              "auto",
		LegacyPasswordDigest: "0123456789ABCDEF0123456789ABCDEF",
		V2PasswordHash:       "0123456789abcdef0123456789abcdef",
		PlusAPIBase:          plus.URL,
		V2APIBase:            v2.URL,
	}, Session{APIBase: legacy.URL})
	sess, err := c.Login(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sess.Backend != "v2" || sess.Token != "v2tok" {
		t.Fatalf("session = %+v", sess)
	}
}

func TestV2WeightPaginationAndDetail(t *testing.T) {
	var listBodies []map[string]any
	var detailIDs []any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/app/account/getInfo":
			_, _ = w.Write([]byte(`{"code":0,"data":{"accountId":42,"activeAccountUserId":7}}`))
		case "/api/app/account/user/getList", "/api/app/device/getList":
			_, _ = w.Write([]byte(`{"code":0,"data":{"list":[]}}`))
		case "/api/app/module/weight/measureRecord/getList":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			where, _ := body["where"].(map[string]any)
			if ids, ok := where["recordIds"]; ok {
				detailIDs = ids.([]any)
				_, _ = w.Write([]byte(`{"code":0,"data":{"list":[
					{"recordId":"w1","accountUserId":7,"dataAt":1756000000000,"weight":72.5,
					 "bodyCompositionInfo":{"bodyFat":18.2,"muscle":40.1,"bmi":23.1},
					 "segmentInfo":{"leftArmFat":1.1,"rightArmFat":1.2},"hrInfo":{"heartRate":62}},
					{"recordId":"w2","accountUserId":7,"dataAt":1756090000000,"weight":71.9,
					 "bodyCompositionInfo":{"bodyFat":17.9}}
				]}}`))
				return
			}
			listBodies = append(listBodies, body)
			page := body["page"].(map[string]any)["current"].(float64)
			if page == 1 {
				_, _ = w.Write([]byte(`{"code":0,"data":{"list":[{"recordId":"w1","accountUserId":7,"dataAt":1756000000000,"weight":72.5}],"page":{"current":1,"pages":2}}}`))
			} else {
				_, _ = w.Write([]byte(`{"code":0,"data":{"list":[{"recordId":"w2","accountUserId":7,"dataAt":1756090000000,"weight":71.9}],"page":{"current":2,"pages":2}}}`))
			}
		default:
			_, _ = w.Write([]byte(`{"code":0,"data":{"list":[]}}`))
		}
	}))
	defer srv.Close()

	c := NewClient(httpx.New(), Credentials{Region: "eu", Backend: "v2"}, Session{
		Backend: "v2", APIBase: srv.URL, Token: "tok", ClientID: "client",
	})
	snap, _, err := c.syncV2(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Measurements) != 2 {
		t.Fatalf("measurements = %d", len(snap.Measurements))
	}
	if len(listBodies) != 2 {
		t.Fatalf("list calls = %d", len(listBodies))
	}
	where := listBodies[0]["where"].(map[string]any)
	if len(where) != 0 {
		t.Fatalf("where = %#v", where)
	}
	order := listBodies[0]["orderBy"].(map[string]any)
	if order["dataAt"] != "desc" {
		t.Fatalf("orderBy = %#v", order)
	}
	if len(detailIDs) != 2 {
		t.Fatalf("detail ids = %#v", detailIDs)
	}
	m := snap.Measurements[0]
	if m.BodyFatPct != 18.2 || m.HeartRate != 62 || m.Segmental["left_arm_fat"] != 1.1 {
		t.Fatalf("measurement = %+v", m)
	}
}

func TestV2ListEmptyEnvelopeHasNoCycle(t *testing.T) {
	data := map[string]any{"list": []any{}, "page": map[string]any{"current": 1}}
	if rows := v2List(data); len(rows) != 0 {
		t.Fatalf("rows = %v", rows)
	}
}

func TestV2ListShapes(t *testing.T) {
	tests := []struct {
		name string
		in   map[string]any
		want int
	}{
		{"nil", nil, 0},
		{"records", map[string]any{"records": []any{map[string]any{"a": 1}}}, 1},
		{"items", map[string]any{"items": map[string]any{"a": 1}}, 1},
		{"data rows as strings", map[string]any{"data": []any{`{"a":1}`}}, 1},
		{"paged without rows", map[string]any{"page": 1}, 0},
		{"bare row", map[string]any{"a": 1, "b": 2}, 1},
		{"too many keys", map[string]any{"a": 1, "b": 2, "c": 3, "d": 4}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := len(v2List(tt.in)); got != tt.want {
				t.Fatalf("v2List = %d rows, want %d", got, tt.want)
			}
		})
	}
}

func TestPlusFallbackClassification(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"not api error", errors.New("network"), false},
		{"legacy error", &APIError{Backend: "legacy", Code: 11000}, false},
		{"migration code", &APIError{Backend: "plus", Code: 11000}, true},
		{"frozen code", &APIError{Backend: "plus", Code: 11022}, true},
		{"message not exist", &APIError{Backend: "plus", Code: 1, Message: "Account does Not Exist"}, true},
		{"message migrated", &APIError{Backend: "plus", Code: 1, Message: "migrated to 2.0"}, true},
		{"wrapped", fmt.Errorf("login: %w", &APIError{Backend: "plus", Code: 11010}), true},
		{"unrelated plus error", &APIError{Backend: "plus", Code: 500, Message: "busy"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Client{}
			if got := c.plusFallback(tt.err); got != tt.want {
				t.Fatalf("plusFallback(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestSnakeCase(t *testing.T) {
	tests := []struct{ in, want string }{
		{"bodyFatPct", "body_fat_pct"},
		{"BMI", "bmi"},
		{"already_snake", "already_snake"},
		{"userID", "user_id"},
		{"A", "a"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := snakeCase(tt.in); got != tt.want {
				t.Fatalf("snakeCase(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

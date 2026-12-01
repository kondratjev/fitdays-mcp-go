package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kondratjev/fitdays-mcp-go/internal/config"
)

func TestAnalysisRequiresRecordID(t *testing.T) {
	_, err := testServer(testConfig(t)).Analysis(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "record id is required") {
		t.Fatalf("error = %v", err)
	}
}

func TestAnalysisUnknownProfile(t *testing.T) {
	_, err := testServer(testConfig(t)).Analysis(context.Background(), "w1")
	if err == nil || !strings.Contains(err.Error(), `unknown profile "default"`) {
		t.Fatalf("error = %v", err)
	}
}

func TestAnalysisCachesError(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"code":500,"message":"analysis boom"}`)
	}))
	defer srv.Close()
	t.Setenv("FITDAYS_API_BASE", srv.URL)
	cfg := testConfig(t)
	cfg.PutProfile("default", config.Profile{
		Email: "u@example.com", ResolvedBackend: "v2", Token: "tok", APIBase: srv.URL, V2PasswordHash: "x",
	})
	s := testServer(cfg)

	for attempt := range 2 {
		_, err := s.Analysis(context.Background(), "w1")
		if err == nil || !strings.Contains(err.Error(), "analysis boom") {
			t.Fatalf("attempt %d error = %v", attempt, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("analysis calls = %d, want cached error", calls.Load())
	}
}

func TestCachedAnalysisTTL(t *testing.T) {
	tests := []struct {
		name    string
		entry   analysisCacheEntry
		ok      bool
		wantErr string
	}{
		{"fresh success", analysisCacheEntry{data: map[string]any{"a": 1}, at: time.Now()}, true, ""},
		{"stale success", analysisCacheEntry{data: map[string]any{"a": 1}, at: time.Now().Add(-analysisCacheTTL)}, false, ""},
		{"fresh error", analysisCacheEntry{err: "boom", at: time.Now().Add(-time.Minute)}, true, "boom"},
		{"stale error", analysisCacheEntry{err: "boom", at: time.Now().Add(-analysisErrorTTL)}, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := testServer(testConfig(t))
			s.analyses["default|w1"] = tt.entry
			data, err, ok := s.cachedAnalysis("default|w1")
			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v", ok, tt.ok)
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ok && data["a"] != 1 {
				t.Fatalf("data = %v", data)
			}
		})
	}
}

func TestStoreAnalysisEvictsOldest(t *testing.T) {
	s := testServer(testConfig(t))
	base := time.Now().Add(-time.Hour)
	for i := range maxAnalysisEntries {
		s.analyses[fmt.Sprintf("default|%d", i)] = analysisCacheEntry{at: base.Add(time.Duration(i) * time.Second)}
	}
	s.storeAnalysis("default|new", map[string]any{"fresh": true}, nil)

	if len(s.analyses) != maxAnalysisEntries {
		t.Fatalf("entries = %d, want %d", len(s.analyses), maxAnalysisEntries)
	}
	if _, ok := s.analyses["default|0"]; ok {
		t.Fatal("oldest entry was not evicted")
	}
	if _, ok := s.analyses["default|new"]; !ok {
		t.Fatal("new entry missing")
	}

	s.storeAnalysis("default|new", map[string]any{"fresh": false}, nil)
	if len(s.analyses) != maxAnalysisEntries {
		t.Fatalf("replacing existing key changed size to %d", len(s.analyses))
	}
	if _, ok := s.analyses["default|1"]; !ok {
		t.Fatal("replacing existing key evicted another entry")
	}
}

func TestClearCachesOnlyMatchingProfile(t *testing.T) {
	s := testServer(testConfig(t))
	for _, key := range []string{"a|x", "ab|y", "b|z"} {
		s.analyses[key] = analysisCacheEntry{at: time.Now()}
	}
	s.clear("a")

	if _, ok := s.analyses["a|x"]; ok {
		t.Fatal("profile a cache not cleared")
	}
	if _, ok := s.analyses["ab|y"]; !ok {
		t.Fatal("profile ab cache cleared by prefix collision")
	}
	if _, ok := s.analyses["b|z"]; !ok {
		t.Fatal("profile b cache cleared")
	}
}

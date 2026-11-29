package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewDefaults(t *testing.T) {
	c := New()
	if c.MaxAttempts != 3 || c.RetryDelay != 500*time.Millisecond {
		t.Fatalf("attempts=%d delay=%s", c.MaxAttempts, c.RetryDelay)
	}
	if c.HTTP.Timeout != 20*time.Second {
		t.Fatalf("timeout=%s", c.HTTP.Timeout)
	}
	req, _ := http.NewRequest(http.MethodGet, "http://example.com", nil)
	if err := c.HTTP.CheckRedirect(req, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("CheckRedirect() = %v, want ErrUseLastResponse", err)
	}
}

func TestPostJSONRetries5xx(t *testing.T) {
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if count.Add(1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := New()
	c.RetryDelay = time.Millisecond
	status, raw, err := c.PostJSON(context.Background(), srv.URL, map[string]string{"a": "b"}, nil)
	if err != nil {
		t.Fatalf("PostJSON() error = %v", err)
	}
	if status != http.StatusOK || count.Load() != 3 {
		t.Fatalf("status=%d attempts=%d", status, count.Load())
	}
	var got map[string]bool
	if err := json.Unmarshal(raw, &got); err != nil || !got["ok"] {
		t.Fatalf("raw=%s err=%v", raw, err)
	}
}

func TestPostJSONDoesNotRetry4xx(t *testing.T) {
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	c := New()
	c.RetryDelay = time.Millisecond
	status, _, err := c.PostJSON(context.Background(), srv.URL, map[string]string{}, nil)
	if err != nil || status != http.StatusBadRequest || count.Load() != 1 {
		t.Fatalf("status=%d attempts=%d err=%v", status, count.Load(), err)
	}
}

func TestPostJSONTimeoutRetries(t *testing.T) {
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		time.Sleep(100 * time.Millisecond)
	}))
	defer srv.Close()

	c := New()
	c.HTTP.Timeout = 20 * time.Millisecond
	c.RetryDelay = time.Millisecond
	_, _, err := c.PostJSON(context.Background(), srv.URL, map[string]string{}, nil)
	if err == nil {
		t.Fatal("PostJSON() error = nil, want timeout")
	}
	if count.Load() != 3 {
		t.Fatalf("attempts=%d, want 3", count.Load())
	}
}

func TestPostJSONResendsBody(t *testing.T) {
	var count atomic.Int32
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if count.Add(1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New()
	c.RetryDelay = time.Millisecond
	status, _, err := c.PostJSON(context.Background(), srv.URL, map[string]string{"hello": "world"}, nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("status=%d err=%v", status, err)
	}
	if len(bodies) != 2 {
		t.Fatalf("bodies=%d, want 2", len(bodies))
	}
	for _, b := range bodies {
		if strings.TrimSpace(b) != `{"hello":"world"}` {
			t.Fatalf("body=%q", b)
		}
	}
}

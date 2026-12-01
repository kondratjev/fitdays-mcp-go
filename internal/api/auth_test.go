package api

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/kondratjev/fitdays-mcp-go/internal/config"
)

func TestSetupValidation(t *testing.T) {
	tests := []struct {
		name string
		in   SetupInput
		want string
	}{
		{"missing email", SetupInput{Password: "pw"}, "email and password are required"},
		{"blank email", SetupInput{Email: "  ", Password: "pw"}, "email and password are required"},
		{"missing password", SetupInput{Email: "u@example.com"}, "email and password are required"},
		{"unsupported region", SetupInput{Email: "u@example.com", Password: "pw", Region: "mars"}, `unsupported region "mars"`},
		{"unsupported backend", SetupInput{Email: "u@example.com", Password: "pw", Backend: "soap"}, `unsupported backend "soap"`},
		{"global legacy", SetupInput{Email: "u@example.com", Password: "pw", Region: "global", Backend: "legacy"}, "global region is FitDays+ only"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := testServer(testConfig(t)).Setup(context.Background(), "default", tt.in)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestSetupUsesContextProfileName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(w, map[string]any{"token": "tok", "uid": 1})
	}))
	defer srv.Close()
	t.Setenv("FITDAYS_API_BASE", srv.URL+"/api")
	cfg := testConfig(t)
	s := testServer(cfg)

	ctx := WithUser(context.Background(), "alice")
	p, err := s.Setup(ctx, "  ", SetupInput{Email: "a@example.com", Password: "pw", Backend: "legacy"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GetProfile("alice") == nil || cfg.GetProfile("default") != nil {
		t.Fatalf("profiles = %v", cfg.Profiles)
	}
	if p.Email != "a@example.com" {
		t.Fatalf("profile = %+v", p)
	}
}

func TestSetupDefaultsFromConfig(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(w, map[string]any{"token": "tok", "uid": 1})
	}))
	defer srv.Close()
	t.Setenv("FITDAYS_API_BASE", srv.URL+"/api")
	cfg := testConfig(t)
	cfg.Region = "us"
	cfg.Backend = "legacy"
	s := testServer(cfg)

	p, err := s.Setup(context.Background(), "default", SetupInput{Email: "u@example.com", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if p.ResolvedBackend != "legacy" || cfg.Region != "us" || cfg.Backend != "legacy" {
		t.Fatalf("profile = %+v, cfg = %+v", p, cfg)
	}
}

func TestSetupLoginFailureDoesNotPersist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":401,"message":"bad credentials"}`))
	}))
	defer srv.Close()
	t.Setenv("FITDAYS_API_BASE", srv.URL+"/api")
	cfg := testConfig(t)
	s := testServer(cfg)

	_, err := s.Setup(context.Background(), "default", SetupInput{
		Email: "u@example.com", Password: "pw", Region: "eu", Backend: "legacy",
	})
	if err == nil || !strings.Contains(err.Error(), "bad credentials") {
		t.Fatalf("error = %v", err)
	}
	if cfg.GetProfile("default") != nil {
		t.Fatal("failed setup persisted a profile")
	}
	if _, statErr := os.Stat(cfg.Path()); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("config written on failed setup: %v", statErr)
	}
}

func TestSetupPreservesPlusClientID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(w, map[string]any{"token": "tok", "uid": 1})
	}))
	defer srv.Close()
	t.Setenv("FITDAYS_API_BASE", srv.URL+"/api")
	cfg := testConfig(t)
	cfg.PutProfile("default", config.Profile{PlusClientID: "keep-me"})
	s := testServer(cfg)

	p, err := s.Setup(context.Background(), "default", SetupInput{
		Email: "u@example.com", Password: "pw", Backend: "legacy",
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.PlusClientID != "keep-me" {
		t.Fatalf("plus client id = %q, want preserved", p.PlusClientID)
	}
}

func TestAuthStatusHints(t *testing.T) {
	tests := []struct {
		name       string
		profile    *config.Profile
		lastErr    string
		wantHint   string
		wantToken  bool
		wantConfig bool
		wantBack   string
	}{
		{
			name:     "no credentials",
			wantHint: "No credentials",
			wantBack: "auto",
		},
		{
			name:       "configured without token",
			profile:    &config.Profile{Email: "u@example.com", V2PasswordHash: "h"},
			wantHint:   "no token",
			wantBack:   "auto",
			wantConfig: true,
		},
		{
			name:       "configured with token",
			profile:    &config.Profile{Email: "u@example.com", PlusAccessCode: "c", ResolvedBackend: "plus", Token: "t"},
			lastErr:    "sync failed",
			wantToken:  true,
			wantConfig: true,
			wantBack:   "plus",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := testConfig(t)
			if tt.profile != nil {
				cfg.PutProfile("default", *tt.profile)
			}
			s := testServer(cfg)
			if tt.lastErr != "" {
				s.state("default").lastErr = tt.lastErr
			}
			status := s.AuthStatus(context.Background())
			if status.Configured != tt.wantConfig || status.TokenPresent != tt.wantToken {
				t.Fatalf("status = %+v", status)
			}
			if status.Backend != tt.wantBack {
				t.Fatalf("backend = %q, want %q", status.Backend, tt.wantBack)
			}
			if tt.wantHint == "" && status.Hint != "" {
				t.Fatalf("unexpected hint %q", status.Hint)
			}
			if tt.wantHint != "" && !strings.Contains(status.Hint, tt.wantHint) {
				t.Fatalf("hint = %q, want %q", status.Hint, tt.wantHint)
			}
			if status.LastError != tt.lastErr {
				t.Fatalf("last error = %q, want %q", status.LastError, tt.lastErr)
			}
		})
	}
}

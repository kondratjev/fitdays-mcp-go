package main

import (
	"strings"
	"testing"

	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"
)

func TestProbeCredentialsRequiresEnv(t *testing.T) {
	tests := []struct {
		name     string
		email    string
		password string
	}{
		{"missing both", "", ""},
		{"missing email", "", "pw"},
		{"missing password", "u@example.com", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FITDAYS_EMAIL", tt.email)
			t.Setenv("FITDAYS_PASSWORD", tt.password)
			if _, _, err := probeCredentials(); err == nil || !strings.Contains(err.Error(), "required") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestProbeCredentialsBackends(t *testing.T) {
	tests := []struct {
		name       string
		backend    string
		region     string
		apiBase    string
		wantRegion string
		wantBack   string
		wantLegacy bool
		wantPlus   bool
		wantV2     bool
	}{
		{"defaults", "", "", "", "eu", "auto", true, true, true},
		{"legacy", "legacy", "us", "", "us", "legacy", true, false, false},
		{"plus", "plus", "global", "http://example.test", "global", "plus", false, true, false},
		{"v2", "v2", "cn", "", "cn", "v2", true, true, true},
		{"auto", "auto", "eu", "", "eu", "auto", true, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FITDAYS_EMAIL", "u@example.com")
			t.Setenv("FITDAYS_PASSWORD", "pw")
			t.Setenv("FITDAYS_REGION", tt.region)
			t.Setenv("FITDAYS_BACKEND", tt.backend)
			t.Setenv("FITDAYS_API_BASE", tt.apiBase)

			creds, sess, err := probeCredentials()
			if err != nil {
				t.Fatal(err)
			}
			if creds.Email != "u@example.com" || creds.Region != tt.wantRegion || creds.Backend != tt.wantBack {
				t.Fatalf("creds = %+v", creds)
			}
			code, sign := fitdays.PlusPasswordDigests("pw")
			checks := []struct {
				name string
				got  string
				want string
			}{
				{"legacy", creds.LegacyPasswordDigest, wantString(tt.wantLegacy, fitdays.LegacyPasswordDigest("pw"))},
				{"plus code", creds.PlusAccessCode, wantString(tt.wantPlus, code)},
				{"plus sign", creds.PlusAccessSign, wantString(tt.wantPlus, sign)},
				{"v2", creds.V2PasswordHash, wantString(tt.wantV2, fitdays.V2PasswordHash("pw"))},
			}
			for _, c := range checks {
				if c.got != c.want {
					t.Fatalf("%s digest = %q, want %q", c.name, c.got, c.want)
				}
			}
			if creds.PlusAPIBase != tt.apiBase || sess.APIBase != tt.apiBase {
				t.Fatalf("api base = %q/%q, want %q", creds.PlusAPIBase, sess.APIBase, tt.apiBase)
			}
		})
	}
}

func TestEnvOr(t *testing.T) {
	t.Setenv("FITDAYS_TEST_VALUE", "set")
	if got := envOr("FITDAYS_TEST_VALUE", "fallback"); got != "set" {
		t.Fatalf("envOr = %q", got)
	}
	t.Setenv("FITDAYS_TEST_VALUE", "")
	if got := envOr("FITDAYS_TEST_VALUE", "fallback"); got != "fallback" {
		t.Fatalf("envOr = %q", got)
	}
}

func wantString(enabled bool, value string) string {
	if !enabled {
		return ""
	}
	return value
}

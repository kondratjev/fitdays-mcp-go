package api

import (
	"strings"
	"testing"
)

func TestRedactCaseInsensitiveKeys(t *testing.T) {
	redacted := Redact(map[string]any{
		"Token":         "t",
		"PASSWORD":      "p",
		"Authorization": "a",
		"refreshToken":  "r",
		"keep":          1,
	}).(map[string]any)

	for _, key := range []string{"Token", "PASSWORD", "Authorization", "refreshToken"} {
		if _, ok := redacted[key]; ok {
			t.Fatalf("%s not redacted: %v", key, redacted)
		}
	}
	if redacted["keep"] != float64(1) {
		t.Fatalf("non-secret key dropped: %v", redacted)
	}
}

func TestRedactUnsupportedValues(t *testing.T) {
	ch := make(chan int)
	got, ok := Redact(ch).(chan int)
	if !ok || got != ch {
		t.Fatalf("Redact(chan) = %v, want original value", got)
	}
	if Redact(nil) != nil {
		t.Fatal("Redact(nil) != nil")
	}
}

func TestToolResultMarshalError(t *testing.T) {
	if _, _, err := ToolResult(make(chan int), false); err == nil || !strings.Contains(err.Error(), "encode result") {
		t.Fatalf("error = %v", err)
	}
}

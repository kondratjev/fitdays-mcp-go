package fitdays

import (
	"regexp"
	"testing"
)

func TestLegacySigningVector(t *testing.T) {
	got := SignLegacy(map[string]string{
		"app_ver":      "1.27.6",
		"client_id":    "0123456789ABCDEF0123456789ABCDEF",
		"country":      "US",
		"device_model": "AndroidSDKbuiltforarm64-6.0",
		"language":     "en",
		"os_type":      "0",
		"request_id":   "abcdefabcdefabcdefabcdefabcdefab",
		"source":       "0",
		"timestamp":    "1756000000",
		"token":        "tok~en/+*",
		"uid":          "123",
	})
	if want := "36b8347ac186ffe43bdedfbb4c1e1bd9"; got != want {
		t.Fatalf("SignLegacy() = %s, want %s", got, want)
	}
}

func TestPlusSigningVector(t *testing.T) {
	got := SignPlus(map[string]string{
		"account-id":   "42",
		"app-ver":      "1.14.4",
		"client-id":    "0123456789abcdef0123456789abcdef",
		"country":      "US",
		"device-model": "AndroidSDKbuiltforarm64-6.0",
		"package-name": "cn.icomon.fitdayspro",
		"request-id":   "abcdefabcdefabcdefabcdefabcdefab",
		"timestamp":    "1756000000",
		"token":        "tok~en/+*",
		"user-agent":   "FitdaysPlus-1.14.4",
	})
	if want := "025be9c4ad7d52aae83eb8d36924c52b"; got != want {
		t.Fatalf("SignPlus() = %s, want %s", got, want)
	}
}

func TestV2PasswordHash(t *testing.T) {
	if got := V2PasswordHash("secret"); got != "DA7E206F72183441EE0F910074EE480F" {
		t.Fatalf("V2PasswordHash = %q", got)
	}
}

func TestLegacyPasswordDigest(t *testing.T) {
	if got, want := LegacyPasswordDigest("p@ss word~/*"), "333F9EED3E7044DDF99822C690CEAE2F"; got != want {
		t.Fatalf("LegacyPasswordDigest() = %s, want %s", got, want)
	}
}

func TestPlusPasswordDigests(t *testing.T) {
	const password = "p@ss word~/*"
	code, sign := PlusPasswordDigests(password)
	if code != "9b046258bd7c81f8a8a652c60590083c" || sign != "e746b20a65d517ee554add72464cbb44" {
		t.Fatalf("code=%s sign=%s", code, sign)
	}
}

func TestJavaURLEncode(t *testing.T) {
	cases := map[string]string{
		"p@ss word~/*": "p%40ss+word%7E%2F*",
		"plain-._*":    "plain-._*",
		"a/b~c d*e":    "a%2Fb%7Ec+d*e",
	}
	for in, want := range cases {
		if got := JavaURLEncode(in); got != want {
			t.Fatalf("JavaURLEncode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIDShapes(t *testing.T) {
	if !regexp.MustCompile(`^[0-9A-F]{32}$`).MatchString(NewClientID()) {
		t.Fatal("NewClientID() is not 32 uppercase hex chars")
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(NewRequestID()) {
		t.Fatal("NewRequestID() is not 32 lowercase hex chars")
	}
}

package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"
)

func TestLoadDefaultsOnMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Region != "eu" || c.Backend != "auto" || c.SyncDays != 2200 {
		t.Fatalf("defaults: region=%q backend=%q syncDays=%d", c.Region, c.Backend, c.SyncDays)
	}
	if c.Profiles == nil {
		t.Fatal("Profiles is nil")
	}
}

func TestSaveRoundTripAndModes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "config.json")
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	c.Region = "us"
	c.Backend = "plus"
	c.SyncDays = 30
	c.PutProfile("default", Profile{
		Email:                "a@example.com",
		LegacyPasswordDigest: "ABC",
		PlusAccessCode:       "code",
		PlusAccessSign:       "sign",
		PlusClientID:         "client",
		Token:                "token",
		UID:                  1,
		ActiveSUID:           2,
	})
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("file mode = %o, want 600", got)
	}
	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Fatalf("dir mode = %o, want 700", got)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Region != "us" || got.Backend != "plus" || got.SyncDays != 30 {
		t.Fatalf("round trip: %+v", got)
	}
	p := got.GetProfile("default")
	if p == nil || p.Email != "a@example.com" || p.PlusClientID != "client" {
		t.Fatalf("profile = %+v", p)
	}
}

func TestSaveTightensExistingConfigDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".fitdays-mcp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	c, err := Load(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Fatalf("dir mode = %o, want 700", got)
	}
}

func TestSaveLeavesExistingCustomParentMode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shared")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	c, err := Load(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o750 {
		t.Fatalf("custom parent mode = %o, want 750", got)
	}
}

func TestSaveRejectsWritableCustomParent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shared")
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	c, err := Load(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Save(); err == nil || !strings.Contains(err.Error(), "writable") {
		t.Fatalf("Save error = %v, want writable-directory error", err)
	}
}

func TestLoadRejectsExposedConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "permissions") {
		t.Fatalf("Load error = %v, want permissions error", err)
	}
}

func TestLoadRejectsWritableConfigParent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shared")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"region":"eu"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "writable") {
		t.Fatalf("Load error = %v, want writable-directory error", err)
	}
}

func TestSavePreservesUnknownTopLevelKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"future":{"x":1},"region":"us"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	var future map[string]int
	if err := json.Unmarshal(raw["future"], &future); err != nil {
		t.Fatal(err)
	}
	if future["x"] != 1 {
		t.Fatalf("future = %s", raw["future"])
	}
}

func TestResolveEnvOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("FITDAYS_CONFIG", path)
	t.Setenv("FITDAYS_REGION", "us")
	t.Setenv("FITDAYS_BACKEND", "plus")
	t.Setenv("FITDAYS_SYNC_DAYS", "30")

	c, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if c.Path() != path || c.Region != "us" || c.Backend != "plus" || c.SyncDays != 30 {
		t.Fatalf("resolved: path=%q region=%q backend=%q days=%d", c.Path(), c.Region, c.Backend, c.SyncDays)
	}
}

func TestResolveEnvCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("FITDAYS_CONFIG", path)
	t.Setenv("FITDAYS_EMAIL", "a@example.com")
	t.Setenv("FITDAYS_PASSWORD", "p@ss word~/*")

	c, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	p := c.GetProfile("default")
	if p == nil {
		t.Fatal("default profile missing")
	}
	if p.Email != "a@example.com" {
		t.Fatalf("email = %q", p.Email)
	}
	if p.V2PasswordHash != fitdays.V2PasswordHash("p@ss word~/*") {
		t.Fatalf("v2 hash = %q", p.V2PasswordHash)
	}
	if p.LegacyPasswordDigest != fitdays.LegacyPasswordDigest("p@ss word~/*") {
		t.Fatal("legacy digest mismatch")
	}
	code, sign := fitdays.PlusPasswordDigests("p@ss word~/*")
	if p.PlusAccessCode != code || p.PlusAccessSign != sign {
		t.Fatal("plus digests mismatch")
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "p@ss word~/*") {
		t.Fatal("plaintext password written to disk")
	}
}

func TestConfigEncryptsSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("FITDAYS_CONFIG_KEY", "test-key")
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	c.PutProfile("default", Profile{Email: "user@example.com", LegacyPasswordDigest: "secret-digest-value", Token: "secret-token-value"})
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "secret-digest-value") || strings.Contains(string(data), "secret-token-value") || !strings.Contains(string(data), sealedPrefix) {
		t.Fatalf("secrets were not encrypted: %s", data)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	profile := loaded.GetProfile("default")
	if profile == nil || profile.LegacyPasswordDigest != "secret-digest-value" || profile.Token != "secret-token-value" {
		t.Fatalf("profile = %+v", profile)
	}
}

func TestEncryptedConfigRequiresKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("FITDAYS_CONFIG_KEY", "test-key")
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	c.PutProfile("default", Profile{Email: "user@example.com", Token: "token"})
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FITDAYS_CONFIG_KEY", "")
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "FITDAYS_CONFIG_KEY") {
		t.Fatalf("Load error = %v, want key error", err)
	}
}

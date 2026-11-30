package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"
)

// Profile is one FitDays account. Digests are password-equivalent.
type Profile struct {
	Email                string `json:"email,omitempty"`
	LegacyPasswordDigest string `json:"legacyPasswordDigest,omitempty"`
	V2PasswordHash       string `json:"v2PasswordHash,omitempty"`
	PlusAccessCode       string `json:"plusAccessCode,omitempty"`
	PlusAccessSign       string `json:"plusAccessSign,omitempty"`
	PlusClientID         string `json:"plusClientId,omitempty"`
	ResolvedBackend      string `json:"resolvedBackend,omitempty"`
	Token                string `json:"token,omitempty"`
	RefreshToken         string `json:"refreshToken,omitempty"`
	AccountID            string `json:"accountId,omitempty"`
	APIBase              string `json:"apiBase,omitempty"`
	UID                  int64  `json:"uid,omitempty"`
	ActiveSUID           int64  `json:"activeSuid,omitempty"`
}

// Config is the on-disk configuration. Unknown top-level keys are preserved.
type Config struct {
	Region   string             `json:"region"`
	Backend  string             `json:"backend"`
	SyncDays int                `json:"syncDays"`
	Profiles map[string]Profile `json:"profiles"`

	path string
	key  []byte
	raw  map[string]json.RawMessage
	mu   sync.Mutex
}

// Load reads path, returning defaults when it does not exist. Environment
// overrides are applied by Resolve, not here.
func Load(path string) (*Config, error) {
	key, err := configKey()
	if err != nil {
		return nil, err
	}
	c := &Config{
		Region:   "eu",
		Backend:  "auto",
		SyncDays: 2200,
		Profiles: map[string]Profile{},
		path:     path,
		key:      key,
		raw:      map[string]json.RawMessage{},
	}
	if err := checkPermissions(path); err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &c.raw); err != nil {
		return nil, err
	}

	disk := struct {
		Region   string             `json:"region"`
		Backend  string             `json:"backend"`
		SyncDays int                `json:"syncDays"`
		Profiles map[string]Profile `json:"profiles"`
	}{Region: c.Region, Backend: c.Backend, SyncDays: c.SyncDays, Profiles: c.Profiles}
	if err := json.Unmarshal(data, &disk); err != nil {
		return nil, err
	}
	c.Region, c.Backend, c.SyncDays, c.Profiles = disk.Region, disk.Backend, disk.SyncDays, disk.Profiles
	if c.Region == "" {
		c.Region = "eu"
	}
	if c.Backend == "" {
		c.Backend = "auto"
	}
	if c.SyncDays <= 0 {
		c.SyncDays = 2200
	}
	if c.Profiles == nil {
		c.Profiles = map[string]Profile{}
	}
	for name, profile := range c.Profiles {
		opened, err := openProfile(profile, c.key)
		if err != nil {
			return nil, fmt.Errorf("decrypt profile %q: %w", name, err)
		}
		c.Profiles[name] = opened
	}
	return c, nil
}

// Resolve loads the default path (or FITDAYS_CONFIG) and applies env overrides.
func Resolve() (*Config, error) {
	path := os.Getenv("FITDAYS_CONFIG")
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("fitdays: home directory: %w", err)
		}
		path = filepath.Join(home, ".fitdays-mcp", "config.json")
	}

	c, err := Load(path)
	if err != nil {
		return nil, err
	}
	if v := os.Getenv("FITDAYS_REGION"); v != "" {
		c.Region = strings.ToLower(v)
	}
	if v := os.Getenv("FITDAYS_BACKEND"); v != "" {
		c.Backend = strings.ToLower(v)
	}
	if v := os.Getenv("FITDAYS_SYNC_DAYS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("fitdays: invalid FITDAYS_SYNC_DAYS %q", v)
		}
		c.SyncDays = n
	}
	if base := os.Getenv("FITDAYS_API_BASE"); base != "" {
		p := c.GetProfile("default")
		if p == nil {
			p = &Profile{}
		}
		p.APIBase = base
		c.PutProfile("default", *p)
	}

	email, password := os.Getenv("FITDAYS_EMAIL"), os.Getenv("FITDAYS_PASSWORD")
	if email != "" && password != "" {
		p := c.GetProfile("default")
		if p == nil {
			p = &Profile{}
		}
		p.Email = email
		p.LegacyPasswordDigest = fitdays.LegacyPasswordDigest(password)
		p.V2PasswordHash = fitdays.V2PasswordHash(password)
		p.PlusAccessCode, p.PlusAccessSign = fitdays.PlusPasswordDigests(password)
		c.PutProfile("default", *p)
	}
	return c, nil
}

// checkPermissions refuses to read a config that another local user could
// read, replace, or race. The file holds password-equivalent digests and tokens.
func checkPermissions(path string) error {
	if runtime.GOOS == "windows" {
		// Windows file modes are not POSIX permissions; ACLs govern access.
		return nil
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("config file %s permissions %o expose secrets; chmod 600", path, info.Mode().Perm())
	}
	dir := filepath.Dir(path)
	dirInfo, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if dirInfo.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("config directory %s is group/world writable; use a private directory", dir)
	}
	return nil
}

// Save writes the config atomically with 0600 permissions, preserving unknown
// top-level keys.
func (c *Config) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.raw == nil {
		c.raw = map[string]json.RawMessage{}
	}
	if c.Profiles == nil {
		c.Profiles = map[string]Profile{}
	}
	profiles := make(map[string]Profile, len(c.Profiles))
	for name, profile := range c.Profiles {
		sealed, err := sealProfile(profile, c.key)
		if err != nil {
			return fmt.Errorf("encrypt profile %q: %w", name, err)
		}
		profiles[name] = sealed
	}
	for key, value := range map[string]any{
		"region":   c.Region,
		"backend":  c.Backend,
		"syncDays": c.SyncDays,
		"profiles": profiles,
	} {
		b, err := json.Marshal(value)
		if err != nil {
			return err
		}
		c.raw[key] = b
	}

	data, err := json.MarshalIndent(c.raw, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(c.path)
	info, statErr := os.Stat(dir)
	created := errors.Is(statErr, os.ErrNotExist)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Only tighten a directory we created or our own .fitdays-mcp directory.
	// An existing custom parent must not be group/world writable, otherwise
	// another local user could replace the 0600 config file; never chmod an
	// arbitrary shared parent such as /tmp.
	if created || filepath.Base(dir) == ".fitdays-mcp" {
		if err := os.Chmod(dir, 0o700); err != nil {
			return err
		}
	} else if statErr != nil {
		return fmt.Errorf("inspect config directory %s: %w", dir, statErr)
	} else if runtime.GOOS != "windows" && info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("config directory %s is group/world writable; use a private directory", dir)
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, c.path)
}

// Path returns the config file path used by Load/Resolve.
func (c *Config) Path() string { return c.path }

// GetProfile returns a copy of the named profile, or nil.
func (c *Config) GetProfile(name string) *Profile {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.Profiles[name]
	if !ok {
		return nil
	}
	return &p
}

// PutProfile stores the named profile.
func (c *Config) PutProfile(name string, p Profile) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Profiles == nil {
		c.Profiles = map[string]Profile{}
	}
	c.Profiles[name] = p
}

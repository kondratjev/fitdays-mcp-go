package api

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/kondratjev/fitdays-mcp-go/internal/config"
	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"
	"github.com/kondratjev/fitdays-mcp-go/internal/httpx"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sync/singleflight"
)

const (
	defaultCacheTTL    = 5 * time.Minute
	analysisCacheTTL   = 24 * time.Hour
	analysisErrorTTL   = 10 * time.Minute
	maxAnalysisEntries = 512
)

// SetupInput is the user-supplied credential payload.
type SetupInput struct {
	Email    string
	Password string
	Region   string
	Backend  string
}

// AuthStatus is a network-free summary of the active profile.
type AuthStatus struct {
	Configured      bool   `json:"configured"`
	Profile         string `json:"profile"`
	Backend         string `json:"backend"`
	Region          string `json:"region"`
	TokenPresent    bool   `json:"token_present"`
	CacheAgeSeconds int64  `json:"cache_age_seconds"`
	LastError       string `json:"last_error,omitempty"`
	ConfigPath      string `json:"config_path"`
	Hint            string `json:"hint,omitempty"`
}

// Server owns configuration and per-profile API sessions.
type Server struct {
	mcp      *mcp.Server
	cfg      *config.Config
	http     *httpx.Client
	cacheTTL time.Duration

	mu     sync.Mutex
	states map[string]*accountState
	cfgMu  sync.Mutex

	analysisMu sync.Mutex
	analyses   map[string]analysisCacheEntry
}

type analysisCacheEntry struct {
	data map[string]any
	err  string
	at   time.Time
}

type accountState struct {
	mu        sync.Mutex
	profileMu sync.Mutex
	snapshot  *fitdays.Snapshot
	fetchedAt time.Time
	lastErr   string
	group     singleflight.Group
}

type ctxUserKey struct{}

// New loads the default configuration and returns a server.
func New(ms *mcp.Server) (*Server, error) {
	cfg, err := config.Resolve()
	if err != nil {
		return nil, err
	}
	return NewWithConfig(ms, cfg), nil
}

// NewWithConfig builds a server with an explicit configuration.
func NewWithConfig(ms *mcp.Server, cfg *config.Config) *Server {
	if cfg == nil {
		cfg = &config.Config{Region: "eu", Backend: "auto", SyncDays: 2200, Profiles: map[string]config.Profile{}}
	}
	ttl := defaultCacheTTL
	if raw := strings.TrimSpace(os.Getenv("FITDAYS_CACHE_TTL")); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
			ttl = parsed
		}
	}
	return &Server{
		mcp:      ms,
		cfg:      cfg,
		http:     httpx.New(),
		cacheTTL: ttl,
		states:   map[string]*accountState{},
		analyses: map[string]analysisCacheEntry{},
	}
}

// MCP returns the MCP server.
func (s *Server) MCP() *mcp.Server { return s.mcp }

// WithUser associates a named profile with the context.
func WithUser(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, ctxUserKey{}, name)
}

// UserID returns the named profile from the context.
func UserID(ctx context.Context) string {
	name, _ := ctx.Value(ctxUserKey{}).(string)
	return name
}

// ConfigPath returns the configuration path.
func (s *Server) ConfigPath() string { return s.cfg.Path() }

func (s *Server) profileName(ctx context.Context) string {
	if name := strings.TrimSpace(UserID(ctx)); name != "" {
		return name
	}
	return "default"
}

func (s *Server) state(name string) *accountState {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.states[name]
	if st == nil {
		st = &accountState{}
		s.states[name] = st
	}
	return st
}

func (s *Server) clear(name string) {
	st := s.state(name)
	st.mu.Lock()
	st.snapshot = nil
	st.fetchedAt = time.Time{}
	st.lastErr = ""
	st.mu.Unlock()
	s.clearCaches(name)
}

// Snapshot returns the cached snapshot, refreshing it after the configured
// TTL (five minutes by default). Concurrent misses make one upstream request.
func (s *Server) Snapshot(ctx context.Context, refresh bool) (*fitdays.Snapshot, error) {
	name := s.profileName(ctx)
	return s.load(ctx, name, refresh, 0)
}

// Refresh bypasses the cache and uses the requested history window.
func (s *Server) Refresh(ctx context.Context, days int) (*fitdays.Snapshot, error) {
	name := s.profileName(ctx)
	return s.load(ctx, name, true, days)
}

// Analysis returns the server AI analysis for one weight record. Successful
// results are cached for a day; errors are cached briefly.
func (s *Server) Analysis(ctx context.Context, recordID string) (map[string]any, error) {
	if recordID == "" {
		return nil, fmt.Errorf("record id is required")
	}
	name := s.profileName(ctx)
	key := name + "|" + recordID
	if data, err, ok := s.cachedAnalysis(key); ok {
		return data, err
	}
	st := s.state(name)
	st.profileMu.Lock()
	defer st.profileMu.Unlock()
	if data, err, ok := s.cachedAnalysis(key); ok {
		return data, err
	}
	s.cfgMu.Lock()
	p := s.cfg.GetProfile(name)
	region := s.cfg.Region
	s.cfgMu.Unlock()
	if p == nil || p.Token == "" {
		return nil, fmt.Errorf("unknown profile %q: call setup_credentials first", name)
	}
	base := os.Getenv("FITDAYS_API_BASE")
	if base == "" {
		base = p.APIBase
	}
	client := fitdays.NewClient(s.http, fitdays.Credentials{
		Email:          p.Email,
		Region:         region,
		Backend:        "v2",
		V2PasswordHash: p.V2PasswordHash,
		V2APIBase:      base,
	}, fitdays.Session{
		Backend:      "v2",
		APIBase:      base,
		Token:        p.Token,
		RefreshToken: p.RefreshToken,
		AccountID:    p.AccountID,
		UID:          p.UID,
		ActiveSUID:   p.ActiveSUID,
	})
	data, err := client.WeightAnalysis(ctx, recordID)
	sess := client.Session()
	p.Token = sess.Token
	p.RefreshToken = sess.RefreshToken
	p.APIBase = sess.APIBase
	s.cfgMu.Lock()
	s.cfg.PutProfile(name, *p)
	_ = s.cfg.Save()
	s.cfgMu.Unlock()
	if err != nil {
		s.storeAnalysis(key, nil, err)
		return nil, err
	}
	s.storeAnalysis(key, data, nil)
	return data, nil
}

func (s *Server) cachedAnalysis(key string) (map[string]any, error, bool) {
	s.analysisMu.Lock()
	defer s.analysisMu.Unlock()
	entry, ok := s.analyses[key]
	if !ok {
		return nil, nil, false
	}
	ttl := analysisCacheTTL
	if entry.err != "" {
		ttl = analysisErrorTTL
	}
	if time.Since(entry.at) >= ttl {
		return nil, nil, false
	}
	if entry.err != "" {
		return nil, fmt.Errorf("%s", entry.err), true
	}
	return entry.data, nil, true
}

func (s *Server) storeAnalysis(key string, data map[string]any, err error) {
	s.analysisMu.Lock()
	defer s.analysisMu.Unlock()
	if _, exists := s.analyses[key]; !exists && len(s.analyses) >= maxAnalysisEntries {
		var oldestKey string
		var oldest time.Time
		for k, entry := range s.analyses {
			if oldestKey == "" || entry.at.Before(oldest) {
				oldestKey, oldest = k, entry.at
			}
		}
		delete(s.analyses, oldestKey)
	}
	entry := analysisCacheEntry{data: data, at: time.Now()}
	if err != nil {
		entry.err = err.Error()
	}
	s.analyses[key] = entry
}

func (s *Server) clearCaches(name string) {
	prefix := name + "|"
	s.analysisMu.Lock()
	for key := range s.analyses {
		if strings.HasPrefix(key, prefix) {
			delete(s.analyses, key)
		}
	}
	s.analysisMu.Unlock()
}

func (s *Server) load(ctx context.Context, name string, refresh bool, days int) (*fitdays.Snapshot, error) {
	st := s.state(name)
	if !refresh {
		st.mu.Lock()
		if st.snapshot != nil && time.Since(st.fetchedAt) < s.cacheTTL {
			snap := st.snapshot
			st.mu.Unlock()
			return snap, nil
		}
		st.mu.Unlock()
	}

	ch := st.group.DoChan(fmt.Sprintf("snapshot:%d", days), func() (any, error) {
		return s.fetch(context.WithoutCancel(ctx), name, days)
	})
	var result singleflight.Result
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result = <-ch:
	}
	if result.Err != nil {
		st.mu.Lock()
		st.lastErr = result.Err.Error()
		st.mu.Unlock()
		return nil, result.Err
	}
	snap := result.Val.(*fitdays.Snapshot)
	if days > 0 {
		// A custom refresh window must not replace the default cache: normal
		// reads should keep the configured history window.
		return snap, nil
	}
	st.mu.Lock()
	st.snapshot = snap
	st.fetchedAt = time.Now()
	st.lastErr = ""
	st.mu.Unlock()
	return snap, nil
}

func (s *Server) fetch(ctx context.Context, name string, days int) (*fitdays.Snapshot, error) {
	st := s.state(name)
	st.profileMu.Lock()
	defer st.profileMu.Unlock()
	s.cfgMu.Lock()
	p := s.cfg.GetProfile(name)
	region, cfgBackend, syncDays := s.cfg.Region, s.cfg.Backend, s.cfg.SyncDays
	s.cfgMu.Unlock()
	if p == nil || p.Email == "" {
		return nil, fmt.Errorf("unknown profile %q: call setup_credentials first", name)
	}
	if days <= 0 {
		days = syncDays
	}

	envBackend := strings.ToLower(strings.TrimSpace(os.Getenv("FITDAYS_BACKEND")))
	backend := envBackend
	sessBackend := p.ResolvedBackend
	if envBackend != "" {
		// An explicit environment backend forces a fresh login and detection;
		// it must not inherit a previously resolved backend.
		sessBackend = ""
	} else {
		backend = p.ResolvedBackend
		if backend == "" {
			backend = cfgBackend
		}
	}
	base := os.Getenv("FITDAYS_API_BASE")
	if base == "" && envBackend == "" && (p.ResolvedBackend == "" || backend == p.ResolvedBackend) {
		base = p.APIBase
	}
	client := fitdays.NewClient(s.http, fitdays.Credentials{
		Email:                p.Email,
		Region:               region,
		Backend:              backend,
		LegacyPasswordDigest: p.LegacyPasswordDigest,
		V2PasswordHash:       p.V2PasswordHash,
		PlusAccessCode:       p.PlusAccessCode,
		PlusAccessSign:       p.PlusAccessSign,
		PlusClientID:         p.PlusClientID,
	}, fitdays.Session{
		Backend:      sessBackend,
		APIBase:      base,
		Token:        p.Token,
		RefreshToken: p.RefreshToken,
		AccountID:    p.AccountID,
		UID:          p.UID,
		ActiveSUID:   p.ActiveSUID,
	})

	sess := client.Session()
	var err error
	if sess.Token == "" || sessBackend == "" || (envBackend == "" && backend != p.ResolvedBackend) {
		sess, err = client.Login(ctx)
		if err != nil {
			return nil, err
		}
	}
	snap, sess, err := client.Sync(ctx, days)
	if err != nil {
		return nil, err
	}

	p.ResolvedBackend = sess.Backend
	p.Token = sess.Token
	p.RefreshToken = sess.RefreshToken
	p.AccountID = sess.AccountID
	p.APIBase = sess.APIBase
	p.UID = sess.UID
	p.ActiveSUID = sess.ActiveSUID
	s.cfgMu.Lock()
	s.cfg.PutProfile(name, *p)
	err = s.cfg.Save()
	s.cfgMu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("save config: %w", err)
	}
	return snap, nil
}

// Setup validates credentials, stores password digests (never plaintext), and
// saves the resolved session for the named profile.
func (s *Server) Setup(ctx context.Context, name string, in SetupInput) (config.Profile, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = strings.TrimSpace(UserID(ctx))
	}
	if name == "" {
		name = "default"
	}
	if strings.TrimSpace(in.Email) == "" || in.Password == "" {
		return config.Profile{}, fmt.Errorf("email and password are required")
	}
	region := strings.ToLower(strings.TrimSpace(in.Region))
	if region == "" {
		s.cfgMu.Lock()
		region = s.cfg.Region
		s.cfgMu.Unlock()
	}
	switch region {
	case "eu", "us", "cn", "global":
	default:
		return config.Profile{}, fmt.Errorf("unsupported region %q", region)
	}
	backend := strings.ToLower(strings.TrimSpace(in.Backend))
	if backend == "" {
		s.cfgMu.Lock()
		backend = s.cfg.Backend
		s.cfgMu.Unlock()
	}
	switch backend {
	case "auto", "legacy", "plus", "v2":
	default:
		return config.Profile{}, fmt.Errorf("unsupported backend %q", backend)
	}
	if region == "global" && backend == "legacy" {
		return config.Profile{}, fmt.Errorf("global region is FitDays+ only")
	}

	st := s.state(name)
	st.profileMu.Lock()
	defer st.profileMu.Unlock()

	p := s.cfg.GetProfile(name)
	if p == nil {
		p = &config.Profile{}
	}
	plusID := p.PlusClientID
	if plusID == "" {
		plusID = fitdays.NewRequestID()
	}
	p.Email = strings.TrimSpace(in.Email)
	p.LegacyPasswordDigest = fitdays.LegacyPasswordDigest(in.Password)
	p.V2PasswordHash = fitdays.V2PasswordHash(in.Password)
	p.PlusAccessCode, p.PlusAccessSign = fitdays.PlusPasswordDigests(in.Password)
	p.PlusClientID = plusID
	p.ResolvedBackend = ""

	base := os.Getenv("FITDAYS_API_BASE")
	client := fitdays.NewClient(s.http, fitdays.Credentials{
		Email:                p.Email,
		Region:               region,
		Backend:              backend,
		LegacyPasswordDigest: p.LegacyPasswordDigest,
		V2PasswordHash:       p.V2PasswordHash,
		PlusAccessCode:       p.PlusAccessCode,
		PlusAccessSign:       p.PlusAccessSign,
		PlusClientID:         p.PlusClientID,
	}, fitdays.Session{APIBase: base})
	sess, err := client.Login(ctx)
	if err != nil {
		return config.Profile{}, err
	}
	p.ResolvedBackend = sess.Backend
	p.Token = sess.Token
	p.RefreshToken = sess.RefreshToken
	p.AccountID = sess.AccountID
	p.APIBase = sess.APIBase
	p.UID = sess.UID
	p.ActiveSUID = sess.ActiveSUID

	s.cfgMu.Lock()
	s.cfg.Region = region
	s.cfg.Backend = backend
	s.cfg.PutProfile(name, *p)
	err = s.cfg.Save()
	s.cfgMu.Unlock()
	if err != nil {
		return config.Profile{}, fmt.Errorf("save config: %w", err)
	}
	s.clear(name)
	return *p, nil
}

// AuthStatus reports local state without any network calls.
func (s *Server) AuthStatus(ctx context.Context) AuthStatus {
	name := s.profileName(ctx)
	st := s.state(name)
	s.cfgMu.Lock()
	p := s.cfg.GetProfile(name)
	region, cfgBackend := s.cfg.Region, s.cfg.Backend
	s.cfgMu.Unlock()
	status := AuthStatus{
		Profile:    name,
		Region:     region,
		Backend:    cfgBackend,
		ConfigPath: s.cfg.Path(),
	}
	if p != nil {
		status.Backend = p.ResolvedBackend
		if status.Backend == "" {
			status.Backend = cfgBackend
		}
		status.TokenPresent = p.Token != ""
		status.Configured = p.Email != "" && (p.LegacyPasswordDigest != "" || p.PlusAccessCode != "" || p.V2PasswordHash != "")
	}
	st.mu.Lock()
	status.CacheAgeSeconds = int64(time.Since(st.fetchedAt).Seconds())
	if st.fetchedAt.IsZero() {
		status.CacheAgeSeconds = 0
	}
	status.LastError = st.lastErr
	st.mu.Unlock()

	switch {
	case !status.Configured:
		status.Hint = "No credentials. Call setup_credentials with email and password."
	case !status.TokenPresent:
		status.Hint = "Credentials exist but no token. Call setup_credentials to validate."
	}
	return status
}

// ToolResult marshals data after redacting secrets and wraps it for MCP.
func ToolResult(data any, failed bool) (*mcp.CallToolResult, any, error) {
	b, err := json.Marshal(Redact(data))
	if err != nil {
		return nil, nil, fmt.Errorf("encode result: %w", err)
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(b)}},
		IsError: failed,
	}, nil, nil
}

// ErrorResult returns the stable error envelope used by every tool.
func ErrorResult(code, message, hint string) (*mcp.CallToolResult, any, error) {
	return ToolResult(map[string]any{
		"error": map[string]any{"code": code, "message": message, "hint": hint},
	}, true)
}

var secretKeys = map[string]bool{
	"token":                true,
	"refresh_token":        true,
	"refreshtoken":         true,
	"access_code":          true,
	"accesscode":           true,
	"access_sign":          true,
	"accesssign":           true,
	"password":             true,
	"legacypassworddigest": true,
	"plusaccesscode":       true,
	"plusaccesssign":       true,
	"authorization":        true,
}

// Redact removes credential fields recursively from maps, slices and structs.
func Redact(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var generic any
	if err := json.Unmarshal(b, &generic); err != nil {
		return v
	}
	return redactJSON(generic)
}

func redactJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if secretKeys[strings.ToLower(k)] {
				continue
			}
			out[k] = redactJSON(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = redactJSON(val)
		}
		return out
	default:
		return v
	}
}

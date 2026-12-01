package api

import (
	"context"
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

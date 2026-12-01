package api

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/kondratjev/fitdays-mcp-go/internal/config"
	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"
)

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

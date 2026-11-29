package fitdays

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kondratjev/fitdays-mcp-go/internal/httpx"
)

const (
	legacyAppVersion   = "1.27.6"
	legacyDeviceModel  = "AndroidSDKbuiltforarm64-6.0"
	legacyUserAgent    = "okhttp/4.9.3"
	legacyDefaultDays  = 2200
	legacyMaxRedirects = 1
)

// Credentials are the password-equivalent inputs for one account.
type Credentials struct {
	Email                string
	Region               string
	Backend              string
	LegacyPasswordDigest string
	V2PasswordHash       string
	PlusAccessCode       string
	PlusAccessSign       string
	PlusClientID         string
	// PlusAPIBase overrides the regional Plus host (tests and proxies).
	PlusAPIBase string
	// V2APIBase overrides the regional FitDays 2.0 host (tests and proxies).
	V2APIBase string
}

// Session is the mutable per-account protocol state.
type Session struct {
	Backend      string
	APIBase      string
	Token        string
	RefreshToken string
	AccountID    string
	ClientID     string
	UID          int64
	ActiveSUID   int64
}

// APIError is a non-success API envelope.
type APIError struct {
	Backend string
	Code    int
	Message string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("%s API error %d", e.Backend, e.Code)
	}
	return fmt.Sprintf("%s API error %d: %s", e.Backend, e.Code, e.Message)
}

// Client speaks either FitDays protocol and resolves auto mode per account.
type Client struct {
	httpc *httpx.Client
	creds Credentials
	auto  bool
	mu    sync.Mutex
	sess  Session
}

// NewClient builds a client and fills safe defaults.
func NewClient(httpc *httpx.Client, creds Credentials, sess Session) *Client {
	if sess.Backend == "" {
		sess.Backend = creds.Backend
	}
	if creds.Backend == "plus" || creds.Backend == "legacy" || creds.Backend == "v2" {
		sess.Backend = creds.Backend
	}
	if creds.Region == "global" && (sess.Backend == "" || sess.Backend == "auto") {
		sess.Backend = "plus"
	}
	if sess.Backend == "" {
		sess.Backend = "legacy"
	}
	if sess.Backend == "v2" {
		if sess.ClientID == "" {
			sess.ClientID = NewRequestID()
		}
		if sess.APIBase == "" {
			if creds.V2APIBase != "" {
				sess.APIBase = strings.TrimRight(creds.V2APIBase, "/")
			} else {
				sess.APIBase = V2Base(creds.Region)
			}
		}
	} else if sess.Backend == "plus" {
		if creds.PlusClientID != "" {
			sess.ClientID = creds.PlusClientID
		} else if sess.ClientID == "" || sess.ClientID != strings.ToLower(sess.ClientID) {
			sess.ClientID = NewRequestID()
		}
		if sess.APIBase == "" {
			if creds.PlusAPIBase != "" {
				sess.APIBase = strings.TrimRight(creds.PlusAPIBase, "/")
			} else {
				sess.APIBase = PlusBase(creds.Region)
			}
		}
	} else {
		if sess.ClientID == "" {
			sess.ClientID = NewClientID()
		}
		if sess.APIBase == "" {
			sess.APIBase = LegacyBase(creds.Region)
		}
	}
	return &Client{httpc: httpc, creds: creds, auto: creds.Backend == "" || creds.Backend == "auto", sess: sess}
}

// LegacyBase returns the regional legacy API base.
func LegacyBase(region string) string {
	switch region {
	case "cn":
		return "https://online.fitdays.cn/api"
	case "us":
		return "https://online-us.fitdays.cn/api"
	default:
		return "https://online-eu.fitdays.cn/api"
	}
}

// Session returns a snapshot of the current session.
func (c *Client) Session() Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sess
}

// Login authenticates with the configured or auto-detected backend.
func (c *Client) Login(ctx context.Context) (Session, error) {
	switch c.backend() {
	case "legacy":
		if c.creds.Region == "global" {
			return Session{}, fmt.Errorf("region global requires backend plus")
		}
		return c.loginLegacy(ctx)
	case "plus":
		return c.loginPlus(ctx)
	case "v2":
		return c.loginV2(ctx)
	}
	sess, err := c.loginLegacy(ctx)
	if err == nil {
		return sess, nil
	}
	if !legacyFallback(err) {
		return Session{}, err
	}
	psess, perr := c.loginPlus(ctx)
	if perr == nil {
		return psess, nil
	}
	if !c.plusFallback(perr) {
		return Session{}, fmt.Errorf("legacy login failed: %v; plus login failed: %w", err, perr)
	}
	vsess, verr := c.loginV2(ctx)
	if verr != nil {
		return Session{}, fmt.Errorf("legacy login failed: %v; plus login failed: %v; v2 login failed: %w", err, perr, verr)
	}
	return vsess, nil
}

func (c *Client) loginLegacy(ctx context.Context) (Session, error) {
	body := map[string]any{"email": c.creds.Email, "password": c.creds.LegacyPasswordDigest}
	code, msg, data, err := c.post(ctx, "/users/login", body, "", 0)
	if err != nil {
		return Session{}, err
	}
	if !legacySuccess(code) {
		return Session{}, &APIError{Backend: "legacy", Code: code, Message: msg}
	}
	account := mapValue(data["account"])
	if account == nil {
		account = map[string]any{}
	}
	token := firstString(data["token"], account["token"])
	if token == "" {
		return Session{}, &APIError{Backend: "legacy", Code: code, Message: "login response missing token"}
	}
	sess := c.Session()
	sess.Backend = "legacy"
	sess.Token = token
	sess.RefreshToken = firstString(data["refresh_token"], account["refresh_token"])
	sess.UID = firstInt(data["uid"], account["uid"])
	sess.ActiveSUID = firstInt(data["active_suid"], account["active_suid"])
	if sess.ActiveSUID == 0 {
		sess.ActiveSUID = firstInt(data["suid"], account["suid"])
	}
	c.store(sess)
	return sess, nil
}

// Sync fetches a full sync window with the configured backend.
func (c *Client) Sync(ctx context.Context, days int) (*Snapshot, Session, error) {
	switch c.backend() {
	case "legacy":
		snap, sess, err := c.syncLegacy(ctx, days)
		if err == nil || !c.auto || !legacyFallback(err) {
			return snap, sess, err
		}
		legacyErr := err
		psess, perr := c.loginPlus(ctx)
		if perr != nil {
			if !c.plusFallback(perr) {
				return nil, psess, fmt.Errorf("legacy sync failed: %v; plus login failed: %w", legacyErr, perr)
			}
			return c.syncV2(ctx, days)
		}
		snap, psess, perr = c.syncPlus(ctx, days)
		if perr == nil || !c.plusFallback(perr) {
			return snap, psess, perr
		}
		return c.syncV2(ctx, days)
	case "plus":
		return c.syncPlus(ctx, days)
	case "v2":
		return c.syncV2(ctx, days)
	}
	if _, err := c.Login(ctx); err != nil {
		return nil, c.Session(), err
	}
	return c.Sync(ctx, days)
}

// syncLegacy fetches a full legacy sync window and persists refreshed state.
func (c *Client) syncLegacy(ctx context.Context, days int) (*Snapshot, Session, error) {
	if days <= 0 {
		days = legacyDefaultDays
	}
	now := time.Now().Unix()
	body := map[string]any{
		"start_time": now,
		"end_time":   now - int64(days)*86400,
	}

	for attempt := 0; attempt < 2; attempt++ {
		sess := c.Session()
		code, msg, data, err := c.post(ctx, "/sync/syncFromServer", body, sess.Token, sess.UID)
		if err != nil {
			return nil, sess, err
		}
		if legacySuccess(code) {
			snap := ParseLegacy(data)
			snap.FetchedAt = time.Now().UTC()
			snap.SyncDays = days
			current := c.Session()
			if snap.Account.ActiveSUID != 0 {
				current.ActiveSUID = snap.Account.ActiveSUID
			}
			current.Backend = "legacy"
			c.store(current)
			return snap, current, nil
		}
		if attempt == 0 && isLegacyAuthError(code, msg) {
			if _, loginErr := c.loginLegacy(ctx); loginErr != nil {
				return nil, sess, loginErr
			}
			continue
		}
		return nil, sess, &APIError{Backend: "legacy", Code: code, Message: msg}
	}
	return nil, c.Session(), &APIError{Backend: "legacy", Message: "sync failed after re-login"}
}

func (c *Client) post(ctx context.Context, path string, body any, token string, uid int64) (int, string, map[string]any, error) {
	sess := c.Session()
	base := sess.APIBase

	for redirect := 0; redirect <= legacyMaxRedirects; redirect++ {
		query := c.signedQuery(sess.ClientID, token, uid)
		endpoint := strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/") + "?" + query.Encode()
		status, raw, err := c.httpc.PostJSON(ctx, endpoint, body, map[string]string{
			"User-Agent": legacyUserAgent,
		})
		if err != nil {
			return 0, "", nil, sanitizeTransportError(err)
		}
		if status >= 500 {
			return 0, "", nil, fmt.Errorf("legacy HTTP %d", status)
		}
		code, msg, data, decodeErr := decodeEnvelope(raw)
		if decodeErr != nil {
			if status >= 400 {
				return 0, "", nil, fmt.Errorf("legacy HTTP %d", status)
			}
			return 0, "", nil, fmt.Errorf("legacy response: %w", decodeErr)
		}
		if code != 302 {
			return code, msg, data, nil
		}
		domain := firstString(data["domain"], data["api_url"])
		if domain == "" {
			return code, msg, data, &APIError{Backend: "legacy", Code: code, Message: "redirect without domain"}
		}
		if insecureRedirect(domain) {
			return code, msg, data, &APIError{Backend: "legacy", Code: code, Message: "insecure redirect domain"}
		}
		if !trustedRedirect(domain) {
			return code, msg, data, &APIError{Backend: "legacy", Code: code, Message: "untrusted redirect domain"}
		}
		base = normalizeLegacyBase(domain)
		c.setAPIBase(base)
	}
	return 0, "", nil, &APIError{Backend: "legacy", Code: 302, Message: "too many redirects"}
}

func (c *Client) signedQuery(clientID, token string, uid int64) url.Values {
	country, language := legacyLocale(c.creds.Region)
	params := map[string]string{
		"app_ver":      legacyAppVersion,
		"client_id":    clientID,
		"country":      country,
		"device_model": legacyDeviceModel,
		"language":     language,
		"os_type":      "0",
		"request_id":   NewRequestID(),
		"source":       "0",
		"timestamp":    strconv.FormatInt(time.Now().Unix(), 10),
		"token":        token,
		"uid":          strconv.FormatInt(uid, 10),
	}
	query := url.Values{}
	for k, v := range params {
		query.Set(k, v)
	}
	query.Set("sign", SignLegacy(params))
	query.Set("capp_ver", legacyAppVersion)
	return query
}

func (c *Client) store(s Session) {
	c.mu.Lock()
	c.sess = s
	c.mu.Unlock()
}

func (c *Client) setAPIBase(base string) {
	c.mu.Lock()
	c.sess.APIBase = base
	c.mu.Unlock()
}

func legacyLocale(region string) (string, string) {
	if region == "cn" {
		return "CN", "zh"
	}
	return "US", "en"
}

// insecureRedirect allows plain HTTP only for loopback test/dev hosts; real
// redirects must use TLS because the legacy token travels in the query.
func insecureRedirect(domain string) bool {
	u, err := url.Parse(strings.TrimSpace(domain))
	if err != nil || u.Scheme != "http" {
		return false
	}
	return !loopbackHost(u.Hostname())
}

// trustedRedirect limits redirect targets to FitDays hosts and loopback tests;
// TLS protects the connection but not an arbitrary recipient of the token.
func trustedRedirect(domain string) bool {
	d := strings.TrimSpace(domain)
	if !strings.Contains(d, "://") {
		d = "https://" + d
	}
	u, err := url.Parse(d)
	if err != nil || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return loopbackHost(host) || host == "fitdays.cn" || strings.HasSuffix(host, ".fitdays.cn")
}

func loopbackHost(host string) bool {
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

func normalizeLegacyBase(domain string) string {
	d := strings.TrimSpace(domain)
	if d == "" {
		return d
	}
	if !strings.HasPrefix(d, "http://") && !strings.HasPrefix(d, "https://") {
		d = "https://" + d
	}
	d = strings.TrimRight(d, "/")
	if !strings.HasSuffix(d, "/api") {
		d += "/api"
	}
	return d
}

func legacySuccess(code int) bool { return code == 0 || code == 200 }

func isLegacyAuthError(code int, msg string) bool {
	switch code {
	case 401, 1002, 1003, 10001:
		return true
	}
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "token") || strings.Contains(lower, "login") ||
		strings.Contains(msg, "登录") || strings.Contains(msg, "未登录")
}

func decodeEnvelope(raw []byte) (int, string, map[string]any, error) {
	var env struct {
		Code    any            `json:"code"`
		Msg     any            `json:"msg"`
		Message any            `json:"message"`
		Data    map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return 0, "", nil, err
	}
	data := env.Data
	if data == nil {
		var top map[string]any
		if err := json.Unmarshal(raw, &top); err == nil {
			data = top
		}
	}
	return int(num(env.Code)), firstString(env.Msg, env.Message), data, nil
}

func firstInt(vals ...any) int64 {
	for _, v := range vals {
		if n, ok := Number(v); ok && n != 0 {
			return int64(n)
		}
	}
	return 0
}

func (c *Client) backend() string {
	if c.creds.Backend == "plus" || c.creds.Backend == "legacy" || c.creds.Backend == "v2" {
		return c.creds.Backend
	}
	if c.creds.Region == "global" {
		return "plus"
	}
	sess := c.Session()
	if sess.Backend == "plus" || sess.Backend == "legacy" || sess.Backend == "v2" {
		return sess.Backend
	}
	return "auto"
}

// legacyFallback reports whether a legacy login error means the account moved
// to FitDays+. Transport, server and malformed-response errors never qualify.
func legacyFallback(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Backend != "legacy" {
		return false
	}
	switch apiErr.Code {
	case 11000, 11008, 11010, 11022, 11050:
		return true
	}
	lower := strings.ToLower(apiErr.Message)
	return strings.Contains(lower, "not exist") || strings.Contains(lower, "migrat") ||
		strings.Contains(lower, "freeze")
}

// sanitizeTransportError removes the request URL (which carries the token)
// from net/http transport errors.
func sanitizeTransportError(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return fmt.Errorf("%s request failed: %v", urlErr.Op, urlErr.Err)
	}
	return err
}

package fitdays

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	plusAppVersion   = "1.14.4"
	plusPackage      = "cn.icomon.fitdayspro"
	plusUserAgent    = "FitdaysPlus-1.14.4"
	plusDefaultDays  = 2200
	plusMaxRedirects = 3
)

// PlusBase returns the regional FitDays+ API base (no /api suffix).
func PlusBase(region string) string {
	switch region {
	case "cn":
		return "https://plus-cn.fitdays.cn"
	case "us":
		return "https://plus-us.fitdays.cn"
	case "global":
		return "https://plus.fitdays.cn"
	default:
		return "https://plus-eu.fitdays.cn"
	}
}

func (c *Client) loginPlus(ctx context.Context) (Session, error) {
	clientID := c.plusClientID()
	body := map[string]any{
		"type":        1,
		"account":     c.creds.Email,
		"vcode":       "",
		"access_code": c.creds.PlusAccessCode,
		"access_sign": c.creds.PlusAccessSign,
	}
	base, code, msg, data, err := c.plusPost(ctx, c.plusBase(), "/api/account/login", body, "", "", clientID)
	if err != nil {
		return Session{}, err
	}
	if code != 0 {
		return Session{}, plusAPIError(code, msg)
	}
	account := mapValue(data["account"])
	if account == nil {
		account = map[string]any{}
	}
	token := firstString(data["token"], account["token"])
	if token == "" {
		return Session{}, &APIError{Backend: "plus", Code: code, Message: "login response missing token"}
	}
	sess := c.Session()
	sess.Backend = "plus"
	sess.Token = token
	sess.AccountID = firstString(data["account_id"], account["account_id"])
	sess.UID = firstInt(data["uid"], account["uid"])
	sess.ActiveSUID = firstInt(data["active_suid"], account["active_suid"])
	sess.ClientID = clientID
	sess.APIBase = base
	c.store(sess)
	return sess, nil
}

func (c *Client) syncPlus(ctx context.Context, days int) (*Snapshot, Session, error) {
	if days <= 0 {
		days = plusDefaultDays
	}
	now := time.Now().Unix()
	body := map[string]any{
		"start_time": now - int64(days)*86400,
		"end_time":   now,
		"count":      0,
	}

	sess := c.Session()
	base := c.plusBase()
	clientID := c.plusClientID()
	var data map[string]any
	var code int
	var msg string
	for attempt := 0; attempt < 2; attempt++ {
		var err error
		base, code, msg, data, err = c.plusPost(ctx, base, "/api/sync/sync_from_server", body, sess.Token, sess.AccountID, clientID)
		if err != nil {
			return nil, sess, err
		}
		if code == 0 {
			break
		}
		if code == 10000 && attempt == 0 {
			if _, err := c.loginPlus(ctx); err != nil {
				return nil, sess, err
			}
			sess = c.Session()
			base = sess.APIBase
			clientID = sess.ClientID
			continue
		}
		return nil, sess, plusAPIError(code, msg)
	}
	if code != 0 {
		return nil, sess, plusAPIError(code, msg)
	}

	inc := map[string]any{
		"sync_time":           time.Now().Unix(),
		"from_data_migration": false,
	}
	incData, incErr := c.plusIncrements(ctx, inc, sess, &base, &clientID)
	snap := ParsePlus(data, incData)
	if incErr != nil {
		snap.Raw["increments_error"] = incErr.Error()
	}
	snap.FetchedAt = time.Now().UTC()
	snap.SyncDays = days

	current := c.Session()
	if current.Token == "" {
		current.Token = sess.Token
		current.AccountID = sess.AccountID
	}
	if snap.Account.ActiveSUID != 0 {
		current.ActiveSUID = snap.Account.ActiveSUID
	}
	current.Backend = "plus"
	current.ClientID = clientID
	current.APIBase = base
	c.store(current)
	return snap, current, nil
}

// plusIncrements fetches profiles and changes. A failure is returned to the
// caller, which keeps the weights from sync_from_server.
func (c *Client) plusIncrements(ctx context.Context, body map[string]any, sess Session, base *string, clientID *string) (map[string]any, error) {
	for attempt := 0; attempt < 2; attempt++ {
		b, code, msg, data, err := c.plusPost(ctx, *base, "/api/sync/sync_increments", body, sess.Token, sess.AccountID, *clientID)
		*base = b
		if err != nil {
			return nil, err
		}
		if code == 0 {
			return data, nil
		}
		if code == 10000 && attempt == 0 {
			if _, err := c.loginPlus(ctx); err != nil {
				return nil, err
			}
			sess = c.Session()
			*base = sess.APIBase
			*clientID = sess.ClientID
			continue
		}
		return nil, plusAPIError(code, msg)
	}
	return nil, plusAPIError(10000, "increments failed after re-login")
}

func (c *Client) plusPost(ctx context.Context, base, path string, body any, token, accountID, clientID string) (string, int, string, map[string]any, error) {
	country, language := legacyLocale(c.creds.Region)
	for redirect := 0; redirect <= plusMaxRedirects; redirect++ {
		headers := map[string]string{
			"account-id":   accountID,
			"app-ver":      plusAppVersion,
			"client-id":    clientID,
			"country":      country,
			"device-model": legacyDeviceModel,
			"package-name": plusPackage,
			"request-id":   NewRequestID(),
			"timestamp":    strconv.FormatInt(time.Now().Unix(), 10),
			"token":        token,
			"user-agent":   plusUserAgent,
		}
		headers["sign"] = SignPlus(headers)
		_, offset := time.Now().Zone()
		headers["timezone"] = strconv.Itoa(offset * 1000)

		query := url.Values{
			"os_type":  {"2"},
			"bapp_ver": {"1.0.0"},
			"country":  {country},
			"language": {language},
			"source":   {"0"},
		}
		endpoint := strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/") + "?" + query.Encode()
		status, raw, err := c.httpc.PostJSON(ctx, endpoint, body, headers)
		if err != nil {
			return base, 0, "", nil, sanitizeTransportError(err)
		}
		if status >= 500 {
			return base, 0, "", nil, fmt.Errorf("plus HTTP %d", status)
		}
		code, msg, data, decodeErr := decodeEnvelope(raw)
		if decodeErr != nil {
			if status >= 400 {
				return base, 0, "", nil, fmt.Errorf("plus HTTP %d", status)
			}
			return base, 0, "", nil, fmt.Errorf("plus response: %w", decodeErr)
		}
		if code != 302 {
			return base, code, msg, data, nil
		}
		domain := firstString(data["domain"], data["api_url"])
		if domain == "" {
			return base, code, msg, data, &APIError{Backend: "plus", Code: code, Message: "redirect without domain"}
		}
		next, err := normalizePlusBase(domain)
		if err != nil {
			return base, code, msg, data, err
		}
		base = next
	}
	return base, 0, "", nil, &APIError{Backend: "plus", Code: 302, Message: "too many redirects"}
}

func (c *Client) plusBase() string {
	if c.creds.PlusAPIBase != "" {
		return strings.TrimRight(c.creds.PlusAPIBase, "/")
	}
	sess := c.Session()
	if sess.Backend == "plus" && sess.APIBase != "" {
		return strings.TrimRight(sess.APIBase, "/")
	}
	return PlusBase(c.creds.Region)
}

func (c *Client) plusClientID() string {
	if c.creds.PlusClientID != "" {
		return c.creds.PlusClientID
	}
	sess := c.Session()
	if sess.ClientID != "" && sess.ClientID == strings.ToLower(sess.ClientID) {
		return sess.ClientID
	}
	return NewRequestID()
}

func plusAPIError(code int, msg string) *APIError {
	if code == 11008 {
		msg = "account is frozen; open the FitDays+ app to complete migration"
	}
	return &APIError{Backend: "plus", Code: code, Message: msg}
}

func normalizePlusBase(domain string) (string, error) {
	d := strings.TrimSpace(domain)
	if d == "" {
		return "", fmt.Errorf("empty redirect domain")
	}
	if !strings.Contains(d, "://") {
		d = "https://" + d
	}
	u, err := url.Parse(d)
	if err != nil {
		return "", fmt.Errorf("invalid redirect domain")
	}
	if u.Scheme != "https" && !loopbackHost(u.Hostname()) {
		return "", fmt.Errorf("refusing insecure redirect")
	}
	if !trustedRedirect(d) {
		return "", fmt.Errorf("refusing untrusted redirect domain")
	}
	return strings.TrimRight(d, "/"), nil
}

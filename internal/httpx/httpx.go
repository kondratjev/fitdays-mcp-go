package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// Client is a small JSON POST client with bounded retries.
type Client struct {
	HTTP        *http.Client
	MaxAttempts int
	RetryDelay  time.Duration
}

// New returns a client with a 20s timeout, 3 attempts, 500ms backoff and no
// automatic redirect following.
func New() *Client {
	return &Client{
		HTTP: &http.Client{
			Timeout: 20 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		MaxAttempts: 3,
		RetryDelay:  500 * time.Millisecond,
	}
}

// PostJSON marshals body once and POSTs it. Only transport errors and HTTP
// 5xx are retried; 4xx responses are returned as-is.
func (c *Client) PostJSON(ctx context.Context, url string, body any, headers map[string]string) (int, []byte, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return 0, nil, err
	}

	attempts := c.MaxAttempts
	if attempts < 1 {
		attempts = 1
	}

	var lastStatus int
	var lastBody []byte
	var lastErr error

	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return lastStatus, lastBody, ctx.Err()
			case <-time.After(c.RetryDelay):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}

		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			lastStatus, lastBody = 0, nil
			if ctx.Err() != nil {
				return 0, nil, ctx.Err()
			}
			continue
		}

		respBody, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		lastStatus, lastBody = resp.StatusCode, respBody
		lastErr = readErr
		if readErr != nil {
			continue
		}
		if resp.StatusCode < 500 {
			return lastStatus, lastBody, nil
		}
	}

	return lastStatus, lastBody, lastErr
}

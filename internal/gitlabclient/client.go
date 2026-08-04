// Package gitlabclient provides a minimal, pagination-aware, retrying
// GitLab API client. Fixes two real bugs from the old bash version:
// (1) jq-based calls silently only ever saw page 1 of any list endpoint,
// (2) RETRY_COUNT was defined in config but never actually used.
package gitlabclient

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
	RetryCount int
	RetryDelay time.Duration
}

func New(baseURL, token string, timeoutSeconds, retryCount int, insecureTLS bool) *Client {
	return &Client{
		BaseURL: baseURL,
		Token:   token,
		HTTPClient: &http.Client{
			Timeout: time.Duration(timeoutSeconds) * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{InsecureSkipVerify: insecureTLS},
			},
		},
		RetryCount: retryCount,
		RetryDelay: 500 * time.Millisecond,
	}
}

// doWithRetry retries transient failures (network errors, 5xx, 429) up to
// RetryCount times with linear backoff.
func (c *Client) doWithRetry(req *http.Request) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt <= c.RetryCount; attempt++ {
		if attempt > 0 {
			time.Sleep(c.RetryDelay * time.Duration(attempt))
		}
		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode >= 500 || resp.StatusCode == 429 {
			resp.Body.Close()
			lastErr = fmt.Errorf("transient HTTP %d", resp.StatusCode)
			continue
		}
		return resp, nil
	}
	return nil, fmt.Errorf("after %d retries: %w", c.RetryCount, lastErr)
}

// Get fetches a single endpoint and decodes JSON into out.
func (c *Client) Get(ctx context.Context, endpoint string, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/v4/"+endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("PRIVATE-TOKEN", c.Token)

	resp, err := c.doWithRetry(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// GetAllPages follows GitLab's X-Next-Page pagination header until
// exhausted, appending each page's raw JSON array elements. This is the
// direct fix for the old script's "project count" bug, which only ever
// reflected page 1 (default 20 items).
func (c *Client) GetAllPages(ctx context.Context, endpoint string) ([]json.RawMessage, error) {
	var all []json.RawMessage
	sep := "?"
	if contains(endpoint, "?") {
		sep = "&"
	}
	page := 1

	for {
		pagedURL := fmt.Sprintf("%s/api/v4/%s%sper_page=100&page=%d", c.BaseURL, endpoint, sep, page)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, pagedURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("PRIVATE-TOKEN", c.Token)

		resp, err := c.doWithRetry(req)
		if err != nil {
			return nil, err
		}

		var pageItems []json.RawMessage
		if err := json.NewDecoder(resp.Body).Decode(&pageItems); err != nil {
			resp.Body.Close()
			return nil, err
		}
		all = append(all, pageItems...)

		nextPage := resp.Header.Get("X-Next-Page")
		resp.Body.Close()
		if nextPage == "" {
			break
		}
		next, err := strconv.Atoi(nextPage)
		if err != nil || next == 0 {
			break
		}
		page = next
	}
	return all, nil
}

// PingHealth checks a raw (non-API) endpoint like /-/health without auth.
func (c *Client) PingHealth(ctx context.Context, path string) (int, error) {
	u, err := url.Parse(c.BaseURL)
	if err != nil {
		return 0, err
	}
	u.Path = path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.doWithRetry(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}

// Post issues a POST request with a JSON string body, decoding the
// response into out if non-nil.
func (c *Client) Post(ctx context.Context, endpoint string, jsonBody string, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v4/"+endpoint, strings.NewReader(jsonBody))
	if err != nil {
		return err
	}
	req.Header.Set("PRIVATE-TOKEN", c.Token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.doWithRetry(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// GetVersion returns the GitLab version string via /api/v4/version.
func (c *Client) GetVersion(ctx context.Context) (string, error) {
	var v struct {
		Version  string `json:"version"`
		Revision string `json:"revision"`
	}
	if err := c.Get(ctx, "version", &v); err != nil {
		return "", err
	}
	return v.Version, nil
}

// CountAll returns the number of items an endpoint returns across all
// pages — the direct fix for the old script's page-1-only counts.
func (c *Client) CountAll(ctx context.Context, endpoint string) (int, error) {
	items, err := c.GetAllPages(ctx, endpoint)
	if err != nil {
		return 0, err
	}
	return len(items), nil
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

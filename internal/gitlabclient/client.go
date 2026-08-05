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
	"sync"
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

// GetAllPages fetches page 1 to learn the total page count (from
// X-Total-Pages), then fetches remaining pages concurrently rather than
// one-at-a-time — used as CountAll's fallback and by checks that need
// actual item data, not just a count.
func (c *Client) GetAllPages(ctx context.Context, endpoint string) ([]json.RawMessage, error) {
	sep := "?"
	if contains(endpoint, "?") {
		sep = "&"
	}

	fetchPage := func(page int) ([]json.RawMessage, *http.Response, error) {
		pagedURL := fmt.Sprintf("%s/api/v4/%s%sper_page=100&page=%d", c.BaseURL, endpoint, sep, page)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, pagedURL, nil)
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("PRIVATE-TOKEN", c.Token)
		resp, err := c.doWithRetry(req)
		if err != nil {
			return nil, nil, err
		}
		var items []json.RawMessage
		if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
			resp.Body.Close()
			return nil, nil, err
		}
		return items, resp, nil
	}

	firstItems, firstResp, err := fetchPage(1)
	if err != nil {
		return nil, err
	}
	totalPagesStr := firstResp.Header.Get("X-Total-Pages")
	firstResp.Body.Close()

	totalPages, err := strconv.Atoi(totalPagesStr)
	if err != nil || totalPages <= 1 {
		return firstItems, nil // single page, or header absent — nothing more to fetch
	}

	// Fetch remaining pages concurrently, bounded, preserving page order.
	const maxConcurrentPages = 10
	results := make([][]json.RawMessage, totalPages+1) // 1-indexed
	results[1] = firstItems
	errs := make(chan error, totalPages)
	sem := make(chan struct{}, maxConcurrentPages)
	var wg sync.WaitGroup

	for page := 2; page <= totalPages; page++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(page int) {
			defer wg.Done()
			defer func() { <-sem }()
			items, resp, err := fetchPage(page)
			if err != nil {
				errs <- err
				return
			}
			resp.Body.Close()
			results[page] = items
		}(page)
	}
	wg.Wait()
	close(errs)
	if err := <-errs; err != nil {
		return nil, err
	}

	var all []json.RawMessage
	for p := 1; p <= totalPages; p++ {
		all = append(all, results[p]...)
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

// CountAll returns the number of items an endpoint returns. It first tries
// the cheap path — GitLab returns the total count in the X-Total header on
// a single per_page=1 request — and only falls back to walking every page
// if that header is absent (some large/keyset-paginated endpoints omit it).
// This is what actually fixes the slow "project listing" style checks:
// previously a 6800-project instance meant ~69 sequential HTTP calls just
// to get a count; now it's 1.
func (c *Client) CountAll(ctx context.Context, endpoint string) (int, error) {
	sep := "?"
	if contains(endpoint, "?") {
		sep = "&"
	}
	url := fmt.Sprintf("%s/api/v4/%s%sper_page=1&page=1", c.BaseURL, endpoint, sep)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("PRIVATE-TOKEN", c.Token)

	resp, err := c.doWithRetry(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return 0, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}

	if total := resp.Header.Get("X-Total"); total != "" {
		n, err := strconv.Atoi(total)
		if err == nil {
			io.Copy(io.Discard, resp.Body) // drain, we don't need the 1 item
			return n, nil
		}
	}

	// Fallback: header wasn't present, walk pages (now done concurrently).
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

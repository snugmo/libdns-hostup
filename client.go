// Package hostup provides a DNS provider implementation for HostUp (hostup.se)
// that is compatible with the libdns interfaces.
package hostup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	apiBaseURL     = "https://cloud.hostup.se/api/v2"
	httpTimeout    = 30 * time.Second
	retryDelayBase = 100 * time.Millisecond
)

// APIClient handles HTTP requests to the HostUp API.
type APIClient struct {
	httpClient *http.Client
	apiToken   string
	baseURL    string
	zoneCache  *zoneCache
}

// NewAPIClient creates a new HostUp API client.
func NewAPIClient(apiToken string) *APIClient {
	return &APIClient{
		httpClient: &http.Client{
			Timeout: httpTimeout,
		},
		apiToken:  apiToken,
		baseURL:   apiBaseURL,
		zoneCache: &zoneCache{m: make(map[string]string)},
	}
}

// ProblemDetails represents an RFC 7807 Problem Details error response.
type ProblemDetails struct {
	Type       string          `json:"type"`
	Title      string          `json:"title"`
	Status     int             `json:"status"`
	Detail     string          `json:"detail"`
	Code       string          `json:"code"`
	Instance   string          `json:"instance"`
	RequestID  string          `json:"requestId"`
	Timestamp  string          `json:"timestamp"`
	Errors     []ProblemDetail `json:"errors,omitempty"`
	RetryAfter *int            `json:"-"` // extracted from Retry-After header
}

// ProblemDetail represents a field-level error in ProblemDetails.
type ProblemDetail struct {
	Pointer string `json:"pointer"`
	Detail  string `json:"detail"`
	Code    string `json:"code"`
}

// Error implements error interface.
func (p ProblemDetails) Error() string {
	if p.Detail != "" {
		return fmt.Sprintf("%s: %s", p.Title, p.Detail)
	}
	return p.Title
}

// do executes an HTTP request with authentication and retry logic.
func (c *APIClient) do(ctx context.Context, req *http.Request) (*http.Response, error) {
	var lastErr error
	for attempt := range 3 {
		if attempt > 0 {
			select {
			case <-time.After(time.Duration(attempt) * retryDelayBase):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}

		resp, err := c.httpClient.Do(req.WithContext(ctx))
		if err != nil {
			lastErr = err
			continue
		}

		// Handle rate limiting
		if resp.StatusCode == http.StatusTooManyRequests {
			retryAfter := parseRetryAfter(resp.Header)
			_ = resp.Body.Close()

			select {
			case <-time.After(retryAfter):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			continue
		}

		// Handle server errors (retryable)
		if resp.StatusCode >= http.StatusInternalServerError {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("server error %d: %s", resp.StatusCode, string(body))
			continue
		}

		return resp, nil
	}

	return nil, lastErr
}

// get sends a GET request.
func (c *APIClient) get(ctx context.Context, path string, headers http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	c.setHeaders(req, headers)
	return c.do(ctx, req)
}

// post sends a POST request with JSON body.
func (c *APIClient) post(ctx context.Context, path string, body any, headers http.Header) (*http.Response, error) {
	return c.request(ctx, http.MethodPost, path, body, headers)
}

// put sends a PUT request with JSON body.
func (c *APIClient) put(ctx context.Context, path string, body any, headers http.Header) (*http.Response, error) {
	return c.request(ctx, http.MethodPut, path, body, headers)
}

// delete sends a DELETE request.
func (c *APIClient) delete(ctx context.Context, path string, headers http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.baseURL+path, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	c.setHeaders(req, headers)
	return c.do(ctx, req)
}

// request sends a JSON request with the given method.
func (c *APIClient) request(ctx context.Context, method, path string, body any, headers http.Header) (*http.Response, error) {
	var bodyReader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal body: %w", err)
		}
		bodyReader = io.NopCloser(strings.NewReader(string(data)))
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	c.setHeaders(req, headers)
	return c.do(ctx, req)
}

// setHeaders sets authentication and content-type headers on the request.
func (c *APIClient) setHeaders(req *http.Request, extra http.Header) {
	req.Header.Set("Authorization", "Bearer "+c.apiToken)
	req.Header.Set("Accept", "application/json")
	if req.Body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	maps.Copy(req.Header, extra)
}

// parseRetryAfter extracts the retry duration from Retry-After header.
func parseRetryAfter(header http.Header) time.Duration {
	if val := header.Get("Retry-After"); val != "" {
		if seconds, err := strconv.Atoi(val); err == nil {
			return time.Duration(seconds) * time.Second
		}
	}
	return 1 * time.Second // default retry delay
}

// checkResponse checks the HTTP response and returns an error if it's not successful.
func checkResponse(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}

	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	// Try to parse as Problem Details
	var pd ProblemDetails
	if err := json.Unmarshal(body, &pd); err == nil && pd.Code != "" {
		return pd
	}

	return fmt.Errorf("request failed %d: %s", resp.StatusCode, string(body))
}

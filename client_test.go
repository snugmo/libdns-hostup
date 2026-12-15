package hostup

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewAPIClient(t *testing.T) {
	client := NewAPIClient("test-token")

	if client.apiToken != "test-token" {
		t.Errorf("apiToken = %q, want %q", client.apiToken, "test-token")
	}
	if client.baseURL != apiBaseURL {
		t.Errorf("baseURL = %q, want %q", client.baseURL, apiBaseURL)
	}
	if client.httpClient == nil {
		t.Error("httpClient should not be nil")
	}
	if client.httpClient.Timeout != 30*time.Second {
		t.Errorf("httpClient.Timeout = %v, want 30s", client.httpClient.Timeout)
	}
}

func TestAPIClient_SetHeaders(t *testing.T) {
	client := NewAPIClient("test-token")

	req, _ := http.NewRequest(http.MethodGet, "https://example.com", nil)
	client.setHeaders(req, nil)

	if auth := req.Header.Get("Authorization"); auth != "Bearer test-token" {
		t.Errorf("Authorization = %q, want %q", auth, "Bearer test-token")
	}
	if accept := req.Header.Get("Accept"); accept != "application/json" {
		t.Errorf("Accept = %q, want %q", accept, "application/json")
	}
	if ct := req.Header.Get("Content-Type"); ct != "" {
		t.Errorf("Content-Type = %q, want empty for GET", ct)
	}

	// POST request should have Content-Type
	req2, _ := http.NewRequest(http.MethodPost, "https://example.com", strings.NewReader("{}"))
	client.setHeaders(req2, nil)
	if ct := req2.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want %q", ct, "application/json")
	}
}

func TestAPIClient_Get(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if auth := r.Header.Get("Authorization"); auth != "Bearer test-token" {
			t.Errorf("Authorization = %q, want %q", auth, "Bearer test-token")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()

	client := NewAPIClient("test-token")
	client.baseURL = server.URL

	resp, err := client.get(context.Background(), "/dns-zones", nil)
	if err != nil {
		t.Fatalf("get() error = %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}

func TestAPIClient_Post(t *testing.T) {
	var receivedBody map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q, want %q", ct, "application/json")
		}
		_ = json.NewDecoder(r.Body).Decode(&receivedBody)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"test-123"}`))
	}))
	defer server.Close()

	client := NewAPIClient("test-token")
	client.baseURL = server.URL

	body := map[string]string{"type": "A", "name": "www", "value": "1.2.3.4"}
	resp, err := client.post(context.Background(), "/dns-zones/zone_123/records", body, nil)
	if err != nil {
		t.Fatalf("post() error = %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusCreated {
		t.Errorf("status = %d, want 201", resp.StatusCode)
	}
	if receivedBody["type"] != "A" {
		t.Errorf("received type = %q, want %q", receivedBody["type"], "A")
	}
}

func TestAPIClient_Delete(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("method = %s, want DELETE", r.Method)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := NewAPIClient("test-token")
	client.baseURL = server.URL

	resp, err := client.delete(context.Background(), "/dns-zones/zone_123/records/record_456", nil)
	if err != nil {
		t.Fatalf("delete() error = %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("status = %d, want 204", resp.StatusCode)
	}
}

func TestAPIClient_RateLimitRetry(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if callCount < 3 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()

	client := NewAPIClient("test-token")
	client.baseURL = server.URL

	resp, err := client.get(context.Background(), "/dns-zones", nil)
	if err != nil {
		t.Fatalf("get() error = %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	if callCount != 3 {
		t.Errorf("callCount = %d, want 3 (2 rate-limited + 1 success)", callCount)
	}
}

func TestAPIClient_ServerErrorRetry(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if callCount < 2 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`internal error`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()

	client := NewAPIClient("test-token")
	client.baseURL = server.URL

	resp, err := client.get(context.Background(), "/dns-zones", nil)
	if err != nil {
		t.Fatalf("get() error = %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	if callCount != 2 {
		t.Errorf("callCount = %d, want 2 (1 error + 1 success)", callCount)
	}
}

// TestAPIClient_PostRetryResendsBody is a regression test: the http client
// consumes req.Body while sending, so before the fix a POST retried after a
// 5xx re-sent an empty body. Each attempt must carry the full JSON.
func TestAPIClient_PostRetryResendsBody(t *testing.T) {
	const wantBody = `{"name":"www.example.com"}`
	seenBodies := make([]string, 0, 2)
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		body, _ := io.ReadAll(r.Body)
		seenBodies = append(seenBodies, string(body))
		if callCount < 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewAPIClient("test-token")
	client.baseURL = server.URL

	resp, err := client.post(context.Background(), "/records", map[string]string{"name": "www.example.com"}, nil)
	if err != nil {
		t.Fatalf("post() error = %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if callCount != 2 {
		t.Fatalf("callCount = %d, want 2 (1 error + 1 success)", callCount)
	}
	for i, body := range seenBodies {
		if body != wantBody {
			t.Errorf("attempt %d body = %q, want %q", i+1, body, wantBody)
		}
	}
}

// TestAPIClient_RateLimitExhausted is a regression test: when every attempt
// is rate-limited, do() used to return (nil, nil) — the 429 branch never set
// lastErr — and callers deferred resp.Body.Close() on a nil response, which
// panicked. After exhausting the retries an error must be returned.
func TestAPIClient_RateLimitExhausted(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	client := NewAPIClient("test-token")
	client.baseURL = server.URL

	resp, err := client.get(context.Background(), "/dns-zones", nil)
	if resp != nil {
		_ = resp.Body.Close()
		t.Error("expected nil response after exhausted rate-limit retries")
	}
	if err == nil {
		t.Fatal("expected error after exhausted rate-limit retries, got nil")
	}
	if callCount != 3 {
		t.Errorf("callCount = %d, want 3 (every attempt rate-limited)", callCount)
	}
}

func TestAPIClient_MaxRetries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	client := NewAPIClient("test-token")
	client.baseURL = server.URL

	resp, err := client.get(context.Background(), "/dns-zones", nil)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if err == nil {
		t.Error("expected error after max retries, got nil")
	}
}

func TestCheckResponse(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		wantError bool
	}{
		{
			name:      "success",
			status:    http.StatusOK,
			body:      `{"data":[]}`,
			wantError: false,
		},
		{
			name:      "no content",
			status:    http.StatusNoContent,
			body:      "",
			wantError: false,
		},
		{
			name:   "problem details error",
			status: http.StatusBadRequest,
			body: `{
				"type": "https://developer.hostup.se/errors/invalid_request",
				"title": "Invalid request",
				"status": 400,
				"detail": "The request body failed validation.",
				"code": "invalid_request"
			}`,
			wantError: true,
		},
		{
			name:      "plain error",
			status:    http.StatusNotFound,
			body:      `not found`,
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := &http.Response{
				StatusCode: tt.status,
				Body:       io.NopCloser(strings.NewReader(tt.body)),
			}
			err := checkResponse(resp)
			if (err != nil) != tt.wantError {
				t.Errorf("checkResponse() error = %v, wantError %v", err, tt.wantError)
			}
		})
	}
}

func TestProblemDetails_Error(t *testing.T) {
	pd := ProblemDetails{
		Title:  "Invalid request",
		Detail: "The request body failed validation.",
	}
	expected := "Invalid request: The request body failed validation."
	if pd.Error() != expected {
		t.Errorf("Error() = %q, want %q", pd.Error(), expected)
	}
}

func TestParseRetryAfter(t *testing.T) {
	tests := []struct {
		name     string
		header   string
		expected time.Duration
	}{
		{
			name:     "valid seconds",
			header:   "30",
			expected: 30 * time.Second,
		},
		{
			name:     "zero seconds",
			header:   "0",
			expected: 0,
		},
		{
			name:     "invalid",
			header:   "abc",
			expected: 1 * time.Second, // default
		},
		{
			name:     "empty",
			header:   "",
			expected: 1 * time.Second, // default
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := http.Header{}
			if tt.header != "" {
				h.Set("Retry-After", tt.header)
			}
			got := parseRetryAfter(h)
			if got != tt.expected {
				t.Errorf("parseRetryAfter() = %v, want %v", got, tt.expected)
			}
		})
	}
}

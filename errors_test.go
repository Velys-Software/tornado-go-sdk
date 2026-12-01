package tornado

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func asAPIError(t *testing.T, err error) *APIError {
	t.Helper()
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	return apiErr
}

func TestAPIErrorFromJSONBody(t *testing.T) {
	_, c := newFakeAPI(t, jsonHandler(403, `{
		"error": "budget_paused",
		"message": "Monthly budget reached.",
		"billing_url": "https://dash.tornadoapi.io/dashboard/billing"
	}`))
	_, err := c.CreateJob(ctxT(t), &CreateJobRequest{URL: "https://youtu.be/x"})
	apiErr := asAPIError(t, err)
	if apiErr.StatusCode != 403 || apiErr.Code != ErrCodeBudgetPaused || apiErr.Message != "Monthly budget reached." {
		t.Fatalf("unexpected error fields: %+v", apiErr)
	}
	if apiErr.Method != "POST" || apiErr.Path != "/jobs" {
		t.Fatalf("method/path = %s %s", apiErr.Method, apiErr.Path)
	}
	if !strings.Contains(string(apiErr.Body), "billing_url") {
		t.Fatal("raw body not kept")
	}
	if !IsForbidden(err) || IsNotFound(err) {
		t.Fatal("status helpers disagree")
	}
	want := "tornado: POST /jobs: HTTP 403: budget_paused: Monthly budget reached."
	if apiErr.Error() != want {
		t.Fatalf("Error() = %q, want %q", apiErr.Error(), want)
	}
}

func TestAPIErrorWithoutJSONBody(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		contentType string
		body        string
		wantMessage string
	}{
		{"401 empty body", 401, "", "", ""},
		{"404 null body", 404, "application/json", "null", ""},
		{"422 plain text", 422, "text/plain", "Failed to deserialize the JSON body: missing field `url`", "Failed to deserialize the JSON body: missing field `url`"},
		{"413 plain text", 413, "text/plain", "length limit exceeded\n", "length limit exceeded"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, c := newFakeAPI(t, func(w http.ResponseWriter, _ *http.Request) {
				if tc.contentType != "" {
					w.Header().Set("Content-Type", tc.contentType)
				}
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			})
			_, err := c.GetJob(ctxT(t), "550e8400-e29b-41d4-a716-446655440000")
			apiErr := asAPIError(t, err)
			if apiErr.StatusCode != tc.status || apiErr.Code != "" || apiErr.Message != tc.wantMessage {
				t.Fatalf("got %+v", apiErr)
			}
		})
	}
}

func TestIsNotFoundAndUnauthorized(t *testing.T) {
	_, c := newFakeAPI(t, jsonHandler(404, `null`))
	_, err := c.GetBatch(ctxT(t), "b1")
	if !IsNotFound(err) {
		t.Fatalf("IsNotFound = false for %v", err)
	}
	_, c = newFakeAPI(t, jsonHandler(401, `{"error":"invalid_api_key"}`))
	_, err = c.GetUsage(ctxT(t))
	if !IsUnauthorized(err) || asAPIError(t, err).Code != ErrCodeInvalidAPIKey {
		t.Fatalf("got %v", err)
	}
}

func TestAPIErrorNeverContainsKey(t *testing.T) {
	// A server that echoes the key back must not make it reach the error.
	_, c := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("x-api-key")
		writeJSON(w, 401, `{"error":"invalid_api_key","message":"unknown key `+key+`"}`)
	})
	_, err := c.GetUsage(ctxT(t))
	apiErr := asAPIError(t, err)
	if strings.Contains(err.Error(), testKey) || strings.Contains(string(apiErr.Body), testKey) || strings.Contains(apiErr.Message, testKey) {
		t.Fatalf("the error leaks the key: %v / %s", err, apiErr.Body)
	}
	if !strings.Contains(apiErr.Message, "[REDACTED]") {
		t.Fatalf("expected the key to be replaced, got %q", apiErr.Message)
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		in   string
		want time.Duration
		ok   bool
	}{
		{"1", time.Second, true},
		{" 30 ", 30 * time.Second, true},
		{"0", 0, true},
		{"-5", 0, false},
		{"soon", 0, false},
		{"", 0, false},
		{now.Add(90 * time.Second).Format(http.TimeFormat), 90 * time.Second, true},
		{now.Add(-time.Minute).Format(http.TimeFormat), 0, true},
		{"99999999999999", maxRetryAdvice, true},
	}
	for _, tc := range cases {
		got, ok := parseRetryAfter(tc.in, now)
		if got != tc.want || ok != tc.ok {
			t.Errorf("parseRetryAfter(%q) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestRetryAfterFromBodyAndHeader(t *testing.T) {
	_, c := newFakeAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "4")
		writeJSON(w, 503, `{"error":"Service is draining, try another node","retry_after":30}`)
	}, WithMaxRetries(0))
	_, err := c.GetUsage(ctxT(t))
	if got := asAPIError(t, err).RetryAfter; got != 4*time.Second {
		t.Fatalf("the header must win over the body: got %v", got)
	}

	_, c = newFakeAPI(t, jsonHandler(503, `{"error":"Server is at capacity","retry_after":2}`), WithMaxRetries(0))
	_, err = c.GetUsage(ctxT(t))
	if got := asAPIError(t, err).RetryAfter; got != 2*time.Second {
		t.Fatalf("body retry_after ignored: got %v", got)
	}
}

package tornado

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Stable values of the "error" field documented in the API reference.
// The field can also hold a human-readable sentence; branch on the HTTP
// status first, then on these codes.
const (
	ErrCodeInvalidAPIKey                      = "invalid_api_key"
	ErrCodeTrialExpired                       = "trial_expired"
	ErrCodeKeyPaused                          = "key_paused"
	ErrCodeBudgetPaused                       = "budget_paused"
	ErrCodeSubscriptionSuspended              = "subscription_suspended"
	ErrCodeRateLimitExceeded                  = "rate_limit_exceeded"
	ErrCodeInternalError                      = "internal_error"
	ErrCodeBillingStatusUnavailable           = "billing_status_unavailable"
	ErrCodeRateLimiterUnavailable             = "rate_limiter_unavailable"
	ErrCodeStorageProviderNotConfigured       = "storage_provider_not_configured"
	ErrCodeStorageAndStorageProviderExclusive = "storage_and_storage_provider_are_exclusive"
	ErrCodeCredentialEncryptionUnavailable    = "credential_encryption_unavailable"
)

// ErrWaitTimeout is returned (wrapped) by WaitForJob and WaitForBatch when
// the wait's own Timeout elapses before the job or batch is final. The job
// keeps running on the server; poll it again later instead of resubmitting.
var ErrWaitTimeout = errors.New("tornado: wait timed out")

// APIError is returned for any non-2xx HTTP response.
//
// Some rejections carry no JSON body (a missing key returns 401 with an empty
// body; a malformed request returns 400, 413, 415 or 422 with plain text).
// In those cases Code is empty and Message holds the plain-text body, if any.
type APIError struct {
	// StatusCode is the HTTP status code.
	StatusCode int
	// Method and Path identify the request, for example "GET" and "/jobs/123".
	Method string
	Path   string
	// Code is the "error" field of a JSON body: a stable code such as
	// "rate_limit_exceeded" or "key_paused" (list: docs api-reference/errors).
	// Responses from before December 2026 could carry a sentence here.
	Code string
	// Message is the "message" field of a JSON body, or the plain-text body.
	Message string
	// RetryAfter is the delay advised by the Retry-After header, or by the
	// "retry_after" field of the JSON body when the header is absent.
	// Zero when the response gave no advice.
	RetryAfter time.Duration
	// Body is the raw response body, for fields this type does not model
	// (for example "billing_url", "hint" or "limit_requests_per_second").
	Body []byte
}

// Error implements the error interface.
func (e *APIError) Error() string {
	var b strings.Builder
	b.WriteString("tornado: ")
	if e.Method != "" {
		b.WriteString(e.Method)
		b.WriteString(" ")
		b.WriteString(e.Path)
		b.WriteString(": ")
	}
	fmt.Fprintf(&b, "HTTP %d", e.StatusCode)
	if e.Code != "" {
		b.WriteString(": ")
		b.WriteString(e.Code)
	}
	if e.Message != "" && e.Message != e.Code {
		b.WriteString(": ")
		b.WriteString(e.Message)
	}
	return b.String()
}

// IsNotFound reports whether err is an *APIError with status 404.
func IsNotFound(err error) bool { return hasStatus(err, http.StatusNotFound) }

// IsUnauthorized reports whether err is an *APIError with status 401.
func IsUnauthorized(err error) bool { return hasStatus(err, http.StatusUnauthorized) }

// IsForbidden reports whether err is an *APIError with status 403
// (quota exceeded, paused key, IP not allowed, plan restriction, ...).
func IsForbidden(err error) bool { return hasStatus(err, http.StatusForbidden) }

// IsRateLimited reports whether err is an *APIError with status 429.
func IsRateLimited(err error) bool { return hasStatus(err, http.StatusTooManyRequests) }

func hasStatus(err error, status int) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == status
}

// newAPIError builds an APIError from a response. The API key is scrubbed
// from every text field so it can never surface in an error message.
func newAPIError(resp *http.Response, method, path string, body []byte, apiKey string, now time.Time) *APIError {
	e := &APIError{
		StatusCode: resp.StatusCode,
		Method:     method,
		Path:       path,
		Body:       body,
	}
	trimmed := strings.TrimSpace(string(body))
	var payload struct {
		Error      json.RawMessage `json:"error"`
		Message    json.RawMessage `json:"message"`
		RetryAfter json.RawMessage `json:"retry_after"`
	}
	if strings.HasPrefix(trimmed, "{") && json.Unmarshal(body, &payload) == nil {
		e.Code = jsonText(payload.Error)
		e.Message = jsonText(payload.Message)
		if secs, ok := jsonNumber(payload.RetryAfter); ok && secs > 0 {
			e.RetryAfter = secondsToDuration(secs)
		}
	} else if trimmed != "null" {
		e.Message = trimmed
	}
	if d, ok := parseRetryAfter(resp.Header.Get("Retry-After"), now); ok {
		e.RetryAfter = d
	}
	if apiKey != "" {
		e.Code = strings.ReplaceAll(e.Code, apiKey, redacted)
		e.Message = strings.ReplaceAll(e.Message, apiKey, redacted)
		if strings.Contains(string(e.Body), apiKey) {
			e.Body = []byte(strings.ReplaceAll(string(e.Body), apiKey, redacted))
		}
	}
	return e
}

// jsonText returns a JSON string as-is, or any other JSON value as text.
func jsonText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

func jsonNumber(raw json.RawMessage) (float64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return f, true
	}
	return 0, false
}

// maxRetryAdvice bounds a parsed Retry-After so absurd values cannot
// overflow time.Duration. The retry loop never waits that long anyway.
const maxRetryAdvice = 24 * time.Hour

func secondsToDuration(secs float64) time.Duration {
	if secs >= maxRetryAdvice.Seconds() {
		return maxRetryAdvice
	}
	return time.Duration(secs * float64(time.Second))
}

// parseRetryAfter reads a Retry-After header in either of its HTTP forms:
// a number of seconds or an HTTP date.
func parseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil {
		if secs < 0 {
			return 0, false
		}
		return secondsToDuration(float64(secs)), true
	}
	if t, err := http.ParseTime(v); err == nil {
		d := t.Sub(now)
		if d < 0 {
			d = 0
		}
		if d > maxRetryAdvice {
			d = maxRetryAdvice
		}
		return d, true
	}
	return 0, false
}

package tornado

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Version is the version of this SDK.
const Version = "0.1.1"

// UserAgent is sent with every request. The API sits behind a Cloudflare
// rule that refuses requests without a recognisable User-Agent
// ("error code: 1010").
const UserAgent = "tornado-sdk-go/" + Version

// DefaultBaseURL is the production API endpoint.
const DefaultBaseURL = "https://api.tornadoapi.io"

const (
	defaultTimeout    = 60 * time.Second
	defaultMaxRetries = 3
	defaultBaseDelay  = 500 * time.Millisecond
	defaultMaxDelay   = 60 * time.Second

	// maxResponseBytes bounds how much of a response body is read.
	maxResponseBytes = 64 << 20

	apiKeyHeader = "x-api-key"
	redacted     = "[REDACTED]"
)

// Client calls the Tornado API. It is safe for concurrent use; create one
// and reuse it.
type Client struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
	timeout    time.Duration
	maxRetries int
	baseDelay  time.Duration
	maxDelay   time.Duration

	// Hooks replaced by tests.
	sleep func(ctx context.Context, d time.Duration) error
	now   func() time.Time
}

// Option configures a Client.
type Option func(*Client)

// WithBaseURL sets the API base URL. The default is DefaultBaseURL.
func WithBaseURL(baseURL string) Option {
	return func(c *Client) { c.baseURL = baseURL }
}

// WithHTTPClient sets the *http.Client used to send requests. The client is
// copied: its redirect policy is wrapped so that a redirect to another origin
// (scheme, host and port), or one that would turn a write into a GET, is not
// followed but returned as an *APIError. HTTP to HTTPS on one host is followed.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) { c.httpClient = hc }
}

// WithTimeout sets the time limit of each HTTP attempt (default 60s).
// Zero disables the per-attempt limit; the context still applies.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) { c.timeout = d }
}

// WithMaxRetries sets how many times a request answered with 429 or 5xx is
// retried (default 3). Zero disables retries.
func WithMaxRetries(n int) Option {
	return func(c *Client) { c.maxRetries = n }
}

// WithRetryBackoff sets the retry delays: the first wait is between base/2
// and base, and each next range doubles, capped at max (defaults 500ms and
// 60s). A
// Retry-After advice from the API replaces the computed delay; when that
// advice exceeds max, the request is not retried and the *APIError is
// returned with its RetryAfter set.
func WithRetryBackoff(base, max time.Duration) Option {
	return func(c *Client) {
		c.baseDelay = base
		c.maxDelay = max
	}
}

// NewClient returns a client authenticated with apiKey.
func NewClient(apiKey string, opts ...Option) (*Client, error) {
	c := &Client{
		apiKey:     apiKey,
		baseURL:    DefaultBaseURL,
		timeout:    defaultTimeout,
		maxRetries: defaultMaxRetries,
		baseDelay:  defaultBaseDelay,
		maxDelay:   defaultMaxDelay,
		sleep:      sleepContext,
		now:        time.Now,
	}
	for _, opt := range opts {
		opt(c)
	}
	if strings.TrimSpace(c.apiKey) == "" {
		return nil, errors.New("tornado: API key is empty")
	}
	if !validHeaderValue(c.apiKey) {
		return nil, errors.New("tornado: API key contains characters not allowed in an HTTP header")
	}
	u, err := url.Parse(c.baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("tornado: invalid base URL %q", c.baseURL)
	}
	c.baseURL = strings.TrimRight(c.baseURL, "/")
	if c.timeout < 0 || c.maxRetries < 0 || c.baseDelay < 0 || c.maxDelay < 0 {
		return nil, errors.New("tornado: timeout, retry count and retry delays must not be negative")
	}
	c.httpClient = guardRedirects(c.httpClient)
	return c, nil
}

// Format implements fmt.Formatter so that printing a Client with any verb
// never reveals the API key.
func (c Client) Format(f fmt.State, _ rune) {
	fmt.Fprintf(f, "tornado.Client{BaseURL: %q, APIKey: %s}", c.baseURL, redacted)
}

// Secret is a string that fmt prints as [REDACTED]. It is used for
// credentials carried in request types (cookies, storage keys) and is sent
// to the API unchanged.
type Secret string

// Format implements fmt.Formatter.
func (s Secret) Format(f fmt.State, _ rune) {
	if s != "" {
		io.WriteString(f, redacted)
	}
}

func validHeaderValue(v string) bool {
	for i := 0; i < len(v); i++ {
		b := v[i]
		if (b < 0x20 && b != '\t') || b == 0x7f {
			return false
		}
	}
	return true
}

// guardRedirects returns a copy of hc that follows a redirect only to where
// the API key was given for, and with the same method. Otherwise the caller
// gets the 3xx as an *APIError.
func guardRedirects(hc *http.Client) *http.Client {
	var cp http.Client
	if hc != nil {
		cp = *hc
	}
	next := cp.CheckRedirect
	cp.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		// Following with another method would report a write as done after a
		// mere GET.
		if !trustedRedirect(via[0].URL, req.URL) || req.Method != via[0].Method {
			return http.ErrUseLastResponse
		}
		if next != nil {
			return next(req, via)
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	return &cp
}

// trustedRedirect reports whether to has the origin of from, or is the same
// host upgraded to HTTPS. Every route needs the API key, so a redirect that
// may not carry it has no useful answer.
func trustedRedirect(from, to *url.URL) bool {
	if !strings.EqualFold(from.Hostname(), to.Hostname()) {
		return false
	}
	if from.Scheme == "http" && to.Scheme == "https" {
		return true
	}
	return from.Scheme == to.Scheme && effectivePort(from) == effectivePort(to)
}

func effectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// call describes one API request.
type call struct {
	method string
	path   string // already escaped
	query  url.Values
	body   any
	// idempotent requests are retried on 5xx and on transport errors.
	// Every request is retried on 429. The others create jobs.
	idempotent bool
	// refusedAgain, if set, decides the result of a 400 that follows a first
	// failure after which the API may have done the work: the 400 can then
	// mean "already done".
	refusedAgain func(refusal, first error) error
}

// do sends the request, retries it when allowed and decodes a 2xx JSON
// response into out.
func (c *Client) do(ctx context.Context, cl call, out any) error {
	if ctx == nil {
		return errors.New("tornado: nil context")
	}
	var payload []byte
	if cl.body != nil {
		var err error
		if payload, err = json.Marshal(cl.body); err != nil {
			return fmt.Errorf("tornado: encode %s %s request: %w", cl.method, cl.path, err)
		}
	}
	target := c.baseURL + cl.path
	if len(cl.query) > 0 {
		target += "?" + cl.query.Encode()
	}

	var first error // first failure after which the API may have done the work
	for attempt := 0; ; attempt++ {
		resp, body, err := c.send(ctx, cl.method, target, payload)
		confirmed := resp != nil && resp.StatusCode >= 200 && resp.StatusCode < 300
		if confirmed && (err == nil || !cl.idempotent) {
			if err == nil {
				err = decode(resp, body, out)
			}
			if err == nil {
				return nil
			}
			if !cl.idempotent {
				err = fmt.Errorf("the job was created, but its ID was lost; look for it with ListJobs before sending again: %w", err)
			}
			return fmt.Errorf("tornado: %s %s: %w", cl.method, cl.path, err)
		}
		if err != nil {
			err = fmt.Errorf("tornado: %s %s: %w", cl.method, cl.path, err)
			if ctx.Err() != nil || !cl.idempotent || attempt >= c.maxRetries {
				return err
			}
			if werr := c.wait(ctx, c.backoff(attempt)); werr != nil {
				return abandoned(ctx, err)
			}
			if first == nil && !neverSent(err) {
				first = err
			}
			continue
		}

		apiErr := newAPIError(resp, cl.method, cl.path, body, c.apiKey, c.now())
		if resp.StatusCode == http.StatusBadRequest && first != nil && cl.refusedAgain != nil {
			return cl.refusedAgain(apiErr, first)
		}
		if resp.StatusCode >= 500 && first == nil {
			first = apiErr
		}
		if attempt >= c.maxRetries || !retryableStatus(resp.StatusCode, cl.idempotent) {
			return apiErr
		}
		delay := apiErr.RetryAfter
		if delay == 0 {
			delay = c.backoff(attempt)
		} else if delay > c.maxDelay {
			return apiErr
		}
		if werr := c.wait(ctx, delay); werr != nil {
			return abandoned(ctx, apiErr)
		}
	}
}

// decode reads a complete 2xx response into out.
func decode(resp *http.Response, body []byte, out any) error {
	if len(bytes.TrimSpace(body)) == 0 {
		return fmt.Errorf("empty response body (HTTP %d)", resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

// neverSent reports whether err means that no connection was opened.
func neverSent(err error) bool {
	var opErr *net.OpError
	return errors.As(err, &opErr) && opErr.Op == "dial"
}

// abandoned returns err, wrapped with the context error when the context
// ended during a retry wait, so errors.Is(err, context.Canceled) holds.
func abandoned(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(err, ctxErr) {
		return fmt.Errorf("%w (retry abandoned: %w)", err, ctxErr)
	}
	return err
}

// send performs a single HTTP attempt and reads the whole response body. The
// response is returned with the error when only its body could not be read.
func (c *Client) send(ctx context.Context, method, target string, payload []byte) (*http.Response, []byte, error) {
	attemptCtx := ctx
	if c.timeout > 0 {
		var cancel context.CancelFunc
		attemptCtx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	var reqBody io.Reader
	if payload != nil {
		reqBody = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(attemptCtx, method, target, reqBody)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set(apiKeyHeader, c.apiKey)
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return resp, nil, fmt.Errorf("read response body: %w", err)
	}
	if len(body) > maxResponseBytes {
		return resp, nil, fmt.Errorf("response body larger than %d bytes", maxResponseBytes)
	}
	return resp, body, nil
}

// retryableStatus reports whether a response status may be retried.
// 429 means the request was refused before any work, so it is always safe.
// A 5xx is retried only for idempotent requests: the API documents that a
// 503 on job admission can follow a write whose acknowledgement was lost.
func retryableStatus(status int, idempotent bool) bool {
	if status == http.StatusTooManyRequests {
		return true
	}
	return status >= 500 && status <= 599 && idempotent
}

// backoff returns the delay before retry number attempt+1: an exponential
// delay with "equal jitter", so successive waits never shrink until the cap.
func (c *Client) backoff(attempt int) time.Duration {
	d := c.baseDelay
	for i := 0; i < attempt && d < c.maxDelay; i++ {
		d *= 2
	}
	if d > c.maxDelay {
		d = c.maxDelay
	}
	if d <= 0 {
		return 0
	}
	half := d / 2
	return half + time.Duration(rand.Int64N(int64(d-half)+1))
}

// wait sleeps for d unless the context ends first or its deadline leaves
// too little time, in which case it returns an error without sleeping.
func (c *Client) wait(ctx context.Context, d time.Duration) error {
	if dl, ok := ctx.Deadline(); ok && dl.Sub(c.now()) < d {
		return context.DeadlineExceeded
	}
	return c.sleep(ctx, d)
}

// escapeID validates a path identifier and escapes it.
func escapeID(kind, id string) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", fmt.Errorf("tornado: %s ID is empty", kind)
	}
	if id == "." || id == ".." {
		// Escaping leaves dots as they are: the URL could lead to another route.
		return "", fmt.Errorf("tornado: %s ID is invalid", kind)
	}
	return url.PathEscape(id), nil
}

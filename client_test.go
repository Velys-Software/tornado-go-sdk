package tornado

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestNewClientValidation(t *testing.T) {
	cases := []struct {
		name string
		key  string
		opts []Option
	}{
		{"empty key", "", nil},
		{"blank key", "   ", nil},
		{"key with newline", "sk_abc\nX-Evil: 1", nil},
		{"relative base URL", testKey, []Option{WithBaseURL("/api")}},
		{"ftp base URL", testKey, []Option{WithBaseURL("ftp://example.com")}},
		{"negative timeout", testKey, []Option{WithTimeout(-time.Second)}},
		{"negative retries", testKey, []Option{WithMaxRetries(-1)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := NewClient(tc.key, tc.opts...)
			if err == nil || c != nil {
				t.Fatalf("expected an error, got client %v", c)
			}
			if tc.key != "" && strings.Contains(err.Error(), tc.key) {
				t.Fatalf("error leaks the key: %v", err)
			}
		})
	}

	c, err := NewClient(testKey, WithBaseURL("https://example.test/"))
	if err != nil {
		t.Fatal(err)
	}
	if c.baseURL != "https://example.test" {
		t.Fatalf("trailing slash not trimmed: %q", c.baseURL)
	}
	if def, _ := NewClient(testKey); def.baseURL != DefaultBaseURL {
		t.Fatalf("default base URL = %q", def.baseURL)
	}
}

func TestRequestHeaders(t *testing.T) {
	f, c := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			writeJSON(w, 201, `{"job_id":"j1"}`)
			return
		}
		writeJSON(w, 200, `{"client_name":"x","usage_count":1,"storage_usage_gb":0}`)
	})
	ctx := ctxT(t)
	if _, err := c.GetUsage(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateJob(ctx, &CreateJobRequest{URL: "https://youtu.be/x"}); err != nil {
		t.Fatal(err)
	}
	reqs := f.requests()
	if len(reqs) != 2 {
		t.Fatalf("got %d requests", len(reqs))
	}
	for _, r := range reqs {
		if got := r.Header.Get("x-api-key"); got != testKey {
			t.Errorf("%s %s: x-api-key = %q", r.Method, r.Path, got)
		}
		if got := r.Header.Get("User-Agent"); got != "tornado-sdk-go/"+Version {
			t.Errorf("%s %s: User-Agent = %q", r.Method, r.Path, got)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q", got)
		}
	}
	if reqs[0].ContentType != "" || len(reqs[0].Body) != 0 {
		t.Errorf("GET sent a body or Content-Type: %q %q", reqs[0].ContentType, reqs[0].Body)
	}
	if reqs[1].ContentType != "application/json" {
		t.Errorf("POST Content-Type = %q", reqs[1].ContentType)
	}
}

func TestClientNeverPrintsKey(t *testing.T) {
	c, err := NewClient(testKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d", "%T"} {
		for _, arg := range []any{c, *c} {
			out := fmt.Sprintf(verb, arg)
			if strings.Contains(out, testKey) || strings.Contains(out, fmt.Sprintf("%x", testKey)) {
				t.Errorf("fmt %s leaks the key: %s", verb, out)
			}
		}
	}
	if out := fmt.Sprint(c); !strings.Contains(out, "[REDACTED]") {
		t.Errorf("expected a redacted marker, got %s", out)
	}
	wrapper := struct{ C *Client }{c}
	if out := fmt.Sprintf("%+v", wrapper); strings.Contains(out, testKey) {
		t.Errorf("nested client leaks the key: %s", out)
	}
	if b, _ := json.Marshal(c); strings.Contains(string(b), testKey) {
		t.Errorf("JSON leaks the key: %s", b)
	}
}

func TestSecretIsRedactedButSent(t *testing.T) {
	req := CreateJobRequest{
		URL:     "https://www.youtube.com/watch?v=x",
		Cookies: "SID\tsecret-cookie",
		Storage: &InlineStorage{Provider: ProviderS3, AccessKey: "AKIA", SecretKey: "s3-secret-value"},
	}
	for _, verb := range []string{"%v", "%+v", "%#v"} {
		out := fmt.Sprintf(verb, req) + fmt.Sprintf(verb, *req.Storage)
		if strings.Contains(out, "secret-cookie") || strings.Contains(out, "s3-secret-value") {
			t.Errorf("fmt %s leaks a secret: %s", verb, out)
		}
	}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "s3-secret-value") || !strings.Contains(string(b), `SID\tsecret-cookie`) {
		t.Fatalf("secrets must be sent to the API unchanged: %s", b)
	}
	if fmt.Sprint(Secret("")) != "" {
		t.Error("an empty secret should print nothing")
	}
}

// roundTrip answers requests without a network.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// everyCall holds each method of Client that calls the API, by name; a name
// can continue after a space to cover several forms of one method.
var everyCall = map[string]func(context.Context, *Client) error{
	"CreateJob": func(ctx context.Context, c *Client) error {
		_, err := c.CreateJob(ctx, &CreateJobRequest{URL: "https://youtu.be/x", Cookies: "secret-cookie"})
		return err
	},
	"CreateBulkJobs": func(ctx context.Context, c *Client) error {
		_, err := c.CreateBulkJobs(ctx, &BulkRequest{Jobs: []BulkJob{{URL: "https://youtu.be/x"}}})
		return err
	},
	"GetJob":    func(ctx context.Context, c *Client) error { _, err := c.GetJob(ctx, "j1"); return err },
	"ListJobs":  func(ctx context.Context, c *Client) error { _, err := c.ListJobs(ctx, nil); return err },
	"CancelJob": func(ctx context.Context, c *Client) error { _, err := c.CancelJob(ctx, "j1"); return err },
	"RetryJob":  func(ctx context.Context, c *Client) error { _, err := c.RetryJob(ctx, "j1"); return err },
	"DeleteJobFile": func(ctx context.Context, c *Client) error {
		_, err := c.DeleteJobFile(ctx, "j1", nil)
		return err
	},
	"DeleteJobFile with storage": func(ctx context.Context, c *Client) error {
		_, err := c.DeleteJobFile(ctx, "j1", &InlineStorage{Provider: ProviderS3, SecretKey: "secret"})
		return err
	},
	"WaitForJob": func(ctx context.Context, c *Client) error { _, err := c.WaitForJob(ctx, "j1", nil); return err },
	"GetBatch":   func(ctx context.Context, c *Client) error { _, err := c.GetBatch(ctx, "b1"); return err },
	"RenameBatchJobs": func(ctx context.Context, c *Client) error {
		_, err := c.RenameBatchJobs(ctx, "b1", []BatchRename{{JobID: "j1", Filename: "f"}})
		return err
	},
	"StartBatch":   func(ctx context.Context, c *Client) error { _, err := c.StartBatch(ctx, "b1"); return err },
	"WaitForBatch": func(ctx context.Context, c *Client) error { _, err := c.WaitForBatch(ctx, "b1", nil); return err },
	"GetMetadata": func(ctx context.Context, c *Client) error {
		_, err := c.GetMetadata(ctx, "https://youtu.be/x")
		return err
	},
	"IsShort": func(ctx context.Context, c *Client) error { _, err := c.IsShort(ctx, "https://youtu.be/x"); return err },
	"SpotifyShowHasVideo": func(ctx context.Context, c *Client) error {
		_, err := c.SpotifyShowHasVideo(ctx, "s1")
		return err
	},
	"GetUsage": func(ctx context.Context, c *Client) error { _, err := c.GetUsage(ctx); return err },
}

func TestEveryCallIsListed(t *testing.T) {
	listed := map[string]bool{"Format": true} // not an API call
	for name := range everyCall {
		listed[strings.Fields(name)[0]] = true
	}
	client := reflect.TypeOf(&Client{})
	for i := 0; i < client.NumMethod(); i++ {
		if name := client.Method(i).Name; !listed[name] {
			t.Errorf("everyCall lacks Client.%s", name)
		}
	}
}

// redirected runs call on a client for base, whose every answer is a redirect
// to target, and returns the requests received at target.
func redirected(t *testing.T, base, target string, status int, call func(context.Context, *Client) error) ([]*http.Request, error) {
	t.Helper()
	var followed []*http.Request
	c, err := NewClient(testKey, WithBaseURL(base), WithHTTPClient(&http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		if r.URL.Scheme+"://"+r.URL.Host == base {
			rec.Header().Set("Location", target+r.URL.Path)
			rec.WriteHeader(status)
		} else {
			followed = append(followed, r)
			writeJSON(rec, 200, `{"id":"j1","job_id":"j1","status":"Completed","total_episodes":1,"completed_episodes":1}`)
		}
		return rec.Result(), nil
	})}))
	if err != nil {
		t.Fatal(err)
	}
	err = call(ctxT(t), c)
	return followed, err
}

func TestRedirectOutsideTheOriginIsNotFollowed(t *testing.T) {
	const base = "https://api.example.test"
	for kind, target := range map[string]string{
		"another host":             "https://other.example.test",
		"another port":             "https://api.example.test:8443",
		"same host in plain HTTP":  "http://api.example.test",
		"same host, HTTP on a 443": "http://api.example.test:443",
	} {
		for name, call := range everyCall {
			for _, status := range []int{302, 307, 308} {
				followed, err := redirected(t, base, target, status, call)
				for _, r := range followed {
					t.Errorf("%s, %s, %d: %s sent to %s", name, kind, status, r.Method, target)
				}
				if err == nil {
					t.Errorf("%s, %s, %d: success reported", name, kind, status)
				} else if got := asAPIError(t, err).StatusCode; got != status {
					t.Errorf("%s, %s: status %d, want %d", name, kind, got, status)
				}
			}
		}
	}
}

func TestRedirectToTheSameOriginOrItsHTTPSIsFollowed(t *testing.T) {
	for _, tc := range []struct{ base, target string }{
		{"https://api.example.test", "https://API.example.test:443"},
		{"http://api.example.test", "http://api.example.test:80"},
		{"http://api.example.test", "https://api.example.test"},
		{"http://api.example.test:8080", "https://api.example.test:8443"},
	} {
		for name, call := range everyCall {
			followed, err := redirected(t, tc.base, tc.target, 308, call)
			if err != nil || len(followed) != 1 || followed[0].Header.Get("x-api-key") != testKey || followed[0].UserAgent() != UserAgent {
				t.Errorf("%s, %s to %s: %d requests followed, err %v", name, tc.base, tc.target, len(followed), err)
			}
		}
	}
}

func TestRedirectOnSameHostKeepsKey(t *testing.T) {
	_, c := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/usage" {
			http.Redirect(w, r, "/usage2", http.StatusFound)
			return
		}
		if r.Header.Get("x-api-key") != testKey {
			writeJSON(w, 401, `{"error":"invalid_api_key"}`)
			return
		}
		writeJSON(w, 200, `{"client_name":"x","usage_count":0,"storage_usage_gb":0}`)
	})
	if _, err := c.GetUsage(ctxT(t)); err != nil {
		t.Fatal(err)
	}
}

func TestRedirectNeverTurnsAWriteIntoARead(t *testing.T) {
	calls := map[string]func(*Client) error{
		"CreateJob": func(c *Client) error {
			_, err := c.CreateJob(ctxT(t), &CreateJobRequest{URL: "https://youtu.be/x"})
			return err
		},
		"CancelJob": func(c *Client) error {
			_, err := c.CancelJob(ctxT(t), "j1")
			return err
		},
		"StartBatch": func(c *Client) error {
			_, err := c.StartBatch(ctxT(t), "b1")
			return err
		},
	}
	for name, fn := range calls {
		for _, status := range []int{301, 302, 303} {
			f, c := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasPrefix(r.URL.Path, "/v2/") {
					http.Redirect(w, r, "/v2"+r.URL.Path, status)
					return
				}
				writeJSON(w, 200, `{"jobs":[],"total":0,"id":"j1","status":"Processing"}`)
			})
			err := fn(c)
			if err == nil {
				t.Errorf("%s: success reported after a %d, but the server only saw a GET", name, status)
			} else if got := asAPIError(t, err).StatusCode; got != status {
				t.Errorf("%s: status %d, want %d", name, got, status)
			}
			if n := len(f.requests()); n != 1 {
				t.Errorf("%s: %d requests after a %d, want 1", name, n, status)
			}
		}
	}
}

func TestRedirectOnSameHostResendsBody(t *testing.T) {
	f, c := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/jobs" {
			http.Redirect(w, r, "/v2/jobs", http.StatusPermanentRedirect)
			return
		}
		writeJSON(w, 201, `{"job_id":"j1"}`)
	})
	created, err := c.CreateJob(ctxT(t), &CreateJobRequest{URL: "https://youtu.be/x"})
	if err != nil || created.JobID != "j1" {
		t.Fatalf("got %+v, %v", created, err)
	}
	last := f.requests()[1]
	if last.Method != "POST" || last.Header.Get("x-api-key") != testKey {
		t.Fatalf("redirected request: %s, key kept: %t", last.Method, last.Header.Get("x-api-key") == testKey)
	}
	assertJSONEqual(t, last.Body, `{"url":"https://youtu.be/x"}`)
}

func TestPerAttemptTimeout(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	_, c := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}, WithTimeout(50*time.Millisecond), WithMaxRetries(0))
	start := time.Now()
	_, err := c.GetUsage(ctxT(t))
	if err == nil {
		t.Fatal("expected a timeout error")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("timeout not applied")
	}
}

func TestContextCancelStopsRequest(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	_, c := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(30 * time.Millisecond); cancel() }()
	_, err := c.GetJob(ctx, "j1")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestCustomHTTPClientIsCopied(t *testing.T) {
	hc := &http.Client{Timeout: 5 * time.Second}
	c, err := NewClient(testKey, WithHTTPClient(hc))
	if err != nil {
		t.Fatal(err)
	}
	if c.httpClient == hc {
		t.Fatal("the caller's http.Client must not be modified")
	}
	if hc.CheckRedirect != nil {
		t.Fatal("the caller's redirect policy was changed")
	}
	if c.httpClient.Timeout != 5*time.Second {
		t.Fatal("settings of the caller's http.Client were lost")
	}
}

func TestInvalidJSONResponse(t *testing.T) {
	_, c := newFakeAPI(t, jsonHandler(200, `{"id":`))
	if _, err := c.GetJob(ctxT(t), "j1"); err == nil || !strings.Contains(err.Error(), "decode response") {
		t.Fatalf("expected a decode error, got %v", err)
	}
	_, c = newFakeAPI(t, jsonHandler(200, ``))
	if _, err := c.GetJob(ctxT(t), "j1"); err == nil || !strings.Contains(err.Error(), "empty response") {
		t.Fatalf("expected an empty-body error, got %v", err)
	}
}

func TestReadmeVersionsMatchTheConstant(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	versions := regexp.MustCompile(`\d+\.\d+\.\d+`).FindAllString(string(readme), -1)
	if len(versions) == 0 {
		t.Fatal("the README pins no version")
	}
	for _, v := range versions {
		if v != Version {
			t.Errorf("the README says %s, Version is %s", v, Version)
		}
	}
}

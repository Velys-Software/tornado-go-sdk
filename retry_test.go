package tornado

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// sequence answers each request with the next (status, body) pair and
// repeats the last one.
func sequence(steps ...[2]any) http.HandlerFunc {
	var n atomic.Int32
	return func(w http.ResponseWriter, _ *http.Request) {
		i := int(n.Add(1)) - 1
		if i >= len(steps) {
			i = len(steps) - 1
		}
		writeJSON(w, steps[i][0].(int), steps[i][1].(string))
	}
}

const usageOK = `{"client_name":"x","usage_count":1,"storage_usage_gb":0}`

func TestRetryOn5xxThenSuccess(t *testing.T) {
	f, c := newFakeAPI(t, sequence(
		[2]any{503, `{"error":"rate_limiter_unavailable"}`},
		[2]any{500, `{"error":"internal_error"}`},
		[2]any{502, ``},
		[2]any{200, usageOK},
	))
	u, err := c.GetUsage(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	if u.UsageCount != 1 || len(f.requests()) != 4 {
		t.Fatalf("usage %+v after %d requests", u, len(f.requests()))
	}
	sleeps := f.recordedSleeps()
	if len(sleeps) != 3 {
		t.Fatalf("expected 3 waits, got %v", sleeps)
	}
	for i := 1; i < len(sleeps); i++ {
		if sleeps[i] < sleeps[i-1] {
			t.Fatalf("waits must grow: %v", sleeps)
		}
	}
}

func TestRetryHonoursRetryAfterHeader(t *testing.T) {
	f, c := newFakeAPI(t, func() http.HandlerFunc {
		var n atomic.Int32
		return func(w http.ResponseWriter, _ *http.Request) {
			if n.Add(1) == 1 {
				w.Header().Set("Retry-After", "7")
				writeJSON(w, 429, `{"error":"rate_limit_exceeded","retry_after":1}`)
				return
			}
			writeJSON(w, 200, usageOK)
		}
	}())
	if _, err := c.GetUsage(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	if s := f.recordedSleeps(); len(s) != 1 || s[0] != 7*time.Second {
		t.Fatalf("expected one 7s wait, got %v", s)
	}
}

func TestRetryAfterFromJSONBodyIsHonoured(t *testing.T) {
	f, c := newFakeAPI(t, sequence(
		[2]any{503, `{"error":"Service is draining, try another node","retry_after":2}`},
		[2]any{200, usageOK},
	))
	if _, err := c.GetUsage(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	if s := f.recordedSleeps(); len(s) != 1 || s[0] != 2*time.Second {
		t.Fatalf("expected one 2s wait, got %v", s)
	}
}

func TestRetriesExhausted(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(502, `{"error":"bad gateway"}`), WithMaxRetries(2))
	_, err := c.GetUsage(ctxT(t))
	if got := asAPIError(t, err); got.StatusCode != 502 {
		t.Fatalf("got %v", err)
	}
	if n := len(f.requests()); n != 3 {
		t.Fatalf("expected 1 attempt + 2 retries, got %d requests", n)
	}
}

func TestNoRetryOn4xx(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 409, 413, 422} {
		f, c := newFakeAPI(t, jsonHandler(status, `{"error":"nope"}`))
		_, err := c.GetJob(ctxT(t), "j1")
		if asAPIError(t, err).StatusCode != status || len(f.requests()) != 1 {
			t.Fatalf("status %d: %d requests, err %v", status, len(f.requests()), err)
		}
	}
}

func TestMaxRetriesZeroDisablesRetries(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(429, `{"error":"rate_limit_exceeded"}`), WithMaxRetries(0))
	_, err := c.GetUsage(ctxT(t))
	if !IsRateLimited(err) || len(f.requests()) != 1 {
		t.Fatalf("%d requests, err %v", len(f.requests()), err)
	}
}

func TestJobCreationNotRetriedOn5xx(t *testing.T) {
	calls := map[string]func(*Client) error{
		"CreateJob": func(c *Client) error {
			_, err := c.CreateJob(ctxT(t), &CreateJobRequest{URL: "https://youtu.be/x"})
			return err
		},
		"CreateBulkJobs": func(c *Client) error {
			_, err := c.CreateBulkJobs(ctxT(t), &BulkRequest{Jobs: []BulkJob{{URL: "https://youtu.be/x"}}})
			return err
		},
		"RetryJob": func(c *Client) error {
			_, err := c.RetryJob(ctxT(t), "j1")
			return err
		},
	}
	for name, fn := range calls {
		f, c := newFakeAPI(t, jsonHandler(503, `{"error":"Service is draining, try another node","retry_after":1}`))
		err := fn(c)
		if asAPIError(t, err).StatusCode != 503 || len(f.requests()) != 1 {
			t.Errorf("%s: %d requests on 503, want 1", name, len(f.requests()))
		}

		f, c = newFakeAPI(t, sequence(
			[2]any{429, `{"error":"rate_limit_exceeded","retry_after":1}`},
			[2]any{201, `{"job_id":"j2","batch_id":"b","total_jobs":1,"job_ids":["j2"]}`},
		))
		if err := fn(c); err != nil {
			t.Errorf("%s: 429 not retried: %v", name, err)
		}
		if len(f.requests()) != 2 {
			t.Errorf("%s: %d requests on 429, want 2", name, len(f.requests()))
		}
	}
}

func TestRetryAfterLongerThanMaxDelayIsReturned(t *testing.T) {
	f, c := newFakeAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "120")
		writeJSON(w, 429, `{"error":"Server is at capacity, please retry later"}`)
	}, WithRetryBackoff(10*time.Millisecond, time.Minute))
	_, err := c.GetUsage(ctxT(t))
	apiErr := asAPIError(t, err)
	if apiErr.RetryAfter != 2*time.Minute || len(f.requests()) != 1 || len(f.recordedSleeps()) != 0 {
		t.Fatalf("RetryAfter %v, %d requests, waits %v", apiErr.RetryAfter, len(f.requests()), f.recordedSleeps())
	}
}

func TestRetryWaitBeyondContextDeadlineIsSkipped(t *testing.T) {
	f, c := newFakeAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		writeJSON(w, 429, `{"error":"rate_limit_exceeded"}`)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	_, err := c.GetUsage(ctx)
	if !IsRateLimited(err) {
		t.Fatalf("expected the 429 error, got %v", err)
	}
	if len(f.requests()) != 1 || len(f.recordedSleeps()) != 0 || time.Since(start) > time.Second {
		t.Fatal("the client waited although the context could not outlive the wait")
	}
}

func TestCancelDuringRetryWait(t *testing.T) {
	_, c := newFakeAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "5")
		writeJSON(w, 429, `{"error":"rate_limit_exceeded"}`)
	})
	c.sleep = sleepContext
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := c.GetUsage(ctx)
	if !errors.Is(err, context.Canceled) || !IsRateLimited(err) {
		t.Fatalf("expected both context.Canceled and the 429, got %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("cancellation did not interrupt the wait")
	}
}

// dropFirst closes the connection of the first request without answering.
func dropFirst(ok string) http.HandlerFunc {
	var n atomic.Int32
	return func(w http.ResponseWriter, _ *http.Request) {
		if n.Add(1) == 1 {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
			return
		}
		writeJSON(w, 200, ok)
	}
}

func TestTransportErrorRetriedForReads(t *testing.T) {
	f, c := newFakeAPI(t, dropFirst(usageOK))
	if _, err := c.GetUsage(ctxT(t)); err != nil {
		t.Fatalf("transport error not retried: %v", err)
	}
	if len(f.requests()) != 2 {
		t.Fatalf("%d requests", len(f.requests()))
	}
}

func TestTransportErrorNotRetriedForJobCreation(t *testing.T) {
	f, c := newFakeAPI(t, dropFirst(`{"job_id":"j1"}`))
	if _, err := c.CreateJob(ctxT(t), &CreateJobRequest{URL: "https://youtu.be/x"}); err == nil {
		t.Fatal("expected the transport error")
	}
	if len(f.requests()) != 1 {
		t.Fatalf("%d requests, want 1", len(f.requests()))
	}
}

func TestBackoffGrowsWithJitterAndCap(t *testing.T) {
	c, err := NewClient(testKey, WithRetryBackoff(100*time.Millisecond, 2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ {
		prev := time.Duration(0)
		for attempt := 0; attempt < 8; attempt++ {
			ceiling := 100 * time.Millisecond << attempt
			capped := ceiling > 2*time.Second
			if capped {
				ceiling = 2 * time.Second
			}
			d := c.backoff(attempt)
			if d < ceiling/2 || d > ceiling {
				t.Fatalf("attempt %d: %v outside [%v, %v]", attempt, d, ceiling/2, ceiling)
			}
			// Below the cap, each wait is at least as long as the previous one.
			if !capped && d < prev {
				t.Fatalf("attempt %d: wait shrank from %v to %v", attempt, prev, d)
			}
			prev = d
		}
	}
}

// TestRealRetryAfterSleep runs without the recorded-sleep hook to check the
// client really waits for Retry-After.
func TestRealRetryAfterSleep(t *testing.T) {
	_, c := newFakeAPI(t, func() http.HandlerFunc {
		var n atomic.Int32
		return func(w http.ResponseWriter, _ *http.Request) {
			if n.Add(1) == 1 {
				w.Header().Set("Retry-After", "1")
				writeJSON(w, 429, `{"error":"rate_limit_exceeded"}`)
				return
			}
			writeJSON(w, 200, usageOK)
		}
	}())
	c.sleep = sleepContext
	start := time.Now()
	if _, err := c.GetUsage(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < time.Second {
		t.Fatalf("returned after %v, before Retry-After elapsed", elapsed)
	}
}

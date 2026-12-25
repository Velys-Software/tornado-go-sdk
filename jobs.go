package tornado

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// CreateJob submits a URL for download (POST /jobs).
//
// For a single video the response carries JobID. For a Spotify show, a
// YouTube playlist (list=PL…, UU…, OL…) or a YouTube channel, the API creates
// a batch and the response carries BatchID instead; check IsBatch. Listing a
// large one can take minutes: see WithTimeout. Beyond about 2 minutes a gateway
// can answer 5xx while the batch is still created.
//
// The request is retried on 429 only: a 5xx is returned as is, because the
// API documents that it can follow a successful write. Check your jobs with
// ListJobs before submitting again. The same holds when the API confirmed the
// creation but its answer was cut: the error then says that the ID was lost.
func (c *Client) CreateJob(ctx context.Context, req *CreateJobRequest) (*CreateJobResponse, error) {
	if req == nil || req.URL == "" {
		return nil, errors.New("tornado: CreateJobRequest.URL is required")
	}
	var out CreateJobResponse
	err := c.do(ctx, call{method: http.MethodPost, path: "/jobs", body: req}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// GetJob returns the current state of a job (GET /jobs/{id}).
func (c *Client) GetJob(ctx context.Context, jobID string) (*Job, error) {
	id, err := escapeID("job", jobID)
	if err != nil {
		return nil, err
	}
	var out Job
	if err := c.do(ctx, call{method: http.MethodGet, path: "/jobs/" + id, idempotent: true}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListJobs lists your jobs, newest first (GET /jobs). params may be nil.
func (c *Client) ListJobs(ctx context.Context, params *ListJobsParams) (*JobList, error) {
	q := url.Values{}
	if params != nil {
		if params.Limit != 0 {
			q.Set("limit", strconv.Itoa(params.Limit))
		}
		if params.Offset != 0 {
			q.Set("offset", strconv.Itoa(params.Offset))
		}
		if params.Status != "" {
			q.Set("status", params.Status.listFilter())
		}
	}
	var out JobList
	if err := c.do(ctx, call{method: http.MethodGet, path: "/jobs", query: q, idempotent: true}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CancelJob cancels a queued or in-flight job (DELETE /jobs/{id}). A job
// cancelled while downloading is billed for the data already downloaded.
// The response status is "cancelling" for an in-flight job: poll it to
// read its final status.
//
// If the answer of an attempt is lost and the next one is refused with 400, the
// job is read: a Cancelled one is reported as a success, not as an error.
func (c *Client) CancelJob(ctx context.Context, jobID string) (*CancelJobResponse, error) {
	id, err := escapeID("job", jobID)
	if err != nil {
		return nil, err
	}
	var out CancelJobResponse
	cl := call{method: http.MethodDelete, path: "/jobs/" + id, idempotent: true}
	cl.refusedAgain = func(refusal, _ error) error {
		job, err := c.GetJob(ctx, jobID)
		if err != nil || job.Status != StatusCancelled {
			return refusal
		}
		out = CancelJobResponse{Message: "Job already cancelled by an earlier attempt", JobID: jobID, Status: "cancelled"}
		return nil
	}
	if err := c.do(ctx, cl, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RetryJob creates a new job from a Failed, Warning or client-Cancelled job
// (POST /jobs/{id}/retry). Like CreateJob, it is retried on 429 only.
func (c *Client) RetryJob(ctx context.Context, jobID string) (*RetryJobResponse, error) {
	id, err := escapeID("job", jobID)
	if err != nil {
		return nil, err
	}
	var out RetryJobResponse
	if err := c.do(ctx, call{method: http.MethodPost, path: "/jobs/" + id + "/retry"}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteJobFile deletes the delivered file, or every file of a multi-clip
// job, from storage (DELETE /jobs/{id}/file). The job record is kept.
//
// Pass the job's original inline storage for a job created with inline
// S3-compatible credentials; pass nil for a job delivered to a saved
// destination.
//
// If the answer of an attempt is lost and the next one is refused with 400
// ("no file to delete"), the first failure is returned: the file is probably
// deleted already.
func (c *Client) DeleteJobFile(ctx context.Context, jobID string, storage *InlineStorage) (*DeleteFileResponse, error) {
	id, err := escapeID("job", jobID)
	if err != nil {
		return nil, err
	}
	cl := call{method: http.MethodDelete, path: "/jobs/" + id + "/file", idempotent: true}
	cl.refusedAgain = func(_, first error) error { return first }
	if storage != nil {
		cl.body = struct {
			Storage *InlineStorage `json:"storage"`
		}{storage}
	}
	var out DeleteFileResponse
	if err := c.do(ctx, cl, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DefaultPollInterval is the delay between two polls when
// WaitOptions.PollInterval is zero.
const DefaultPollInterval = 3 * time.Second

// WaitOptions tunes WaitForJob and WaitForBatch.
type WaitOptions struct {
	// PollInterval between two status reads (default 3s; the API suggests
	// 2 to 5 seconds).
	PollInterval time.Duration
	// Timeout bounds the whole wait. Zero means no limit other than the
	// context; a negative value has already elapsed. When it elapses the
	// error wraps ErrWaitTimeout; the job is not cancelled.
	Timeout time.Duration
}

func (o *WaitOptions) values() (time.Duration, time.Duration) {
	interval, timeout := DefaultPollInterval, time.Duration(0)
	if o != nil {
		if o.PollInterval > 0 {
			interval = o.PollInterval
		}
		timeout = o.Timeout
	}
	return interval, timeout
}

// WaitForJob polls a job until its status is final (Completed, Failed,
// Warning, Skipped, Cancelled or CancelledByAdmin) and returns it. A final
// status other than Completed is not an error: inspect Job.Status,
// Job.FailureKind and Job.Error.
//
// If the wait times out or ctx ends, the last job read (possibly nil) is
// returned with the error. The job keeps running on the server.
func (c *Client) WaitForJob(ctx context.Context, jobID string, opts *WaitOptions) (*Job, error) {
	var last *Job
	err := c.poll(ctx, opts, func(pctx context.Context) (bool, error) {
		job, err := c.GetJob(pctx, jobID)
		if err != nil {
			return false, err
		}
		last = job
		return job.Status.IsFinal(), nil
	}, func() string {
		if last == nil {
			return "job " + jobID
		}
		return fmt.Sprintf("job %s (status %s, step %q)", jobID, last.Status, last.Step)
	})
	return last, err
}

// poll calls check until it reports done, an error occurs, the wait's
// timeout elapses or ctx ends.
func (c *Client) poll(ctx context.Context, opts *WaitOptions, check func(context.Context) (bool, error), describe func() string) error {
	if ctx == nil {
		return errors.New("tornado: nil context")
	}
	interval, timeout := opts.values()
	pctx := ctx
	if timeout != 0 {
		var cancel context.CancelFunc
		pctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	timedOut := func() bool { return ctx.Err() == nil && pctx.Err() != nil }

	for {
		done, err := check(pctx)
		if err != nil {
			if timedOut() {
				return fmt.Errorf("%w after %s: %s", ErrWaitTimeout, timeout, describe())
			}
			return err
		}
		if done {
			return nil
		}
		t := time.NewTimer(interval)
		select {
		case <-pctx.Done():
			t.Stop()
			if timedOut() {
				return fmt.Errorf("%w after %s: %s", ErrWaitTimeout, timeout, describe())
			}
			return fmt.Errorf("tornado: waiting for %s: %w", describe(), ctx.Err())
		case <-t.C:
		}
	}
}

package tornado

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// CreateBulkJobs submits up to 100 URLs sharing the same options in one
// request (POST /jobs/bulk). It requires a direct API key. Follow each job
// with GetJob; the returned BatchID is not a GET /batch/{id} resource.
//
// Like CreateJob, the request is retried on 429 only.
func (c *Client) CreateBulkJobs(ctx context.Context, req *BulkRequest) (*BulkResponse, error) {
	if req == nil || len(req.Jobs) == 0 {
		return nil, errors.New("tornado: BulkRequest.Jobs is empty")
	}
	if len(req.Jobs) > MaxBulkJobs {
		return nil, fmt.Errorf("tornado: BulkRequest.Jobs has %d items, the maximum is %d", len(req.Jobs), MaxBulkJobs)
	}
	var out BulkResponse
	if err := c.do(ctx, call{method: http.MethodPost, path: "/jobs/bulk", body: req}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetBatch returns the progress of a playlist, channel or Spotify show batch
// created by CreateJob (GET /batch/{id}).
func (c *Client) GetBatch(ctx context.Context, batchID string) (*Batch, error) {
	id, err := escapeID("batch", batchID)
	if err != nil {
		return nil, err
	}
	var out Batch
	if err := c.do(ctx, call{method: http.MethodGet, path: "/batch/" + id, idempotent: true}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RenameBatchJobs renames jobs of a paused batch before it starts
// (PATCH /batch/{id}/jobs).
func (c *Client) RenameBatchJobs(ctx context.Context, batchID string, renames []BatchRename) (*RenameResponse, error) {
	id, err := escapeID("batch", batchID)
	if err != nil {
		return nil, err
	}
	if len(renames) == 0 {
		return nil, errors.New("tornado: no renames given")
	}
	body := struct {
		Renames []BatchRename `json:"renames"`
	}{renames}
	var out RenameResponse
	if err := c.do(ctx, call{method: http.MethodPatch, path: "/batch/" + id + "/jobs", body: body, idempotent: true}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// StartBatch starts a paused batch (POST /batch/{id}/start). Starting a
// batch again only resumes jobs a partial attempt left paused.
func (c *Client) StartBatch(ctx context.Context, batchID string) (*StartBatchResponse, error) {
	id, err := escapeID("batch", batchID)
	if err != nil {
		return nil, err
	}
	var out StartBatchResponse
	if err := c.do(ctx, call{method: http.MethodPost, path: "/batch/" + id + "/start", idempotent: true}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// WaitForBatch polls a batch until every job has ended (status completed or
// finished) and returns it. A paused batch never ends: start it first.
//
// If the wait times out or ctx ends, the last batch read (possibly nil) is
// returned with the error.
func (c *Client) WaitForBatch(ctx context.Context, batchID string, opts *WaitOptions) (*Batch, error) {
	var last *Batch
	err := c.poll(ctx, opts, func(pctx context.Context) (bool, error) {
		b, err := c.GetBatch(pctx, batchID)
		if err != nil {
			return false, err
		}
		last = b
		return b.IsDone(), nil
	}, func() string {
		if last == nil {
			return "batch " + batchID
		}
		return fmt.Sprintf("batch %s (status %s, %d/%d done)", batchID, last.Status,
			last.CompletedEpisodes+last.FailedEpisodes+last.SkippedEpisodes, last.TotalEpisodes)
	})
	return last, err
}

package tornado

import (
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestCreateBulkJobsReportsRejectedItems(t *testing.T) {
	_, c := newFakeAPI(t, jsonHandler(201, `{"batch_id":"b","total_jobs":1,"job_ids":["j"],"rejected_jobs":[1]}`))
	resp, err := c.CreateBulkJobs(ctxT(t), &BulkRequest{Jobs: []BulkJob{{URL: "https://youtu.be/a"}, {URL: "https://youtu.be/b"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.RejectedJobs) != 1 || resp.RejectedJobs[0] != 1 {
		t.Fatalf("rejected jobs lost: %+v", resp)
	}
}

func TestCreateBulkJobs(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(201, `{
		"batch_id": "550e8400-e29b-41d4-a716-446655440001",
		"total_jobs": 3,
		"job_ids": ["660f9511-f30c-52e5-b827-557766551111", "660f9511-f30c-52e5-b827-557766551112", "660f9511-f30c-52e5-b827-557766551113"]
	}`))
	resp, err := c.CreateBulkJobs(ctxT(t), &BulkRequest{
		Jobs: []BulkJob{
			{URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", Filename: "never-gonna-give-you-up"},
			{URL: "https://www.youtube.com/watch?v=9bZkp7q19f0", Filename: "gangnam-style"},
			{URL: "https://www.youtube.com/watch?v=kJQP7kiw5Fk"},
		},
		Folder:        "music-videos",
		Format:        "mp4",
		MaxResolution: "1080",
		VideoCodec:    "h264",
		AudioCodec:    "aac",
		AudioBitrate:  "192k",
		WebhookURL:    "https://myapp.example/hook",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.TotalJobs != 3 || len(resp.JobIDs) != 3 || resp.BatchID == "" {
		t.Fatalf("unexpected response %+v", resp)
	}
	r := f.requests()[0]
	if r.Method != "POST" || r.Path != "/jobs/bulk" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	assertJSONEqual(t, r.Body, `{
		"jobs": [
			{"url": "https://www.youtube.com/watch?v=dQw4w9WgXcQ", "filename": "never-gonna-give-you-up"},
			{"url": "https://www.youtube.com/watch?v=9bZkp7q19f0", "filename": "gangnam-style"},
			{"url": "https://www.youtube.com/watch?v=kJQP7kiw5Fk"}
		],
		"folder": "music-videos",
		"format": "mp4",
		"max_resolution": "1080",
		"video_codec": "h264",
		"audio_codec": "aac",
		"audio_bitrate": "192k",
		"webhook_url": "https://myapp.example/hook"
	}`)
}

func TestCreateBulkJobsLimits(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(201, `{}`))
	tooMany := make([]BulkJob, MaxBulkJobs+1)
	for i := range tooMany {
		tooMany[i] = BulkJob{URL: fmt.Sprintf("https://youtu.be/%d", i)}
	}
	for _, req := range []*BulkRequest{nil, {}, {Jobs: tooMany}} {
		if _, err := c.CreateBulkJobs(ctxT(t), req); err == nil {
			t.Fatal("expected a validation error")
		}
	}
	if len(f.requests()) != 0 {
		t.Fatal("invalid bulk requests must not be sent")
	}
}

const processingBatch = `{
	"id": "550e8400-e29b-41d4-a716-446655440001",
	"show_url": "https://open.spotify.com/show/7iQXmUT7XGuZSzAMjoNWlX",
	"status": "processing",
	"folder": "huberman-lab-2024",
	"total_episodes": 142,
	"completed_episodes": 45,
	"failed_episodes": 2,
	"episode_jobs": ["uuid-1", "uuid-2", "uuid-3"]
}`

func TestGetBatch(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(200, processingBatch))
	b, err := c.GetBatch(ctxT(t), "550e8400-e29b-41d4-a716-446655440001")
	if err != nil {
		t.Fatal(err)
	}
	if f.requests()[0].Path != "/batch/550e8400-e29b-41d4-a716-446655440001" {
		t.Fatalf("path = %s", f.requests()[0].Path)
	}
	if b.Status != BatchProcessing || b.TotalEpisodes != 142 || b.CompletedEpisodes != 45 || b.SkippedEpisodes != 0 || b.IsDone() {
		t.Fatalf("unexpected batch %+v", b)
	}
}

func TestBatchIsDone(t *testing.T) {
	cases := []struct {
		b    Batch
		want bool
	}{
		{Batch{Status: BatchCompleted}, true},
		{Batch{Status: BatchFinished}, true},
		{Batch{Status: BatchPaused, TotalEpisodes: 3}, false},
		{Batch{Status: BatchProcessing, TotalEpisodes: 3, CompletedEpisodes: 1, FailedEpisodes: 1, SkippedEpisodes: 1}, true},
		{Batch{Status: BatchProcessing, TotalEpisodes: 3, CompletedEpisodes: 2}, false},
		{Batch{Status: BatchProcessing}, false},
	}
	for _, tc := range cases {
		if got := tc.b.IsDone(); got != tc.want {
			t.Errorf("%+v: IsDone = %v", tc.b, got)
		}
	}
}

func TestRenameAndStartBatch(t *testing.T) {
	f, c := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			writeJSON(w, 200, `{"updated":2,"errors":["Job xyz does not belong to this batch"]}`)
			return
		}
		writeJSON(w, 200, `{"batch_id":"b1","started_jobs":142,"status":"processing"}`)
	})
	ctx := ctxT(t)
	ren, err := c.RenameBatchJobs(ctx, "b1", []BatchRename{
		{JobID: "uuid-1", Filename: "01 - Introduction"},
		{JobID: "xyz", Filename: "02 - Getting Started"},
	})
	if err != nil || ren.Updated != 2 || len(ren.Errors) != 1 {
		t.Fatalf("rename: %+v %v", ren, err)
	}
	start, err := c.StartBatch(ctx, "b1")
	if err != nil || start.StartedJobs != 142 || start.Status != "processing" {
		t.Fatalf("start: %+v %v", start, err)
	}
	reqs := f.requests()
	if reqs[0].Method != "PATCH" || reqs[0].Path != "/batch/b1/jobs" || reqs[1].Method != "POST" || reqs[1].Path != "/batch/b1/start" {
		t.Fatalf("requests: %s %s, %s %s", reqs[0].Method, reqs[0].Path, reqs[1].Method, reqs[1].Path)
	}
	assertJSONEqual(t, reqs[0].Body, `{"renames":[{"job_id":"uuid-1","filename":"01 - Introduction"},{"job_id":"xyz","filename":"02 - Getting Started"}]}`)
	if _, err := c.RenameBatchJobs(ctx, "b1", nil); err == nil {
		t.Fatal("empty renames must be refused")
	}
}

func TestStartBatchRetriedOn503(t *testing.T) {
	f, c := newFakeAPI(t, sequence(
		[2]any{503, `{"error":"partial start","started_jobs":10,"failed_jobs":2}`},
		[2]any{200, `{"batch_id":"b1","started_jobs":2,"status":"processing"}`},
	))
	if _, err := c.StartBatch(ctxT(t), "b1"); err != nil {
		t.Fatal(err)
	}
	if len(f.requests()) != 2 {
		t.Fatalf("%d requests", len(f.requests()))
	}
}

func TestWaitForBatch(t *testing.T) {
	var n atomic.Int32
	f, c := newFakeAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		if n.Add(1) < 3 {
			writeJSON(w, 200, processingBatch)
			return
		}
		writeJSON(w, 200, `{"id":"b1","status":"finished","total_episodes":142,"completed_episodes":140,"failed_episodes":2,"skipped_episodes":0}`)
	})
	b, err := c.WaitForBatch(ctxT(t), "b1", &WaitOptions{PollInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if b.Status != BatchFinished || len(f.requests()) != 3 {
		t.Fatalf("status %s after %d polls", b.Status, len(f.requests()))
	}

	_, c = newFakeAPI(t, jsonHandler(200, processingBatch))
	last, err := c.WaitForBatch(ctxT(t), "b1", &WaitOptions{PollInterval: 5 * time.Millisecond, Timeout: 50 * time.Millisecond})
	if !errors.Is(err, ErrWaitTimeout) || last == nil || last.CompletedEpisodes != 45 {
		t.Fatalf("got %v, %v", last, err)
	}
}

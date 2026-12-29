package tornado

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCreateJobSendsDocumentedFields(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(201, `{"job_id":"550e8400-e29b-41d4-a716-446655440000"}`))
	resp, err := c.CreateJob(ctxT(t), &CreateJobRequest{
		URL:                   "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		Format:                "mkv",
		VideoCodec:            "h265",
		AudioCodec:            "opus",
		AudioBitrate:          "256k",
		VideoQuality:          Int(0),
		QualityPreset:         "high",
		MaxResolution:         "1080",
		Filename:              "my-video",
		Folder:                "music",
		DownloadSubtitles:     true,
		Clips:                 []ClipRange{{ClipStart: "00:00:10", ClipEnd: "00:00:20"}, {ClipStart: "60", ClipEnd: "90"}},
		WebhookURL:            "https://myapp.example/webhook",
		EnableProgressWebhook: true,
		Storage: &InlineStorage{
			Provider:     ProviderS3,
			Endpoint:     "https://s3.us-east-1.amazonaws.com",
			Bucket:       "my-videos",
			Region:       "us-east-1",
			AccessKey:    "AKIAIOSFODNN7EXAMPLE",
			SecretKey:    "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
			FolderPrefix: "downloads/",
			BaseFolder:   "videos",
		},
		Cookies: "# Netscape HTTP Cookie File",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.JobID != "550e8400-e29b-41d4-a716-446655440000" || resp.IsBatch() {
		t.Fatalf("unexpected response %+v", resp)
	}
	r := f.requests()[0]
	if r.Method != "POST" || r.Path != "/jobs" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	assertJSONEqual(t, r.Body, `{
		"url": "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"format": "mkv",
		"video_codec": "h265",
		"audio_codec": "opus",
		"audio_bitrate": "256k",
		"video_quality": 0,
		"quality_preset": "high",
		"max_resolution": "1080",
		"filename": "my-video",
		"folder": "music",
		"download_subtitles": true,
		"clips": [{"clip_start": "00:00:10", "clip_end": "00:00:20"}, {"clip_start": "60", "clip_end": "90"}],
		"webhook_url": "https://myapp.example/webhook",
		"enable_progress_webhook": true,
		"storage": {
			"provider": "s3",
			"endpoint": "https://s3.us-east-1.amazonaws.com",
			"bucket": "my-videos",
			"region": "us-east-1",
			"access_key": "AKIAIOSFODNN7EXAMPLE",
			"secret_key": "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
			"folder_prefix": "downloads/",
			"base_folder": "videos"
		},
		"cookies": "# Netscape HTTP Cookie File"
	}`)
}

func TestCreateJobMinimalBodyAndSavedDestination(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(201, `{"job_id":"j1"}`))
	_, err := c.CreateJob(ctxT(t), &CreateJobRequest{URL: "https://youtu.be/x", StorageProvider: ProviderGCS, AudioOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, f.requests()[0].Body, `{"url":"https://youtu.be/x","storage_provider":"gcs","audio_only":true}`)
}

func TestCreateJobRequiresURL(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(201, `{}`))
	for _, req := range []*CreateJobRequest{nil, {}} {
		if _, err := c.CreateJob(ctxT(t), req); err == nil {
			t.Fatal("expected an error")
		}
	}
	if len(f.requests()) != 0 {
		t.Fatal("no request should be sent")
	}
}

func TestCreateJobBatchResponses(t *testing.T) {
	_, c := newFakeAPI(t, jsonHandler(201, `{
		"batch_id": "550e8400-e29b-41d4-a716-446655440001",
		"total_episodes": 2,
		"paused": true,
		"episodes": [
			{"job_id": "uuid-1", "url": "https://open.spotify.com/episode/abc", "title": "Episode 1 - Introduction"},
			{"job_id": "uuid-2", "url": "https://open.spotify.com/episode/def", "title": "Episode 2 - Deep Dive", "release_date": "2024-01-22"}
		],
		"episode_jobs": ["uuid-1", "uuid-2"]
	}`))
	show, err := c.CreateJob(ctxT(t), &CreateJobRequest{URL: "https://open.spotify.com/show/7iQXmUT7XGuZSzAMjoNWlX", Paused: true})
	if err != nil {
		t.Fatal(err)
	}
	if !show.IsBatch() || !show.Paused || show.TotalEpisodes != 2 || len(show.Episodes) != 2 ||
		show.Episodes[1].ReleaseDate != "2024-01-22" || strings.Join(show.JobIDs(), ",") != "uuid-1,uuid-2" {
		t.Fatalf("unexpected show batch %+v", show)
	}

	_, c = newFakeAPI(t, jsonHandler(201, `{
		"batch_id": "550e8400-e29b-41d4-a716-446655440003",
		"total_videos": 3,
		"video_jobs": ["job-uuid-1", "job-uuid-2", "job-uuid-3"],
		"channel_id": "UCHnyfMqiRRG1u-2MsSQLbXA",
		"playlist_id": "UUHnyfMqiRRG1u-2MsSQLbXA"
	}`))
	ch, err := c.CreateJob(ctxT(t), &CreateJobRequest{URL: "https://www.youtube.com/@veritasium"})
	if err != nil {
		t.Fatal(err)
	}
	if !ch.IsBatch() || ch.TotalVideos != 3 || ch.ChannelID == "" || ch.PlaylistID == "" || len(ch.JobIDs()) != 3 {
		t.Fatalf("unexpected channel batch %+v", ch)
	}
}

const completedJob = `{
	"id": "550e8400-e29b-41d4-a716-446655440000",
	"url": "https://youtube.com/watch?v=dQw4w9WgXcQ",
	"status": "Completed",
	"s3_url": "https://cdn.example.com/videos/video.mp4?X-Amz-Algorithm=...",
	"subtitle_url": null,
	"error": null,
	"step": "Finished",
	"title": "Rick Astley - Never Gonna Give You Up",
	"release_date": "2009-10-25T00:00:00Z",
	"folder": "music-videos",
	"download_speed_mbps": 45.2,
	"total_duration_ms": 8050,
	"file_size": 52428800,
	"native_video_codec": "avc1",
	"download_strategy": "native",
	"download_retries": 1,
	"requested_quality": "best",
	"actual_quality": "1080p",
	"webhook_status": "delivered",
	"created_at": 1705507200000,
	"finished_at": 1705507260000,
	"video_quality": 0,
	"clip_files": [
		{"clip_start": "0", "clip_end": "10", "s3_key": "videos/a_1.mp4", "s3_url": "https://x/a_1.mp4?sig", "file_size": 1000}
	],
	"future_field": {"nested": true}
}`

func TestGetJobCompleted(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(200, completedJob))
	job, err := c.GetJob(ctxT(t), "550e8400-e29b-41d4-a716-446655440000")
	if err != nil {
		t.Fatal(err)
	}
	if r := f.requests()[0]; r.Method != "GET" || r.Path != "/jobs/550e8400-e29b-41d4-a716-446655440000" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	if job.Status != StatusCompleted || !job.Status.IsFinal() || job.S3URL == "" || job.SubtitleURL != "" ||
		job.FileSize != 52428800 || job.DownloadSpeedMbps != 45.2 || job.ActualQuality != "1080p" ||
		job.VideoQuality == nil || *job.VideoQuality != 0 || len(job.ClipFiles) != 1 || job.ClipFiles[0].FileSize != 1000 {
		t.Fatalf("unexpected job %+v", job)
	}
	if !job.Created().Equal(time.UnixMilli(1705507200000)) || job.Finished().Sub(job.Created()) != time.Minute {
		t.Fatalf("timestamps: %v %v", job.Created(), job.Finished())
	}
	if !strings.Contains(string(job.Raw), "future_field") {
		t.Fatal("Raw does not keep unknown fields")
	}
}

func TestGetJobWarningWithFailure(t *testing.T) {
	_, c := newFakeAPI(t, jsonHandler(200, `{
		"id": "550e8400-e29b-41d4-a716-446655440000",
		"url": "https://youtube.com/watch?v=x",
		"status": "Warning",
		"error": "This video is geo-restricted.",
		"error_type": "warning",
		"failure_kind": "geo_blocked",
		"failure": {
			"kind": "geo_blocked",
			"message": "This video is geo-restricted.",
			"allowed_countries": ["US", "CA"],
			"detected_by": "precheck"
		},
		"step": "Warning"
	}`))
	job, err := c.GetJob(ctxT(t), "550e8400-e29b-41d4-a716-446655440000")
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != StatusWarning || job.ErrorType != ErrorTypeWarning || job.FailureKind != FailureGeoBlocked ||
		job.Failure == nil || job.Failure.DetectedBy != "precheck" || strings.Join(job.Failure.AllowedCountries, ",") != "US,CA" {
		t.Fatalf("unexpected job %+v (failure %+v)", job, job.Failure)
	}
}

func TestIDsAreEscapedAndRequired(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(200, `{"id":"x","status":"Pending"}`))
	if _, err := c.GetJob(ctxT(t), "../usage?x=1"); err != nil {
		t.Fatal(err)
	}
	if got := f.requests()[0].Path; got != "/jobs/..%2Fusage%3Fx=1" {
		t.Fatalf("path not escaped: %s", got)
	}
	for name, fn := range map[string]func() error{
		"GetJob":              func() error { _, err := c.GetJob(ctxT(t), ""); return err },
		"CancelJob":           func() error { _, err := c.CancelJob(ctxT(t), " "); return err },
		"RetryJob":            func() error { _, err := c.RetryJob(ctxT(t), "."); return err },
		"DeleteJobFile":       func() error { _, err := c.DeleteJobFile(ctxT(t), "..", nil); return err },
		"GetBatch":            func() error { _, err := c.GetBatch(ctxT(t), ""); return err },
		"StartBatch":          func() error { _, err := c.StartBatch(ctxT(t), ""); return err },
		"SpotifyShowHasVideo": func() error { _, err := c.SpotifyShowHasVideo(ctxT(t), ""); return err },
	} {
		if fn() == nil {
			t.Errorf("%s accepted an invalid ID", name)
		}
	}
	if len(f.requests()) != 1 {
		t.Fatalf("requests were sent for invalid IDs: %d", len(f.requests()))
	}
}

func TestListJobsQuery(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(200, `{
		"jobs": [
			{"id": "a", "url": "u", "status": "Completed", "s3_key": "videos/my-video.mp4", "file_size": 52428800},
			{"id": "b", "url": "u", "status": "Processing", "s3_key": null, "finished_at": null, "file_size": null}
		],
		"total": 142, "limit": 50, "offset": 100
	}`))
	list, err := c.ListJobs(ctxT(t), &ListJobsParams{Limit: 50, Offset: 100, Status: StatusCancelledByAdmin})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.requests()[0].Query; got != "limit=50&offset=100&status=cancelled_by_admin" {
		t.Fatalf("query = %q", got)
	}
	if list.Total != 142 || len(list.Jobs) != 2 || list.Jobs[0].S3Key != "videos/my-video.mp4" || list.Jobs[1].FileSize != 0 {
		t.Fatalf("unexpected list %+v", list)
	}

	if _, err := c.ListJobs(ctxT(t), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListJobs(ctxT(t), &ListJobsParams{Status: StatusFailed}); err != nil {
		t.Fatal(err)
	}
	reqs := f.requests()
	if reqs[1].Query != "" || reqs[2].Query != "status=failed" {
		t.Fatalf("queries = %q, %q", reqs[1].Query, reqs[2].Query)
	}
}

func TestCancelRetryAndDeleteFile(t *testing.T) {
	f, c := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "DELETE" && strings.HasSuffix(r.URL.Path, "/file"):
			writeJSON(w, 200, `{"message":"File deleted successfully","job_id":"j1","deleted_key":"videos/my-video.mp4"}`)
		case r.Method == "DELETE":
			writeJSON(w, 200, `{"message":"Cancellation requested","job_id":"j1","status":"cancelling"}`)
		case r.Method == "POST":
			writeJSON(w, 201, `{"job_id":"j2","original_job_id":"j1","message":"Job re-queued successfully"}`)
		}
	})
	ctx := ctxT(t)
	cancelResp, err := c.CancelJob(ctx, "j1")
	if err != nil || cancelResp.Status != "cancelling" {
		t.Fatalf("cancel: %+v %v", cancelResp, err)
	}
	retry, err := c.RetryJob(ctx, "j1")
	if err != nil || retry.JobID != "j2" || retry.OriginalJobID != "j1" {
		t.Fatalf("retry: %+v %v", retry, err)
	}
	del, err := c.DeleteJobFile(ctx, "j1", nil)
	if err != nil || del.DeletedKey != "videos/my-video.mp4" {
		t.Fatalf("delete: %+v %v", del, err)
	}
	_, err = c.DeleteJobFile(ctx, "j1", &InlineStorage{
		Provider: ProviderS3, Endpoint: "https://acc.r2.cloudflarestorage.com", Bucket: "b", Region: "auto",
		AccessKey: "ak", SecretKey: "sk",
	})
	if err != nil {
		t.Fatal(err)
	}

	reqs := f.requests()
	want := []string{"DELETE /jobs/j1", "POST /jobs/j1/retry", "DELETE /jobs/j1/file", "DELETE /jobs/j1/file"}
	for i, w := range want {
		if got := reqs[i].Method + " " + reqs[i].Path; got != w {
			t.Fatalf("request %d = %s, want %s", i, got, w)
		}
	}
	if len(reqs[2].Body) != 0 || reqs[2].ContentType != "" {
		t.Fatal("delete without storage must not send a body")
	}
	assertJSONEqual(t, reqs[3].Body, `{"storage":{"provider":"s3","endpoint":"https://acc.r2.cloudflarestorage.com","bucket":"b","region":"auto","access_key":"ak","secret_key":"sk"}}`)
}

func TestJobStatusIsFinal(t *testing.T) {
	final := map[JobStatus]bool{
		StatusPending: false, StatusProcessing: false, StatusCompleted: true, StatusFailed: true,
		StatusWarning: true, StatusSkipped: true, StatusCancelled: true, StatusCancelledByAdmin: true,
		JobStatus("Unknown"): false,
	}
	for s, want := range final {
		if s.IsFinal() != want {
			t.Errorf("%s.IsFinal() = %v", s, !want)
		}
	}
}

func jobSequence(statuses ...string) http.HandlerFunc {
	var n atomic.Int32
	return func(w http.ResponseWriter, _ *http.Request) {
		i := int(n.Add(1)) - 1
		if i >= len(statuses) {
			i = len(statuses) - 1
		}
		writeJSON(w, 200, `{"id":"j1","url":"u","status":"`+statuses[i]+`","step":"Downloading"}`)
	}
}

func TestWaitForJob(t *testing.T) {
	f, c := newFakeAPI(t, jobSequence("Pending", "Processing", "Processing", "Completed"))
	job, err := c.WaitForJob(ctxT(t), "j1", &WaitOptions{PollInterval: time.Millisecond, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != StatusCompleted || len(f.requests()) != 4 {
		t.Fatalf("status %s after %d polls", job.Status, len(f.requests()))
	}
}

func TestWaitForJobReturnsOtherFinalStatuses(t *testing.T) {
	_, c := newFakeAPI(t, jobSequence("Processing", "Warning"))
	job, err := c.WaitForJob(ctxT(t), "j1", &WaitOptions{PollInterval: time.Millisecond})
	if err != nil || job.Status != StatusWarning {
		t.Fatalf("got %v, %v", job, err)
	}
}

func TestWaitForJobTimeout(t *testing.T) {
	_, c := newFakeAPI(t, jobSequence("Processing"))
	start := time.Now()
	job, err := c.WaitForJob(ctxT(t), "j1", &WaitOptions{PollInterval: 10 * time.Millisecond, Timeout: 80 * time.Millisecond})
	if !errors.Is(err, ErrWaitTimeout) {
		t.Fatalf("expected ErrWaitTimeout, got %v", err)
	}
	if job == nil || job.Status != StatusProcessing {
		t.Fatalf("the last job read must be returned, got %v", job)
	}
	if !strings.Contains(err.Error(), "Processing") {
		t.Fatalf("error should describe the last status: %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("timeout not applied")
	}
}

func TestWaitForJobContextCancelled(t *testing.T) {
	_, c := newFakeAPI(t, jobSequence("Pending"))
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	_, err := c.WaitForJob(ctx, "j1", &WaitOptions{PollInterval: 10 * time.Millisecond})
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrWaitTimeout) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestWaitForJobStopsOnAPIError(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(404, `null`))
	_, err := c.WaitForJob(ctxT(t), "missing", &WaitOptions{PollInterval: time.Millisecond})
	if !IsNotFound(err) || len(f.requests()) != 1 {
		t.Fatalf("got %v after %d requests", err, len(f.requests()))
	}
}

func TestWaitForJobNegativeTimeoutIsElapsed(t *testing.T) {
	_, c := newFakeAPI(t, jsonHandler(200, `{"id":"j1","url":"u","status":"Processing"}`))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	deadline := time.Now().Add(-time.Second)
	_, err := c.WaitForJob(ctx, "j1", &WaitOptions{PollInterval: time.Millisecond, Timeout: time.Until(deadline)})
	if !errors.Is(err, ErrWaitTimeout) {
		t.Fatalf("an already elapsed timeout must not wait without limit, got %v", err)
	}
}

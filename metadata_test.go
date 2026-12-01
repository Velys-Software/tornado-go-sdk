package tornado

import "testing"

func TestGetMetadata(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(200, `{
		"title": "Rick Astley - Never Gonna Give You Up (Official Video)",
		"duration": 213.0,
		"width": 1920,
		"height": 1080,
		"extractor": "YouTube",
		"uploader": "Rick Astley",
		"thumbnail": "https://i.ytimg.com/vi/dQw4w9WgXcQ/maxresdefault.jpg",
		"description": null,
		"view_count": 1500000000,
		"like_count": 15000000,
		"upload_date": "20091025",
		"filesize_approx": 52428800
	}`))
	m, err := c.GetMetadata(ctxT(t), "https://www.youtube.com/watch?v=dQw4w9WgXcQ")
	if err != nil {
		t.Fatal(err)
	}
	r := f.requests()[0]
	if r.Method != "POST" || r.Path != "/metadata" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	assertJSONEqual(t, r.Body, `{"url":"https://www.youtube.com/watch?v=dQw4w9WgXcQ"}`)
	if m.Duration != 213 || m.Width != 1920 || m.ViewCount != 1500000000 || m.UploadDate != "20091025" || m.Description != "" {
		t.Fatalf("unexpected metadata %+v", m)
	}
	if _, err := c.GetMetadata(ctxT(t), ""); err == nil {
		t.Fatal("empty URL must be refused")
	}
}

func TestMetadataIsRetriedOn503(t *testing.T) {
	f, c := newFakeAPI(t, sequence(
		[2]any{503, `{"error":"capacity","retry_after":2}`},
		[2]any{200, `{"title":"t"}`},
	))
	if _, err := c.GetMetadata(ctxT(t), "https://youtu.be/x"); err != nil {
		t.Fatal(err)
	}
	if len(f.requests()) != 2 {
		t.Fatalf("%d requests", len(f.requests()))
	}
}

func TestIsShort(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(200, `{"is_short":true,"video_type":"short","width":1080,"height":1920,"aspect_ratio":1.778,"duration_seconds":33}`))
	s, err := c.IsShort(ctxT(t), "https://www.youtube.com/shorts/SXHMnicI6Pg")
	if err != nil {
		t.Fatal(err)
	}
	if r := f.requests()[0]; r.Method != "POST" || r.Path != "/is-short" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	if !s.IsShort || s.VideoType != "short" || s.Width == nil || *s.Width != 1080 || s.AspectRatio == nil || *s.AspectRatio != 1.778 {
		t.Fatalf("unexpected %+v", s)
	}

	_, c = newFakeAPI(t, jsonHandler(200, `{"is_short":false,"video_type":"live","width":null,"height":null,"aspect_ratio":null,"duration_seconds":0}`))
	live, err := c.IsShort(ctxT(t), "https://www.youtube.com/live/abc")
	if err != nil {
		t.Fatal(err)
	}
	if live.VideoType != "live" || live.Width != nil || live.Height != nil || live.AspectRatio != nil {
		t.Fatalf("null dimensions must stay nil: %+v", live)
	}
}

func TestSpotifyShowHasVideo(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(200, `{"show_id":"11VjrLJfoiNvgjjqov4RWh","has_video":true,"episodes_scanned":100,"total_episodes":100,"determinate":true,"cached":false}`))
	r, err := c.SpotifyShowHasVideo(ctxT(t), "11VjrLJfoiNvgjjqov4RWh")
	if err != nil {
		t.Fatal(err)
	}
	if req := f.requests()[0]; req.Method != "GET" || req.Path != "/spotify/show/11VjrLJfoiNvgjjqov4RWh/hasVideo" {
		t.Fatalf("got %s %s", req.Method, req.Path)
	}
	if !r.HasVideo || !r.Determinate || r.Cached || r.TotalEpisodes != 100 {
		t.Fatalf("unexpected %+v", r)
	}
}

func TestGetUsage(t *testing.T) {
	f, c := newFakeAPI(t, jsonHandler(200, `{
		"client_name": "My Trial Account",
		"usage_count": 42,
		"storage_usage_gb": 3.0,
		"storage_reserved_gb": 0.0,
		"storage_effective_usage_gb": 3.0,
		"storage_limit_gb": 1000.0,
		"storage_limit_bytes": 1000000000000,
		"storage_remaining_gb": 0.0,
		"max_resolution_limit": "1080",
		"max_duration_limit_seconds": 600,
		"max_filesize_limit_bytes": 524288000,
		"max_filesize_limit_mb": 500.0
	}`))
	u, err := c.GetUsage(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	if r := f.requests()[0]; r.Method != "GET" || r.Path != "/usage" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	if u.UsageCount != 42 || u.StorageLimitBytes == nil || *u.StorageLimitBytes != 1000000000000 ||
		u.StorageRemainingGB == nil || *u.StorageRemainingGB != 0 || u.MaxResolutionLimit != "1080" || u.MaxDurationLimitSeconds != 600 {
		t.Fatalf("unexpected usage %+v", u)
	}

	_, c = newFakeAPI(t, jsonHandler(200, `{"client_name":"My Application","usage_count":1523,"storage_usage_gb":45.67,"storage_reserved_gb":0.52,"storage_effective_usage_gb":46.19,"billing_period_start":1704067200,"billing_period_end":1706745600,"current_period_usage_gb":12}`))
	u, err = c.GetUsage(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	if u.StorageLimitGB != nil || u.StorageRemainingGB != nil || u.CurrentPeriodUsageGB != 12 || u.BillingPeriodEnd != 1706745600 {
		t.Fatalf("unexpected usage %+v", u)
	}
}

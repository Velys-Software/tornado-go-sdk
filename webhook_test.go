package tornado

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestVerifyWebhookKey(t *testing.T) {
	const key = "whk_test_saved_key"
	cases := []struct {
		name     string
		received string
		expected string
		ok       bool
	}{
		{"match", key, key, true},
		{"missing header", "", key, false},
		{"wrong key", "whk_test_other_key", key, false},
		{"prefix only", key[:5], key, false},
		{"empty expected key", "", "", false},
		{"empty expected, any received", "x", "", false},
	}
	for _, tc := range cases {
		err := VerifyWebhookKey(tc.received, tc.expected)
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v", tc.name, err)
		}
		if err != nil && !errors.Is(err, ErrWebhookUnverified) {
			t.Errorf("%s: error does not wrap ErrWebhookUnverified", tc.name)
		}
		if err != nil && strings.Contains(err.Error(), key) {
			t.Errorf("%s: error leaks the key", tc.name)
		}
	}

	r := httptest.NewRequest("POST", "/hook", strings.NewReader(`{}`))
	r.Header.Set("X-Tornado-Webhook-Key", key)
	if err := VerifyWebhookKeyRequest(r, key); err != nil {
		t.Fatal(err)
	}
	r.Header.Del("X-Tornado-Webhook-Key")
	if err := VerifyWebhookKeyRequest(r, key); !errors.Is(err, ErrWebhookUnverified) {
		t.Fatalf("missing header accepted: %v", err)
	}
}

func TestParseSignature(t *testing.T) {
	sig, err := ParseSignature("t=1764583200, v1=0a0b, v1=ff, v0=zz")
	if err != nil {
		t.Fatal(err)
	}
	if sig.Timestamp != 1764583200 || sig.RawTimestamp != "1764583200" || len(sig.V1) != 2 || !bytes.Equal(sig.V1[1], []byte{0xff}) {
		t.Fatalf("unexpected %+v", sig)
	}
	for _, bad := range []string{
		"",
		"v1=0a0b",
		"t=1764583200",
		"t=abc,v1=0a0b",
		"t=1,t=2,v1=0a0b",
		"t=1764583200,v1=not-hex",
		"t=1764583200,v1=",
	} {
		if _, err := ParseSignature(bad); !errors.Is(err, ErrWebhookUnverified) {
			t.Errorf("ParseSignature(%q) = %v, want ErrWebhookUnverified", bad, err)
		}
	}
}

// testScheme is an arbitrary scheme used only to exercise the verifier. It is
// NOT the API's signing contract, which the public docs do not specify.
func testScheme(ts string, body []byte) []byte {
	return append([]byte(ts+"."), body...)
}

func sign(secret, ts string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(testScheme(ts, body))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestSignatureVerifier(t *testing.T) {
	const secret = "whsec_test_secret"
	now := time.Unix(1764583200, 0)
	body := []byte(`{"type":"job_completed","job_id":"j1","status":"completed"}`)
	ts := fmt.Sprint(now.Unix())
	valid := "t=" + ts + ",v1=" + sign(secret, ts, body)

	v := &SignatureVerifier{
		Secret:        secret,
		Hash:          sha256.New,
		SignedPayload: testScheme,
		Now:           func() time.Time { return now },
	}
	if err := v.Verify(valid, body); err != nil {
		t.Fatalf("valid signature refused: %v", err)
	}
	// Several v1 values: one matching is enough.
	if err := v.Verify("t="+ts+",v1=00ff,v1="+sign(secret, ts, body), body); err != nil {
		t.Fatalf("rotation-style header refused: %v", err)
	}

	oldTS := fmt.Sprint(now.Add(-6 * time.Minute).Unix())
	futureTS := fmt.Sprint(now.Add(6 * time.Minute).Unix())
	failures := map[string]func() error{
		"tampered body":    func() error { return v.Verify(valid, append(body, ' ')) },
		"wrong secret":     func() error { return v.Verify("t="+ts+",v1="+sign("other", ts, body), body) },
		"missing header":   func() error { return v.Verify("", body) },
		"replayed":         func() error { return v.Verify("t="+oldTS+",v1="+sign(secret, oldTS, body), body) },
		"future timestamp": func() error { return v.Verify("t="+futureTS+",v1="+sign(secret, futureTS, body), body) },
		"other hash": func() error {
			w := *v
			w.Hash = sha512.New
			return w.Verify(valid, body)
		},
		"scheme not set": func() error {
			w := *v
			w.SignedPayload = nil
			return w.Verify(valid, body)
		},
		"empty secret": func() error {
			w := *v
			w.Secret = ""
			return w.Verify(valid, body)
		},
	}
	for name, fn := range failures {
		if err := fn(); !errors.Is(err, ErrWebhookUnverified) {
			t.Errorf("%s: got %v, want ErrWebhookUnverified", name, err)
		}
	}

	wide := *v
	wide.Tolerance = 10 * time.Minute
	if err := wide.Verify("t="+oldTS+",v1="+sign(secret, oldTS, body), body); err != nil {
		t.Fatalf("custom tolerance ignored: %v", err)
	}
	if out := fmt.Sprintf("%+v", *v); strings.Contains(out, secret) {
		t.Fatalf("printing the verifier leaks the secret: %s", out)
	}
}

func TestSignatureVerifierRequest(t *testing.T) {
	const secret = "whsec_test_secret"
	body := []byte(`{"type":"job_failed","job_id":"j1","status":"failed","error":"Video unavailable"}`)
	ts := fmt.Sprint(time.Now().Unix())
	v := &SignatureVerifier{Secret: secret, Hash: sha256.New, SignedPayload: testScheme}

	r := httptest.NewRequest("POST", "/hook", bytes.NewReader(body))
	r.Header.Set("X-Tornado-Signature", "t="+ts+",v1="+sign(secret, ts, body))
	got, err := v.VerifyRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, body) {
		t.Fatal("the verified body must be returned unchanged")
	}

	r = httptest.NewRequest("POST", "/hook", bytes.NewReader(body))
	if _, err := v.VerifyRequest(r); !errors.Is(err, ErrWebhookUnverified) {
		t.Fatalf("unsigned request accepted: %v", err)
	}
}

func TestParseWebhookEvent(t *testing.T) {
	completed, err := ParseWebhookEvent([]byte(`{
		"type": "job_completed",
		"job_id": "550e8400-e29b-41d4-a716-446655440000",
		"status": "completed",
		"url": "https://youtube.com/watch?v=x",
		"key": "videos/my-video.mp4",
		"s3_url": "https://my-bucket.s3.amazonaws.com/videos/my-video.mp4?X-Amz-Signature=x",
		"folder": null,
		"title": "My Video Title",
		"subtitle_key": "videos/my-video.en.vtt",
		"thumbnail_url": null,
		"clip_files": [{"clip_start":"0","clip_end":"5","s3_key":"k","s3_url":"u","file_size":10}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if completed.Type != EventJobCompleted || completed.Key != "videos/my-video.mp4" || completed.Folder != "" ||
		len(completed.ClipFiles) != 1 || len(completed.Raw) == 0 {
		t.Fatalf("unexpected %+v", completed)
	}

	warning, err := ParseWebhookEvent([]byte(`{"type":"job_warning","job_id":"j","status":"warning","url":"u","error":"private","failure_kind":"private","failure":{"kind":"private","message":"private","detected_by":"native"}}`))
	if err != nil || warning.FailureKind != FailurePrivate || warning.Failure == nil || warning.Failure.DetectedBy != "native" {
		t.Fatalf("warning: %+v %v", warning, err)
	}
	failed, err := ParseWebhookEvent([]byte(`{"type":"job_failed","job_id":"j","status":"failed","url":"u","error":"Video unavailable","failure_kind":null,"failure":null}`))
	if err != nil || failed.Failure != nil || failed.Error != "Video unavailable" {
		t.Fatalf("failed: %+v %v", failed, err)
	}
	skipped, err := ParseWebhookEvent([]byte(`{"type":"job_skipped","job_id":"j","status":"skipped","url":"u","reason":"Audio-only Spotify episode"}`))
	if err != nil || skipped.Reason == "" {
		t.Fatalf("skipped: %+v %v", skipped, err)
	}
	batch, err := ParseWebhookEvent([]byte(`{"type":"batch_completed","batch_id":"b","status":"finished","show_url":"s","folder":"f","total_episodes":142,"completed_episodes":140,"failed_episodes":2,"skipped_episodes":0}`))
	if err != nil || batch.Type != EventBatchCompleted || batch.TotalEpisodes != 142 || batch.FailedEpisodes != 2 {
		t.Fatalf("batch: %+v %v", batch, err)
	}
	progress, err := ParseWebhookEvent([]byte(`{"type":"progress","job_id":"j","url":"u","stage":"mux_complete","progress_percent":66}`))
	if err != nil || progress.Stage != "mux_complete" || progress.ProgressPercent != 66 {
		t.Fatalf("progress: %+v %v", progress, err)
	}
	processing, err := ParseWebhookEvent([]byte(`{"type":"job_processing","job_id":"j","status":"processing","url":"u","message":"Job Started by Worker"}`))
	if err != nil || processing.Type != EventJobProcessing || processing.Message == "" {
		t.Fatalf("processing: %+v %v", processing, err)
	}

	for _, bad := range []string{`not json`, `{"job_id":"j"}`} {
		if _, err := ParseWebhookEvent([]byte(bad)); err == nil {
			t.Errorf("ParseWebhookEvent(%s) accepted", bad)
		}
	}
}

func TestParseOrgWebhookEvent(t *testing.T) {
	e, err := ParseOrgWebhookEvent([]byte(`{"event":"job.completed","delivery_id":"d1","at":"2026-12-01T10:00:00Z","data":{"job_id":"j1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if e.Event != OrgEventJobCompleted || e.DeliveryID != "d1" || e.JobID() != "j1" {
		t.Fatalf("unexpected %+v", e)
	}
	if _, err := ParseOrgWebhookEvent([]byte(`{"type":"job_completed"}`)); err == nil {
		t.Fatal("a job webhook is not an organization event")
	}
}

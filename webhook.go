package tornado

import (
	"crypto/hmac"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Webhook headers.
const (
	// WebhookKeyHeader carries the "Simple key" of an organization webhook
	// endpoint created in the dashboard.
	WebhookKeyHeader = "X-Tornado-Webhook-Key"
	// SignatureHeader carries the signature of a signed media-job webhook,
	// in the form "t=<unix-seconds>,v1=<hex-hmac>".
	SignatureHeader = "X-Tornado-Signature"
)

// ErrWebhookUnverified is wrapped by every webhook verification failure.
// Answer such a request with 401 and do not process it.
var ErrWebhookUnverified = errors.New("tornado: webhook not verified")

// maxWebhookBody bounds the body read by VerifyRequest.
const maxWebhookBody = 10 << 20

// VerifyWebhookKey checks the X-Tornado-Webhook-Key value received with an
// organization webhook against the key saved when the endpoint was created.
// The comparison runs in constant time. A missing or different value, or an
// empty expected key, is rejected.
func VerifyWebhookKey(received, expected string) error {
	if expected == "" {
		return fmt.Errorf("%w: the expected webhook key is empty", ErrWebhookUnverified)
	}
	if received == "" {
		return fmt.Errorf("%w: missing %s header", ErrWebhookUnverified, WebhookKeyHeader)
	}
	if subtle.ConstantTimeCompare([]byte(received), []byte(expected)) != 1 {
		return fmt.Errorf("%w: %s does not match", ErrWebhookUnverified, WebhookKeyHeader)
	}
	return nil
}

// VerifyWebhookKeyRequest applies VerifyWebhookKey to the
// X-Tornado-Webhook-Key header of r.
func VerifyWebhookKeyRequest(r *http.Request, expected string) error {
	return VerifyWebhookKey(r.Header.Get(WebhookKeyHeader), expected)
}

// Signature is a parsed X-Tornado-Signature header.
type Signature struct {
	// Timestamp is the "t" value in Unix seconds; RawTimestamp is its text
	// exactly as received.
	Timestamp    int64
	RawTimestamp string
	// V1 holds the decoded "v1" HMAC values (one or more).
	V1 [][]byte
}

// ParseSignature parses a header of the form "t=<unix-seconds>,v1=<hex-hmac>".
// Unknown keys are ignored; "t" and at least one valid "v1" are required.
func ParseSignature(header string) (*Signature, error) {
	if strings.TrimSpace(header) == "" {
		return nil, fmt.Errorf("%w: missing %s header", ErrWebhookUnverified, SignatureHeader)
	}
	sig := &Signature{}
	seenT := false
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "t":
			if seenT {
				return nil, fmt.Errorf("%w: several timestamps in %s", ErrWebhookUnverified, SignatureHeader)
			}
			v = strings.TrimSpace(v)
			ts, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid timestamp in %s", ErrWebhookUnverified, SignatureHeader)
			}
			sig.Timestamp, sig.RawTimestamp, seenT = ts, v, true
		case "v1":
			mac, err := hex.DecodeString(strings.TrimSpace(v))
			if err != nil || len(mac) == 0 {
				return nil, fmt.Errorf("%w: invalid v1 value in %s", ErrWebhookUnverified, SignatureHeader)
			}
			sig.V1 = append(sig.V1, mac)
		}
	}
	if !seenT {
		return nil, fmt.Errorf("%w: no timestamp in %s", ErrWebhookUnverified, SignatureHeader)
	}
	if len(sig.V1) == 0 {
		return nil, fmt.Errorf("%w: no v1 signature in %s", ErrWebhookUnverified, SignatureHeader)
	}
	return sig, nil
}

// DefaultSignatureTolerance is the replay window used when
// SignatureVerifier.Tolerance is zero.
const DefaultSignatureTolerance = 5 * time.Minute

// SignatureVerifier checks the X-Tornado-Signature header of signed
// media-job webhooks: it parses "t=<unix-seconds>,v1=<hex-hmac>", rejects a
// timestamp outside the replay window, and compares each v1 value in
// constant time with an HMAC of the raw request body.
//
// The public documentation does not state the hash function nor the exact
// bytes covered by the HMAC, so the SDK does not guess them: set Hash and
// SignedPayload from the signing contract of your webhook family. Verify
// refuses to run while either is nil.
type SignatureVerifier struct {
	// Secret is the signing secret.
	Secret Secret
	// Hash creates the HMAC hash, for example sha256.New.
	Hash func() hash.Hash
	// SignedPayload returns the bytes covered by the HMAC, given the "t"
	// value exactly as received and the raw request body.
	SignedPayload func(timestamp string, body []byte) []byte
	// Tolerance is the accepted distance between the "t" value and now, in
	// both directions (default 5 minutes).
	Tolerance time.Duration
	// Now returns the current time (default time.Now).
	Now func() time.Time
}

// Verify checks header against the raw body bytes, exactly as received.
func (v *SignatureVerifier) Verify(header string, body []byte) error {
	if v.Secret == "" {
		return fmt.Errorf("%w: the signing secret is empty", ErrWebhookUnverified)
	}
	if v.Hash == nil || v.SignedPayload == nil {
		return fmt.Errorf("%w: SignatureVerifier.Hash and SignatureVerifier.SignedPayload must be set", ErrWebhookUnverified)
	}
	sig, err := ParseSignature(header)
	if err != nil {
		return err
	}
	now := time.Now
	if v.Now != nil {
		now = v.Now
	}
	tolerance := v.Tolerance
	if tolerance <= 0 {
		tolerance = DefaultSignatureTolerance
	}
	age := now().Sub(time.Unix(sig.Timestamp, 0))
	if age > tolerance || age < -tolerance {
		return fmt.Errorf("%w: timestamp outside the %s replay window", ErrWebhookUnverified, tolerance)
	}
	mac := hmac.New(v.Hash, []byte(v.Secret))
	mac.Write(v.SignedPayload(sig.RawTimestamp, body))
	expected := mac.Sum(nil)
	for _, candidate := range sig.V1 {
		if hmac.Equal(candidate, expected) {
			return nil
		}
	}
	return fmt.Errorf("%w: signature does not match", ErrWebhookUnverified)
}

// VerifyRequest reads the body of r (up to 10 MiB), verifies it against the
// X-Tornado-Signature header and returns the body for parsing.
func (v *SignatureVerifier) VerifyRequest(r *http.Request) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBody+1))
	if err != nil {
		return nil, fmt.Errorf("tornado: read webhook body: %w", err)
	}
	if len(body) > maxWebhookBody {
		return nil, fmt.Errorf("%w: body larger than %d bytes", ErrWebhookUnverified, maxWebhookBody)
	}
	if err := v.Verify(r.Header.Get(SignatureHeader), body); err != nil {
		return nil, err
	}
	return body, nil
}

// Values of WebhookEvent.Type for webhooks sent to a job's webhook_url.
const (
	EventJobProcessing  = "job_processing"
	EventJobCompleted   = "job_completed"
	EventJobFailed      = "job_failed"
	EventJobWarning     = "job_warning"
	EventJobSkipped     = "job_skipped"
	EventBatchCompleted = "batch_completed"
	EventProgress       = "progress"
)

// WebhookEvent is the payload POSTed to a job's webhook_url. Which fields
// are set depends on Type.
type WebhookEvent struct {
	Type   string `json:"type"`
	JobID  string `json:"job_id,omitempty"`
	Status string `json:"status,omitempty"`
	URL    string `json:"url,omitempty"`
	// Message: job_processing.
	Message string `json:"message,omitempty"`

	// job_completed. Key is a storage key, not a download URL.
	Key              string         `json:"key,omitempty"`
	S3URL            string         `json:"s3_url,omitempty"`
	Folder           string         `json:"folder,omitempty"`
	Title            string         `json:"title,omitempty"`
	Description      string         `json:"description,omitempty"`
	ReleaseDate      string         `json:"release_date,omitempty"`
	Channel          string         `json:"channel,omitempty"`
	SubtitleKey      string         `json:"subtitle_key,omitempty"`
	SubtitleURL      string         `json:"subtitle_url,omitempty"`
	ThumbnailKey     string         `json:"thumbnail_key,omitempty"`
	ThumbnailURL     string         `json:"thumbnail_url,omitempty"`
	ClipFiles        []ClipFile     `json:"clip_files,omitempty"`
	ReencodingNotice string         `json:"reencoding_notice,omitempty"`
	ContentNotice    *ContentNotice `json:"content_notice,omitempty"`

	// job_failed and job_warning.
	Error       string   `json:"error,omitempty"`
	FailureKind string   `json:"failure_kind,omitempty"`
	Failure     *Failure `json:"failure,omitempty"`

	// job_skipped.
	Reason string `json:"reason,omitempty"`

	// batch_completed.
	BatchID           string `json:"batch_id,omitempty"`
	ShowURL           string `json:"show_url,omitempty"`
	TotalEpisodes     int    `json:"total_episodes,omitempty"`
	CompletedEpisodes int    `json:"completed_episodes,omitempty"`
	FailedEpisodes    int    `json:"failed_episodes,omitempty"`
	SkippedEpisodes   int    `json:"skipped_episodes,omitempty"`

	// progress: Stage is downloading, download_complete, muxing,
	// mux_complete or uploading.
	Stage           string  `json:"stage,omitempty"`
	ProgressPercent float64 `json:"progress_percent,omitempty"`

	// Raw is the JSON payload received.
	Raw json.RawMessage `json:"-"`
}

// ParseWebhookEvent decodes the body of a job webhook. Verify the request
// first when your webhook is signed.
func ParseWebhookEvent(body []byte) (*WebhookEvent, error) {
	var e WebhookEvent
	if err := json.Unmarshal(body, &e); err != nil {
		return nil, fmt.Errorf("tornado: decode webhook: %w", err)
	}
	if e.Type == "" {
		return nil, errors.New(`tornado: decode webhook: no "type" field`)
	}
	e.Raw = append(json.RawMessage(nil), body...)
	return &e, nil
}

// Values of OrgWebhookEvent.Event for organization webhook endpoints.
const (
	OrgEventJobCompleted = "job.completed"
	OrgEventJobFailed    = "job.failed"
)

// OrgWebhookEvent is the payload sent to an organization webhook endpoint
// configured in the dashboard. Deduplicate deliveries on DeliveryID.
type OrgWebhookEvent struct {
	Event      string `json:"event"`
	DeliveryID string `json:"delivery_id"`
	At         string `json:"at"`
	// Data holds the job fields; see JobID.
	Data json.RawMessage `json:"data"`
}

// JobID returns data.job_id, or "" if absent.
func (e *OrgWebhookEvent) JobID() string {
	var d struct {
		JobID string `json:"job_id"`
	}
	if json.Unmarshal(e.Data, &d) != nil {
		return ""
	}
	return d.JobID
}

// ParseOrgWebhookEvent decodes the body of an organization webhook. Verify
// the request first (VerifyWebhookKeyRequest for Simple key endpoints).
func ParseOrgWebhookEvent(body []byte) (*OrgWebhookEvent, error) {
	var e OrgWebhookEvent
	if err := json.Unmarshal(body, &e); err != nil {
		return nil, fmt.Errorf("tornado: decode webhook: %w", err)
	}
	if e.Event == "" {
		return nil, errors.New(`tornado: decode webhook: no "event" field`)
	}
	return &e, nil
}

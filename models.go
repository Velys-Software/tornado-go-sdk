package tornado

import (
	"encoding/json"
	"strings"
	"time"
)

// JobStatus is the status of a job, as returned by GET /jobs/{id}.
type JobStatus string

// Job statuses. Pending and Processing are the only non-final ones.
const (
	StatusPending          JobStatus = "Pending"
	StatusProcessing       JobStatus = "Processing"
	StatusCompleted        JobStatus = "Completed"
	StatusFailed           JobStatus = "Failed"
	StatusWarning          JobStatus = "Warning"
	StatusSkipped          JobStatus = "Skipped"
	StatusCancelled        JobStatus = "Cancelled"
	StatusCancelledByAdmin JobStatus = "CancelledByAdmin"
)

// IsFinal reports whether the status will not change any more.
func (s JobStatus) IsFinal() bool {
	switch s {
	case StatusCompleted, StatusFailed, StatusWarning, StatusSkipped, StatusCancelled, StatusCancelledByAdmin:
		return true
	}
	return false
}

// listFilter returns the value accepted by the status filter of GET /jobs.
func (s JobStatus) listFilter() string {
	if s == StatusCancelledByAdmin {
		return "cancelled_by_admin"
	}
	return strings.ToLower(string(s))
}

// Values of Job.ErrorType.
const (
	ErrorTypeError   = "error"
	ErrorTypeWarning = "warning"
)

// Documented values of Job.FailureKind and Failure.Kind. Branch on these
// rather than on the text of Job.Error, which can change.
const (
	// Content verdicts (status Warning).
	FailureGeoBlocked        = "geo_blocked"
	FailurePrivate           = "private"
	FailureMembersOnly       = "members_only"
	FailurePremiumOnly       = "premium_only"
	FailureAgeRestricted     = "age_restricted"
	FailureDeletedByUploader = "deleted_by_uploader"
	FailureCopyrightTakedown = "copyright_takedown"
	FailurePolicyViolation   = "policy_violation"
	FailureAccountTerminated = "account_terminated"
	FailureLiveUpcoming      = "live_upcoming"
	FailureSignInRequired    = "sign_in_required"
	FailureClipOutOfRange    = "clip_out_of_range"

	// Storage destination refusals (status Failed).
	FailureDestinationPermission  = "destination_permission"
	FailureDestinationNotFound    = "destination_not_found"
	FailureDestinationCredentials = "destination_credentials"
	FailureDestinationBilling     = "destination_billing"

	// Account refusals after submission (status Failed).
	FailureBudgetPaused          = "budget_paused"
	FailureKeyPaused             = "key_paused"
	FailureSubscriptionSuspended = "subscription_suspended"
	FailureAPIKeyRevoked         = "api_key_revoked"
)

// StorageProvider names a storage provider, for inline storage
// (InlineStorage.Provider) or to pick a saved destination
// (CreateJobRequest.StorageProvider).
type StorageProvider string

// Storage providers accepted by the API.
const (
	ProviderS3   StorageProvider = "s3"
	ProviderBlob StorageProvider = "blob"
	ProviderGCS  StorageProvider = "gcs"
	ProviderOSS  StorageProvider = "oss"
)

// InlineStorage carries storage credentials for one job, in the "storage"
// field of POST /jobs (and of DELETE /jobs/{id}/file). Fill the fields of the
// chosen provider only:
//
//   - s3: Endpoint, Bucket, Region, AccessKey, SecretKey
//   - blob: AccountName, Container, and AccountKey or SASToken
//   - gcs: ProjectID, Bucket, ServiceAccountJSON
//   - oss: Endpoint, Bucket, AccessKeyID, AccessKeySecret
//
// FolderPrefix and BaseFolder are optional for every provider.
type InlineStorage struct {
	Provider StorageProvider `json:"provider"`

	Endpoint string `json:"endpoint,omitempty"`
	Bucket   string `json:"bucket,omitempty"`
	Region   string `json:"region,omitempty"`

	// S3
	AccessKey string `json:"access_key,omitempty"`
	SecretKey Secret `json:"secret_key,omitempty"`

	// Azure Blob
	AccountName string `json:"account_name,omitempty"`
	Container   string `json:"container,omitempty"`
	AccountKey  Secret `json:"account_key,omitempty"`
	SASToken    Secret `json:"sas_token,omitempty"`

	// Google Cloud Storage
	ProjectID          string `json:"project_id,omitempty"`
	ServiceAccountJSON Secret `json:"service_account_json,omitempty"`

	// Alibaba OSS
	AccessKeyID     string `json:"access_key_id,omitempty"`
	AccessKeySecret Secret `json:"access_key_secret,omitempty"`

	FolderPrefix string `json:"folder_prefix,omitempty"`
	BaseFolder   string `json:"base_folder,omitempty"`
}

// ClipRange is one excerpt requested through CreateJobRequest.Clips.
// Timestamps are seconds, MM:SS or HH:MM:SS.
type ClipRange struct {
	ClipStart string `json:"clip_start"`
	ClipEnd   string `json:"clip_end"`
}

// CreateJobRequest is the body of POST /jobs. Only URL is required; empty
// fields are omitted so the API applies its defaults.
//
// If URL is a YouTube playlist (list=PL…, UU…, OL…), a YouTube channel or a
// Spotify show, the API creates a batch of jobs for the whole collection.
type CreateJobRequest struct {
	URL string `json:"url"`

	// Format: mp4, mkv, webm, mov, m4a, mp3, ogg, opus.
	Format string `json:"format,omitempty"`
	// VideoCodec: copy, h264, h265, hevc, vp9, vp8.
	VideoCodec string `json:"video_codec,omitempty"`
	// AudioCodec: copy, aac, opus, mp3, vorbis.
	AudioCodec string `json:"audio_codec,omitempty"`
	// AudioBitrate: 64k, 128k, 192k, 256k, 320k.
	AudioBitrate string `json:"audio_bitrate,omitempty"`
	// VideoQuality is the CRF (0-51, lower is better), used when VideoCodec
	// is not copy. Use Int to set it, since 0 is a valid value.
	VideoQuality *int `json:"video_quality,omitempty"`
	// QualityPreset: highest, high, medium, low, lowest.
	QualityPreset string `json:"quality_preset,omitempty"`
	// MaxResolution: best, lowest, 2160, 1440, 1080, 720, 480, 360, 240, 144.
	MaxResolution string `json:"max_resolution,omitempty"`

	// Filename without extension.
	Filename string `json:"filename,omitempty"`
	// Folder prefix for the delivered file.
	Folder string `json:"folder,omitempty"`

	AudioOnly         bool `json:"audio_only,omitempty"`
	DownloadSubtitles bool `json:"download_subtitles,omitempty"`
	DownloadThumbnail bool `json:"download_thumbnail,omitempty"`

	// ClipStart and ClipEnd cut one excerpt (seconds, MM:SS or HH:MM:SS).
	ClipStart string `json:"clip_start,omitempty"`
	ClipEnd   string `json:"clip_end,omitempty"`
	// Clips requests 1 to 100 excerpts from one download, delivered as
	// Job.ClipFiles. Mutually exclusive with ClipStart/ClipEnd.
	Clips []ClipRange `json:"clips,omitempty"`

	LiveRecording bool `json:"live_recording,omitempty"`
	LiveFromStart bool `json:"live_from_start,omitempty"`
	// MaxDuration is the maximum recording duration in seconds.
	MaxDuration  int  `json:"max_duration,omitempty"`
	WaitForVideo bool `json:"wait_for_video,omitempty"`

	// WebhookURL receives a POST when the job ends.
	WebhookURL            string `json:"webhook_url,omitempty"`
	EnableProgressWebhook bool   `json:"enable_progress_webhook,omitempty"`

	// Storage sends inline credentials for this job. Mutually exclusive
	// with StorageProvider.
	Storage *InlineStorage `json:"storage,omitempty"`
	// StorageProvider selects one of your saved destinations.
	StorageProvider StorageProvider `json:"storage_provider,omitempty"`

	// Paused creates a Spotify show batch without starting it; see
	// RenameBatchJobs and StartBatch.
	Paused bool `json:"paused,omitempty"`

	// Cookies is a Netscape cookies.txt export of an age-verified YouTube
	// account, for an age-restricted single video only.
	Cookies Secret `json:"cookies,omitempty"`
}

// Int returns a pointer to v, for optional integer fields such as
// CreateJobRequest.VideoQuality.
func Int(v int) *int { return &v }

// Episode is one episode of a Spotify show batch.
type Episode struct {
	JobID       string `json:"job_id"`
	URL         string `json:"url"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	ReleaseDate string `json:"release_date,omitempty"`
}

// CreateJobResponse is the response of POST /jobs. A single video sets
// JobID. A Spotify show, YouTube playlist or YouTube channel sets BatchID
// and the fields of that batch kind.
type CreateJobResponse struct {
	JobID string `json:"job_id,omitempty"`

	BatchID string `json:"batch_id,omitempty"`

	// Spotify show batch.
	TotalEpisodes int       `json:"total_episodes,omitempty"`
	Paused        bool      `json:"paused,omitempty"`
	Episodes      []Episode `json:"episodes,omitempty"`
	EpisodeJobs   []string  `json:"episode_jobs,omitempty"`

	// YouTube playlist or channel batch.
	TotalVideos int      `json:"total_videos,omitempty"`
	VideoJobs   []string `json:"video_jobs,omitempty"`
	ChannelID   string   `json:"channel_id,omitempty"`
	PlaylistID  string   `json:"playlist_id,omitempty"`

	// ReencodingNotice is set when the account cannot use the requested
	// conversion: the source codecs will be delivered.
	ReencodingNotice string `json:"reencoding_notice,omitempty"`
}

// IsBatch reports whether the request created a batch instead of one job.
func (r *CreateJobResponse) IsBatch() bool { return r.BatchID != "" }

// JobIDs returns the IDs of every job created by the request.
func (r *CreateJobResponse) JobIDs() []string {
	switch {
	case r.JobID != "":
		return []string{r.JobID}
	case len(r.VideoJobs) > 0:
		return r.VideoJobs
	default:
		return r.EpisodeJobs
	}
}

// Failure details a typed verdict. It is set when Job.FailureKind is set.
type Failure struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	// DetectedBy is the stage that found the failure, for example precheck,
	// destination or worker.
	DetectedBy string `json:"detected_by,omitempty"`
	// AllowedCountries and BlockedCountries are ISO codes (geo_blocked only).
	AllowedCountries []string `json:"allowed_countries,omitempty"`
	BlockedCountries []string `json:"blocked_countries,omitempty"`
	// ScheduledStartUnix is the scheduled start in Unix seconds
	// (live_upcoming only, when published).
	ScheduledStartUnix int64 `json:"scheduled_start_unix,omitempty"`
}

// ClipFile is one delivered excerpt of a job submitted with Clips.
type ClipFile struct {
	ClipStart string `json:"clip_start"`
	ClipEnd   string `json:"clip_end"`
	S3Key     string `json:"s3_key"`
	S3URL     string `json:"s3_url"`
	FileSize  int64  `json:"file_size"`
}

// ContentNotice tells that a delivered file does not start at the beginning of
// the video, because the first part of a live replay could not be retrieved.
type ContentNotice struct {
	// Code is "beginning_unavailable".
	Code string `json:"code"`
	// Message is a sentence for humans; read the other fields instead.
	Message string `json:"message"`
	// EstimatedStartSeconds is the estimated position in the video at which the
	// file starts.
	EstimatedStartSeconds float64 `json:"estimated_start_seconds"`
	// FirstServedSegment is the number of the first segment the source served.
	FirstServedSegment int64 `json:"first_served_segment"`
	// DeliveredSeconds (measured duration of the file) and SourceDurationSeconds
	// (duration announced by the source) are set only when the source serves
	// just the end of a live replay it has not finished processing.
	DeliveredSeconds      float64 `json:"delivered_seconds,omitempty"`
	SourceDurationSeconds int64   `json:"source_duration_seconds,omitempty"`
}

// Job is a job as returned by GET /jobs/{id} and GET /jobs. Fields the API
// omits or sends as null keep their zero value. Pending and Processing jobs
// only carry the base fields (ID, URL, Status, S3URL, SubtitleURL, Error,
// ErrorType, Step, CreatedAt).
type Job struct {
	ID     string    `json:"id"`
	URL    string    `json:"url"`
	Status JobStatus `json:"status"`
	// Step is a progress label for display; new labels can appear.
	Step string `json:"step,omitempty"`

	// S3URL is the signed download URL of a completed job. Use it
	// unchanged, query string included; it expires.
	S3URL        string     `json:"s3_url,omitempty"`
	S3Key        string     `json:"s3_key,omitempty"`
	SubtitleURL  string     `json:"subtitle_url,omitempty"`
	ThumbnailURL string     `json:"thumbnail_url,omitempty"`
	ClipFiles    []ClipFile `json:"clip_files,omitempty"`
	// FileSize is in bytes (the sum of all excerpts for a multi-clip job).
	FileSize int64 `json:"file_size,omitempty"`

	Error       string   `json:"error,omitempty"`
	ErrorType   string   `json:"error_type,omitempty"`
	FailureKind string   `json:"failure_kind,omitempty"`
	Failure     *Failure `json:"failure,omitempty"`
	// ReencodingNotice is informational: a requested conversion was not
	// applied and the file was delivered with its source codecs.
	ReencodingNotice string `json:"reencoding_notice,omitempty"`
	// ContentNotice is set on a completed job whose file lacks the beginning
	// of the video.
	ContentNotice *ContentNotice `json:"content_notice,omitempty"`

	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	ReleaseDate string `json:"release_date,omitempty"`
	Folder      string `json:"folder,omitempty"`
	BatchID     string `json:"batch_id,omitempty"`

	RequestedQuality string `json:"requested_quality,omitempty"`
	ActualQuality    string `json:"actual_quality,omitempty"`
	NativeVideoCodec string `json:"native_video_codec,omitempty"`
	NativeAudioCodec string `json:"native_audio_codec,omitempty"`
	DownloadStrategy string `json:"download_strategy,omitempty"`
	WebhookStatus    string `json:"webhook_status,omitempty"`
	WebhookAttempts  int    `json:"webhook_attempts,omitempty"`
	WebhookLastError string `json:"webhook_last_error,omitempty"`

	DownloadSpeedMbps    float64 `json:"download_speed_mbps,omitempty"`
	UploadSpeedMbps      float64 `json:"upload_speed_mbps,omitempty"`
	ExtractDurationMs    int64   `json:"extract_duration_ms,omitempty"`
	DownloadDurationMs   int64   `json:"download_duration_ms,omitempty"`
	MuxDurationMs        int64   `json:"mux_duration_ms,omitempty"`
	UploadDurationMs     int64   `json:"upload_duration_ms,omitempty"`
	TotalDurationMs      int64   `json:"total_duration_ms,omitempty"`
	PrecheckDurationMs   int64   `json:"precheck_duration_ms,omitempty"`
	IOWaitMs             int64   `json:"io_wait_ms,omitempty"`
	CPUWaitMs            int64   `json:"cpu_wait_ms,omitempty"`
	UploadWaitMs         int64   `json:"upload_wait_ms,omitempty"`
	SubtitleDurationMs   int64   `json:"subtitle_duration_ms,omitempty"`
	FileMoveMs           int64   `json:"file_move_ms,omitempty"`
	QueueWaitMs          int64   `json:"queue_wait_ms,omitempty"`
	CascadeTotalAttempts int     `json:"cascade_total_attempts,omitempty"`
	DownloadRetries      int     `json:"download_retries,omitempty"`
	UploadRetries        int     `json:"upload_retries,omitempty"`

	// CreatedAt and FinishedAt are milliseconds since the Unix epoch.
	CreatedAt  int64 `json:"created_at,omitempty"`
	FinishedAt int64 `json:"finished_at,omitempty"`

	// Request parameters echoed back by completed jobs.
	Format                string `json:"format,omitempty"`
	VideoCodec            string `json:"video_codec,omitempty"`
	AudioCodec            string `json:"audio_codec,omitempty"`
	AudioBitrate          string `json:"audio_bitrate,omitempty"`
	VideoQuality          *int   `json:"video_quality,omitempty"`
	Filename              string `json:"filename,omitempty"`
	AudioOnly             bool   `json:"audio_only,omitempty"`
	DownloadSubtitles     bool   `json:"download_subtitles,omitempty"`
	DownloadThumbnail     bool   `json:"download_thumbnail,omitempty"`
	QualityPreset         string `json:"quality_preset,omitempty"`
	MaxResolution         string `json:"max_resolution,omitempty"`
	ClipStart             string `json:"clip_start,omitempty"`
	ClipEnd               string `json:"clip_end,omitempty"`
	LiveRecording         bool   `json:"live_recording,omitempty"`
	LiveFromStart         bool   `json:"live_from_start,omitempty"`
	MaxDuration           int    `json:"max_duration,omitempty"`
	WaitForVideo          bool   `json:"wait_for_video,omitempty"`
	EnableProgressWebhook bool   `json:"enable_progress_webhook,omitempty"`

	// Raw is the JSON object received, for fields this type does not model.
	Raw json.RawMessage `json:"-"`
}

// UnmarshalJSON decodes a job and keeps the raw JSON in Raw.
func (j *Job) UnmarshalJSON(data []byte) error {
	type plain Job
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	*j = Job(p)
	j.Raw = append(json.RawMessage(nil), data...)
	return nil
}

// Created returns CreatedAt as a time.Time (zero if absent).
func (j *Job) Created() time.Time { return millis(j.CreatedAt) }

// Finished returns FinishedAt as a time.Time (zero if absent).
func (j *Job) Finished() time.Time { return millis(j.FinishedAt) }

func millis(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

// ListJobsParams filters GET /jobs. Zero values are not sent: the API then
// uses limit 20, offset 0 and no status filter.
type ListJobsParams struct {
	// Limit is capped at 100 by the API.
	Limit  int
	Offset int
	Status JobStatus
}

// JobList is the response of GET /jobs, newest jobs first.
type JobList struct {
	Jobs []Job `json:"jobs"`
	// Total counts every matching job before pagination.
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

// CancelJobResponse is the response of DELETE /jobs/{id}.
type CancelJobResponse struct {
	Message string `json:"message"`
	JobID   string `json:"job_id"`
	// Status is "cancelled" (the job was queued and is gone) or
	// "cancelling" (the worker aborts at its next checkpoint; poll the job
	// for its final status).
	Status string `json:"status"`
}

// RetryJobResponse is the response of POST /jobs/{id}/retry.
type RetryJobResponse struct {
	JobID         string `json:"job_id"`
	OriginalJobID string `json:"original_job_id"`
	Message       string `json:"message"`
	// ReencodingNotice is set when the account cannot use the requested
	// conversion: the source codecs will be delivered.
	ReencodingNotice string `json:"reencoding_notice,omitempty"`
}

// DeleteFileResponse is the response of DELETE /jobs/{id}/file.
type DeleteFileResponse struct {
	Message string `json:"message"`
	JobID   string `json:"job_id"`
	// DeletedKey is set for a single-file job.
	DeletedKey string `json:"deleted_key,omitempty"`
	// DeletedFiles is set for a multi-clip job.
	DeletedFiles int `json:"deleted_files,omitempty"`
}

// BulkJob is one item of a bulk request.
type BulkJob struct {
	URL      string `json:"url"`
	Filename string `json:"filename,omitempty"`
}

// MaxBulkJobs is the maximum number of jobs in one POST /jobs/bulk request.
const MaxBulkJobs = 100

// BulkRequest is the body of POST /jobs/bulk: up to 100 URLs sharing the
// same options. The route does not accept inline storage, clips, cookies or
// progress webhooks.
type BulkRequest struct {
	Jobs []BulkJob `json:"jobs"`

	Folder            string `json:"folder,omitempty"`
	Format            string `json:"format,omitempty"`
	VideoCodec        string `json:"video_codec,omitempty"`
	AudioCodec        string `json:"audio_codec,omitempty"`
	AudioBitrate      string `json:"audio_bitrate,omitempty"`
	VideoQuality      *int   `json:"video_quality,omitempty"`
	AudioOnly         bool   `json:"audio_only,omitempty"`
	DownloadSubtitles bool   `json:"download_subtitles,omitempty"`
	DownloadThumbnail bool   `json:"download_thumbnail,omitempty"`
	QualityPreset     string `json:"quality_preset,omitempty"`
	MaxResolution     string `json:"max_resolution,omitempty"`
	ClipStart         string `json:"clip_start,omitempty"`
	ClipEnd           string `json:"clip_end,omitempty"`
	LiveRecording     bool   `json:"live_recording,omitempty"`
	LiveFromStart     bool   `json:"live_from_start,omitempty"`
	MaxDuration       int    `json:"max_duration,omitempty"`
	WaitForVideo      bool   `json:"wait_for_video,omitempty"`
	WebhookURL        string `json:"webhook_url,omitempty"`
}

// BulkResponse is the response of POST /jobs/bulk. BatchID only groups the
// jobs: it is not a GET /batch/{id} resource. Follow each job with GetJob.
type BulkResponse struct {
	BatchID string `json:"batch_id"`
	// TotalJobs can be smaller than the number submitted if some jobs could
	// not be enqueued.
	TotalJobs int      `json:"total_jobs"`
	JobIDs    []string `json:"job_ids"`
	// RejectedJobs holds the positions in the submitted Jobs (from 0) of the
	// items that could not be queued; submit them again. Empty when every
	// item was accepted.
	RejectedJobs []int `json:"rejected_jobs,omitempty"`
	// ReencodingNotice is set when the account cannot use the requested
	// conversion: the source codecs will be delivered.
	ReencodingNotice string `json:"reencoding_notice,omitempty"`
}

// BatchStatus is the status of a playlist, channel or show batch.
type BatchStatus string

// Batch statuses.
const (
	BatchPaused     BatchStatus = "paused"
	BatchProcessing BatchStatus = "processing"
	// BatchCompleted: every episode succeeded.
	BatchCompleted BatchStatus = "completed"
	// BatchFinished: every episode is done, some failed or were skipped.
	BatchFinished BatchStatus = "finished"
)

// Batch is the response of GET /batch/{id}.
type Batch struct {
	ID string `json:"id"`
	// ShowURL is the original playlist or show URL.
	ShowURL           string      `json:"show_url"`
	Status            BatchStatus `json:"status"`
	Folder            string      `json:"folder,omitempty"`
	TotalEpisodes     int         `json:"total_episodes"`
	CompletedEpisodes int         `json:"completed_episodes"`
	FailedEpisodes    int         `json:"failed_episodes"`
	SkippedEpisodes   int         `json:"skipped_episodes"`
	EpisodeJobs       []string    `json:"episode_jobs"`
}

// IsDone reports whether every job of the batch has ended.
func (b *Batch) IsDone() bool {
	if b.Status == BatchCompleted || b.Status == BatchFinished {
		return true
	}
	return b.TotalEpisodes > 0 &&
		b.CompletedEpisodes+b.FailedEpisodes+b.SkippedEpisodes >= b.TotalEpisodes
}

// BatchRename renames one job of a paused batch.
type BatchRename struct {
	JobID string `json:"job_id"`
	// Filename without extension.
	Filename string `json:"filename"`
}

// RenameResponse is the response of PATCH /batch/{id}/jobs. Renames are
// applied one by one, so a success can still list errors.
type RenameResponse struct {
	Updated int      `json:"updated"`
	Errors  []string `json:"errors"`
}

// StartBatchResponse is the response of POST /batch/{id}/start.
type StartBatchResponse struct {
	BatchID string `json:"batch_id"`
	// StartedJobs can be zero on a repeated start.
	StartedJobs int    `json:"started_jobs"`
	Status      string `json:"status"`
}

// Metadata is the response of POST /metadata. Every field may be absent
// when the source does not expose it; it then keeps its zero value.
type Metadata struct {
	Title       string  `json:"title"`
	Duration    float64 `json:"duration"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	Extractor   string  `json:"extractor"`
	Uploader    string  `json:"uploader"`
	Thumbnail   string  `json:"thumbnail"`
	Description string  `json:"description"`
	ViewCount   int64   `json:"view_count"`
	LikeCount   int64   `json:"like_count"`
	// UploadDate is YYYYMMDD.
	UploadDate     string `json:"upload_date"`
	FilesizeApprox int64  `json:"filesize_approx"`
}

// ShortInfo is the response of POST /is-short.
type ShortInfo struct {
	IsShort bool `json:"is_short"`
	// VideoType is "short", "video" or "live".
	VideoType string `json:"video_type"`
	// Width, Height and AspectRatio are nil when dimensions are unknown.
	Width           *int     `json:"width"`
	Height          *int     `json:"height"`
	AspectRatio     *float64 `json:"aspect_ratio"`
	DurationSeconds int      `json:"duration_seconds"`
}

// SpotifyShowVideo is the response of GET /spotify/show/{id}/hasVideo.
type SpotifyShowVideo struct {
	ShowID          string `json:"show_id"`
	HasVideo        bool   `json:"has_video"`
	EpisodesScanned int    `json:"episodes_scanned"`
	TotalEpisodes   int    `json:"total_episodes"`
	// Determinate is false when HasVideo=false only covers part of the show.
	Determinate bool `json:"determinate"`
	Cached      bool `json:"cached"`
}

// Usage is the response of GET /usage. Optional groups of fields are present
// only when the account has the matching configuration.
type Usage struct {
	ClientName string `json:"client_name"`
	UsageCount int64  `json:"usage_count"`
	// StorageUsageGB is the cumulative transferred volume in decimal GB.
	StorageUsageGB          float64 `json:"storage_usage_gb"`
	StorageReservedGB       float64 `json:"storage_reserved_gb"`
	StorageEffectiveUsageGB float64 `json:"storage_effective_usage_gb"`

	// Billing period (Unix seconds) and usage, when billing lookup succeeds.
	BillingPeriodStart   int64  `json:"billing_period_start,omitempty"`
	BillingPeriodEnd     int64  `json:"billing_period_end,omitempty"`
	CurrentPeriodUsageGB int64  `json:"current_period_usage_gb,omitempty"`
	BillingError         string `json:"billing_error,omitempty"`

	// Storage quota of trial or limited keys; nil when there is none.
	StorageLimitGB     *float64 `json:"storage_limit_gb,omitempty"`
	StorageLimitBytes  *int64   `json:"storage_limit_bytes,omitempty"`
	StorageRemainingGB *float64 `json:"storage_remaining_gb,omitempty"`

	// Key limits; zero when not configured.
	MaxResolutionLimit      string  `json:"max_resolution_limit,omitempty"`
	MaxDurationLimitSeconds int64   `json:"max_duration_limit_seconds,omitempty"`
	MaxFilesizeLimitBytes   int64   `json:"max_filesize_limit_bytes,omitempty"`
	MaxFilesizeLimitMB      float64 `json:"max_filesize_limit_mb,omitempty"`

	// Note is set for marketplace callers, whose counters are placeholders.
	Note string `json:"note,omitempty"`
}

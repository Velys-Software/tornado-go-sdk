# Tornado Go SDK reference

Describes version 0.1.1 of the SDK.

This page lists the main types and methods of the SDK. For a guided introduction, read the [README](README.md). For the meaning of every API field, read the [API documentation](https://docs.tornadoapi.io).

## Contents

- [Installation](#installation)
- [Client and options](#client-and-options)
- [Methods](#methods)
- [Job options](#job-options)
- [Job fields](#job-fields)
- [Waiting for completion](#waiting-for-completion)
- [Bulk requests and batches](#bulk-requests-and-batches)
- [Errors](#errors)
- [Retries and timeouts](#retries-and-timeouts)
- [Webhooks](#webhooks)
- [Examples](#examples)
- [Development and tests](#development-and-tests)
- [Publishing](#publishing)

## Installation

```bash
go get github.com/Velys-Software/tornado-go-sdk@v0.1.1
```

```go
import tornado "github.com/Velys-Software/tornado-go-sdk"
```

- Package `tornado`, version 0.1.1, Go 1.22 or later.
- Standard library only.

## Client and options

```go
client, err := tornado.NewClient(os.Getenv("TORNADO_API_KEY"))
```

`NewClient(apiKey string, opts ...Option) (*Client, error)` returns an error when the key or an option is invalid. The SDK reads no environment variable by itself.

| Option | Default | Meaning |
|---|---|---|
| `WithBaseURL(url)` | `https://api.tornadoapi.io` | API base URL |
| `WithHTTPClient(hc)` | internal client | Your own `*http.Client`. It is copied, not modified |
| `WithTimeout(d)` | 60 seconds | Timeout of one HTTP attempt; 0 disables it |
| `WithMaxRetries(n)` | 3 | Extra attempts after the first one |
| `WithRetryBackoff(base, max)` | 500 ms, 60 seconds | First wait and longest wait |

The key goes in the `x-api-key` header. The `Client` can be used by several goroutines. Its formatted output hides the key, and values of type `Secret` are hidden too.

## Methods

Every method takes a `context.Context` first and returns an `error` last.

| Method | Route | Returns |
|---|---|---|
| `CreateJob(ctx, *CreateJobRequest)` | `POST /jobs` | `*CreateJobResponse` |
| `GetJob(ctx, jobID)` | `GET /jobs/{id}` | `*Job` |
| `ListJobs(ctx, *ListJobsParams)` | `GET /jobs` | `*JobList` |
| `CancelJob(ctx, jobID)` | `DELETE /jobs/{id}` | `*CancelJobResponse` |
| `RetryJob(ctx, jobID)` | `POST /jobs/{id}/retry` | `*RetryJobResponse` |
| `DeleteJobFile(ctx, jobID, *InlineStorage)` | `DELETE /jobs/{id}/file` | `*DeleteFileResponse` |
| `WaitForJob(ctx, jobID, *WaitOptions)` | polls `GET /jobs/{id}` | `*Job` |
| `CreateBulkJobs(ctx, *BulkRequest)` | `POST /jobs/bulk` | `*BulkResponse` |
| `GetBatch(ctx, batchID)` | `GET /batch/{id}` | `*Batch` |
| `RenameBatchJobs(ctx, batchID, []BatchRename)` | `PATCH /batch/{id}/jobs` | `*RenameResponse` |
| `StartBatch(ctx, batchID)` | `POST /batch/{id}/start` | `*StartBatchResponse` |
| `WaitForBatch(ctx, batchID, *WaitOptions)` | polls `GET /batch/{id}` | `*Batch` |
| `GetMetadata(ctx, videoURL)` | `POST /metadata` | `*Metadata` |
| `IsShort(ctx, youtubeURL)` | `POST /is-short` | `*ShortInfo` |
| `SpotifyShowHasVideo(ctx, showID)` | `GET /spotify/show/{id}/hasVideo` | `*SpotifyShowVideo` |
| `GetUsage(ctx)` | `GET /usage` | `*Usage` |

`ListJobsParams` has `Limit`, `Offset` and `Status`; pass `nil` for the defaults of the API. Pass `nil` as the storage of `DeleteJobFile`, except for a job created with inline storage.

`CreateJobResponse.IsBatch()` tells whether the URL created a batch. `JobIDs()` returns every job ID in both cases.

The SDK does not manage account settings (saved destinations, notifications); use the dashboard.

## Job options

`CreateJobRequest` requires `URL`. Zero values are not sent. `VideoQuality` is a pointer, because 0 is a valid value: use `tornado.Int(20)`.

| Option | API field | Bulk | Meaning |
|---|---|---|---|
| `Format` | `format` | yes | Output container: `mp4`, `mkv`, `webm`, `mov`, `m4a`, `mp3`, `ogg`, `opus` |
| `VideoCodec` | `video_codec` | yes | `copy`, `h264`, `h265`, `hevc`, `vp9`, `vp8` |
| `AudioCodec` | `audio_codec` | yes | `copy`, `aac`, `opus`, `mp3`, `vorbis` |
| `AudioBitrate` | `audio_bitrate` | yes | Audio bitrate, for example `192k` |
| `VideoQuality` | `video_quality` | yes | CRF value, 0 to 51 (lower is better); used only when the video codec is not `copy` |
| `QualityPreset` | `quality_preset` | yes | `highest`, `high`, `medium`, `low`, `lowest` |
| `MaxResolution` | `max_resolution` | yes | `best`, `2160`, `1440`, `1080`, `720`, `480`, `360`, `240`, `144`, `lowest` |
| `Filename` | `filename` | per item | Output file name; for bulk, set it on each item |
| `Folder` | `folder` | yes | Folder prefix of the delivered file |
| `AudioOnly` | `audio_only` | yes | Deliver audio only; set the format explicitly |
| `DownloadSubtitles` | `download_subtitles` | yes | Also deliver subtitles |
| `DownloadThumbnail` | `download_thumbnail` | yes | Also deliver the thumbnail. Do not rely on it for YouTube: the job can complete without one |
| `ClipStart` | `clip_start` | yes | Start of a single clip, for example `00:01:30` |
| `ClipEnd` | `clip_end` | yes | End of a single clip |
| `Clips` | `clips` | no | Several clips (1 to 100) from one source; cannot be combined with the single clip fields |
| `LiveRecording` | `live_recording` | yes | Record a live stream |
| `LiveFromStart` | `live_from_start` | yes | Record the live stream from its beginning |
| `MaxDuration` | `max_duration` | yes | Maximum recording time of a live stream, in seconds. On-demand videos are delivered, and billed, in full |
| `WaitForVideo` | `wait_for_video` | yes | Wait for a scheduled stream |
| `WebhookURL` | `webhook_url` | yes | URL that receives the job notifications |
| `EnableProgressWebhook` | `enable_progress_webhook` | no | Also send `progress` notifications |
| `Storage` | `storage` | no | Destination credentials for this job only |
| `StorageProvider` | `storage_provider` | no | Use a destination saved on your account; exclusive with inline storage |
| `Paused` | `paused` | no | Create a Spotify show batch without starting it |
| `Cookies` | `cookies` | no | Cookies used for this job, treated as a secret |

`InlineStorage` is one structure for every provider. Set `Provider` and the fields of that provider:

| `Provider` | Fields |
|---|---|
| `ProviderS3` | `Endpoint`, `Bucket`, `Region`, `AccessKey`, `SecretKey` |
| `ProviderBlob` | `AccountName`, `Container`, `AccountKey` or `SASToken` |
| `ProviderGCS` | `ProjectID`, `Bucket`, `ServiceAccountJSON` |
| `ProviderOSS` | `Endpoint`, `Bucket`, `AccessKeyID`, `AccessKeySecret` |

`FolderPrefix` and `BaseFolder` are optional.

## Job fields

The main fields of `Job` are:

| Field | Meaning |
|---|---|
| `ID` | Job ID |
| `Status` | Current status, see [Waiting for completion](#waiting-for-completion) |
| `Step` | Processing step while the job runs |
| `S3URL` | Delivery URL of the main file; use it unchanged, query string included. Filled by `GetJob` and `WaitForJob`, empty in `ListJobs` |
| `S3Key` | Storage key of the main file. Filled by `ListJobs` only, empty after `GetJob` and `WaitForJob` |
| `SubtitleURL` | Delivery URL of the subtitles |
| `ThumbnailURL` | Delivery URL of the thumbnail |
| `ClipFiles` | One entry per clip, in request order |
| `ContentNotice` | Set on a full-video job whose file starts later than the video, because the first part of a live replay could not be retrieved |
| `ReencodingNotice` | Set when the file was delivered without the conversion asked for |
| `FileSize` | Size of the delivered file, in bytes |
| `Error` | Human-readable reason; the text can change |
| `ErrorType` | `error` or `warning` |
| `FailureKind` | Stable reason code, for example `private` or `geo_blocked` |
| `Failure` | Details of the typed failure |
| `Title` | Title of the source |
| `BatchID` | Parent batch, if any |
| `RequestedQuality` | Quality requested |
| `ActualQuality` | Quality delivered |
| `CreatedAt` | Creation time (Unix milliseconds) |
| `FinishedAt` | End time (Unix milliseconds) |
| `WebhookStatus` | State of the notification delivery |

`Job` also carries timing measurements and the options sent at creation. `Raw` holds the original JSON. `Created()` and `Finished()` convert the timestamps to `time.Time`. The constants `FailureGeoBlocked`, `FailurePrivate`, `FailureAgeRestricted` and others name the documented failure kinds.

## Waiting for completion

`WaitForJob` polls until `job.Status.IsFinal()` is true. A failed job is not a Go error: check `Status`.

| Status | Final | Meaning |
|---|---|---|
| `Pending` | no | Queued |
| `Processing` | no | In progress |
| `Completed` | yes | The file was delivered |
| `Failed` | yes | Technical failure, destination refusal or account refusal |
| `Warning` | yes | The content cannot be delivered (private, geo-blocked, and so on) |
| `Skipped` | yes | The job was skipped |
| `Cancelled` | yes | Cancelled through the API |
| `CancelledByAdmin` | yes | Cancelled by Tornado |

Constants: `StatusPending`, `StatusProcessing`, `StatusCompleted`, `StatusFailed`, `StatusWarning`, `StatusSkipped`, `StatusCancelled`, `StatusCancelledByAdmin`.

| `WaitOptions` field | Default |
|---|---|
| `PollInterval` | 3 seconds (`DefaultPollInterval`), for jobs and batches |
| `Timeout` | none |

Without `Timeout`, only the context limits the wait. A negative value expires at once. When `Timeout` is reached, the error matches `ErrWaitTimeout` with `errors.Is`, and the last state read, if any, is returned with it (it can be `nil`).

## Bulk requests and batches

A bulk request and a batch are different things:

- A **bulk request** submits 1 to 100 URLs that share the same options. Its `batch_id` groups the jobs, but it cannot be read with `GET /batch/{id}`: follow each returned job ID. The API can accept only part of the list: compare the returned total with the number of URLs you sent. `RejectedJobs` then gives the positions, from 0, of the items to submit again. It is empty when every item was accepted.
- A **batch** is created by the API when the URL of a job is a playlist, a channel or a Spotify show. It has its own status and counters. A video link that also names a playlist (`watch?v=…&list=PL…`) counts as a playlist: every video is downloaded, and each one is billed.

| Batch status | Meaning |
|---|---|
| `paused` | Created with the paused option, not started |
| `processing` | Children are running |
| `completed` | Every child succeeded |
| `finished` | Every child is done, some failed or were skipped |

`CreateBulkJobs` checks locally that there are 1 to 100 jobs (`MaxBulkJobs`). Each item is a `BulkJob{URL, Filename}`.

`Batch.IsDone()` is true when the status is `completed` or `finished`, or when completed, failed and skipped episodes reach the total. `RenameBatchJobs` works on a paused batch only.

## Errors

An HTTP error is an `*APIError`:

| Field | Content |
|---|---|
| `StatusCode` | HTTP status |
| `Method`, `Path` | Failed request |
| `Code` | `error` field of the API: a stable code or a sentence, depending on the check |
| `Message` | Explanation |
| `RetryAfter` | Delay requested by the API |
| `Body` | Response body |

Helpers: `IsNotFound(err)`, `IsUnauthorized(err)`, `IsForbidden(err)`, `IsRateLimited(err)`. The `ErrCode...` constants name the stable codes, for example `ErrCodeBudgetPaused` and `ErrCodeRateLimitExceeded`.

Other errors (network, context, decoding, invalid argument) are ordinary wrapped errors: use `errors.Is` and `errors.As`.

Branch on the status and on the failure kind, not on the text of the error.

## Retries and timeouts

| Situation | Reads and repeatable calls | `CreateJob`, `CreateBulkJobs`, `RetryJob` |
|---|---|---|
| 429 | retried | retried |
| 5xx | retried | not retried |
| Network error or timeout | retried | not retried |

The wait doubles at each attempt, with random jitter, up to the maximum. A `Retry-After` delay is respected; when it is longer than the maximum, the error is returned at once. The client also returns at once when the context would expire during the wait.

When the API accepted a creation but the answer was cut or could not be read, nothing is sent again. The error says that the job was created and its ID lost: find it with `ListJobs`.

When the answer to `CancelJob` or `DeleteJobFile` is lost, the next attempt can get a 400 because the first one worked. `CancelJob` then reads the job once and succeeds if it is `Cancelled`. `DeleteJobFile` returns the first failure, not the misleading 400.

Redirects are followed, up to 9, only within the same origin (scheme, host and port), or from HTTP to HTTPS on the same host. Any other redirect, and one that would change the method of the request, is returned as an `*APIError` with its 3xx status. Nothing is sent to its target. A custom `http.Client` keeps its own `CheckRedirect` rule for the redirects that are allowed.

A response body is limited to 64 MiB.

**Before you submit again after an error:** an error without a response does not prove that nothing was created. The API can keep creating jobs, for example for a long channel, after the client gave up. Look at `ListJobs` first, because a second submission is downloaded and billed too. The jobs of a batch carry its batch ID.

**Large playlists, channels and shows** can take minutes to list, and the API answers only once the list is complete. Use a client created with `WithTimeout(2*time.Minute)` for that call. Beyond about 2 minutes, a gateway can answer 5xx while the batch is still being created.

The end of a wait does not stop the job: it continues on the server. [Cancelling a job](https://docs.tornadoapi.io/api-reference/jobs/cancel) while it downloads is billed for the data already downloaded.

## Webhooks

Tornado has two families of notifications. Endpoints created for an organization in the dashboard use one of two modes, chosen there: a shared key in the `X-Tornado-Webhook-Key` header, or an HMAC signature in `X-Tornado-Signature`. In signature mode the shared key is not sent, so check the mode of your endpoint first. Notifications sent to the `webhook_url` of a job can carry an `X-Tornado-Signature` header of the form `t=<unix-seconds>,v1=<hex-hmac>` when signing is enabled for your key.

| Family | Event | Sent when |
|---|---|---|
| Job (`type`) | `job_processing` | The job started |
| Job | `job_completed` | The file was delivered |
| Job | `job_failed` | The job ended as `Failed` |
| Job | `job_warning` | The job ended as `Warning` |
| Job | `job_skipped` | The job ended as `Skipped` |
| Job | `progress` | The stage changed, only with the progress option |
| Job | `batch_completed` | Every child of a batch is done |
| Organization (`event`) | `job.completed` | A job completed |
| Organization | `job.failed` | A job failed or ended with a warning |

| Function or type | Role |
|---|---|
| `VerifyWebhookKey(received, expected)` | Compares the shared key in constant time; returns an error when it differs |
| `VerifyWebhookKeyRequest(r, expected)` | Same check, from an `*http.Request` |
| `ParseSignature(header)` | Parses the signature header |
| `SignatureVerifier` | Computes and compares the HMAC |
| `ParseWebhookEvent(body)` | Decodes a job event (`*WebhookEvent`) |
| `ParseOrgWebhookEvent(body)` | Decodes an organization event (`*OrgWebhookEvent`) |

`SignatureVerifier` needs `Secret`, `Hash` (a hash constructor) and `SignedPayload` (a function that builds the signed bytes from the timestamp and the body). Take the last two from the signing contract of your key. `Tolerance` defaults to 5 minutes. `Verify(header, body)` checks values you already have; `VerifyRequest(r)` reads and returns the body. A refused webhook gives an error that matches `ErrWebhookUnverified`.

Deliveries can be repeated. Deduplicate job events by event type and job ID (batch ID for `batch_completed`), and organization events by `delivery_id`. Answer with a 2xx status quickly and do long work in the background.

## Examples

Create a job and wait for it:

```go
ctx := context.Background()

created, err := client.CreateJob(ctx, &tornado.CreateJobRequest{
	URL:           "https://www.youtube.com/watch?v=VIDEO_ID",
	Format:        "mp4",
	MaxResolution: "1080",
})
if err != nil {
	return err
}
if created.IsBatch() {
	fmt.Println("batch", created.BatchID, created.JobIDs())
	return nil
}

job, err := client.WaitForJob(ctx, created.JobID, &tornado.WaitOptions{Timeout: 15 * time.Minute})
if errors.Is(err, tornado.ErrWaitTimeout) {
	fmt.Println("still running:", created.JobID)
	return nil
}
if err != nil {
	return err
}
if job.Status == tornado.StatusCompleted {
	fmt.Println(job.S3URL)
} else {
	fmt.Println(job.Status, job.FailureKind, job.Error)
}
```

Submit several URLs:

```go
jobs := []tornado.BulkJob{
	{URL: "https://www.youtube.com/watch?v=VIDEO_ID"},
	{URL: "https://www.youtube.com/watch?v=VIDEO_ID_2", Filename: "second"},
}
bulk, err := client.CreateBulkJobs(ctx, &tornado.BulkRequest{Jobs: jobs, Folder: "my-folder"})
if err != nil {
	return err
}
fmt.Println(bulk.JobIDs)
for _, position := range bulk.RejectedJobs {
	fmt.Println("submit again:", jobs[position].URL)
}
```

Verify an organization webhook (endpoint in shared key mode):

```go
func handle(w http.ResponseWriter, r *http.Request) {
	if err := tornado.VerifyWebhookKeyRequest(r, os.Getenv("TORNADO_WEBHOOK_KEY")); err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	event, err := tornado.ParseOrgWebhookEvent(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	fmt.Println(event.JobID())
	w.WriteHeader(http.StatusOK)
}
```

## Development and tests

```bash
gofmt -l .
go vet ./...
go test -race ./...
```

Tests use a local `httptest.Server` and never call the real API. `example_test.go` holds the compiled examples. `models_test.go` compares the types with the fields of the API documentation (`testdata/documented_fields.json`). GitHub Actions runs these checks on Go 1.22 and on the latest version.

| File | Content |
|---|---|
| `client.go` | `Client`, options, transport, retries |
| `jobs.go` | Job methods and `WaitForJob` |
| `batch.go` | Bulk and batch methods |
| `metadata.go` | Metadata, Shorts, Spotify shows, usage |
| `models.go` | Requests, responses, statuses |
| `errors.go` | `APIError`, codes, helpers |
| `webhook.go` | Verification and event types |

## Publishing

A Go module is published by its Git tag, such as `v0.1.1`. Change the constant `Version` in `client.go`, run the checks, then create the new tag. An existing tag must not be moved, because Go module proxies keep the first content they see. The repository contains no release automation.

# Tornado API Go SDK

Every method, option and default: [REFERENCE.md](https://github.com/Velys-Software/tornado-go-sdk/blob/main/REFERENCE.md).

[![License: MIT](https://img.shields.io/badge/license-MIT-green)](LICENSE)

The official Go client for the [Tornado API](https://tornadoapi.io). Send a YouTube or Spotify URL; the video or audio file is delivered to your own cloud storage.

- Product page: [YouTube downloader API](https://tornadoapi.io/youtube-downloader-api)
- API documentation: [docs.tornadoapi.io](https://docs.tornadoapi.io)

The SDK uses only the Go standard library. Every method takes a `context.Context`.

## Installation

Requires Go 1.22 or later. The module is fetched straight from this GitHub repository:

```bash
go get github.com/Velys-Software/tornado-go-sdk@v0.1.1
```

```go
import tornado "github.com/Velys-Software/tornado-go-sdk"
```

## Quick start

```go
client, err := tornado.NewClient(os.Getenv("TORNADO_API_KEY"))
if err != nil {
	log.Fatal(err)
}
created, err := client.CreateJob(context.Background(), &tornado.CreateJobRequest{
	URL: "https://www.youtube.com/watch?v=VIDEO_ID",
})
if err != nil {
	log.Fatal(err)
}
fmt.Println("job created:", created.JobID)
```

Get an API key from the [dashboard](https://dash.tornadoapi.io). The key is sent in the `x-api-key` header.

## Waiting for a job

`WaitForJob` polls `GET /jobs/{id}` until the status is final. A final status other than `Completed` is not a Go error: read `Status`, `FailureKind` and `Error`.

```go
ctx := context.Background()
job, err := client.WaitForJob(ctx, created.JobID, &tornado.WaitOptions{
	PollInterval: 3 * time.Second,  // default
	Timeout:      30 * time.Minute, // zero: no limit other than ctx
})
if errors.Is(err, tornado.ErrWaitTimeout) {
	// The job keeps running on the server. Poll it again later;
	// resubmitting would download (and bill) the same data again.
	log.Printf("job %s is not finished yet", created.JobID)
	return
}
if err != nil {
	log.Fatal(err)
}

switch job.Status {
case tornado.StatusCompleted:
	fmt.Println("download URL:", job.S3URL) // signed URL, expires; keep its query string
case tornado.StatusWarning:
	if job.FailureKind == tornado.FailureAgeRestricted {
		// Record the outcome: the video is restricted to signed-in adult viewers.
	}
	fmt.Println("content refused:", job.FailureKind, job.Error)
case tornado.StatusFailed:
	fmt.Println("failed:", job.FailureKind, job.Error) // RetryJob can run it again
default: // Skipped, Cancelled, CancelledByAdmin
	fmt.Println(job.Status, job.Error)
}
```

## Creating jobs

`CreateJobRequest` mirrors the body of `POST /jobs`. Only `URL` is required; empty fields are omitted so the API applies its defaults.

```go
created, err := client.CreateJob(ctx, &tornado.CreateJobRequest{
	URL:           "https://www.youtube.com/watch?v=VIDEO_ID",
	Format:        "mp4",
	MaxResolution: "1080",
	Folder:        "webinars",
	WebhookURL:    "https://example.com/webhooks/tornado",
	Clips: []tornado.ClipRange{
		{ClipStart: "00:00:10", ClipEnd: "00:00:40"},
		{ClipStart: "120", ClipEnd: "150"},
	},
})
```

- `VideoQuality` is a `*int` because 0 is a valid CRF: `VideoQuality: tornado.Int(20)`.
- `Storage` sends inline credentials for one job (`ProviderS3`, `ProviderBlob`, `ProviderGCS`, `ProviderOSS`); `StorageProvider` selects one of your saved destinations instead.
- Credentials and cookies use the `tornado.Secret` type: they are sent unchanged but `fmt` prints them as `[REDACTED]`.

**Playlists, channels and shows.** If the URL is a YouTube playlist (`list=PL…`, `UU…`, `OL…`), a YouTube channel or a Spotify show, the API creates a batch with one job per item. Check `created.IsBatch()`, then follow the batch with `GetBatch` / `WaitForBatch` or each job of `created.JobIDs()`. A `list=RD…` radio URL is treated as a single video, but stripping `list=` from URLs you only meant as single videos avoids surprises.

Listing a large playlist, channel or show can take minutes. Give the call more time with a client created with `tornado.WithTimeout(2*time.Minute)`. Beyond about 2 minutes, a gateway can answer 5xx while the batch is still created: after a timeout or a 5xx, look for its jobs with `ListJobs` before you send the URL again, or you may pay for two batches.

```go
show, err := client.CreateJob(ctx, &tornado.CreateJobRequest{
	URL:    "https://open.spotify.com/show/7iQXmUT7XGuZSzAMjoNWlX",
	Paused: true, // rename episodes before starting
})
_, err = client.RenameBatchJobs(ctx, show.BatchID, []tornado.BatchRename{
	{JobID: show.Episodes[0].JobID, Filename: "01 - Introduction"},
})
_, err = client.StartBatch(ctx, show.BatchID)
batch, err := client.WaitForBatch(ctx, show.BatchID, &tornado.WaitOptions{PollInterval: 10 * time.Second})
fmt.Println(batch.Status, batch.CompletedEpisodes, batch.FailedEpisodes, batch.SkippedEpisodes)
```

**Bulk.** Up to 100 URLs sharing the same options in one request (direct API keys only). The returned `BatchID` only groups the jobs; follow each ID with `GetJob`. The API can accept only part of the list, without an error: `RejectedJobs` holds the positions of the items it could not queue, to submit again.

```go
bulk := &tornado.BulkRequest{
	Jobs: []tornado.BulkJob{
		{URL: "https://www.youtube.com/watch?v=VIDEO_ID", Filename: "first"},
		{URL: "https://www.youtube.com/watch?v=VIDEO_ID_2"},
	},
	Folder: "my-downloads",
	Format: "mp4",
}
resp, err := client.CreateBulkJobs(ctx, bulk)
if err != nil {
	log.Fatal(err)
}
fmt.Println(resp.TotalJobs, "jobs:", resp.JobIDs)

if len(resp.RejectedJobs) > 0 {
	again := *bulk
	again.Jobs = nil
	for _, i := range resp.RejectedJobs {
		fmt.Println("rejected:", bulk.Jobs[i].URL)
		again.Jobs = append(again.Jobs, bulk.Jobs[i])
	}
	resp, err = client.CreateBulkJobs(ctx, &again) // can reject items too
}
```

## Other calls

| Method | Endpoint |
|--------|----------|
| `GetJob(ctx, id)` | `GET /jobs/{id}` |
| `ListJobs(ctx, &ListJobsParams{Limit, Offset, Status})` | `GET /jobs` |
| `CancelJob(ctx, id)` | `DELETE /jobs/{id}` |
| `RetryJob(ctx, id)` | `POST /jobs/{id}/retry` |
| `DeleteJobFile(ctx, id, storage)` | `DELETE /jobs/{id}/file` |
| `GetBatch`, `RenameBatchJobs`, `StartBatch`, `WaitForBatch` | `/batch/{id}` |
| `GetMetadata(ctx, url)` | `POST /metadata` |
| `IsShort(ctx, url)` | `POST /is-short` |
| `SpotifyShowHasVideo(ctx, showID)` | `GET /spotify/show/{id}/hasVideo` |
| `GetUsage(ctx)` | `GET /usage` |

Two notices describe a job that succeeded with a difference. `ReencodingNotice` (creation responses, job and webhook): the requested conversion is not applied. `ContentNotice` (job and `job_completed` webhook): the file does not start at the beginning of the video.

`Job.Raw` keeps the JSON received, for fields the SDK does not model yet.

## Webhooks

**Organization endpoints** created in the dashboard with *Simple key* verification send the key in `X-Tornado-Webhook-Key`. Compare it with the key saved at creation; the comparison runs in constant time.

```go
expected := os.Getenv("TORNADO_WEBHOOK_KEY")

http.HandleFunc("/webhooks/tornado", func(w http.ResponseWriter, r *http.Request) {
	if err := tornado.VerifyWebhookKeyRequest(r, expected); err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	event, err := tornado.ParseOrgWebhookEvent(body)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	// Deduplicate on event.DeliveryID, then queue the work and answer quickly.
	log.Printf("%s: job %s", event.Event, event.JobID())
	w.WriteHeader(http.StatusOK)
})
```

**Per-job webhooks** (`webhook_url`) are decoded with `ParseWebhookEvent`. `Type` is one of `EventJobProcessing`, `EventJobCompleted`, `EventJobFailed`, `EventJobWarning`, `EventJobSkipped`, `EventBatchCompleted` or `EventProgress`. Deduplicate on type and job ID (or batch ID).

**Signed webhooks** carry `X-Tornado-Signature: t=<unix-seconds>,v1=<hex-hmac>`. `SignatureVerifier` parses the header, rejects timestamps outside a replay window (5 minutes by default) and compares each `v1` value in constant time against an HMAC of the raw body. The public documentation does not state the hash function or the exact bytes signed, so the SDK does not guess them: set `Hash` and `SignedPayload` from the signing contract of your webhook family.

```go
verifier := &tornado.SignatureVerifier{
	Secret:        tornado.Secret(os.Getenv("TORNADO_SIGNING_SECRET")),
	Hash:          hashFromYourContract,          // for example sha256.New
	SignedPayload: signedPayloadFromYourContract, // func(timestamp string, body []byte) []byte
}
body, err := verifier.VerifyRequest(r) // reads the raw body
if err != nil {
	http.Error(w, "unauthorized", http.StatusUnauthorized)
	return
}
event, err := tornado.ParseWebhookEvent(body)
```

## Errors

A non-2xx response is returned as `*tornado.APIError`:

```go
var apiErr *tornado.APIError
if errors.As(err, &apiErr) {
	fmt.Println(apiErr.StatusCode, apiErr.Code, apiErr.Message, apiErr.RetryAfter)
}
```

`Code` is the API's `error` field: a stable code such as `tornado.ErrCodeBudgetPaused` or `tornado.ErrCodeRateLimitExceeded`, or a sentence. Some rejections have no JSON body (401 without key, 413/415/422 plain text); `Code` is then empty and `Message` holds the text. `Body` keeps the raw response for extra fields such as `billing_url`. Helpers: `IsNotFound`, `IsUnauthorized`, `IsForbidden`, `IsRateLimited`.

## Retries and timeouts

- Requests answered with **429** or **5xx** are retried up to 3 times with a growing, jittered delay (250 to 500 ms before the first retry, doubling each time, capped at 60 s). A `Retry-After` header, or a `retry_after` field in the JSON body, replaces the computed delay. When the advice is longer than the cap, or than the time left in the context, the error is returned at once with `RetryAfter` set.
- **Job creation** (`CreateJob`, `CreateBulkJobs`, `RetryJob`) is retried on 429 only. The API documents that a 5xx on admission can follow a write whose acknowledgement was lost, so a blind retry could create a duplicate job. On a 5xx, check `ListJobs` before submitting again. When the API confirmed the creation (2xx) but its answer was cut, the error says that the job was created and its ID lost.
- Network errors are retried for every call except job creation.
- When the answer to a `CancelJob` or `DeleteJobFile` is lost, the second attempt can get a 400 because the first one worked. `CancelJob` then reads the job and reports success if it is `Cancelled`; `DeleteJobFile` returns the first failure instead of the 400.
- Each HTTP attempt is limited to 60 s; the context bounds the whole call.

```go
client, err := tornado.NewClient(apiKey,
	tornado.WithTimeout(2*time.Minute),
	tornado.WithMaxRetries(5),
	tornado.WithRetryBackoff(time.Second, 30*time.Second),
	tornado.WithHTTPClient(&http.Client{Transport: myTransport}),
)
```

## Security

- The API key is never part of an error message; printing a `Client` with `fmt` shows `[REDACTED]`.
- A redirect is followed only within the origin of the base URL (scheme, host and port), or from HTTP to HTTPS on the same host. Any other redirect, and one that would turn a `POST`, `PATCH` or `DELETE` into a `GET`, is returned as an `APIError` with its 3xx status: nothing is sent to its target.
- Every request carries `User-Agent: tornado-sdk-go/0.1.1`.

## Development

```bash
gofmt -l .
go vet ./...
go test -race ./...
```

Tests run against a local `httptest.Server`; they never call the real API.

## Links

- [Tornado API](https://tornadoapi.io)
- [YouTube downloader API](https://tornadoapi.io/youtube-downloader-api)
- [Documentation](https://docs.tornadoapi.io)
- [Source code](https://github.com/Velys-Software/tornado-go-sdk)

## Content and rights

Only submit content you own, have licensed, or are otherwise authorized to use. A public URL does not grant the right to copy or reuse its content. Use of the API is subject to the [Terms of Service](https://tornadoapi.io/terms) and the [Acceptable Use Policy](https://tornadoapi.io/acceptable-use). Rights holders can report content at [tornadoapi.io/notice-and-takedown](https://tornadoapi.io/notice-and-takedown).

## License

MIT. See [LICENSE](LICENSE).

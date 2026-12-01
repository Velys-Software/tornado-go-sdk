// Package tornado is the official Go client for the Tornado API
// (https://tornadoapi.io), a B2B API that takes a YouTube or Spotify URL and
// delivers the video or audio file to your own cloud storage.
//
// The client covers job creation and polling, bulk submission, playlist and
// show batches, listing, cancellation, retries, metadata lookups, usage, and
// webhook verification. It uses only the Go standard library.
//
// # Getting started
//
//	client, err := tornado.NewClient(os.Getenv("TORNADO_API_KEY"))
//	if err != nil {
//		log.Fatal(err)
//	}
//	created, err := client.CreateJob(ctx, &tornado.CreateJobRequest{
//		URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
//	})
//	if err != nil {
//		log.Fatal(err)
//	}
//	job, err := client.WaitForJob(ctx, created.JobID, &tornado.WaitOptions{Timeout: 30 * time.Minute})
//
// Every method takes a [context.Context]; cancelling it stops the request,
// any pending retry wait, and any polling loop.
//
// # Errors and retries
//
// A non-2xx response is returned as an [*APIError] carrying the HTTP status,
// the API's "error" field, its "message" field and any Retry-After advice.
// Requests answered with 429 or 5xx are retried with a growing delay that
// honours Retry-After. Requests that create jobs (CreateJob, CreateBulkJobs,
// RetryJob) are retried on 429 only, because the API documents that a 5xx can
// follow a successful write; see the README for details.
//
// The API key is sent in the x-api-key header. It is never included in an
// error message, and printing a [Client] with the fmt package shows a
// redacted value.
//
// Documentation: https://docs.tornadoapi.io
package tornado

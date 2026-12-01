package tornado_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	tornado "github.com/Velys-Software/tornado-go-sdk"
)

// Submit one video and wait for the file to be delivered.
func Example() {
	client, err := tornado.NewClient(os.Getenv("TORNADO_API_KEY"))
	if err != nil {
		log.Fatal(err)
	}
	ctx := context.Background()

	created, err := client.CreateJob(ctx, &tornado.CreateJobRequest{
		URL:           "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		MaxResolution: "1080",
	})
	if err != nil {
		log.Fatal(err)
	}

	job, err := client.WaitForJob(ctx, created.JobID, &tornado.WaitOptions{Timeout: 30 * time.Minute})
	if err != nil {
		log.Fatal(err)
	}
	if job.Status == tornado.StatusCompleted {
		fmt.Println("download URL:", job.S3URL)
	} else {
		fmt.Println("job ended with", job.Status, job.FailureKind, job.Error)
	}
}

func ExampleClient_CreateBulkJobs() {
	client, err := tornado.NewClient(os.Getenv("TORNADO_API_KEY"))
	if err != nil {
		log.Fatal(err)
	}
	resp, err := client.CreateBulkJobs(context.Background(), &tornado.BulkRequest{
		Jobs: []tornado.BulkJob{
			{URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", Filename: "first"},
			{URL: "https://www.youtube.com/watch?v=9bZkp7q19f0"},
		},
		Folder: "my-downloads",
		Format: "mp4",
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(resp.TotalJobs, "jobs:", resp.JobIDs)
}

func ExampleAPIError() {
	client, err := tornado.NewClient(os.Getenv("TORNADO_API_KEY"))
	if err != nil {
		log.Fatal(err)
	}
	_, err = client.CreateJob(context.Background(), &tornado.CreateJobRequest{URL: "https://youtu.be/dQw4w9WgXcQ"})
	var apiErr *tornado.APIError
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.StatusCode == http.StatusForbidden && apiErr.Code == tornado.ErrCodeBudgetPaused:
			fmt.Println("monthly budget reached:", apiErr.Message)
		case apiErr.StatusCode == http.StatusTooManyRequests:
			fmt.Println("retry after", apiErr.RetryAfter)
		default:
			fmt.Println(apiErr)
		}
	}
}

// Receive organization webhooks verified with a Simple key.
func ExampleVerifyWebhookKeyRequest() {
	expected := os.Getenv("TORNADO_WEBHOOK_KEY")

	http.HandleFunc("/webhooks/tornado", func(w http.ResponseWriter, r *http.Request) {
		if err := tornado.VerifyWebhookKeyRequest(r, expected); err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "bad payload", http.StatusBadRequest)
			return
		}
		event, err := tornado.ParseOrgWebhookEvent(body)
		if err != nil {
			http.Error(w, "bad payload", http.StatusBadRequest)
			return
		}
		// Deduplicate on event.DeliveryID before acting.
		log.Printf("%s for job %s", event.Event, event.JobID())
		w.WriteHeader(http.StatusOK)
	})
}

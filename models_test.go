package tornado

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

// jsonFields returns the JSON names read by the given struct types.
func jsonFields(types ...any) map[string]bool {
	names := map[string]bool{}
	for _, v := range types {
		st := reflect.TypeOf(v)
		for i := 0; i < st.NumField(); i++ {
			name, _, _ := strings.Cut(st.Field(i).Tag.Get("json"), ",")
			names[name] = true
		}
	}
	return names
}

func TestEveryDocumentedFieldIsRead(t *testing.T) {
	data, err := os.ReadFile("testdata/documented_fields.json")
	if err != nil {
		t.Fatal(err)
	}
	var groups map[string]json.RawMessage
	if err := json.Unmarshal(data, &groups); err != nil {
		t.Fatal(err)
	}
	delete(groups, "source")
	read := map[string]map[string]bool{
		"job":      jsonFields(Job{}),
		"job_list": jsonFields(JobList{}, Job{}),
		"create":   jsonFields(CreateJobResponse{}),
		"bulk":     jsonFields(BulkResponse{}),
		"retry":    jsonFields(RetryJobResponse{}),
		"batch":    jsonFields(Batch{}),
		"cancel":   jsonFields(CancelJobResponse{}),
	}
	for group, raw := range groups {
		var documented []string
		if err := json.Unmarshal(raw, &documented); err != nil {
			t.Fatal(err)
		}
		if read[group] == nil {
			t.Errorf("no type is compared with the documented group %q", group)
		}
		for _, name := range documented {
			if !read[group][name] {
				t.Errorf("%s: the documented field %q is dropped", group, name)
			}
		}
	}
}

func TestNoticesAreReadable(t *testing.T) {
	const fields = `"reencoding_notice": "source codecs delivered",
		"channel": "My Channel",
		"webhook_attempts": 3,
		"webhook_last_error": "HTTP 500",
		"content_notice": {
			"code": "beginning_unavailable",
			"message": "The file contains the end of the replay only.",
			"estimated_start_seconds": 33037.998,
			"first_served_segment": 16519,
			"delivered_seconds": 9862.002,
			"source_duration_seconds": 42900
		}`
	want := ContentNotice{
		Code:                  "beginning_unavailable",
		Message:               "The file contains the end of the replay only.",
		EstimatedStartSeconds: 33037.998,
		FirstServedSegment:    16519,
		DeliveredSeconds:      9862.002,
		SourceDurationSeconds: 42900,
	}

	_, c := newFakeAPI(t, jsonHandler(200, `{"id":"j1","status":"Completed",`+fields+`}`))
	job, err := c.GetJob(ctxT(t), "j1")
	if err != nil {
		t.Fatal(err)
	}
	if job.ContentNotice == nil || *job.ContentNotice != want || job.WebhookAttempts != 3 || job.WebhookLastError != "HTTP 500" {
		t.Errorf("job: %+v (notice %+v)", job, job.ContentNotice)
	}
	event, err := ParseWebhookEvent([]byte(`{"type":"job_completed","job_id":"j1",` + fields + `}`))
	if err != nil {
		t.Fatal(err)
	}
	if event.ContentNotice == nil || *event.ContentNotice != want || event.Channel != "My Channel" {
		t.Errorf("webhook: %+v (notice %+v)", event, event.ContentNotice)
	}

	_, c = newFakeAPI(t, jsonHandler(201, `{"job_id":"j2",`+fields+`}`))
	created, err1 := c.CreateJob(ctxT(t), &CreateJobRequest{URL: "https://youtu.be/x"})
	bulk, err2 := c.CreateBulkJobs(ctxT(t), &BulkRequest{Jobs: []BulkJob{{URL: "https://youtu.be/x"}}})
	retried, err3 := c.RetryJob(ctxT(t), "j1")
	if err := errors.Join(err1, err2, err3); err != nil {
		t.Fatal(err)
	}
	for name, notice := range map[string]string{
		"CreateJob": created.ReencodingNotice, "CreateBulkJobs": bulk.ReencodingNotice, "RetryJob": retried.ReencodingNotice,
	} {
		if notice != "source codecs delivered" {
			t.Errorf("%s: reencoding notice %q", name, notice)
		}
	}
}

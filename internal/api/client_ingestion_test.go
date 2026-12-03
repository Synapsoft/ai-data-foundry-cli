package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

const ingestionSourceBody = `{"id":7,"type":"S3","name":"백업","rootConfig":{"bucket":"b"},"scheduleInterval":"1D","scheduleEnabled":true,"targetFolderId":null,"resolvedTargetFolderId":12,"lastRunAt":null,"nextRunAt":"2026-11-21T00:00:00.000Z","status":"ACTIVE","lastErrorCode":null,"lastErrorAt":null,"createdAt":"2026-11-20T00:00:00.000Z"}`

func TestCreateIngestionSourceSendsDTOFields(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusCreated, ingestionSourceBody)
	folder := int64(3)
	src, err := c.CreateIngestionSource(context.Background(), "P1", IngestionSourceCreate{
		Type: "S3", Name: "백업", Credentials: json.RawMessage(`{"accessKeyId":"a","secretAccessKey":"s"}`),
		RootConfig: json.RawMessage(`{"bucket":"b"}`), TargetFolderID: &folder,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPost || got.path != "/api/v1/projects/P1/ingestion/sources" {
		t.Errorf("request: %s %s", got.method, got.path)
	}
	if got.body != `{"type":"S3","name":"백업","credentials":{"accessKeyId":"a","secretAccessKey":"s"},"rootConfig":{"bucket":"b"},"targetFolderId":3}` {
		t.Errorf("body: %s", got.body)
	}
	if src.ID != 7 || *src.ResolvedTargetFolderID != 12 || len(src.Raw) == 0 {
		t.Errorf("response: %+v", src)
	}
	_, _ = c.CreateIngestionSource(context.Background(), "P1", IngestionSourceCreate{Type: "WEB_SCRAPING", Name: "n", Credentials: json.RawMessage(`{}`)})
	if got.body != `{"type":"WEB_SCRAPING","name":"n","credentials":{}}` {
		t.Errorf("empty values must be omitted: %s", got.body)
	}
}

func TestUpdateIngestionSourceBody(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, ingestionSourceBody)
	if _, err := c.UpdateIngestionSource(context.Background(), "P1", 7, IngestionSourceUpdate{Name: "새 이름"}); err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPatch || got.path != "/api/v1/projects/P1/ingestion/sources/7" || got.body != `{"name":"새 이름"}` {
		t.Errorf("name only: %s %s %s", got.method, got.path, got.body)
	}
	_, _ = c.UpdateIngestionSource(context.Background(), "P1", 7, IngestionSourceUpdate{ClearTargetFolder: true, RootConfig: json.RawMessage(`{"bucket":"c"}`)})
	if got.body != `{"rootConfig":{"bucket":"c"},"targetFolderId":null}` {
		t.Errorf("folder clear: %s", got.body)
	}
}

func TestIngestionScheduleAndRuns(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, ingestionSourceBody)
	folder := int64(4)
	if _, err := c.UpdateIngestionSchedule(context.Background(), "P1", 7, "6H", true, &folder); err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPatch || got.path != "/api/v1/projects/P1/ingestion/sources/7/schedule" || got.body != `{"enabled":true,"interval":"6H","targetFolderId":4}` {
		t.Errorf("schedule: %s %s %s", got.method, got.path, got.body)
	}
	_, _ = c.UpdateIngestionSchedule(context.Background(), "P1", 7, "", false, nil)
	if got.body != `{"enabled":false,"interval":null}` {
		t.Errorf("off: %s", got.body)
	}

	c = jsonServer(t, &got, http.StatusCreated, `{"jobId":9,"uuid":"u","status":"PENDING","alreadyRunning":true}`)
	res, err := c.RunIngestionNow(context.Background(), "P1", 7)
	if err != nil || got.method != http.MethodPost || got.path != "/api/v1/projects/P1/ingestion/sources/7/run-now" || got.body != "" || res.JobID != 9 || !res.AlreadyRunning {
		t.Errorf("run-now: %s %s %q %+v %v", got.method, got.path, got.body, res, err)
	}
	size := 12.0
	res, err = c.CreateIngestionJob(context.Background(), "P1", 7, []IngestionItem{{ID: "a", Name: "a.pdf", MimeType: "application/pdf", Size: &size}, {ID: "b", Name: "b"}}, nil)
	if err != nil || got.path != "/api/v1/projects/P1/ingestion/jobs" ||
		got.body != `{"sourceId":7,"selectedItems":[{"id":"a","name":"a.pdf","mimeType":"application/pdf","size":12},{"id":"b","name":"b"}]}` || res.JobID != 9 {
		t.Errorf("jobs: %s %s %+v %v", got.path, got.body, res, err)
	}
}

func TestIngestionReads(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `[`+ingestionSourceBody+`]`)
	list, err := c.ListIngestionSources(context.Background(), "P1")
	if err != nil || got.path != "/api/v1/projects/P1/ingestion/sources" || len(list.Items) != 1 || *list.Items[0].ScheduleInterval != "1D" {
		t.Errorf("sources: %s %+v %v", got.path, list, err)
	}

	c = jsonServer(t, &got, 0, `{"items":[{"id":"f1","name":"docs","isFolder":true},{"id":"x","name":"a.pdf","mimeType":"application/pdf","size":1.5e3}],"nextCursor":"n2","breadcrumbs":[]}`)
	b, err := c.BrowseIngestionSource(context.Background(), "P1", 7, "root/a b", "c1")
	if err != nil || got.path != "/api/v1/projects/P1/ingestion/sources/7/browse" || got.query != "cursor=c1&parentId=root%2Fa+b" || len(b.Items) != 2 || !b.Items[0].IsFolder || *b.Items[1].Size != 1500 || *b.NextCursor != "n2" {
		t.Errorf("browse: %s?%s %+v %v", got.path, got.query, b, err)
	}

	job := `{"id":9,"uuid":"u","sourceId":7,"sourceName":null,"status":"COMPLETED","runMode":"MANUAL","totalCount":2,"successCount":1,"failCount":0,"skippedCount":1,"createdAt":"t","startedAt":null,"completedAt":"t2"}`
	c = jsonServer(t, &got, 0, `[`+job+`]`)
	jobs, err := c.ListIngestionJobs(context.Background(), "P1", 7, 20, 40)
	if err != nil || got.path != "/api/v1/projects/P1/ingestion/jobs" || got.query != "limit=20&offset=40&sourceId=7" || jobs.Items[0].SkippedCount != 1 {
		t.Errorf("jobs: %s?%s %+v %v", got.path, got.query, jobs, err)
	}
	_, _ = c.ListIngestionJobs(context.Background(), "P1", 0, 0, 0)
	if got.query != "" {
		t.Errorf("0 must not be sent: %q", got.query)
	}
	c = jsonServer(t, &got, 0, job)
	j, err := c.GetIngestionJob(context.Background(), "P1", 9)
	if err != nil || got.path != "/api/v1/projects/P1/ingestion/jobs/9" || j.ID != 9 || len(j.Raw) == 0 {
		t.Errorf("job: %s %+v %v", got.path, j, err)
	}
	c = jsonServer(t, &got, 0, `[{"id":1,"sourceItemId":"x","sourceName":"a.pdf","mimeType":null,"status":"SUCCESS","reasonCode":null,"reason":null,"documentId":5,"documentUuid":"d","documentName":"a.pdf","documentStatus":"UPLOADED","processedAt":"t"}]`)
	items, err := c.ListIngestionJobItems(context.Background(), "P1", 9)
	if err != nil || got.path != "/api/v1/projects/P1/ingestion/jobs/9/items" || *items.Items[0].DocumentUUID != "d" {
		t.Errorf("items: %s %+v %v", got.path, items, err)
	}
}

func TestDeleteIngestionSourceAndErrorsHideBody(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusNoContent, ``)
	if err := c.DeleteIngestionSource(context.Background(), "P1", 7); err != nil || got.method != http.MethodDelete || got.path != "/api/v1/projects/P1/ingestion/sources/7" {
		t.Errorf("delete: %s %s %v", got.method, got.path, err)
	}
	// Even if a connector error sentence contains credential fragments, it is not copied into the message.
	c = jsonServer(t, &got, http.StatusBadRequest, `{"message":"IMAP test failed for user secret-pw","statusCode":400}`)
	_, err := c.CreateIngestionSource(context.Background(), "P1", IngestionSourceCreate{Type: "EMAIL_IMAP", Name: "n", Credentials: json.RawMessage(`{"user":"u","password":"secret-pw"}`)})
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusBadRequest || strings.Contains(err.Error(), "secret-pw") {
		t.Errorf("400: %v", err)
	}
	c = jsonServer(t, &got, http.StatusConflict, `{"errorCode":"INGESTION_SOURCE_OWNER_LEFT","message":"m"}`)
	_, err = c.RunIngestionNow(context.Background(), "P1", 7)
	if !errors.As(err, &ae) || ae.Code != "INGESTION_SOURCE_OWNER_LEFT" {
		t.Errorf("409: %v", err)
	}
}

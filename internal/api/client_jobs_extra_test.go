package api

import (
	"context"
	"net/http"
	"testing"
)

func TestPauseDocumentSendsUUIDAsDocumentID(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusCreated, `{"documentId":70,"success":true,"message":"Job paused successfully"}`)
	res, err := c.PauseDocument(context.Background(), "u-1")
	if err != nil || got.method != http.MethodPost || got.path != "/api/v1/jobs/pause" || got.body != `{"documentId":"u-1"}` || res.DocumentID != 70 {
		t.Errorf("%s %s %s %+v %v", got.method, got.path, got.body, res, err)
	}
}

func TestWorkerJobAndWorkflowStatus(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"id":9,"featureName":"save","status":"FAILED","createdAt":"c","updatedAt":"u","errorData":{"code":"ANALYSIS_FAILED"}}`)
	j, err := c.GetWorkerJob(context.Background(), 9)
	if err != nil || got.path != "/api/v1/jobs/9" || j.ErrorData.Code != "ANALYSIS_FAILED" {
		t.Errorf("job: %s %+v %v", got.path, j, err)
	}
	c = jsonServer(t, &got, 0, `{"isRunning":true,"processingCount":4,"lastRunAt":null}`)
	s, err := c.GetWorkflowStatus(context.Background(), "P1")
	if err != nil || got.path != "/api/v1/jobs/workflow-status/P1" || !s.IsRunning || s.ProcessingCount != 4 || s.LastRunAt != nil {
		t.Errorf("status: %s %+v %v", got.path, s, err)
	}
}

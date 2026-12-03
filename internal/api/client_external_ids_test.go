package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestReplaceDocumentExternalIDs(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"id":11,"externalIds":{"법령ID":"009339"}}`)
	res, err := c.ReplaceDocumentExternalIDs(context.Background(), "P1", 11, map[string]string{"법령ID": "009339"})
	if err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPatch || got.path != "/api/v1/projects/P1/documents/11/external-ids" || got.body != `{"externalIds":{"법령ID":"009339"}}` {
		t.Errorf("request: %s %s %s", got.method, got.path, got.body)
	}
	if res.ID != 11 || res.ExternalIDs["법령ID"] != "009339" || len(res.Raw) == 0 {
		t.Errorf("response: %+v", res)
	}
	if _, err := c.ReplaceDocumentExternalIDs(context.Background(), "P1", 11, nil); err != nil || got.body != `{"externalIds":{}}` {
		t.Errorf("nil is an empty object that deletes all: %s %v", got.body, err)
	}
}

func TestReplaceDocumentExternalIDsRejected(t *testing.T) {
	var got capture
	_, err := jsonServer(t, &got, http.StatusBadRequest, `{"message":"externalIds 의 값은 문자열이어야 합니다."}`).ReplaceDocumentExternalIDs(context.Background(), "P1", 11, map[string]string{"k": ""})
	var ae *APIError
	if !errors.As(err, &ae) || !strings.Contains(ae.Message, "at most 32 per document") {
		t.Errorf("400: %v", err)
	}
}

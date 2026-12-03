package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestCreateUserOntologySendsOverlayAsIs(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusCreated, `{"uuid":"O1","reused":true,"contentHash":"h","schemaItemCount":4,"alignment":{"inserted":1,"revived":0,"skipped":2}}`)
	saved, err := c.CreateUserOntology(context.Background(), "P1", json.RawMessage(`{"name":"공고","nodes":[]}`), "공고 초안", "550e")
	if err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPost || got.path != "/api/v1/projects/P1/user-ontologies" || got.query != "name=%EA%B3%B5%EA%B3%A0+%EC%B4%88%EC%95%88&sourceDocumentId=550e" {
		t.Errorf("request: %s %s?%s", got.method, got.path, got.query)
	}
	if got.body != `{"name":"공고","nodes":[]}` {
		t.Errorf("the body is sent unwrapped as is: %s", got.body)
	}
	if saved.UUID != "O1" || !saved.Reused || saved.Alignment.Skipped != 2 {
		t.Errorf("response: %+v", saved)
	}
}

func TestOntologyReads(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `[{"uuid":"O1","name":"공고","contentHash":"h","sourceDocumentId":null,"createdBy":"u","createdAt":"2026-11-19T01:00:00.000Z","itemCount":4}]`)
	list, err := c.ListUserOntologies(context.Background(), "P1")
	if err != nil || got.path != "/api/v1/projects/P1/user-ontologies" || len(list.Items) != 1 || *list.Items[0].ItemCount != 4 || len(list.Raw) == 0 {
		t.Errorf("list: %s %+v %v", got.path, list, err)
	}
	c = jsonServer(t, &got, 0, `{"entries":[{"kind":"node","itemKey":"Notice","payload":null}],"overlay":{},"contentHash":"h","schemaItemCount":1,"alignmentCount":3}`)
	conf, err := c.GetConfirmedOntology(context.Background(), "P1")
	if err != nil || got.path != "/api/v1/projects/P1/user-ontologies/confirmed" || conf.AlignmentCount != 3 || conf.Entries[0].ItemKey != "Notice" {
		t.Errorf("confirmed: %s %+v %v", got.path, conf, err)
	}
	c = jsonServer(t, &got, 0, `{"uuid":"O1","name":"공고","overlay":{"name":"공고"},"items":[{"id":11,"kind":"node","itemKey":"Notice","payload":null,"status":"pending","decidedBy":null,"decidedAt":null}]}`)
	d, err := c.GetUserOntology(context.Background(), "P1", "O1")
	if err != nil || got.path != "/api/v1/projects/P1/user-ontologies/O1" || d.Items[0] != (OntologyItem{11, "node", "Notice", "pending"}) {
		t.Errorf("draft: %s %+v %v", got.path, d, err)
	}
}

func TestDecideOntologyItemsPicksRoute(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"itemIds":[11],"status":"confirmed","note":"n"}`)
	if _, err := c.DecideOntologyItems(context.Background(), "P1", "O1", []int64{11}, true); err != nil ||
		got.path != "/api/v1/projects/P1/user-ontologies/O1/items/11/approve" || got.body != "" {
		t.Errorf("single: %s %q %v", got.path, got.body, err)
	}
	if _, err := c.DecideOntologyItems(context.Background(), "P1", "O1", []int64{11, 12}, false); err != nil ||
		got.path != "/api/v1/projects/P1/user-ontologies/O1/items/reject" || got.body != `{"itemIds":[11,12]}` {
		t.Errorf("bulk: %s %q %v", got.path, got.body, err)
	}
	_, err := jsonServer(t, &got, http.StatusNotFound, `{"message":"이 초안의 항목이 아닙니다: 99"}`).DecideOntologyItems(context.Background(), "P1", "O1", []int64{11, 99}, true)
	var ae *APIError
	if !errors.As(err, &ae) || !strings.Contains(ae.Message, "Nothing was decided") {
		t.Errorf("404: %v", err)
	}
}

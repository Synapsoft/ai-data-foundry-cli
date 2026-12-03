package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

const selectionJSON = `{"id":"S1","status":"ready","criteria":{},"totalCount":32000,"statusCounts":{"FAILED":32000},"error":null,"createdAt":"c","readyAt":"r","expiresAt":"e","summary":null,"sample":null,"recompute":null}`

func TestCreateSelectionSendsOnlyGivenCriteria(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusCreated, `{"id":"S1","status":"building","criteria":{},"totalCount":null,"statusCounts":null,"error":null,"createdAt":"c","readyAt":null,"expiresAt":"e"}`)
	folder := int64(12)
	yes := true
	sel, err := c.CreateSelection(context.Background(), "P1", SelectionCriteria{FolderID: &folder, IncludeSubfolders: &yes, FlowStatuses: []string{"FAILED"}, SourceJobID: "J1", Outcome: "failed"})
	if err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPost || got.path != "/api/v1/projects/P1/selections" {
		t.Errorf("request: %s %s", got.method, got.path)
	}
	if got.body != `{"folderId":12,"includeSubfolders":true,"flowStatuses":["FAILED"],"sourceJobId":"J1","outcome":"failed"}` {
		t.Errorf("body: %s", got.body)
	}
	if sel.Status != SelectionBuilding || sel.TotalCount != nil || len(sel.Raw) == 0 {
		t.Errorf("response: %+v", sel)
	}
	if _, err := c.CreateSelection(context.Background(), "P1", SelectionCriteria{}); err != nil || got.body != `{}` {
		t.Errorf("no criteria means an empty object: %s %v", got.body, err)
	}
}

func TestSelectionReadsAndCombine(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, selectionJSON)
	if _, err := c.CombineSelections(context.Background(), "P1", "difference", "L", "R"); err != nil ||
		got.path != "/api/v1/projects/P1/selections/combine" || got.body != `{"operation":"difference","leftSelectionId":"L","rightSelectionId":"R"}` {
		t.Errorf("combine: %s %s %v", got.path, got.body, err)
	}
	sel, err := c.GetSelection(context.Background(), "P1", "S1")
	if err != nil || got.path != "/api/v1/projects/P1/selections/S1" || *sel.TotalCount != 32000 || sel.StatusCounts["FAILED"] != 32000 {
		t.Errorf("single: %s %+v %v", got.path, sel, err)
	}

	c = jsonServer(t, &got, 0, `{"items":[{"documentUuid":null,"name":null,"present":false,"folderPath":[],"snapshotFlowStatus":"FAILED","flowStatus":null,"externalIds":{},"flowId":null,"flowVersionId":null,"lastRunAt":null,"failureStage":null,"failureCode":null,"failureSummary":null}],"nextCursor":null,"hasMore":false,"totalCount":1}`)
	page, err := c.ListSelectionItems(context.Background(), "P1", "S1", "C", 10)
	if err != nil || got.path != "/api/v1/projects/P1/selections/S1/items" || got.query != "cursor=C&limit=10" || len(page.Items) != 1 || page.Items[0].Present || *page.TotalCount != 1 {
		t.Errorf("items: %s?%s %+v %v", got.path, got.query, page, err)
	}

	c = jsonServer(t, &got, 0, `{"items":[],"nextCursor":null,"hasMore":false}`)
	if _, err := c.ListSelections(context.Background(), "P1", "", 5); err != nil || got.path != "/api/v1/projects/P1/selections" || got.query != "limit=5" {
		t.Errorf("list: %s?%s %v", got.path, got.query, err)
	}

	c = jsonServer(t, &got, 0, `{"status":"ready","requestedAt":"r","computedAt":"c","changedCount":3,"missingCount":1,"currentStatusCounts":{"CONVERTED":30}}`)
	rc, err := c.RecomputeSelection(context.Background(), "P1", "S1")
	if err != nil || got.method != http.MethodPost || got.path != "/api/v1/projects/P1/selections/S1/recompute" || *rc.ChangedCount != 3 || *rc.MissingCount != 1 {
		t.Errorf("recompute: %s %s %+v %v", got.method, got.path, rc, err)
	}
}

func TestSelectionNotReadyAndMissing(t *testing.T) {
	var got capture
	_, err := jsonServer(t, &got, http.StatusConflict, `{"message":"status=building"}`).ListSelectionItems(context.Background(), "P1", "S1", "", 0)
	var ae *APIError
	if !errors.As(err, &ae) || !strings.Contains(ae.Message, "not ready") {
		t.Errorf("409: %v", err)
	}
	_, err = jsonServer(t, &got, http.StatusNotFound, `{}`).GetSelection(context.Background(), "P1", "S1")
	if !errors.As(err, &ae) || !strings.Contains(ae.Message, "Selection not found") {
		t.Errorf("404: %v", err)
	}
}

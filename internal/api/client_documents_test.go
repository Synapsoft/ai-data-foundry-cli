package api

import (
	"context"
	"encoding/json"
	"net/url"
	"reflect"
	"testing"
)

func TestListDocumentsFirstPageMapsFields(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"items":[{"id":7,"projectPublicId":"Abc123","documentId":42,"documentUuid":"3f2b1c9e-8d4a-4f6b-9c1e-2a7d5e8f0b13","documentName":"a.pdf","folderId":33,"flowStatus":"FAILED","lastRunAt":"2026-11-16T01:02:03Z","flowErrorMessage":"timeout","isOldVersion":true,"pageCount":5},{"id":8,"documentId":43,"documentUuid":"u-43","documentName":"b.pdf","folderId":null,"flowStatus":null,"lastRunAt":null,"pageCount":0}],"nextCursor":"CUR2","hasMore":true,"totalCount":250}`)

	page, err := c.ListDocuments(context.Background(), "Abc123", DocumentPageQuery{Limit: 100})
	if err != nil {
		t.Fatalf("ListDocuments: %v", err)
	}
	if got.method != "GET" || got.path != "/api/v1/projects/Abc123/documents" {
		t.Errorf("request mismatch: %s %s", got.method, got.path)
	}
	// Only limit must be sent — AIDF rejects an empty cursor or flowStatus with 400.
	if got.query != "limit=100" {
		t.Errorf("query mismatch: %q", got.query)
	}
	if len(page.Items) != 2 || !page.HasMore || page.NextCursor == nil || *page.NextCursor != "CUR2" ||
		page.TotalCount == nil || *page.TotalCount != 250 {
		t.Fatalf("page meta mismatch: %+v", page)
	}
	d := page.Items[0]
	if d.ProjectDocumentID != 7 || d.DocumentID != 42 || d.DocumentUUID != "3f2b1c9e-8d4a-4f6b-9c1e-2a7d5e8f0b13" ||
		d.Name != "a.pdf" || d.FolderID == nil || *d.FolderID != 33 || d.FlowStatus == nil || *d.FlowStatus != "FAILED" ||
		d.LastRunAt == nil || d.FlowErrorMessage == nil || *d.FlowErrorMessage != "timeout" || !d.IsOldVersion || d.PageCount != 5 {
		t.Errorf("item mapping mismatch: %+v", d)
	}
	if u := page.Items[1]; u.FolderID != nil || u.FlowStatus != nil || u.LastRunAt != nil {
		t.Errorf("null fields must be nil (never-run document): %+v", u)
	}
}

func TestListDocumentsSendsAllFilters(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"items":[],"nextCursor":null,"hasMore":false}`)

	_, err := c.ListDocuments(context.Background(), "Abc123", DocumentPageQuery{
		FolderID:          int64p(33),
		IncludeSubfolders: true,
		FlowStatuses:      []string{"UPLOADED", "FAILED"},
		Search:            "계약 서",
		Cursor:            "CUR2",
		Limit:             200,
	})
	if err != nil {
		t.Fatalf("ListDocuments: %v", err)
	}
	q, err := url.ParseQuery(got.query)
	if err != nil {
		t.Fatalf("query parse: %v", err)
	}
	want := url.Values{
		"limit":             {"200"},
		"folderId":          {"33"},
		"includeSubfolders": {"true"},
		"flowStatus":        {"UPLOADED,FAILED"},
		"q":                 {"계약 서"},
		"cursor":            {"CUR2"},
	}
	if !reflect.DeepEqual(q, want) {
		t.Errorf("query mismatch:\n got  %v\n want %v", q, want)
	}
}

func TestListDocumentsDataAccessDenied(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"dataAccessDenied":true,"message":"x"}`)

	_, err := c.ListDocuments(context.Background(), "Abc123", DocumentPageQuery{Limit: 100})
	if !IsPermissionDenied(err) {
		t.Fatalf("expected a permission error, got: %v", err)
	}
}

// Reading an array response (full-list path) as an empty page would be misread as "no documents" — it must be an error.
func TestListDocumentsArrayBodyIsError(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `[{"id":7,"documentId":42}]`)

	if _, err := c.ListDocuments(context.Background(), "Abc123", DocumentPageQuery{Limit: 100}); err == nil {
		t.Fatal("expected an error for an array response, got nil")
	}
}

func TestRunSelectedTargetBodies(t *testing.T) {
	cases := []struct {
		name   string
		target RunTarget
		want   map[string]any
	}{
		{"ids", ByDocumentIDs([]int64{42, 43}), map[string]any{
			"projectId": "Abc123", "documentIds": []any{42.0, 43.0},
		}},
		{"uuids", ByUUIDs([]string{"3f2b1c9e-8d4a-4f6b-9c1e-2a7d5e8f0b13"}, 50), map[string]any{
			"projectId": "Abc123", "documentUuids": []any{"3f2b1c9e-8d4a-4f6b-9c1e-2a7d5e8f0b13"}, "limit": 50.0,
		}},
		{"folder", ByFolder(12, true, false, 20), map[string]any{
			"projectId": "Abc123", "folderId": 12.0, "includeSubfolders": true, "includeFailed": false, "limit": 20.0,
		}},
		{"folder direct only", ByFolder(12, false, false, 20), map[string]any{
			"projectId": "Abc123", "folderId": 12.0, "includeSubfolders": false, "includeFailed": false, "limit": 20.0,
		}},
		{"folder include failed", ByFolder(12, false, true, 20), map[string]any{
			"projectId": "Abc123", "folderId": 12.0, "includeSubfolders": false, "includeFailed": true, "limit": 20.0,
		}},
		{"root direct", ByFolder(0, false, false, 50), map[string]any{
			"projectId": "Abc123", "folderId": 0.0, "includeSubfolders": false, "includeFailed": false, "limit": 50.0,
		}},
		{"whole project", ByFolder(0, true, false, 50), map[string]any{
			"projectId": "Abc123", "folderId": 0.0, "includeSubfolders": true, "includeFailed": false, "limit": 50.0,
		}},
		{"folder after cursor", ByFolder(12, false, true, 20).After("MjAyNnw0Mg"), map[string]any{
			"projectId": "Abc123", "folderId": 12.0, "includeSubfolders": false, "includeFailed": true, "limit": 20.0,
			"cursor": "MjAyNnw0Mg",
		}},
		{"uuids ignore cursor", ByUUIDs([]string{"3f2b1c9e-8d4a-4f6b-9c1e-2a7d5e8f0b13"}, 5).After("MjAyNnw0Mg"), map[string]any{
			"projectId": "Abc123", "documentUuids": []any{"3f2b1c9e-8d4a-4f6b-9c1e-2a7d5e8f0b13"}, "limit": 5.0,
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got capture
			c := jsonServer(t, &got, 0, `{"sentCount":0,"dispatchedDocumentIds":[],"skipped":[],"skippedCounts":{},"limitReached":false}`)
			if _, err := c.RunSelected(context.Background(), "Abc123", tc.target); err != nil {
				t.Fatalf("RunSelected: %v", err)
			}
			var body map[string]any
			if err := json.Unmarshal([]byte(got.body), &body); err != nil {
				t.Fatalf("body parse: %v (%s)", err, got.body)
			}
			if !reflect.DeepEqual(body, tc.want) {
				t.Errorf("body mismatch:\n got  %v\n want %v", body, tc.want)
			}
		})
	}
}

func TestRunSelectedParsesSkipFields(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"sentCount":1,"dispatchedDocumentIds":[42],"skipped":[{"documentId":null,"documentUuid":"3f2b1c9e-8d4a-4f6b-9c1e-2a7d5e8f0b13","reason":"NOT_IN_PROJECT"},{"documentId":43,"documentUuid":"u-43","reason":"IN_PROGRESS"}],"skippedCounts":{"NOT_IN_PROJECT":1,"IN_PROGRESS":1},"limitReached":true}`)

	res, err := c.RunSelected(context.Background(), "Abc123", ByUUIDs([]string{"x"}, 2))
	if err != nil {
		t.Fatalf("RunSelected: %v", err)
	}
	if !res.LimitReached || len(res.Skipped) != 2 || res.SkippedCounts["IN_PROGRESS"] != 1 {
		t.Fatalf("response mismatch: %+v", res)
	}
	if s := res.Skipped[0]; s.DocumentID != nil || s.DocumentUUID == nil || s.Reason != "NOT_IN_PROJECT" {
		t.Errorf("not-found UUID item mismatch: %+v", s)
	}
	if s := res.Skipped[1]; s.DocumentID == nil || *s.DocumentID != 43 {
		t.Errorf("in-progress item mismatch: %+v", s)
	}
}

// Older servers do not send skippedCounts. A missing key must be nil and an empty object an empty map, so callers can tell them apart.
func TestRunSelectedSkippedCountsAbsentVsEmpty(t *testing.T) {
	var got capture
	old := jsonServer(t, &got, 0, `{"sentCount":0,"dispatchedDocumentIds":[]}`)
	res, err := old.RunSelected(context.Background(), "P", ByDocumentIDs([]int64{42}))
	if err != nil {
		t.Fatalf("RunSelected(old): %v", err)
	}
	if res.SkippedCounts != nil {
		t.Errorf("a missing key must be nil: %v", res.SkippedCounts)
	}

	cur := jsonServer(t, &got, 0, `{"sentCount":0,"dispatchedDocumentIds":[],"blockedReason":"NO_ACTIVE_FLOW","skipped":[],"skippedCounts":{},"limitReached":false}`)
	res, err = cur.RunSelected(context.Background(), "P", ByDocumentIDs([]int64{42}))
	if err != nil {
		t.Fatalf("RunSelected(new): %v", err)
	}
	if res.SkippedCounts == nil || len(res.SkippedCounts) != 0 {
		t.Errorf("an empty object must be an empty map: %v", res.SkippedCounts)
	}
	if res.BlockedReason != BlockedNoActiveFlow {
		t.Errorf("blockedReason mismatch: %q", res.BlockedReason)
	}
}

// When folder mode hits the limit, AIDF returns a nextCursor to pass in the next call. Older servers lack the key.
func TestRunSelectedParsesNextCursor(t *testing.T) {
	cases := []struct {
		name string
		resp string
		want *string
	}{
		{"cursor", `{"sentCount":1,"dispatchedDocumentIds":[1],"skipped":[],"skippedCounts":{},"limitReached":true,"nextCursor":"MjAyNnw0Mg"}`, strp("MjAyNnw0Mg")},
		{"null", `{"sentCount":1,"dispatchedDocumentIds":[1],"skipped":[],"skippedCounts":{},"limitReached":false,"nextCursor":null}`, nil},
		{"old server", `{"sentCount":1,"dispatchedDocumentIds":[1],"skipped":[],"skippedCounts":{},"limitReached":true}`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got capture
			c := jsonServer(t, &got, 0, tc.resp)
			res, err := c.RunSelected(context.Background(), "Abc123", ByFolder(12, false, true, 1))
			if err != nil {
				t.Fatalf("RunSelected: %v", err)
			}
			if !reflect.DeepEqual(res.NextCursor, tc.want) {
				t.Errorf("NextCursor = %v, want %v", res.NextCursor, tc.want)
			}
		})
	}
}

func strp(v string) *string { return &v }

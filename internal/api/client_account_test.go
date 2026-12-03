package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestWhoami(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"id":3,"userId":"me@x","name":"나","role":"USER","createdAt":"2026-01-01T00:00:00.000Z","modifiedAt":"x","status":"ACTIVE","joinType":null}`)
	u, err := c.Whoami(context.Background())
	if err != nil || got.path != "/api/v1/users/me" || u.UserID != "me@x" || u.Status != "ACTIVE" {
		t.Errorf("whoami: %s %+v %v", got.path, u, err)
	}
	if _, err := jsonServer(t, &got, 0, ``).Whoami(context.Background()); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("an empty body is an error: %v", err)
	}
}

func TestCredits(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"balance":{"welcomeCredit":"100","subscriptionCredit":"0","adminCredit":"0","purchasedCredit":"2.5"}}`)
	b, err := c.CreditBalance(context.Background())
	if err != nil || got.path != "/api/v1/credits/balance" || b.Balance.PurchasedCredit != "2.5" {
		t.Errorf("balance: %+v %v", b, err)
	}
	c = jsonServer(t, &got, 0, `{"purchasedCap":"10"}`)
	caps, err := c.CreditCaps(context.Background())
	if err != nil || got.path != "/api/v1/credits/caps" || caps.PurchasedCap != "10" {
		t.Errorf("caps: %+v %v", caps, err)
	}
	c = jsonServer(t, &got, 0, `{"items":[{"id":1,"action":"USAGE","creditSource":"WELCOME","featureName":"문서 분석","amount":"-1","createdAt":"t"}],"hasMore":true,"nextCursor":"CUR"}`)
	page, err := c.CreditHistory(context.Background(), CreditHistoryQuery{StartDate: "2026-11-01", Flow: "spent", Limit: 5, Cursor: "C0"})
	if err != nil || got.path != "/api/v1/credits/history" || got.query != "cursor=C0&flow=spent&limit=5&startDate=2026-11-01" {
		t.Errorf("history request: %s?%s %v", got.path, got.query, err)
	}
	if !page.HasMore || *page.NextCursor != "CUR" || *page.Items[0].FeatureName != "문서 분석" {
		t.Errorf("history response: %+v", page)
	}
}

func TestKGRuns(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"items":[{"runId":"R1","documentUuid":"D1","documentName":"a.pdf","versionNo":2,"status":"stored","ontologyProfile":null,"nodeCount":3,"edgeCount":4,"chunkCount":5,"createdAt":"t"}],"hasMore":false}`)
	page, err := c.ListKGRuns(context.Background(), "P1", 10, 20)
	if err != nil || got.path != "/api/v1/projects/P1/kg-runs" || got.query != "limit=10&offset=20" || page.Items[0].EdgeCount != 4 {
		t.Errorf("list: %s?%s %+v %v", got.path, got.query, page, err)
	}
	c = jsonServer(t, &got, 0, `{"runId":"R1","documentUuid":"D1","documentName":"a.pdf","versionNo":2,"status":"stored","nodeCount":3,"edgeCount":1,"chunkCount":1,"createdAt":"t","predicateDistribution":{"has":1},"entityTypeDistribution":{"Org":2},"chunkTypeDistribution":{},"triples":[{"tripleUid":"x"}],"chunks":[{"chunkId":"c"}]}`)
	r, err := c.GetKGRun(context.Background(), "P1", "R1")
	if err != nil || got.path != "/api/v1/projects/P1/kg-runs/R1" || r.RunID != "R1" || r.EntityTypeDistribution["Org"] != 2 || len(r.Triples) != 1 || len(r.Raw) == 0 {
		t.Errorf("details: %s %+v %v", got.path, r, err)
	}
	_, err = jsonServer(t, &got, http.StatusNotFound, `{}`).GetKGRun(context.Background(), "P1", "R9")
	var ae *APIError
	if !errors.As(err, &ae) || !strings.Contains(ae.Message, "extraction run") {
		t.Errorf("404 message: %v", err)
	}
}

func TestWebhookDeliveries(t *testing.T) {
	var got capture
	page := `{"items":[{"uuid":"U1","webhookUuid":"W1","webhookName":"slack","eventId":"E","eventType":"flow.failed","documentUuid":"D1","ingestionJobUuid":null,"status":"FAILED","attemptCount":3,"createdAt":"t","completedAt":null,"lastHttpStatus":500,"lastResponseBody":"x","failureReason":"HTTP_5XX"}],"totalCount":7}`
	c := jsonServer(t, &got, 0, page)
	p, err := c.ListWebhookDeliveries(context.Background(), "P1", WebhookDeliveryQuery{Status: "FAILED", Limit: 1})
	if err != nil || got.path != "/api/v1/projects/P1/webhooks/deliveries" || got.query != "limit=1&status=FAILED" || *p.TotalCount != 7 || *p.Items[0].LastHTTPStatus != 500 {
		t.Errorf("project history: %s?%s %+v %v", got.path, got.query, p, err)
	}
	if _, err := c.ListWebhookDeliveries(context.Background(), "P1", WebhookDeliveryQuery{WebhookUUID: "W1", EventType: "flow.failed", Offset: 5}); err != nil ||
		got.path != "/api/v1/projects/P1/webhooks/W1/deliveries" || got.query != "eventType=flow.failed&offset=5" {
		t.Errorf("subscription history: %s?%s %v", got.path, got.query, err)
	}
	c = jsonServer(t, &got, 0, `{"uuid":"U1","eventType":"flow.failed","status":"DEAD","attemptCount":5,"createdAt":"t","lastResponseBody":"bad"}`)
	d, err := c.GetWebhookDelivery(context.Background(), "P1", "U1")
	if err != nil || got.path != "/api/v1/projects/P1/webhooks/deliveries/U1" || d.Status != "DEAD" || *d.LastResponseBody != "bad" || len(d.Raw) == 0 {
		t.Errorf("details: %s %+v %v", got.path, d, err)
	}
	_, err = jsonServer(t, &got, http.StatusForbidden, `{}`).ListWebhookDeliveries(context.Background(), "P1", WebhookDeliveryQuery{})
	if !IsPermissionDenied(err) || !strings.Contains(err.Error(), "admin") {
		t.Errorf("403 message: %v", err)
	}
}

package cli

import (
	"net/http"
	"strings"
	"testing"
)

const (
	kgRunID    = "6c1d0c1e-1111-4222-8333-944455556666"
	deliveryID = "4e1d0c1e-1111-4222-8333-944455556666"
	webhookID  = "3f1d0c1e-1111-4222-8333-944455556666"
)

func accountFake(t *testing.T) *routeFake {
	delivery := `{"uuid":"` + deliveryID + `","webhookUuid":"` + webhookID + `","webhookName":"slack","eventId":"E","eventType":"flow.failed","documentUuid":"D1","ingestionJobUuid":null,"status":"DEAD","attemptCount":5,"createdAt":"c","completedAt":null,"lastHttpStatus":500,"lastResponseBody":"line1\nline2","failureReason":"HTTP_5XX"}`
	return newRouteFake(t, map[string]stubResponse{
		"GET /api/v1/users/me":                                       {0, `{"id":3,"userId":"me@x","name":"나","role":"USER","createdAt":"c","modifiedAt":"m","status":"ACTIVE","joinType":null}`},
		"GET /api/v1/credits/balance":                                {0, `{"balance":{"welcomeCredit":"100","subscriptionCredit":"0","adminCredit":"0.25","purchasedCredit":"2.5"}}`},
		"GET /api/v1/credits/caps":                                   {0, `{"purchasedCap":"10"}`},
		"GET /api/v1/credits/history":                                {0, `{"items":[{"id":11,"action":"USAGE","creditSource":"WELCOME","featureName":"문서 분석","documentName":"a.pdf","amount":"-1","createdAt":"c"}],"hasMore":true,"nextCursor":"NEXT"}`},
		"GET " + projBase + "/kg-runs":                               {0, `{"items":[{"runId":"` + kgRunID + `","documentUuid":"D1","documentName":"a.pdf","versionNo":2,"status":"stored","ontologyProfile":null,"nodeCount":3,"edgeCount":4,"chunkCount":5,"createdAt":"c"}],"hasMore":true}`},
		"GET " + projBase + "/kg-runs/" + kgRunID:                    {0, `{"runId":"` + kgRunID + `","documentUuid":"D1","documentName":"a.pdf","versionNo":2,"status":"stored","ontologyProfile":"p","nodeCount":3,"edgeCount":2,"chunkCount":1,"createdAt":"c","predicateDistribution":{"has":1,"owns":2},"entityTypeDistribution":{"Org":2},"chunkTypeDistribution":{},"triples":[{},{}],"chunks":[{}]}`},
		"GET " + projBase + "/webhooks/deliveries":                   {0, `{"items":[` + delivery + `],"totalCount":7}`},
		"GET " + projBase + "/webhooks/" + webhookID + "/deliveries": {http.StatusForbidden, `{"message":"no"}`},
		"GET " + projBase + "/webhooks/deliveries/" + deliveryID:     {0, delivery},
	})
}

func TestWhoamiAndCredits(t *testing.T) {
	f := accountFake(t)
	r := runRoutes(t, f, "whoami")
	if r.code != ExitOK || !strings.Contains(r.stdout, "userId     me@x") || !strings.Contains(r.stdout, "status     ACTIVE") {
		t.Errorf("whoami: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "credits", "balance")
	if r.code != ExitOK || !strings.Contains(r.stdout, "PURCHASED     2.5") || !strings.Contains(r.stdout, "TOTAL         102.75") {
		t.Errorf("balance: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "credits", "balance", "--json")
	if !strings.HasPrefix(r.stdout, `{"balance":{"welcomeCredit":"100"`) {
		t.Errorf("balance --json: %q", r.stdout)
	}
	r = runRoutes(t, f, "credits", "caps")
	if r.code != ExitOK || !strings.Contains(r.stdout, "PURCHASED  10") {
		t.Errorf("caps: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "credits", "history", "--from", "2026-11-01", "--to", "2026-11-20", "--flow", "spent", "--limit", "5")
	if r.code != ExitOK || !strings.Contains(r.stdout, "문서 분석") || !strings.Contains(r.stderr, "--cursor NEXT") {
		t.Errorf("history: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); s[len(s)-1] != "GET /api/v1/credits/history?endDate=2026-11-20&flow=spent&limit=5&startDate=2026-11-01" {
		t.Errorf("history request: %v", s[len(s)-1])
	}
}

func TestKGRunsCLI(t *testing.T) {
	f := accountFake(t)
	r := runRoutes(t, f, "kg", "runs", "--limit", "1", "--offset", "4")
	if r.code != ExitOK || !strings.Contains(r.stdout, kgRunID) || !strings.Contains(r.stderr, "--offset 5") {
		t.Errorf("runs: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "kg", "run", kgRunID)
	if r.code != ExitOK || !strings.Contains(r.stdout, "ontologyProfile  p") || !strings.Contains(r.stdout, "predicate     owns  2\npredicate     has   1") || !strings.Contains(r.stderr, "2 triples") {
		t.Errorf("run: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "kg", "run", kgRunID, "--json")
	if !strings.Contains(r.stdout, `"triples":[{},{}]`) {
		t.Errorf("run --json should print the full body: %q", r.stdout)
	}
}

func TestWebhookDeliveriesCLI(t *testing.T) {
	f := accountFake(t)
	r := runRoutes(t, f, "webhook", "deliveries", "--status", "dead", "--event", "flow.failed", "--limit", "1")
	if r.code != ExitOK || !strings.Contains(r.stdout, deliveryID) || !strings.Contains(r.stderr, "7 total") || !strings.Contains(r.stderr, "--offset 1") {
		t.Errorf("deliveries: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); s[len(s)-1] != "GET "+projBase+"/webhooks/deliveries?eventType=flow.failed&limit=1&status=DEAD" {
		t.Errorf("request: %v", s[len(s)-1])
	}
	r = runRoutes(t, f, "--json", "webhook", "deliveries", "--webhook", webhookID)
	if e := jsonError(t, r.stderr); r.code != ExitError || e.Code != "permission_denied" || !strings.Contains(e.Message, "admin") {
		t.Errorf("403: %d %q", r.code, r.stderr)
	}
	r = runRoutes(t, f, "webhook", "delivery", deliveryID)
	if r.code != ExitOK || !strings.Contains(r.stdout, `"line1\nline2"`) || !strings.Contains(r.stdout, "failureReason     HTTP_5XX") {
		t.Errorf("delivery: %d %q", r.code, r.stdout)
	}
}

func TestAccountUsageErrorsSendNothing(t *testing.T) {
	f := accountFake(t)
	for _, args := range [][]string{
		{"whoami", "x"},
		{"credits", "history", "--from", "2026/11/01"},
		{"credits", "history", "--from", "2026-11-20", "--to", "2026-11-01"},
		{"credits", "history", "--flow", "both"},
		{"credits", "history", "--limit", "51"},
		{"kg", "runs", "--limit", "101"},
		{"kg", "runs", "--offset", "-1"},
		{"kg", "run", "R1"},
		{"webhook", "deliveries", "--status", "LOST"},
		{"webhook", "deliveries", "--event", "flow.done"},
		{"webhook", "deliveries", "--webhook", "W1"},
		{"webhook", "delivery", "D1"},
	} {
		if r := runRoutes(t, f, append([]string{"--json"}, args...)...); r.code != ExitUsage {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
}

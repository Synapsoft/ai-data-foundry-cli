package api

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

const (
	opWhoami               = "GET /users/me"
	opCreditBalance        = "GET /credits/balance"
	opCreditHistory        = "GET /credits/history"
	opCreditCaps           = "GET /credits/caps"
	opKGRuns               = "GET /projects/{id}/kg-runs"
	opKGRun                = "GET /projects/{id}/kg-runs/{runId}"
	opWebhookDeliveries    = "GET /projects/{id}/webhooks/deliveries"
	opWebhookDeliveriesFor = "GET /projects/{id}/webhooks/{webhookUuid}/deliveries"
	opWebhookDelivery      = "GET /projects/{id}/webhooks/deliveries/{deliveryUuid}"
)

const webhookForbiddenText = "No permission to view webhook deliveries (403): the API key user must be an admin of the project"

var accountTexts = map[string]projectText{
	opCreditHistory:        {badRequest: "Invalid credit history query (400): --from and --to must be YYYY-MM-DD"},
	opKGRuns:               {badRequest: "Invalid knowledge graph run list query (400): --limit must be 1-100 and --offset 0 or more", forbidden: projectForbidden, notFound: projectNotFoundText},
	opKGRun:                {forbidden: projectForbidden, notFound: "Knowledge graph extraction run not found (404): the runId does not exist, it belongs to another project, or the API key user is not a member of the project"},
	opWebhookDeliveries:    {forbidden: webhookForbiddenText, notFound: projectNotFoundText},
	opWebhookDeliveriesFor: {forbidden: webhookForbiddenText, notFound: "Webhook not found (404): it was deleted, it belongs to another project, or the API key user is not a member of the project"},
	opWebhookDelivery:      {forbidden: webhookForbiddenText, notFound: "Delivery not found (404): the uuid does not exist, it belongs to another project, or the API key user is not a member of the project"},
}

// UserInfo is the API key user's information. UserID is the user id shown in review assignments and member lists.
type UserInfo struct {
	ID        int64           `json:"id"`
	UserID    string          `json:"userId"`
	Name      *string         `json:"name"`
	Role      string          `json:"role"`
	Status    string          `json:"status"`
	JoinType  *string         `json:"joinType"`
	CreatedAt string          `json:"createdAt"`
	Raw       json.RawMessage `json:"-"`
}

// CreditBalance is the credit balance per funding source. Values are decimal strings as given by the server.
type CreditBalance struct {
	Balance struct {
		WelcomeCredit      string `json:"welcomeCredit"`
		SubscriptionCredit string `json:"subscriptionCredit"`
		AdminCredit        string `json:"adminCredit"`
		PurchasedCredit    string `json:"purchasedCredit"`
	} `json:"balance"`
	Raw json.RawMessage `json:"-"`
}

// CreditCaps is the purchased credit cap (total top-ups since the last top-up).
type CreditCaps struct {
	PurchasedCap string          `json:"purchasedCap"`
	Raw          json.RawMessage `json:"-"`
}

// CreditHistoryQuery is the credit history query. Empty values are not sent.
type CreditHistoryQuery struct {
	StartDate, EndDate string // YYYY-MM-DD
	Flow               string // earned or spent
	Limit              int
	Cursor             string
}

// CreditHistoryItem is a single credit change. Amount is negative for spending.
type CreditHistoryItem struct {
	ID           int64   `json:"id"`
	Action       string  `json:"action"`
	CreditSource string  `json:"creditSource"`
	FeatureName  *string `json:"featureName"`
	DocumentName *string `json:"documentName"`
	Amount       string  `json:"amount"`
	CreatedAt    string  `json:"createdAt"`
}

// CreditHistoryPage is one page of credit history (newest first).
type CreditHistoryPage struct {
	Items      []CreditHistoryItem `json:"items"`
	HasMore    bool                `json:"hasMore"`
	NextCursor *string             `json:"nextCursor"`
	Raw        json.RawMessage     `json:"-"`
}

// KGRunSummary summarizes a single knowledge graph extraction run.
type KGRunSummary struct {
	RunID           string  `json:"runId"`
	DocumentUUID    string  `json:"documentUuid"`
	DocumentName    string  `json:"documentName"`
	VersionNo       int64   `json:"versionNo"`
	Status          string  `json:"status"`
	OntologyProfile *string `json:"ontologyProfile"`
	NodeCount       int64   `json:"nodeCount"`
	EdgeCount       int64   `json:"edgeCount"`
	ChunkCount      int64   `json:"chunkCount"`
	CreatedAt       string  `json:"createdAt"`
}

// KGRunPage is one page of extraction runs (newest first). No total count is given.
type KGRunPage struct {
	Items   []KGRunSummary  `json:"items"`
	HasMore bool            `json:"hasMore"`
	Raw     json.RawMessage `json:"-"`
}

// KGRunDetail is a single run's summary and distribution. Full triples and chunks are only in Raw.
type KGRunDetail struct {
	KGRunSummary
	PredicateDistribution  map[string]int64 `json:"predicateDistribution"`
	EntityTypeDistribution map[string]int64 `json:"entityTypeDistribution"`
	ChunkTypeDistribution  map[string]int64 `json:"chunkTypeDistribution"`
	Triples                []struct{}       `json:"triples"`
	Chunks                 []struct{}       `json:"chunks"`
	Raw                    json.RawMessage  `json:"-"`
}

// WebhookDeliveryQuery is the delivery history query. If WebhookUUID is set, only that subscription's history.
type WebhookDeliveryQuery struct {
	WebhookUUID string
	Status      string
	EventType   string
	Limit       int
	Offset      int
}

// WebhookDelivery is a single webhook delivery.
type WebhookDelivery struct {
	UUID             string  `json:"uuid"`
	WebhookUUID      *string `json:"webhookUuid"`
	WebhookName      *string `json:"webhookName"`
	EventID          string  `json:"eventId"`
	EventType        string  `json:"eventType"`
	DocumentUUID     *string `json:"documentUuid"`
	IngestionJobUUID *string `json:"ingestionJobUuid"`
	Status           string  `json:"status"`
	AttemptCount     int64   `json:"attemptCount"`
	CreatedAt        string  `json:"createdAt"`
	CompletedAt      *string `json:"completedAt"`
	LastHTTPStatus   *int64  `json:"lastHttpStatus"`
	LastResponseBody *string `json:"lastResponseBody"`
	FailureReason    *string `json:"failureReason"`
}

// WebhookDeliveryPage is one page of delivery history (newest first).
type WebhookDeliveryPage struct {
	Items      []WebhookDelivery `json:"items"`
	TotalCount *int64            `json:"totalCount"`
	Raw        json.RawMessage   `json:"-"`
}

// WebhookDeliveryDetail is a single delivery and the raw response.
type WebhookDeliveryDetail struct {
	WebhookDelivery
	Raw json.RawMessage `json:"-"`
}

// Whoami returns the API key user's information.
func (c *Client) Whoami(ctx context.Context) (*UserInfo, error) {
	body, err := c.getOp(ctx, "/api/v1/users/me", opWhoami)
	if err != nil {
		return nil, err
	}
	if err := projectRequireObject(body, "user info"); err != nil {
		return nil, err
	}
	var out UserInfo
	if err := parseRaw(body, &out, &out.Raw, "user info"); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreditBalance returns the API key user's credit balance per funding source.
func (c *Client) CreditBalance(ctx context.Context) (*CreditBalance, error) {
	var out CreditBalance
	if err := c.getRaw(ctx, "/api/v1/credits/balance", opCreditBalance, &out, &out.Raw, "credit balance"); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreditCaps returns the purchased credit cap.
func (c *Client) CreditCaps(ctx context.Context) (*CreditCaps, error) {
	var out CreditCaps
	if err := c.getRaw(ctx, "/api/v1/credits/caps", opCreditCaps, &out, &out.Raw, "credit caps"); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreditHistory returns one page of credit changes. The server treats a broken cursor as the first page and clamps limit to the maximum.
func (c *Client) CreditHistory(ctx context.Context, q CreditHistoryQuery) (*CreditHistoryPage, error) {
	v := url.Values{}
	accountSetIf(v, "startDate", q.StartDate)
	accountSetIf(v, "endDate", q.EndDate)
	accountSetIf(v, "flow", q.Flow)
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	accountSetIf(v, "cursor", q.Cursor)
	var out CreditHistoryPage
	if err := c.getProjectRaw(ctx, withQuery("/api/v1/credits/history", v), opCreditHistory, &out, &out.Raw, "credit history"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListKGRuns lists the project's knowledge graph extraction runs. limit 0 means the server default (50).
func (c *Client) ListKGRuns(ctx context.Context, projectID string, limit, offset int) (*KGRunPage, error) {
	v := url.Values{}
	if limit > 0 {
		v.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		v.Set("offset", strconv.Itoa(offset))
	}
	var out KGRunPage
	if err := c.getProjectRaw(ctx, withQuery(projectPath(projectID, "/kg-runs"), v), opKGRuns, &out, &out.Raw, "knowledge graph run list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetKGRun returns a single extraction run's metadata, distribution, triples and chunks.
func (c *Client) GetKGRun(ctx context.Context, projectID, runID string) (*KGRunDetail, error) {
	var out KGRunDetail
	if err := c.getProjectRaw(ctx, projectPath(projectID, "/kg-runs/"+url.PathEscape(runID)), opKGRun, &out, &out.Raw, "knowledge graph run"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListWebhookDeliveries returns one page of webhook delivery history. Admins only. The server silently ignores unknown
// status and eventType values and clamps limit to 1-100, so values are validated before the call.
func (c *Client) ListWebhookDeliveries(ctx context.Context, projectID string, q WebhookDeliveryQuery) (*WebhookDeliveryPage, error) {
	v := url.Values{}
	accountSetIf(v, "status", q.Status)
	accountSetIf(v, "eventType", q.EventType)
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.Offset > 0 {
		v.Set("offset", strconv.Itoa(q.Offset))
	}
	path, op := projectPath(projectID, "/webhooks/deliveries"), opWebhookDeliveries
	if q.WebhookUUID != "" {
		path, op = projectPath(projectID, "/webhooks/"+url.PathEscape(q.WebhookUUID)+"/deliveries"), opWebhookDeliveriesFor
	}
	var out WebhookDeliveryPage
	if err := c.getProjectRaw(ctx, withQuery(path, v), op, &out, &out.Raw, "webhook delivery history"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetWebhookDelivery returns a single delivery. Admins only.
func (c *Client) GetWebhookDelivery(ctx context.Context, projectID, deliveryUUID string) (*WebhookDeliveryDetail, error) {
	var out WebhookDeliveryDetail
	if err := c.getProjectRaw(ctx, projectPath(projectID, "/webhooks/deliveries/"+url.PathEscape(deliveryUUID)), opWebhookDelivery, &out, &out.Raw, "webhook delivery"); err != nil {
		return nil, err
	}
	return &out, nil
}

func accountSetIf(v url.Values, key, value string) {
	if value != "" {
		v.Set(key, value)
	}
}

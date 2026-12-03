package api

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

const (
	opIngestionSources      = "GET /projects/{id}/ingestion/sources"
	opCreateIngestionSource = "POST /projects/{id}/ingestion/sources"
	opUpdateIngestionSource = "PATCH /projects/{id}/ingestion/sources/{sourceId}"
	opDeleteIngestionSource = "DELETE /projects/{id}/ingestion/sources/{sourceId}"
	opBrowseIngestionSource = "GET /projects/{id}/ingestion/sources/{sourceId}/browse"
	opIngestionSchedule     = "PATCH /projects/{id}/ingestion/sources/{sourceId}/schedule"
	opIngestionRunNow       = "POST /projects/{id}/ingestion/sources/{sourceId}/run-now"
	opCreateIngestionJob    = "POST /projects/{id}/ingestion/jobs"
	opIngestionJobs         = "GET /projects/{id}/ingestion/jobs"
	opIngestionJob          = "GET /projects/{id}/ingestion/jobs/{jobId}"
	opIngestionJobItems     = "GET /projects/{id}/ingestion/jobs/{jobId}/items"
)

// IngestionSource is an ingestion source. The server never puts credentials in responses.
type IngestionSource struct {
	ID                     int64   `json:"id"`
	Type                   string  `json:"type"`
	Name                   string  `json:"name"`
	ScheduleInterval       *string `json:"scheduleInterval"`
	ScheduleEnabled        bool    `json:"scheduleEnabled"`
	TargetFolderID         *int64  `json:"targetFolderId"`
	ResolvedTargetFolderID *int64  `json:"resolvedTargetFolderId"`
	LastRunAt              *string `json:"lastRunAt"`
	NextRunAt              *string `json:"nextRunAt"`
	Status                 string  `json:"status"`
	LastErrorCode          *string `json:"lastErrorCode"`
	CreatedAt              string  `json:"createdAt"`
}

// IngestionSources is the source list.
type IngestionSources struct {
	Items []IngestionSource
	Raw   json.RawMessage
}

// IngestionSourceSaved is the source after create, update or schedule change.
type IngestionSourceSaved struct {
	IngestionSource
	Raw json.RawMessage `json:"-"`
}

// IngestionSourceCreate is the source create request. Credentials and RootConfig are sent as JSON objects as is.
type IngestionSourceCreate struct {
	Type           string          `json:"type"`
	Name           string          `json:"name"`
	Credentials    json.RawMessage `json:"credentials"`
	RootConfig     json.RawMessage `json:"rootConfig,omitempty"`
	TargetFolderID *int64          `json:"targetFolderId,omitempty"`
}

// IngestionSourceUpdate is the source update request. Empty values are not sent, so the server keeps existing values.
// With ClearTargetFolder, targetFolderId is sent as null to revert to the automatic folder.
type IngestionSourceUpdate struct {
	Name              string
	Credentials       json.RawMessage
	RootConfig        json.RawMessage
	TargetFolderID    *int64
	ClearTargetFolder bool
}

func (u IngestionSourceUpdate) body() map[string]any {
	m := map[string]any{}
	if u.Name != "" {
		m["name"] = u.Name
	}
	if len(u.Credentials) > 0 {
		m["credentials"] = u.Credentials
	}
	if len(u.RootConfig) > 0 {
		m["rootConfig"] = u.RootConfig
	}
	if u.ClearTargetFolder {
		m["targetFolderId"] = nil
	} else if u.TargetFolderID != nil {
		m["targetFolderId"] = *u.TargetFolderID
	}
	return m
}

// IngestionBrowse is one level of a source's items. A NextCursor means there is a next page.
type IngestionBrowse struct {
	Items      []IngestionBrowseItem `json:"items"`
	NextCursor *string               `json:"nextCursor"`
	Raw        json.RawMessage       `json:"-"`
}

// IngestionBrowseItem is a single file or folder in the external source. ID is the connector's native id.
type IngestionBrowseItem struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	MimeType   string   `json:"mimeType"`
	Size       *float64 `json:"size"`
	IsFolder   bool     `json:"isFolder"`
	ModifiedAt string   `json:"modifiedAt"`
}

// IngestionItem is an item put into an ingestion job. Only fields in the server DTO are kept.
type IngestionItem struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	MimeType string   `json:"mimeType,omitempty"`
	Size     *float64 `json:"size,omitempty"`
}

// IngestionJobStarted is the result of creating or running an ingestion job. With AlreadyRunning, no new job was created and the running job was returned.
type IngestionJobStarted struct {
	JobID          int64           `json:"jobId"`
	UUID           string          `json:"uuid"`
	Status         string          `json:"status"`
	AlreadyRunning bool            `json:"alreadyRunning"`
	Raw            json.RawMessage `json:"-"`
}

// IngestionJob is a single ingestion job.
type IngestionJob struct {
	ID           int64   `json:"id"`
	UUID         string  `json:"uuid"`
	SourceID     int64   `json:"sourceId"`
	SourceName   *string `json:"sourceName"`
	Status       string  `json:"status"`
	RunMode      string  `json:"runMode"`
	TotalCount   int64   `json:"totalCount"`
	SuccessCount int64   `json:"successCount"`
	FailCount    int64   `json:"failCount"`
	SkippedCount int64   `json:"skippedCount"`
	CreatedAt    string  `json:"createdAt"`
	CompletedAt  *string `json:"completedAt"`
}

// IngestionJobDetail is a single job and the raw server response.
type IngestionJobDetail struct {
	IngestionJob
	Raw json.RawMessage `json:"-"`
}

// IngestionJobs is the job history.
type IngestionJobs struct {
	Items []IngestionJob
	Raw   json.RawMessage
}

// IngestionJobItem is a single item processed by a job (succeeded, failed or skipped).
type IngestionJobItem struct {
	ID           int64   `json:"id"`
	SourceItemID string  `json:"sourceItemId"`
	SourceName   *string `json:"sourceName"`
	Status       string  `json:"status"`
	ReasonCode   *string `json:"reasonCode"`
	DocumentID   *int64  `json:"documentId"`
	DocumentUUID *string `json:"documentUuid"`
	ProcessedAt  string  `json:"processedAt"`
}

// IngestionJobItems is the job item list.
type IngestionJobItems struct {
	Items []IngestionJobItem
	Raw   json.RawMessage
}

func ingestionPath(projectID, suffix string) string {
	return projectPath(projectID, "/ingestion"+suffix)
}

func ingestionSourcePath(projectID string, sourceID int64, suffix string) string {
	return ingestionPath(projectID, "/sources/"+strconv.FormatInt(sourceID, 10)+suffix)
}

func (c *Client) ingestionSourceResult(body []byte) (*IngestionSourceSaved, error) {
	var out IngestionSourceSaved
	if err := parseRaw(body, &out, &out.Raw, "ingestion source response"); err != nil {
		return nil, err
	}
	return &out, nil
}

func ingestionJobStarted(body []byte) (*IngestionJobStarted, error) {
	var out IngestionJobStarted
	if err := parseRaw(body, &out, &out.Raw, "ingestion job response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListIngestionSources lists the project's (not deleted) ingestion sources.
func (c *Client) ListIngestionSources(ctx context.Context, projectID string) (*IngestionSources, error) {
	var out IngestionSources
	if err := c.getRaw(ctx, ingestionPath(projectID, "/sources"), opIngestionSources, &out.Items, &out.Raw, "ingestion source list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateIngestionSource creates a source. The server checks the connection to the external source before saving.
func (c *Client) CreateIngestionSource(ctx context.Context, projectID string, in IngestionSourceCreate) (*IngestionSourceSaved, error) {
	body, err := c.postJSON(ctx, ingestionPath(projectID, "/sources"), opCreateIngestionSource, in)
	if err != nil {
		return nil, err
	}
	return c.ingestionSourceResult(body)
}

// UpdateIngestionSource changes a source's name, credentials, settings and target folder.
func (c *Client) UpdateIngestionSource(ctx context.Context, projectID string, sourceID int64, in IngestionSourceUpdate) (*IngestionSourceSaved, error) {
	body, err := c.patchJSON(ctx, ingestionSourcePath(projectID, sourceID, ""), opUpdateIngestionSource, in.body())
	if err != nil {
		return nil, err
	}
	return c.ingestionSourceResult(body)
}

// DeleteIngestionSource deletes a source (soft delete). Job history remains.
func (c *Client) DeleteIngestionSource(ctx context.Context, projectID string, sourceID int64) error {
	_, err := c.deleteJSON(ctx, ingestionSourcePath(projectID, sourceID, ""), opDeleteIngestionSource)
	return err
}

// BrowseIngestionSource views one level of a source. An empty parentID is the starting point, an empty cursor the first page.
func (c *Client) BrowseIngestionSource(ctx context.Context, projectID string, sourceID int64, parentID, cursor string) (*IngestionBrowse, error) {
	v := url.Values{}
	if parentID != "" {
		v.Set("parentId", parentID)
	}
	if cursor != "" {
		v.Set("cursor", cursor)
	}
	var out IngestionBrowse
	if err := c.getRaw(ctx, withQuery(ingestionSourcePath(projectID, sourceID, "/browse"), v), opBrowseIngestionSource, &out, &out.Raw, "ingestion source items"); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateIngestionSchedule turns scheduled ingestion on or off. An empty interval is sent as null (manual only).
func (c *Client) UpdateIngestionSchedule(ctx context.Context, projectID string, sourceID int64, interval string, enabled bool, targetFolderID *int64) (*IngestionSourceSaved, error) {
	m := map[string]any{"interval": nil, "enabled": enabled}
	if interval != "" {
		m["interval"] = interval
	}
	if targetFolderID != nil {
		m["targetFolderId"] = *targetFolderID
	}
	body, err := c.patchJSON(ctx, ingestionSourcePath(projectID, sourceID, "/schedule"), opIngestionSchedule, m)
	if err != nil {
		return nil, err
	}
	return c.ingestionSourceResult(body)
}

// RunIngestionNow ingests the whole source now. If a job is in progress, that job is returned.
func (c *Client) RunIngestionNow(ctx context.Context, projectID string, sourceID int64) (*IngestionJobStarted, error) {
	body, err := c.postJSON(ctx, ingestionSourcePath(projectID, sourceID, "/run-now"), opIngestionRunNow, nil)
	if err != nil {
		return nil, err
	}
	return ingestionJobStarted(body)
}

// CreateIngestionJob creates a job that ingests only the chosen items. If a job is in progress, that job is returned.
func (c *Client) CreateIngestionJob(ctx context.Context, projectID string, sourceID int64, items []IngestionItem, targetFolderID *int64) (*IngestionJobStarted, error) {
	payload := struct {
		SourceID       int64           `json:"sourceId"`
		SelectedItems  []IngestionItem `json:"selectedItems"`
		TargetFolderID *int64          `json:"targetFolderId,omitempty"`
	}{sourceID, items, targetFolderID}
	body, err := c.postJSON(ctx, ingestionPath(projectID, "/jobs"), opCreateIngestionJob, payload)
	if err != nil {
		return nil, err
	}
	return ingestionJobStarted(body)
}

// ListIngestionJobs returns the job history (newest first). Zero values are not sent.
func (c *Client) ListIngestionJobs(ctx context.Context, projectID string, sourceID int64, limit, offset int) (*IngestionJobs, error) {
	v := url.Values{}
	if sourceID > 0 {
		v.Set("sourceId", strconv.FormatInt(sourceID, 10))
	}
	if limit > 0 {
		v.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		v.Set("offset", strconv.Itoa(offset))
	}
	var out IngestionJobs
	if err := c.getRaw(ctx, withQuery(ingestionPath(projectID, "/jobs"), v), opIngestionJobs, &out.Items, &out.Raw, "ingestion job list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetIngestionJob returns a single job.
func (c *Client) GetIngestionJob(ctx context.Context, projectID string, jobID int64) (*IngestionJobDetail, error) {
	var out IngestionJobDetail
	path := ingestionPath(projectID, "/jobs/"+strconv.FormatInt(jobID, 10))
	if err := c.getRaw(ctx, path, opIngestionJob, &out, &out.Raw, "ingestion job"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListIngestionJobItems lists items processed by a job. Jobs that ran before this feature may have an empty list.
func (c *Client) ListIngestionJobItems(ctx context.Context, projectID string, jobID int64) (*IngestionJobItems, error) {
	var out IngestionJobItems
	path := ingestionPath(projectID, "/jobs/"+strconv.FormatInt(jobID, 10)+"/items")
	if err := c.getRaw(ctx, path, opIngestionJobItems, &out.Items, &out.Raw, "ingestion job items"); err != nil {
		return nil, err
	}
	return &out, nil
}

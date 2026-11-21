package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"golang.org/x/oauth2/google"
)

// BigQueryRepository implements Repository interface using BigQuery REST API.
type BigQueryRepository struct {
	projectID  string
	datasetID  string
	location   string
	client     *http.Client
	token      string
	tokenExpAt time.Time
	keyFile    string
}

// NewBigQueryRepository initializes a new BigQuery REST repository.
func NewBigQueryRepository(ctx context.Context, projectID, datasetID string, keyFile string) (*BigQueryRepository, error) {
	// Auto-detect key file if not specified
	if keyFile == "" {
		if _, err := os.Stat("gcp-bq-key.json"); err == nil {
			keyFile = "gcp-bq-key.json"
		} else if f := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"); f != "" {
			keyFile = f
		}
	}

	// Queries must be routed to the dataset's region; the REST API defaults
	// to the US multi-region and returns 404 for regional datasets otherwise.
	location := os.Getenv("BQ_LOCATION")
	if location == "" {
		location = "us-central1"
	}

	return &BigQueryRepository{
		projectID: projectID,
		datasetID: datasetID,
		location:  location,
		client:    &http.Client{Timeout: 15 * time.Second},
		keyFile:   keyFile,
	}, nil
}

// Close is a no-op for REST client.
func (r *BigQueryRepository) Close() error {
	return nil
}

// getAccessToken obtains an OAuth2 token with caching.
// Priority: cached token > GOOGLE_ACCESS_TOKEN env > service account key file > ADC > metadata server > gcloud CLI.
func (r *BigQueryRepository) getAccessToken(ctx context.Context) (string, error) {
	// 1. Return cached token if still valid (expire 5 min early)
	if r.token != "" && time.Now().Before(r.tokenExpAt) {
		return r.token, nil
	}

	// 2. Check explicit env var
	if token := getenv("GOOGLE_ACCESS_TOKEN", ""); token != "" {
		r.token = token
		r.tokenExpAt = time.Now().Add(50 * time.Minute)
		return token, nil
	}

	// 3. Try service account key file (gcp-bq-key.json or BQ_CREDENTIALS_PATH)
	if token, err := r.keyFileToken(ctx); err == nil {
		r.token = token
		r.tokenExpAt = time.Now().Add(50 * time.Minute)
		return token, nil
	}

	// 4. Try ADC (gcloud auth application-default login)
	if token, err := r.adcToken(ctx); err == nil {
		r.token = token
		r.tokenExpAt = time.Now().Add(50 * time.Minute)
		return token, nil
	}

	// 5. Try GCP metadata server (Cloud Run, GCE, GAE)
	if token, err := r.metadataToken(ctx); err == nil {
		r.token = token
		r.tokenExpAt = time.Now().Add(50 * time.Minute)
		return token, nil
	}

	// 6. Fallback: gcloud CLI
	if token, err := r.gcloudToken(ctx); err == nil {
		r.token = token
		r.tokenExpAt = time.Now().Add(50 * time.Minute)
		return token, nil
	}

	return "", fmt.Errorf("no valid credentials: set GOOGLE_ACCESS_TOKEN, place key file at gcp-bq-key.json, or run 'gcloud auth application-default login'")
}

func (r *BigQueryRepository) keyFileToken(ctx context.Context) (string, error) {
	if r.keyFile == "" {
		return "", fmt.Errorf("no key file path")
	}

	keyJSON, err := os.ReadFile(r.keyFile)
	if err != nil {
		return "", fmt.Errorf("read key file: %w", err)
	}
	if len(keyJSON) == 0 {
		return "", fmt.Errorf("key file %s is empty", r.keyFile)
	}

	cfg, err := google.JWTConfigFromJSON(keyJSON, "https://www.googleapis.com/auth/bigquery")
	if err != nil {
		return "", fmt.Errorf("parse key file: %w", err)
	}

	token, err := cfg.TokenSource(ctx).Token()
	if err != nil {
		return "", fmt.Errorf("get token from service account: %w", err)
	}
	return token.AccessToken, nil
}

func (r *BigQueryRepository) gcloudToken(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, "gcloud", "auth", "print-access-token")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("gcloud: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func (r *BigQueryRepository) adcToken(ctx context.Context) (string, error) {
	creds, err := google.FindDefaultCredentials(ctx, "https://www.googleapis.com/auth/bigquery")
	if err != nil {
		return "", fmt.Errorf("adc: %w", err)
	}
	token, err := creds.TokenSource.Token()
	if err != nil {
		return "", fmt.Errorf("adc token: %w", err)
	}
	return token.AccessToken, nil
}

func (r *BigQueryRepository) metadataToken(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET",
		"http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token?scopes=https://www.googleapis.com/auth/bigquery",
		nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Metadata-Flavor", "Google")

	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var result struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", err
	}
	if result.AccessToken == "" {
		return "", fmt.Errorf("empty token from metadata server")
	}
	return result.AccessToken, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func (r *BigQueryRepository) doREST(ctx context.Context, method, path string, body interface{}) ([]byte, error) {
	token, err := r.getAccessToken(ctx)
	if err != nil {
		return nil, err
	}

	url := fmt.Sprintf("https://bigquery.googleapis.com/bigquery/v2/projects/%s%s", r.projectID, path)
	if strings.HasPrefix(path, "/queries") {
		param := "location=" + r.location
		if strings.Contains(path, "?") {
			url += "&" + param
		} else {
			url += "?" + param
		}
	}

	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal body: %w", err)
		}
		bodyReader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("bigquery API error %d: %s", resp.StatusCode, string(respBody))
	}

	return respBody, nil
}

// ---------------------------------------------------------------------------
// Query helper
// ---------------------------------------------------------------------------

type queryRequest struct {
	Query         string `json:"query"`
	UseLegacySQL  bool   `json:"useLegacySql"`
	ParameterMode string `json:"parameterMode"`
	MaxResults    int    `json:"maxResults,omitempty"`
	TimeoutMs     int    `json:"timeoutMs,omitempty"`
}

type queryResponse struct {
	Kind         string `json:"kind"`
	JobComplete  bool   `json:"jobComplete"`
	JobReference *struct {
		JobID string `json:"jobId"`
	} `json:"jobReference,omitempty"`
	Schema *struct {
		Fields []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"fields"`
	} `json:"schema"`
	Rows []struct {
		F []struct {
			V interface{} `json:"v"`
		} `json:"f"`
	} `json:"rows"`
	TotalRows string `json:"totalRows"`
	PageToken string `json:"pageToken,omitempty"`
	Errors    []struct {
		Message string `json:"message"`
		Reason  string `json:"reason"`
	} `json:"errors,omitempty"`
}

// queryMaxResults caps rows per page. BigQuery paginates the remainder via pageToken.
const queryMaxResults = 10000

// queryTimeoutMs bounds how long BigQuery buffers a job before returning control.
const queryTimeoutMs = 30000

func (r *BigQueryRepository) runQuery(ctx context.Context, query string) (*queryResponse, error) {
	req := queryRequest{
		Query:         query,
		UseLegacySQL:  false,
		ParameterMode: "NAMED",
		MaxResults:    queryMaxResults,
		TimeoutMs:     queryTimeoutMs,
	}

	body, err := r.doREST(ctx, "POST", "/queries", req)
	if err != nil {
		return nil, err
	}

	var resp queryResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parse query response: %w", err)
	}
	if len(resp.Errors) > 0 {
		return nil, fmt.Errorf("query error: %s", resp.Errors[0].Message)
	}

	jobID := ""
	if resp.JobReference != nil {
		jobID = resp.JobReference.JobID
	}
	if jobID == "" {
		return &resp, nil
	}

	// Poll until the job reports completion so callers never see a partial result.
	for !resp.JobComplete {
		next, err := r.getQueryResults(ctx, jobID, "")
		if err != nil {
			return nil, err
		}
		if len(next.Errors) > 0 {
			return nil, fmt.Errorf("query error: %s", next.Errors[0].Message)
		}
		resp = *next
	}

	// Collect remaining pages so the full result set is returned.
	allRows := resp.Rows
	for resp.PageToken != "" {
		next, err := r.getQueryResults(ctx, jobID, resp.PageToken)
		if err != nil {
			return nil, err
		}
		allRows = append(allRows, next.Rows...)
		resp.PageToken = next.PageToken
	}
	resp.Rows = allRows
	return &resp, nil
}

// getQueryResults fetches a page of results for an already-started query job.
func (r *BigQueryRepository) getQueryResults(ctx context.Context, jobID, pageToken string) (*queryResponse, error) {
	path := fmt.Sprintf("/queries/%s?maxResults=%d&timeoutMs=%d", jobID, queryMaxResults, queryTimeoutMs)
	if pageToken != "" {
		path += "&pageToken=" + pageToken
	}

	body, err := r.doREST(ctx, "GET", path, nil)
	if err != nil {
		return nil, err
	}

	var resp queryResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parse query results: %w", err)
	}
	return &resp, nil
}

// ---------------------------------------------------------------------------
// Videos
// ---------------------------------------------------------------------------

// GetVideos fetches all videos ordered by created_at DESC.
func (r *BigQueryRepository) GetVideos(ctx context.Context) ([]Video, error) {
	query := fmt.Sprintf(
		`SELECT video_id, title, tags, created_at FROM %s.%s.videos ORDER BY created_at DESC`,
		fmt.Sprintf("`%s`", r.projectID), fmt.Sprintf("`%s`", r.datasetID),
	)
	// Use unquoted format for BigQuery SQL
	query = fmt.Sprintf(
		"SELECT video_id, title, tags, created_at FROM `%s.%s.videos` ORDER BY created_at DESC",
		r.projectID, r.datasetID,
	)

	resp, err := r.runQuery(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query videos: %w", err)
	}

	var videos []Video
	for _, row := range resp.Rows {
		if len(row.F) < 4 {
			continue
		}
		v := Video{
			AirtableRecordID: fmt.Sprintf("%v", row.F[0].V),
			ID:               fmt.Sprintf("%v", row.F[0].V),
			Title:            fmt.Sprintf("%v", row.F[1].V),
			CreatedAt:        parseBQTimestamp(fmt.Sprintf("%v", row.F[3].V)),
		}

		// Parse tags array
		if tagsArr, ok := row.F[2].V.([]interface{}); ok {
			for _, tag := range tagsArr {
				if m, ok := tag.(map[string]interface{}); ok {
					if v2, ok2 := m["v"]; ok2 {
						v.Tags = append(v.Tags, fmt.Sprintf("%v", v2))
					}
				}
			}
		}

		videos = append(videos, v)
	}

	sort.Slice(videos, func(i, j int) bool {
		return videos[i].CreatedAt > videos[j].CreatedAt
	})

	return videos, nil
}

func parseBQTimestamp(s string) int64 {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err == nil {
		return t.UnixMilli()
	}
	t, err = time.Parse("2006-01-02 15:04:05", s)
	if err == nil {
		return t.UnixMilli()
	}
	return time.Now().UnixMilli()
}

// AddVideo inserts a video using DML.
func (r *BigQueryRepository) AddVideo(ctx context.Context, v Video) (string, error) {
	ts := time.UnixMilli(v.CreatedAt).UTC().Format(time.RFC3339Nano)

	// Build tags array literal
	tagsLiteral := "[]"
	if len(v.Tags) > 0 {
		escaped := make([]string, len(v.Tags))
		for i, t := range v.Tags {
			escaped[i] = "'" + strings.ReplaceAll(t, "'", "\\'") + "'"
		}
		tagsLiteral = "[" + strings.Join(escaped, ", ") + "]"
	}

	query := fmt.Sprintf(
		"INSERT INTO `%s.%s.videos` (video_id, title, tags, created_at) VALUES ('%s', '%s', %s, TIMESTAMP('%s'))",
		r.projectID, r.datasetID,
		strings.ReplaceAll(v.ID, "'", "\\'"),
		strings.ReplaceAll(v.Title, "'", "\\'"),
		tagsLiteral,
		ts,
	)

	_, err := r.runQuery(ctx, query)
	if err != nil {
		return "", fmt.Errorf("insert video: %w", err)
	}
	return v.ID, nil
}

// UpdateVideo updates a video's title and tags using DML.
func (r *BigQueryRepository) UpdateVideo(ctx context.Context, videoID string, title string, tags []string) error {
	tagsLiteral := "[]"
	if len(tags) > 0 {
		escaped := make([]string, len(tags))
		for i, t := range tags {
			escaped[i] = "'" + strings.ReplaceAll(t, "'", "\\'") + "'"
		}
		tagsLiteral = "[" + strings.Join(escaped, ", ") + "]"
	}

	query := fmt.Sprintf(
		"UPDATE `%s.%s.videos` SET title = '%s', tags = %s WHERE video_id = '%s'",
		r.projectID, r.datasetID,
		strings.ReplaceAll(title, "'", "\\'"),
		tagsLiteral,
		strings.ReplaceAll(videoID, "'", "\\'"),
	)

	_, err := r.runQuery(ctx, query)
	if err != nil {
		return fmt.Errorf("update video: %w", err)
	}
	return nil
}

// DeleteVideo removes a video using DML.
func (r *BigQueryRepository) DeleteVideo(ctx context.Context, videoID string) error {
	query := fmt.Sprintf(
		"DELETE FROM `%s.%s.videos` WHERE video_id = '%s'",
		r.projectID, r.datasetID,
		strings.ReplaceAll(videoID, "'", "\\'"),
	)

	_, err := r.runQuery(ctx, query)
	if err != nil {
		return fmt.Errorf("delete video: %w", err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Tag Categories
// ---------------------------------------------------------------------------

// GetTagCategories fetches all tag-category mappings.
func (r *BigQueryRepository) GetTagCategories(ctx context.Context) ([]TagCategory, error) {
	query := fmt.Sprintf(
		"SELECT tag, category FROM `%s.%s.tag_categories` ORDER BY tag ASC",
		r.projectID, r.datasetID,
	)

	resp, err := r.runQuery(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query tag_categories: %w", err)
	}

	var categories []TagCategory
	for _, row := range resp.Rows {
		if len(row.F) < 2 {
			continue
		}
		categories = append(categories, TagCategory{
			AirtableRecordID: fmt.Sprintf("%v", row.F[0].V),
			Tag:              fmt.Sprintf("%v", row.F[0].V),
			Category:         fmt.Sprintf("%v", row.F[1].V),
		})
	}

	return categories, nil
}

// AddTagCategory creates a new tag-category mapping using MERGE (idempotent).
func (r *BigQueryRepository) AddTagCategory(ctx context.Context, tc TagCategory) (string, error) {
	query := fmt.Sprintf(
		"MERGE `%s.%s.tag_categories` t USING (SELECT '%s' AS tag, '%s' AS category) s ON t.tag = s.tag "+
			"WHEN MATCHED THEN UPDATE SET category = s.category "+
			"WHEN NOT MATCHED THEN INSERT (tag, category) VALUES (s.tag, s.category)",
		r.projectID, r.datasetID,
		strings.ReplaceAll(tc.Tag, "'", "\\'"),
		strings.ReplaceAll(tc.Category, "'", "\\'"),
	)

	_, err := r.runQuery(ctx, query)
	if err != nil {
		return "", fmt.Errorf("insert tag_category: %w", err)
	}
	return tc.Tag, nil
}

// UpdateTagCategory updates the category field using DML.
func (r *BigQueryRepository) UpdateTagCategory(ctx context.Context, tag string, category string) error {
	query := fmt.Sprintf(
		"UPDATE `%s.%s.tag_categories` SET category = '%s' WHERE tag = '%s'",
		r.projectID, r.datasetID,
		strings.ReplaceAll(category, "'", "\\'"),
		strings.ReplaceAll(tag, "'", "\\'"),
	)

	_, err := r.runQuery(ctx, query)
	if err != nil {
		return fmt.Errorf("update tag_category: %w", err)
	}
	return nil
}

// DeleteTagCategory removes a tag-category mapping using DML.
func (r *BigQueryRepository) DeleteTagCategory(ctx context.Context, tag string) error {
	query := fmt.Sprintf(
		"DELETE FROM `%s.%s.tag_categories` WHERE tag = '%s'",
		r.projectID, r.datasetID,
		strings.ReplaceAll(tag, "'", "\\'"),
	)

	_, err := r.runQuery(ctx, query)
	if err != nil {
		return fmt.Errorf("delete tag_category: %w", err)
	}
	return nil
}

// GetDistinctTags returns all unique tag names from the tag_categories table.
func (r *BigQueryRepository) GetDistinctTags(ctx context.Context) ([]string, error) {
	query := fmt.Sprintf(
		"SELECT DISTINCT tag FROM `%s.%s.tag_categories` ORDER BY tag ASC",
		r.projectID, r.datasetID,
	)

	resp, err := r.runQuery(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query distinct tags: %w", err)
	}

	var tags []string
	if resp == nil {
		return tags, nil
	}
	for _, row := range resp.Rows {
		if len(row.F) > 0 {
			tags = append(tags, fmt.Sprintf("%v", row.F[0].V))
		}
	}
	return tags, nil
}

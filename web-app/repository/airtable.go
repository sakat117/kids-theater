package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// AirtableRepository implements Repository interface for Airtable API.
type AirtableRepository struct {
	Token           string
	BaseID          string
	TableName       string
	MasterBaseID    string
	MasterTableName string
	HTTPClient      *http.Client
}

// NewAirtableRepository initializes a new Airtable repository wrapper.
func NewAirtableRepository(token, baseID, tableName, masterBaseID, masterTableName string) *AirtableRepository {
	return &AirtableRepository{
		Token:           token,
		BaseID:          baseID,
		TableName:       tableName,
		MasterBaseID:    masterBaseID,
		MasterTableName: masterTableName,
		HTTPClient:      &http.Client{Timeout: 15 * time.Second},
	}
}

type airtableResponse struct {
	Records []struct {
		ID     string                 `json:"id"`
		Fields map[string]interface{} `json:"fields"`
	} `json:"records"`
	Offset string `json:"offset"`
}

// Helper to safely parse tag array or comma-separated string
func parseTags(v interface{}) []string {
	if v == nil {
		return []string{}
	}
	if arr, ok := v.([]interface{}); ok {
		tags := make([]string, 0, len(arr))
		for _, val := range arr {
			if str, ok := val.(string); ok && str != "" {
				tags = append(tags, str)
			}
		}
		return tags
	}
	if str, ok := v.(string); ok {
		parts := strings.Split(str, ",")
		tags := make([]string, 0, len(parts))
		for _, part := range parts {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				tags = append(tags, trimmed)
			}
		}
		return tags
	}
	return []string{}
}

// Helper to safely parse Airtable string, array of strings, or object value
func safeString(v interface{}) string {
	if v == nil {
		return ""
	}
	if str, ok := v.(string); ok {
		return strings.TrimSpace(str)
	}
	if arr, ok := v.([]interface{}); ok && len(arr) > 0 {
		return safeString(arr[0])
	}
	if m, ok := v.(map[string]interface{}); ok {
		if name, exists := m["name"]; exists {
			return safeString(name)
		}
	}
	return strings.TrimSpace(fmt.Sprintf("%v", v))
}

// Helper to parse createdAt field (ISO string or timestamp number)
func parseCreatedAt(v interface{}) int64 {
	if v == nil {
		return time.Now().UnixMilli()
	}
	if num, ok := v.(float64); ok {
		return int64(num)
	}
	if str, ok := v.(string); ok {
		if t, err := time.Parse(time.RFC3339, str); err == nil {
			return t.UnixMilli()
		}
		// Fallback for custom layouts
		if t, err := time.Parse("2006-01-02 15:04:05", str); err == nil {
			return t.UnixMilli()
		}
	}
	return time.Now().UnixMilli()
}

func (r *AirtableRepository) doRequest(ctx context.Context, method, urlStr string, body interface{}) ([]byte, int, error) {
	var bodyReader io.Reader
	if body != nil {
		jsonBytes, err := json.Marshal(body)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to marshal request body: %w", err)
		}
		bodyReader = bytes.NewReader(jsonBytes)
	}

	req, err := http.NewRequestWithContext(ctx, method, urlStr, bodyReader)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+r.Token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.HTTPClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("failed to read response body: %w", err)
	}

	return respBody, resp.StatusCode, nil
}

// GetVideos fetches all videos from Airtable movie_list table.
func (r *AirtableRepository) GetVideos(ctx context.Context) ([]Video, error) {
	var videos []Video
	offset := ""
	baseURL := fmt.Sprintf("https://api.airtable.com/v0/%s/%s", r.BaseID, url.PathEscape(r.TableName))

	for {
		urlStr := baseURL
		if offset != "" {
			urlStr = fmt.Sprintf("%s?offset=%s", baseURL, url.QueryEscape(offset))
		}

		respBody, code, err := r.doRequest(ctx, "GET", urlStr, nil)
		if err != nil {
			return nil, err
		}
		if code != http.StatusOK {
			return nil, fmt.Errorf("airtable API error: status %d - %s", code, string(respBody))
		}

		var data airtableResponse
		if err := json.Unmarshal(respBody, &data); err != nil {
			return nil, fmt.Errorf("failed to unmarshal response: %w", err)
		}

		for _, record := range data.Records {
			idVal := safeString(record.Fields["id"])
			if idVal == "" {
				continue // Must have YouTube video ID
			}
			titleVal := safeString(record.Fields["title"])
			if titleVal == "" {
				titleVal = "無題の動画"
			}
			videos = append(videos, Video{
				AirtableRecordID: record.ID,
				ID:               idVal,
				Title:            titleVal,
				Tags:             parseTags(record.Fields["tags"]),
				CreatedAt:        parseCreatedAt(record.Fields["createdAt"]),
			})
		}

		offset = data.Offset
		if offset == "" {
			break
		}
	}

	// Sort by createdAt descending
	for i := 0; i < len(videos)/2; i++ {
		j := len(videos) - 1 - i
		videos[i], videos[j] = videos[j], videos[i]
	}

	return videos, nil
}

// AddVideo inserts a video into the Airtable movie_list table.
func (r *AirtableRepository) AddVideo(ctx context.Context, v Video) (string, error) {
	urlStr := fmt.Sprintf("https://api.airtable.com/v0/%s/%s", r.BaseID, url.PathEscape(r.TableName))

	createdAtStr := time.UnixMilli(v.CreatedAt).UTC().Format(time.RFC3339)

	payload := map[string]interface{}{
		"fields": map[string]interface{}{
			"id":        v.ID,
			"title":     v.Title,
			"tags":      v.Tags,
			"createdAt": createdAtStr,
		},
		"typecast": true,
	}

	respBody, code, err := r.doRequest(ctx, "POST", urlStr, payload)
	if err != nil {
		return "", err
	}
	if code != http.StatusOK && code != http.StatusCreated {
		return "", fmt.Errorf("airtable API create failed: status %d - %s", code, string(respBody))
	}

	var result struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("failed to parse create response: %w", err)
	}

	return result.ID, nil
}

// UpdateVideo patches the fields of an existing video in Airtable.
func (r *AirtableRepository) UpdateVideo(ctx context.Context, airtableRecordID string, title string, tags []string) error {
	urlStr := fmt.Sprintf("https://api.airtable.com/v0/%s/%s/%s", r.BaseID, url.PathEscape(r.TableName), airtableRecordID)

	payload := map[string]interface{}{
		"fields": map[string]interface{}{
			"title": title,
			"tags":  tags,
		},
		"typecast": true,
	}

	respBody, code, err := r.doRequest(ctx, "PATCH", urlStr, payload)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("airtable API update failed: status %d - %s", code, string(respBody))
	}

	return nil
}

// DeleteVideo removes a video from Airtable.
func (r *AirtableRepository) DeleteVideo(ctx context.Context, airtableRecordID string) error {
	urlStr := fmt.Sprintf("https://api.airtable.com/v0/%s/%s/%s", r.BaseID, url.PathEscape(r.TableName), airtableRecordID)

	respBody, code, err := r.doRequest(ctx, "DELETE", urlStr, nil)
	if err != nil {
		return err
	}
	if code != http.StatusOK && code != http.StatusNotFound {
		return fmt.Errorf("airtable API delete failed: status %d - %s", code, string(respBody))
	}

	return nil
}

// GetTagCategories fetches all tag-category mappings from Airtable master table.
func (r *AirtableRepository) GetTagCategories(ctx context.Context) ([]TagCategory, error) {
	var categories []TagCategory
	offset := ""
	baseURL := fmt.Sprintf("https://api.airtable.com/v0/%s/%s", r.MasterBaseID, url.PathEscape(r.MasterTableName))

	for {
		urlStr := baseURL
		if offset != "" {
			urlStr = fmt.Sprintf("%s?offset=%s", baseURL, url.QueryEscape(offset))
		}

		respBody, code, err := r.doRequest(ctx, "GET", urlStr, nil)
		if err != nil {
			return nil, err
		}
		if code != http.StatusOK {
			return nil, fmt.Errorf("airtable API error (master): status %d - %s", code, string(respBody))
		}

		var data airtableResponse
		if err := json.Unmarshal(respBody, &data); err != nil {
			return nil, fmt.Errorf("failed to unmarshal response (master): %w", err)
		}

		for _, record := range data.Records {
			tagVal := safeString(record.Fields["tag"])
			catVal := safeString(record.Fields["category"])
			if tagVal == "" && catVal == "" {
				continue
			}
			categories = append(categories, TagCategory{
				AirtableRecordID: record.ID,
				Tag:              tagVal,
				Category:         catVal,
			})
		}

		offset = data.Offset
		if offset == "" {
			break
		}
	}

	return categories, nil
}

// AddTagCategory creates a new tag-category mapping in Airtable master table.
func (r *AirtableRepository) AddTagCategory(ctx context.Context, tc TagCategory) (string, error) {
	urlStr := fmt.Sprintf("https://api.airtable.com/v0/%s/%s", r.MasterBaseID, url.PathEscape(r.MasterTableName))

	payload := map[string]interface{}{
		"fields": map[string]interface{}{
			"tag":      tc.Tag,
			"category": tc.Category,
		},
		"typecast": true,
	}

	respBody, code, err := r.doRequest(ctx, "POST", urlStr, payload)
	if err != nil {
		return "", err
	}
	if code != http.StatusOK && code != http.StatusCreated {
		return "", fmt.Errorf("airtable API master create failed: status %d - %s", code, string(respBody))
	}

	var result struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("failed to parse master create response: %w", err)
	}

	return result.ID, nil
}

// UpdateTagCategory updates the category field of an existing mapping.
func (r *AirtableRepository) UpdateTagCategory(ctx context.Context, airtableRecordID string, category string) error {
	urlStr := fmt.Sprintf("https://api.airtable.com/v0/%s/%s/%s", r.MasterBaseID, url.PathEscape(r.MasterTableName), airtableRecordID)

	payload := map[string]interface{}{
		"fields": map[string]interface{}{
			"category": category,
		},
		"typecast": true,
	}

	respBody, code, err := r.doRequest(ctx, "PATCH", urlStr, payload)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("airtable API master update failed: status %d - %s", code, string(respBody))
	}

	return nil
}

// DeleteTagCategory removes a tag-category mapping from the master table.
func (r *AirtableRepository) DeleteTagCategory(ctx context.Context, airtableRecordID string) error {
	urlStr := fmt.Sprintf("https://api.airtable.com/v0/%s/%s/%s", r.MasterBaseID, url.PathEscape(r.MasterTableName), airtableRecordID)

	respBody, code, err := r.doRequest(ctx, "DELETE", urlStr, nil)
	if err != nil {
		return err
	}
	if code != http.StatusOK && code != http.StatusNotFound {
		return fmt.Errorf("airtable API master delete failed: status %d - %s", code, string(respBody))
	}

	return nil
}

// GetDistinctTags returns all unique tag names from the master table.
func (r *AirtableRepository) GetDistinctTags(ctx context.Context) ([]string, error) {
	categories, err := r.GetTagCategories(ctx)
	if err != nil {
		return nil, err
	}
	tagSet := make(map[string]bool)
	for _, c := range categories {
		if c.Tag != "" {
			tagSet[c.Tag] = true
		}
	}
	tags := make([]string, 0, len(tagSet))
	for t := range tagSet {
		tags = append(tags, t)
	}
	sort.Strings(tags)
	return tags, nil
}

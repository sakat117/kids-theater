package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/option"
)

// Collections in Firestore. Document IDs mirror the natural keys:
// videos/<youtube_id> and tag_categories/<tag>.
const (
	firestoreVideosCollection  = "videos"
	firestoreTagCatsCollection = "tag_categories"
)

// ErrProjectNotConfigured is returned when no Firestore project ID is configured
// in local desktop mode, allowing the app to run purely offline via IndexedDB.
var ErrProjectNotConfigured = errors.New("FIRESTORE_PROJECT_ID is not configured")

// FirestoreRepository implements the Repository interface using Cloud Firestore.
// The dataset is small and key-oriented, so point reads/writes on document IDs
// are the ideal access pattern here.
type FirestoreRepository struct {
	projectID string
	client    *firestore.Client
}

// firestoreVideoDoc is the on-disk shape of a video document.
type firestoreVideoDoc struct {
	VideoID   string   `firestore:"videoId"`
	Title     string   `firestore:"title"`
	Tags      []string `firestore:"tags"`
	CreatedAt int64    `firestore:"createdAt"` // Unix milliseconds
}

// firestoreTagCategoryDoc is the on-disk shape of a tag category document.
type firestoreTagCategoryDoc struct {
	Category string `firestore:"category"`
}

// LoadLocalEnvFiles populates unset environment variables from optional local
// .env / config.env files so desktop and CLI launches work without hardcoding
// project identifiers in the repository. Real environment variables always win.
func LoadLocalEnvFiles() {
	var candidates []string
	candidates = append(candidates, ".env")
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), ".env"))
	}
	if cfgDir, err := os.UserConfigDir(); err == nil {
		candidates = append(candidates,
			filepath.Join(cfgDir, "kids-theater", "config.env"),
			filepath.Join(cfgDir, "kids-theater", "ingest.env"),
		)
	}

	for _, path := range candidates {
		buf, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, line := range bytes.Split(buf, []byte("\n")) {
			line = bytes.TrimSpace(line)
			if len(line) == 0 || line[0] == '#' {
				continue
			}
			key, val, ok := bytes.Cut(line, []byte("="))
			if !ok {
				continue
			}
			k := strings.TrimSpace(string(key))
			if k == "" || os.Getenv(k) != "" {
				continue
			}
			v := strings.Trim(strings.TrimSpace(string(val)), `"'`)
			_ = os.Setenv(k, v)
		}
	}
}

// ResolveProjectID determines the Firestore GCP project ID without relying on
// any hardcoded personal project ID. When allowCloudAutoDetect is false (local
// desktop app), Firestore is only enabled if explicitly configured via env/key
// file/emulator so offline users never hit an unrelated gcloud project.
func ResolveProjectID(explicit string, allowCloudAutoDetect bool) string {
	LoadLocalEnvFiles()

	if p := strings.TrimSpace(explicit); p != "" {
		return p
	}
	if p := strings.TrimSpace(os.Getenv("FIRESTORE_PROJECT_ID")); p != "" {
		return p
	}
	if keyFile := explicitFirestoreKeyFile(); keyFile != "" {
		if p := readProjectIDFromCredentialsFile(keyFile); p != "" {
			return p
		}
	}
	if os.Getenv("FIRESTORE_EMULATOR_HOST") != "" {
		return "demo-kids-theater"
	}
	if allowCloudAutoDetect {
		for _, envKey := range []string{"GOOGLE_CLOUD_PROJECT", "GCLOUD_PROJECT", "GCP_PROJECT"} {
			if p := strings.TrimSpace(os.Getenv(envKey)); p != "" {
				return p
			}
		}
		if keyFile := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"); keyFile != "" {
			if p := readProjectIDFromCredentialsFile(keyFile); p != "" {
				return p
			}
		}
		return firestore.DetectProjectID
	}
	return ""
}

// NewFirestoreRepository connects to Firestore (native mode).
//
// Credential priority: FIRESTORE_CREDENTIALS_PATH > gcp-bq-key.json >
// GOOGLE_APPLICATION_CREDENTIALS / ADC > metadata server (Cloud Run).
// FIRESTORE_EMULATOR_HOST is honoured automatically by the SDK for local dev.
func NewFirestoreRepository(ctx context.Context, projectID string) (*FirestoreRepository, error) {
	LoadLocalEnvFiles()
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		projectID = ResolveProjectID("", false)
	}
	if projectID == "" {
		return nil, ErrProjectNotConfigured
	}

	var opts []option.ClientOption
	if keyFile := firestoreKeyFile(); keyFile != "" {
		opts = append(opts, option.WithCredentialsFile(keyFile))
	}

	client, err := firestore.NewClient(ctx, projectID, opts...)
	if err != nil {
		return nil, fmt.Errorf("create firestore client: %w", err)
	}

	return &FirestoreRepository{projectID: projectID, client: client}, nil
}

func explicitFirestoreKeyFile() string {
	for _, p := range []string{
		os.Getenv("FIRESTORE_CREDENTIALS_PATH"),
		"gcp-bq-key.json",
	} {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// firestoreKeyFile picks an explicit service-account key file if one exists.
func firestoreKeyFile() string {
	if p := explicitFirestoreKeyFile(); p != "" {
		return p
	}
	if p := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func readProjectIDFromCredentialsFile(path string) string {
	buf, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var payload struct {
		ProjectID      string `json:"project_id"`
		QuotaProjectID string `json:"quota_project_id"`
	}
	if err := json.Unmarshal(buf, &payload); err != nil {
		return ""
	}
	if p := strings.TrimSpace(payload.ProjectID); p != "" {
		return p
	}
	return strings.TrimSpace(payload.QuotaProjectID)
}

// Close releases the gRPC connection.
func (r *FirestoreRepository) Close() error {
	return r.client.Close()
}

// ---------------------------------------------------------------------------
// Videos
// ---------------------------------------------------------------------------

// GetVideos fetches all videos sorted by createdAt DESC.
func (r *FirestoreRepository) GetVideos(ctx context.Context) ([]Video, error) {
	docs, err := r.client.Collection(firestoreVideosCollection).Documents(ctx).GetAll()
	if err != nil {
		return nil, fmt.Errorf("list videos: %w", err)
	}

	videos := make([]Video, 0, len(docs))
	for _, doc := range docs {
		var d firestoreVideoDoc
		if err := doc.DataTo(&d); err != nil {
			return nil, fmt.Errorf("parse video %s: %w", doc.Ref.ID, err)
		}
		if d.VideoID == "" {
			d.VideoID = doc.Ref.ID
		}
		videos = append(videos, Video{
			ID:        d.VideoID,
			Title:     d.Title,
			Tags:      d.Tags,
			CreatedAt: d.CreatedAt,
		})
	}

	sort.Slice(videos, func(i, j int) bool {
		return videos[i].CreatedAt > videos[j].CreatedAt
	})
	return videos, nil
}

// AddVideo writes a video document keyed by the YouTube ID.
func (r *FirestoreRepository) AddVideo(ctx context.Context, v Video) (string, error) {
	doc := firestoreVideoDoc{
		VideoID:   v.ID,
		Title:     v.Title,
		Tags:      v.Tags,
		CreatedAt: v.CreatedAt,
	}
	if doc.CreatedAt == 0 {
		doc.CreatedAt = time.Now().UnixMilli()
	}
	if _, err := r.client.Collection(firestoreVideosCollection).Doc(v.ID).Set(ctx, doc); err != nil {
		return "", fmt.Errorf("add video %s: %w", v.ID, err)
	}
	return v.ID, nil
}

// UpdateVideo updates a video's title and tags by YouTube ID.
func (r *FirestoreRepository) UpdateVideo(ctx context.Context, videoID string, title string, tags []string) error {
	updates := []firestore.Update{
		{Path: "title", Value: title},
		{Path: "tags", Value: tags},
	}
	if _, err := r.client.Collection(firestoreVideosCollection).Doc(videoID).Update(ctx, updates); err != nil {
		return fmt.Errorf("update video %s: %w", videoID, err)
	}
	return nil
}

// DeleteVideo removes a video document by YouTube ID.
func (r *FirestoreRepository) DeleteVideo(ctx context.Context, videoID string) error {
	if _, err := r.client.Collection(firestoreVideosCollection).Doc(videoID).Delete(ctx); err != nil {
		return fmt.Errorf("delete video %s: %w", videoID, err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Tag Categories
// ---------------------------------------------------------------------------

// GetTagCategories fetches all tag-category mappings sorted by tag ASC.
func (r *FirestoreRepository) GetTagCategories(ctx context.Context) ([]TagCategory, error) {
	docs, err := r.client.Collection(firestoreTagCatsCollection).Documents(ctx).GetAll()
	if err != nil {
		return nil, fmt.Errorf("list tag categories: %w", err)
	}

	categories := make([]TagCategory, 0, len(docs))
	for _, doc := range docs {
		var d firestoreTagCategoryDoc
		if err := doc.DataTo(&d); err != nil {
			return nil, fmt.Errorf("parse tag category %s: %w", doc.Ref.ID, err)
		}
		categories = append(categories, TagCategory{
			Tag:      doc.Ref.ID,
			Category: d.Category,
		})
	}

	sort.Slice(categories, func(i, j int) bool {
		return categories[i].Tag < categories[j].Tag
	})
	return categories, nil
}

// AddTagCategory upserts a tag-category mapping keyed by the tag name.
func (r *FirestoreRepository) AddTagCategory(ctx context.Context, tc TagCategory) (string, error) {
	doc := firestoreTagCategoryDoc{Category: tc.Category}
	if _, err := r.client.Collection(firestoreTagCatsCollection).Doc(tc.Tag).Set(ctx, doc); err != nil {
		return "", fmt.Errorf("add tag category %s: %w", tc.Tag, err)
	}
	return tc.Tag, nil
}

// UpdateTagCategory updates the category field for a tag.
func (r *FirestoreRepository) UpdateTagCategory(ctx context.Context, tag string, category string) error {
	updates := []firestore.Update{
		{Path: "category", Value: category},
	}
	if _, err := r.client.Collection(firestoreTagCatsCollection).Doc(tag).Update(ctx, updates); err != nil {
		return fmt.Errorf("update tag category %s: %w", tag, err)
	}
	return nil
}

// DeleteTagCategory removes a tag-category mapping by tag name.
func (r *FirestoreRepository) DeleteTagCategory(ctx context.Context, tag string) error {
	if _, err := r.client.Collection(firestoreTagCatsCollection).Doc(tag).Delete(ctx); err != nil {
		return fmt.Errorf("delete tag category %s: %w", tag, err)
	}
	return nil
}

// GetDistinctTags returns all tag names in the tag_categories collection.
func (r *FirestoreRepository) GetDistinctTags(ctx context.Context) ([]string, error) {
	cats, err := r.GetTagCategories(ctx)
	if err != nil {
		return nil, err
	}
	tags := make([]string, 0, len(cats))
	for _, c := range cats {
		tags = append(tags, c.Tag)
	}
	return tags, nil
}

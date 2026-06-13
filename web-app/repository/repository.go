package repository

import "context"

// Video represents a YouTube video item in our portal.
type Video struct {
	AirtableRecordID string   `json:"airtableRecordId,omitempty"`
	ID               string   `json:"id"`        // YouTube 11-char ID
	Title            string   `json:"title"`     // Video title
	Tags             []string `json:"tags"`      // Tags list
	CreatedAt        int64    `json:"createdAt"` // Unix millisecond timestamp
}

// TagCategory represents tag-to-category mapping master data.
type TagCategory struct {
	AirtableRecordID string `json:"airtableRecordId,omitempty"`
	Tag              string `json:"tag"`      // e.g., "サンプル"
	Category         string `json:"category"` // e.g., "べんきょう"
}

// Repository defines operations for videos and tag categories.
type Repository interface {
	GetVideos(ctx context.Context) ([]Video, error)
	AddVideo(ctx context.Context, v Video) (string, error)
	UpdateVideo(ctx context.Context, airtableRecordID string, title string, tags []string) error
	DeleteVideo(ctx context.Context, airtableRecordID string) error

	GetTagCategories(ctx context.Context) ([]TagCategory, error)
	AddTagCategory(ctx context.Context, tc TagCategory) (string, error)
	UpdateTagCategory(ctx context.Context, airtableRecordID string, category string) error
	DeleteTagCategory(ctx context.Context, airtableRecordID string) error

	// GetDistinctTags returns all unique tag names from the tag categories master.
	GetDistinctTags(ctx context.Context) ([]string, error)
}

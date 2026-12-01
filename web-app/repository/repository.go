package repository

import "context"

// Video represents a YouTube video item in our portal.
type Video struct {
	ID        string   `json:"id"`        // YouTube 11-char ID
	Title     string   `json:"title"`     // Video title
	Tags      []string `json:"tags"`      // Tags list
	CreatedAt int64    `json:"createdAt"` // Unix millisecond timestamp
}

// TagCategory represents tag-to-category mapping master data.
type TagCategory struct {
	Tag      string `json:"tag"`      // e.g., "サンプル"
	Category string `json:"category"` // e.g., "べんきょう"
}

// Repository defines operations for videos and tag categories.
type Repository interface {
	GetVideos(ctx context.Context) ([]Video, error)
	AddVideo(ctx context.Context, v Video) (string, error)
	UpdateVideo(ctx context.Context, id string, title string, tags []string) error
	DeleteVideo(ctx context.Context, id string) error

	GetTagCategories(ctx context.Context) ([]TagCategory, error)
	AddTagCategory(ctx context.Context, tc TagCategory) (string, error)
	UpdateTagCategory(ctx context.Context, tag string, category string) error
	DeleteTagCategory(ctx context.Context, tag string) error

	// GetDistinctTags returns all unique tag names from the tag categories master.
	GetDistinctTags(ctx context.Context) ([]string, error)
}

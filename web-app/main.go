package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"kids-theater/web-app/repository"
)

//go:embed static
var staticFS embed.FS

//go:embed templates
var templatesFS embed.FS

// CategoryRowData bundles category mapping with unique categories list for dropdown rendering
type CategoryRowData struct {
	repository.TagCategory
	UniqueCategories []string
}

var (
	tmpl *template.Template
	repo repository.Repository
)

// Default credentials found in the codebase
const (
	defaultToken           = "REDACTED_AIRTABLE_PAT"
	defaultBaseID          = "appREDACTED_MOVIES"
	defaultTableName       = "movie_list"
	defaultMasterBaseID    = "appREDACTED_MASTER"
	defaultMasterTableName = "tag_master"

	defaultBQProject = "your-gcp-project-id"
	defaultBQDataset = "kids_theater"
)

func init() {
	// Parse templates
	var err error
	tmpl, err = template.ParseFS(templatesFS, "templates/index.html", "templates/videos.html", "templates/categories.html")
	if err != nil {
		log.Fatalf("Failed to parse templates: %v", err)
	}

	ctx := context.Background()

	// Choose backend: BigQuery (default) or Airtable
	backend := os.Getenv("BACKEND")
	if backend == "" {
		backend = "bigquery" // Default to BigQuery
	}

	switch backend {
	case "airtable":
		initAirtableRepo()
	case "bigquery":
		initBigQueryRepo(ctx)
	default:
		log.Fatalf("Unknown BACKEND: %s (expected 'airtable' or 'bigquery')", backend)
	}
}

func initAirtableRepo() {
	token := os.Getenv("AIRTABLE_TOKEN")
	if token == "" {
		token = defaultToken
	}
	baseID := os.Getenv("AIRTABLE_BASE_ID")
	if baseID == "" {
		baseID = defaultBaseID
	}
	tableName := os.Getenv("AIRTABLE_TABLE_NAME")
	if tableName == "" {
		tableName = defaultTableName
	}
	masterBaseID := os.Getenv("AIRTABLE_MASTER_BASE_ID")
	if masterBaseID == "" {
		if os.Getenv("AIRTABLE_BASE_ID") != "" {
			masterBaseID = baseID
		} else {
			masterBaseID = defaultMasterBaseID
		}
	}
	masterTableName := os.Getenv("AIRTABLE_MASTER_TABLE_NAME")
	if masterTableName == "" {
		masterTableName = defaultMasterTableName
	}

	log.Printf("Connecting to Airtable base: %s, master base: %s", baseID, masterBaseID)
	repo = repository.NewAirtableRepository(token, baseID, tableName, masterBaseID, masterTableName)
}

func initBigQueryRepo(ctx context.Context) {
	projectID := os.Getenv("BQ_PROJECT_ID")
	if projectID == "" {
		projectID = defaultBQProject
	}
	datasetID := os.Getenv("BQ_DATASET_ID")
	if datasetID == "" {
		datasetID = defaultBQDataset
	}
	credentialsPath := os.Getenv("BQ_CREDENTIALS_PATH") // optional

	bqRepo, err := repository.NewBigQueryRepository(ctx, projectID, datasetID, credentialsPath)
	if err != nil {
		log.Fatalf("Failed to create BigQuery repository: %v", err)
	}

	log.Printf("Connected to BigQuery: %s.%s", projectID, datasetID)
	repo = bqRepo
}

func main() {
	// Static files routing (serves static/style.css from embedded file system)
	http.Handle("GET /static/", http.FileServer(http.FS(staticFS)))

	// Main web routing
	http.HandleFunc("GET /", handleIndex)
	http.HandleFunc("GET /tab/videos", handleTabVideos)
	http.HandleFunc("GET /tab/categories", handleTabCategories)

	// Videos CRUD
	http.HandleFunc("POST /videos", handleAddVideo)
	http.HandleFunc("DELETE /videos/{id}", handleDeleteVideo)
	http.HandleFunc("GET /videos/search", handleSearchVideos)

	// Categories CRUD
	http.HandleFunc("POST /categories", handleAddCategory)
	http.HandleFunc("PATCH /categories/{id}", handlePatchCategory)
	http.HandleFunc("DELETE /categories/{id}", handleDeleteCategory)

	// Tags API (distinct list from master, auto-add new tags)
	http.HandleFunc("GET /tags/list", handleTagsList)
	http.HandleFunc("POST /tags", handleAddTag)

	// Port configuration
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("Server listening on port %s", port)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatalf("Server failed to start: %v", err)
	}
}

// GET / - Serves index.html layout
func handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if err := tmpl.ExecuteTemplate(w, "index.html", nil); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// GET /tab/videos - Fetches and renders videos.html tab content
func handleTabVideos(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Parallelize independent queries
	type videosResult struct {
		videos []repository.Video
		err    error
	}
	type tagsResult struct {
		tags []string
		err  error
	}

	videosCh := make(chan videosResult, 1)
	tagsCh := make(chan tagsResult, 1)

	go func() {
		v, err := repo.GetVideos(ctx)
		videosCh <- videosResult{v, err}
	}()
	go func() {
		t, err := repo.GetDistinctTags(ctx)
		tagsCh <- tagsResult{t, err}
	}()

	vr := <-videosCh
	if vr.err != nil {
		log.Printf("Error fetching videos: %v", vr.err)
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(fmt.Sprintf(`<div class="alert alert-error">動画の読み込みに失敗しました: %v</div>`, vr.err)))
		return
	}

	tr := <-tagsCh
	distinctTags := tr.tags
	if tr.err != nil {
		log.Printf("Error fetching distinct tags: %v", tr.err)
		distinctTags = []string{}
	}

	data := struct {
		Videos       []repository.Video
		DistinctTags []string
	}{
		Videos:       vr.videos,
		DistinctTags: distinctTags,
	}

	if err := tmpl.ExecuteTemplate(w, "videos.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// GET /tab/categories - Fetches and renders categories.html tab content
func handleTabCategories(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	categories, err := repo.GetTagCategories(ctx)
	if err != nil {
		log.Printf("Error fetching categories: %v", err)
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(fmt.Sprintf(`<div class="alert alert-error">大分類マスタの読み込みに失敗しました: %v</div>`, err)))
		return
	}

	uniqueCats := make(map[string]bool)
	for _, c := range categories {
		if c.Category != "" {
			uniqueCats[c.Category] = true
		}
	}
	// Fallback to defaults if empty
	if len(uniqueCats) == 0 {
		uniqueCats["おんがく"] = true
		uniqueCats["アニメ"] = true
		uniqueCats["べんきょう"] = true
		uniqueCats["えいご"] = true
		uniqueCats["その他"] = true
	}
	var uniqueCatList []string
	for cat := range uniqueCats {
		uniqueCatList = append(uniqueCatList, cat)
	}
	sort.Strings(uniqueCatList)

	rowDataList := make([]CategoryRowData, len(categories))
	for i, cat := range categories {
		rowDataList[i] = CategoryRowData{
			TagCategory:      cat,
			UniqueCategories: uniqueCatList,
		}
	}

	data := struct {
		Categories       []CategoryRowData
		UniqueCategories []string
	}{
		Categories:       rowDataList,
		UniqueCategories: uniqueCatList,
	}

	if err := tmpl.ExecuteTemplate(w, "categories.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// POST /videos - Registers a new video
func handleAddVideo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form data", http.StatusBadRequest)
		return
	}

	urlOrID := r.FormValue("url")
	title := r.FormValue("title")
	tagsRaw := r.FormValue("tags")

	videoID := extractVideoID(urlOrID)
	if videoID == "" {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<div class="alert alert-error" style="margin-top: 10px;">YouTubeのURLまたは動画IDが正しくありません</div>`))
		return
	}

	// Try fetching title from YouTube if left blank
	if title == "" {
		title = fetchVideoTitle(videoID)
		if title == "" {
			title = "無題の動画"
		}
	}

	// Parse tags
	var tags []string
	for _, t := range strings.Split(tagsRaw, ",") {
		trimmed := strings.TrimSpace(t)
		if trimmed != "" {
			tags = append(tags, trimmed)
		}
	}

	// Auto-add new tags to master table (tag_categories)
	existingTags, err := repo.GetDistinctTags(ctx)
	if err == nil {
		existingTagSet := make(map[string]bool, len(existingTags))
		for _, t := range existingTags {
			existingTagSet[t] = true
		}
		for _, t := range tags {
			if !existingTagSet[t] {
				// Add to master with default category "その他"
				repo.AddTagCategory(ctx, repository.TagCategory{
					Tag:      t,
					Category: "その他",
				})
			}
		}
	}

	v := repository.Video{
		ID:        videoID,
		Title:     title,
		Tags:      tags,
		CreatedAt: time.Now().UnixMilli(),
	}

	recordID, err := repo.AddVideo(ctx, v)
	if err != nil {
		log.Printf("Error adding video to backend: %v", err)
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(fmt.Sprintf(`<div class="alert alert-error" style="margin-top: 10px;">追加に失敗しました: %v</div>`, err)))
		return
	}

	v.AirtableRecordID = recordID

	// Return rendered new video element (and trigger a dynamic update)
	w.Header().Set("Content-Type", "text/html")
	if err := tmpl.ExecuteTemplate(w, "video-item", v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// DELETE /videos/{id} - Deletes a video
func handleDeleteVideo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	recordID := r.PathValue("id")
	if recordID == "" {
		http.Error(w, "Missing video record ID", http.StatusBadRequest)
		return
	}

	if err := repo.DeleteVideo(ctx, recordID); err != nil {
		log.Printf("Error deleting video from backend: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// GET /videos/search - Search matching videos
func handleSearchVideos(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))

	videos, err := repo.GetVideos(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html")

	var matchedCount int
	for _, v := range videos {
		match := false
		if query == "" {
			match = true
		} else {
			if strings.Contains(strings.ToLower(v.Title), query) || strings.Contains(strings.ToLower(v.ID), query) {
				match = true
			} else {
				for _, t := range v.Tags {
					if strings.Contains(strings.ToLower(t), query) {
						match = true
						break
					}
				}
			}
		}

		if match {
			matchedCount++
			if err := tmpl.ExecuteTemplate(w, "video-item", v); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
	}

	if matchedCount == 0 {
		w.Write([]byte(`<div class="text-muted" style="text-align: center; padding: 20px;">一致する動画がありません。</div>`))
	}
}

// POST /categories - Adds a tag-category mapping
func handleAddCategory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form data", http.StatusBadRequest)
		return
	}

	tag := strings.TrimSpace(r.FormValue("tag"))
	category := r.FormValue("category")

	if tag == "" || category == "" {
		http.Error(w, "Tag and Category are required", http.StatusBadRequest)
		return
	}

	tc := repository.TagCategory{
		Tag:      tag,
		Category: category,
	}

	recordID, err := repo.AddTagCategory(ctx, tc)
	if err != nil {
		log.Printf("Error adding category to backend: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	tc.AirtableRecordID = recordID

	// Fetch all categories to collect unique list of categories for the select options of the new row
	categories, _ := repo.GetTagCategories(ctx)
	uniqueCats := make(map[string]bool)
	if category != "" {
		uniqueCats[category] = true
	}
	for _, c := range categories {
		if c.Category != "" {
			uniqueCats[c.Category] = true
		}
	}
	if len(uniqueCats) == 0 {
		uniqueCats["おんがく"] = true
		uniqueCats["アニメ"] = true
		uniqueCats["べんきょう"] = true
		uniqueCats["えいご"] = true
		uniqueCats["その他"] = true
	}
	var uniqueCatList []string
	for cat := range uniqueCats {
		uniqueCatList = append(uniqueCatList, cat)
	}
	sort.Strings(uniqueCatList)

	rowData := CategoryRowData{
		TagCategory:      tc,
		UniqueCategories: uniqueCatList,
	}

	w.Header().Set("Content-Type", "text/html")
	if err := tmpl.ExecuteTemplate(w, "category-row", rowData); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// PATCH /categories/{id} - Inline update category mappings
func handlePatchCategory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	recordID := r.PathValue("id")
	if recordID == "" {
		http.Error(w, "Missing record ID", http.StatusBadRequest)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form data", http.StatusBadRequest)
		return
	}

	category := r.FormValue("category")

	if err := repo.UpdateTagCategory(ctx, recordID, category); err != nil {
		log.Printf("Error updating category: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Return just the updated select dropdown to replace the old one
	w.Header().Set("Content-Type", "text/html")
	isDefault := category == "おんがく" || category == "アニメ" || category == "べんきょう" || category == "えいご" || category == "その他"
	var customOpt string
	if !isDefault && category != "" {
		customOpt = fmt.Sprintf(`<option value="%s" selected>%s</option>`, category, category)
	}

	w.Write([]byte(fmt.Sprintf(`
        <select name="category" 
                hx-patch="/categories/%s" 
                hx-trigger="change"
                hx-target="this"
                hx-swap="outerHTML"
                style="padding: 6px 12px; font-size: 0.85rem; height: auto; width: auto; background: rgba(255,255,255,0.05); border-radius: 8px;">
            %s
            <option value="おんがく" %s>おんがく 🎵</option>
            <option value="アニメ" %s>アニメ 🎬</option>
            <option value="べんきょう" %s>べんきょう ✏️</option>
            <option value="えいご" %s>えいご 🔤</option>
            <option value="その他" %s>その他 📦</option>
        </select>
	`, recordID,
		customOpt,
		isSelected(category, "おんがく"),
		isSelected(category, "アニメ"),
		isSelected(category, "べんきょう"),
		isSelected(category, "えいご"),
		isSelected(category, "その他"))))
}

// GET /tags/list - Returns JSON list of all distinct tags from master table
func handleTagsList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tags, err := repo.GetDistinctTags(ctx)
	if err != nil {
		log.Printf("Error fetching distinct tags: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if tags == nil {
		tags = []string{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(tags)
}

// POST /tags - Adds a new tag to the master table (auto-add new tag)
func handleAddTag(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form data", http.StatusBadRequest)
		return
	}

	tag := strings.TrimSpace(r.FormValue("tag"))

	if tag == "" {
		http.Error(w, "Tag is required", http.StatusBadRequest)
		return
	}

	tc := repository.TagCategory{
		Tag:      tag,
		Category: "その他",
	}

	_, err := repo.AddTagCategory(ctx, tc)
	if err != nil {
		log.Printf("Error adding tag: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"tag": tag, "status": "added"})
}

func isSelected(current, target string) string {
	if current == target {
		return "selected"
	}
	return ""
}

// DELETE /categories/{id} - Deletes a tag-category mapping
func handleDeleteCategory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	recordID := r.PathValue("id")
	if recordID == "" {
		http.Error(w, "Missing record ID", http.StatusBadRequest)
		return
	}

	if err := repo.DeleteTagCategory(ctx, recordID); err != nil {
		log.Printf("Error deleting category mapping: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// Utility to parse YouTube video IDs
func extractVideoID(input string) string {
	input = strings.TrimSpace(input)
	if len(input) == 11 {
		return input
	}
	// Normal watch URLs
	if idx := strings.Index(input, "v="); idx != -1 {
		id := input[idx+2:]
		if len(id) >= 11 {
			return id[:11]
		}
	}
	// Short URLs (youtu.be/xxx)
	if idx := strings.Index(input, "youtu.be/"); idx != -1 {
		id := input[idx+9:]
		if len(id) >= 11 {
			return id[:11]
		}
	}
	// Embed URLs (youtube.com/embed/xxx)
	if idx := strings.Index(input, "embed/"); idx != -1 {
		id := input[idx+6:]
		if len(id) >= 11 {
			return id[:11]
		}
	}
	return ""
}

// Scrape video title from YouTube watch page directly
func fetchVideoTitle(videoID string) string {
	client := &http.Client{Timeout: 5 * time.Second}
	url := fmt.Sprintf("https://www.youtube.com/watch?v=%s", videoID)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/91.0.4472.124 Safari/537.36")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 128*1024)) // Read first 128KB
	if err != nil {
		return ""
	}
	body := string(bodyBytes)

	titleStart := strings.Index(body, "<title>")
	if titleStart == -1 {
		return ""
	}
	titleEnd := strings.Index(body, "</title>")
	if titleEnd == -1 || titleEnd <= titleStart {
		return ""
	}
	rawTitle := body[titleStart+7 : titleEnd]
	rawTitle = strings.TrimSuffix(rawTitle, " - YouTube")
	return strings.TrimSpace(rawTitle)
}

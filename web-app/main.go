package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"kids-theater/internal/cache"
	"kids-theater/internal/youtube"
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
	tmpl             *template.Template
	repo             repository.Repository
	cachedCategories []repository.TagCategory
	categoriesLoaded bool
	catMu            sync.RWMutex
	htmlCache        = cache.New[[]byte](5 * time.Minute)
)

// loadCategories fetches categories from BQ into the in-memory cache (once).
func loadCategories(ctx context.Context) error {
	catMu.Lock()
	defer catMu.Unlock()
	if categoriesLoaded {
		return nil
	}
	cats, err := repo.GetTagCategories(ctx)
	if err != nil {
		return err
	}
	cachedCategories = cats
	categoriesLoaded = true
	return nil
}

// getCategories returns a sorted copy from the in-memory cache.
func getCategories() []repository.TagCategory {
	catMu.RLock()
	defer catMu.RUnlock()
	if !categoriesLoaded {
		return nil
	}
	out := make([]repository.TagCategory, len(cachedCategories))
	copy(out, cachedCategories)
	return out
}

// invalidateCategories resets the data cache so the next loadCategories re-fetches.
func invalidateCategories() {
	catMu.Lock()
	defer catMu.Unlock()
	categoriesLoaded = false
}

// addCategoryToCache appends a category to the in-memory cache.
func addCategoryToCache(tc repository.TagCategory) {
	catMu.Lock()
	defer catMu.Unlock()
	cachedCategories = append(cachedCategories, tc)
}

// deleteCategoryFromCache removes a category by tag from the in-memory cache.
func deleteCategoryFromCache(tag string) {
	catMu.Lock()
	defer catMu.Unlock()
	for i, c := range cachedCategories {
		if c.Tag == tag {
			cachedCategories = append(cachedCategories[:i], cachedCategories[i+1:]...)
			return
		}
	}
}

// updateCategoryInCache updates the category name for a tag in the in-memory cache.
func updateCategoryInCache(tag, category string) {
	catMu.Lock()
	defer catMu.Unlock()
	for i, c := range cachedCategories {
		if c.Tag == tag {
			cachedCategories[i].Category = category
			return
		}
	}
}

// BigQuery defaults (Airtable defaults removed — set env vars explicitly)
const (
	defaultBQProject = "your-gcp-project-id"
	defaultBQDataset = "kids_theater"
)

func init() {
	// Parse templates with custom functions
	var err error
	tmpl = template.New("").Funcs(template.FuncMap{
		"safeCSSID": func(s string) string {
			return strings.Map(func(r rune) rune {
				if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
					return r
				}
				return '-'
			}, s)
		},
	})
	tmpl, err = tmpl.ParseFS(templatesFS, "templates/index.html", "templates/videos.html", "templates/categories.html")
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
		log.Fatal("AIRTABLE_TOKEN environment variable is required for Airtable backend")
	}
	baseID := os.Getenv("AIRTABLE_BASE_ID")
	if baseID == "" {
		log.Fatal("AIRTABLE_BASE_ID environment variable is required for Airtable backend")
	}
	tableName := os.Getenv("AIRTABLE_TABLE_NAME")
	if tableName == "" {
		tableName = "movie_list"
	}
	masterBaseID := os.Getenv("AIRTABLE_MASTER_BASE_ID")
	if masterBaseID == "" {
		masterBaseID = baseID
	}
	masterTableName := os.Getenv("AIRTABLE_MASTER_TABLE_NAME")
	if masterTableName == "" {
		masterTableName = "tag_master"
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

	// Pre-render both tabs at initial load
	var videosHTML, categoriesHTML string

	if cached, ok := htmlCache.Get("html:tab:videos"); ok {
		videosHTML = string(cached)
	} else {
		videosHTML = renderTabVideos(r.Context())
	}

	if cached, ok := htmlCache.Get("html:tab:categories:tag:asc"); ok {
		categoriesHTML = string(cached)
	} else {
		categoriesHTML = renderTabCategories(r.Context(), "tag", "asc")
	}

	data := struct {
		VideosTab     template.HTML
		CategoriesTab template.HTML
	}{
		VideosTab:     template.HTML(videosHTML),
		CategoriesTab: template.HTML(categoriesHTML),
	}

	if err := tmpl.ExecuteTemplate(w, "index.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// GET /tab/videos - Fetches and renders videos.html tab content
func handleTabVideos(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("refresh") == "true" {
		htmlCache.DeletePrefix("html:tab:videos")
	}
	html := renderTabVideos(r.Context())
	w.Header().Set("Content-Type", "text/html")
	w.Write([]byte(html))
}

func renderTabVideos(ctx context.Context) string {
	// Check cached HTML first
	if cached, ok := htmlCache.Get("html:tab:videos"); ok {
		return string(cached)
	}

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
		return fmt.Sprintf(`<div class="alert alert-error">動画の読み込みに失敗しました: %v</div>`, vr.err)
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

	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "videos.html", data); err != nil {
		return fmt.Sprintf(`<div class="alert alert-error">テンプレートエラー: %v</div>`, err)
	}
	html := buf.String()
	htmlCache.Set("html:tab:videos", []byte(html))
	return html
}

// GET /tab/categories?sortBy=tag&sortOrder=asc - Fetches and renders categories.html tab content
func handleTabCategories(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("refresh") == "true" {
		htmlCache.DeletePrefix("html:tab:categories")
		invalidateCategories()
	}
	sortBy := r.URL.Query().Get("sortBy")
	sortOrder := r.URL.Query().Get("sortOrder")
	html := renderTabCategories(r.Context(), sortBy, sortOrder)
	w.Header().Set("Content-Type", "text/html")
	w.Write([]byte(html))
}

func renderTabCategories(ctx context.Context, sortBy, sortOrder string) string {
	// Normalize sort parameters
	if sortBy != "tag" && sortBy != "category" {
		sortBy = "tag"
	}
	desc := sortOrder == "desc"
	cacheKey := fmt.Sprintf("html:tab:categories:%s:%s", sortBy, sortOrder)

	// Check cached HTML first
	if cached, ok := htmlCache.Get(cacheKey); ok {
		return string(cached)
	}

	// Ensure categories are loaded (lazy load from BQ once)
	categories := getCategories()
	if categories == nil {
		if err := loadCategories(ctx); err != nil {
			log.Printf("Error fetching categories: %v", err)
			return fmt.Sprintf(`<div class="alert alert-error">大分類マスタの読み込みに失敗しました: %v</div>`, err)
		}
		categories = getCategories()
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

	// Sort categories by the requested field
	sort.SliceStable(categories, func(i, j int) bool {
		a := categories[i].Tag
		b := categories[j].Tag
		if sortBy == "category" {
			a = categories[i].Category
			b = categories[j].Category
		}
		if desc {
			return a > b
		}
		return a < b
	})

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
		SortBy           string
		SortOrder        string
	}{
		Categories:       rowDataList,
		UniqueCategories: uniqueCatList,
		SortBy:           sortBy,
		SortOrder:        sortOrder,
	}

	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "categories.html", data); err != nil {
		return fmt.Sprintf(`<div class="alert alert-error">テンプレートエラー: %v</div>`, err)
	}
	html := buf.String()
	htmlCache.Set(cacheKey, []byte(html))
	return html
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

	videoID := youtube.ExtractID(urlOrID)
	if videoID == "" {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<div class="alert alert-error" style="margin-top: 10px;">YouTubeのURLまたは動画IDが正しくありません</div>`))
		return
	}

	// Try fetching title from YouTube if left blank
	if title == "" {
		title = youtube.FetchTitle(videoID)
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

	htmlCache.DeletePrefix("html:tab:videos")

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

	htmlCache.DeletePrefix("html:tab:videos")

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

	addCategoryToCache(tc)
	htmlCache.DeletePrefix("html:tab:categories")

	// Collect unique categories from in-memory cache
	categories := getCategories()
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

	updateCategoryInCache(recordID, category)
	htmlCache.DeletePrefix("html:tab:categories")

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

	addCategoryToCache(tc)
	htmlCache.DeletePrefix("html:tab:categories")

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

	deleteCategoryFromCache(recordID)
	htmlCache.DeletePrefix("html:tab:categories")

	w.WriteHeader(http.StatusOK)
}

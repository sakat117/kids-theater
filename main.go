package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"kids-theater/internal/httputil"
	"kids-theater/web-app/repository"
)

// www ディレクトリの静的アセットをGoバイナリに埋め込む
//
//go:embed www
var assets embed.FS

func main() {
	subFS, err := fs.Sub(assets, "www")
	if err != nil {
		log.Fatalf("failed to create sub filesystem: %v", err)
	}

	// Repository for API endpoints (Firestore by default, BigQuery selectable)
	repo, err := initRepo()
	if err != nil {
		log.Printf("Database not available, API endpoints disabled: %v", err)
	}

	// 固定ポート 18080 を優先してローカルHTTPサーバーを起動
	listener, err := net.Listen("tcp", "127.0.0.1:18080")
	if err != nil {
		log.Printf("Port 18080 is in use, falling back to dynamic port: %v", err)
		listener, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Fatalf("failed to listen on any port: %v", err)
		}
	}
	port := listener.Addr().(*net.TCPAddr).Port

	// HTTPサーバー
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(subFS)))

	// Database API routes
	if repo != nil {
		registerAPIRoutes(mux, repo)
	}

	// バックグラウンドでサーバーを起動
	go func() {
		if err := http.Serve(listener, mux); err != nil {
			log.Printf("HTTP server stopped: %v", err)
		}
	}()

	// Wails v3 アプリケーションの初期化
	app := application.New(application.Options{
		Name: "kids-theater",
	})

	// メインウィンドウの作成と設定
	appURL := fmt.Sprintf("http://localhost:%d/", port) // ローカルサーバーのURLを指定
	startURL := appURL
	if autoplayLateNavigation {
		// WebKitGTK ではページ読み込み前に autoplay ポリシーを設定する必要がある
		// ため、いったん空ページで起動し enableAutoplay 内で実際の URL を読み込む
		startURL = "about:blank"
	}

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:      "キッズシアター",
		Width:      1280,
		Height:     720,
		URL:        startURL,
		StartState: application.WindowStateMaximised,
	})

	// WebKitGTK は既定で自動再生をブロックするため、動画クリック時に
	// 自動再生できるようネイティブ WebView に autoplay を許可させる
	go enableAutoplay(window, appURL)

	// アプリケーションの実行
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

const (
	defaultFirestoreProject = "your-gcp-project-id"
	defaultBQProject        = "your-gcp-project-id"
	defaultBQDataset        = "kids_theater"
)

func initRepo() (repository.Repository, error) {
	ctx := context.Background()

	backend := os.Getenv("BACKEND")
	if backend == "" {
		backend = "firestore"
	}

	switch backend {
	case "firestore":
		projectID := os.Getenv("FIRESTORE_PROJECT_ID")
		if projectID == "" {
			projectID = defaultFirestoreProject
		}
		fsRepo, err := repository.NewFirestoreRepository(ctx, projectID)
		if err != nil {
			return nil, err
		}
		log.Printf("Connected to Firestore: %s", projectID)
		return fsRepo, nil
	case "bigquery":
		projectID := os.Getenv("BQ_PROJECT_ID")
		if projectID == "" {
			projectID = defaultBQProject
		}
		datasetID := os.Getenv("BQ_DATASET_ID")
		if datasetID == "" {
			datasetID = defaultBQDataset
		}
		credentialsPath := os.Getenv("BQ_CREDENTIALS_PATH")
		bqRepo, err := repository.NewBigQueryRepository(ctx, projectID, datasetID, credentialsPath)
		if err != nil {
			return nil, err
		}
		log.Printf("Connected to BigQuery: %s.%s", projectID, datasetID)
		return bqRepo, nil
	default:
		return nil, fmt.Errorf("unknown BACKEND: %s (expected 'firestore' or 'bigquery')", backend)
	}
}

func registerAPIRoutes(mux *http.ServeMux, repo repository.Repository) {
	mux.HandleFunc("GET /api/videos", handleAPIGetVideos(repo))
	mux.HandleFunc("POST /api/videos", handleAPICreateVideo(repo))
	mux.HandleFunc("PUT /api/videos/{id}", handleAPIUpdateVideo(repo))
	mux.HandleFunc("DELETE /api/videos/{id}", handleAPIDeleteVideo(repo))

	mux.HandleFunc("GET /api/tag-categories", handleAPIGetTagCategories(repo))
	mux.HandleFunc("POST /api/tag-categories", handleAPICreateTagCategory(repo))
	mux.HandleFunc("PUT /api/tag-categories/{tag}", handleAPIUpdateTagCategory(repo))
	mux.HandleFunc("DELETE /api/tag-categories/{tag}", handleAPIDeleteTagCategory(repo))
}

// ---- API Handlers ----

func handleAPIGetVideos(repo repository.Repository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		videos, err := repo.GetVideos(ctx)
		if err != nil {
			httputil.Error(w, http.StatusInternalServerError, err)
			return
		}
		httputil.JSON(w, http.StatusOK, videos)
	}
}

func handleAPICreateVideo(repo repository.Repository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		var v repository.Video
		if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
			httputil.Error(w, http.StatusBadRequest, fmt.Errorf("Invalid JSON: %w", err))
			return
		}
		if v.CreatedAt == 0 {
			v.CreatedAt = time.Now().UnixMilli()
		}
		id, err := repo.AddVideo(ctx, v)
		if err != nil {
			httputil.Error(w, http.StatusInternalServerError, err)
			return
		}
		v.AirtableRecordID = id
		httputil.JSON(w, http.StatusOK, v)
	}
}

func handleAPIUpdateVideo(repo repository.Repository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		videoID := r.PathValue("id")
		if videoID == "" {
			httputil.Error(w, http.StatusBadRequest, fmt.Errorf("Missing video ID"))
			return
		}

		var body struct {
			Title string   `json:"title"`
			Tags  []string `json:"tags"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			httputil.Error(w, http.StatusBadRequest, fmt.Errorf("Invalid JSON: %w", err))
			return
		}

		if err := repo.UpdateVideo(ctx, videoID, body.Title, body.Tags); err != nil {
			httputil.Error(w, http.StatusInternalServerError, err)
			return
		}
		httputil.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

func handleAPIDeleteVideo(repo repository.Repository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		videoID := r.PathValue("id")
		if videoID == "" {
			httputil.Error(w, http.StatusBadRequest, fmt.Errorf("Missing video ID"))
			return
		}
		if err := repo.DeleteVideo(ctx, videoID); err != nil {
			httputil.Error(w, http.StatusInternalServerError, err)
			return
		}
		httputil.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

func handleAPIGetTagCategories(repo repository.Repository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		categories, err := repo.GetTagCategories(ctx)
		if err != nil {
			httputil.Error(w, http.StatusInternalServerError, err)
			return
		}
		httputil.JSON(w, http.StatusOK, categories)
	}
}

func handleAPICreateTagCategory(repo repository.Repository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		var tc repository.TagCategory
		if err := json.NewDecoder(r.Body).Decode(&tc); err != nil {
			httputil.Error(w, http.StatusBadRequest, fmt.Errorf("Invalid JSON: %w", err))
			return
		}
		id, err := repo.AddTagCategory(ctx, tc)
		if err != nil {
			httputil.Error(w, http.StatusInternalServerError, err)
			return
		}
		tc.AirtableRecordID = id
		httputil.JSON(w, http.StatusOK, tc)
	}
}

func handleAPIUpdateTagCategory(repo repository.Repository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		tag := r.PathValue("tag")
		if tag == "" {
			httputil.Error(w, http.StatusBadRequest, fmt.Errorf("Missing tag"))
			return
		}

		var body struct {
			Category string `json:"category"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			httputil.Error(w, http.StatusBadRequest, fmt.Errorf("Invalid JSON: %w", err))
			return
		}

		if err := repo.UpdateTagCategory(ctx, tag, body.Category); err != nil {
			httputil.Error(w, http.StatusInternalServerError, err)
			return
		}
		httputil.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

func handleAPIDeleteTagCategory(repo repository.Repository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		tag := r.PathValue("tag")
		if tag == "" {
			httputil.Error(w, http.StatusBadRequest, fmt.Errorf("Missing tag"))
			return
		}
		if err := repo.DeleteTagCategory(ctx, tag); err != nil {
			httputil.Error(w, http.StatusInternalServerError, err)
			return
		}
		httputil.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

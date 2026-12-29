package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"kids-theater/internal/httputil"
	"kids-theater/internal/openobserve"
	"kids-theater/web-app/repository"
)

// www ディレクトリの静的アセットをGoバイナリに埋め込む
//
//go:embed www
var assets embed.FS

//go:embed assets/icon.png
var appIcon []byte

func main() {
	subFS, err := fs.Sub(assets, "www")
	if err != nil {
		log.Fatalf("failed to create sub filesystem: %v", err)
	}

	// Repository for API endpoints (optional Firestore cloud sync)
	repo, err := initRepo()
	if err != nil {
		if errors.Is(err, repository.ErrProjectNotConfigured) {
			log.Printf("Firestore not configured (FIRESTORE_PROJECT_ID unset); running in standalone local mode")
		} else {
			log.Printf("Database not available, running in standalone local mode: %v", err)
		}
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
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		httputil.JSON(w, http.StatusOK, map[string]bool{"syncAvailable": repo != nil})
	})

	// Database API routes
	if repo != nil {
		registerAPIRoutes(mux, repo)
	}

	// Best-effort local OpenObserve watch telemetry (works even offline)
	ooClient := openobserve.NewClientFromEnv()
	watchStream := openobserve.EnvOr("OO_WATCH_STREAM", "kids_watch")
	watchTagStream := openobserve.EnvOr("OO_WATCH_TAG_STREAM", "kids_watch_tags")
	if ooClient.Enabled() {
		log.Printf("OpenObserve watch telemetry enabled (streams: %s, %s)", watchStream, watchTagStream)
	}
	mux.HandleFunc("POST /api/watch-event", handleAPIWatchEvent(ooClient, watchStream, watchTagStream))

	srv := &http.Server{
		Handler:           localAPIGuard(port, mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	// バックグラウンドでサーバーを起動
	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTP server stopped: %v", err)
		}
	}()

	// Wails v3 アプリケーションの初期化
	app := application.New(application.Options{
		Name: "kids-theater",
		Icon: appIcon,
		Linux: application.LinuxOptions{
			ProgramName: "kids-theater",
		},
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

func initRepo() (repository.Repository, error) {
	ctx := context.Background()
	projectID := repository.ResolveProjectID("", false)
	if projectID == "" {
		return nil, repository.ErrProjectNotConfigured
	}
	fsRepo, err := repository.NewFirestoreRepository(ctx, projectID)
	if err != nil {
		return nil, err
	}
	log.Printf("Connected to Firestore: %s", projectID)
	return fsRepo, nil
}

// localAPIGuard prevents drive-by cross-origin requests from external websites
// open in a browser on the same machine from invoking state-changing endpoints
// on the local 127.0.0.1 HTTP server.
func localAPIGuard(port int, next http.Handler) http.Handler {
	allowedLocalhost := fmt.Sprintf("http://localhost:%d", port)
	allowedLoopback := fmt.Sprintf("http://127.0.0.1:%d", port)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")

		if strings.HasPrefix(r.URL.Path, "/api/") {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			switch r.Method {
			case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
				if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
					http.Error(w, "403 Forbidden: cross-site request blocked", http.StatusForbidden)
					return
				}
				if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" &&
					origin != allowedLocalhost && origin != allowedLoopback {
					http.Error(w, "403 Forbidden: invalid origin", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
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
		if _, err := repo.AddVideo(ctx, v); err != nil {
			httputil.Error(w, http.StatusInternalServerError, err)
			return
		}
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
		if _, err := repo.AddTagCategory(ctx, tc); err != nil {
			httputil.Error(w, http.StatusInternalServerError, err)
			return
		}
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

type watchTagDetail struct {
	Tag      string `json:"tag"`
	Category string `json:"category"`
}

type watchEventRequest struct {
	Action       string           `json:"action"`
	WatchID      string           `json:"watchId"`
	VideoID      string           `json:"videoId"`
	Title        string           `json:"title"`
	Tags         []string         `json:"tags"`
	Categories   []string         `json:"categories"`
	TagDetails   []watchTagDetail `json:"tagDetails"`
	PlaybackMode string           `json:"playbackMode"`
	RepeatOne    bool             `json:"repeatOne"`
	DurationSec  int              `json:"durationSec"`
	Completed    bool             `json:"completed"`
}

func normalizeWatchTagDetails(req watchEventRequest) []watchTagDetail {
	seen := make(map[string]struct{})
	var out []watchTagDetail
	if len(req.TagDetails) > 0 {
		for _, td := range req.TagDetails {
			tag := strings.TrimSpace(td.Tag)
			if tag == "" {
				continue
			}
			if _, ok := seen[tag]; ok {
				continue
			}
			seen[tag] = struct{}{}
			cat := strings.TrimSpace(td.Category)
			if cat == "" {
				cat = "その他"
			}
			out = append(out, watchTagDetail{Tag: tag, Category: cat})
		}
		return out
	}
	for _, raw := range req.Tags {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, watchTagDetail{Tag: tag, Category: "その他"})
	}
	return out
}

func handleAPIWatchEvent(ooClient *openobserve.Client, stream, tagStream string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req watchEventRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httputil.Error(w, http.StatusBadRequest, fmt.Errorf("Invalid JSON: %w", err))
			return
		}
		if req.VideoID == "" || (req.Action != "play_start" && req.Action != "play_end") {
			httputil.Error(w, http.StatusBadRequest, fmt.Errorf("Invalid watch event"))
			return
		}

		if ooClient.Enabled() {
			nowMs := time.Now().UnixMilli()
			watchID := strings.TrimSpace(req.WatchID)
			if watchID == "" {
				watchID = fmt.Sprintf("%s-%d", req.VideoID, nowMs)
			}
			tagDetails := normalizeWatchTagDetails(req)

			rec := map[string]any{
				"@timestamp":   nowMs,
				"event":        "watch",
				"watchId":      watchID,
				"action":       req.Action,
				"videoId":      req.VideoID,
				"title":        req.Title,
				"tags":         req.Tags,
				"categories":   req.Categories,
				"playbackMode": req.PlaybackMode,
				"repeatOne":    req.RepeatOne,
			}
			if req.Action == "play_end" {
				rec["durationSec"] = req.DurationSec
				rec["completed"] = req.Completed
			}

			var tagRecs []map[string]any
			if tagStream != "" && len(tagDetails) > 0 {
				tagRecs = make([]map[string]any, 0, len(tagDetails))
				for _, td := range tagDetails {
					tr := map[string]any{
						"@timestamp":   nowMs,
						"event":        "watch_tag",
						"watchId":      watchID,
						"action":       req.Action,
						"videoId":      req.VideoID,
						"title":        req.Title,
						"tag":          td.Tag,
						"category":     td.Category,
						"playbackMode": req.PlaybackMode,
						"repeatOne":    req.RepeatOne,
					}
					if req.Action == "play_end" {
						tr["durationSec"] = req.DurationSec
						tr["completed"] = req.Completed
					}
					tagRecs = append(tagRecs, tr)
				}
			}

			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				if err := ooClient.Push(ctx, stream, []map[string]any{rec}); err != nil {
					log.Printf("OpenObserve watch telemetry skipped: %v", err)
				}
				if len(tagRecs) > 0 {
					if err := ooClient.Push(ctx, tagStream, tagRecs); err != nil {
						log.Printf("OpenObserve watch tag telemetry skipped: %v", err)
					}
				}
			}()
		}

		w.WriteHeader(http.StatusNoContent)
	}
}

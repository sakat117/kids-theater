package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/url"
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

var addVideoErrTmpl = template.Must(template.New("add-video-err").Parse(`<div class="alert alert-error" style="margin-top: 10px;">追加に失敗しました: {{.}}</div>`))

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
func updateCategoryInCache(id, category string) {
	catMu.Lock()
	defer catMu.Unlock()
	for i, c := range cachedCategories {
		if c.Tag == id {
			cachedCategories[i].Category = category
			return
		}
	}
}

// getUniqueCategories collects the distinct category names from the in-memory
// cache (plus any extra values), falling back to the defaults when empty.
func getUniqueCategories(extra ...string) []string {
	uniqueCats := make(map[string]bool)
	for _, c := range getCategories() {
		if c.Category != "" {
			uniqueCats[c.Category] = true
		}
	}
	for _, c := range extra {
		if c != "" {
			uniqueCats[c] = true
		}
	}
	if len(uniqueCats) == 0 {
		uniqueCats["おんがく"] = true
		uniqueCats["アニメ"] = true
		uniqueCats["べんきょう"] = true
		uniqueCats["えいご"] = true
		uniqueCats["その他"] = true
	}
	var list []string
	for cat := range uniqueCats {
		list = append(list, cat)
	}
	sort.Strings(list)
	return list
}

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
		"joinTags": func(tags []string) string {
			return strings.Join(tags, ",")
		},
	})
	tmpl, err = tmpl.ParseFS(templatesFS, "templates/index.html", "templates/videos.html", "templates/categories.html")
	if err != nil {
		log.Fatalf("Failed to parse templates: %v", err)
	}
}

func initFirestoreRepo(ctx context.Context) {
	projectID := repository.ResolveProjectID("", true)

	fsRepo, err := repository.NewFirestoreRepository(ctx, projectID)
	if err != nil {
		log.Fatalf("Failed to create Firestore repository (set FIRESTORE_PROJECT_ID or GOOGLE_CLOUD_PROJECT): %v", err)
	}

	log.Printf("Connected to Firestore: %s", projectID)
	repo = fsRepo
}

func main() {
	initFirestoreRepo(context.Background())

	mux := http.NewServeMux()

	// Static files routing (serves static/style.css from embedded file system)
	mux.Handle("GET /static/", http.FileServer(http.FS(staticFS)))

	// Main web routing
	mux.HandleFunc("GET /", handleIndex)
	mux.HandleFunc("GET /tab/videos", handleTabVideos)
	mux.HandleFunc("GET /tab/categories", handleTabCategories)

	// Videos CRUD
	mux.HandleFunc("POST /videos", handleAddVideo)
	mux.HandleFunc("PATCH /videos/{id}", handleUpdateVideo)
	mux.HandleFunc("DELETE /videos/{id}", handleDeleteVideo)
	mux.HandleFunc("GET /videos/search", handleSearchVideos)
	mux.HandleFunc("GET /videos/title", handleVideoTitle)

	// Categories CRUD
	mux.HandleFunc("POST /categories", handleAddCategory)
	mux.HandleFunc("PATCH /categories/{id}", handlePatchCategory)
	mux.HandleFunc("DELETE /categories/{id}", handleDeleteCategory)

	// Tags API (distinct list from master, auto-add new tags)
	mux.HandleFunc("GET /tags/list", handleTagsList)
	mux.HandleFunc("POST /tags", handleAddTag)

	// Health check endpoint (exempt from device lock, zero Firestore reads)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	// Device lock entry point (paste the access code instead of a long URL)
	mux.HandleFunc("GET /login", handleLoginForm)
	mux.HandleFunc("POST /login", handleLoginSubmit)

	// Port configuration
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	if accessToken() == "" {
		if os.Getenv("K_SERVICE") != "" {
			log.Printf("WARNING: Device lock disabled on Cloud Run (ACCESS_TOKEN not set) - the admin portal is PUBLIC!")
		} else {
			log.Printf("Device lock disabled (ACCESS_TOKEN not set) - local development mode")
		}
	} else {
		log.Printf("Device lock enabled - only devices holding the access cookie may connect")
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           securityMiddleware(deviceLock(mux)),
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Printf("Server listening on port %s", port)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("Server failed to start: %v", err)
	}
}

// securityMiddleware sets standard defensive HTTP headers, caps request body
// sizes, and blocks cross-site state-changing requests (CSRF defense-in-depth).
func securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")

		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
				http.Error(w, "403 Forbidden: cross-site request blocked", http.StatusForbidden)
				return
			}
			if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && r.Host != "" {
				u, err := url.Parse(origin)
				if err != nil || !strings.EqualFold(u.Host, r.Host) {
					http.Error(w, "403 Forbidden: origin mismatch", http.StatusForbidden)
					return
				}
			}
		}

		next.ServeHTTP(w, r)
	})
}

// --- Device lock -----------------------------------------------------------
//
// When ACCESS_TOKEN is set, the portal only answers requests that carry the
// matching cookie. The cookie is planted the first time an authorised device
// opens "/?key=<token>", so the lock follows the device across IP and network
// changes. Carrier IP allow-listing cannot do this: mobile IPv6 prefixes rotate
// and are shared between subscribers.
//
// Optional DEVICE_UA pins a User-Agent substring (e.g. "iPhone") as an extra
// speed bump. User-Agent strings are spoofable, so this is never the only
// control and ACCESS_TOKEN remains the real secret.

const accessCookieName = "kt_access"

// accessToken returns the configured shared secret, or "" when the device lock
// is disabled (local development).
func accessToken() string {
	return strings.TrimSpace(os.Getenv("ACCESS_TOKEN"))
}

// deviceUA returns the optional User-Agent substring restriction.
func deviceUA() string {
	return strings.TrimSpace(os.Getenv("DEVICE_UA"))
}

// tokenMatches compares two secrets in constant time.
func tokenMatches(a, b string) bool {
	return len(a) == len(b) && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// loginPath is exempt from the cookie requirement so an authorised device can
// type its access code directly instead of pasting a long URL.
const loginPath = "/login"

// confusables maps characters that chat apps, fonts and IMEs commonly swap in
// for the ASCII ones (for example Cyrillic "з" for "3"). Copying a long code
// through a phone keyboard is error prone, so the comparison is forgiving here;
// it does not weaken the secret, it only accepts its look-alike spellings.
// Keys are lowercase because normalizeCode lowercases before folding.
var confusables = strings.NewReplacer(
	"а", "a", "е", "e", "о", "o", "р", "p", "с", "c", "х", "x", "у", "y",
	"ѕ", "s", "і", "i", "ј", "j", "з", "3", "α", "a", "ο", "o", "ρ", "p",
)

// normalizeCode lowercases the submitted code and folds look-alike characters
// onto their ASCII equivalents, dropping any whitespace picked up on the way.
func normalizeCode(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, s)
	return confusables.Replace(strings.ToLower(s))
}

// codeMatches compares a user-supplied access code against the configured token,
// folding case and look-alike characters on both sides.
func codeMatches(input, token string) bool {
	return tokenMatches(normalizeCode(input), normalizeCode(token))
}

// deviceLock wraps the mux: it plants the cookie on the first ?key= visit and
// rejects every request that does not carry a valid secret.
func deviceLock(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := accessToken()
		if token == "" {
			next.ServeHTTP(w, r)
			return
		}

		// The health check and login form must be reachable before a cookie exists.
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}

		if ua := deviceUA(); ua != "" && !strings.Contains(r.UserAgent(), ua) {
			logSecurityEvent("WARNING", "reject_ua", clientIP(r), map[string]string{"ua": r.UserAgent()})
			http.Error(w, "403 Forbidden: unrecognised device", http.StatusForbidden)
			return
		}

		// The login form has to be reachable before a cookie exists.
		if r.URL.Path == loginPath {
			next.ServeHTTP(w, r)
			return
		}

		// First visit from an authorised device: store the secret, then drop it
		// from the URL so it never lingers in history or referrer headers.
		if key := r.URL.Query().Get("key"); key != "" {
			ip := clientIP(r)
			if ok, retry := loginGuard.allow(ip, time.Now()); !ok {
				logSecurityEvent("WARNING", "throttled", ip, map[string]string{"via": "key"})
				http.Error(w, fmt.Sprintf("429 Too Many Requests: retry in about %.0f minutes", retry.Minutes()), http.StatusTooManyRequests)
				return
			}
			if codeMatches(key, token) {
				loginGuard.reset(ip)
				logSecurityEvent("INFO", "unlock", ip, map[string]string{"via": "key"})
				setAccessCookie(w, r, token)
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
			loginGuard.fail(ip, time.Now())
			logSecurityEvent("WARNING", "reject_key", ip, nil)
		}

		if c, err := r.Cookie(accessCookieName); err == nil && tokenMatches(c.Value, token) {
			next.ServeHTTP(w, r)
			return
		}

		logSecurityEvent("WARNING", "denied", clientIP(r), map[string]string{"path": r.URL.Path})
		http.Error(w, "403 Forbidden: this portal is locked to an authorised device. Open "+loginPath+" to enter the access code.", http.StatusForbidden)
	})
}

// logSecurityEvent writes a device-lock event as a single JSON line on stdout.
// Cloud Logging parses whole-line JSON into jsonPayload, which is what the
// scripts/ingest-security-logs puller filters on; plain log.Printf text is not
// machine-readable there. The token and any submitted code are never logged.
func logSecurityEvent(severity, action, ip string, extra map[string]string) {
	entry := map[string]string{
		"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"severity":  severity,
		"event":     "security",
		"action":    action,
		"ip":        ip,
	}
	for k, v := range extra {
		entry[k] = v
	}
	if buf, err := json.Marshal(entry); err == nil {
		fmt.Println(string(buf))
	}
}

// logAuditEvent writes an admin mutation event as a single JSON line on stdout
// so Cloud Logging parses it into jsonPayload for OpenObserve ingestion.
func logAuditEvent(action, ip string, extra map[string]any) {
	entry := map[string]any{
		"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"severity":  "INFO",
		"event":     "audit",
		"action":    action,
		"ip":        ip,
	}
	for k, v := range extra {
		entry[k] = v
	}
	if buf, err := json.Marshal(entry); err == nil {
		fmt.Println(string(buf))
	}
}

// setAccessCookie stores the shared secret on the device for ten years.
func setAccessCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     accessCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   10 * 365 * 24 * 60 * 60,
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// isSecureRequest reports whether the original request arrived over HTTPS,
// accounting for Cloud Run's proxy header.
func isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// --- Failed-guess throttling -----------------------------------------------
//
// The access code is 80 bits, so guessing it is infeasible; the real reason to
// meter the form is to stop a single source from hammering it, filling the logs
// and burning the Cloud Run free tier. Five failed guesses per IP per ten
// minutes is the budget: enough for a fat-fingered owner, useless for a script.
//
// The limit is deliberately per-IP only. A global cap would let anyone lock the
// owner out of their own panel simply by failing on purpose, so it is not used.

const (
	loginWindow   = 10 * time.Minute
	loginMaxPerIP = 5
)

type attemptWindow struct {
	count int
	start time.Time
}

func (w attemptWindow) expired(now time.Time) bool {
	return now.Sub(w.start) >= loginWindow
}

type failedLoginGuard struct {
	mu   sync.Mutex
	byIP map[string]attemptWindow
}

func newFailedLoginGuard() *failedLoginGuard {
	return &failedLoginGuard{byIP: map[string]attemptWindow{}}
}

// allow reports whether another guess is permitted and, if not, how long the
// caller should wait before retrying.
func (g *failedLoginGuard) allow(ip string, now time.Time) (bool, time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneLocked(now)

	if w, ok := g.byIP[ip]; ok && !w.expired(now) && w.count >= loginMaxPerIP {
		return false, loginWindow - now.Sub(w.start)
	}
	return true, 0
}

// fail records a rejected guess against the caller.
func (g *failedLoginGuard) fail(ip string, now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if w, ok := g.byIP[ip]; ok && !w.expired(now) {
		w.count++
		g.byIP[ip] = w
		return
	}
	g.byIP[ip] = attemptWindow{count: 1, start: now}
}

// reset clears a caller's counter after a successful unlock.
func (g *failedLoginGuard) reset(ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.byIP, ip)
}

// pruneLocked drops aged-out windows so the map cannot grow without bound.
func (g *failedLoginGuard) pruneLocked(now time.Time) {
	for ip, w := range g.byIP {
		if w.expired(now) {
			delete(g.byIP, ip)
		}
	}
}

var loginGuard = newFailedLoginGuard()

// clientIP returns the address of the real caller.
//
// Cloud Run's front end APPENDS the peer address to any X-Forwarded-For the
// client sent, so the left-most entry is attacker-controlled and must never be
// trusted. Only the last entry was written by Google's proxy, which makes it
// the one address a caller cannot forge.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
			return ip
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// GET /login - serves the access-code form (or bounces an already unlocked device).
func handleLoginForm(w http.ResponseWriter, r *http.Request) {
	if accessToken() == "" || isUnlocked(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if ok, retry := loginGuard.allow(clientIP(r), time.Now()); !ok {
		renderLogin(w, http.StatusTooManyRequests, fmt.Sprintf("試行回数が上限に達しました。%.0f分ほど待ってから再度お試しください。", retry.Minutes()))
		return
	}
	renderLogin(w, http.StatusOK, "")
}

// POST /login - validates the submitted access code and plants the cookie.
func handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	token := accessToken()
	if token == "" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	ip := clientIP(r)
	if ok, retry := loginGuard.allow(ip, time.Now()); !ok {
		logSecurityEvent("WARNING", "throttled", ip, map[string]string{"via": "form"})
		renderLogin(w, http.StatusTooManyRequests, fmt.Sprintf("試行回数が上限に達しました。%.0f分ほど待ってから再度お試しください。", retry.Minutes()))
		return
	}

	if err := r.ParseForm(); err != nil {
		renderLogin(w, http.StatusBadRequest, "入力の解析に失敗しました。")
		return
	}
	if !codeMatches(r.FormValue("code"), token) {
		loginGuard.fail(ip, time.Now())
		logSecurityEvent("WARNING", "reject_code", ip, nil)
		renderLogin(w, http.StatusUnauthorized, "コードが違います。もう一度お試しください。")
		return
	}

	loginGuard.reset(ip)
	logSecurityEvent("INFO", "unlock", ip, map[string]string{"via": "form"})
	setAccessCookie(w, r, token)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// isUnlocked reports whether the request already carries the access cookie.
func isUnlocked(r *http.Request) bool {
	token := accessToken()
	if token == "" {
		return true
	}
	c, err := r.Cookie(accessCookieName)
	return err == nil && tokenMatches(c.Value, token)
}

// renderLogin writes the standalone access-code form.
func renderLogin(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	notice := ""
	if message != "" {
		notice = `<p class="error">` + template.HTMLEscapeString(message) + `</p>`
	}
	fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="ja">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>アクセスコード</title>
<style>
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#0f172a;color:#e2e8f0;font-family:-apple-system,BlinkMacSystemFont,"Hiragino Sans","Noto Sans JP",sans-serif}
.card{width:min(92vw,360px);background:#1e293b;border:1px solid #334155;border-radius:16px;padding:28px 24px;box-shadow:0 20px 45px rgba(0,0,0,.45)}
h1{margin:0 0 6px;font-size:18px;letter-spacing:.02em}
p.sub{margin:0 0 20px;font-size:13px;color:#94a3b8;line-height:1.6}
label{display:block;font-size:12px;color:#94a3b8;margin-bottom:6px}
input{width:100%%;box-sizing:border-box;padding:12px 14px;font-size:16px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;background:#0f172a;color:#e2e8f0;border:1px solid #475569;border-radius:10px;outline:none}
input:focus{border-color:#6366f1;box-shadow:0 0 0 3px rgba(99,102,241,.25)}
button{width:100%%;margin-top:16px;padding:13px;font-size:15px;font-weight:600;color:#fff;background:linear-gradient(135deg,#6366f1,#4f46e5);border:0;border-radius:10px;cursor:pointer}
button:active{transform:translateY(1px)}
.error{margin:0 0 16px;padding:10px 12px;font-size:13px;color:#fecaca;background:rgba(239,68,68,.15);border:1px solid rgba(239,68,68,.4);border-radius:8px}
</style>
</head>
<body>
<form class="card" method="POST" action="%s">
<h1>アクセスコード</h1>
<p class="sub">この端末を許可するためのコードを入力してください。一度入力すれば、次回からは不要です。</p>
%s
<label for="code">アクセスコード</label>
<input id="code" name="code" type="text" inputmode="text" autocomplete="off" autocapitalize="none" autocorrect="off" spellcheck="false" autofocus>
<button type="submit">この端末を許可する</button>
</form>
</body>
</html>`, loginPath, notice)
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
		return fmt.Sprintf(`<div class="alert alert-error">動画の読み込みに失敗しました: %v</div>`, template.HTMLEscapeString(vr.err.Error()))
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
		return fmt.Sprintf(`<div class="alert alert-error">テンプレートエラー: %v</div>`, template.HTMLEscapeString(err.Error()))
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
			return fmt.Sprintf(`<div class="alert alert-error">大分類マスタの読み込みに失敗しました: %v</div>`, template.HTMLEscapeString(err.Error()))
		}
		categories = getCategories()
	}

	uniqueCatList := getUniqueCategories()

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
		return fmt.Sprintf(`<div class="alert alert-error">テンプレートエラー: %v</div>`, template.HTMLEscapeString(err.Error()))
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

	if _, err := repo.AddVideo(ctx, v); err != nil {
		log.Printf("Error adding video to backend: %v", err)
		w.Header().Set("Content-Type", "text/html")
		_ = addVideoErrTmpl.Execute(w, err.Error())
		return
	}

	htmlCache.DeletePrefix("html:tab:videos")
	logAuditEvent("video_add", clientIP(r), map[string]any{
		"videoId": v.ID,
		"title":   v.Title,
		"tags":    v.Tags,
	})

	// Return rendered new video element (and trigger a dynamic update)
	w.Header().Set("Content-Type", "text/html")
	if err := tmpl.ExecuteTemplate(w, "video-item", v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// PATCH /videos/{id} - Updates a video's title and tags
func handleUpdateVideo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	recordID := r.PathValue("id")
	if recordID == "" {
		http.Error(w, "Missing video record ID", http.StatusBadRequest)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form data", http.StatusBadRequest)
		return
	}

	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		http.Error(w, "タイトルを入力してください", http.StatusBadRequest)
		return
	}

	tagsRaw := r.FormValue("tags")
	tags := make([]string, 0)
	seen := make(map[string]bool)
	for _, t := range strings.Split(tagsRaw, ",") {
		trimmed := strings.TrimSpace(t)
		if trimmed != "" && !seen[trimmed] {
			seen[trimmed] = true
			tags = append(tags, trimmed)
		}
	}

	// Auto-add any new tags to master table (tag_categories)
	existingTags, err := repo.GetDistinctTags(ctx)
	if err == nil {
		existingTagSet := make(map[string]bool, len(existingTags))
		for _, t := range existingTags {
			existingTagSet[t] = true
		}
		addedNewTag := false
		for _, t := range tags {
			if !existingTagSet[t] {
				tc := repository.TagCategory{
					Tag:      t,
					Category: "その他",
				}
				if _, err := repo.AddTagCategory(ctx, tc); err == nil {
					addCategoryToCache(tc)
					addedNewTag = true
				}
			}
		}
		if addedNewTag {
			htmlCache.DeletePrefix("html:tab:categories")
		}
	}

	if err := repo.UpdateVideo(ctx, recordID, title, tags); err != nil {
		log.Printf("Error updating video in backend: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	htmlCache.DeletePrefix("html:tab:videos")
	logAuditEvent("video_update", clientIP(r), map[string]any{
		"videoId": recordID,
		"title":   title,
		"tags":    tags,
	})

	v := repository.Video{
		ID:    recordID,
		Title: title,
		Tags:  tags,
	}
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
	logAuditEvent("video_delete", clientIP(r), map[string]any{
		"videoId": recordID,
	})

	w.WriteHeader(http.StatusOK)
}

// GET /videos/title - Resolve a YouTube URL/ID to its title (form autofill)
func handleVideoTitle(w http.ResponseWriter, r *http.Request) {
	videoID := youtube.ExtractID(r.URL.Query().Get("url"))
	if videoID == "" {
		http.Error(w, "YouTubeのURLまたは動画IDが正しくありません", http.StatusBadRequest)
		return
	}

	title := youtube.FetchTitle(videoID)
	if title == "" {
		http.Error(w, "タイトルを取得できませんでした", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]string{"videoId": videoID, "title": title}); err != nil {
		log.Printf("Error encoding video title response: %v", err)
	}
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

	if _, err := repo.AddTagCategory(ctx, tc); err != nil {
		log.Printf("Error adding category to backend: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	addCategoryToCache(tc)
	htmlCache.DeletePrefix("html:tab:categories")
	logAuditEvent("category_add", clientIP(r), map[string]any{
		"tag":      tc.Tag,
		"category": tc.Category,
	})

	rowData := CategoryRowData{
		TagCategory:      tc,
		UniqueCategories: getUniqueCategories(category),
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
	logAuditEvent("category_update", clientIP(r), map[string]any{
		"tag":      recordID,
		"category": category,
	})

	// Return the full updated row so the dropdown keeps listing every category
	tc := repository.TagCategory{Tag: recordID, Category: category}
	for _, c := range getCategories() {
		if c.Tag == recordID {
			tc = c
			break
		}
	}

	rowData := CategoryRowData{
		TagCategory:      tc,
		UniqueCategories: getUniqueCategories(category),
	}

	w.Header().Set("Content-Type", "text/html")
	if err := tmpl.ExecuteTemplate(w, "category-row", rowData); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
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
	logAuditEvent("category_add", clientIP(r), map[string]any{
		"tag":      tc.Tag,
		"category": tc.Category,
	})

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"tag": tag, "status": "added"})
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
	logAuditEvent("category_delete", clientIP(r), map[string]any{
		"tag": recordID,
	})

	w.WriteHeader(http.StatusOK)
}

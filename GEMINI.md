# YouTube Kids Portal - AI Instruction Guide (GEMINI.md)

This file contains the system architecture, file layouts, build pipelines, and mandatory guidelines for AI-assisted development.

---

## 🚀 System Architecture & Tech Stack

- **Application Type**: Safe YouTube Kids portal desktop app, local-first.
- **Backend (Desktop Wrapper)**:
  - **Wails v3 (Go)**: Lightweight wrapper.
  - **Asset Embedding**: Front-end static assets compiled into `www/` and embedded via Go's `embed.FS`.
  - **Local HTTP Server**: Runs on `127.0.0.1:18080` (falls back to a dynamic port if bound). Necessary to bypass YouTube embed referrer restrictions (prevents "Error 153").
  - **API endpoints**: `/api/videos`, `/api/tag-categories` (backed by Firestore).
- **Database**:
  - **Primary (Optional Cloud Sync)**: Google Cloud Firestore (native mode, configured via `FIRESTORE_PROJECT_ID` in `.env` or environment). Collections: `videos` (doc ID = YouTube ID) and `tag_categories` (doc ID = tag name).
  - **Local / Standalone**: IndexedDB (Dexie.js) for offline-first and zero-cloud standalone browsing.
- **Frontend**:
  - **Vite + TypeScript + Vanilla JS**: Ultra-fast pure scripting configuration without external frameworks (React/Vue).
  - **Styling**: Vanilla CSS (Indigo/Slate palette, premium gradients, micro-animations).
  - **Data Persistence**: Local-only IndexedDB (`Dexie.js`) & `localStorage`.

---

## 📁 Directory Structure

AI assistant MUST adhere to the following tree structure for all operations:

```
/
├── main.go               # Wails v3 entry point + database API routes (Firestore)
├── autoplay_linux.go         # [DO NOT DELETE] WebKitGTK autoplay fix (GTK4, default build)
├── autoplay_linux_gtk3.go    # [DO NOT DELETE] WebKitGTK autoplay fix (GTK3, `-tags gtk3` build)
├── autoplay_stub.go          # [DO NOT DELETE] No-op stub so Windows/macOS stay unchanged
├── README.md             # Project documentation (human-facing)
├── kids-theater          # Compiled binary output
├── scripts/
│   └── ingest-security-logs/  # Cloud Logging -> local OpenObserve back-fill
│       └── main.go            #   run with: make ingest-security (creds in ~/.config/kids-theater/ingest.env)
├── frontend/             # [EDIT TARGET] TS + Vite Frontend
│   ├── package.json
│   ├── vite.config.ts    # Configured to build into '../www'
│   └── src/
│       ├── main.ts       # Main UI controller (view state, PIN protection, event handling)
│       ├── videoService.ts # Data layer (Dexie CRUD + backend API sync middleware)
│       ├── api.ts        # Backend API client (/api/videos, /api/tag-categories)
│       ├── style.css     # CSS rules, themes, animations
│       └── db.ts         # IndexedDB (Dexie) configurations
├── web-app/              # [EDIT TARGET] Go + htmx Web Admin
│   ├── main.go           # Web app entry (htmx, CRUD against Firestore)
│   ├── repository/
│   │   ├── repository.go   # Repository interface
│   │   └── firestore.go    # Firestore implementation
│   └── templates/
│       ├── index.html
│       ├── videos.html
│       └── categories.html
└── www/                  # [READ-ONLY] Built static assets (NEVER EDIT DIRECTLY)
```

---

## 🛠️ Build & Development Commands

Always compile and sync frontend changes to backend using the provided `Makefile`.

- **Makefile Commands**:
  - `make build` : Builds frontend (`npm run build`) then compiles Go binary. (Recommended)
  - `make run`   : Builds frontend, compiles Go binary, and runs app.
  - `make dev`   : Launches Wails v3 hot-reloading development CLI.
  - `make clean` : Purges compiled binaries and frontend build artifacts.
  - `make scan`  : Runs Trivy filesystem scan (dependency CVEs, secrets, IaC misconfig). Trivy binary is resolved from PATH or `~/.local/bin/trivy`.
  - `make sast`  : Runs Semgrep SAST over Go/TS sources (code-level vulnerability patterns). Cloud Run TLS / cookie-Secure rules are excluded as not applicable. Semgrep is resolved from PATH or `~/.local/bin/semgrep`.

- **Manual Compilation Fallback**:
  1. `cd frontend && npm run build` (transpiles TS assets into `/www`)
  2. `go build -o kids-theater` (embeds `/www` into Go binary)

---

## 🔊 YouTube Autoplay on Linux (⚠️ DO NOT REMOVE)

WebKitGTK blocks audible autoplay without a user gesture by default. Tauri/wry enabled
it automatically (`WebsitePolicies(autoplay=ALLOW)`), which is why autoplay worked
before the migration to Wails. **Wails v3 does not expose this setting on Linux**, so
`autoplay_linux.go` / `autoplay_linux_gtk3.go` locate the native `WebKitWebView` and
apply the same policy on the `decide-policy` signal.

- The policy only takes effect if it is applied to the **main frame** navigation.
  Therefore `main.go` opens the window at `about:blank` and navigates to the real URL
  *after* the hook is installed (`enableAutoplay`). Do not "simplify" this back to a
  direct `URL` in `WebviewWindowOptions`.
- `autoplay_stub.go` keeps Windows/macOS behaviour identical to before. It is
  intentional, not dead code.
- Do not replace this with muted autoplay: in WebKitGTK, unmuting pauses playback.
- If a future Wails release adds a Linux autoplay option, delete these three files and
  the `go enableAutoplay(...)` call in `main.go`, then use the official option instead.

---

## ⚠️ AI Mandatory Guidelines

1. **Wails v3 Awareness**:
   - Backend logic, window creation, and local servers reside in `main.go`. This is Wails v3, not Electron or Tauri.
2. **Frontend Target**:
   - Write/edit files strictly within **`frontend/src/`**.
   - NEVER edit files in `www/` directly as they are overwritten upon build.
3. **No External Frameworks / Libraries**:
   - Do NOT add React, Vue, or Tailwind CSS. Maintain pure **Vanilla TypeScript + Vanilla CSS**.
4. **YouTube Player Integrity**:
   - Utilize `youtube-nocookie.com` inside an `iframe` to prevent external recommendations or search bar escapes. Maintain distraction-free constraints.
5. **Firestore First**:
   - Backend is Firestore (no `BACKEND` toggle; `BACKEND=bigquery` and `BACKEND=airtable` are retired).
   - Firestore collections: `videos` (document ID = YouTube 11-char ID; fields `videoId`, `title`, `tags`, `createdAt` Unix ms) and `tag_categories` (document ID = tag name; field `category`).
   - Credentials: `FIRESTORE_CREDENTIALS_PATH` > `gcp-bq-key.json` > ADC (`gcloud auth application-default login`) > metadata server on Cloud Run. `FIRESTORE_EMULATOR_HOST` is honoured for local testing.
   - Point reads/writes via document ID are the intended access pattern; avoid collection scans on hot paths.
6. **API Routes (kids-theater main.go)**:
   - `GET /api/videos` - List all videos
   - `POST /api/videos` - Create video (JSON body: `{id, title, tags, createdAt}`)
   - `PUT /api/videos/{id}` - Update video (JSON body: `{title, tags}`)
   - `DELETE /api/videos/{id}` - Delete video
   - `GET /api/tag-categories` - List all tag categories
   - `POST /api/tag-categories` - Create tag category
   - `PUT /api/tag-categories/{tag}` - Update category
   - `DELETE /api/tag-categories/{tag}` - Delete tag category
7. **Never Remove the Autoplay Workaround**:
   - `autoplay_linux.go`, `autoplay_linux_gtk3.go`, `autoplay_stub.go` and the `about:blank` start URL in `main.go` are deliberate. See "YouTube Autoplay on Linux" above before touching them.
8. **Web Admin Device Lock**:
   - `web-app/main.go` wraps its mux in `deviceLock`. When the `ACCESS_TOKEN` env var is set, the Cloud Run admin portal rejects any request lacking the matching `kt_access` cookie (planted once via `/?key=<token>` or the `/login` form); `DEVICE_UA` optionally pins a User-Agent substring.
   - Failed code guesses are metered by `loginGuard` (5 per IP per 10 min). Keep it per-IP only: a global cap would let an attacker lock the owner out of their own panel.
   - `clientIP` must read the **last** entry of `X-Forwarded-For`. Cloud Run's front end appends the peer address, so the first entry is attacker-controlled and spoofable.
   - Do not remove this middleware or replace it with an IP allow-list: mobile carrier IPs rotate and Cloud Run has no native IP filtering. Keep `ACCESS_TOKEN` out of the repository.
9. **Web Admin Title Autofill (YouTube Data API v3 & Official oEmbed)**:
   - In `web-app`, entering a YouTube URL in the add-video form fetches the title via `GET /videos/title?url=...` (JSON `{videoId, title}`) and fills the title input (user-typed titles are never overwritten).
   - `internal/youtube.FetchTitle` prefers the Data API when the `YOUTUBE_API_KEY` env var is set and falls back to YouTube's official `oEmbed` endpoint (`https://www.youtube.com/oembed`) otherwise (never scrape HTML watch pages).
   - Provide the key via `TF_VAR_youtube_api_key` or `terraform/terraform.tfvars`, then `make tf-apply` (injected as a Cloud Run env var). Never commit the key.
10. **Security Event Logging (Cloud Logging -> OpenObserve)**:
   - Device-lock events (unlock, reject_code, reject_key, reject_ua, throttled, denied) are emitted by `logSecurityEvent` in `web-app/main.go` as single-line JSON on stdout so Cloud Logging parses them into `jsonPayload`. Never log `ACCESS_TOKEN` or a submitted code.
   - `make ingest-security` (`scripts/ingest-security-logs`) back-fills those events into the local OpenObserve stream `kids_security`; Cloud Logging is the durable store, OpenObserve is only the viewer (the PC loses events when powered off).
   - OpenObserve credentials live in `~/.config/kids-theater/ingest.env` (outside the repository), never commit them.
11. **GCP Free Tier / Region Lock (`us-central1`) & Terraform IaC**:
    - Infrastructure is defined in `terraform/` (`make tf-plan` / `make tf-apply`). Keep all GCP resources (Cloud Run, Firestore `(default)`, Artifact Registry, Cloud Build staging GCS bucket) in **`us-central1`** to stay within Always Free quotas (Cloud Run 1 GiB/mo internet egress is North America only; GCS Always Free is `us-central1`/`us-east1`/`us-west1` single-region only).
    - Always deploy via `make deploy-web` (passes `--region=us-central1 --gcs-source-staging-dir=gs://run-sources-$(PROJECT_ID)-us-central1/cloudbuild-source`) so `gcloud builds submit` does not recreate a `US` multi-region `*_cloudbuild` bucket.
    - Keep personal `FIRESTORE_PROJECT_ID` in gitignored `.env` (and `terraform/terraform.tfvars`), never hardcoded in tracked files.
    - Keep the Artifact Registry cleanup policy (`delete-untagged` + `keep-latest-tagged`) on `cloud-run-source-deploy` to stay under 0.5 GB/mo.
    - Never commit `terraform/terraform.tfvars` or `terraform/*.tfstate*` (they contain `ACCESS_TOKEN`).

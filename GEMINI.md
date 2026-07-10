# YouTube Kids Portal - AI Instruction Guide (GEMINI.md)

This file contains the system architecture, file layouts, build pipelines, and mandatory guidelines for AI-assisted development.

---

## 🚀 System Architecture & Tech Stack

- **Application Type**: Safe YouTube Kids portal desktop app, local-first.
- **Backend (Desktop Wrapper)**:
  - **Wails v3 (Go)**: Lightweight wrapper.
  - **Asset Embedding**: Front-end static assets compiled into `www/` and embedded via Go's `embed.FS`.
  - **Local HTTP Server**: Runs on `127.0.0.1:18080` (falls back to a dynamic port if bound). Necessary to bypass YouTube embed referrer restrictions (prevents "Error 153").
  - **API endpoints**: `/api/videos`, `/api/tag-categories` via BigQuery (fallback: Airtable).
- **Database**:
  - **Primary**: Google BigQuery (`your-gcp-project-id.kids_theater`)
  - **Legacy**: Airtable (set `BACKEND=airtable` env var)
  - **Cache**: IndexedDB (Dexie.js) for offline-first browsing
- **Frontend**:
  - **Vite + TypeScript + Vanilla JS**: Ultra-fast pure scripting configuration without external frameworks (React/Vue).
  - **Styling**: Vanilla CSS (Indigo/Slate palette, premium gradients, micro-animations).
  - **Data Persistence**: Local-only IndexedDB (`Dexie.js`) & `localStorage`.

---

## 📁 Directory Structure

AI assistant MUST adhere to the following tree structure for all operations:

```
/
├── main.go               # Wails v3 entry point + BigQuery API routes
├── README.md             # Project documentation (human-facing)
├── kids-theater          # Compiled binary output
├── scripts/
│   ├── migrate-to-bigquery.js # Airtable->BigQuery migration script
│   └── ddl.sql               # BigQuery DDL
├── frontend/             # [EDIT TARGET] TS + Vite Frontend
│   ├── package.json
│   ├── vite.config.ts    # Configured to build into '../www'
│   └── src/
│       ├── main.ts       # Main UI controller (view state, PIN protection, event handling)
│       ├── videoService.ts # Data layer (Dexie CRUD + BQ/Airtable sync middleware)
│       ├── bigquery.ts   # BigQuery API client (replaces Airtable direct calls)
│       ├── style.css     # CSS rules, themes, animations
│       ├── db.ts         # IndexedDB (Dexie) configurations
│       └── airtable.ts   # Legacy Airtable syncing scripts
├── web-app/              # [EDIT TARGET] Go + htmx Web Admin
│   ├── main.go           # Web app entry (htmx, CRUD, BQ toggle via BACKEND env)
│   ├── repository/
│   │   ├── repository.go   # Repository interface
│   │   ├── airtable.go     # Airtable implementation
│   │   └── bigquery.go     # BigQuery implementation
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

- **Manual Compilation Fallback**:
  1. `cd frontend && npm run build` (transpiles TS assets into `/www`)
  2. `go build -o kids-theater` (embeds `/www` into Go binary)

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
5. **BigQuery First**:
   - Default backend is BigQuery (`BACKEND=bigquery`). Fallback to Airtable with `BACKEND=airtable`.
   - BigQuery tables: `your-gcp-project-id.kids_theater.videos` and `.tag_categories`.
   - ADC (Application Default Credentials) are required for BigQuery access.
6. **API Routes (kids-theater main.go)**:
   - `GET /api/videos` - List all videos
   - `POST /api/videos` - Create video (JSON body: `{id, title, tags, createdAt}`)
   - `PUT /api/videos/{id}` - Update video (JSON body: `{title, tags}`)
   - `DELETE /api/videos/{id}` - Delete video
   - `GET /api/tag-categories` - List all tag categories
   - `POST /api/tag-categories` - Create tag category
   - `PUT /api/tag-categories/{tag}` - Update category
   - `DELETE /api/tag-categories/{tag}` - Delete tag category

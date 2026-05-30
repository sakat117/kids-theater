# YouTube Kids Portal - AI Instruction Guide (GEMINI.md)

This file contains the system architecture, file layouts, build pipelines, and mandatory guidelines for AI-assisted development.

---

## 🚀 System Architecture & Tech Stack

- **Application Type**: Safe YouTube Kids portal desktop app, local-first.
- **Backend (Desktop Wrapper)**:
  - **Wails v3 (Go)**: Lightweight wrapper.
  - **Asset Embedding**: Front-end static assets compiled into `www/` and embedded via Go's `embed.FS`.
  - **Local HTTP Server**: Runs on `127.0.0.1:18080` (falls back to a dynamic port if bound). Necessary to bypass YouTube embed referrer restrictions (prevents "Error 153").
- **Frontend**:
  - **Vite + TypeScript + Vanilla JS**: Ultra-fast pure scripting configuration without external frameworks (React/Vue).
  - **Styling**: Vanilla CSS (Indigo/Slate palette, premium gradients, micro-animations).
  - **Data Persistence**: Local-only IndexedDB (`Dexie.js`) & `localStorage`.

---

## 📁 Directory Structure

AI assistant MUST adhere to the following tree structure for all operations:

```
/
├── main.go               # Wails v3 application entry point
├── README.md             # Project documentation (human-facing)
├── kids-theater          # Compiled binary output
├── frontend/             # [EDIT TARGET] TS + Vite Frontend
│   ├── package.json
│   ├── vite.config.ts    # Configured to build into '../www'
│   └── src/
│       ├── main.ts       # Main UI controller (view state, PIN protection, event handling)
│       ├── videoService.ts # Data layer (Dexie CRUD & Airtable synchronization middleware)
│       ├── style.css     # CSS rules, themes, animations
│       ├── db.ts         # IndexedDB (Dexie) configurations
│       └── airtable.ts   # Airtable syncing scripts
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

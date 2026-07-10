.PHONY: all build build-frontend build-backend run dev clean

# Resolve gcloud CLI location dynamically
GCLOUD := $(shell which gcloud 2>/dev/null || echo "$$HOME/google-cloud-sdk/bin/gcloud")

# デフォルトターゲット
all: build

# 1. フロントエンドのビルド (Vite + TypeScript)
build-frontend:
	@echo "=== Building Frontend (TypeScript & Vite) ==="
	cd frontend && npm run build

# 2. バックエンドのビルド (Wails v3 & Go)
build-backend:
	@echo "=== Building Backend (Wails v3 & Go) ==="
	go build -o kids-theater

# 3. フルビルド (フロントエンド -> バックエンドの順)
build: build-frontend build-backend
	@echo "=== Build Completed successfully! ==="
	@echo "Run './kids-theater' to start the application, or use 'make run'."

# 4. ビルドして実行
run: build
	@echo "=== Starting YouTube Kids Portal ==="
	./kids-theater

# 5. Wails v3 ホットリロード開発モードの起動
dev:
	@echo "=== Starting Wails v3 Development Mode ==="
	~/go/bin/wails3 dev

# 6. Web アプリのローカル実行 (Go + htmx)
run-web:
	@echo "=== Starting Go + htmx Web Portal locally ==="
	PORT=8080 go run ./web-app

# 7. Cloud Run へのデプロイ
deploy-web:
	@echo "=== Deploying Web Portal to GCP Cloud Run ==="
	$(GCLOUD) builds submit --config cloudbuild.yaml
	$(GCLOUD) run deploy kids-theater-admin --image us-central1-docker.pkg.dev/your-gcp-project-id/cloud-run-source-deploy/kids-theater-admin:latest --region us-central1 --port 8080 --allow-unauthenticated --max-instances 1

# 8. クリーンアップ
clean:
	@echo "=== Cleaning up build artifacts ==="
	rm -f kids-theater
	rm -f web-app-bin
	rm -rf www/assets/*

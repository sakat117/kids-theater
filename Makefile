.PHONY: all build build-frontend build-backend run dev clean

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

# 6. クリーンアップ
clean:
	@echo "=== Cleaning up build artifacts ==="
	rm -f kids-theater
	rm -rf www/assets/*

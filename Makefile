.PHONY: all build build-frontend build-backend run dev clean ingest-security tf-plan tf-apply scan sast test

-include .env

# Resolve gcloud CLI location dynamically
GCLOUD := $(shell which gcloud 2>/dev/null || echo "$$HOME/google-cloud-sdk/bin/gcloud")

# Resolve GCP project & region from .env or active gcloud configuration
PROJECT_ID ?= $(or $(FIRESTORE_PROJECT_ID),$(shell $(GCLOUD) config get-value project 2>/dev/null))
REGION ?= us-central1

# Resolve trivy location dynamically (PATH first, then ~/.local/bin)
TRIVY := $(shell command -v trivy 2>/dev/null || echo "$$HOME/.local/bin/trivy")

# Resolve semgrep location dynamically (PATH first, then ~/.local/bin)
SEMGREP := $(shell command -v semgrep 2>/dev/null || echo "$$HOME/.local/bin/semgrep")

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
# 注意: --allow-unauthenticated は「Cloud Run の入口」を公開するだけで、
# アプリ側の ACCESS_TOKEN によるデバイスロックが有効なら実質的な防御になる。
deploy-web:
	@test -n "$(PROJECT_ID)" || (echo "PROJECT_ID is required: set FIRESTORE_PROJECT_ID in .env or configure gcloud project"; exit 1)
	@echo "=== Deploying Web Portal to GCP Cloud Run (project: $(PROJECT_ID), region: $(REGION)) ==="
	$(GCLOUD) builds submit --config cloudbuild.yaml --project=$(PROJECT_ID) --region=$(REGION) --substitutions=_REGION=$(REGION) --gcs-source-staging-dir=gs://run-sources-$(PROJECT_ID)-$(REGION)/cloudbuild-source
	$(GCLOUD) run deploy kids-theater-admin --project=$(PROJECT_ID) --image $(REGION)-docker.pkg.dev/$(PROJECT_ID)/cloud-run-source-deploy/kids-theater-admin:latest --region $(REGION) --port 8080 --allow-unauthenticated --max-instances 1 --update-env-vars FIRESTORE_PROJECT_ID=$(PROJECT_ID)

# 8. デバイスロック用トークンの生成 (標準出力に表示)
#    小文字英数字のみ・紛らわしい 0/1/l/o を除外・ハイフンなし (80bit)
gen-token:
	@LC_ALL=C tr -dc 'a-km-np-z2-9' < /dev/urandom | head -c 16; echo

# 9. アクセストークンを Cloud Run に設定してデバイスロックを有効化
#   例: make set-access-token TOKEN=$(make -s gen-token) UA=iPhone
#       make set-access-token TOKEN=xxxx UA=   # User-Agent 制限なし
UA ?= iPhone
set-access-token:
	@test -n "$(TOKEN)" || (echo "TOKEN is required: make set-access-token TOKEN=xxxx"; exit 1)
	@if [ -n "$(UA)" ]; then \
	  $(GCLOUD) run services update kids-theater-admin --region us-central1 --update-env-vars ACCESS_TOKEN=$(TOKEN),DEVICE_UA=$(UA); \
	else \
	  $(GCLOUD) run services update kids-theater-admin --region us-central1 --update-env-vars ACCESS_TOKEN=$(TOKEN) --remove-env-vars DEVICE_UA; \
	fi

# 10. トークンを再発行して即時反映 (端末の紛失・機種変更時に古い許可を無効化)
#     例: make rotate-access-token           # UA は iPhone のまま
#         make rotate-access-token UA=       # User-Agent 制限を外す
rotate-access-token:
	@TOKEN=$$(LC_ALL=C tr -dc 'a-km-np-z2-9' < /dev/urandom | head -c 16); \
	if [ -n "$(UA)" ]; then \
	  $(GCLOUD) run services update kids-theater-admin --region us-central1 --update-env-vars ACCESS_TOKEN=$$TOKEN,DEVICE_UA=$(UA) >/dev/null || exit 1; \
	else \
	  $(GCLOUD) run services update kids-theater-admin --region us-central1 --update-env-vars ACCESS_TOKEN=$$TOKEN --remove-env-vars DEVICE_UA >/dev/null || exit 1; \
	fi; \
	echo "新しいアクセスコード: $$TOKEN"

# 11. デバイスロックを解除 (誰でもアクセス可能に戻す)
unset-access-token:
	$(GCLOUD) run services update kids-theater-admin --region us-central1 --remove-env-vars ACCESS_TOKEN,DEVICE_UA

# 12. セキュリティイベントの取り込み: Cloud Logging -> ローカル OpenObserve
#     認証情報は ~/.config/kids-theater/ingest.env (リポジトリ外) に保存
ingest-security:
	@go run ./scripts/ingest-security-logs

# 13. Terraform (GCP インフラのドリフト検知・適用)
tf-plan:
	cd terraform && terraform plan

tf-apply:
	cd terraform && terraform apply

# 13. クリーンアップ
clean:
	@echo "=== Cleaning up build artifacts ==="
	rm -f kids-theater
	rm -f web-app-bin
	rm -rf www/assets/*

# 14. Trivy セキュリティスキャン (依存 CVE・シークレット・IaC 誤設定; Git 管理外のローカル秘密ファイルは除外)
scan:
	@test -x "$(TRIVY)" || (echo "trivy not found: expected at $(TRIVY)"; exit 1)
	$(TRIVY) fs --scanners vuln,secret,misconfig \
		--skip-dirs .crush,terraform/.terraform,frontend/node_modules \
		--skip-files .env,terraform/terraform.tfvars,terraform/terraform.tfstate,terraform/terraform.tfstate.backup,gcp-bq-key.json \
		.

# 15. Semgrep SAST スキャン (Go/TS のコードレベル脆弱性パターン)
#     use-tls / cookie-missing-secure は除外: TLS は Cloud Run プラットフォーム側で終端され、
#     クッキーの Secure フラグは isSecureRequest() で動的に設定済み
sast:
	@test -x "$(SEMGREP)" || (echo "semgrep not found: expected at $(SEMGREP)"; exit 1)
	$(SEMGREP) scan --config p/golang --config p/javascript --config p/typescript --metrics=off \
		--exclude-rule go.lang.security.audit.net.use-tls.use-tls \
		--exclude-rule go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure \
		--exclude www --exclude frontend/node_modules --exclude frontend/dist .

# 16. ユニットテストの実行
test:
	go test -v ./internal/... ./web-app/...

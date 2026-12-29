# Kids Theater (キッズ専用セーフ動画ポータル)

保護者が選んだ特定の YouTube 動画だけを、子どもが関連動画や検索窓などの誘惑なしに安心して視聴できるようにするための、**Wails v3 (Go) + TypeScript** 製の軽量デスクトップアプリケーション（および任意のスマホ管理用 Web ポータル）です。

---

## 特徴

- **誘惑のない子ども向け視聴画面**
  - 保護者が登録した動画だけをグリッド表示し、YouTube 公式の埋め込みプレイヤー（`youtube-nocookie.com/embed` / YouTube IFrame Player API）でモーダル再生します。
  - コメント欄・検索バー・無関係なおすすめ動画一覧に迷い込む導線を抑え、選んだ動画だけに集中できます。
- **2階層カテゴリ＆タグ絞り込み・連続再生**
  - 「大分類カテゴリ → タグ」のアコーディオン絞り込みやキーワード検索に対応。
  - 絞り込んだ動画リストの**連続再生・逆順再生・シャッフル再生**に対応しています。
- **設定ゼロのローカル単体動作 ＆ 任意のクラウド同期**
  - **スタンドアロンモード（デフォルト）**: クラウド設定なしでビルド後すぐ動作し、動画データはローカルの IndexedDB（`Dexie.js`）に保存されます。
  - **クラウド同期モード（任意）**: Google Cloud Firestore と連携することで、外出先からスマートフォンの Web 管理画面（Go + htmx on Cloud Run）で動画・タグ大分類を追加・編集し、自宅 PC のアプリと同期できます。
- **保護者用 PIN 保護とデバイスロック**
  - デスクトップアプリ側の設定画面は PIN コード（初回起動後にデフォルト `0000` から変更推奨）で保護。
  - Cloud Run 管理ポータルは共有シークレット（`ACCESS_TOKEN`）による `HttpOnly` Cookie デバイスロック・ホモグリフ吸収入力・IP 単位のレート制限を備えています。

---

## アーキテクチャと構成

```text
/
├── main.go                    # Wails v3 デスクトップ本体 + ローカル HTTP/API サーバー
├── autoplay_linux*.go         # Linux (WebKitGTK) クリック再生時の autoplay ポリシー適用
├── autoplay_stub.go           # Windows / macOS 用スタブ
├── frontend/                  # Vite + Vanilla TypeScript + Vanilla CSS (IndexedDB / Dexie.js)
├── web-app/                   # スマホ管理用 Web ポータル (Go + htmx + Firestore)
├── internal/
│   ├── youtube/               # YouTube ID 抽出・タイトル取得 (Data API v3 / 公式 oEmbed)
│   ├── openobserve/           # ローカル OpenObserve への視聴ログ送信クライアント (任意)
│   ├── cache/                 # インメモリ TTL キャッシュ
│   └── httputil/              # JSON レスポンスヘルパー
├── scripts/
│   └── ingest-security-logs/  # Cloud Logging -> ローカル OpenObserve 監査ログ取り込み (任意)
└── terraform/                 # GCP インフラ定義 (Always Free 無料枠維持構成)
```

- **なぜローカル HTTP サーバー（`127.0.0.1:18080`）を経由するのか？**
  - YouTube 公式の埋め込みプレイヤーは有効な HTTP Referer / Origin を要求するため（ファイルスキーム等からの直接埋め込みはエラー 153 になる）、アプリ内部で `127.0.0.1` 限定のローカルサーバーを起動してフロントエンドを配信しています。外部サイトからのクロスオリジン変更リクエストは `Origin` / `Sec-Fetch-Site` 検証で遮断されます。

---

## クイックスタート（ローカル単体モード・クラウド不要）

### 1. 必要な環境
- **Go** 1.26 以上
- **Node.js** 20 以上 / npm
- **Linux (Ubuntu / Debian 系) のシステム開発パッケージ**（Wails v3 が CGO + GTK4 / WebKitGTK を使用するため）:

```bash
sudo apt update && sudo apt install -y build-essential pkg-config libgtk-4-dev libwebkitgtk-6.0-dev
```

### 2. ビルドと起動

```bash
# フロントエンド (TypeScript -> www/) と Go バイナリを一括ビルド
make build

# 起動
./kids-theater
```

起動後、右上の歯車アイコン（初期 PIN: `0000`）からタイトル・PIN の変更および動画の追加が行えます。

---

## クラウド同期 ＆ スマホ管理ポータルの構築（任意 / GCP 無料枠構成）

スマートフォンから動画リストやタグ大分類を管理したい場合は、Google Cloud Firestore + Cloud Run をセルフホストできます。

### 1. ローカル環境変数の設定

`.env.example` を `.env`（Git 管理外）にコピーし、ご自身の GCP プロジェクト ID を設定します。

```bash
cp .env.example .env
# .env 内の FIRESTORE_PROJECT_ID=<YOUR_PROJECT_ID> を編集
```

認証情報は `FIRESTORE_CREDENTIALS_PATH`、または `gcloud auth application-default login`（ADC）を利用します。

### 2. Terraform による GCP リソース作成（Always Free 無料枠維持ルール）

Google Cloud の Always Free 枠に収めるため、[terraform/main.tf](./terraform/main.tf) では関連リソースをすべて **`us-central1`（北米シングルリージョン）** に統一しています。

| リソース | 設定のポイント | 無料枠維持の理由 |
|---|---|---|
| **Cloud Run** (`kids-theater-admin`) | `us-central1` / `min=0` / `max=1` / リクエスト課金 | インターネット下り 1 GiB/月 無料枠は北米リージョンのみ対象 |
| **Firestore** (`(default)`) | `us-central1` / Native モード | Cloud Run と同一リージョンに配置しリージョン間通信課金を防止 |
| **GCS ステージングバケット** | `us-central1` シングルリージョン / 7日自動削除 | デフォルトの `US` マルチリージョン `*_cloudbuild` バケットは無料枠対象外 |
| **Artifact Registry** | `us-central1` / 最新1世代のみ保持 | 0.5 GB/月 無料枠を超えないよう古いイメージを自動クリーンアップ |

```bash
cp terraform/terraform.tfvars.example terraform/terraform.tfvars
# terraform/terraform.tfvars に project_id や access_token 等を記入（Git 管理外）

make tf-plan
make tf-apply
```

### 3. Web 管理ポータルのデプロイとデバイスロック

```bash
# Cloud Run へビルド＆デプロイ（.env または gcloud のデフォルトプロジェクトを使用）
make deploy-web

# デバイスロック用アクセスコード (80bit) を生成して Cloud Run に設定
make gen-token
make set-access-token TOKEN=<生成したトークン> UA=iPhone   # UA 制限なしの場合は UA=
```

設定後は、許可したいスマートフォンのブラウザで一度だけ `https://<YOUR_CLOUD_RUN_URL>/login` を開いてアクセスコードを入力すると、`HttpOnly` Cookie が保存され以降は通常アクセスできるようになります。端末紛失・機種変更時は `make rotate-access-token` で即座に旧端末の Cookie を失効させられます。

### 4. 動画タイトルの自動取得について
Web 管理ポータルで YouTube URL を入力すると、自動的に動画タイトルを取得して入力欄を補完します。
- 環境変数 `YOUTUBE_API_KEY`（YouTube Data API v3）が設定されている場合は Data API を優先使用し、未設定時（または失敗時）は **YouTube 公式の oEmbed エンドポイント**（API キー不要）へフォールバックします。Web ページの HTML スクレイピングは行いません。

---

## テスト・セキュリティスキャン

```bash
make test   # Go ユニットテスト実行
make scan   # Trivy による依存パッケージ CVE・シークレット・IaC 検査
make sast   # Semgrep による Go / TypeScript 静的解析 (SAST)
```

---

## Linux (WebKitGTK) における自動再生の補足

Wails v3 は Linux (WebKitGTK) 向けの autoplay ポリシー設定 API をまだ公開していないため、既定では動画カードをクリックしても再生が開始されません。本アプリでは `autoplay_linux.go` / `autoplay_linux_gtk3.go` によりネイティブ WebView の `decide-policy` シグナルへポリシーを適用し、メインフレーム遷移前にフックを有効化するため `about:blank` からローカル URL へ遷移させています。

---

## 免責事項・YouTube 利用規約および商標について

- **非公式プロジェクト**: 本ソフトウェアは個人開発のオープンソースプロジェクトであり、YouTube または Google LLC と提携・承認・後援関係にはありません。「YouTube」は Google LLC の商標または登録商標です。
- **公式プレイヤーの利用と広告について**: 本アプリは **YouTube 公式の埋め込みプレイヤー（`youtube-nocookie.com/embed` / YouTube IFrame Player API）** をそのまま使用して動画を再生します。**広告のブロック・除去・改変・回避機能や、動画・音声ストリームのダウンロード／リッピング機能は一切含まれていません。** 埋め込みプレイヤー内における広告配信の有無や挙動はすべて YouTube 側の仕様・制御に従います。
- **規約への準拠**: 本ソフトウェアをビルド・運用（特に `YOUTUBE_API_KEY` を用いて YouTube Data API Services を利用）する場合は、[YouTube 利用規約](https://www.youtube.com/t/terms)、[YouTube API サービス利用規約](https://developers.google.com/youtube/terms/api-services-terms-of-service)、および [Google プライバシー ポリシー](https://policies.google.com/privacy) を遵守してください。

---

## ライセンス

[MIT License](./LICENSE)

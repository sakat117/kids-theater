<div align="center">
  <img src="./assets/icon.png" alt="Kids Theater Icon" width="110" />

  <h1>Kids Theater（キッズシアター）</h1>

  <p>
    <strong>保護者が選んだ動画だけを、関連動画や検索窓の誘惑なしに安心して楽しめるキッズ専用セーフ動画ポータル</strong>
  </p>

  <p>
    <a href="https://github.com/sakat117/kids-theater/actions/workflows/ci.yml"><img src="https://github.com/sakat117/kids-theater/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <img src="https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white" alt="Go 1.26+" />
    <img src="https://img.shields.io/badge/Wails-v3-DF2935" alt="Wails v3" />
    <img src="https://img.shields.io/badge/Frontend-Vanilla_TS_%2B_Vite-3178C6?logo=typescript&logoColor=white" alt="Vanilla TypeScript + Vite" />
    <img src="https://img.shields.io/badge/Cloud_Sync-Firestore_%26_Cloud_Run_(Optional)-4285F4?logo=googlecloud&logoColor=white" alt="Optional Firestore & Cloud Run" />
    <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-10b981" alt="MIT License" /></a>
  </p>

  <p>
    <a href="#主な特徴">主な特徴</a> •
    <a href="#スクリーンショット">スクリーンショット</a> •
    <a href="#2つの動作モード">2つの動作モード</a> •
    <a href="#アーキテクチャ">アーキテクチャ</a> •
    <a href="#クイックスタートローカル単体モード">クイックスタート</a> •
    <a href="#クラウド同期--スマホ管理ポータルの構築任意">スマホ管理・クラウド同期</a> •
    <a href="#セキュリティと技術的な工夫">セキュリティ・技術詳細</a>
  </p>
</div>

<p align="center">
  <img src="./docs/images/desktop-home.png" alt="Kids Theater デスクトップ画面" width="100%" />
</p>

---

## 背景・解決したい課題

子どもに YouTube で知育動画・音楽・図鑑動画を見せたい場面でも、通常の動画サイトでは以下のような悩みがつきものです。

- 次々と表示される**関連動画やおすすめ一覧**から、意図しない動画へどんどん脱線してしまう
- **検索バーやコメント欄**に触れてしまい、年齢に合わないコンテンツへ迷い込む
- 自動再生が止まらず、**「ここまで見たらおしまい」の区切り**をつけにくい

**Kids Theater** は、**「保護者がホワイトリスト登録した YouTube 動画だけ」**をシンプルなカード画面に並べ、YouTube 公式のプライバシー強化埋め込みプレイヤー（`youtube-nocookie.com/embed`）でモーダル再生する **Wails v3 (Go) + Vanilla TypeScript** 製の軽量デスクトップアプリです。  
さらに任意でクラウド同期を有効にすると、外出先から**スマートフォンの Web 管理画面**で動画を追加・整理し、自宅 PC と同期できます。

---

## 主な特徴

| 機能 | 概要 |
|---|---|
| 🎬 **誘惑ゼロの視聴体験** | コメント欄・検索窓・外部おすすめ動画一覧への導線を抑え、保護者が選んだ動画だけをグリッド表示＆モーダル再生します。 |
| 🗂️ **2階層カテゴリ＆タグ絞り込み** | 「大分類カテゴリ（おんがく・かがく等）→ 個別タグ」のアコーディオン絞り込みとキーワード検索に対応。カテゴリ間は AND、同一カテゴリ内は OR で柔軟に絞り込めます。 |
| ▶️ **連続・逆順・シャッフル再生** | 現在の絞り込み結果だけをプレイリストとして**連続再生・逆順再生・シャッフル再生**可能。リストの最後まで再生すると自動でプレイヤーが閉じ、見すぎを防ぎます。 |
| 💻 **設定ゼロのローカル単体動作** | クラウド設定なしでビルド後すぐに動作。データはローカルの IndexedDB（`Dexie.js`）に保存され、完全スタンドアロンで使えます。 |
| 📱 **スマホ Web 管理＆クラウド同期（任意）** | Cloud Run（Go + htmx）と Firestore を連携させると、スマホから YouTube URL を貼るだけで**タイトル自動取得＆タグ付け**が可能。自宅 PC 側へワンクリック／起動時自動同期されます。 |
| 🔐 **PIN 保護＆デバイスロック** | デスクトップの設定画面は保護者 PIN で保護。スマホ管理ポータルは 80bit 共有トークンによる `HttpOnly` Cookie デバイスロックと IP 別レート制限を備えています。 |

---

## スクリーンショット

### デスクトップアプリ（子ども向け視聴画面 ＆ 保護者設定）

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/images/desktop-filter.png" alt="2階層カテゴリ＆タグ絞り込み" width="100%" /><br />
      <sub><strong>2階層カテゴリ ＆ タグ絞り込み</strong><br />大分類を選ぶと子タグのアコーディオンが展開。絞り込んだ結果だけをそのまま連続再生できます。</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/images/desktop-player.png" alt="誘惑のない連続再生プレイヤー" width="100%" /><br />
      <sub><strong>モーダル連続再生プレイヤー</strong><br />YouTube 公式埋め込みプレイヤーで再生。下部バーで前後移動や逆順・シャッフル切替が行えます。</sub>
    </td>
  </tr>
</table>

<details>
  <summary><strong>🔧 保護者設定モーダル（PIN ロック解除後）を見る</strong></summary>
  <br />
  <p align="center">
    <img src="./docs/images/desktop-settings.png" alt="保護者設定モーダル" width="82%" /><br />
    <sub>サイトタイトルの変更、4桁 PIN の更新、動画の追加・削除をまとめて管理できます（各動画カード右上の鉛筆ボタンからタイトル・タグの素早い編集も可能）。</sub>
  </p>
</details>

---

### スマートフォン用 Web 管理ポータル（任意・Cloud Run / Go + htmx）

外出先やリビングのスマートフォンから、PC を開かずに見せたい動画をサッと追加・分類できるモバイル最適化ポータルです。

<table>
  <tr>
    <td width="33%" align="center">
      <img src="./docs/images/mobile-login.png" alt="デバイスロック画面" width="100%" /><br />
      <sub><strong>1. デバイスロック (<code>/login</code>)</strong><br />初回のみアクセスコードを入力して <code>HttpOnly</code> Cookie を付与。未許可端末を遮断します。</sub>
    </td>
    <td width="33%" align="center">
      <img src="./docs/images/mobile-videos.png" alt="モバイル動画登録・一覧画面" width="100%" /><br />
      <sub><strong>2. 動画登録・タイトル自動取得</strong><br />YouTube URL を貼るとタイトルを自動補完。チップ形式のタグピッカーで素早く分類できます。</sub>
    </td>
    <td width="33%" align="center">
      <img src="./docs/images/mobile-categories.png" alt="大分類マスタ管理画面" width="100%" /><br />
      <sub><strong>3. 大分類マスタ管理</strong><br />各タグがどの大分類カテゴリに属するかを htmx インライン選択で即座に編集・並び替えできます。</sub>
    </td>
  </tr>
</table>

---

## 2つの動作モード

用途に合わせて、**クラウド不要のローカル単体モード**から始めて、必要になったタイミングで**クラウド同期モード**へ移行できます。

| 項目 | スタンドアロンモード（デフォルト） | クラウド同期モード（任意） |
|---|---|---|
| **GCP / クラウド設定** | **不要**（設定ファイルなしで即動作） | Google Cloud プロジェクトが必要（Always Free 無料枠構成） |
| **データ保存先** | ローカル IndexedDB（`Dexie.js`）のみ | IndexedDB ⇄ Cloud Firestore（Tombstone 削除伝播対応） |
| **動画の追加・編集** | デスクトップアプリの保護者設定画面 | デスクトップ ＋ **スマホ用 Web 管理ポータル** |
| **タイトル自動取得** | 手動入力 | YouTube Data API v3 または公式 oEmbed で自動補完 |
| **おすすめ用途** | まずは手軽に試したい・自宅 PC だけで完結させたい | 親のスマホで隙間時間に見せたい動画をストックしたい |

---

## アーキテクチャ

```mermaid
flowchart TB
    subgraph Desktop["自宅 PC（Kids Theater デスクトップアプリ / Wails v3）"]
        WV["WebView UI<br/>(Vanilla TS + CSS)"]
        IDB[("IndexedDB<br/>(Dexie.js)")]
        LSRV["ローカル HTTP/API サーバー<br/>(127.0.0.1:18080 + localAPIGuard)"]
        WV <--> IDB
        WV <--> LSRV
    end

    YT["YouTube 公式埋め込みプレイヤー<br/>(youtube-nocookie.com/embed)"]
    WV -->|"IFrame Player API"| YT

    subgraph Cloud["Google Cloud（任意・us-central1 無料枠構成）"]
        CR["スマホ用 Web 管理ポータル<br/>(Cloud Run / Go + htmx + deviceLock)"]
        FS[("Cloud Firestore<br/>(videos / tag_categories)")]
        CR <--> FS
    end

    PHONE["保護者のスマートフォン"] -->|"HttpOnly Cookie 認証"| CR
    CR -.->|"タイトル自動取得"| OEMBED["YouTube Data API v3<br/>/ 公式 oEmbed"]
    LSRV <-.->|"任意: 起動時 & ワンクリック同期"| FS

    subgraph Telemetry["ローカル観測基盤（任意）"]
        OO[("OpenObserve (Local)<br/>kids_watch / kids_security")]
    end
    LSRV -.->|"任意: 視聴イベント送信"| OO
```

### ディレクトリ構成

```text
/
├── main.go                    # Wails v3 デスクトップ本体 + ローカル HTTP/API サーバー
├── autoplay_linux*.go         # Linux (WebKitGTK) クリック再生時の autoplay ポリシー適用
├── autoplay_stub.go           # Windows / macOS 用スタブ
├── frontend/                  # デスクトップ UI (Vite + Vanilla TypeScript + Vanilla CSS + Dexie.js)
├── web-app/                   # スマホ管理用 Web ポータル (Go + htmx + Firestore)
├── internal/
│   ├── youtube/               # YouTube ID 抽出・タイトル取得 (Data API v3 / 公式 oEmbed)
│   ├── openobserve/           # ローカル OpenObserve への視聴ログ送信クライアント (任意)
│   ├── cache/                 # インメモリ TTL キャッシュ
│   └── httputil/              # JSON レスポンスヘルパー
├── scripts/
│   └── ingest-security-logs/  # Cloud Logging -> ローカル OpenObserve 監査ログ取り込み (任意)
├── terraform/                 # GCP インフラ定義 (us-central1 Always Free 無料枠維持構成)
└── docs/images/               # README 用スクリーンショット
```

---

## クイックスタート（ローカル単体モード）

クラウド設定や API キーは一切不要です。ビルド後すぐに単体デスクトップアプリとして利用できます。

### 1. 必要な開発環境

- **Go** `1.26` 以上
- **Node.js** `20` 以上 / `npm`
- **Linux (Ubuntu / Debian 系) のシステムパッケージ**（Wails v3 が CGO + GTK4 / WebKitGTK を利用するため）:

```bash
sudo apt update && sudo apt install -y build-essential pkg-config libgtk-4-dev libwebkitgtk-6.0-dev
```

> [!NOTE]
> 古いディストリビューション等で GTK3 / WebKit2GTK 4.1 を使う場合は `-tags gtk3` ビルドにも対応しています（`autoplay_linux_gtk3.go`）。

### 2. ビルドと起動

```bash
# リポジトリのクローンとフロントエンド依存関係のインストール
git clone https://github.com/sakat117/kids-theater.git
cd kids-theater
(cd frontend && npm ci)

# フロントエンド (TypeScript -> www/) と Go バイナリを一括ビルド
make build

# アプリの起動
./kids-theater
```

### 3. 初回起動後のおすすめ手順

1. 画面右上の **歯車アイコン（保護者設定）** をクリックし、初期 PIN `0000` を入力して開きます。
2. **「PINの変更」** から、お子さまに推測されない 4 桁の暗証番号へ変更します。
3. **「動画の追加」** に見せたい YouTube 動画の URL（または 11 文字の動画 ID）、表示タイトル、カンマ区切りのタグを入力して追加します。
4. 絞り込みバーや **「連続再生」「逆から」「シャッフル」** ボタンからすぐに視聴を始められます。

---

## クラウド同期 ＆ スマホ管理ポータルの構築（任意）

スマートフォンから動画リストやタグ大分類を管理したい場合は、Google Cloud Firestore + Cloud Run をご自身のプロジェクトにセルフホストできます。

### 1. ローカル環境変数の設定

`.env.example` を `.env`（Git 管理外）にコピーし、ご自身の GCP プロジェクト ID を設定します。

```bash
cp .env.example .env
# .env 内の FIRESTORE_PROJECT_ID=<YOUR_PROJECT_ID> を編集
```

デスクトップアプリからの Firestore 認証には、`FIRESTORE_CREDENTIALS_PATH` または `gcloud auth application-default login`（ADC）を利用します。クラウド設定が検出されると、デスクトップ画面右上に**同期ボタン（↻）**が自動表示されます。

### 2. Terraform による GCP リソース作成（Always Free 無料枠維持ルール）

Google Cloud の Always Free 無料枠に収めるため、[terraform/main.tf](./terraform/main.tf) では関連リソースをすべて **`us-central1`（北米シングルリージョン）** に統一しています。

| リソース | 設定のポイント | 無料枠維持の理由 |
|---|---|---|
| **Cloud Run** (`kids-theater-admin`) | `us-central1` / `min=0` / `max=1` / リクエスト課金 | インターネット下り 1 GiB/月 無料枠は北米リージョンのみ対象 |
| **Firestore** (`(default)`) | `us-central1` / Native モード | Cloud Run と同一リージョンに配置しリージョン間通信課金を防止 |
| **GCS ステージングバケット** | `us-central1` シングルリージョン / 7日自動削除 | デフォルトの `US` マルチリージョン `*_cloudbuild` バケットは無料枠対象外 |
| **Artifact Registry** | `us-central1` / 最新1世代のみ保持 | 0.5 GB/月 無料枠を超えないよう古いコンテナイメージを自動削除 |

```bash
cp terraform/terraform.tfvars.example terraform/terraform.tfvars
# terraform/terraform.tfvars に project_id や access_token 等を記入（Git 管理外）

make tf-plan
make tf-apply
```

### 3. Web 管理ポータルのデプロイとデバイスロック

```bash
# Cloud Run へビルド＆デプロイ（ステージングバケットも us-central1 を明示指定）
make deploy-web

# デバイスロック用アクセスコード (80bit・紛らわしい文字除外) を生成して Cloud Run に設定
make gen-token
make set-access-token TOKEN=<生成したトークン> UA=iPhone   # User-Agent 制限なしの場合は UA=
```

- 許可したいスマートフォンのブラウザで一度だけ `https://<YOUR_CLOUD_RUN_URL>/login` を開き、アクセスコードを入力すると `HttpOnly` Cookie が保存され、次回以降はそのままアクセスできます。
- 端末の紛失や機種変更時は `make rotate-access-token` を実行するだけで、古い端末の Cookie を即座に無効化できます。

### 4. 動画タイトルの自動取得仕様

Web 管理ポータルで YouTube URL を入力すると、動画タイトルを自動取得して入力欄を補完します（手入力済みのタイトルを上書きすることはありません）。
- 環境変数 `YOUTUBE_API_KEY`（YouTube Data API v3）が設定されている場合は Data API を優先使用します。
- 未設定時（または API 失敗時）は **YouTube 公式の oEmbed エンドポイント**（API キー不要）へフォールバックします。HTML 視聴ページのスクレイピングは一切行いません。

---

## 任意機能：OpenObserve による視聴ログ・監査ログ分析

ローカル PC 上で [OpenObserve](https://openobserve.ai/) を動かしている場合、外部クラウドへ視聴履歴を送ることなく、ご家庭内だけで視聴傾向やセキュリティイベントを可視化できます（未設定時は完全に無効化されます）。

- **視聴テレメトリ（`kids_watch` / `kids_watch_tags` ストリーム）**
  - `.env` に `OO_URL` / `OO_USER` / `OO_PASSWORD`（任意で `OO_ORG`）を設定すると、動画の再生開始・再生終了・視聴秒数・完走有無・再生モード・カテゴリ／タグ内訳をベストエフォートで記録します。
- **Cloud Run デバイスロック監査ログの取り込み（`kids_security` ストリーム）**
  - Web 管理ポータルの認証イベント（`unlock`, `reject_code`, `throttled`, `denied` 等）は Cloud Logging に構造化 JSON として記録されます（トークンや入力コード自体は一切ログ出力しません）。
  - `~/.config/kids-theater/ingest.env` に接続情報を配置して `make ingest-security` を実行すると、Cloud Logging からローカルの OpenObserve へ差分バックフィルできます。

---

## Makefile コマンド一覧

| コマンド | 内容 |
|---|---|
| `make build` | フロントエンド（`frontend/` → `www/`）とデスクトップ Go バイナリを一括ビルド |
| `make run` | フルビルド後に `./kids-theater` を起動 |
| `make dev` | Wails v3 ホットリロード開発モードを起動 |
| `make run-web` | スマホ管理用 Web ポータル（`web-app/`）をローカル（`:8080`）で起動 |
| `make deploy-web` | Cloud Build & Cloud Run（`us-central1`）へ Web 管理ポータルをデプロイ |
| `make gen-token` | デバイスロック用の 80bit ランダムアクセスコードを生成 |
| `make set-access-token` | Cloud Run に `ACCESS_TOKEN`（および任意の `DEVICE_UA`）を設定 |
| `make rotate-access-token` | 新しいアクセスコードを再発行して Cloud Run へ即時反映（旧端末の失効） |
| `make unset-access-token` | Cloud Run のデバイスロック環境変数を解除 |
| `make tf-plan` / `make tf-apply` | Terraform による GCP インフラの差分確認・適用 |
| `make ingest-security` | Cloud Logging のセキュリティイベントをローカル OpenObserve へ取り込み |
| `make test` | Go パッケージ（認証・レート制限・CSRF 防御・YouTube ID 解析等）のユニットテスト |
| `make scan` | Trivy による依存 CVE・シークレット混入・IaC 設定スキャン |
| `make sast` | Semgrep による Go / TypeScript 静的セキュリティ解析 (SAST) |
| `make clean` | ビルド成果物（バイナリ・生成アセット）の削除 |

---

## セキュリティと技術的な工夫

セキュリティポリシーおよび脅威モデルの詳細は [SECURITY.md](./SECURITY.md) を参照してください。

```bash
make test   # Go ユニットテスト実行
make scan   # Trivy による依存パッケージ CVE・シークレット・IaC 検査
make sast   # Semgrep による Go / TypeScript 静的解析 (SAST)
```

- **なぜローカル HTTP サーバー（`127.0.0.1:18080`）を経由するのか？**
  - YouTube 公式の埋め込みプレイヤーは有効な HTTP `Referer` / `Origin` を要求するため（カスタムスキームや `file://` からの直接埋め込みはエラー 153 になる）、アプリ内部で `127.0.0.1` 限定のループバックサーバーを起動してフロントエンドを配信しています。
  - 同じ PC のブラウザで開いた外部悪意サイトからのクロスオリジン変更リクエスト（Drive-by CSRF）を防ぐため、`localAPIGuard` ミドルウェアで `Sec-Fetch-Site` および `Origin` ヘッダーを厳格に検証しています。
- **Cloud Run 管理ポータルの IP 判定とブルートフォース対策**
  - アクセスコードの失敗試行は IP 単位（10 分あたり 5 回まで）で制限し、攻撃者が意図的にオーナー自身をロックアウトできない設計としています。クライアント IP の取得時は偽装可能な先頭要素ではなく、Cloud Run プロキシが末尾に追記する `X-Forwarded-For` 最終要素を参照します。
- **Linux (WebKitGTK) におけるクリック自動再生への対応**
  - Wails v3 は現時点で Linux (WebKitGTK) 向けの autoplay ポリシー設定 API を公開していないため、既定では動画カードをクリックしても音声付き再生がブロックされます。本アプリでは `autoplay_linux.go` / `autoplay_linux_gtk3.go` でネイティブ `WebKitWebView` の `decide-policy` シグナルにポリシーを適用し、メインフレーム遷移前にフックを有効化するため `about:blank` からローカル URL へ遅延遷移させています。

---

## 免責事項・YouTube 利用規約および商標について

- **非公式プロジェクト**: 本ソフトウェアは個人開発のオープンソースプロジェクトであり、YouTube または Google LLC と提携・承認・後援関係にはありません。「YouTube」は Google LLC の商標または登録商標です。
- **公式プレイヤーの利用と広告について**: 本アプリは **YouTube 公式の埋め込みプレイヤー（`youtube-nocookie.com/embed` / YouTube IFrame Player API）** をそのまま使用して動画を再生します。**広告のブロック・除去・改変・回避機能や、動画・音声ストリームのダウンロード／リッピング機能は一切含まれていません。** 埋め込みプレイヤー内における広告配信の有無や挙動はすべて YouTube 側の仕様・制御に従います。
- **規約への準拠**: 本ソフトウェアをビルド・運用（特に `YOUTUBE_API_KEY` を用いて YouTube Data API Services を利用）する場合は、[YouTube 利用規約](https://www.youtube.com/t/terms)、[YouTube API サービス利用規約](https://developers.google.com/youtube/terms/api-services-terms-of-service)、および [Google プライバシー ポリシー](https://policies.google.com/privacy) を遵守してください。

---

## ライセンス

[MIT License](./LICENSE)

# リファクタリング案

## 1. 背景・目的

現在のコードベースは、Wails v3 デスクトップアプリ（`main.go` + `frontend/src`）と、Go + htmx の Web 管理画面（`web-app/`）の 2 系統が共存している。BigQuery 移行後も Airtable 互換コードが残っており、重複・責務の混在・テスト困難な構造が目立つ。本リファクタリング案は、以下を目的とする。

- 重複ロジックの集約（YouTube ID 抽出、タグパース、タイトルスクレイピング、キャッシュ、リポジトリ初期化）
- 関心の分離（UI / ビジネスロジック / データアクセス）
- テスト可能性の向上（小さく純粋な関数、インターフェース分離）
- 不要な Airtable 遺物の整理（段階的削除 or 明確な隔離）
- フロントエンドの状態管理・DOM 操作のモジュール化

---

## 2. 現状の主要な問題点

### 2.1 Go バックエンド

| 問題 | 具体例 | 影響 |
|------|--------|------|
| 重複するリポジトリ初期化 | `main.go` と `web-app/main.go` でほぼ同じ BQ/Airtable 初期化を実装 | 設定変更時に 2 箇所修正が必要 |
| 同一責務の分散 | YouTube ID 抽出が `web-app/main.go:extractVideoID` と `frontend/src/videoService.ts:extractVideoId` で二重実装 | 仕様ずれ、テスト重複 |
| キャッシュ実装の重複 | `web-app/main.go` に TTL キャッシュ、カテゴリ専用キャッシュが別々に存在 | 保守性低下 |
| テンプレート関数の密結合 | `safeCSSID` などテンプレート関数が `init()` 内で定義され、テストしにくい | 再利用・単体テスト困難 |
| エラーハンドラの重複 | 各ハンドラで `http.Error` + `log.Printf` の同じパターンを繰り返す | ノイズ増大、一貫性欠如 |
| 構造体名の時代遅れ | `Video.AirtableRecordID` が BQ でも主キーとして使われている | 誤解を招く命名 |
| デフォルト認証情報のハードコード | Airtable トークン・BaseID が `web-app/main.go` に平文で埋め込まれている | セキュリティリスク |

### 2.2 フロントエンド

| 問題 | 具体例 | 影響 |
|------|--------|------|
| 巨大な `main.ts` | UI 状態、DOM 操作、フィルタリング、設定、同期が 1 ファイルに混在 | 変更影響範囲が広い |
| 状態と DOM の密結合 | グローバル変数が多く、レンダリング関数が副作用を直接持つ | テスト・再描画制御が困難 |
| タグパースの重複 | `[,，、]+` の正規表現が `main.ts` 内 3 箇所でコピー | 仕様ずれリスク |
| BQ/Airtable 分岐が散在 | `videoService.ts` 内で `isBQEnabled()` / `isAirtableEnabled()` を各メソッドが判断 | 追加バックエンド時に拡張困難 |
| 同期ロジックの複雑化 | `syncWithBQ` で BQ→Local、Local→BQ、タグカテゴリの push/clear を一気に行う | 競合・失敗時の整合性が不明確 |
| 型の不整合 | `main.ts` 先頭で `import { type Video } from './db';` があるが、実際には `videoService.ts` から再インポート | 循環参照・可読性低下 |

---

## 3. リファクタリング計画

### Phase 1: 共有ユーティリティの切り出し（低リスク・高効果）

#### 3.1 Go: `internal/` パッケージの導入

```
/internal
  ├── config/      # 環境変数・デフォルト値の一元管理
  ├── youtube/     # ID 抽出、タイトル取得
  ├── cache/       # TTL キャッシュ（汎用）
  └── httputil/    # JSON レスポンス、エラーハンドララッパー
```

- `config.NewFromEnv()` で `BQ_PROJECT_ID`, `BQ_DATASET_ID`, `BACKEND` などを 1 箇所で解決。
- `youtube.ExtractID(input string) (string, error)` を Go 側の唯一の実装に統一。
- `cache.NewTTL[K comparable, V any](ttl time.Duration)` をジェネリックで実装し、`web-app/main.go` の 2 つのキャッシュを置き換え。
- `httputil.JSON(w, status, payload)` / `httputil.Error(w, status, err)` を導入してハンドラの重複を削減。

#### 3.2 TypeScript: ユーティリティモジュールの切り出し

```
frontend/src/
  ├── utils/
  │   ├── youtube.ts       # extractVideoId, buildEmbedUrl
  │   ├── tagParser.ts     # parseTags(raw: string): string[]
  │   ├── html.ts          # escapeHtml
  │   └── sync.ts          # 同期結果の集計・マージロジック
  ├── state/
  │   └── filterState.ts   # activeCategoryFilter, activeTagFilters, searchKeyword
  └── ui/
      ├── player.ts
      ├── modals.ts
      ├── categoryFilter.ts
      ├── tagFilter.ts
      ├── grid.ts
      └── settingsList.ts
```

- `main.ts` は「イベントバインディング + 初期化」のみにする。
- タグパースは `tagParser.parseTags` 1 箇所に集約。

### Phase 2: リポジトリ層・API 層の整理

#### 2.1 リポジトリインターフェースの見直し

現在の `Repository` インターフェースは `airtableRecordID` を引数にしているが、BigQuery では `id`（YouTube ID）を使う方が自然。以下のように分離する。

```go
type VideoRepository interface {
    GetVideos(ctx context.Context) ([]Video, error)
    AddVideo(ctx context.Context, v Video) (string, error)
    UpdateVideo(ctx context.Context, videoID string, title string, tags []string) error
    DeleteVideo(ctx context.Context, videoID string) error
}

type TagCategoryRepository interface {
    GetTagCategories(ctx context.Context) ([]TagCategory, error)
    AddTagCategory(ctx context.Context, tc TagCategory) (string, error)
    UpdateTagCategory(ctx context.Context, tag string, category string) error
    DeleteTagCategory(ctx context.Context, tag string) error
    GetDistinctTags(ctx context.Context) ([]string, error)
}
```

- `Video` 構造体の `AirtableRecordID` は `BackendRecordID` などに改名するか、完全に削除して `ID` を主キーに統一。
- Airtable 実装は `legacy/airtable.go` へ移動し、原則ビルドタグ `//go:build airtable` で切り離す。

#### 2.2 ハンドラの共通化

```go
// 例：API ハンドラを小さく
func handleAPIGetVideos(repo VideoRepository) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        videos, err := repo.GetVideos(r.Context())
        if err != nil {
            httputil.Error(w, http.StatusInternalServerError, err)
            return
        }
        httputil.JSON(w, http.StatusOK, videos)
    }
}
```

- `web-app/main.go` の htmx ハンドラも同様に `httputil` + テンプレートヘルパーで整理。

### Phase 3: フロントエンドの状態管理と同期ロジック

#### 3.1 状態の集約

```ts
// state/appState.ts
export interface AppState {
  videos: Video[];
  allUniqueTags: string[];
  activeTagFilters: string[];
  activeCategoryFilter: string;
  searchKeyword: string;
  tagToCategoryMap: Map<string, string>;
  categoryToTagsMap: Map<string, string[]>;
  allCategories: string[];
}

export const appState = createStore<AppState>({ ... });
```

- 状態変更時に購読者（レンダリング関数）が自動実行される簡易ストアを実装。
- 各 UI モジュールは `appState.subscribe(...)` で描画を行う。

#### 3.2 バックエンド抽象層

```ts
// services/backend.ts
export interface Backend {
  fetchVideos(): Promise<Video[]>;
  createVideo(v: Video): Promise<Video>;
  updateVideo(id: string, title: string, tags: string[]): Promise<void>;
  deleteVideo(id: string): Promise<void>;
  fetchTagCategories(): Promise<TagCategory[]>;
  // ...
}

export function getBackend(): Backend {
  if (isBQEnabled()) return bigQueryBackend;
  if (isAirtableEnabled()) return airtableBackend;
  return localBackend; // IndexedDB only
}
```

- `videoService.ts` は「ローカル DB + リモートバックエンドの調整役」にする。
- `addVideo` / `updateVideo` / `deleteVideo` は「ローカル更新 → リモート更新（失敗してもローカルは維持）」の一貫したフローを `withRemoteSync` ヘルパで共通化。

#### 3.3 同期ロジックの分解

`syncWithBQ` を以下の純粋関数に分解する。

```ts
// utils/sync.ts
export function computeSyncPlan<T extends { id: string }>(
  local: T[],
  remote: T[],
  compare: (a: T, b: T) => boolean
): SyncPlan<T>;

export async function executeSyncPlan(
  plan: SyncPlan<Video>,
  backend: Backend
): Promise<SyncResult>;
```

- ローカルとリモートの差分計算を純粋関数にして単体テスト可能にする。
- タグカテゴリの sync も同様に分離。

### Phase 4: セキュリティ・運用改善

#### 4.1 デフォルト認証情報の削除

- `web-app/main.go` から Airtable トークン・BaseID のハードコードを削除。
- 起動時に環境変数が未設定の場合はエラー終了 or ダミーデータモードを明示的に選択させる。

#### 4.2 ログ・エラーの構造化

- `log.Printf` から `slog` へ移行。
- エラーレスポンスに内部詳細を含めない（開発モード時のみ詳細表示）。

#### 4.3 テストの追加

- Go: `internal/youtube`, `internal/cache`, `repository` の各メソッドにテーブルドリブンテスト。
- TS: `tagParser`, `sync` ユーティリティに Vitest 単体テスト。
- 既存の `package.json` にテストコマンドがない場合は追加。

---

## 4. 実施順序と優先度

| 優先度 | 項目 | 理由 |
|--------|------|------|
| 高 | 1. Go ユーティリティ切り出し（youtube, cache, httputil） | 低リスクで重複を大きく削減 |
| 高 | 2. TypeScript ユーティリティ切り出し（tagParser, html, youtube） | 同じく低リスク |
| 高 | 3. デフォルト Airtable 認証情報の削除 | セキュリティリスク |
| 中 | 4. Repository インターフェースの見直し | 型・命名の整理、将来の拡張性 |
| 中 | 5. フロントエンド状態管理の簡易ストア化 | 可読性・テスト性向上 |
| 中 | 6. Backend 抽象層の導入 | BQ/Airtable/Local の切り替えを明確に |
| 低 | 7. Airtable コードの `legacy` 隔離 or 削除 | 移行完了後に実施 |
| 低 | 8. slog 移行・構造化ログ | 運用改善 |

---

## 5. リスクと対策

| リスク | 対策 |
|--------|------|
| リファクタリング中に既存機能を壊す | 各 Phase ごとに `make build` / `make run` / 手動 smoke test を実施。可能な範囲で単体テストを先に書く。 |
| Airtable 互換を切ると既存ユーザーが困る | Phase 7 は `BACKEND=airtable` が実際に不要になってから実施。それまでは `legacy/` 隔離で保守。 |
| フロントエンド状態管理の変更が大きい | Phase 5 は小さなストアから始め、段階的に移行。 |
| BigQuery リポジトリの変更が API 互換性に影響 | `main.go` の `/api/*` と `web-app` のルートを両方テストする。 |

---

## 6. 推奨される最初の 3 コミット

1. **refactor: extract shared Go utilities (youtube, cache, httputil)**
   - `internal/youtube`, `internal/cache`, `internal/httputil` を追加。
   - `web-app/main.go` の重複をこれらに置き換え。

2. **refactor: extract shared TypeScript utilities**
   - `frontend/src/utils/youtube.ts`, `tagParser.ts`, `html.ts` を追加。
   - `main.ts` / `videoService.ts` から重複を削除。

3. **security: remove hardcoded Airtable credentials**
   - `web-app/main.go` からデフォルトトークン・BaseID を削除。
   - README/GEMINI.md に環境変数設定手順を追記。

---

## 7. まとめ

本リファクタリング案は、**「まず重複を削減し、次に責務を分離し、最後にレガシーを隔離する」**という段階的アプローチを提案する。Phase 1・2 を実施するだけで、コードベースの保守性とテスト可能性は大きく向上する。セキュリティ上重要なデフォルト認証情報の削除は、できるだけ早い段階で実施することを推奨する。

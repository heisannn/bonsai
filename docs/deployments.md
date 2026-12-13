# デプロイガイド

bonsai は Docker Compose を使って単一ホスト上にデプロイできます。本番環境では Cloudflare Tunnel（`compose.prod.yaml`）で公開する構成を用意しています。

## アーキテクチャとルーティング

`compose.yaml` は以下のサービスを起動します。

| サービス | イメージ / ビルド | 役割 |
| --- | --- | --- |
| `proxy` | `caddy:2-alpine` | `Host` ヘッダに応じて各サービスへ振り分け |
| `bancho` | `./cmd/bancho` | Bancho プロトコル（ログイン・チャット・プレゼンス） |
| `osu` | `./cmd/osu` | スコア提出・リーダーボード・osu!direct・スクリーンショット等 |
| `beatmaps` | `./cmd/beatmaps` | 譜面サムネイル・プレビュー音声のリダイレクト |
| `avatars` | `./cmd/avatars` | アバター配信 |
| `assets` | `./cmd/assets` | 静的アセット配信 |
| `api` | `./cmd/api` | Web フロントエンド向け JSON API |
| `postgres` | `postgres:19` | 永続データストア（`postgres_data` ボリューム） |
| `redis` | `redis:7` | キャッシュ |

リバースプロキシ（`deploy/Caddyfile.routes`）は以下のサブドメインをルーティングします。

| ホスト | 転送先 | 備考 |
| --- | --- | --- |
| `c.*` / `ce.*` / `c4.*`–`c6.*` | `bancho:8080` | `/internal/*` は外部から 404 で遮断 |
| `osu.*` | `osu:8080` | `Expect` ヘッダを除去して `100 Continue` 重複を防止 |
| `b.*` | `beatmaps:8080` | |
| `a.*` | `avatars:8080` | |
| `assets.*` | `assets:8080` | |
| `api.*` | `api:8080` | |

リプレイ・スクリーンショット・アバター・`.osu` キャッシュは Docker ボリューム `bonsai_data`（コンテナ内 `/data`）に保存されます。

## 単一ホストでの起動（Docker Compose）

```bash
docker compose up -d --build
```

既定では `proxy` がホストの `8080` 番ポート（`PROXY_PORT` で変更可能）で HTTP を待ち受けます。`Host` ヘッダを指定して疎通を確認できます。

```bash
curl -H 'Host: osu.localhost' http://localhost:8080/healthz
```

`deploy/Caddyfile` は `:80` の平文 HTTP 用です。Cloudflare Tunnel を使わずに直接 HTTPS 公開する場合は、前段のリバースプロキシで TLS を終端するか、`deploy/Caddyfile` を本番ドメイン向けに変更してください。

## 本番デプロイ（Cloudflare Tunnel）

`compose.prod.yaml` を重ねることで、`proxy` のホストポート公開を無効化し、`cloudflared` コンテナ経由で `*.${DOMAIN}` を `proxy:80` へ転送します。

### 1. `.env` の作成

リポジトリルートに `.env` を作成し、必須項目を設定します。

```env
DOMAIN=example.com
POSTGRES_PASSWORD=change-me-strong-password
CLOUDFLARE_TUNNEL_TOKEN=eyJ...

# 任意: 公式 osu! (Bancho) 連携を有効にする場合
OSU_API_CLIENT_ID=
OSU_API_CLIENT_SECRET=
OSU_SESSION_COOKIE=

# 任意: Web フロントエンドのオリジン
CORS_ORIGINS=https://example.com
```

### 2. Cloudflare Tunnel の設定

Cloudflare Zero Trust 側でトンネルを作成し、以下のサブドメイン（またはワイルドカード `*.example.com`）のオリジンとして `http://proxy:80` を指定します。

- `c.example.com`, `ce.example.com`, `c4.example.com`, `c5.example.com`, `c6.example.com`
- `osu.example.com`
- `b.example.com`
- `a.example.com`
- `assets.example.com`
- `api.example.com`

### 3. 起動と運用コマンド

```bash
# ビルド・起動
make prod-up
# または: docker compose -f compose.yaml -f compose.prod.yaml up -d --build --wait

# 状態確認
make prod-ps

# ログ確認（bancho / osu / cloudflared）
make prod-logs

# 停止
make prod-down
```

### 4. osu! stable からの接続

クライアントを `-devserver <DOMAIN>` オプション付きで起動して接続します。macOS（`osu-stable.app`）の場合は以下で切り替えられます。

```bash
make client-prod PROD_DOMAIN=example.com
```

## Web フロントエンドのビルド

Web フロントエンド（`web/`）は Solid.js + Vite で構成されており、静的ファイルとしてビルドできます。

```bash
pnpm --dir web install --frozen-lockfile
pnpm --dir web build
```

ビルド成果物は任意の静的ホスティングやリバースプロキシから配信し、バックエンド側の `CORS_ORIGINS` にフロントエンドのオリジンを設定してください。

## 環境変数リファレンス

### 基本設定

| 変数 | 既定値 | 説明 |
| --- | --- | --- |
| `DOMAIN` | `localhost` | サーバーのベースドメイン |
| `PROXY_PORT` | `8080` | `compose.yaml` 単体利用時のプロキシ公開ポート |
| `POSTGRES_USER` | `bonsai` | PostgreSQL ユーザー名 |
| `POSTGRES_PASSWORD` | `bonsai`（本番は必須） | PostgreSQL パスワード |
| `POSTGRES_DB` | `bonsai` | PostgreSQL データベース名 |
| `DATABASE_URL` | Compose 内で自動生成 | PostgreSQL 接続 URL |
| `REDIS_URL` | `redis://redis:6379/0` | Redis 接続 URL（空にするとキャッシュ無効） |
| `DATA_DIR` | `/data` | リプレイ・スクリーンショット・アバター等の保存先 |
| `LOG_LEVEL` | `info` | ログレベル（`debug` / `info` / `warn` / `error`） |
| `LOG_FORMAT` | `json` | ログ形式（`json` / `text`） |
| `CLOUDFLARE_TUNNEL_TOKEN` | —（本番は必須） | `cloudflared` 用トンネルトークン |

### 公式 osu! (Bancho) 連携・ミラー

| 変数 | 既定値 | 説明 |
| --- | --- | --- |
| `OSU_API_CLIENT_ID` | — | osu! API v2 クライアント ID（設定すると公式リーダーボード・検索・疑似順位・Impersonation 等が有効化） |
| `OSU_API_CLIENT_SECRET` | — | osu! API v2 クライアントシークレット |
| `OSU_SESSION_COOKIE` | — | 公式 osu!direct ダウンロード用セッション Cookie（未設定時はミラーへフォールバック） |
| `MIRROR_BEATMAP_URL` | `https://catboy.best/api/v2` | 譜面メタデータ取得ミラー URL |
| `MIRROR_SEARCH_URL` | `https://catboy.best/api/search` | osu!direct 検索ミラー URL |
| `MIRROR_DOWNLOAD_URL` | `https://catboy.best/d` | osu!direct ダウンロードミラー URL |
| `REDIRECT_OSU_URLS` | `true` | 未対応の `osu.*` パスを公式へリダイレクトするか |

### Web API・クライアントカスタマイズ

| 変数 | 既定値 | 説明 |
| --- | --- | --- |
| `CORS_ORIGINS` | `http://localhost:5173` | `api.*` へのアクセスを許可するオリジン（カンマ区切り） |
| `COOKIE_SECURE` | `DOMAIN != localhost` で `true` | セッション Cookie の `Secure` 属性を上書き |
| `DISALLOW_INGAME_REGISTRATION` | `false` | ゲーム内アカウント登録を無効化 |
| `WELCOME_MESSAGE` | — | ログイン時のウェルカムメッセージ |
| `SEASONAL_BGS` | — | シーズナル背景画像 URL（カンマ区切り） |
| `MENU_ICON_URL` | — | ゲーム内メニューアイコン画像 URL |
| `MENU_ICON_ONCLICK_URL` | — | メニューアイコンクリック時の遷移先 URL |

## 運用タスク

### スコア PP・統計の再計算（`recalc`）

マイグレーション適用後や PP 計算ロジック更新後に、保存済みスコアの PP・自己ベスト判定・ユーザー統計を再計算できます。サービス稼働中でも安全に再実行できます。

```bash
# 変更件数を事前確認（書き込みなし）
docker compose -f compose.yaml -f compose.prod.yaml run --rm --build recalc -dry-run

# 再計算を実行
docker compose -f compose.yaml -f compose.prod.yaml run --rm --build recalc
```

主なオプション:

| オプション | 説明 |
| --- | --- |
| `-dry-run` | データベースへ書き込まず変更件数のみ出力 |
| `-only-zero` | PP が 0 として保存されているスコアのみ再計算 |
| `-user-id N` | 指定ユーザー ID のみ対象（`0` で全ユーザー） |
| `-mode N` | 指定モード（`0`–`11`）のみ対象（`-1` で全モード） |
| `-workers N` | 同時処理する譜面数（既定 `4`） |

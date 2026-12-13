# 開発ガイド

## 必要環境

[Nix](https://nixos.org/) と [devenv](https://devenv.sh/) をインストールし、リポジトリのルートで開発シェルを起動します。開発シェル内では Go 1.27、PostgreSQL 19、Redis、Caddy、Node.js、pnpm、Redocly CLI、[hk](https://hk.jdx.dev/) が利用できます。

```bash
devenv shell
pnpm --dir web install --frozen-lockfile
hk install
```

`hk install` は初回のみ実行します。Git フック（pre-commit / pre-push）も開発シェル内のツールを使うため、コミットとプッシュは `devenv shell` 内で行ってください。Redocly CLI は初回実行時に pnpm が取得します。

## ローカル起動（devenv）

`devenv up` で、PostgreSQL・Redis・各 Go サービス（`bancho` / `osu` / `beatmaps` / `avatars` / `assets` / `api`）・Caddy リバースプロキシ・Web フロントエンド（Vite）をまとめて起動できます。Docker は不要です。

```bash
devenv up
```

初回は DB 初期化やコンパイルに時間がかかるためフォアグラウンドでの起動を推奨します。2 回目以降はバックグラウンド起動や個別操作も利用できます。

| 操作 | コマンド |
| --- | --- |
| バックグラウンド起動 | `devenv up -d` |
| 起動完了まで待機 | `devenv processes wait` |
| 停止 | `devenv down`（または `devenv processes down`） |
| 状態確認 | `devenv processes list` |
| ログ確認 | `devenv processes logs <名前>` |
| 特定サービスのみ起動 | `devenv up api`（依存サービスも自動起動） |

### 挙動と注意点

- **自動再起動とログ**: Go サービスは `cmd/`・`internal/`・`db/` 配下の `.go` / `.sql` を変更すると自動で再起動します。ログは既定で `text` 形式になります。
- **データの保存先**: PostgreSQL と Redis のデータおよび `DATA_DIR` は `.devenv/state/` に保存されます（PostgreSQL は 19、Redis は nixpkgs 側の 8 系を使用します。Docker 側は Redis 7 です）。
- **シェル内の環境変数**: 起動後に開いた `devenv shell` 内では `DATABASE_URL` と `DATA_DIR` が自動設定されるため、`psql "$DATABASE_URL"` や `recalc -dry-run` をそのまま実行できます。`.env` に `DATABASE_URL` 等を書くとそちらが優先されるため、Docker 向け設定との併用に注意してください。
- **プロキシの待ち受け**: `deploy/.tls/server.pem` と `deploy/.tls/server-key.pem` が存在し、`DOMAIN` が `bonsai.test`（未設定時の既定）の場合、Caddy は HTTP（既定 `127.0.0.1:8080`）と HTTPS（既定 `127.0.0.1:8443`、`*.bonsai.test`）の両方を待ち受けます。証明書がない場合は HTTP（`http://*.localhost:8080`）のみで起動します。

### 既定ポート一覧

| プロセス | 既定ポート | 用途 |
| --- | --- | --- |
| `proxy` | `8080` (HTTP) / `8443` (HTTPS) | Caddy リバースプロキシ |
| `web` | `5173` | Solid.js フロントエンド（Vite） |
| `bancho` | `18081` | Bancho プロトコル（`c.*` 等） |
| `osu` | `18082` | クライアント Web API（`osu.*`） |
| `beatmaps` | `18083` | 譜面サムネイル・プレビュー（`b.*`） |
| `avatars` | `18084` | アバター配信（`a.*`） |
| `assets` | `18085` | 静的アセット（`assets.*`） |
| `api` | `18086` | Web フロントエンド向け API（`api.*`） |

## macOS で osu! stable からローカルサーバーへ接続する

osu! stable は 80 / 443 番ポートおよび HTTPS を利用するため、ローカルで接続する場合は自己署名証明書の発行とポート転送を設定します。

### 初回セットアップ

Portless の CA が信頼済みなら 1 行目は不要です。Portless のプロキシは起動しません。

```bash
npx --yes portless@0.19.0 trust
sh deploy/local-cert.sh
sudo sh deploy/local-ports.sh
```

- `deploy/local-cert.sh` は `*.bonsai.test` 向けの証明書を `deploy/.tls/` に発行します（有効期間 180 日）。更新時は同スクリプトを再実行し、プロキシを再起動してください。
- `deploy/local-ports.sh` は `/etc/hosts` に開発用ホスト（`*.bonsai.test`）を追加し、launchd で `127.0.0.1` の 80・443 番を 8080・8443 番へ転送します。不要になったら `sudo sh deploy/local-ports.sh remove` で解除できます。

### 起動とクライアントの切り替え

ポートの自動ずらしを防ぐため、`--strict-ports` を付けて起動します。

```bash
devenv up --strict-ports
make client-local
```

- `make client-local`: `osu-stable.app` の起動フラグを `-devserver bonsai.test` に設定します。
- `make client-official`: 起動フラグをクリアし、公式 Bancho に戻します。
- `make client-status`: 現在の接続先設定を確認します。

### 送信経路の確認

`deploy/check-continue.sh` を使うと、スコアを保存せずにスコア送信エンドポイントの `Expect: 100-continue` 処理と接続再利用を確認できます。

```bash
sh deploy/check-continue.sh
```

HTTP と HTTPS の両方で `100 200 200` と表示されれば正常です。

## テスト・Lint・コード生成

すべて `devenv shell` 内で実行します。

```bash
# OpenAPI（Go / Web）と sqlc のコード再生成
make generate

# Go の Lint / テスト
make lint
make test

# Web フロントエンドの Lint / テスト / ビルド
pnpm --dir web lint
pnpm --dir web test -- --run
pnpm --dir web build

# hk による一括チェック・自動修正
hk check
hk fix
```

- DB 統合テストを実行する場合は、テスト用 PostgreSQL の接続文字列を `BONSAI_TEST_DATABASE_URL` に設定して `go test ./...` を実行します。
- ローカル環境のスコア・統計を再計算する場合は、`devenv shell` 内で `recalc` スクリプトを実行できます（例: `recalc -dry-run`）。

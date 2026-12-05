# bonsai

Go で実装する osu! stable 向けプライベートサーバーです。

> [!NOTE]
> 現在初期開発段階です。

## 必要環境

- Go 1.27.4

[mise](https://mise.jdx.dev/) を使用している場合は、以下で Go のバージョンをセットアップできます。

```bash
mise install
```

## 構成

5 つのサービス（`bancho` / `osu` / `beatmaps` / `avatars` / `assets`）で構成されます。

- HTTP: [Echo v5](https://github.com/labstack/echo)、ハンドラは [oapi-codegen](https://github.com/oapi-codegen/oapi-codegen) で生成
- DB: PostgreSQL（[pgx](https://github.com/jackc/pgx) + [sqlc](https://sqlc.dev/)）
- DI / ライフサイクル: [samber/do/v2](https://github.com/samber/do)。各 `cmd/*/main.go` は `app.Run` に `do.Package` を並べるだけのコンポジションルートで、`/healthz` は DI コンテナのヘルスチェック結果を返し、終了時は依存関係の逆順でシャットダウンします。
- ログ: 標準ライブラリの `log/slog`（`LOG_LEVEL` / `LOG_FORMAT` でレベルと形式を指定し、全ログに `service` 属性を付与）

## 起動

```bash
docker compose up --build
```

## ディレクトリ構成

```text
.
├── cmd/        # エントリーポイント
├── internal/   # 内部パッケージ
├── go.mod
└── mise.toml
```

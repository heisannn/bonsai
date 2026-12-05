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

## ディレクトリ構成

```text
.
├── cmd/        # エントリーポイント
├── internal/   # 内部パッケージ
├── go.mod
└── mise.toml
```

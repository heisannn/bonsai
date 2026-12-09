# osu! stable クライアント向け API 仕様

osu! stable クライアントがサーバーと通信する HTTP API の仕様を OpenAPI 3.0.3 形式でまとめています。[bancho.py](https://github.com/osuAkatsuki/bancho.py) との互換性をベースにしています。

クライアントを `-devserver {domain}` で起動すると、公式の `*.ppy.sh` の代わりに `*.{domain}` へ接続します。Web サイトや外部ツール向けの `api.*`（v1 / v2）はクライアントが使用しないため対象外です。

## 仕様ファイル一覧

| ファイル | 対象ホスト | 概要 |
|---|---|---|
| [`bancho/openapi.yaml`](./bancho/openapi.yaml) | `c.*` / `ce.*` / `c4.*`–`c6.*` | Bancho プロトコル（`POST /` でログイン・パケット送受信）、状態表示ページ |
| [`osu/openapi.yaml`](./osu/openapi.yaml) | `osu.*` | `/web/*.php`（スコア送信、リーダーボード、osu!direct、スクリーンショット等）、`/d/*`、`/ss/*`、`/users` |
| [`beatmaps/openapi.yaml`](./beatmaps/openapi.yaml) | `b.*` | 譜面サムネイル・プレビュー音声（`b.ppy.sh` へ 301 リダイレクト） |
| [`avatars/openapi.yaml`](./avatars/openapi.yaml) | `a.*` | アバター画像 |
| [`assets/openapi.yaml`](./assets/openapi.yaml) | `assets.*` | メダル画像などの静的アセット |
| [`web/openapi.yaml`](./web/openapi.yaml) | `api.*` | Web フロントエンド向け JSON API（osu!api v2 サブセット + `/api/v2/bonsai/*` 拡張） |

`bancho/` と `osu/` はパスとコンポーネントを `paths/*.yaml`・`components/*.yaml` に分割し、`openapi.yaml` から `$ref` で参照しています。各エンドポイントの詳細は仕様ファイルを参照してください。

## 認証方式

osu! stable クライアントは Bancho 以外ではセッションを使わず、リクエストごとにユーザー名と**パスワードの MD5（小文字 16 進 32 文字）**を送信します。`/web/*` の認証付きエンドポイントは Bancho にオンラインのプレイヤーのみを受け付けます。

| 方式 | 送り方 | 主な用途 |
|---|---|---|
| ログイン本文 | `POST /`（Bancho）本文 | `{username}\n{password_md5}\n{client_info}\n`。成功時はレスポンスヘッダ `cho-token` を返す |
| `osu-token` | リクエストヘッダ | Bancho のパケット送受信。ログイン時の `cho-token` を指定 |
| `u` + `h` | クエリ | `getfriends` / `getbeatmapinfo` / `getfavourites` / `addfavourite` / `search` / `search-set` / `getreplay` / `markasread` |
| `u` + `p` | Form / クエリ | `screenshot`・`comment`（Form）、`rate`（クエリ） |
| `us` + `ha` | クエリ | `lastfm` / `osz2-getscores` |
| Rijndael 暗号化 + `pass` | `multipart/form-data` | `osu-submit-modular-selector.php`（下記） |

### スコア送信の暗号化（`osu-submit-modular-selector.php`）

- `score`（スコアデータ）と `s`（client hash）は **Rijndael-CBC（ブロックサイズ 256 bit / 32 バイト、PKCS7 パディング）** で暗号化され Base64 エンコードされます（AES-128 ではない）。
- 鍵は `"osu!-scoreburgr---------" + osuver`（計 32 バイト）、IV は `iv` フィールドの Base64 デコード結果（32 バイト）。
- 復号したスコアデータは `:` 区切りで 2 番目の要素がユーザー名。これと `pass`（パスワードの MD5）で認証します。
- `score` フィールドは同名で 2 つ送信されます（1 つ目が暗号化スコア文字列、2 つ目がリプレイファイル）。

## プロトコル上の主な注意点

- **Bancho（`POST /`）**: ログイン失敗を含め常に HTTP 200 を返し、理由は `cho-token` ヘッダと本文の `USER_ID` パケット（負値）で伝えます。
- **スコア送信**: 論理エラー（譜面未登録など）も HTTP 200 の本文 `error: ...` で返します。
- **Content-Type**: Bancho・`/web/*` の大半はクライアントが `Content-Type` を見ないため、テキストやバイナリをそのまま扱います。

## 対象外・未実装のエンドポイント

クライアントが呼び出すものの仕様に含めていない（404 を返しても基本動作に影響しない）エンドポイント：

- `POST /web/osu-error.php`（エラーレポート）
- `POST /web/osu-session.php`（セッション情報）
- `POST /web/osu-osz2-bmsubmit-post.php` / `osu-osz2-bmsubmit-upload.php` / `GET /web/osu-osz2-bmsubmit-getid.php`（譜面投稿）
- `GET /web/osu-get-beatmap-topic.php`（フォーラムトピック取得）

## 検証・コード生成

```bash
# OpenAPI 仕様のバリデーション
uvx --from openapi-spec-validator openapi-spec-validator docs/api/*/openapi.yaml

# Go コードの再生成
make generate
```

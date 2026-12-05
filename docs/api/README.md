# osu! stable クライアント向け API 仕様

このディレクトリには、osu! stable クライアントがサーバーと通信するときに使う HTTP API の仕様を、OpenAPI 3.0.3 形式でまとめています。

仕様の元にしたのは、Python 製のプライベートサーバー [bancho.py](https://github.com/osuAkatsuki/bancho.py) の実装と、同梱のリバースプロキシ設定（`ext/nginx.conf.example`、`ext/Caddyfile`）です。bonsai（Go 実装）は、ここに書いた動作と互換になることを目指します。

## 仕様ファイル一覧

| ファイル | 対象ホスト | 内容 |
|---|---|---|
| [`bancho/openapi.yaml`](./bancho/openapi.yaml) | `c.*` / `ce.*` / `c4.*` / `c5.*` / `c6.*` | Bancho プロトコル。ログインとパケットの送受信（`POST /`）、ブラウザ向けの状態表示ページ |
| [`osu/openapi.yaml`](./osu/openapi.yaml) | `osu.*` | `/web/*.php` 系の API。スコア送信、リーダーボード、osu!direct、スクリーンショット、ゲーム内登録など |
| [`beatmaps/openapi.yaml`](./beatmaps/openapi.yaml) | `b.*` | 譜面セットのサムネイル画像とプレビュー音声。すべて `b.ppy.sh` への 301 リダイレクト |
| [`avatars/openapi.yaml`](./avatars/openapi.yaml) | `a.*` | アバター画像。リバースプロキシによる静的配信 |
| [`assets/openapi.yaml`](./assets/openapi.yaml) | `assets.*` | メダル（実績）画像などの静的アセット。リバースプロキシによる静的配信 |

## ディレクトリ構成

仕様はサブドメインごとのディレクトリに分けています。各ディレクトリの `openapi.yaml` がエントリポイントです。規模の大きい `osu/` と `bancho/` は、パスとコンポーネントを別ファイルに分割し、`openapi.yaml` から `$ref` で参照しています。

```text
docs/api/
├── README.md
├── bancho/                 # c.* / ce.* / c4.* / c5.* / c6.*
│   ├── openapi.yaml
│   ├── paths/*.yaml        # パスごとの定義
│   └── components/*.yaml   # スキーマ・パラメータ・レスポンスなど
├── osu/                    # osu.*
│   ├── openapi.yaml
│   ├── paths/*.yaml
│   └── components/*.yaml
├── beatmaps/               # b.*
│   └── openapi.yaml
├── avatars/                # a.*
│   └── openapi.yaml
└── assets/                 # assets.*
    └── openapi.yaml
```

## ドメイン・サブドメイン構成

osu! stable クライアントを `osu!.exe -devserver {domain}` で起動すると、公式の `*.ppy.sh` の代わりに `*.{domain}` へ接続します。サーバー側はサブドメイン（Host ヘッダ）で処理を分けます。

| ホスト | 公式での対応 | 処理する場所（bancho.py） | 役割 | 仕様 |
|---|---|---|---|---|
| `c.{domain}` | `c.ppy.sh` | アプリ（`domains/cho.py`） | Bancho（メイン） | [`bancho/openapi.yaml`](./bancho/openapi.yaml) |
| `ce.{domain}` | `ce.ppy.sh` | アプリ（`domains/cho.py`） | Bancho（別ホスト。処理は `c.*` と同じ） | [`bancho/openapi.yaml`](./bancho/openapi.yaml) |
| `c4.{domain}` | `c4.ppy.sh` | アプリ（`domains/cho.py`） | Bancho（予備） | [`bancho/openapi.yaml`](./bancho/openapi.yaml) |
| `c5.{domain}` | `c5.ppy.sh` | アプリ（`domains/cho.py`） | Bancho（予備） | [`bancho/openapi.yaml`](./bancho/openapi.yaml) |
| `c6.{domain}` | `c6.ppy.sh` | アプリ（`domains/cho.py`） | Bancho（予備） | [`bancho/openapi.yaml`](./bancho/openapi.yaml) |
| `osu.{domain}` | `osu.ppy.sh` | アプリ（`domains/osu.py`） | `/web/*`、`/d/*`、`/ss/*`、`/users` など | [`osu/openapi.yaml`](./osu/openapi.yaml) |
| `b.{domain}` | `b.ppy.sh` | アプリ（`domains/map.py`） | 譜面の静的リソース（公式へリダイレクト） | [`beatmaps/openapi.yaml`](./beatmaps/openapi.yaml) |
| `a.{domain}` | `a.ppy.sh` | リバースプロキシ（静的配信） | アバター画像 | [`avatars/openapi.yaml`](./avatars/openapi.yaml) |
| `assets.{domain}` | `assets.ppy.sh` | リバースプロキシ（静的配信） | メダル画像など | [`assets/openapi.yaml`](./assets/openapi.yaml) |
| `api.{domain}` | — | アプリ（`app/api/v1`、`app/api/v2`） | Web サイトや外部ツール向けの API | **対象外** |

### `api.*`（v1 / v2）を対象外にしている理由

`api.{domain}` には bancho.py 独自の REST API（`/v1/*` と `/v2/*`）があります。これは Web フロントエンドや外部ツールが使うもので、osu! stable クライアントは使いません（公式の `osu.ppy.sh/api/v2` とも互換ではありません）。そのため、このディレクトリの仕様には含めていません。

なお、`/v2/accounts`（登録）、`/v2/sessions`（ログイン）、`/v2/players/{id}/avatar`（アバターのアップロード）には、nginx の設定でレート制限がかかっています。

## osu! stable クライアントが使うエンドポイント一覧

認証欄の記号は、次の「共通の認証方式」の節を参照してください。

### Bancho（`c.*` / `ce.*` / `c4.*` / `c5.*` / `c6.*`）

| メソッド | パス | 認証 | 概要 |
|---|---|---|---|
| `POST` | `/` | なし → `osu-token` | `osu-token` ヘッダが無ければログイン、あればパケットの送受信 |
| `GET` | `/` | なし | ブラウザ向けの状態表示（HTML）。クライアントは使わない |
| `GET` | `/online` | なし | オンラインのユーザー一覧（HTML）。クライアントは使わない |
| `GET` | `/matches` | なし | マルチプレイの部屋一覧（HTML）。クライアントは使わない |

### osu!（`osu.*`）

| メソッド | パス | 認証 | 概要 |
|---|---|---|---|
| `POST` | `/web/osu-screenshot.php` | `u` + `p`（Form） | スクリーンショットのアップロード |
| `GET` | `/web/osu-getfriends.php` | `u` + `h` | フレンドリストの取得 |
| `POST` | `/web/osu-getbeatmapinfo.php` | `u` + `h` | ローカル譜面の ID・ステータス・自分のグレードをまとめて取得 |
| `GET` | `/web/osu-getfavourites.php` | `u` + `h` | お気に入り譜面セットの一覧 |
| `GET` | `/web/osu-addfavourite.php` | `u` + `h` | お気に入りに追加 |
| `GET` | `/web/lastfm.php` | `us` + `ha` | last.fm 通知（実態はクライアントのフラグ送信） |
| `GET` | `/web/osu-search.php` | `u` + `h` | osu!direct の検索 |
| `GET` | `/web/osu-search-set.php` | `u` + `h` | osu!direct で譜面セット 1 件の情報を取得 |
| `POST` | `/web/osu-submit-modular-selector.php` | スコア内のユーザー名 + `pass`（Rijndael） | スコア送信 |
| `GET` | `/web/osu-getreplay.php` | `u` + `h` | リプレイの取得 |
| `GET` | `/web/osu-rate.php` | `u` + `p`（クエリ） | 譜面の評価の確認・送信 |
| `GET` | `/web/osu-osz2-getscores.php` | `us` + `ha` | リーダーボードの取得 |
| `POST` | `/web/osu-comment.php` | `u` + `p`（Form） | リプレイのタイムラインコメントの取得・投稿 |
| `GET` | `/web/osu-markasread.php` | `u` + `h` | オフライン中に届いた DM を既読にする |
| `GET` | `/web/osu-getseasonal.php` | なし | 季節のメニュー背景の URL 一覧（JSON） |
| `GET` | `/web/bancho_connect.php` | なし | Bancho 接続前の疎通確認 |
| `GET` | `/web/check-updates.php` | なし | アップデートの確認 |
| `GET` | `/web/maps/{map_filename}` | なし | 最新の `.osu` ファイルの取得（公式へリダイレクト） |
| `GET` | `/ss/{screenshot_id}.{extension}` | なし | アップロードしたスクリーンショットの表示 |
| `GET` | `/d/{map_set_id}` | なし | 譜面（`.osz`）のダウンロード（ミラーへリダイレクト） |
| `GET` | `/p/doyoureallywanttoaskpeppy` | なし | peppy の ID に DM しようとしたときの説明ページ |
| `POST` | `/users` | なし | ゲーム内のアカウント登録 |
| `POST` | `/difficulty-rating` | なし | mods 変更時の難易度再計算（公式へ 307 リダイレクト） |
| `GET` | `/beatmapsets/{id}` など 4 本 | なし | 公式サイトへのリダイレクト（`REDIRECT_OSU_URLS` が有効なときだけ） |

条件付きのリダイレクトは `/beatmapsets/{id}`、`/beatmaps/{id}`、`/beatmapsets/{id}/discussion`、`/community/forums/topics/{id}` の 4 本です。

### 静的リソース（`b.*` / `a.*` / `assets.*`）

| ドメイン | メソッド | パス | 認証 | 概要 |
|---|---|---|---|---|
| `b.*` | `GET` | `/thumb/{set_id}.jpg` | なし | 譜面セットのサムネイル（通常サイズ）。`b.ppy.sh` へ 301 |
| `b.*` | `GET` | `/thumb/{set_id}l.jpg` | なし | 譜面セットのサムネイル（大きいサイズ）。`b.ppy.sh` へ 301 |
| `b.*` | `GET` | `/preview/{set_id}.mp3` | なし | プレビュー音声。`b.ppy.sh` へ 301 |
| `a.*` | `GET` | `/{user_id}` | なし | アバター画像。無ければ `default.jpg` |
| `assets.*` | `GET` | `/medals/client/{medal_filename}` | なし | メダル（実績）画像 |

## 共通の認証方式

osu! stable クライアントは、Cookie やトークンによるセッションをほとんど使いません。多くのリクエストに、ユーザー名と**パスワードの MD5**（小文字 16 進 32 文字）を毎回付けて送ります。パラメータ名はエンドポイントごとに異なります。

| 方式 | 送り方 | 使うエンドポイント | 説明 |
|---|---|---|---|
| ログイン本文 | `POST /`（Bancho）の本文 | Bancho のログイン | 本文は `{username}\n{password_md5}\n{client_info}\n` 形式のテキスト。成功するとレスポンスヘッダ `cho-token` で UUID4 のトークンを返す |
| `osu-token` | リクエストヘッダ | Bancho のパケット送受信 | ログイン時に受け取った `cho-token` の値。サーバー再起動などで無効になると、`RESTART` パケットで再ログインを促す |
| `u` + `h` | クエリ | getfriends、getbeatmapinfo、getfavourites、addfavourite、search、search-set、getreplay、markasread | `u` はユーザー名（URL エンコード）、`h` はパスワードの MD5 |
| `u` + `p` | Form（`multipart/form-data` または `application/x-www-form-urlencoded`） | screenshot、comment | `p` はパスワードの MD5 |
| `u` + `p` | クエリ | rate | 同上。`osu-rate.php` だけ `h` ではなく `p` を使う |
| `us` + `ha` | クエリ | lastfm、osz2-getscores | `us` はユーザー名、`ha` はパスワードの MD5 |
| Rijndael 暗号化スコア + `pass` | `multipart/form-data` | submit-modular-selector | 下記を参照 |
| なし | — | getseasonal、bancho_connect、check-updates、`/ss`、`/d`、`/web/maps`、`/p/...`、`/users`、`/difficulty-rating`、`b.*`、`a.*`、`assets.*` | 認証しない |

### `/web/*` の認証で共通する注意点

- bancho.py は、**Bancho にログイン中のプレイヤーだけ**を認証します（`authenticate_online_player`）。オフラインのプレイヤーは、パスワードが正しくても失敗します。
- パスワードの照合は、ログイン時に bcrypt で確認した結果をキャッシュしたもの（`password_cache`）を使います。
- 認証に失敗すると、多くのエンドポイントは **401・本文なし**を返します。例外として、`osu-rate.php` は **401・本文 `auth fail`** を返し、スコア送信は 200・本文なしを返します（クライアントはログイン後に再送します）。

### スコア送信の暗号化（`osu-submit-modular-selector.php`）

- `score`（スコアデータ）と `s`（client hash）は、Base64 でエンコードされた暗号文です。
- 暗号方式は **Rijndael-CBC、ブロックサイズ 256 ビット（32 バイト）**、PKCS7 パディングです。AES（ブロックサイズ 128 ビット）ではない点に注意してください。
- 鍵は `"osu!-scoreburgr---------" + osuver`（`osuver` は `20210520` のような 8 文字の日付で、合計 32 バイト）、IV は `iv` フィールドを Base64 デコードしたもの（32 バイト）です。
- 復号したスコアデータは `:` 区切りで、2 番目の要素がユーザー名です。このユーザー名と `pass`（パスワードの MD5）で認証します。
- `score` という同名のフィールドが 2 つあります。1 つ目は暗号化したスコアデータ（文字列）、2 つ目はリプレイファイルです。
- リクエストヘッダ `token` が必須ですが、値は検証していません。

## bancho.py で未実装のエンドポイント

osu! stable クライアントは次のエンドポイントも呼びますが、bancho.py にはルートがありません（`app/api/domains/osu.py` 85〜91 行目のコメントに列挙されています）。bancho.py では **404** になります。

| メソッド | パス | 用途 |
|---|---|---|
| `POST` | `/web/osu-error.php` | クライアントのエラーレポート送信 |
| `POST` | `/web/osu-session.php` | セッション情報の送信 |
| `POST` | `/web/osu-osz2-bmsubmit-post.php` | 譜面投稿（投稿内容の送信） |
| `POST` | `/web/osu-osz2-bmsubmit-upload.php` | 譜面投稿（ファイルのアップロード） |
| `GET` | `/web/osu-osz2-bmsubmit-getid.php` | 譜面投稿（譜面 ID の取得） |
| `GET` | `/web/osu-get-beatmap-topic.php` | 譜面のフォーラムトピックの取得 |

404 を返してもクライアントの基本機能は動きます。bonsai でも最初は未実装でかまいません。ただし `osu-error.php` と `osu-session.php` は頻繁に呼ばれるので、ログを汚さないように 200・空の本文で受け流す実装にしてもよいでしょう。

## bonsai（Go 実装）向けの注意点

### Host ヘッダによるルーティング

- bancho.py は 1 つのプロセスで全サブドメインを処理し、Starlette の `Host` ルーティングで、**Host ヘッダの値によって**使うルーターを切り替えます。同じパス（例: `GET /`、`POST /`）でも、Host が `c.*` なら Bancho、`osu.*` なら osu! のルーターになります。
- 受け付けるホストは `{サブドメイン}.ppy.sh` と `{サブドメイン}.{DOMAIN}` の両方です（`init_api.py`）。前者は hosts ファイルの書き換えなど、`-devserver` を使わない接続方法のためのものです。
- bonsai でも、まず Host ヘッダ（ポート番号を除いたもの）で振り分け、その後にパスで振り分ける構成にしてください。Go 1.22 以降の `http.ServeMux` は `"POST c.example.com/"` のようにパターンにホストを含められます。ただし、サブドメインが 5 種類あり、`DOMAIN` が設定値で決まるため、ホストごとのハンドラを `map` で引くミドルウェアのほうが扱いやすいでしょう。
- リバースプロキシを挟む場合は、**元の Host ヘッダをそのまま転送**してください（nginx の例では `proxy_set_header Host $http_host;`）。

### `c5.*` / `c6.*` のプロキシ設定

- bancho.py のアプリは `c5.*` と `c6.*` も Bancho として受け付けますが、同梱の `ext/nginx.conf.example` と `ext/Caddyfile` の対象ホストには **`c5.` と `c6.` が含まれていません**。
- osu! stable クライアントは、接続に失敗すると別の Bancho ホストに切り替えて再試行することがあります。bonsai のプロキシ設定と TLS 証明書（SAN またはワイルドカード）には、`c5.` と `c6.` も含めてください。

### Content-Type の扱い

- bancho.py の Bancho（`POST /`）と、`/web/*` の多くのレスポンスは、素の `Response` を使っているため **`Content-Type` ヘッダが付きません**。osu! stable クライアントは Content-Type を見ずに本文を読むので、これで動きます。
- Go の `net/http` は、`Content-Type` を設定しないと `http.DetectContentType` で推測した値（多くは `text/plain; charset=utf-8` や `application/octet-stream`）を自動で付けます。クライアントは気にしないので互換性の問題はありませんが、仕様と完全に一致させたい場合は `w.Header()["Content-Type"] = nil` で自動付与を止められます。
- Bancho のリクエスト本文は、ログイン時は UTF-8 テキスト、パケット送受信時はバイナリです。どちらもリクエストの `Content-Type` に頼らず、生のバイト列として読んでください。
- JSON を返すのは一部だけです（`/web/osu-getseasonal.php`、`/ss/*` の 404、`/users` の検証エラー、`DISALLOW_INGAME_REGISTRATION` が有効なときの `/users` の 400、パラメータ検証エラーの 422）。
- `/web/osu-getreplay.php` は、bancho.py では `.osr` の拡張子から MIME タイプを推測できず `text/plain` になります。bonsai では `application/octet-stream` で問題ありません。

### ステータスコード

- Bancho の `POST /` は、ログインの失敗も含めて**常に 200** です。失敗の理由は `cho-token` ヘッダの固定文字列（`incorrect-credentials` など）と、本文の `USER_ID` パケット（負の値）で伝えます。
- スコア送信は通常 200 を返し、論理的なエラー（譜面が見つからない等）も 200 のまま本文の `error: ...` で伝えます。ただし、必須のヘッダーやフォームフィールドが欠けている場合は 422、スコアデータの復号に失敗した場合は 500 になります。
- bancho.py では、パラメータ検証の失敗は FastAPI の仕様で 422 + JSON になります。クライアントはこの本文を解釈しないので、bonsai では 400 などに変えてもかまいません。

### クライアントの IP アドレス

- bancho.py は、Bancho へのリクエストのたびにクライアントの IP を求めます。`CF-Connecting-IP` があればそれを使い、無ければ `X-Forwarded-For` が**必須**です（無条件に参照するため、無いと `X-Real-IP` があっても `KeyError` で 500）。`X-Forwarded-For` を `,` で区切って 2 要素以上なら先頭の要素を（空白を取り除かずに）使い、1 要素だけなら `X-Real-IP` を使います。選んだ値が IP アドレスとして解釈できない場合も 500 です。
- 位置情報は `CF-IPCountry` などのヘッダ、または `X-Country-Code` などのヘッダから取り、無ければ外部 API（ip-api.com）に問い合わせます。IP がプライベートアドレスの場合は、IP を付けずに `http://ip-api.com/line/` に問い合わせます。ヘッダの国コードが対応表に無い（例: Cloudflare の `T1`）場合や、緯度・経度が数値でない場合は 500 になります。
- bonsai では、信頼できるプロキシからのヘッダだけを使い、ヘッダが無いときは `RemoteAddr` を使うようにすると堅牢です。

### 静的配信（`a.*` / `assets.*`）とリダイレクト（`b.*`）

- bancho.py では、`a.*` と `assets.*` はアプリではなくリバースプロキシが配信します。bonsai でアプリ内から配信する場合は、`a.*` のファイルの探索順（`{user_id}`（拡張子なし）→ `.png` → `.jpg` → `.gif` → `.jpeg` → `.jfif` → `default.jpg` → 404）を再現してください。
- `a.*` と `assets.*` のパスは、パストラバーサル（`../`）を必ず防いでください。Go では `http.FileServer` や `os.Root` を使うと安全です。
- `b.*` のリダイレクトでは、bancho.py はクエリ文字列を捨てています。bonsai ではそのまま転送してもかまいません。

### 外部サービスへの依存

bancho.py は、次の外部サービスに依存しています。bonsai でも、設定で差し替えられるようにしておくとよいでしょう。

| 用途 | 宛先 |
|---|---|
| `b.*` のリダイレクト | `https://b.ppy.sh` |
| `/web/maps/*`、`/difficulty-rating`、条件付きリダイレクト | `https://osu.ppy.sh` |
| osu!direct の検索とダウンロード | 譜面ミラー（`MIRROR_SEARCH_ENDPOINT`、`MIRROR_DOWNLOAD_ENDPOINT`） |
| ログイン時のクライアントのバージョン確認 | `https://osu.ppy.sh/api/v2/changelog`（`DISALLOW_OLD_CLIENTS` が有効なとき） |
| 位置情報 | `http://ip-api.com/line/{ip}`（プロキシのヘッダが無いとき。プライベート IP なら `http://ip-api.com/line/`） |
| メダル画像の初回ダウンロード | `https://assets.ppy.sh/medals/client/*` |

## 仕様の確認方法

OpenAPI の妥当性は、次のコマンドで確認できます。

```bash
uvx --from openapi-spec-validator openapi-spec-validator docs/api/*/openapi.yaml
```

ブラウザで読む場合は、[Swagger Editor](https://editor.swagger.io/) や Redocly などのビューアーに各サブドメインの `openapi.yaml` を読み込んでください。`osu/` と `bancho/` は外部ファイルを `$ref` で参照しているため、ファイルを 1 つだけ貼り付けるのではなく、パスを指定して読み込める（相対 `$ref` を解決できる）ツールを使ってください。

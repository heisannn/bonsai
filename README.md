# bonsai

Go で実装する osu! stable 向けプライベートサーバーです。

## Features

- **Bancho プロトコル対応**: ログイン、オンライン状態やプレイ中マップの共有、パブリックチャンネル・DM、フレンド管理
- **スコア・リーダーボード・リプレイ**: スコア提出、リーダーボード（Global / Mod / Friends / Country）、Relax / Autopilot モード、リプレイの保存・再生、ゲーム内アカウント登録
- **PP 計算**: osu!lazer 準拠の難易度・PP 計算（osu! / Taiko / Catch / Mania 全 4 モード対応）および既存スコアの再計算コマンド（`cmd/recalc`）
- **公式 osu! (Bancho) 連携**:
  - osu! API v2 経由での公式リーダーボード取得・キャッシュ、公式スコアのリプレイ取得・再生（`OSU_API_CLIENT_ID` 設定時）
  - **Impersonation モード**: `bancho_<ユーザー名>` でログインすることで公式アカウントのトップ 100 を同期し、ローカルのプレイ結果とマージして PP・精度・グローバルランクを再計算
- **osu!direct・その他クライアント機能**: 公式 osu! (Bancho) 経由の osu!direct 検索（`OSU_API_CLIENT_ID` 設定時）・ダウンロード（`OSU_SESSION_COOKIE` 設定時）、未設定ならミラーへフォールバック、スクリーンショットのアップロード・閲覧、ビートマップのコメント・お気に入り・評価、アバター（公式フォールバック対応）・アセット配信

## PP の集計

通常アカウントでは、Ranked・Approved 譜面のクリア記録のうち、PP を計算できたものをモード別に集計します。譜面と MOD の組み合わせごとに最高 PP と最高スコアを選び、同じプレイが両方を満たせば 1 件と数えます。どちらも更新しなかったプレイは履歴に残ります。

このうち PP 上位 1,000 件の件数をボーナス PP に使います。加重 PP と精度には、その中から譜面ごとに最高 PP の 1 件だけを使います。例えば、同じ譜面で NM の最高スコアと最高 PP が別のプレイで、さらに HD のクリアが 1 件あれば、ボーナスは 3 件分、加重 PP は 1 件分です。

既存の統計を更新するには、マイグレーション適用後に `go run ./cmd/recalc` を実行します。`-dry-run` を付けると、書き込まずに変更件数を確認できます。

## BonsaiBot

ゲーム内のオンライン一覧から `BonsaiBot` に DM を送るか、書き込み可能なチャンネルでコマンドを入力します。以下のコマンドはチャンネルに配信されず、返信は本人だけに DM で届きます。既存のプレイヤーが `BonsaiBot` を使用している場合は、ログイン時に案内される `Bonsai.Bot` 宛てに送ってください。

| コマンド | 動作 |
| --- | --- |
| `!help` | コマンド一覧を表示 |
| `!leaderboard toggle` | 公式 Bancho のランキング表示をオン・オフ |
| `!leaderboard status` | 現在の表示設定を確認 |
| `!np` | 最後にクライアントから届いた譜面のリンク、MOD、BPM、長さを表示 |
| `!pp 98.5%` | その譜面と MOD で理論最大コンボを達成した場合の PP を概算 |
| `!rank toggle` | 疑似 Bancho 順位の表示をオン・オフ |
| `!rank status` | 現在の順位表示設定を確認 |
| `!recent` | 現在のモードで最後に記録されたプレイを失敗も含めて表示 |
| `!stats` | 現在のモードの PP、精度、プレイ回数、最大コンボを表示 |

公式ランキングは初期設定でオンです。設定はアカウントごとに保存され、次のランキング読み込み時に反映されます。オフの場合は自己ベストを含めて bonsai のスコアだけを表示します。オンでも公式 API が未設定の場合や Friends、Country、Relax、Autopilot では bonsai のスコアを表示します。

疑似 Bancho 順位は初期設定でオフです。オンにすると、bonsai の PP を公式 Bancho の PP ランキングに当てはめて推定した世界順位を、ゲーム内、スコア送信後のチャート、Web のプロフィールに表示します。設定はアカウントごとに保存され、ゲーム内の順位は切り替え直後に更新されます。推定順位の表示中は国内順位を表示しません。対象は osu!、taiko、catch、mania で、Relax と Autopilot、公式 API が未設定の場合は bonsai の順位を表示します。Bancho なりすましアカウントは常に Bancho の順位を使うため、設定は変更できません。

`!np` と `!pp` にはログイン後にプレイした、サーバーに登録済みの譜面が必要です。`!pp` は理論最大コンボで指定精度に最も近い判定の組み合わせを選び、計算に使った精度を表示します。Perfect（PF）では常に 100% で計算します。osu!standard ではスライダーをすべて 300 判定とし、スピナーは長さと難易度に応じて判定を制限します。譜面のステータスにかかわらず PP を概算します。PP 付与対象外の MOD は 0pp と表示します。判定の内訳を推定するため、実際のプレイで得られる PP と異なることがあります。

## 必要環境

[Nix](https://nixos.org/) と [devenv](https://devenv.sh/) をインストールし、リポジトリのルートで開発シェルを起動します。Go 1.27.4、PostgreSQL 19、Redis、Caddy、Node.js、pnpm、Redocly CLI、[hk](https://hk.jdx.dev/) が使えます。

```bash
devenv shell
pnpm --dir web install --frozen-lockfile
hk install
```

`hk install` は初回のみ実行します。Git フックも開発シェル内のツールを使うため、コミットとプッシュはシェル内で行ってください。Redocly CLI は初回実行時に pnpm が取得します。

## 起動

### devenv で起動する場合（Docker 不要）

PostgreSQL・Redis・各 Go サービス（`bancho` / `osu` / `beatmaps` / `avatars` / `assets` / `api`）・Caddy リバースプロキシ・Web フロントエンドをまとめて起動できます。Go サービスは `cmd/`・`internal/`・`db/` 配下の `.go` / `.sql` を変更すると自動で再起動し、ログは既定で `text` 形式になります。

```bash
devenv up
```

初回は DB 初期化やコンパイルに時間がかかるためフォアグラウンドでの `devenv up` を推奨します。2 回目以降はバックグラウンド起動（`devenv up -d` / 待機は `devenv processes wait`）、停止は `devenv down`（または `devenv processes down`）、状態・ログ確認は `devenv processes list` / `devenv processes logs <名前>` が使えます。特定のサービスだけ起動したい場合は `devenv up api` のように指定できます（依存サービスも自動で起動します）。

- PostgreSQL と Redis のデータおよび `DATA_DIR` は `.devenv/state/` に保存されます（PostgreSQL は 19、Redis は nixpkgs 側の 8 系を使用します。Docker 側は Redis 7 です）。
- 起動後に開いた `devenv shell` 内では `DATABASE_URL`・`DATA_DIR` が自動設定されるため、`psql "$DATABASE_URL"` や `recalc -dry-run` をそのまま実行できます（`.env` に `DATABASE_URL` 等を書くとそちらが優先されるため、Docker 向け設定との併用に注意してください）。
- `deploy/.tls/server.pem` と `deploy/.tls/server-key.pem` が存在し `DOMAIN` が `bonsai.test`（未設定時の既定）の場合、Caddy は HTTP（既定 `127.0.0.1:8080`）と HTTPS（既定 `127.0.0.1:8443`、`*.bonsai.test`）の両方を待ち受けます。証明書がない場合は HTTP（`http://*.localhost:8080`）のみで起動します。
- macOS で `deploy/local-cert.sh` と `deploy/local-ports.sh`（80→8080 / 443→8443 転送）を使って osu! stable から接続する場合は、ポートの自動ずらしを防ぐため `devenv up --strict-ports` で起動し、`make client-local` を実行してください（Docker 側のプロキシとは併用しないでください）。

### Docker で起動する場合

```bash
docker compose up --build
```

### macOS と Colima で osu! stable に接続する場合

Colima を起動し、初回のみ次を実行します。Portless の CA が信頼済みなら最初の行は不要です。Portless のプロキシは起動しません。

```sh
npx --yes portless@0.19.0 trust
sh deploy/local-cert.sh
sudo sh deploy/local-ports.sh
make dev
```

`make dev` は起動後に osu! stable の接続先を `-devserver bonsai.test` に設定します。次回からは `make up` で起動できます。Caddy が HTTP と HTTPS の両方を受け付けます。証明書の有効期間は180日です。更新時は `sh deploy/local-cert.sh` を再実行し、`docker compose -f compose.yaml -f compose.local.yaml restart proxy` で読み直します。

`local-ports.sh` は `/etc/hosts` に開発用ホストを追加し、launchd で 127.0.0.1 の 80・443 番を 8080・8443 番に転送します。`make down` 後も転送設定は残るため、不要になったら `sudo sh deploy/local-ports.sh remove` で解除します。通常の `docker compose up` と本番環境にはこの設定は不要です。

`sh deploy/check-continue.sh` でスコアを保存せずに送信経路を確認できます。HTTP と HTTPS の両方で、送信時の `100 200` と続くヘルスチェックの `200` が表示されれば正常です。

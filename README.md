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

## 必要環境

- Go 1.27.4

[mise](https://mise.jdx.dev/) を使用している場合は、以下で Go と [hk](https://hk.jdx.dev/)（Git hooks）をセットアップできます。

```bash
mise install
mise exec -- hk install --mise
```

## 起動

```bash
docker compose up --build
```

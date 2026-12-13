# bonsai

Go で実装する osu! stable 向けプライベートサーバーです。

## Features

- **Bancho プロトコル**: ログイン、オンライン状態・プレイ中譜面の共有、チャット（チャンネル / DM）、フレンド管理
- **スコア・リーダーボード**: スコア提出、リーダーボード（Global / Mod / Friends / Country）、Relax / Autopilot、リプレイ保存・再生、ゲーム内アカウント登録
- **PP 計算**: osu!lazer 準拠の難易度・PP 計算（osu! / Taiko / Catch / Mania 全 4 モード対応）
- **公式 osu! (Bancho) 連携**:
  - 公式リーダーボード・リプレイの取得とキャッシュ
  - **Impersonation**: `bancho_<ユーザー名>` でログインし、公式トップ 100 とローカル記録をマージして PP・順位を計算
  - **疑似 Bancho 順位**: bonsai の PP から公式 Bancho 相当の推定世界順位を表示
- **osu!direct・その他**: 公式またはミラー経由の譜面検索・ダウンロード、スクリーンショット、譜面コメント・お気に入り・評価、アバター・アセット配信
- **Web UI / API**: ランキング、プロフィール、譜面・スコア詳細、オンライン一覧、検索、アカウント設定（Solid.js + osu!api v2 サブセット互換 API）

## PP の集計

Ranked・Approved 譜面のクリア記録のうち、譜面 × MOD ごとに最高 PP と最高スコアを保持します。上位 1,000 件の件数をボーナス PP に、譜面ごとの最高 PP の 1 件を加重 PP と精度の計算に使います。

## BonsaiBot

`BonsaiBot` への DM またはチャンネル内でのコマンド入力で実行します（返信は本人のみに DM で届きます）。

| コマンド | 動作 |
| --- | --- |
| `!help` | コマンド一覧を表示 |
| `!leaderboard toggle` / `status` | 公式 Bancho ランキング表示の切り替え・確認（既定: オン） |
| `!rank toggle` / `status` | 疑似 Bancho 順位表示の切り替え・確認（既定: オフ） |
| `!np` | 最後にプレイした譜面の情報を表示 |
| `!pp 98.5%` | 最後にプレイした譜面・MOD での理論最大コンボ時の PP を概算 |
| `!recent` | 現在のモードで最新のプレイを表示（失敗含む） |
| `!stats` | 現在のモードの PP・精度・プレイ回数・最大コンボを表示 |

## ドキュメント

- [開発ガイド](./docs/development.md)
- [デプロイガイド](./docs/deployments.md)
- [API 仕様](./docs/api/README.md)

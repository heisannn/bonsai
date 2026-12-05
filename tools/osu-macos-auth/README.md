# osu!stable macOS / Wine compatibility patch

Sikarugir（Wine 11.0）上の osu!stable を、bonsai のローカル開発サーバー
（`-devserver bonsai-dev.orb.local`）で動かすためのクライアント側パッチです。

修正対象の2つ:

1. 起動時の **「Unsupported operating system」** ダイアログ
2. リザルト画面の **「Score submission is disabled. You might have test signing mode enabled.」** 通知

## 原因

### 1. Unsupported operating system

`osu!auth.dll`（1.1.2.0）は起動時に
`ntdll!wine_get_host_version` を呼び、ホスト OS 名を確認します。
macOS では `Darwin` が返るため、この時点で初期化を中断して
`Logs/auth_state.log` に `ZeRI` を書き、ダイアログを出します。

Wine 側で `"Linux"` を返すパッチを入れると認証モジュールは先へ進みますが、
Linux 用コードパスが動的に確保したページで 32-bit Linux の
`int 0x80`（`__NR_open` など）を直接実行するため、macOS では
`EXCEPTION_ILLEGAL_INSTRUCTION` で落ちます。
`ntdll` / `kernel32` から Wine 固有エクスポートを隠す方法も、
残りの Wine 検出と NULL 関数ポインタ呼び出しで破綻します。

そのため Wine 側ではなく、**クライアント側で osu!auth を差し替える** 方式にしています。

### 2. Score submission is disabled

上の初期化失敗により osu!auth が未初期化のままスコア送信処理に入り、
osu! 側のフォールバック通知が表示されます。
スコア自体は `POST /web/osu-submit-modular-selector.php` に送信され、
bonsai 側では `client_flags = 0` として保存されます（bonsai はこの値を検証しません）。

この通知は `osu!.exe` 内の通知表示メソッドに文字列として渡されるため、
**該当文字列を含む通知だけを IL パッチで捨てる** のが最終的な修正です。
API フック（`NtQuerySystemInformation` / `SystemStartOptions`）では
このクライアントでは呼び出し自体が発生せず、警告は消えませんでした。

### 3. アップデータによる巻き戻し

`osu!.exe` と `osu!auth.dll` を書き換えると、アップデータが
`_pending/` に元ファイルをステージし、次回起動時に `MoveInPlace` で
戻そうとします。これを防ぐため、アップデータのチェック/適用メソッドを
`NoUpdate` / `false` で固定する IL パッチも入れています。

## 適用内容

| ファイル | 変更 |
| --- | --- |
| `osu!auth.dll` | `auth_stub.dll` に置換。`Load` / `Unload` のみをエクスポートし、`Load` は引数をログして 1 を返す |
| `osu!.exe` | dnlib で IL パッチ（下記） |
| `osu!.cfg` | 通知/アップデータには不要。インストール時にハッシュキャッシュを実ファイルに同期 |
| `_pending/` | 退避。アップデータ停止後は再生成されない |
| `.require_update` | 削除/退避 |
| `Logs/auth_state.log` | 退避（認証スタブは書き換えない） |

### osu!.exe の IL パッチ（テスト済みビルド: 1.3.3.8）

- 通知メソッド `#=zKzkHbHT2bTkZfsSIIPkFCZU=::#=z$zcoTgk=`
  - `string` 1引数版
  - `string, Color, int, object` 版
  - 先頭に `text.Contains("Score submission is disabled")` チェックを追加し、
    一致したら即 `ret`。他の通知はそのまま通す。
- アップデータ `#=zxX9i0GhTub1qVJ2GOED_N58=`
  - `#=zG_ye0VY=` → `NoUpdate` (0) を返す
  - `#=z7S0vTsMDYG7r` → `false`
  - `#=zH8KsL1E=` → `false`

難読化名はクライアント更新で変わります。`ilpatch/Program.cs` は
対象メソッドが見つからない場合に **部分適用せず失敗** します。

## ビルドと適用

前提:

- macOS / Sikarugir の osu!stable
- `dotnet` SDK（IL パッチャ用。テストは 9.0.312）
- `i686-w64-mingw32-gcc` / `i686-w64-mingw32-windres`（auth スタブ用。Homebrew の mingw-w64）

```sh
cd tools/osu-macos-auth

# 1. auth スタブ
./build.sh

# 2. osu! を閉じてから適用（IL パッチャは fix.py がビルド）
python3 fix.py install

# 状態確認（読み取りのみ）
python3 fix.py status

# 元に戻す
python3 fix.py restore
```

`fix.py install` は次を行います:

1. 元の `osu!auth.dll` / `osu!.exe` / `osu!.cfg` を
   `~/Library/Application Support/Bonsai/osu-auth-backup/<timestamp>/` に保存
2. 元 exe から通知フィルタ + アップデータ停止入りの exe を生成して配置
3. `auth_stub.dll` を `osu!auth.dll` として配置
4. `_pending/`、`.require_update`、`Logs/auth_state.log` を退避
5. `state.json` にハッシュとバックアップ先を記録

`--game-dir` で osu! フォルダを明示できます。
`--original-auth` / `--original-exe` で元ファイルを指定できます。

### 現在のバックアップ

この環境では以下に保存済みです:

```text
~/Library/Application Support/Bonsai/osu-auth-backup/
  20261206-015312/
    osu!auth.dll              (元: 91a87eb1f50ff450c3a0723947175d30)
    osu!.exe                  (元: f9ad3034924a5ff73a0c1a8d662741fd)
    osu!.cfg
    auth_state.log
    osu!.patched-final.exe    (最終パッチ版)
  state.json
```

現在の適用後ハッシュ:

```text
osu!auth.dll 817a491ad12fae40639200088c4bd65a
osu!.exe     f53cc1df7810027ed1ddd300c8bd66bd
```

## 確認方法

- 起動: 「Unsupported operating system」が出ない
- ログイン後: 曲選択まで進める
- リザルト: 「Score submission is disabled ...」通知が出ない
- `auth_stub.log` に `Load #1` が記録される
- `osu!/Logs/update_success.log` の末尾が `NoUpdate` になり、
  `_pending/` が再生成されない
- bonsai 側の `scores` テーブルにスコアが入る（`client_flags = 0` のまま）

## 更新する場合

アップデータは無効化されています。クライアントを更新するときは:

```sh
# osu! を閉じる
python3 fix.py restore
# osu! を通常起動して公式アップデータで更新
# 更新後、osu! を閉じて再適用
python3 fix.py install
```

クライアントのバージョンが変わると、元ハッシュ
（`fix.py` の `KNOWN_ORIGINAL_*`）と難読化メソッド名が変わる可能性があります。
`fix.py install` が失敗した場合は、`ilpatch/Program.cs` の
`#=z...` 名とフィルタ文字列を新しいビルドに合わせてください。

## 注意

- これは **bonsai ローカル開発クライアント専用** です。
  osu!auth を差し替えているため、公式 Bancho のオンラインスコア送信は通りません。
- ネイティブの osu!auth / anti-cheat は読み込まれません。
  公式サーバーでは使用しないでください。
- クライアントの IL を書き換えるため、公式の署名検証や将来の
  アップデータ仕様変更で壊れる可能性があります。破損時は `fix.py restore` で戻せます。
- 通知フィルタは英語文字列 `Score submission is disabled` に一致させています。
  ゲーム言語を変える場合は `ilpatch/Program.cs` の `Filter` を変更してください。

## 構成

```text
tools/osu-macos-auth/
  auth_stub.c / auth_stub.def / auth_stub.rc   # auth スタブ
  build.sh                                     # スタブのビルド
  fix.py                                       # インストール/復元/状態
  ilpatch/
    Program.cs                                 # exe の IL パッチャ (dnlib)
    patcher.csproj
    build.sh
  test_load.c                                  # スタブの単体ロードテスト
```

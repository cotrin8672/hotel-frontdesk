# hotel-frontdesk

単一施設のフロント向け予約受付システム。予約一覧・部屋割り・帳票発行を館内ブラウザーで扱い、音声とメールからの入力補助はスタッフが確認して反映する。

本体は個人認証・スタッフ管理、予約下書きの登録・検索・編集、架空様式のExcel出力、客室マスターと休止管理まで。`web/app/` のSolidJS画面だけをGoに同梱する。確定・部屋割り・AI入力はまだモックのみ。実データを入力しない。

### 受付の試用（段階2）

1. 新規予約でカナや日程を入力し「下書き保存」。部屋タイプ・食事・駐車場は希望の記録で、在庫や手配は確定しない。
2. 予約番号・電話は完全一致、氏名・フリガナは全半角を正規化した部分一致で検索する。日付範囲は到着日、両端を含む。現段階の一覧は下書きのみ。
3. 同じ予約を別端末で編集し先に保存すると、後から保存する側に差分が出る。最新値と入力値を確認してから再保存する。
4. 詳細の「Excel出力（架空様式）」は保存済みの表示版だけを出力する。版が変わったら再確認する。施設の原本とセル対応は未検証。出力したファイルはログアウト後も端末に残る。

### 客室表の試用（段階3前半）

- 「客室」は7日分の休止状況を表示する。「休止なし」は販売可能な空室ではない。予約確定・部屋割りは在庫の正本を決めてから実装する。
- 客室登録・休止・解除は管理者のみ。休止は開始日を含み再開日を含まない。同じ部屋で重なる休止はDBが拒否し、解除しても履歴は残る。客室の編集・廃止は未実装。
- 開発用の架空客室は、客室が0件の開発DBにだけ投入する（`psql "$DATABASE_URL" -f db/dev/rooms.sql`）。本番では実行しない。

## 画面モックアップ

公開URL: <https://hotel-frontdesk-mock.pages.dev/>（今日の到着・出発・滞在／空室を見ながらの新規予約／客室タイムラインと部屋割当／取込候補の採否／予約パネルでの精算・領収書発行）。画面構成は要件定義書の画面イメージに従わず、機能要件から設計し直している

`web/` の Vite + SolidJS + Tailwind を Cloudflare Pages に直接アップロードしている。サーバーやAIには接続せず、架空データだけで動く。URLを知っていれば誰でも閲覧できる（`noindex` は検索避けで、アクセス制限ではない）。実在の予約・帳票・施設情報は入れない。

```sh
mise run web:dev       # ローカル確認
mise run mock:deploy   # ビルドして Pages へ公開（wrangler のログインが必要）
```

## 開発環境

前提: [mise](https://mise.jdx.dev/) と Docker Compose v2。リポジトリのルートで実行する。

```sh
mise trust
mise install
mise tasks
mise run check
mise run db:up
mise run db:down
```

- `check` は `check:app`（Webの型検査・両画面のビルド・テスト、Goビルド・vet・テスト、sqlc生成差分・gooseの起動確認）とCompose定義の検証。CIはさらに `db:up` 後に `mise run check:db` でHTTPS経由の実DB接続と一時スキーマで認証を検証する。SQL変更時は `mise x -- sqlc generate` で再生成する。
- `db:up` は開発用 PostgreSQL を起動し、接続可能になるまで待つ。ローカル接続先は `127.0.0.1:5432`、DB名・ユーザー名・パスワードはすべて `frontdesk`。実データや本番では使わない。
- `db:down` はコンテナを停止・削除するが、DBのボリュームは保持する。

### 本体の起動（開発用）

`mise run app:build` と `mise run db:up` の後、以下の環境変数を設定して `bin/hotel-frontdesk`（Windowsでは `.exe`）を起動し、`https://127.0.0.1:8443/` を開く。

- `DATABASE_URL`: `postgres://frontdesk:frontdesk@127.0.0.1:5432/frontdesk?sslmode=disable`（ローカル開発専用）
- `TLS_CERT` / `TLS_KEY`: `127.0.0.1` をSANに含む信頼済み開発用証明書と秘密鍵のファイルパス。リポジトリ外に保管する。

開発用の例（Bash、ローカルCA設定済みの `mkcert` を使う場合）:

```bash
mkdir -p "$HOME/.local/share/hotel-frontdesk/tls"
export TLS_CERT="$HOME/.local/share/hotel-frontdesk/tls/dev.pem"
export TLS_KEY="$HOME/.local/share/hotel-frontdesk/tls/dev-key.pem"
mkcert -cert-file "$TLS_CERT" -key-file "$TLS_KEY" 127.0.0.1
export DATABASE_URL='postgres://frontdesk:frontdesk@127.0.0.1:5432/frontdesk?sslmode=disable'
GOOSE_DRIVER=postgres GOOSE_DBSTRING="$DATABASE_URL" mise x -- goose -dir db/migrations up
./bin/hotel-frontdesk admin create admin01  # 初回のみ。端末でパスワードを2回入力
./bin/hotel-frontdesk
```

IDは半角英数字と `_.-` の1〜64文字、パスワードは15文字以上・UTF-8で1024バイト以内。管理者作成はDB書込権限を持つ運用者だけが端末から行う。パスワードは引数に渡さない。

管理者は「スタッフ管理」で受付・管理者の追加、仮パスワード再発行、他のアカウントの無効化・再有効化ができる。仮パスワードはその場で本人だけに伝える。変更後は再ログインが必要。管理操作はパスワードを含めずに記録する。

離席時は下書きを保存して「離席・ログアウト」を押す。画面操作が15分なければ自動ログアウトし、未保存の入力は失われる。サーバー側も最長12時間・APIアクセスなし15分で失効するため、長時間の入力中はこまめに保存する。ログイン試行制限は開発サーバー全体で共有し、管理操作の回数制限とは分けている。

`GET /api/health` はDB接続成功で204、失敗で503。接続情報は返さない。Go単体でのテストにも先にWebビルドが必要。

## ドキュメント

- [開発ロードマップ・各段階の完了条件](docs/roadmap.md)
- [業務要件・対象範囲](docs/requirements.md)
- [技術スタック・配置方針](docs/architecture.md)
- [受け入れ条件・検証手順](docs/validation.md)
- [開発者・エージェント向け作業の入口](AGENTS.md)

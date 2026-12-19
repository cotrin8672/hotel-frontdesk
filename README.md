# hotel-frontdesk

単一施設のフロント向け予約受付システム。予約一覧・部屋割り・帳票発行を館内ブラウザーで扱い、音声とメールからの入力補助はスタッフが確認して反映する。

本体は起動・接続確認まで。`web/app/` のSolidJS画面だけをGoに同梱する。予約機能はまだ公開モックのみ。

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

- `check` は `check:app`（Webの型検査・両画面のビルド・テスト、Goビルド・vet・テスト、sqlc・gooseの起動確認）とCompose定義の検証。CIはさらに `db:up` 後に `mise run check:db` でHTTPS経由の実DB接続を検証する。初回マイグレーションとSQL生成はスタッフ認証の実装時に追加する。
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
./bin/hotel-frontdesk
```

`GET /api/health` はDB接続成功で204、失敗で503。接続情報は返さない。Go単体でのテストにも先にWebビルドが必要。

## ドキュメント

- [開発ロードマップ・各段階の完了条件](docs/roadmap.md)
- [業務要件・対象範囲](docs/requirements.md)
- [技術スタック・配置方針](docs/architecture.md)
- [受け入れ条件・検証手順](docs/validation.md)
- [開発者・エージェント向け作業の入口](AGENTS.md)

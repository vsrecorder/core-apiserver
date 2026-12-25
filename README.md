# core-apiserver

ポケモンカードの対戦記録を管理するWebサービス **バトレコ (vsrecorder)** のコア機能を提供するAPIサーバです。

公式サイトで作成したデッキコードを使ったデッキ登録、ジムバトル・トレーナーズリーグ・シティリーグといった公式イベントに紐づく対戦記録の作成、使用デッキ／対戦相手デッキや勝敗の記録などの機能を提供します。

## 主な機能

- **対戦記録の管理** — 対戦記録 (Record)、マッチ (Match)、ゲーム (Game) の作成・編集
- **デッキ管理** — デッキ登録、公式デッキコードによるデッキ情報の取得
- **イベント連携** — 公式イベント / 非公式イベント / Tonamelイベントとの紐付け
- **統計情報** — ユーザー統計、デッキ使用率、対戦相手デッキ使用率、週次デッキ使用率など
- **バッジ・実績** — バッジ付与、環境バッジ、連勝 (Streak) 記録、称号 (Designation) の評価
- **プレイヤー連携** — バトレコユーザーIDとポケモンカードゲーム プレイヤーズクラブIDの紐付け（キルスイッチ付き）
- **通知** — ユーザー向け通知の管理

## 技術スタック

| 項目             | 内容                                                     |
| ---------------- | -------------------------------------------------------- |
| 言語             | Go 1.27.4                                                |
| Webフレームワーク | [Gin](https://github.com/gin-gonic/gin)                  |
| ORM              | [GORM](https://gorm.io/) (PostgreSQL ドライバ)           |
| データベース     | PostgreSQL                                               |
| 認証             | JWT (HMAC署名) / Bearerトークン                          |
| オブジェクトストレージ | AWS S3 (aws-sdk-go-v2)                              |
| ID生成           | UUID / ULID                                              |
| テスト           | testify, go-sqlmock, uber-go/mock (mockgen)              |
| コンテナ         | Docker (distroless イメージ)                             |

## アーキテクチャ

クリーンアーキテクチャ（レイヤードアーキテクチャ）を採用しています。

```
cmd/
  core-apiserver/      # APIサーバのエントリポイント (main.go)
  backfill-*/          # データバックフィル用のバッチ
  sync-pokemon-avatars/, repair-streaks/  # 運用バッチ

internal/
  controller/          # HTTPハンドラ、ルーティング、認証/認可、DTO、バリデーション
  usecase/             # ビジネスロジック（ユースケース）
  domain/              # エンティティ、リポジトリインタフェース、ドメインエラー
  infrastructure/      # リポジトリ実装、DBモデル、PostgreSQL接続
  ratelimit/           # レートリミット
  mock/                # mockgen による自動生成モック
  testutil/            # テストユーティリティ

db/schema.sql          # データベーススキーマ
db/official_event_environments.sql  # 公式イベントの環境の例外（official_events の取り込み後に流す）
adr/                   # アーキテクチャ・デシジョン・レコード
```

依存の方向は `controller → usecase → domain ← infrastructure` となっており、`domain` 層で定義したリポジトリインタフェースを `infrastructure` 層が実装します。

## API

- ベースパス: `/api/v1beta`
- ポート: `8914`

主なリソースエンドポイント（`/api/v1beta` 以下）:

| パス                     | 内容                       |
| ------------------------ | -------------------------- |
| `/users`                 | ユーザー                   |
| `/records`               | 対戦記録                   |
| `/matches`               | マッチ（作成・更新・削除・記録別の一覧） |
| `/matches/opponent_deck_candidates` | 相手デッキの入力候補（全ユーザーの集計） |
| `/decks`, `/deckcodes`   | デッキ / デッキコード      |
| `/official_events`       | 公式イベント               |
| `/unofficial_events`     | 非公式イベント             |
| `/tonamel_events`        | Tonamelイベント            |
| `/stats`                 | ユーザー統計               |
| `/deck_usage`, `/opponent_deck_usage`, `/weekly_usage` | デッキ使用率統計 |
| `/kizuna`                | デッキごとのきずなLv.      |
| `/badges`, `/environment_badges` | バッジ / 環境バッジ |
| `/streak`                | 記録ストリーク（記録を続けた週数とフリーズ枠） |
| `/designations`          | 称号                       |
| `/notifications`         | 通知                       |
| `/usersplayers`          | プレイヤーズクラブID連携   |
| `/users/api_tokens`      | 個人用アクセストークン（AI エージェントなど外部のサービスに預ける読み取り専用の鍵）の発行・一覧・失効 |
| `/mcp`                   | AI エージェント向けの MCP エンドポイント（streamable HTTP）。個人用アクセストークンで認証し、持ち主本人の対戦記録・デッキ・成績・称号とランク・利用者の情報と、Myジムのイベントの予定を読み取り専用で返す(ツール 15 本。称号ごとの人数だけは全利用者の集計)。設計は `adr/personal-access-token-and-mcp.md` |
| `/championship_series`, `/cityleague_schedules`, `/cityleague_results`, `/championsleague_schedules`, `/championsleague_results`, `/standard_regulations`, `/regulations`, `/environments` | マスタ／参照系 |

認証が必要なエンドポイントは `Authorization: Bearer <JWT>` ヘッダを要求します。

## バッチ処理 (cmd)

`cmd/` 以下には、APIサーバ本体 (`core-apiserver`) とは別に、運用・データ整備のために単体で実行するコマンドラインプログラムを配置しています。用途に応じて次の5種類に分かれます。

各バッチの詳細な仕様・判定基準・冪等性は、それぞれの `main.go` 冒頭のパッケージコメントに記載しています。

### 初期投入バッチ（一回限り）

機能導入前から既に達成条件を満たしていた既存ユーザーに対し、データを遡って補完するためのバッチです。導入時に一度だけ実行することを想定しています。いずれも `-dry-run`（デフォルト `true`。書き込みせず差分のみ確認）を持ち、利用者ごとのデータを扱うものは `-user-id`（特定ユーザーのみ対象）も持ちます。

| コマンド | 説明 |
| -------- | ---- |
| [`backfill-user-badges`](cmd/backfill-user-badges/) | オンボーディング系バッジ（はじめの一歩: signup / first_deck / first_record / first_match）を、実際の達成日時を計算して `user_badges` へ遡って付与します。API処理内でリアルタイム付与される仕様のため、導入前の既存ユーザーには付与されていない欠落分を補完します。通知は作成しません。 |
| [`backfill-user-environment-badges`](cmd/backfill-user-environment-badges/) | 環境バッジ（対戦環境ごとの初回対戦バッジ）を、対戦の基準日時から環境を判定し `user_environment_badges` へ遡って付与します。判定基準の変更後に再実行して達成日時を更新し直せるよう、既存行は上書きします。通知は作成しません。 |
| [`backfill-notifications`](cmd/backfill-notifications/) | 通知機能の導入前から達成済みだったバッジ・称号・ランク・環境バッジの実績を、「既読済みの通知履歴」として `notifications` へ遡って作成します。永続化済みの実績は実際の達成日時を、ライブ集計する実績は日付を遡って走査した到達日を通知日時に使います。誤って複数回実行しても通知が重複しないよう冪等性を持たせています。 |
| [`backfill-acespec-tags`](cmd/backfill-acespec-tags/) | `cards` テーブルの ACE SPEC カード名から、全ユーザー共通のプリセットタグを `tags` へ投入します。新しい ACE SPEC カードが `cards` に増えたら再実行すると、差分だけ追加されます。`-regulation-mark` で対象のレギュレーションマークを指定します。 |
| [`backfill-tonamel-events`](cmd/backfill-tonamel-events/) | 既存の記録が参照している Tonamel の大会情報を、tonamel.com から取得して `tonamel_events` へまとめて投入します。記録作成時に保存する方式へ変える前の記録のぶんを埋めるためのものです。保存済みの大会は取得しません（`-force` で取り直して上書き）。 |

### 定期実行バッチ（cron）

ホストOSの cron から定期実行しているバッチです。実行時刻は [config/crontab](config/crontab)（JST）が正で、本番の実体は本番ホストの crontab です。通知系はいずれも `-dry-run`（デフォルト `true`）・`-user-id`・`-notify-slack`（1人でも失敗したら Slack へ知らせて非0で終了）を持ち、同じ週・同じ日の二重送信はバッチ側で防いでいます。

| コマンド | 実行時刻 | 説明 |
| -------- | -------- | ---- |
| [`notify-weekly-report`](cmd/notify-weekly-report/) | 毎週月曜 8:00 | 先週1戦以上記録した人へ、先週のバトルレポートへの通知を作ります（push 購読者には push も送ります）。先週0戦の push 購読者には、先週の環境ニュース（使用率1位・いちばん伸びたデッキ）を送ります。 |
| [`notify-period-report`](cmd/notify-period-report/) | 毎日 12:00 | 月の初日に先月の、新しい環境の初日に終わった環境のバトルレポートができたことを、その期間に1戦以上記録した人へ知らせます。該当しない日は何もしません。 |
| [`notify-weekend-reminder`](cmd/notify-weekend-reminder/) | 毎週金曜 20:00 | 今週まだ記録が無い push 購読者へ、週末の記録を思い出してもらう通知（アプリ内通知 + push）を作ります。 |
| [`notify-streak-nudge`](cmd/notify-streak-nudge/) | 毎週日曜 20:00 | 今週記録しないとストリークが途切れる瀬戸際のユーザーへ、途切れ防止のアプリ内通知を作ります。フリーズでまだ救える人は対象にしません。 |
| [`generate-deck-name-aliases`](cmd/generate-deck-name-aliases/) | 毎週月曜 6:00 | 「デッキ名とスプライトを両方登録している記録」から代表構成を求め、週次デッキ使用率でスプライト未設定の票を救済するためのデッキ名エイリアス辞書（`deck_name_aliases`）を作ります。候補の一覧は標準出力に表で出します。 |

`check-firebase-users`（30分ごと）と `check-push-health`（毎日 22:00）も cron で動いています。この2つは読み取り専用なので、下の「調査・確認ツール」に載せています。

### 運用バッチ

サービス運用のなかで定期実行、あるいは必要に応じて実行するバッチです。

| コマンド | 説明 |
| -------- | ---- |
| [`sync-pokemon-avatars`](cmd/sync-pokemon-avatars/) | 公式サイト（プレイヤーズクラブ）のアバター一覧API から `avatarList` を取得し、`pokemon_avatars` テーブルへ upsert します。既定は `-dry-run=true`（取得件数と新規・既存の内訳の確認のみ）です。2026-11 時点では取得先が当方サーバからの通信を遮断しているため、実行しても取得で失敗します（cron にも載せていません）。 |
| [`repair-streaks`](cmd/repair-streaks/) | 何らかの理由で `user_streaks` が現存の `records` と食い違った場合に、`records` の日付からゼロから週次ストリーク状態を再計算し、行ごと上書きして復旧します。`-dry-run` / `-user-id` フラグを持ちます。 |
| [`purge-deleted-user-data`](cmd/purge-deleted-user-data/) | 退会したユーザー (`deleted_at IS NOT NULL`) に紐づくデータを、論理削除済みかどうかを問わず**物理削除**します。対象は `-user-id` で指定した1ユーザーのみで、退会済みでなければ何もしません。`users` の行は残したまま `purged_at` へ実行日時を記録し（`list-deleted-users` の一覧から外れます）、他ユーザーの対戦記録に残る `opponents_user_id` も書き換えません。既定は `-dry-run=true`（件数の確認のみ）で、削除は1トランザクション + 実行前の確認 + 削除後の検算つきです。 |
| [`notify-announcement`](cmd/notify-announcement/) | 運営からのお知らせ（機能の提供の終了など）を、退会していない利用者全員のアプリ内通知へ配ります（push は送りません）。タイトル（`-title`）・本文（`-body`）・押したときの移動先（`-link-url`、サイト内のパス）を指定します。通知ベルではタイトルは1行・本文は2行までしか出ません（幅 360px の画面で、タイトルは全角14文字、本文は全角36文字ほどが目安）。同じ本文のお知らせは二重に届かないので、途中で止まっても同じ引数で流し直せます。既定は `-dry-run=true`（配る人数の確認のみ）で、`-user-id` で1人に絞れます。 |

### 提供を終了した機能のバッチ（みんなの公開デッキ）

みんなの公開デッキは 2026-12-25 に提供を終了しました（経緯は [adr/deck-code-posts.md](adr/deck-code-posts.md) の「提供の終了」）。API は外してあり、次のバッチは cron から外したうえで残してあります。テーブル（`deck_code_posts` ほか）とあわせて、後片付けのときに消します。

| コマンド | 説明 |
| -------- | ---- |
| [`close-deck-code-posts`](cmd/close-deck-code-posts/) | 取り下げていない投稿をすべて取り下げます（提供の終了のときに1回流すためのもの）。投稿者が自分で取り下げたときと同じく、その投稿のいいねを消して `unpublished_at` を入れます。デッキ・デッキコード・対戦記録には触りません。既定は `-dry-run=true`（対象の確認のみ）で、`-user-id` で1人に絞れます。 |
| [`notify-deck-code-post-likes`](cmd/notify-deck-code-post-likes/) | 投稿へ前日に付いたいいねを、投稿ごとに1通にまとめて投稿者へ知らせていました（毎日 21:00）。公開中の投稿が無いので、流しても何も送りません。 |
| [`auto-like-deck-code-posts`](cmd/auto-like-deck-code-posts/) | 新しい投稿に、運営の公式アカウント（`.env` の `OFFICIAL_USER_ID`）でいいねを付けていました（10分ごと）。公開中の投稿が無いので、流しても何も付けません。 |
| [`hide-deck-code-post`](cmd/hide-deck-code-post/) | 投稿を運営が非表示にする / 解除するためのものでした。 |
| [`backfill-deck-code-post-acespec`](cmd/backfill-deck-code-post-acespec/) | ACE SPEC が空の投稿を deckcard-api で判定し直して埋めるためのものでした。 |

### 調査・確認ツール

データの状態を確認・突合するためのツールです。既定では読み取り専用で、DBやFirebaseに書き込みを行いません。差異を検出する種類のツールは、差異があれば終了コード1を返す `-exit-code` フラグを持ち、CI・定期実行での監視に利用できます。

| コマンド | 説明 |
| -------- | ---- |
| [`check-firebase-users`](cmd/check-firebase-users/) | Firebase Authentication 上のユーザーと、DB (`users`) の有効なユーザー (`deleted_at IS NULL`) を突合し、差異（Firebaseのみ存在＝退会済み／登録未完了、DBのみ存在）を検出します。読み取り専用で一切書き込みません。`-notify-slack` を指定すると差異があったときだけ `SLACK_WEBHOOK_URL` へ通知します（30分ごとに定期実行。[config/crontab](config/crontab) 参照）。 |
| [`check-deleted-users-data`](cmd/check-deleted-users-data/) | 退会したユーザー (`deleted_at IS NOT NULL`) が作成したデータが残っていないかを検算し、削除漏れ (NG) / 未対応 (WARN) / 参照 (INFO) に分類して表示します。既定は確認のみで、`-delete` を指定したときに限り退会処理と揃えた方法で削除します。 |
| [`check-push-health`](cmd/check-push-health/) | Web Push が届いているかを、`push_deliveries` からプッシュサービス（Apple / FCM など）別に点検します。設定の誤りは「Android には届くのに iOS だけ届かない」という形で静かに起きるため、毎日見ています。`-days` で点検する日数を、`-notify-slack` で異常時の Slack 通知を指定します（毎日 22:00 に定期実行）。 |
| [`list-deleted-users`](cmd/list-deleted-users/) | 退会したユーザー (`deleted_at IS NOT NULL`) の情報を、登録日・退会日・利用日数とあわせて退会日の新しい順に一覧表示します。`-user-id` / `-since` / `-until` / `-limit` フラグで絞り込めます。`purge-deleted-user-data` でデータを物理削除済みのユーザー (`purged_at IS NOT NULL`) は既定で一覧から除外し、`-include-purged` で表示できます。読み取り専用で一切書き込みません。 |

### Web Push の鍵・配信の確認ツール

Web Push（VAPID）の鍵の用意と、届かないときの切り分けに使うツールです。DB には書き込みません。

| コマンド | 説明 |
| -------- | ---- |
| [`generate-vapid-keys`](cmd/generate-vapid-keys/) | VAPID の鍵ペアを1組生成して標準出力に表示するだけのツールです。DB にも外部にも接続しません。**鍵は一度決めたら変えません**（秘密鍵を変えると既存の購読がすべて無効になり、全員に許諾を取り直すことになります）。 |
| [`verify-vapid-keys`](cmd/verify-vapid-keys/) | `.env` の VAPID 設定（公開鍵と秘密鍵の対応・subject・JWT の中身）に矛盾が無いかを確かめます。設定が壊れていても FCM は 201 を返すため、送ってみるだけでは気づけない誤りを見つけるためのものです。 |
| [`send-test-push`](cmd/send-test-push/) | `-user-id` で指定したユーザーの有効な購読へ、送信条件を通さずテストの push を1通ずつ送り、プッシュサービスの応答（403 の理由など）を表示します。`-endpoint`（`-user-id` と排他）を使うと、失効済みの購読も含めてその1件にだけ送ります。実際に通知が届くので、送る相手に注意してください。 |

## セットアップ

### 前提

- Go 1.27.4 以上
- PostgreSQL
- Docker / Docker Compose（コンテナ実行の場合）

### 環境変数

`.env.sample` をコピーして `.env` を作成し、値を設定します。

```sh
cp .env.sample .env
```

| 変数名                          | 説明                                                      |
| ------------------------------- | --------------------------------------------------------- |
| `VSRECORDER_JWT_SECRET`         | JWT署名に使用するシークレット                             |
| `DB_HOSTNAME` / `DB_PORT`       | PostgreSQL のホスト / ポート                              |
| `DB_USER_NAME` / `DB_USER_PASSWORD` | PostgreSQL の接続ユーザー / パスワード               |
| `DB_NAME`                       | データベース名                                            |
| `AWS_REGION`                    | AWS リージョン                                            |
| `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY` | AWS 認証情報 (S3用)                         |
| `USERS_PLAYERS_LINKING_ENABLED` | プレイヤーID連携機能のキルスイッチ。`false` で機能停止（未設定または `false` 以外で有効） |
| `VSRECORDER_MCP_ENABLED` | 個人用アクセストークンと MCP エンドポイントのスイッチ。`true` のときだけ発行と `/mcp` を受け付ける（未設定またはそれ以外で無効。無効にすると発行済みのトークンはすべて使えなくなる。無効でも一覧と失効は使える） |
| `VSRECORDER_MCP_ALLOWED_USER_IDS` | 上のスイッチを入れたうえで、発行と MCP を許す利用者（カンマ区切りの uid。全員に許すには `*`）。公開の前に運用者が本番のデータで確かめるためのもの。**空・未設定だと、スイッチを入れても誰も使えない**。どの状態かは起動時のログ `mcp is ...` で分かる。値を変えたら `make up` でコンテナを作り直す（`docker compose restart` は `.env` を読み直さない） |
| `SLACK_WEBHOOK_URL`             | `check-firebase-users -notify-slack` の通知先（Slack の incoming webhook） |

### 起動

```sh
# ローカル実行
make run

# ビルド（cmd配下の全コマンドを bin/ へ出力）
make build

# テスト（カバレッジ・レースディテクタ付き）
make test

# モック生成
make mockgen
```

### Docker

```sh
# イメージのビルド & プッシュ
make image

# 起動 / 停止
make up
make down

# デプロイ（バッチをビルドし、latest を pull して、応答を止めずにコンテナを作り直す）
make deploy

# コンテナだけを、応答を止めずに作り直す（.env の変更の反映・切り戻し。手順は scripts/deploy-swap.sh）
make swap

# ログ確認
make log
```

### ログ

コンテナのログは journald に出す(`docker-compose.yml` の `logging`)。コンテナを作り直しても(`make deploy`)残る。1 行が 1 つの JSON。

```sh
journalctl -t core-apiserver --since today -o cat             # 今日のログ(デプロイをまたぐ)
journalctl -t core-apiserver -f -o cat                        # 追う(make log でも同じものが見える)
journalctl --disk-usage                                       # journald が使っている量
```

残る期間は journald の上限で決まる(`/etc/systemd/journald.conf` の `SystemMaxUse`。既定はディスクの 10%、最大 4GiB。ホストのほかのログと分け合う)。`/var/log/journal` が無いホストでは、journald はメモリにだけ持ち、再起動で消える。

MCP のツールの呼び出しは、終わったときに `mcp tool call finished` の 1 行を残す(`tool`・`outcome`(ok / error)・`duration_ms`・成功なら `result_bytes`・失敗なら `reason`・`user_agent`・`uid`・`api_token_id`)。引数と結果の中身は残さない。集計は `jq` で行う(無ければ `sudo apt install jq`)。

```sh
# ツールごとの呼び出しの数(成功・失敗)
journalctl -t core-apiserver --since today -o cat | jq -r 'select(.msg=="mcp tool call finished") | "\(.tool) \(.outcome)"' | sort | uniq -c | sort -rn

# 失敗の理由
journalctl -t core-apiserver --since today -o cat | jq -r 'select(.msg=="mcp tool call finished" and .outcome=="error") | "\(.tool)\t\(.reason)"' | sort | uniq -c | sort -rn

# どの AI から使われているか
journalctl -t core-apiserver --since today -o cat | jq -r 'select(.msg=="mcp tool call finished") | .user_agent' | sort | uniq -c | sort -rn

# 探したが 1 件も当たらなかった対戦の検索(0 件の応答は {"matches":[]} の 14 バイト)
journalctl -t core-apiserver --since today -o cat | jq -c 'select(.msg=="mcp tool call finished" and .tool=="list_matches" and .result_bytes==14)' | wc -l

# 遅かった呼び出し(1 秒以上)
journalctl -t core-apiserver --since today -o cat | jq -c 'select(.msg=="mcp tool call finished" and .duration_ms>=1000) | {time, tool, duration_ms, outcome}'
```

利用状況を数えるときは、運用者自身の確認の呼び出しを `uid` か `user_agent` で除く。

## テスト

```sh
make test   # go test -v -cover -race ./...
```

リポジトリ層は go-sqlmock、ユースケース／コントローラ層は mockgen で生成したモックを用いてテストします。

## ライセンス

本リポジトリのライセンスについてはプロジェクト管理者に確認してください。

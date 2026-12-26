# AGENTS.md

このファイルはコーディングエージェント（Claude Code など）がこのリポジトリで作業するための
ガイドです。人間向けの機能概要・セットアップ手順は [README.md](README.md) を参照してください。

## リポジトリ概要

ポケモンカード対戦記録サービス **バトレコ (vsrecorder)** のコアAPIサーバ。
Go 1.27.4 / Gin / GORM (PostgreSQL) 製。モジュール名は `github.com/vsrecorder/core-apiserver`。
APIのベースパスは `/api/v1beta`、待ち受けポートは `8914`。

## コマンド

```sh
make test              # go mod tidy && make lint-fmt && make lint-tx && UTC と Asia/Tokyo の両方で go test -v -cover -race ./...
make lint-fmt          # gofmt で整形されていない .go ファイルが無いかの検査（CI でも実行する）
make lint-tx           # infrastructure の書き込みが dbFromContext を経由しているかの検査（CI でも実行する）
make run               # go run cmd/core-apiserver/main.go
make build             # cmd配下の全コマンドを bin/ へビルド（cronが叩くバイナリもこれで揃う）
make mockgen           # domain/repository・usecase のインタフェースからモックを再生成
make integration-test  # 使い捨てPostgresを起動しdb/schema.sqlを適用してTestIntegration*を実行
make check-schema      # .env の指すDBの構造が db/schema.sql と同じかを確かめる（読み取りのみ・Dockerが必要）
```

単体で実行する場合:

```sh
go test ./internal/controller/                          # パッケージ単位
go test -run TestRecordController ./internal/controller/ # トップレベルのテスト関数単位
go test -run 'TestRecordController/Create' ./internal/controller/  # シナリオ単位
go test -run 'TestRecordController/Create/正常系' ./internal/controller/  # サブテスト単位
```

- CI (`.github/workflows/`) は `go test -v -cover -race ./...` を **UTC と Asia/Tokyo の
  両方** で実行する（理由は「テストで時刻を作るときの Location」を参照）。
  `make integration-test` はDockerが必要なためCIでは動かない。ローカルで回すこと。
- `db/schema.sql` を変更したときも `make integration-test` を実行する。空のDBへ
  `ON_ERROR_STOP=1` で流すので、1文でも失敗すればここで落ちる（CIでは検出できない）。
  schema.sql は**空のDBにそのまま流せる**状態を保つこと。別の取り込みで入る行（`official_events`
  など）を参照する登録データは、`db/official_event_environments.sql` のように別ファイルへ分ける。
- リポジトリ層でSQLやテーブル・カラム名を変更したときは、sqlmockのテストが通っても
  スキーマとの不整合は検出できないため `make integration-test` も実行する。

## アーキテクチャ

クリーンアーキテクチャ。依存の方向は `controller → usecase → domain ← infrastructure`。
`domain/repository` のインタフェースを `infrastructure` が実装し、`cmd/core-apiserver/main.go`
が全ての依存を手で組み立てて注入する（DIコンテナは使わない）。

リソース（record / deck / match / user ...）ごとに、各層に同名のファイルが並ぶ構成になっている。
1リソースを追える最短ルートは、`record` を各層で横断して読むこと。

```
cmd/core-apiserver/main.go   # 全リソースのDI組み立て + RegisterRoute + graceful shutdown
internal/
  controller/                # ルーティングとハンドラ（リソースごとに1ファイル）
    auth/authentication/     # JWT検証。Required / Optional の2種類のミドルウェア
    auth/authorization/      # 所有者チェック等。repositoryを直接引いてuid一致を検証する
    validation/              # クエリ/ボディの検証 → helperでgin.Contextへ格納
    helper/                  # gin.Contextの型付きSet/Getと、クエリのパース関数
    dto/                     # リクエスト/レスポンスのJSON構造体
    presenter/               # entity → dto の変換
    apierror/                # HTTPステータスを内包した応答用エラー
  usecase/                   # ビジネスロジック。entityを返す
  domain/entity/             # ドメインエンティティ（GORMタグを持たない）
  domain/repository/         # リポジトリインタフェース
  domain/apperror/           # 層をまたぐセンチネルエラー
  infrastructure/            # リポジトリ実装（GORM / S3 / 外部サイトのスクレイピング）
    model/                   # GORMモデル（DBスキーマに対応）
  httpclient/                # タイムアウト付きの共用HTTPクライアント
  logging/                   # 全レイヤー共通のログ土台（ContextHandler・各種ヘルパー）
  ratelimit/                 # インメモリの固定ウィンドウ制限（単一プロセス内のみ）
  mock/                      # mockgen生成物。手で編集しない
db/schema.sql                # DBスキーマの正（マイグレーションツール・AutoMigrateは使わない）
db/official_event_environments.sql  # 環境の例外の登録データ（official_events の取り込み後に流す）
adr/                         # 設計判断の記録と、アルゴリズム仕様書
config/crontab               # cmd配下のバッチの定期実行定義（ホストOSのcron）
config/logrotate-vsrecorder  # バッチのログのローテーション定義（本番の /etc/logrotate.d へ置く雛形）
```

### リクエストの流れ

`RegisterRoute` でミドルウェアを次の順に並べるのが全リソース共通の型:

```
authentication → authorization → validation → ハンドラ
```

- 各ミドルウェアは検証結果を `helper.SetXxx(ctx, ...)` でgin.Contextへ入れ、ハンドラは
  `helper.GetXxx(ctx)` で受け取る。ハンドラ側でクエリやボディを直接読まない。
- ミドルウェアはエラー時に `apierror.ErrXxx.JSON(ctx)`（内部で `ctx.Abort()`）を呼んで
  打ち切る。`ctx.Next()` は明示的に呼ばない実装になっている。
- ハンドラはusecaseを呼び、`presenter.NewXxxResponse(...)` でdtoへ変換して返す。
- `authentication.OptionalAuthenticationMiddleware` はトークン無しを許容し `uid` を空文字にする。
  使うのは「公開されていれば誰でも見られる個別取得」（`GET /records/:id`・`/decks/:id`・
  `/deckcodes/:id`・`/records/:id/matches`・`/unofficial_events/:id` など）。
  公開範囲は認可ミドルウェア（`XxxGetByIdAuthorizationMiddleware`）か usecase が `private_flg` と
  uid で決め、uid が空でも非公開のものは返さない。
- 一覧（`GET /records`・`GET /decks`）は必須認証で、本人の一覧だけを返す。以前は未認証なら
  公開一覧を返していたが、2026-10-31 のセキュリティ精査（M-4）で閉じた。他人のデータを一覧で
  見せる機能を作るときは、ここを開け直さず、返す項目を絞った専用の API を別に用意する
  （`internal/controller/record.go` の `RegisterRoute` のコメント）。
- 記録の一覧の絞り込み（`event_type`・`deck_id`・`from_date`・`to_date`・`keyword`・`tag_id`・
  `official_type_id`・`regulation_id`・`deck_status`・`environment_id`・`season`・`standard_regulation_id`）は `entity.RecordListFilter` にまとめ、`Record.FindByUserIdWithFilter` の1か所で
  SQL にする（カーソルの有無・デッキの有無で分かれていた4本を 2026-12-12 に1本へ統合した）。
  条件を足すときもここへ足す。`user_id` の条件はどの絞り込みでも外さない。キーワードの探し先
  （イベント名・会場・対戦とゲームのメモ・相手デッキの表記と、そのアイコンのポケモン名）は `infrastructure/record_keyword.go`。
  「CL」と「チャンピオンズリーグ」のような言い換えは同じファイルの `recordKeywordAliases` に足す
  （語全体が一致したときだけ言い換える）。
  意味の確認は実DBの `TestIntegrationRecordListFilter` で行う。
  使用デッキの候補は `GET /decks/selectable`（`Deck.FindSelectableByUserId`。本人のデッキすべてと、記録に
  残っている削除済みのデッキ。記録の無いデッキも返る。デッキの使用状況は対戦から数えるので候補には
  使わない）。利用中かどうか（`archived`）は `deck_status` と同じ条件で決めているので、片方を変えるときは
  もう片方も揃える。記録に残っているデッキは本人のデッキに限る（以前は記録に他人のデッキを付けられたため、
  その名前とスプライトを返さない）。
  `environment_id` は日付に置き換えず、usecase が環境別の成績と同じ `buildStatPeriod` で範囲に解決して
  渡す（いまの環境は終了日で区切らない・`official_event_environments` の例外）。呼び出し側で環境を
  暦日に直すと、レポートの数字と一覧の件数が食い違う。
  `tag_id` はカンマ区切りで最大 10 個。大会順位のプリセット（`preset_category = 'placement'`）どうしは
  「いずれか」、それ以外は「すべて」が付いた記録に当たる（順位は記録に1つなので、「すべて」だと必ず0件になる）。
  `season`・`standard_regulation_id` は usecase（`usecase/record_list_period.go` の `recordListPeriodRepos.resolve`）が
  統計と同じ from_date〜to_date に解決し、`From`/`To` を狭める（ほかの期間と同時なら交差）。リポジトリは
  この2つを見ない。知らない値は 400。
- 一覧のキーワード（記録・デッキ）の表記のゆれ（ひらがな・カタカナ、全角・半角、半角カタカナ、英字の大文字・小文字）は、
  **語の側**を1文字ごとの正規表現に直して吸収する（`infrastructure/keyword_pattern.go`）。探す先を `translate()` などで
  変換しない（素の照合の約15倍重い。2026-12-26 に、探す先の変換をやめて正規表現へ移した）。探す先に項目を足すときは、
  記録・デッキ1件につき1本の文字列にまとめる形を保ち、足したあとの速さを測る（測り方と数字は同じファイルのコメント）。
- デッキの一覧の絞り込み（`keyword`・`tag_id`・`usage_status`・`from_date`・`to_date`・`environment_id`・
  `season`・`standard_regulation_id`）は `entity.DeckListFilter` にまとめ、`Deck.FindByUserIdWithFilter` の
  1か所で SQL にする（利用中かどうか・カーソルの有無で分かれていた4本を 2026-12-25 に1本へ統合した。
  条件が無いときの SQL は統合前と同じ）。`user_id` の条件はどの絞り込みでも外さない。
  - `usage_status` は記録で使ったかどうか（`used` / `unused`）。本人の未削除の記録の使用デッキ
    （`records.deck_id`）になっているかを `EXISTS` で見る（対戦の有無は見ない。対戦を入れていない記録でも
    「使った」）。期間の項目はこの判定に使う記録を絞るもので、`unused` と合わせると「その期間に
    使っていないデッキ」になる。期間だけが来たら `used` として読む。期間の読み方・解決は記録の一覧と
    同じものを使う（`validation.parseListPeriod`・`recordListPeriodRepos.resolve`・
    `infrastructure.recordListPeriodConditions`）。片方だけ直すと、同じ期間で記録の一覧とデッキの一覧が食い違う。
  - `tag_id` はデッキのタグ（`deck_tags`）。カンマ区切りで最大 10 個。ACE SPEC のプリセット
    （`preset_category = 'acespec'`）どうしは「いずれか」、それ以外は「すべて」が付いたデッキに当たる
    （ACE SPEC はデッキに1枚なので、「すべて」だと必ず0件になる）。バージョン（`deck_code_tags`）は見ない
    （デッキと最新バージョンのタグは同期している）。
  - キーワードの探し先（デッキ名・スプライトのポケモン名・本人の未削除のバージョンのメモとデッキコード）は
    `infrastructure/deck_keyword.go`。表記のゆれの扱いは記録の一覧と同じ（`keyword_pattern.go`）。記録のような言い換えは無い。
  - 画面の選択肢に出すタグは `GET /decks/tags`（`Tag.FindAttachedToDecksByUserId`。本人の未削除のデッキに
    付いているタグだけ）。
  - 意味の確認は実DBの `TestIntegrationDeckListFilter` で行う。
  - 並び（`sort`）は絞り込みではないが、同じ `entity.DeckListFilter`（`Sort`・`SortCursor`）に載せて渡す。
    無ければ登録の新しい順。`recent` は最近使った順（本人の未削除の記録で最後に使った日。対戦した日の無い
    記録は作成日。使っていないデッキは最後）、`matches` は対戦数の多い順。知らない値は 400。
    `matches` の数え方は、デッキの一覧のカードに出す対戦数（`DeckUsageStat` の全期間・不戦を除く集計）と
    同じにしてある（`infrastructure/deck.go` の `deckListSortMatches`）。集計の条件を変えるときは両方を直す
    （実DBの `TestIntegrationDeckListSort` が、同じ数になることを確かめている）。
    並びを指定した一覧のカーソルは、並べ替えの値と登録日時を持つ JSON の base64
    （`presenter.encodeDeckSortCursor` と `helper.ParseQueryDeckSortCursor` が対）。別の並びで作ったカーソルは 400。
    お気に入りを先頭のページの先頭に置くのは、どの並びでも同じ。
    `recent` で取った一覧は、カードに出す「最後に使った日」（`last_used_on`。`YYYY-MM-DD`、使っていない
    デッキは空文字）を各デッキに付ける。ほかの並びでは項目ごと省く（並べ替えのために引いた値を返すだけで、
    この項目のために問い合わせを足さない）。
  - 利用中のデッキの全件（`GET /decks/all`）は、`sort` が無ければ登録の新しい順（お気に入りが先頭）。
    `sort=activity` は使用デッキの選択肢のための並びで、お気に入りが先頭、あとは「最後に使った日」と
    「登録した日」の新しいほうの順（`entity.DeckAllSortActivity`）。一覧の `recent` と違い、登録したばかりで
    まだ使っていないデッキを最後にしない（これから使うデッキが選択肢の最下段に沈むため）。
    このときも `last_used_on` を付ける（選択肢の行に、並びの基準と同じ日を出すため）。
    一覧の並び（`recent`・`matches`）を含め、知らない値は 400。
    並びを指定しない呼び出し（相棒デッキ・ダッシュボードなど）は登録順を前提にしているので、
    既定の並びは変えない。
- 一覧の件数（`total_count`）は、記録の一覧（`GET /records`）とデッキの一覧（`GET /decks`）の先頭のページ
  （カーソルなし・`offset` 0）でだけ返す。`CountByUserIdWithFilter` が一覧と同じ条件の組み立て
  （`Record.recordListQuery`・`deckListConditions`）で数えるので、絞り込みに条件を足すときはそこへ足せば
  件数にも効く。数えられなかったときは項目を省いて一覧だけ返す（件数は画面の補助の表示）。

### エラーの扱い

- `domain/apperror`: 「何が起きたか」を表すセンチネルエラー。層をまたいで `errors.Is` で判定する。
- `controller/apierror`: 「どのHTTPステータスで返すか」。ハンドラでのステータス直書きはしない。
- infrastructure層は `wrapError()` で `gorm.ErrRecordNotFound` → `apperror.ErrRecordNotFound`
  に変換する。上位層にgormの型を漏らさない。
- 新しいエラー種別を足すときは apperror にセンチネルを定義し、対応するHTTPステータスを
  apierror 側にコメント付きで用意する。

### ログ

ログは `log/slog` のJSON出力。`internal/logging/logger.go` の `InitLogger` が
`logging.ContextHandler` でラップしたハンドラを作り、`main` が `slog.SetDefault` で
既定のロガーとして設定する（APIサーバも `cmd` 配下のバッチも同じものを使う）。各層は `*slog.Logger` をDIで受け取らず、この既定ロガーを
使う（コンストラクタのシグネチャを変えずに全層でログを出せるようにするため）。

`request_id` / `uid` は context に載せ、`ContextHandler` が全レコードへ自動付与する。
そのため**ログを出すときは必ず ctx を渡す**（`ErrorContext` など `*Context` 系を使う）。

- `request_id`: `internal.RequestIDMiddleware` が `c.Request` の context へ載せる。
- `uid`: `helper.SetUID` が `c.Request` の context へ載せる。
- コントローラは `context.Background()` ではなく **`ctx.Request.Context()`** を下層へ渡す。
  これを忘れると request_id が伝播せず、層をまたいでリクエストを追えなくなる。

各層のログの出し方:

| 層 | 出し方 | レベル |
| --- | --- | --- |
| controller | `apierror.ErrXxx.JSON(ctx, err)` が自動でログ出力する | 5xx=Error / 4xx=Warn |
| usecase | `logError(ctx, err)`（継続する場合は `logWarn(ctx, err)`） | Error / Warn |
| infrastructure | `logError(ctx, err)` | Error |

- エラー応答はすべて `apierror.Error.JSON` を通るため、コントローラ層は個別にログを
  書かなくてよい。原因エラーがある場合は第2引数へ渡す（省略可）。
- `logError` / `logWarn` は呼び出し元のメソッド名(`operation`)とソース位置を runtime から
  解決するので、呼び出し側でメッセージや関数名を書く必要はない。
- 「対象が存在しない」(`apperror.ErrRecordNotFound` / `gorm.ErrRecordNotFound`) は障害では
  ないため `logError` が自動で Debug へ落とす。Error レベルを調査が必要なものだけに保つ。
- 上記に加えて文脈固有の属性を出したい場合のみ、明示的に `slog` を呼ぶ
  （例: `infrastructure/deck_asset.go` の `deck_code` / `request_url`）。
  その際 `request_id` / `uid` は `ContextHandler` が付けるため**重複して指定しない**。

`cmd` 配下の全プロセス（APIサーバ・バッチ）の出力はJSONに揃えてある。壊さないこと:

- `main()` は最初に `logging.InitLogger` + `slog.SetDefault` を実行する。設定不備やDB接続
  失敗など最も見たい起動時エラーもJSONで出すため、`godotenv.Load()` より前に置いている。
  `log` パッケージ（`log.Printf` など）は使わない。
- これを呼ばないと slog の既定ハンドラ（テキスト）のままになり、そのプロセスが呼ぶ
  usecase / infrastructure のログからも `layer` やソース位置が落ちる。バッチを追加したら
  忘れずに入れること。
- panicは `gin.Recovery()` ではなく `internal.RecoveryMiddleware` で捕捉する。
  gin側はスタックを独自形式のテキストで出すため、書き出し先をnilにして黙らせ、
  slogでJSONとして出し直している。応答はgin同様ボディ無しの500。
- GORMのロガーは `logger.Silent`（`infrastructure/postgres`）。SQLログを出したくなった場合も
  GORM既定の形式ではなくslog経由にすること。

### entity と model

`domain/entity`（ドメイン表現）と `infrastructure/model`（GORMタグ付きのDB表現）は別物で、
infrastructure層が相互に詰め替える。フィールドの並びやコンストラクタの引数順は両者で
一致していないことがあるため、詰め替え箇所は引数の位置ではなく名前で確認すること。

### 横断的なusecase

`BadgeEvaluation` / `DesignationEvaluation` / `EnvironmentBadgeEvaluation` は、Record・Match・
Deck・User の各usecaseへ注入され、書き込み処理の中でバッジ・称号・通知を評価する。
記録や対戦の作成・削除パスに手を入れるときは、これらの評価呼び出しの有無を必ず確認する。

バッジには2種類ある。オンボーディング系は書き込み時に `user_badges` へ永続化し、
マイルストーン系はシーズンごとに再獲得できるため一覧取得時にライブ集計する。

### シーズン・期間・週

- 「今シーズン」は `championship_series` テーブルが正。`usecase/season.go` の
  `CurrentSeasonLabel` / `PeriodDateRange` を使い、年やシーズン境界をハードコードしない。
  season識別子は `championship_series.id` から接頭辞 `series_` を除いた文字列（例 `"2026"`）。
- 期間は `from_date`（0時始まり）〜 `to_date` の翌日0時（exclusive上限）の半開区間で扱う。
  environment / season / standard_regulation が複数指定された場合は期間の交差を取る。
- **`standard_regulation_id` と `regulation_id` は別物**。前者は『H・I・J』などのマークの
  組み合わせとその適用期間（`standard_regulations`）で、統計APIでは期間の絞り込みに使う。
  後者は記録のレギュレーション区分（`regulations` = スタンダード / エクストラ / 殿堂）で、
  期間とは直交する絞り込み。統計APIでは未指定＝全レギュレーション、`records.regulation_id`
  と突き合わせる。webapp は既定でスタンダード（`regulation_id=1`）を送る。
- 週は月曜始まり（`usecase/week.go`）。週次デッキ使用率の `week` クエリは月曜日の `YYYY-MM-DD`。
- ユーザー統計API（`/users/:id/stats` / `deck_usage` / `opponent_deck_usage`）の `week` は
  週内の任意日 `YYYY-MM-DD`（`weekRange` が月曜へ正規化する）。期間指定の優先順は
  **week > year_month > season**。environment / standard_regulation との交差は他と同じ。

### 集計から外す2つのフラグ

戦績の集計(勝率・デッキ使用率・相手デッキ分布・週次のデッキ使用率・相手デッキの候補・MCP の成績)から
外す指定は、記録単位の `records.ignore_stats_flg` と対戦単位の `matches.ignore_stats_flg` の2つがある。
対戦単位はレギュレーション外のカードを使われた1戦などのためのもの(2026-12-13 追加)。
**対戦を数える集計を足すときは両方を条件に入れる**(既存の集計は `matches.deleted_at IS NULL` の隣に
`matches.ignore_stats_flg = false` を書いている)。記録数・イベント数のような記録の数え上げ、記録カードの
勝敗(`FindSummariesByRecordIds`)、称号・バッジ・きずな・カレンダーは対戦単位のフラグを見ない。
デッキ使用率は、外した対戦の数をデッキごとに `ignored_match_count` で返す(外した対戦しか無いデッキを、
画面が「まだ対戦記録がありません」と出さないため。不戦の `default_match_count` と同じ扱い)。
対戦の更新(`PUT /matches/:id`)で `ignore_stats_flg` を省くと今の値を残す(古い画面からの更新で外れないように)。

### 書き込みの整合性

1つの操作で複数テーブルに書くときは、**`repository.TransactionManager` で囲む**。囲まないと
片方だけコミットされ、「記録は保存されたのにタグが無い」「バッジは付与されたのに通知が無い」
といった食い違いが残る。バッジの付与と獲得通知のように、片方が欠けると**次回以降その処理を
スキップしてしまう**組み合わせは特に注意する（付与済みと判定され、通知が二度と作られない）。

**infrastructure の書き込みは必ず `dbFromContext(ctx, i.db)` を経由する。** `i.db` を直接
使うと、usecase 側でトランザクションに包んでも参加せず、上記の食い違いが起きる。読み取りは
対象外。`make lint-tx`（`make test` と CI から呼ばれる）が機械的に検査する。

**本体を保存したあとの付随処理（バッジ評価・ストリーク再計算・通知・外部通信）の失敗で、
作成・更新そのものを失敗させない。** ここでエラーを返すと、保存できているのにクライアントには
「失敗」と見えるため、ユーザーが作り直して同じデータが二重に登録される（IDはサーバ採番なので
重複を防げない）。失敗はログに残し、回復は `cmd/repair-streaks` と `cmd/backfill-notifications`
に委ねる。records / matches / decks / deck_codes の作成・更新はこの方針で揃えてある。

### トランザクション

`repository.TransactionManager.Do(ctx, fn)` を使う。実装は `*gorm.DB` をcontextへ埋め込み、
各リポジトリは `dbFromContext(ctx, i.db)` で「トランザクション中ならtx、なければ自前のdb」を
選ぶ。リポジトリに新しいメソッドを足すときも `dbFromContext` 経由にすること
（既存メソッドには `i.db` を直接使うものが残っているが、新規は揃える）。

### 外部通信

外部サイト（ポケモンカード公式・Tonamel）へのアクセスは必ず `internal/httpclient` を経由する。
`http.DefaultClient` / `http.Get` はタイムアウトが無く、外部サイトの遅延がAPIサーバの停止に
波及するため使わない。取得先URLはテストでhttptestサーバへ差し替えられるよう、定数ではなく
パッケージ変数にしてある（`tonamelEventBaseURL` など）。同様にS3クライアントも
インタフェース越しに扱い、実S3へ繋がずにテストできるようにしている。

## テストの規約

- サブテスト名は日本語で `正常系_...` / `異常系_...` を使う。
- controller / usecase 層: `internal/mock/mock_repository`・`mock_usecase` のmockgen生成モックと
  `httptest` を使う。`domain/repository` や `usecase` のインタフェースを変更したら
  **`make mockgen` を実行してモックを再生成する**（Makefileのmockgenターゲットへ新しい
  ソースの行を追加するのも忘れないこと）。
- infrastructure層: `setupSqlmockDB(t)`（`sqlmock_helper_test.go`）でsqlmock接続のgorm.DBを作る。
  GORMが更新する `updated_at` / `deleted_at` は `AnyTime{}` マッチャで受ける。
- 実DBに対するスモークテストは `internal/infrastructure/integration_test.go` に `TestIntegration*`
  として書く。`VSRECORDER_TEST_DATABASE_URL` 未設定時は自動でスキップされる。
- usecase 層のテストから**別の usecase を差し替えるときは `mock_usecase` を import できない**
  （`mock_usecase` が `usecase` を import しているため import cycle になる）。`stubBadgeEvaluation` /
  `stubPushNotifier`（`push_notifier_stub_test.go`）のように同パッケージ内の手書きスタブを使う。
- 現在時刻に依存するロジックは `timeNow` パッケージ変数を経由する。テストからは
  `overrideTimeNow(t, 固定時刻)`（usecase）で差し替える。パッケージ変数を書き換えるため、
  これを使うテストは並列実行しない。
- JWTが必要なテストは `internal/testutil` の `GenerateJWTSecret` / `GenerateJWT` を使う。
  認証ミドルウェアは uid の状態を `authentication.UserVerifier` に問い合わせる（未設定なら 500）ため、
  `internal/controller` のテストは `main_test.go` の `TestMain` で全 uid を有効として通している。
  別パッケージから認証ミドルウェアを通すテストを書くときも同様に `SetUserVerifier` を設定する。

### テストで時刻を作るときの Location

CIのrunnerは **UTC**、開発機と本番は **JST** で動く。テストの中で `time.Local` を使うと
同じコードが環境で別の結果になり、片方でしか落ちないテストができる。実際に、JSONを往復する
値を `time.Local` で作ったテストが手元（JST）では通るのにCI（UTC）で落ちたことがある
（`time.Parse` はオフセットがローカルと一致するときだけ `Local` を返すため、復元後の
Location が環境によって変わる）。

- **JSONやDBを往復する時刻は `time.UTC` で固定する。** リクエストの突き合わせや
  `require.Equal` での構造体比較は Location まで見る。
- **タイムゾーン差そのものを検証したいときは `time.FixedZone` で明示的に差を作る。**
  `time.Local` を使うと、UTCのCIでは差が消えて検証にならない。
- 日付の集合を組み立てて内部で完結する比較だけなら `time.Local` でもよい。

`make test` は UTC と Asia/Tokyo の両方で回るので、手元でこの種のズレに気づける。
CI（`.github/workflows/`）も同じく両方で実行する。

## リソースを追加・変更するときに触るファイル

1. `db/schema.sql` にテーブル定義（マイグレーションツールは無いので手で反映する）
2. `internal/infrastructure/model/xxx.go` — GORMモデル
3. `internal/domain/entity/xxx.go` — エンティティ
4. `internal/domain/repository/xxx.go` — リポジトリインタフェース
5. `internal/infrastructure/xxx.go` — 実装（+ `xxx_test.go` はsqlmock）
6. `internal/usecase/xxx.go` — ユースケース（インタフェース + 実装 + `XxxParam`）
7. `internal/controller/dto/xxx.go`・`presenter/xxx.go`・`validation/xxx.go`・
   必要なら `auth/authorization/xxx.go`・`helper/key.go` にSet/Get
8. `internal/controller/xxx.go` — `XxxPath` 定数、`RegisterRoute`、ハンドラ
9. `Makefile` のmockgenターゲットに行を追加 → `make mockgen`
10. `cmd/core-apiserver/main.go` に `controller.NewXxx(...).RegisterRoute(relativePath)` を追加

## cmd配下のバッチ

APIサーバ本体はdistrolessコンテナで動くためコンテナ内でバッチは実行できない。ホスト上で
`make build` して `bin/` へ出したバイナリを叩く（`config/crontab` 参照）。`make build` は
`cmd` 配下を全てビルドするので、バッチを直したらこれを実行するだけでcronの参照先も揃う。
バッチを追加・変更するときの決まり:

- `main.go` 冒頭のパッケージコメントに、目的・判定基準・冪等性・使い方（実行例）を書く。
  各バッチの仕様はここが正。
- 書き込みを伴うバッチは `-dry-run`（**デフォルト `true`**）と、対象を絞る `-user-id` を持たせる。
- 調査・確認ツールは既定で読み取り専用にし、差異検出時に終了コード1を返す `-exit-code` を持たせる。
- `.env` を `godotenv.Load()` で読むため、作業ディレクトリに依存する。cronからは必ず `cd` させる。
- `main()` の先頭で `logging.InitLogger` + `slog.SetDefault` を呼ぶ（「[ログ](#ログ)」参照）。
  進捗・失敗は `slog`（stderr・JSON）へ出し、`log.Printf` は使わない。dry-run や対象は
  メッセージを分岐させず `slog.Bool("dry_run", ...)` のように属性で出す（grepの条件を増やさないため）。
- 利用者ごとに処理して、1 人の失敗では止めないバッチ（通知系）は、失敗した人数を数えて
  `batchreport.Finish` で締める。失敗が 1 人でもあれば非 0 で終わり、`-notify-slack` を付けていれば
  Slack へ知らせる。失敗をログに出すだけで正常終了すると、全員ぶん失敗しても気づけない。
  データベースに繋がらない・対象の一覧を取れないなど、バッチ全体が続けられないときは
  `batchreport.Abort` で締める（同じ先へ知らせて非 0）。DB が落ちているときはまずここで止まる。
  **cron の行に `-notify-slack` を足すのは、そのバッチが受け付けるようになってから**
  （未定義の指定は起動時に弾かれ、バッチが 1 件も処理せずに終わる）。
- **人が目で読む一覧・表**（`list-deleted-users` の退会ユーザ一覧、`generate-deck-name-aliases`
  の候補一覧、`check-deleted-users-data` / `purge-deleted-user-data` のレポートと確認プロンプト）
  だけは `fmt.Printf` で標準出力へ出す。JSONに混ぜると桁が揃わず目視で比較できなくなるため、
  「レポートは stdout・ログは stderr」で分けている。

## デプロイ

本番（`vsrecorder.mobi`）は `docker-compose.yml` のとおり **`vsrecorder/core-apiserver:latest`** を
動かしている。このイメージを作るのは、main へのマージで動く **For Staging**（`staging.yml`）。
つまり main へ入れた変更は、次に本番で `make deploy` を実行した時点で本番に出る。
ステージング環境を挟んでいるわけではないので、main へは本番に出してよいものだけを入れる。

```sh
# 本番ホストで実行する
cd ~/vsrecorder/core-apiserver && git pull --ff-only && make deploy
```

- `make deploy` は `make build`（cron が叩く `bin/` のバッチ）→ イメージの pull →
  コンテナの作り直し → 名前の無くなった古いイメージの削除（作られて7日以内は残す）、の順に進む。
- **コンテナの作り直しのあいだも応答は止まらない。** `make swap`（`scripts/deploy-swap.sh`）が、新しい版の控え
  （`core-apiserver-standby`、8915 番）を先に立てて DB に届くのを確かめ、nginx の流す先を控えへ切り替えてから
  本体を作り直し、本体へ戻して控えを消す（30 秒ほど）。切り替えは nginx が旗のファイル
  （`/run/vsrecorder-deploy/core-apiserver-standby`）の有無で決める（proxy リポジトリの `sites-enabled/vsrecorder.mobi`）。
  新しい版が起動しない・DB に届かないときは控えの段階で止まり、本体には触らない。本体が立たずに止まったときは
  控えが応答を続けているので、原因を直して流し直す（本体の作り直しから続ける）。
  `docker compose up -d` を直接流すと控えを使わず、1〜2 秒のあいだ nginx が 503 を返す。
- コンテナのログは `docker-compose.yml` の `logging` で 10MiB × 3世代に抑えている。バッチのログ
  （`/var/log/vsrecorder/`）は `config/logrotate-vsrecorder` を本番の `/etc/logrotate.d/vsrecorder`
  に置いてローテーションする。これも `config/crontab` と同じく雛形で、置き方はファイル冒頭に書いた。
- **For Production（`production.yml`、`v*` タグで起動）は使っていない。** 2026-11-29 時点で
  タグは1つも無く、実行履歴も無い。バージョンを固定して出す運用に変えるときは、
  `docker-compose.yml` のイメージ指定とあわせて直すこと。
- `latest` は上書きされていくので、切り戻したくなりそうな変更を出す前に、今のイメージへ
  別名を付けておく（`docker tag vsrecorder/core-apiserver:latest vsrecorder/core-apiserver:rollback-<コミット>`）。
  切り戻すときは、その別名を `latest` に付け直して `make swap` を実行する（pull はしない）。`bin/` のバッチと `db/` は戻らないので、必要なら別に戻す。
- `db/schema.sql` は稼働中のDBには流さない。スキーマの変更は、デプロイの**前に**手で本番へ流す。
- 手で流す方式なので、流し忘れは、その表や制約に触る操作をするまで気づけない（2026-12-26 に、開発DBに
  `user_acquisitions` が無くて退会が 500 になった）。開発DBは `make check-schema` で `db/schema.sql` と
  比べられる。本番は、本番機で `bin/check-schema -dump > catalog.json`（構造の一覧だけを書き出す。
  読み取りのみ）を実行し、作業機で `go run ./cmd/check-schema -catalog catalog.json` と比べる。

## 設計判断の記録

仕様の背景・アルゴリズムは `adr/` に置く。`adr/*.md` は「なぜそう決めたか」（ADR）と
「どう動くか」（アルゴリズム仕様書）が混在しているので、既存の粒度に合わせて追記する。
`adr/security-review-2026-07-18.md` と `adr/security-review-2026-09-17.md` には対処済みの
セキュリティ指摘とその理由がまとまっており、認証・認可・入力処理・タイムアウト周りを触る前に
目を通すこと。

## 変更時に壊してはいけない不変条件

セキュリティ精査で入れた防御なので、外さないこと（`adr/security-review-2026-07-18.md`、
`adr/security-review-2026-09-17.md`）:

- `VSRECORDER_JWT_SECRET` は32文字以上必須。未設定・短すぎる場合は起動時にfail fastする。
  JWT検証側でも空鍵を拒否する二層防御になっている。
- JWTは `exp` 必須（`jwt.WithExpirationRequired()`）、issuerは `vsrecorder-webapp`、HMAC署名のみ許可。
- HTTPサーバのタイムアウト（ReadHeader 10s / Read 30s / Write 60s / Idle 120s）と
  `BodySizeLimitMiddleware`（1MiB）は全ルートに効かせる。
- `r.SetTrustedProxies(nil)` とCORSのオリジン許可リストは明示指定を維持する。
- `USERS_PLAYERS_LINKING_ENABLED=false` はプレイヤーID連携のキルスイッチ。未設定または
  `false` 以外なら有効という判定（`!= "false"`）を変えない。
- `VSRECORDER_MCP_ENABLED` は個人用アクセストークンのスイッチで、上とは向きが逆。
  `"true"` のときだけ発行と MCP エンドポイント（`/mcp`）を受け付ける（`== "true"`。未設定は無効）。
  一覧と失効は無効のときも通す（止めている間も、利用者が自分のトークンを失効させられるように）。
  そのうえで `VSRECORDER_MCP_ALLOWED_USER_IDS`（カンマ区切りの uid）に書いた利用者にだけ許す
  （`controller.McpAccess`）。全員に許すには `*` を書く。**空・未設定を「全員」にしない**
  （変数名の打ち間違いや値の入れ忘れが、全員に開く側へ倒れるため。空なら誰にも許さない）。
  許していない利用者は、一覧の `enabled` が false、発行と MCP は 503。
  uid を見るので、判定は認証のあとのミドルウェア（`allowedUserMiddleware`）で行う。
  **compose（`docker-compose.yml`）の `environment` に書いていない変数は、`.env` にあってもコンテナへ渡らない。**
  環境変数を足したら、compose にも足す（このスイッチは当初足し忘れていた）。
- **個人用アクセストークン（`api_tokens`、`adr/personal-access-token-and-mcp.md`）の平文は
  保存もログ出力もしない。** DB に持つのは SHA-256 のハッシュと末尾4文字だけで、平文を返すのは
  発行の応答の1回きり（`Cache-Control: no-store` 付き）。一覧の応答にハッシュを載せない。
- **個人用アクセストークンを、既存の認証ミドルウェア（`RequiredAuthenticationMiddleware` など）で
  通るようにしない。** 預け先の外部サービスから漏れても、書き込み・削除・退会・トークンの
  発行ができないようにするため。トークンで通してよいのは、返す項目を絞った読み取り専用の
  経路だけ。発行・一覧・失効（`/users/api_tokens`）は JWT でしか呼べない。
- **MCP エンドポイント（`controller/mcp.go`）のツールは読み取り専用で、返すのはトークンの持ち主の
  データだけ。** ツールの引数に「誰のデータか」を取らない（uid は要求ごとに作る MCP サーバが
  クロージャで持つ）。記録・デッキを引くクエリから `user_id` の条件を外さない（記録の ID は公開の記録から
  誰でも知り得る。`infrastructure/mcp_record.go`・`mcp_deck.go`・`mcp_match.go` はどのクエリにも持ち主の条件を入れている）。
  自由形式イベント・デッキ・デッキコードは、記録の持ち主のものだけを繋ぐ
  （`infrastructure/mcp_record.go` の `mcpRecordJoins`）。使用デッキ別の成績のデッキ名も、
  集計のクエリが返す名前を使わず、本人の未削除のデッキから引き直し、引けなかった行はポケモンも出さない
  （`usecase/mcp.go` の `GetDeckStats` → `FindNamesByIdsAndUserId`）。対戦とゲームは `user_id` が本人のものだけ、
  タグは本人のものとプリセットだけを返す。`get_record` の対戦も `list_matches` と同じ読み取り
  （`infrastructure/mcp_match.go`）で引き、対戦・記録・ゲームのどれも持ち主で絞る（既存の
  `Match.FindByRecordId` は記録の ID だけで引き、持ち主を見ないので、MCP では使わない）。どれも今は
  保存時に検証しているが、それ以前のデータが他人のものを指していても出さないための絞り込みで、
  「保存時に見ているから要らない」と外さない。外へ出す項目は `dto/mcp.go` に書いたものだけで、
  足すときは ADR の D5（返さない項目）に当たらないかを確かめる。
- **MCP で本人以外のデータにもとづく結果を返すのは、称号ごとの人数（`get_designation_distribution`）だけ。**
  返すのは全利用者の人数の集計で、個々の利用者は分からない（認証なしの `GET /designations/stats` と同じ数字）。
  全利用者を数える重い集計なので、結果をシーズンごとに 10 分使い回す（`usecase/mcp.go` の
  `GetDesignationDistribution`。集計中の重ねての呼び出しは終わるのを待たせ、失敗は持ち置かない）。
  全体の集計をほかにも足すときは、同じく個人が分からない形にし、使い回しを付ける。
- **MCP の称号とランク（`get_designation`）は、画面と同じ usecase（`Designation.GetByUserId`）を呼ぶ。**
  判定を MCP 側へ写さない（条件を変えたときに画面と食い違う）。進み具合と案内は文にして返す
  （`presenter/mcp.go` の `mcpDesignationProgress`・`mcpDesignationNote`）ので、称号の条件の種類
  （`criteria_type`）を足したり画面の案内を変えたりしたら、ここも揃える。プレイヤーズクラブの
  プレイヤーIDは MCP から返さない（`get_profile`・`get_designation` とも、連携しているかどうかだけ）。
  連携の受け付けを止めている間（`USERS_PLAYERS_LINKING_ENABLED=false`）は、連携を勧める文を出さない
  （`mcpDesignationNote` の `playersClubLinkingEnabled`）。連携を勧める案内を足すときは、ここを通す。
- **MCP が返す「記録の何戦目か」（`order`）は、`infrastructure/mcp_match.go` の1か所で数える。**
  `list_matches` も `get_record` も `McpMatch.FindByUserId` で対戦を引く。本人の・消していない対戦を
  記録ごとに「`position` の順、同じなら最初のゲームを作った順（ゲームの無い対戦は最後）、それも同じなら
  ID の順」で数えてから（`mcpMatchOrderedSelect` の `ROW_NUMBER()`）、相手デッキなどの条件を当てる。
  絞り込みを内側のクエリへ移すと、当たった対戦だけで番号を振り直してしまう（記録1件への絞り込みだけは、
  記録ごとに数えるので内側でよい）。並べ方は画面の記録の詳細（`Match.FindByRecordId`）に合わせてあり、
  `TestIntegrationMcpMatchRepository` が同じ DB で引き比べている。画面の `ORDER BY` を変えるときは、
  こちらも揃える。
- **`McpMatch.FindByUserId` の続きの有無と位置は、DB が返した行から決める**（対戦の件数からではない）。
  対戦のあとで記録を引き直し、その間に消された記録の行は落とす。落としたあとの件数で「続きなし」と
  判断すると、後ろの対戦が黙って欠ける。
- **MCP の経路は、末尾に `/` を付けた URL も同じ処理で受ける**（`controller.McpPaths`）。登録を外すと
  gin が 307 で送り返し、POST の 307 を追わないクライアント（Python の urllib。Muse はこれ）がつながらない。
  CORS の検査から外すパス（`main.go`）にも同じ一覧を渡す。
- **運用者が意図して止めている間の 503 は `apierror.NewIntended` で作る**（ログが WARN になる）。
  止めている間は届く要求の数だけ出るので、ERROR にすると本当の異常が埋もれる。
- **MCP の成績のツール（`get_overall_stats`・`get_deck_stats`・`get_opponent_deck_stats`）は、
  既存の usecase（`UserStat`・`DeckUsageStat`・`OpponentDeckUsageStat`）を通さない。** 既存の usecase は
  期間を指定しないときの既定が画面ごとに違う（全体は当月、相手デッキ別は全期間など）。MCP では
  3 本とも「指定なしは全期間」に揃え、期間は `Mcp.statPeriod` の1か所で組み立てる。
  `year_month`・`week`・`season` の同時指定は、黙って1つを選ばず引数の誤りとして返す
  （`controller/mcp.go` の `newMcpStatFilter`）。成績のツールを足すときも同じ引数（`dto.McpStatPeriodInput`）と
  同じ組み立てを使う。
- **MCP の成績のイベントでの絞り込み（`event_type`・`event_category`）は、期間と一緒に
  `repository.StatPeriod.Event` で運び、`infrastructure.applyStatPeriod` の1か所で付ける。**
  成績の問い合わせを足すときは `applyStatPeriod` を通す（通さない問い合わせは、イベントで絞っても
  絞られない数字を黙って返す）。画面の API は `Event` を渡さないので、問い合わせは変わらない。
  `event_category` は公式イベントの種別の名前（`entity.McpOfficialEventCategories`。記録の
  `event.category` と同じ値）で受け、問い合わせは種別の ID（`entity.McpOfficialEventTypeId`）で絞る
  （名前は公式サイトの表記で、変わり得る。種別を足すときは一覧と ID の表の両方へ）。引数の検証は `controller/mcp.go` の `validateMcpEventFilter` に
  まとめてある（成績・推移・`list_records`・`list_matches` で同じ引数 `dto.McpEventFilterInput`）。
- **相手デッキ別の先攻・後攻のゲームの成績は、MCP だけが数える**（`FindOpponentDeckUsageStatWithTurns`）。
  画面の API（`FindOpponentDeckUsageStat`）は数えず、問い合わせも増えない。画面で使うことになったら、
  口を1つに戻すのではなく、画面の usecase から数えるほうを呼ぶ。
- **MCP の成績の推移（`get_stats_trend`）は、期間を区切り（月・週）の境目に揃え、対戦の無い区切りも
  0 件の行で返す。** 揃えるのは `controller/mcp.go` の `newMcpStatsTrendFilter`、埋めるのは
  `usecase/mcp.go` の `GetStatsTrend`。区切りの数には上限がある（`entity.McpStatsTrendMaxBuckets`）。
  `DATE_TRUNC` の単位は SQL に文字列で入るので、引数の値をそのまま入れない
  （`infrastructure/user_stat_history.go` の `FindUserStatTrend`）。
- **MCP のツールの定義（`tools/list` の応答）は 32KB を目安にする**（`TestMcpController` の
  「tools/list」が検査する。2026-12-12 にツール 14 本で約 29.9KB、12-13 に 15 本で約 30.9KB）。AI エージェントは会話のたびに
  これを読む。引数やツールを足すときは、繰り返し載る引数の説明（`dto.McpStatPeriodInput`・
  `dto.McpEventFilterInput`）を短く保つ。
- **MCP のレート制限は、ツールの呼び出し(1分60回、`controller.McpToolCallsPerMinute`)と HTTP の要求
  (1分240回、`authentication.ApiTokenRequestsPerMinute`)を別々に数える。1つにまとめない。**
  Meta の Muse は、ツールを1回呼ぶたびに要求を3本(initialize → 通知 → tools/call)送る。要求の数だけで
  数えると、呼べるツールが3分の1になる。ツールの枠は SDK の受信ミドルウェア(`newServer`)で数え、
  超えたら HTTP 200 のままツールのエラーで返す。要求の枠は、ツールの枠の3倍より多く保つ
  (`TestMcpController` の「ツールの呼び出しの上限」で確かめている)。
- **MCP のツールが返す件数と文字数には上限を付け、メモは DB から読む時点で切る。** 一覧は `limit` と続きの位置、
  相手デッキ別の成績は上位 `limit` 件と切る前の種類の数、`get_record` の対戦と `get_deck` のバージョンは
  100 件まで。メモは1件の長さと1回の応答の合計の両方に上限がある（値と理由は `entity/mcp_limit.go`。
  切ったら `memo_truncated`）。リポジトリは `LEFT(memo, 上限 + 1)` で読む。全文を読んでから切ると、
  メモを1万字まで書いた記録1件で当時のコンテナのメモリ上限（128MiB）を超えた（2026-12-11 に作業機で再現。
  `get_record` 1回で 239MB）。メモを返す読み取りを足すときは、同じ形にする。
- **相手デッキ別の集計（`OpponentDeckUsageStat.FindOpponentDeckUsageStat`）は、読む対戦を新しいほうから
  10,000 件までにしている**（`entity.OpponentDeckUsageStatMaxMatches`。画面の API と MCP の両方が通る）。
  対戦の数は作る側で縛っていないので、読む側で止めないと、作り込んだ利用者の集計1回が対戦の数だけメモリを使う。
  超えたら `Truncated`（応答では `matches_truncated`）を立てる。対戦は新しい順に読んでから古い順へ戻しており、
  絞り込みを `WITH ... AS MATERIALIZED` に入れているのは、`LIMIT` を足したことで絞り込みの実行計画が
  変わらないようにするため。条件を足すときは `matched` の側に足す（外側に足すと、上限のあとで絞ることになる）。
  並びと打ち切りは `TestIntegrationOpponentDeckUsageStatLimit` が実 DB で確かめている。
- **MCP のツールは `addMcpTool` で足す（SDK の `mcp.AddTool` を直接呼ばない）。** 結果は JSON をテキストに
  1回だけ入れて返す。SDK に出力の型を渡すと、出力のスキーマがツールの定義に載り、結果も
  `structuredContent` とテキストの両方に入って、AI が読む量もメモリも倍になる。出力の `jsonschema` タグは
  AI に渡らないので、AI に伝える必要のある項目の意味はツールの説明に書く。
- **MCP のツールは、同時に全体で 8 本・1人 2 本まで、1本 15 秒まで**（`mcpToolConcurrency`・
  `mcpToolConcurrencyPerUser`・`mcpRequestTimeout`。受信ミドルウェアで掛ける）。枠は利用者ごと → 全体の順に
  取る（逆にすると、自分の順番を待つ呼び出しが全体の枠を塞ぐ）。MCP 用の読み取りを足すときは、
  クエリに `ctx` を渡す（期限でクエリが止まる）。**画面の API と共有している repository の読み取りを
  MCP から呼ぶときは、`i.db` の代わりに `dbWithDeadline(ctx, i.db)` を使う**（`infrastructure/query_deadline.go`。
  期限の付いた ctx のときだけクエリに渡すので、期限の無い画面の API の挙動は変わらない）。足したら
  `TestMcpSharedQueriesStopAtDeadline` にも足す。ツールや、ツールの中の分岐を足したときは、
  `TestIntegrationMcpQueriesCarryDeadline`（実 DB で 15 本を流し、流れたクエリが全部期限を持つかを見る）に、
  その経路を通る呼び出しとデータを足す。付け忘れると、DB が詰まったときにそのツールが期限を
  超えて枠と DB の接続を持ち続ける。称号の分布の集計だけは、集計役の要求の期限ではなく専用の期限
  （`McpDesignationDistributionAggregateTimeout`）で止める。
- **MCP のツールで外(DB 以外)を待つのは `get_deck_cards` だけで、同時に走らせる数を別の枠で抑えている**
  （`controller/mcp.go` の `mcpDeckCardsConcurrency`。deckcard-api を最大 10 秒待つ）。全体の枠
  （`mcpToolConcurrency`）は「ツールは数十 ms で終わる」前提で決めてあるので、外を待つツールを足すときは
  同じように別の枠を付ける。付けないと、上流が詰まったときに全体の枠が埋まり、DB だけのツールまで
  「混み合っています」になる。
- **MCP のツールの引数は、値が `null` の項目を SDK の検査の前に取り除いている**（`controller/mcp.go` の
  `dropNullMcpArguments`。受信ミドルウェアの中）。AI エージェントは指定しない引数を `null` で送ることがあり、
  SDK は `null` を型の誤りとして断る。引数に入れ子の値（オブジェクト・配列）を足すときは、内側の `null` を
  どう扱うかをここで決める（今はいちばん外側しか見ない）。
- **AI エージェントが引数を取り違えただけで起きるエラーを、ERROR のログにしない。** 存在しない
  環境・シーズンの ID（`apperror.ErrEnvironmentNotFound`・`ErrSeasonNotFound`）は `usecase/util.go` の
  `logError` で Debug に落としている。MCP の引数から届く「見つからない」を足すときは、ここにも足す。
- **MCP の経路と個人用アクセストークンの検証は、拒否を 403・404 で返さない。** nginx の前段の
  fail2ban が 403・404・444 を数えて送信元を締め出す。預け先の AI サービスの送信元 IP は複数の
  利用者で共有されている可能性があり、1人の期限切れトークンで他の利用者まで巻き添えにしないため。
  認証の失敗は 401、レート超過は 429、無効化中は 503、形の悪い要求は 400、ツールのエラー
  （見つからない・引数の誤り）は HTTP 200 のままツールの結果として返す。次の3つを外さない:
  - 経路の登録は `router.Any`（登録していないメソッドには gin が 404 を返す）。
  - `mcpResponseWriter` が SDK の 403・404 を 400 に書き換える（SDK は新しい版のプロトコルで、
    知らないメソッドに HTTP の 404 を返す）。SDK を上げたら、返す状態コードが増えていないかを
    `TestMcpController` の「SDKの応答の書き換え」のテストで確かめる。
  - `main.go` で MCP の経路を `internal.CORSMiddleware` の対象外にしている（gin-contrib/cors は
    許可していない `Origin` の付いた要求をメソッドを問わず 403 で断る）。
- **MCP のツールの処理は、gin の `Recovery` が届かないゴルーチンで動く。** SDK はパニックを
  回復しないので、`newServer` の受信ミドルウェアの `recover` を外すと、ツールの1回のパニックで
  core-apiserver ごと落ちる。ツールを足すときも、この受信ミドルウェアを通る形（`mcp.AddTool`）で足す。
- **MCP サーバが名乗る機能（`ServerOptions.Capabilities`）は `tools` だけにする。** 既定に戻すと
  通知の配信を名乗り、新しい版のクライアントが `subscriptions/listen` で SSE を開いたままにする。
- **個人用アクセストークンの発行（`usecase.ApiToken.Create`）は、トランザクションの先頭で
  `LockByUserId` を取ってから本数を数える。** ロックを外すと、同時に届いた発行が上限（5本）を超える。
- **MCP の経路で JSON-RPC の一括（配列の本文）を通さない。** SDK は古い版のクライアント向けに
  受け付けてしまうので `Mcp.Serve` で断っている。通すと HTTP の要求1回にメッセージを
  いくつでも詰められ、HTTP の要求の数で数えているレート制限が効かなくなる（ツールの呼び出しの枠は
  メッセージごとに数えるので残る）。
- push の 403（VAPID の資格情報が拒否された）で購読を失効させる条件を緩めない
  （`usecase/push_notifier.go` の `isStaleCredentialRejection`）。403 は「その購読だけが古い
  公開鍵で作られている」場合と「サーバの鍵設定を誤った」場合の両方で起きる。同じプロセスで
  1件でも受理されている（＝鍵は正しい）ときだけ前者と断定して失効させる。無条件に失効させると
  鍵の設定ミスで全購読が消え、全ユーザーに許諾を取り直させることになる（回復不能）。
- push 購読（endpoint は全体で一意）の持ち主変更は、鍵（p256dh / auth）が一致するときだけ許す
  （`usecase/push_subscription.go` の `canTakeOverPushSubscription`）。同じ端末でのアカウント切替は
  鍵が同じなので通り、endpoint しか知らない第三者が持ち主を奪って通知を止めることはできない。
- **リクエストボディで参照する他リソース（`deck_id` / `deck_code_id` / `record_id` /
  `unofficial_event_id`）は、usecase が保存前に本人のものか検証する**（`usecase/ownership.go`）。
  認可ミドルウェアが見るのはパスの `:id` だけなので、ボディの参照先はここでしか守れない。
  他人のもの・存在しないものはどちらも `apperror.ErrRecordNotFound`（IDの存在を教えない）にし、
  コントローラは 404 を返す。参照先を持つ書き込みを追加したら同じ検証を入れること。
  `unofficial_event_id` だけは、記録の更新で値が変わらないときは検証しない（参照先のイベントが
  消えている記録でも、ほかの項目を更新できるようにするため）。
- **記録の削除（`infrastructure.Record.Delete`）が一緒に消す自由形式イベントは、記録の持ち主の
  ものに限る**（`user_id` の条件を外さない）。他人のイベントを指す記録が残っていても、その記録を
  消すことで相手のイベントが消えないようにするため。
- **デッキ／デッキコードで絞る記録の一覧（`FindByDeckId` 系）は必ず `user_id` も条件に含める。**
  デッキIDは公開情報から誰でも知り得るため、`deck_id` だけで絞ると他人の非公開記録が返る。
- 相手デッキの入力候補は `GET /matches/opponent_deck_candidates` が「表記 × スプライト」の
  出現回数だけを返す（`adr/opponent-deck-candidates.md`）。**誰の対戦かを含む応答を候補の素材に
  流用しない。** 以前は `GET /matches`（ユーザー横断の最新対戦）を流用しており、対戦結果そのものが
  横断で読めていた（`adr/security-review-2026-09-17.md` の 2）。そのエンドポイントは削除済み。
- 一覧系の `limit` は `helper.MaxLimit`（100）で頭打ちにする。上限が無いと未認証の公開一覧に
  巨大な `limit` を渡すだけでコンテナのメモリ上限（256MiB。当時は 128MiB）を超えて落とせる。
- 公式イベントの一覧（`GET /official_events`）は `limit` を持たず、期間と種類で絞る。期間幅の上限
  （`validation.officialEventsRangeMaxDays`）と件数の上限（`infrastructure.officialEventsFindLimit`。
  超えたら `apperror.ErrTooManyResults` → 400）を外さない。official_events は100万行を超えており、
  未認証で広い期間を1回指定されるだけで、同じくメモリ上限を超えうる。
- 外部サイトのURLやストレージのキーに埋め込む値（デッキコード・Tonamel の大会ID）は
  `entity.IsValidDeckCodeFormat` / `entity.IsValidTonamelEventId` で文字種を検証し、埋め込みは
  `url.PathEscape` を通す。
- **認証ミドルウェアは署名に加えて uid の状態（登録済み・退会していない）を確認する**
  （`authentication.SetUserVerifier` で main が `usecase.ActiveUserVerifier` を注入。未設定なら 500）。
  登録前の uid を通してよいのは `POST /users` だけで、そこだけ `RegistrationAuthenticationMiddleware`
  を使う。他のルートで使わないこと。
- 非公開デッキの派生データ（デッキコードの個別・デッキ別一覧）はデッキ本体と同じ公開範囲で守る
  （`DeckCodeGetByIdAuthorizationMiddleware` / `DeckGetByIdAuthorizationMiddleware`）。
  デッキIDは公開記録から誰でも知り得るので、「IDを知らなければ辿れない」を防御にしない。
- 外部サイト（tonamel.com）の取得は保存済み（`tonamel_events`）を先に引き、応答本文の上限と
  同時取得数の上限（`infrastructure/tonamel_event.go`）を外さない。未認証で叩ける経路から走るため。
- リクエストボディの参照先IDは列幅（`MaxEntityIdLength` / `MaxUserIdLength`）を、スプライトは
  `validatePokemonSprites` を通す。保存時の外部キー違反は `wrapForeignKeyViolation` で
  `apperror.ErrInvalidReference`（400）にする。

### 退会したユーザのデータを残さない

退会（`usecase.User.Delete`）は、そのユーザに紐づくデータを**すべて**削除する。対象は
「`user_id` を持つテーブル」と「それらへFKで繋がる中間テーブル」の全部で、論理削除
（`deleted_at`）を持つテーブルは論理削除、持たないテーブルは行ごと物理削除する。
唯一の例外は `matches.opponents_user_id` で、これは他のユーザが作った対戦記録の中で
対戦相手として参照されているもの。他人のデータなので消さない。

**ユーザに紐づくテーブルを追加したら、次の4箇所を必ず揃えて更新すること。**

1. そのテーブルのリポジトリに `DeleteByUserId` を足し、`usecase.User.Delete` から呼ぶ
2. `internal/usecase/user_test.go` の `expectDeleteAllUserData` に足す
   （呼び忘れるとgomockの未消化EXPECTで落ちる）
3. `cmd/check-deleted-users-data` の `specs` と、`main_test.go` の `TestSpecs` の一覧に足す
4. `cmd/purge-deleted-user-data`（退会済みユーザのデータを物理削除するバッチ）の `specs` と、
   `main_test.go` の一覧に足す。specs の**並び順がそのまま削除順**になるため、FKの子を親より
   先に置くこと（`TestSpecsDeleteOrder` が依存関係を検査する）

中間テーブルは付与先（deck/record/match など）のリポジトリ側で、親を論理削除する**前に**
消す。GORMがサブクエリへ `deleted_at IS NULL` を付けるため、親を先に消すと子が消し残る。

### 退会済みユーザのデータの物理削除

個人情報の削除要求などで、論理削除された実体も含めてDBから消したい場合は
`cmd/purge-deleted-user-data`（`-user-id` 必須・`-dry-run` 既定 true）を使う。

**`users` の行は消さない。** 消すと `usecase.User.Create` の `IsWithdrawn` による
「退会済みUIDでの再登録拒否」が効かなくなり、`cmd/check-deleted-users-data` も users との
結合で検出しているため消し残しを追えなくなる。代わりに `users.purged_at` へ実行日時を記録し、
「退会しただけ」と「データはもう存在しない」を区別する。`cmd/list-deleted-users` は
`purged_at` が入った行を既定で一覧から外す（`-include-purged` で表示）。

`users.purged_at` はバッチ専用の列で、APIからは書き込まない。`model.User` の `PurgedAt` に
`gorm:"->"`（読み取り専用）を付けてあるのは、GORMの `Save` が全カラムを更新するため、
タグが無いとプロフィール更新のたびに NULL で上書きされてしまうから。

## コーディングスタイル

- コメント・ドキュメント・テスト名は日本語。コメントには「何をしているか」ではなく
  **なぜそうしたか**（採用理由、避けたい事象）を書く既存の慣習に合わせる。
- ログは `log/slog`。リクエストログは `internal/middleware.go` が `request_id` 付きで出力する。
  各層でのログの出し方は「[ログ](#ログ)」を参照。ログメッセージ本文だけは英語で書く
  （コメント・ドキュメントは日本語という他の規約とは異なる、既存の慣習）。
- IDはULID（`generateId()`）。ユーザーIDだけはFirebase Authenticationのuidをそのまま使う。
- 秘密情報は `.env`（gitignore済み）。`.env.sample` に変数を追加したら説明コメントも書く。

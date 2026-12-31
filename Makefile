SHELL := /bin/bash

# test は CI と同じ2つのタイムゾーンで回す。-count=1 が要るのは、TZ はテストキャッシュの
# キーに入らず、付けないと2回目が (cached) で素通りしてしまうため。CIのrunnerはUTC、開発機と本番はJSTのため、
# 片方でしか実行しないと「手元では通るがCIで落ちる(逆もある)」テストを見逃す。
# 実際に time.Local で作った時刻をJSON経由で比較するテストが、JSTでだけ通る状態で
# すり抜けたことがある(テストで時刻を作るときの決まりは AGENTS.md 参照)。
# lint-tx は infrastructure の書き込みが dbFromContext を経由しているかを検査する。
# i.db を直接使うと、usecase 側でトランザクションに包んでも参加せず、片方だけ
# コミットされる(記録は保存されたのにタグが無い、バッジは付いたのに通知が無い等)。
# 読み取りは対象外。書き込みだけを見る。CI の test ジョブでも実行する。
.PHONY: lint-tx
lint-tx:
	@if grep -rnE 'i\.db\.(Save|Create|Delete|Updates|Exec|Transaction)\(' --include='*.go' internal/infrastructure/ | grep -v '_test\.go'; then \
		echo ""; \
		echo "上の書き込みは dbFromContext(ctx, i.db) を経由してください(外側のトランザクションに参加させるため)"; \
		exit 1; \
	fi

# lint-fmt は gofmt で整形されていない .go ファイルが無いかを検査する(CI の test ジョブでも実行する)。
# 対象は git 管理下のファイルだけ(bin/ などの生成物は見ない)。直すときは gofmt -w <ファイル>。
.PHONY: lint-fmt
lint-fmt:
	@files=$$(gofmt -l $$(git ls-files '*.go')); \
	if [ -n "$$files" ]; then \
		echo "$$files"; \
		echo ""; \
		echo "上のファイルが gofmt で整形されていません。gofmt -w で整形してください"; \
		exit 1; \
	fi

.PHONY: test
test:
	go mod tidy
	$(MAKE) lint-fmt
	$(MAKE) lint-tx
	TZ=UTC go test -count=1 -v -cover -race ./...
	TZ=Asia/Tokyo go test -count=1 -v -cover -race ./...

# integration-test は使い捨てのPostgresコンテナを起動し、db/schema.sql を適用した上で
# リポジトリ層の統合テスト(TestIntegration*)を実行する。終了後にコンテナは破棄される。
# postgres のイメージはデータ置き場をボリュームとして宣言しているので、-v を付けて消さないと
# 実行のたびに匿名ボリュームが残る(2026-11-27 に作業機で 289 個・約 15GB 溜まっていた)。
#
# schema.sql は ON_ERROR_STOP=1 で流し、1文でも失敗したらテストに進まず落とす。psql は既定では
# エラーを出しても次の文へ進むので、付けないと schema.sql の誤り(構文エラー・存在しない表への
# 参照など)が、その表に触るテストが無い限り素通りする。2026-11-29 までは付けておらず、
# 外部キー違反で入らない INSERT が13件あることに気づけなかった。
# GRANT ... TO grafana が通るよう、流す前に grafana ロールだけ作っておく(本番では
# grafana リポジトリの setup-grafana.sh が作る)。
# db/official_event_environments.sql はここでは流さない(参照先の official_events が空のため)。
#
# イメージと照合順序(C.UTF-8)は、本番(vsrecorder/postgres の docker-compose.yml)にそろえる。
# 照合順序が違うと、文字列の並びが本番と変わる。本番の版を上げたら、ここも同じ版に上げる。
#
# -p 1 でパッケージを直列に走らせる。全パッケージが同じ1つのDBを共有しているため、
# 並列だと TRUNCATE やFK参照のロックが交差してデッドロック(SQLSTATE 40P01)になり、
# 通ったり落ちたりする。
.PHONY: integration-test
integration-test:
	docker rm -f -v vsrecorder-test-db 2>/dev/null || true
	docker run -d --name vsrecorder-test-db \
		-e POSTGRES_USER=vsrecorder -e POSTGRES_PASSWORD=vsrecorder -e POSTGRES_DB=vsrecorder_test \
		-e POSTGRES_INITDB_ARGS="--encoding=UTF8 --locale=C.UTF-8" \
		-e TZ=Asia/Tokyo -p 15432:5432 postgres:16.16-bookworm
	@until docker exec vsrecorder-test-db pg_isready -U vsrecorder >/dev/null 2>&1; do sleep 1; done
	docker exec vsrecorder-test-db psql -q -v ON_ERROR_STOP=1 -U vsrecorder -d vsrecorder_test -c "CREATE ROLE grafana" \
		|| { docker rm -f -v vsrecorder-test-db >/dev/null; exit 1; }
	docker exec -i vsrecorder-test-db psql -q -v ON_ERROR_STOP=1 -U vsrecorder -d vsrecorder_test < db/schema.sql \
		|| { docker rm -f -v vsrecorder-test-db >/dev/null; exit 1; }
	TZ=Asia/Tokyo VSRECORDER_TEST_DATABASE_URL="host=localhost port=15432 user=vsrecorder password=vsrecorder dbname=vsrecorder_test sslmode=disable TimeZone=Asia/Tokyo" \
		go test -p 1 -count=1 -v -run TestIntegration ./internal/infrastructure/ ./cmd/backfill-acespec-tags/ ./cmd/backfill-user-environment-badges/ ./cmd/check-deleted-users-data/ ./cmd/purge-deleted-user-data/ ./cmd/export-kizuna/ ./cmd/notify-announcement/ ./cmd/check-schema/ ; \
		status=$$?; docker rm -f -v vsrecorder-test-db >/dev/null; exit $$status

# check-schema は、.env の指す DB の構造が db/schema.sql と同じかを確かめる(DB へは書き込まない)。
# スキーマの変更は手で各 DB へ流すので、流し忘れがあっても、その表に触る操作をするまで気づけない
# (2026-12-26 に、開発 DB に user_acquisitions が無くて退会が 500 になった)。schema.sql を変えた
# ブランチへ切り替えたときや、DB へ DDL を流したあとに実行する。Docker が要る。
# 不足・相違があれば終了コード 1。DB にだけあるテーブルなどは知らせるだけ(失敗にするなら ARGS=-strict)。
# 本番の比べ方などは cmd/check-schema/main.go の冒頭を参照。
.PHONY: check-schema
check-schema:
	go run ./cmd/check-schema $(ARGS)

.PHONY: run
run:
	go mod tidy
	go run cmd/core-apiserver/main.go

# build は cmd 配下の全コマンドを bin/ へ出力する(バイナリ名はディレクトリ名)。
# APIサーバ本体はdistrolessコンテナで動くためコンテナ内でバッチを実行できず、cron は
# ホスト上の bin/ のバイナリを叩く(config/crontab)。コマンドごとに go build していると
# 追加・修正したバッチのビルドを忘れ、cron が古いバイナリのまま動き続けるため、
# 1コマンドで全部揃うようにしている。bin/ は .gitignore 済み。
.PHONY: build
build:
	git pull --ff-only
	git fetch --prune
	go mod tidy
	go build -o bin/ ./cmd/...

PHONY: mockgen
mockgen:
	mockgen -source=./internal/domain/repository/record.go -destination=./internal/mock/mock_repository/record.go
	mockgen -source=./internal/domain/repository/user.go -destination=./internal/mock/mock_repository/user.go
	mockgen -source=./internal/domain/repository/official_event.go -destination=./internal/mock/mock_repository/official_event.go
	mockgen -source=./internal/domain/repository/official_event_environment.go -destination=./internal/mock/mock_repository/official_event_environment.go
	mockgen -source=./internal/domain/repository/tonamel_event.go -destination=./internal/mock/mock_repository/tonamel_event.go
	mockgen -source=./internal/domain/repository/tonamel_event_store.go -destination=./internal/mock/mock_repository/tonamel_event_store.go
	mockgen -source=./internal/domain/repository/deck.go -destination=./internal/mock/mock_repository/deck.go
	mockgen -source=./internal/domain/repository/deck_code.go -destination=./internal/mock/mock_repository/deck_code.go
	mockgen -source=./internal/domain/repository/tag.go -destination=./internal/mock/mock_repository/tag.go
	mockgen -source=./internal/domain/repository/deck_asset.go -destination=./internal/mock/mock_repository/deck_asset.go
	mockgen -source=./internal/domain/repository/match.go -destination=./internal/mock/mock_repository/match.go
	mockgen -source=./internal/domain/repository/game.go -destination=./internal/mock/mock_repository/game.go
	mockgen -source=./internal/domain/repository/environment.go -destination=./internal/mock/mock_repository/environment.go
	mockgen -source=./internal/domain/repository/user_stat.go -destination=./internal/mock/mock_repository/user_stat.go
	mockgen -source=./internal/domain/repository/user_stat_history.go -destination=./internal/mock/mock_repository/user_stat_history.go
	mockgen -source=./internal/domain/repository/opponent_deck_usage_stat.go -destination=./internal/mock/mock_repository/opponent_deck_usage_stat.go
	mockgen -source=./internal/domain/repository/deck_usage_stat.go -destination=./internal/mock/mock_repository/deck_usage_stat.go
	mockgen -source=./internal/domain/repository/kizuna.go -destination=./internal/mock/mock_repository/kizuna.go
	mockgen -source=./internal/domain/repository/oldest_record.go -destination=./internal/mock/mock_repository/oldest_record.go
	mockgen -source=./internal/domain/repository/opponent_deck_candidate.go -destination=./internal/mock/mock_repository/opponent_deck_candidate.go
	mockgen -source=./internal/domain/repository/opponent_deck.go -destination=./internal/mock/mock_repository/opponent_deck.go
	mockgen -source=./internal/domain/repository/weekly_deck_usage_stat.go -destination=./internal/mock/mock_repository/weekly_deck_usage_stat.go
	mockgen -source=./internal/domain/repository/standard_regulation.go -destination=./internal/mock/mock_repository/standard_regulation.go
	mockgen -source=./internal/domain/repository/regulation.go -destination=./internal/mock/mock_repository/regulation.go
	mockgen -source=./internal/domain/repository/badge_definition.go -destination=./internal/mock/mock_repository/badge_definition.go
	mockgen -source=./internal/domain/repository/user_badge.go -destination=./internal/mock/mock_repository/user_badge.go
	mockgen -source=./internal/domain/repository/user_streak.go -destination=./internal/mock/mock_repository/user_streak.go
	mockgen -source=./internal/domain/repository/user_daily_activity.go -destination=./internal/mock/mock_repository/user_daily_activity.go
	mockgen -source=./internal/domain/repository/badge_stats.go -destination=./internal/mock/mock_repository/badge_stats.go
	mockgen -source=./internal/domain/repository/designation.go -destination=./internal/mock/mock_repository/designation.go
	mockgen -source=./internal/domain/repository/designation_stats.go -destination=./internal/mock/mock_repository/designation_stats.go
	mockgen -source=./internal/domain/repository/championship_series.go -destination=./internal/mock/mock_repository/championship_series.go
	mockgen -source=./internal/domain/repository/notification.go -destination=./internal/mock/mock_repository/notification.go
	mockgen -source=./internal/domain/repository/user_environment_badge.go -destination=./internal/mock/mock_repository/user_environment_badge.go
	mockgen -source=./internal/domain/repository/user_favorite_deck.go -destination=./internal/mock/mock_repository/user_favorite_deck.go
	mockgen -source=./internal/domain/repository/user_player.go -destination=./internal/mock/mock_repository/user_player.go
	mockgen -source=./internal/domain/repository/transaction.go -destination=./internal/mock/mock_repository/transaction.go
	mockgen -source=./internal/domain/repository/calendar.go -destination=./internal/mock/mock_repository/calendar.go
	mockgen -source=./internal/domain/repository/championsleague_result.go -destination=./internal/mock/mock_repository/championsleague_result.go
	mockgen -source=./internal/domain/repository/championsleague_schedule.go -destination=./internal/mock/mock_repository/championsleague_schedule.go
	mockgen -source=./internal/domain/repository/cityleague_result.go -destination=./internal/mock/mock_repository/cityleague_result.go
	mockgen -source=./internal/domain/repository/cityleague_schedule.go -destination=./internal/mock/mock_repository/cityleague_schedule.go
	mockgen -source=./internal/domain/repository/unofficial_event.go -destination=./internal/mock/mock_repository/unofficial_event.go
	mockgen -source=./internal/domain/repository/push_subscription.go -destination=./internal/mock/mock_repository/push_subscription.go
	mockgen -source=./internal/domain/repository/api_token.go -destination=./internal/mock/mock_repository/api_token.go
	mockgen -source=./internal/domain/repository/mcp_record.go -destination=./internal/mock/mock_repository/mcp_record.go
	mockgen -source=./internal/domain/repository/mcp_deck.go -destination=./internal/mock/mock_repository/mcp_deck.go
	mockgen -source=./internal/domain/repository/mcp_match.go -destination=./internal/mock/mock_repository/mcp_match.go
	mockgen -source=./internal/domain/repository/push_delivery.go -destination=./internal/mock/mock_repository/push_delivery.go
	mockgen -source=./internal/domain/repository/user_acquisition.go -destination=./internal/mock/mock_repository/user_acquisition.go
	mockgen -source=./internal/domain/repository/push_sender.go -destination=./internal/mock/mock_repository/push_sender.go
	mockgen -source=./internal/domain/repository/pokemon_sprite.go -destination=./internal/mock/mock_repository/pokemon_sprite.go
	mockgen -source=./internal/domain/repository/shop.go -destination=./internal/mock/mock_repository/shop.go
	mockgen -source=./internal/domain/repository/site_stat.go -destination=./internal/mock/mock_repository/site_stat.go
	mockgen -source=./internal/domain/repository/user_gym.go -destination=./internal/mock/mock_repository/user_gym.go
	mockgen -source=./internal/domain/repository/deck_card.go -destination=./internal/mock/mock_repository/deck_card.go

	mockgen -source=./internal/usecase/record.go -destination=./internal/mock/mock_usecase/record.go
	mockgen -source=./internal/usecase/user.go -destination=./internal/mock/mock_usecase/user.go
	mockgen -source=./internal/usecase/official_event.go -destination=./internal/mock/mock_usecase/official_event.go
	mockgen -source=./internal/usecase/tonamel_event.go -destination=./internal/mock/mock_usecase/tonamel_event.go
	mockgen -source=./internal/usecase/deck.go -destination=./internal/mock/mock_usecase/deck.go
	mockgen -source=./internal/usecase/tag.go -destination=./internal/mock/mock_usecase/tag.go
	mockgen -source=./internal/usecase/match.go -destination=./internal/mock/mock_usecase/match.go
	mockgen -source=./internal/usecase/game.go -destination=./internal/mock/mock_usecase/game.go
	mockgen -source=./internal/usecase/environment.go -destination=./internal/mock/mock_usecase/environment.go
	mockgen -source=./internal/usecase/user_stat.go -destination=./internal/mock/mock_usecase/user_stat.go
	mockgen -source=./internal/usecase/user_stat_history.go -destination=./internal/mock/mock_usecase/user_stat_history.go
	mockgen -source=./internal/usecase/opponent_deck_usage_stat.go -destination=./internal/mock/mock_usecase/opponent_deck_usage_stat.go
	mockgen -source=./internal/usecase/deck_usage_stat.go -destination=./internal/mock/mock_usecase/deck_usage_stat.go
	mockgen -source=./internal/usecase/kizuna.go -destination=./internal/mock/mock_usecase/kizuna.go
	mockgen -source=./internal/usecase/oldest_record.go -destination=./internal/mock/mock_usecase/oldest_record.go
	mockgen -source=./internal/usecase/opponent_deck_candidate.go -destination=./internal/mock/mock_usecase/opponent_deck_candidate.go
	mockgen -source=./internal/usecase/opponent_deck.go -destination=./internal/mock/mock_usecase/opponent_deck.go
	mockgen -source=./internal/usecase/weekly_deck_usage_stat.go -destination=./internal/mock/mock_usecase/weekly_deck_usage_stat.go
	mockgen -source=./internal/usecase/standard_regulation.go -destination=./internal/mock/mock_usecase/standard_regulation.go
	mockgen -source=./internal/usecase/regulation.go -destination=./internal/mock/mock_usecase/regulation.go
	mockgen -source=./internal/usecase/badge.go -destination=./internal/mock/mock_usecase/badge.go
	mockgen -source=./internal/usecase/streak.go -destination=./internal/mock/mock_usecase/streak.go
	mockgen -source=./internal/usecase/user_daily_activity.go -destination=./internal/mock/mock_usecase/user_daily_activity.go
	mockgen -source=./internal/usecase/badge_evaluation.go -destination=./internal/mock/mock_usecase/badge_evaluation.go
	mockgen -source=./internal/usecase/designation_evaluation.go -destination=./internal/mock/mock_usecase/designation_evaluation.go
	mockgen -source=./internal/usecase/designation.go -destination=./internal/mock/mock_usecase/designation.go
	mockgen -source=./internal/usecase/notification.go -destination=./internal/mock/mock_usecase/notification.go
	mockgen -source=./internal/usecase/environment_badge.go -destination=./internal/mock/mock_usecase/environment_badge.go
	mockgen -source=./internal/usecase/environment_badge_evaluation.go -destination=./internal/mock/mock_usecase/environment_badge_evaluation.go
	mockgen -source=./internal/usecase/championsleague_result.go -destination=./internal/mock/mock_usecase/championsleague_result.go
	mockgen -source=./internal/usecase/championsleague_schedule.go -destination=./internal/mock/mock_usecase/championsleague_schedule.go
	mockgen -source=./internal/usecase/cityleague_result.go -destination=./internal/mock/mock_usecase/cityleague_result.go
	mockgen -source=./internal/usecase/calendar.go -destination=./internal/mock/mock_usecase/calendar.go
	mockgen -source=./internal/usecase/championship_series.go -destination=./internal/mock/mock_usecase/championship_series.go
	mockgen -source=./internal/usecase/cityleague_schedule.go -destination=./internal/mock/mock_usecase/cityleague_schedule.go
	mockgen -source=./internal/usecase/deck_code.go -destination=./internal/mock/mock_usecase/deck_code.go
	mockgen -source=./internal/usecase/unofficial_event.go -destination=./internal/mock/mock_usecase/unofficial_event.go
	mockgen -source=./internal/usecase/user_player.go -destination=./internal/mock/mock_usecase/user_player.go
	mockgen -source=./internal/usecase/push_subscription.go -destination=./internal/mock/mock_usecase/push_subscription.go
	mockgen -source=./internal/usecase/api_token.go -destination=./internal/mock/mock_usecase/api_token.go
	mockgen -source=./internal/usecase/mcp.go -destination=./internal/mock/mock_usecase/mcp.go
	mockgen -source=./internal/usecase/push_delivery.go -destination=./internal/mock/mock_usecase/push_delivery.go
	mockgen -source=./internal/usecase/user_acquisition.go -destination=./internal/mock/mock_usecase/user_acquisition.go
	mockgen -source=./internal/usecase/push_notifier.go -destination=./internal/mock/mock_usecase/push_notifier.go
	mockgen -source=./internal/usecase/shop.go -destination=./internal/mock/mock_usecase/shop.go
	mockgen -source=./internal/usecase/site_stat.go -destination=./internal/mock/mock_usecase/site_stat.go
	mockgen -source=./internal/usecase/user_gym.go -destination=./internal/mock/mock_usecase/user_gym.go

.PHONY: image
image:
	docker build . -t vsrecorder/core-apiserver:local
	docker push       vsrecorder/core-apiserver:local

# deploy は本番ホストで実行する(AGENTS.md の「デプロイ」)。
#
# 最後の prune は、pull で置き換わって名前の無くなった古いイメージを消す。消さないと
# デプロイのたびに残り、2026-11-29 には(ホスト上の他のサービスのぶんも含めて)52個・
# 約 1.2GB 溜まっていた。作られて7日以内のものは残すので、名前を付け忘れても直近の
# 版へは切り戻せる。名前の付いたイメージ(rollback-* など)は消えない。
# ホスト全体が対象なので、webapp など他のサービスの古いイメージも同じ条件で消える。
.PHONY: deploy
deploy: build
	docker compose pull
	$(MAKE) swap
	docker image prune -f --filter "until=168h"

#
# 本体のコンテナを、応答を止めずに作り直す(イメージか .env が変わっていなければ何もしない)。
#
# 新しい版の控えを先に立て、nginx の流す先を控えへ切り替えてから本体を作り直す。
# 手順と、途中で止まったときの扱いは scripts/deploy-swap.sh の冒頭を参照。
# .env の変更(機能の切り替え)を止めずに反映するときも、これを使う。
# make up はその場で作り直すので、1〜2 秒のあいだ nginx が 503 を返す。
#
.PHONY: swap
swap:
	./scripts/deploy-swap.sh

.PHONY: restart
restart:
	docker compose down
	docker compose up -d

.PHONY: up
up:
	docker compose up -d

.PHONY: down
down:
	docker compose down

.PHONY: log
log:
	docker logs -f core-apiserver-core-apiserver-1

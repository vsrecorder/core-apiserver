package infrastructure

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

// queryDeadlineProbe は、流れたクエリのうち、期限の無い ctx で流れたものを記録する。
type queryDeadlineProbe struct {
	mu      sync.Mutex
	total   int
	missing []string
}

func (p *queryDeadlineProbe) observe(tx *gorm.DB) {
	// 部分クエリ(Table("(?) AS m", sub) の sub)は、GORM が SQL を組み立てるためだけに
	// 同じコールバックへ通す(DryRun)。DB へは流れないので数えない
	if tx.DryRun {
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	p.total++
	if _, ok := tx.Statement.Context.Deadline(); !ok {
		p.missing = append(p.missing, tx.Statement.SQL.String())
	}
}

func (p *queryDeadlineProbe) reset() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.total, p.missing = 0, nil
}

func (p *queryDeadlineProbe) result() (int, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.total, append([]string(nil), p.missing...)
}

// MCP のツールが流すクエリは、1本残らず、要求の期限(controller の mcpRequestTimeout)を持つ ctx で流れる。
//
// 期限の無いクエリが混ざると、DB が詰まったときにそのツールが期限を超えて走り続け、同時実行の枠と
// DB の接続を持ったままになる(ADR の「6 回目の精査」)。sqlmock のテスト
// (TestMcpSharedQueriesStopAtDeadline)は各メソッドの最初のクエリしか見られないので、ここでは
// 実 DB にデータを入れて usecase の 14 本を本番と同じ組み立てで流し、実際に流れたクエリを全部見る。
// usecase に repository の呼び出しを足して ctx を渡し忘れた場合も、ここで落ちる。
func TestIntegrationMcpQueriesCarryDeadline(t *testing.T) {
	db := setupIntegrationDB(
		t, "match_tags", "match_pokemon_sprites", "games", "record_tags", "matches", "records", "tags",
		"deck_pokemon_sprites", "deck_codes", "decks", "unofficial_events", "tonamel_events", "official_events",
		"cityleague_results", "user_gyms", "users_players", "users",
	)

	probe := &queryDeadlineProbe{}
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("mcp_deadline_probe:query", probe.observe))
	require.NoError(t, db.Callback().Row().After("gorm:row").Register("mcp_deadline_probe:row", probe.observe))
	require.NoError(t, db.Callback().Raw().After("gorm:raw").Register("mcp_deadline_probe:raw", probe.observe))

	const (
		uid      = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		playerId = "1234567890"
		// シティリーグの成績はあるが、その記録を付けていない利用者(「記録を付けると満たす」の案内の経路)
		uidNoRecord      = "9hQkTn2cVbYw4LxRmZ0pAs7dEfG3"
		playerIdNoRecord = "0987654321"
		season           = "2027"
		shopId           = 990301
	)

	now := time.Now().Local().Truncate(time.Microsecond)
	eventDate := time.Date(2026, 12, 5, 0, 0, 0, 0, time.Local)

	// 利用者とプレイヤーズクラブとの連携
	require.NoError(t, db.Exec(`INSERT INTO users (id, created_at, updated_at, name) VALUES (?, now(), now(), 'テストトレーナー')`, uid).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO users_players (id, created_at, updated_at, user_id, player_id) VALUES ('up-deadline-1', now(), now(), ?, ?)`, uid, playerId,
	).Error)

	// Myジムと、そこで開かれる公式イベント(シティリーグと、開催前のジムバトル)
	insertTestShop(t, db, shopId, "期限テスト店", 13, "東京都")
	require.NoError(t, db.Exec(`INSERT INTO user_gyms (user_id, shop_id, created_at) VALUES (?, ?, now())`, uid, shopId).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO official_events (id, title, address, venue, date, type_id, type_name, league_title, shop_id, shop_name) VALUES
			(9301, 'シティリーグ シーズン2', '東京都', '会場A', '2026-12-05', ?, 'シティリーグ', 'マスター', ?, '期限テスト店'),
			(9302, 'ジムバトル', '東京都', '会場A', '2026-12-20', 4, 'ジムイベント', 'その他', ?, '期限テスト店')`,
		cityLeagueTypeId, shopId, shopId,
	).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO cityleague_results (cityleague_schedule_id, official_event_id, league_type, event_date, player_id, rank, point, deck_code)
		 VALUES ('2027s2', 9301, 1, '2026-12-05', ?, 1, 0, 'aaaaaa-bbbbbb-cccccc'),
		        ('2027s2', 9301, 1, '2026-12-05', ?, 2, 0, 'dddddd-eeeeee-ffffff')`, playerId, playerIdNoRecord,
	).Error)
	require.NoError(t, db.Exec(`INSERT INTO users (id, created_at, updated_at, name) VALUES (?, now(), now(), '記録なしトレーナー')`, uidNoRecord).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO users_players (id, created_at, updated_at, user_id, player_id) VALUES ('up-deadline-2', now(), now(), ?, ?)`, uidNoRecord, playerIdNoRecord,
	).Error)

	// デッキ(バージョン1つ・スプライトつき)
	require.NoError(t, db.Exec(`INSERT INTO pokemon_sprites (id, name) VALUES ('dl-it-0887', 'ドラパルト'), ('dl-it-0006', 'リザードン') ON CONFLICT (id) DO NOTHING`).Error)
	require.NoError(t, db.Create(&model.Deck{ID: "deck-dl1", CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "リザードン"}).Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-dl1", CreatedAt: now, UpdatedAt: now, UserId: uid, DeckId: "deck-dl1", Code: "aaaaaa-bbbbbb-cccccc"}).Error)
	require.NoError(t, db.Exec(`INSERT INTO deck_pokemon_sprites (deck_id, position, pokemon_sprite_id) VALUES ('deck-dl1', 1, 'dl-it-0006')`).Error)

	// 記録(シティリーグ、デッキつき)と対戦(相手デッキの表記・スプライト・ゲームつき)
	require.NoError(t, db.Create(&model.Record{
		ID: "rec-dl1", CreatedAt: now, UpdatedAt: now, UserId: uid, EventDate: eventDate, RegulationId: entity.RegulationIdStandard,
		OfficialEventId: model.NullableOfficialEventId(9301), DeckId: "deck-dl1", DeckCodeId: "dc-dl1",
	}).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO matches (id, created_at, updated_at, record_id, user_id, deck_id, deck_code_id, bo3_flg, qualifying_round_flg, final_tournament_flg,
		                      default_victory_flg, default_defeat_flg, victory_flg, draw_flg, opponents_deck_info, memo, position) VALUES
			('mat-dl1a', now(), now(), 'rec-dl1', ?, 'deck-dl1', 'dc-dl1', false, true,  false, false, false, true,  false, 'ドラパルトex', '後攻でも勝てた', 1),
			('mat-dl1b', now(), now(), 'rec-dl1', ?, 'deck-dl1', 'dc-dl1', false, false, true,  false, false, false, false, 'サーナイトex', '', 2),
			('mat-dl1c', now(), now(), 'rec-dl1', ?, 'deck-dl1', 'dc-dl1', false, false, false, true,  false, true,  false, '', '', 3)`,
		uid, uid, uid,
	).Error)
	require.NoError(t, db.Exec(`INSERT INTO match_pokemon_sprites (match_id, position, pokemon_sprite_id) VALUES ('mat-dl1a', 1, 'dl-it-0887')`).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO games (id, created_at, updated_at, match_id, user_id, go_first, winning_flg, your_prize_cards, opponents_prize_cards, memo)
		 VALUES ('game-dl1a', now(), now(), 'mat-dl1a', ?, true, true, 6, 3, '')`, uid,
	).Error)

	var environmentId string
	require.NoError(t, db.Raw(`SELECT id FROM environments WHERE from_date <= ? ORDER BY from_date DESC LIMIT 1`, eventDate).Scan(&environmentId).Error)
	require.NotEmpty(t, environmentId)

	// カードリストの取得先(deckcard-api)の代わり。DB には触れないが、ツールの処理を最後まで通すために要る
	deckCardServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"card_ene": [{"card_name": "基本炎エネルギー", "card_count": 60}]}`))
	}))
	defer deckCardServer.Close()

	// 本番(cmd/core-apiserver/main.go)と同じ組み立て
	u := usecase.NewMcp(
		NewMcpRecord(db),
		NewMcpDeck(db),
		NewMcpMatch(db),
		NewMatch(db),
		NewPokemonSpriteName(db),
		NewUserStat(db),
		NewDeckUsageStat(db),
		NewOpponentDeckUsageStat(db),
		NewUserStatHistory(db),
		NewEnvironment(db),
		NewOfficialEventEnvironment(db),
		NewChampionshipSeries(db),
		NewUserGym(db),
		NewOfficialEvent(db),
		usecase.NewDesignation(NewDesignation(db), NewDesignationStats(db), NewChampionshipSeries(db), NewUserPlayer(db)),
		NewUser(db),
		NewUserPlayer(db),
		NewDeckCard(deckCardServer.URL),
	)

	t.Run("期限の無いctxのクエリは記録される(見張りが効いていることの確認)", func(t *testing.T) {
		probe.reset()

		_, err := NewUser(db).FindById(context.Background(), uid)
		require.NoError(t, err)

		total, missing := probe.result()
		require.Equal(t, 1, total)
		require.Len(t, missing, 1)
	})

	one := func(_ any, err error) error { return err }

	tools := []struct {
		name string
		// minQueries は、このデータで少なくとも流れるはずのクエリの数。データの入れ方を誤って
		// 後ろのクエリまで進まなくなった(見張れていない)ことに気付くために置く
		minQueries int
		call       func(ctx context.Context) error
	}{
		{"list_records", 3, func(ctx context.Context) error {
			_, _, err := u.ListRecords(ctx, uid, &entity.McpRecordFilter{Limit: 20})
			return err
		}},
		{"get_record", 3, func(ctx context.Context) error { return one(u.GetRecord(ctx, uid, "rec-dl1")) }},
		{"list_matches", 2, func(ctx context.Context) error {
			_, _, err := u.ListMatches(ctx, uid, &entity.McpMatchFilter{Limit: 30})
			return err
		}},
		{"list_decks", 2, func(ctx context.Context) error {
			_, _, err := u.ListDecks(ctx, uid, &entity.McpDeckFilter{Limit: 20})
			return err
		}},
		{"get_deck", 3, func(ctx context.Context) error { return one(u.GetDeck(ctx, uid, "deck-dl1")) }},
		{"get_deck_cards", 1, func(ctx context.Context) error { return one(u.GetDeckCards(ctx, uid, "aaaaaa-bbbbbb-cccccc")) }},
		{"get_overall_stats(全期間)", 2, func(ctx context.Context) error {
			return one(u.GetOverallStats(ctx, uid, &entity.McpStatFilter{}))
		}},
		{"get_overall_stats(シーズン)", 3, func(ctx context.Context) error {
			return one(u.GetOverallStats(ctx, uid, &entity.McpStatFilter{Season: season}))
		}},
		{"get_overall_stats(環境)", 4, func(ctx context.Context) error {
			return one(u.GetOverallStats(ctx, uid, &entity.McpStatFilter{EnvironmentId: environmentId, ExcludeDefaultMatches: true}))
		}},
		{"get_deck_stats", 4, func(ctx context.Context) error {
			return one(u.GetDeckStats(ctx, uid, &entity.McpStatFilter{}, ""))
		}},
		{"get_deck_stats(不戦を除く)", 4, func(ctx context.Context) error {
			return one(u.GetDeckStats(ctx, uid, &entity.McpStatFilter{ExcludeDefaultMatches: true}, ""))
		}},
		{"get_overall_stats(イベントで絞る)", 2, func(ctx context.Context) error {
			return one(u.GetOverallStats(ctx, uid, &entity.McpStatFilter{EventType: entity.McpEventTypeOfficial, EventCategory: "ジムイベント"}))
		}},
		{"get_deck_stats(イベントで絞る)", 2, func(ctx context.Context) error {
			return one(u.GetDeckStats(ctx, uid, &entity.McpStatFilter{EventType: entity.McpEventTypeUnofficial}, ""))
		}},
		{"get_stats_trend(月ごと)", 1, func(ctx context.Context) error {
			return one(u.GetStatsTrend(ctx, uid, &entity.McpStatsTrendFilter{
				Unit: entity.McpStatsTrendUnitMonth,
				From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local),
				To:   time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local),
			}))
		}},
		{"get_stats_trend(週ごと・デッキとイベントで絞る)", 1, func(ctx context.Context) error {
			return one(u.GetStatsTrend(ctx, uid, &entity.McpStatsTrendFilter{
				Unit:          entity.McpStatsTrendUnitWeek,
				From:          time.Date(2026, 11, 30, 0, 0, 0, 0, time.Local),
				To:            time.Date(2026, 12, 28, 0, 0, 0, 0, time.Local),
				DeckId:        "deck-dl1",
				EventCategory: "シティリーグ",
			}))
		}},
		{"list_matches(メモの語と種別で絞る)", 1, func(ctx context.Context) error {
			_, _, err := u.ListMatches(ctx, uid, &entity.McpMatchFilter{Limit: 30, MemoQuery: "事故", EventCategory: "シティリーグ"})
			return err
		}},
		{"list_records(種別で絞る)", 1, func(ctx context.Context) error {
			_, _, err := u.ListRecords(ctx, uid, &entity.McpRecordFilter{Limit: 20, EventCategory: "シティリーグ"})
			return err
		}},
		{"get_opponent_deck_stats", 3, func(ctx context.Context) error {
			return one(u.GetOpponentDeckStats(ctx, uid, &entity.McpStatFilter{}, "", 20))
		}},
		{"get_opponent_deck_stats(デッキ指定)", 4, func(ctx context.Context) error {
			return one(u.GetOpponentDeckStats(ctx, uid, &entity.McpStatFilter{}, "deck-dl1", 20))
		}},
		{"list_environments", 4, func(ctx context.Context) error { return one(u.ListPeriods(ctx)) }},
		{"list_my_gym_events", 2, func(ctx context.Context) error {
			return one(u.ListMyGymEvents(ctx, uid, time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local), time.Date(2026, 12, 31, 0, 0, 0, 0, time.Local)))
		}},
		{"get_designation", 10, func(ctx context.Context) error { return one(u.GetDesignation(ctx, uid, season)) }},
		{"get_designation(成績はあるが記録が無い)", 10, func(ctx context.Context) error {
			return one(u.GetDesignation(ctx, uidNoRecord, season))
		}},
		{"get_profile", 2, func(ctx context.Context) error { return one(u.GetProfile(ctx, uid)) }},
		// 集計は要求の ctx から切り離して流すが、専用の期限(McpDesignationDistributionAggregateTimeout)を持つ
		{"get_designation_distribution", 8, func(ctx context.Context) error {
			return one(u.GetDesignationDistribution(ctx, season))
		}},
	}

	for _, tt := range tools {
		t.Run(tt.name, func(t *testing.T) {
			probe.reset()

			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()

			require.NoError(t, tt.call(ctx))

			total, missing := probe.result()
			require.GreaterOrEqual(t, total, tt.minQueries, "流れたクエリが想定より少ない(データが後ろのクエリまで届いていない)")
			require.Empty(t, missing, "期限の無い ctx で流れたクエリがある")
		})
	}
}

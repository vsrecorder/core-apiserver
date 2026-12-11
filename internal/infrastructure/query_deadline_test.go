package infrastructure

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

func TestDbWithDeadline(t *testing.T) {
	t.Run("期限のあるctxはクエリに渡す", func(t *testing.T) {
		db, _ := setupSqlmockDB(t)

		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		got := dbWithDeadline(ctx, db)

		require.Equal(t, ctx, got.Statement.Context)
	})

	t.Run("期限の無いctxは渡さない", func(t *testing.T) {
		db, _ := setupSqlmockDB(t)

		// 取り消しはできるが期限は無い(画面の API の要求と同じ形)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		got := dbWithDeadline(ctx, db)

		require.Same(t, db, got)
	})
}

// MCP のツールが画面の API と共有している読み取りは、期限の付いた ctx で呼ばれたら期限でクエリを止める。
// ここでは期限が過ぎた ctx で呼び、クエリを送らずに期限切れが返ることで確かめる
// (ctx を見ない読み取りは、そのままクエリを送って sqlmock の想定外のクエリのエラーになる)。
// MCP から呼ぶ読み取りを足したら、ここにも足す。
func TestMcpSharedQueriesStopAtDeadline(t *testing.T) {
	from := time.Date(2026, 9, 1, 0, 0, 0, 0, time.Local)
	to := time.Date(2027, 8, 31, 0, 0, 0, 0, time.Local)
	period := repository.StatPeriod{From: from, To: to}

	const uid, playerId = "zor5SLfEfwfZ90yRVXzlxBEFARy2", "1234567890"

	one := func(_ any, err error) error { return err }

	tests := []struct {
		name string
		call func(ctx context.Context, db *gorm.DB) error
	}{
		// シーズン・環境(成績の期間、list_environments、称号)
		{"ChampionshipSeries.Find", func(ctx context.Context, db *gorm.DB) error { return one(NewChampionshipSeries(db).Find(ctx)) }},
		{"ChampionshipSeries.FindById", func(ctx context.Context, db *gorm.DB) error {
			return one(NewChampionshipSeries(db).FindById(ctx, "series_2027"))
		}},
		{"ChampionshipSeries.FindByDate", func(ctx context.Context, db *gorm.DB) error {
			return one(NewChampionshipSeries(db).FindByDate(ctx, from))
		}},
		{"Environment.Find", func(ctx context.Context, db *gorm.DB) error { return one(NewEnvironment(db).Find(ctx)) }},
		{"Environment.FindById", func(ctx context.Context, db *gorm.DB) error { return one(NewEnvironment(db).FindById(ctx, "m6")) }},
		{"Environment.FindByDate", func(ctx context.Context, db *gorm.DB) error { return one(NewEnvironment(db).FindByDate(ctx, from)) }},
		{"Environment.FindByTerm", func(ctx context.Context, db *gorm.DB) error {
			return one(NewEnvironment(db).FindByTerm(ctx, from, to))
		}},
		{"OfficialEventEnvironment.FindEnvironmentIdByOfficialEventId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewOfficialEventEnvironment(db).FindEnvironmentIdByOfficialEventId(ctx, 912345))
		}},
		{"OfficialEventEnvironment.FindAll", func(ctx context.Context, db *gorm.DB) error {
			return one(NewOfficialEventEnvironment(db).FindAll(ctx))
		}},

		// 成績(get_overall_stats・get_deck_stats・get_opponent_deck_stats・get_deck)
		{"UserStat.FindUserStat", func(ctx context.Context, db *gorm.DB) error {
			return one(NewUserStat(db).FindUserStat(ctx, uid, period, 0, false))
		}},
		{"DeckUsageStat.FindDeckUsageStat", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDeckUsageStat(db).FindDeckUsageStat(ctx, uid, period, 0, false))
		}},
		{"DeckUsageStat.FindDeckUsageStatBySprites", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDeckUsageStat(db).FindDeckUsageStatBySprites(ctx, uid, period, 0, false))
		}},
		{"DeckUsageStat.FindDeckCodeUsageStat", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDeckUsageStat(db).FindDeckCodeUsageStat(ctx, uid, "01KDECK", false))
		}},
		{"OpponentDeckUsageStat.FindOpponentDeckUsageStat", func(ctx context.Context, db *gorm.DB) error {
			return one(NewOpponentDeckUsageStat(db).FindOpponentDeckUsageStat(ctx, uid, period, "", 0, false))
		}},

		// 記録・対戦に添える情報(list_records・get_record・list_matches)
		{"Match.FindSummariesByRecordIds", func(ctx context.Context, db *gorm.DB) error {
			return one(NewMatch(db).FindSummariesByRecordIds(ctx, uid, []string{"01KRECORD"}))
		}},
		{"PokemonSpriteName.FindNamesByIds", func(ctx context.Context, db *gorm.DB) error {
			return one(NewPokemonSpriteName(db).FindNamesByIds(ctx, []string{"0025"}))
		}},

		// Myジム(list_my_gym_events)
		{"UserGym.FindByUserId", func(ctx context.Context, db *gorm.DB) error { return one(NewUserGym(db).FindByUserId(ctx, uid)) }},
		{"OfficialEvent.FindByShopIds", func(ctx context.Context, db *gorm.DB) error {
			return one(NewOfficialEvent(db).FindByShopIds(ctx, []uint{101}, from, to))
		}},

		// 利用者(get_profile、称号)
		{"User.FindById", func(ctx context.Context, db *gorm.DB) error { return one(NewUser(db).FindById(ctx, uid)) }},
		{"UserPlayer.FindByUserId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewUserPlayer(db).FindByUserId(ctx, uid))
		}},

		// 称号(get_designation・get_designation_distribution)
		{"Designation.FindAll", func(ctx context.Context, db *gorm.DB) error { return one(NewDesignation(db).FindAll(ctx)) }},
		{"DesignationStats.CountRecordsByUserId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).CountRecordsByUserId(ctx, uid, from, to))
		}},
		{"DesignationStats.CountRecordsAsOfByUserId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).CountRecordsAsOfByUserId(ctx, uid, from, to))
		}},
		{"DesignationStats.CountCityLeagueRecordsByUserId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).CountCityLeagueRecordsByUserId(ctx, uid, from, to))
		}},
		{"DesignationStats.CountLeagueRecordsByUserId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).CountLeagueRecordsByUserId(ctx, uid, from, to))
		}},
		{"DesignationStats.CountRecordsGroupByUserId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).CountRecordsGroupByUserId(ctx, from, to))
		}},
		{"DesignationStats.CountCityLeagueRecordsGroupByUserId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).CountCityLeagueRecordsGroupByUserId(ctx, from, to))
		}},
		{"DesignationStats.ExistsCityLeagueResultByPlayerId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).ExistsCityLeagueResultByPlayerId(ctx, uid, playerId, from, to))
		}},
		{"DesignationStats.ExistsCityLeagueResultAsOfByPlayerId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).ExistsCityLeagueResultAsOfByPlayerId(ctx, uid, playerId, from, to))
		}},
		{"DesignationStats.ExistsCityLeagueResultGroupByUserId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).ExistsCityLeagueResultGroupByUserId(ctx, from, to))
		}},
		{"DesignationStats.ExistsCityLeagueFinalTournamentResultByPlayerId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).ExistsCityLeagueFinalTournamentResultByPlayerId(ctx, uid, playerId, 16, from, to))
		}},
		{"DesignationStats.ExistsCityLeagueFinalTournamentResultAsOfByPlayerId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).ExistsCityLeagueFinalTournamentResultAsOfByPlayerId(ctx, uid, playerId, 16, from, to))
		}},
		{"DesignationStats.ExistsCityLeagueFinalTournamentResultGroupByUserId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).ExistsCityLeagueFinalTournamentResultGroupByUserId(ctx, 16, from, to))
		}},
		{"DesignationStats.ExistsCityLeagueResultWithoutMatchingRecordByPlayerId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).ExistsCityLeagueResultWithoutMatchingRecordByPlayerId(ctx, uid, playerId, from, to))
		}},
		{"DesignationStats.ExistsCityLeagueFinalTournamentResultWithoutMatchingRecordByPlayerId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).ExistsCityLeagueFinalTournamentResultWithoutMatchingRecordByPlayerId(ctx, uid, playerId, 16, from, to))
		}},
		{"DesignationStats.CountLeagueRecordsGroupByUserId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).CountLeagueRecordsGroupByUserId(ctx, from, to))
		}},
		{"DesignationStats.ExistsCityLeagueRecordWithoutPlacementByPlayerId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).ExistsCityLeagueRecordWithoutPlacementByPlayerId(ctx, uid, playerId, from, to))
		}},
		{"DesignationStats.ExistsCityLeagueRecordWithoutPlacementAsOfByPlayerId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).ExistsCityLeagueRecordWithoutPlacementAsOfByPlayerId(ctx, uid, playerId, from, to))
		}},
		{"DesignationStats.CountCityLeaguePlacementRecordsByPlayerId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).CountCityLeaguePlacementRecordsByPlayerId(ctx, uid, playerId, from, to))
		}},
		{"DesignationStats.CountCityLeagueRecordsWithinRankByPlayerId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).CountCityLeagueRecordsWithinRankByPlayerId(ctx, uid, playerId, 16, from, to))
		}},
		{"DesignationStats.ExistsCityLeagueRecordWithoutPlacementGroupByUserId", func(ctx context.Context, db *gorm.DB) error {
			return one(NewDesignationStats(db).ExistsCityLeagueRecordWithoutPlacementGroupByUserId(ctx, from, to))
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock := setupSqlmockDB(t)

			ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			defer cancel()

			err := tt.call(ctx, db)

			require.ErrorIs(t, err, context.DeadlineExceeded)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

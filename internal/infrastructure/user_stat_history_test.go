package infrastructure

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

func TestUserStatHistoryInfrastructure(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	fromDate := time.Date(2026, 5, 1, 0, 0, 0, 0, time.Local)
	toDate := time.Date(2026, 8, 1, 0, 0, 0, 0, time.Local)

	monthlyColumns := []string{"year_month", "total_matches", "wins"}

	t.Run("正常系_月ごとの対戦数と勝率を組み立てて返す", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStatHistory(db)

		mock.ExpectQuery(`SELECT TO_CHAR\(DATE_TRUNC\('month', records\.event_date\), 'YYYY-MM'\) AS year_month`).
			WithArgs(uid, fromDate, toDate).
			WillReturnRows(sqlmock.NewRows(monthlyColumns).
				AddRow("2026-05", 4, 3).
				AddRow("2026-06", 5, 0),
			)

		ret, err := r.FindUserStatHistory(context.Background(), uid, fromDate, toDate, "", 0, false)

		require.NoError(t, err)
		require.Len(t, ret, 2)

		require.Equal(t, "2026-05", ret[0].YearMonth)
		require.Equal(t, 4, ret[0].TotalMatches)
		require.Equal(t, 3, ret[0].Wins)
		require.Equal(t, 1, ret[0].Losses)
		require.InDelta(t, 0.75, ret[0].WinRate, 1e-9)

		require.Equal(t, "2026-06", ret[1].YearMonth)
		require.Zero(t, ret[1].WinRate)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("正常系_deck_id指定時は絞り込み条件に加える", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStatHistory(db)

		deckId := "01HD7Y3K8D6FDHMHTZ2GT41TN2"

		mock.ExpectQuery(`SELECT TO_CHAR.*records\.deck_id = \$4.*GROUP BY`).
			WithArgs(uid, fromDate, toDate, deckId).
			WillReturnRows(sqlmock.NewRows(monthlyColumns))

		ret, err := r.FindUserStatHistory(context.Background(), uid, fromDate, toDate, deckId, 0, false)

		require.NoError(t, err)
		require.Empty(t, ret)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("正常系_不戦勝と不戦敗を除外するとクエリに条件が付く", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStatHistory(db)

		mock.ExpectQuery(`SELECT TO_CHAR\(DATE_TRUNC\('month', records\.event_date\), 'YYYY-MM'\) AS year_month.*matches\.default_victory_flg = false AND matches\.default_defeat_flg = false`).
			WithArgs(uid, fromDate, toDate).
			WillReturnRows(sqlmock.NewRows(monthlyColumns).AddRow("2026-05", 3, 2))

		ret, err := r.FindUserStatHistory(context.Background(), uid, fromDate, toDate, "", 0, true)

		require.NoError(t, err)
		require.Len(t, ret, 1)
		require.Equal(t, 3, ret[0].TotalMatches)
		require.Equal(t, 2, ret[0].Wins)
		require.Equal(t, 1, ret[0].Losses)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("異常系_集計クエリのエラーをそのまま返す", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStatHistory(db)

		mock.ExpectQuery(`SELECT TO_CHAR`).WillReturnError(sql.ErrConnDone)

		ret, err := r.FindUserStatHistory(context.Background(), uid, fromDate, toDate, "", 0, false)

		require.Error(t, err)
		require.Nil(t, ret)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestUserStatHistoryInfrastructure_FindUserStatTrend(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.Local)
	to := time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local)
	period := repository.StatPeriod{From: from, To: to, BaseFrom: from, BaseTo: to}

	trendColumns := []string{"bucket_start", "total_matches", "wins", "draws"}

	// 本人の対戦・削除済みを除く・集計から外した記録を除く・対戦した日の無い記録を除く、はどの呼び出しでも
	// 変わらない(対戦した日が無いと区切りが NULL になり、区切りの初日を読むところで失敗する)。
	const ownerPattern = `JOIN records ON records\.id = matches\.record_id AND records\.deleted_at IS NULL AND records\.ignore_stats_flg = false ` +
		`WHERE \(matches\.user_id = \$1 AND matches\.deleted_at IS NULL AND matches\.ignore_stats_flg = false AND records\.event_date IS NOT NULL\)`

	t.Run("正常系_月ごとに数え区切りの初日を日本時間の0時で返す", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStatHistory(db)

		mock.ExpectQuery(`^SELECT TO_CHAR\(DATE_TRUNC\('month', records\.event_date\), 'YYYY-MM-DD'\) AS bucket_start, .* FROM "matches" `+
			ownerPattern+` AND \(records\.event_date >= \$2 AND records\.event_date < \$3\) `+
			`GROUP BY DATE_TRUNC\('month', records\.event_date\) ORDER BY DATE_TRUNC\('month', records\.event_date\) ASC$`).
			WithArgs(uid, from, to).
			WillReturnRows(sqlmock.NewRows(trendColumns).
				AddRow("2026-10-01", 5, 3, 1).
				AddRow("2026-12-01", 2, 0, 2),
			)

		got, err := r.FindUserStatTrend(context.Background(), uid, entity.McpStatsTrendUnitMonth, period, "", false)

		require.NoError(t, err)
		require.Len(t, got, 2)

		// 対戦の無い月(11月)の行はここでは作らない(埋めるのは usecase)。
		require.True(t, got[0].Start.Equal(time.Date(2026, 10, 1, 0, 0, 0, 0, time.Local)))
		require.Equal(t, time.Local, got[0].Start.Location())
		require.Equal(t, 5, got[0].TotalMatches)
		require.Equal(t, 3, got[0].Wins)
		// 引き分けは負けに数えず、勝率の分母にも入れない(3勝1敗1分 → 0.75)
		require.Equal(t, 1, got[0].Losses)
		require.InDelta(t, 0.75, got[0].WinRate, 1e-9)

		// 引き分けだけの月は、勝率を 0 にする(0 で割らない)
		require.True(t, got[1].Start.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)))
		require.Zero(t, got[1].Losses)
		require.Zero(t, got[1].WinRate)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("正常系_週ごとはweekで区切る", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStatHistory(db)

		mock.ExpectQuery(`^SELECT TO_CHAR\(DATE_TRUNC\('week', records\.event_date\), 'YYYY-MM-DD'\) AS bucket_start, .*`+
			`GROUP BY DATE_TRUNC\('week', records\.event_date\) ORDER BY DATE_TRUNC\('week', records\.event_date\) ASC$`).
			WithArgs(uid, from, to).
			WillReturnRows(sqlmock.NewRows(trendColumns).AddRow("2026-12-07", 1, 1, 0))

		got, err := r.FindUserStatTrend(context.Background(), uid, entity.McpStatsTrendUnitWeek, period, "", false)

		require.NoError(t, err)
		require.Len(t, got, 1)
		require.True(t, got[0].Start.Equal(time.Date(2026, 12, 7, 0, 0, 0, 0, time.Local)))
		require.NoError(t, mock.ExpectationsWereMet())
	})

	// 区切りの単位は SQL に文字列で入るので、決めた2つ以外は入れない。
	t.Run("正常系_知らない区切りは月として扱いSQLには入れない", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStatHistory(db)

		mock.ExpectQuery(`^SELECT TO_CHAR\(DATE_TRUNC\('month', records\.event_date\)`).
			WithArgs(uid, from, to).
			WillReturnRows(sqlmock.NewRows(trendColumns))

		got, err := r.FindUserStatTrend(context.Background(), uid, "day'); DROP TABLE matches; --", period, "", false)

		require.NoError(t, err)
		// 対戦が無ければ空のスライス(nil ではない)
		require.NotNil(t, got)
		require.Empty(t, got)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("正常系_イベントとデッキと不戦勝敗の絞り込みが本人の条件に足す形で付く", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStatHistory(db)

		filtered := period
		filtered.Event = repository.StatEventFilter{Type: entity.McpEventTypeOfficial, OfficialEventCategory: "シティリーグ"}

		mock.ExpectQuery(ownerPattern+` AND records\.official_event_id != 0 `+
			`AND \(EXISTS \(SELECT 1 FROM official_events stat_oe WHERE stat_oe\.id = records\.official_event_id AND stat_oe\.type_id = \$2\)\) `+
			`AND \(records\.event_date >= \$3 AND records\.event_date < \$4\) `+
			// 使用デッキは記録の側で絞る
			`AND records\.deck_id = \$5 `+
			`AND \(matches\.default_victory_flg = false AND matches\.default_defeat_flg = false\) GROUP BY`).
			WithArgs(uid, int64(2), from, to, "deck-1").
			WillReturnRows(sqlmock.NewRows(trendColumns))

		got, err := r.FindUserStatTrend(context.Background(), uid, entity.McpStatsTrendUnitMonth, filtered, "deck-1", true)

		require.NoError(t, err)
		require.Empty(t, got)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("異常系_集計クエリのエラーをそのまま返す", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStatHistory(db)

		mock.ExpectQuery(`SELECT TO_CHAR`).WillReturnError(sql.ErrConnDone)

		got, err := r.FindUserStatTrend(context.Background(), uid, entity.McpStatsTrendUnitMonth, period, "", false)

		require.ErrorIs(t, err, sql.ErrConnDone)
		require.Nil(t, got)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	// 日付として読めない値が返ってきたら、ずれた区切りを作らずにエラーにする。
	t.Run("異常系_区切りの初日が日付として読めなければエラーを返す", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStatHistory(db)

		mock.ExpectQuery(`SELECT TO_CHAR`).WillReturnRows(sqlmock.NewRows(trendColumns).AddRow("2026-13", 1, 1, 0))

		got, err := r.FindUserStatTrend(context.Background(), uid, entity.McpStatsTrendUnitMonth, period, "", false)

		require.Error(t, err)
		require.Nil(t, got)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestUserStatHistoryInfrastructure_FindUserStatMatchResults(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	fromDate := time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local)
	toDate := time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local)

	columns := []string{"event_date", "victory_flg", "draw_flg"}

	t.Run("正常系_対戦した順に1件ずつ返す", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStatHistory(db)

		// 集計から外した記録・対戦を含めず、対戦した順(開催日 → 記録を作った順 → 記録の中の順)に並べる
		mock.ExpectQuery(`SELECT TO_CHAR\(records\.event_date, 'YYYY-MM-DD'\) AS event_date.*records\.ignore_stats_flg = false.*matches\.ignore_stats_flg = false.*ORDER BY records\.event_date ASC, records\.created_at ASC, records\.id ASC, matches\.position ASC, matches\.created_at ASC, matches\.id ASC`).
			WithArgs(uid, fromDate, toDate).
			WillReturnRows(sqlmock.NewRows(columns).
				AddRow("2026-07-19", true, false).
				AddRow("2026-07-19", false, true).
				AddRow("2026-07-20", false, false),
			)

		ret, err := r.FindUserStatMatchResults(context.Background(), uid, fromDate, toDate, false)

		require.NoError(t, err)
		require.Equal(t, []*entity.UserStatMatchResult{
			{EventDate: "2026-07-19", Victory: true},
			{EventDate: "2026-07-19", Draw: true},
			{EventDate: "2026-07-20"},
		}, ret)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("正常系_不戦勝と不戦敗を除外するとクエリに条件が付く", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStatHistory(db)

		mock.ExpectQuery(`SELECT TO_CHAR\(records\.event_date, 'YYYY-MM-DD'\) AS event_date.*matches\.default_victory_flg = false AND matches\.default_defeat_flg = false`).
			WithArgs(uid, fromDate, toDate).
			WillReturnRows(sqlmock.NewRows(columns))

		ret, err := r.FindUserStatMatchResults(context.Background(), uid, fromDate, toDate, true)

		require.NoError(t, err)
		require.Empty(t, ret)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("異常系_クエリのエラーをそのまま返す", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStatHistory(db)

		mock.ExpectQuery(`SELECT TO_CHAR\(records\.event_date, 'YYYY-MM-DD'\) AS event_date`).
			WillReturnError(sql.ErrConnDone)

		_, err := r.FindUserStatMatchResults(context.Background(), uid, fromDate, toDate, false)

		require.Error(t, err)
	})
}

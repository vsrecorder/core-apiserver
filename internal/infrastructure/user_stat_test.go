package infrastructure

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

func TestUserStatInfrastructure(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	fromDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)
	toDate := time.Date(2026, 8, 1, 0, 0, 0, 0, time.Local)

	// FindUserStatは対戦成績と、記録数・公式/Tonamel/自由形式イベント数(1本の条件付き集計)の
	// 計2クエリを発行する。records は4種の集計をまとめて1回だけ走査する。
	expectStatQueries := func(mock sqlmock.Sqlmock, totalMatches, wins int, records, official, tonamel, unofficial int) {
		mock.ExpectQuery(`SELECT COUNT\(\*\) AS total_matches, SUM\(CASE WHEN matches\.victory_flg = true THEN 1 ELSE 0 END\) AS wins, SUM\(CASE WHEN matches\.draw_flg = true THEN 1 ELSE 0 END\) AS draws FROM "matches"`).
			WithArgs(uid, fromDate, toDate).
			WillReturnRows(sqlmock.NewRows([]string{"total_matches", "wins"}).AddRow(totalMatches, wins))

		mock.ExpectQuery(`SELECT COUNT\(\*\) AS record_count, COUNT\(DISTINCT CASE WHEN official_event_id != 0 THEN official_event_id END\) AS official_event_count, COUNT\(DISTINCT CASE WHEN tonamel_event_id != '' THEN tonamel_event_id END\) AS tonamel_event_count, COUNT\(DISTINCT CASE WHEN unofficial_event_id != '' THEN unofficial_event_id END\) AS unofficial_event_count FROM "records"`).
			WithArgs(uid, fromDate, toDate).
			WillReturnRows(sqlmock.NewRows(
				[]string{"record_count", "official_event_count", "tonamel_event_count", "unofficial_event_count"},
			).AddRow(records, official, tonamel, unofficial))
	}

	t.Run("正常系_各集計値と勝率を組み立てて返す", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStat(db)

		expectStatQueries(mock, 10, 6, 5, 2, 1, 1)

		ret, err := r.FindUserStat(context.Background(), uid, repository.StatPeriod{From: fromDate, To: toDate, BaseFrom: fromDate, BaseTo: toDate}, 0, false)

		require.NoError(t, err)
		require.Equal(t, uid, ret.UserId)
		require.Equal(t, 5, ret.TotalRecords)
		require.Equal(t, 2, ret.OfficialEventCount)
		require.Equal(t, 1, ret.TonamelEventCount)
		require.Equal(t, 1, ret.UnofficialEventCount)
		require.Equal(t, 10, ret.TotalMatches)
		require.Equal(t, 6, ret.Wins)
		require.Equal(t, 4, ret.Losses)
		require.InDelta(t, 0.6, ret.WinRate, 1e-9)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("正常系_対戦が0件なら勝率は0になる", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStat(db)

		expectStatQueries(mock, 0, 0, 0, 0, 0, 0)

		ret, err := r.FindUserStat(context.Background(), uid, repository.StatPeriod{From: fromDate, To: toDate, BaseFrom: fromDate, BaseTo: toDate}, 0, false)

		require.NoError(t, err)
		require.Equal(t, 0, ret.TotalMatches)
		require.Zero(t, ret.WinRate)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	// 不戦勝/不戦敗は対戦が行われていないため、指定されたときだけ対戦の集計から外す。
	// 記録数・イベント数は「記録した回数」なので、指定されても条件は変わらない。
	t.Run("正常系_不戦勝と不戦敗を除外すると対戦の集計にだけ条件が付く", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStat(db)

		mock.ExpectQuery(`SELECT COUNT\(\*\) AS total_matches.*FROM "matches".*matches\.default_victory_flg = false AND matches\.default_defeat_flg = false`).
			WithArgs(uid, fromDate, toDate).
			WillReturnRows(sqlmock.NewRows([]string{"total_matches", "wins"}).AddRow(8, 5))

		// records 側には除外条件が付かない(付いていれば正規表現が一致せず失敗する)
		mock.ExpectQuery(`SELECT COUNT\(\*\) AS record_count.*FROM "records" WHERE \(user_id = \$1 AND deleted_at IS NULL AND ignore_stats_flg = false\) AND \(records\.event_date >= \$2 AND records\.event_date < \$3\)$`).
			WithArgs(uid, fromDate, toDate).
			WillReturnRows(sqlmock.NewRows(
				[]string{"record_count", "official_event_count", "tonamel_event_count", "unofficial_event_count"},
			).AddRow(5, 2, 1, 1))

		ret, err := r.FindUserStat(context.Background(), uid, repository.StatPeriod{From: fromDate, To: toDate, BaseFrom: fromDate, BaseTo: toDate}, 0, true)

		require.NoError(t, err)
		require.Equal(t, 8, ret.TotalMatches)
		require.Equal(t, 5, ret.Wins)
		require.Equal(t, 3, ret.Losses)
		require.Equal(t, 5, ret.TotalRecords)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("異常系_集計クエリのエラーをそのまま返す", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStat(db)

		mock.ExpectQuery(`SELECT COUNT\(\*\) AS total_matches`).WillReturnError(sql.ErrConnDone)

		ret, err := r.FindUserStat(context.Background(), uid, repository.StatPeriod{From: fromDate, To: toDate, BaseFrom: fromDate, BaseTo: toDate}, 0, false)

		require.Error(t, err)
		require.Nil(t, ret)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestUserStatInfrastructure_FindOfficialEventTypeCounts(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	fromDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)
	toDate := time.Date(2026, 8, 1, 0, 0, 0, 0, time.Local)
	period := repository.StatPeriod{From: fromDate, To: toDate, BaseFrom: fromDate, BaseTo: toDate}

	// 参加した公式イベントの ID を副問い合わせで重複なく取り出し、official_events に当てて数える。
	// 記録側の条件(本人・削除済み除外・集計除外・公式イベントあり・期間)は副問い合わせの中に付く。
	const query = `SELECT COALESCE\(official_events\.type_id, 0\) AS type_id, official_events\.title, COUNT\(\*\) AS count FROM "official_events" ` +
		`WHERE official_events\.id IN \(SELECT DISTINCT records\.official_event_id FROM "records" ` +
		`WHERE \(records\.user_id = \$1 AND records\.deleted_at IS NULL AND records\.ignore_stats_flg = false AND records\.official_event_id != 0\)%s ` +
		`AND \(records\.event_date >= \$%d AND records\.event_date < \$%d\)\) ` +
		`GROUP BY official_events\.type_id, official_events\.title ORDER BY count DESC, type_id, official_events\.title$`

	t.Run("正常系_種別とタイトルの組ごとの件数を返す", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStat(db)

		mock.ExpectQuery(fmt.Sprintf(query, "", 2, 3)).
			WithArgs(uid, fromDate, toDate).
			WillReturnRows(sqlmock.NewRows([]string{"type_id", "title", "count"}).
				AddRow(4, "ジムバトル", 3).
				AddRow(2, "シティリーグ シーズン1", 1))

		ret, err := r.FindOfficialEventTypeCounts(context.Background(), uid, period, 0)

		require.NoError(t, err)
		require.Len(t, ret, 2)
		require.Equal(t, uint(4), ret[0].TypeId)
		require.Equal(t, "ジムバトル", ret[0].Title)
		require.Equal(t, 3, ret[0].Count)
		require.Equal(t, uint(2), ret[1].TypeId)
		require.Equal(t, 1, ret[1].Count)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("正常系_レギュレーションの絞り込みも副問い合わせの中に付く", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStat(db)

		mock.ExpectQuery(fmt.Sprintf(query, ` AND records\.regulation_id = \$2`, 3, 4)).
			WithArgs(uid, uint(1), fromDate, toDate).
			WillReturnRows(sqlmock.NewRows([]string{"type_id", "title", "count"}))

		ret, err := r.FindOfficialEventTypeCounts(context.Background(), uid, period, 1)

		require.NoError(t, err)
		// 0件は nil ではなく空で返す
		require.NotNil(t, ret)
		require.Empty(t, ret)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("異常系_集計クエリのエラーをそのまま返す", func(t *testing.T) {
		db, mock := setupSqlmockDB(t)
		r := NewUserStat(db)

		mock.ExpectQuery(`FROM "official_events"`).WillReturnError(sql.ErrConnDone)

		ret, err := r.FindOfficialEventTypeCounts(context.Background(), uid, period, 0)

		require.Error(t, err)
		require.Nil(t, ret)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

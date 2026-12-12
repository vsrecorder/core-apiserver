package infrastructure

import (
	"context"
	"database/sql/driver"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// デッキ・デッキコードで絞る一覧は、必ず user_id も条件に含めること。
// deck_id / deck_code_id は公開情報から誰でも知り得るため、それだけで絞ると他人の記録が返る。

func newRecordRowsForDeckTests(datetime time.Time, uid string, deckId string, deckCodeId string) *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"id",
		"created_at",
		"updated_at",
		"deleted_at",
		"official_event_id",
		"tonamel_event_id",
		"friend_id",
		"user_id",
		"deck_id",
		"deck_code_id",
		"private_flg",
		"tcg_meister_url",
		"memo",
	}).AddRow(
		"01HD7Y3K8D6FDHMHTZ2GT41TN2",
		datetime,
		datetime,
		gorm.DeletedAt{},
		236790,
		"",
		"",
		uid,
		deckId,
		deckCodeId,
		false,
		"",
		"",
	)
}

// FindByUserIdWithFilter は、どの絞り込みでも必ず user_id を条件に含めること。
// deck_id は公開情報から誰でも知り得るため、それだけで絞ると他人の記録が返る。
// 絞り込みの意味(キーワードの探し先・ひらがなとカタカナ・期間の両端)は実DBの
// TestIntegrationRecordListFilter で確かめる。ここでは SQL の形と引数を見る。
func test_RecordInfrastructure_FindByUserIdWithFilter(t *testing.T) {
	uid := "CeQ0Oa9g9uRThL11lj4l45VAg8p1"
	deckId := "01JHAKSVXZ4XW91TDQ8EDP1N8P"
	cursorEventDate := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	cursorCreatedAt := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	limit := 10

	t.Run("正常系_絞り込みなしでoffsetから取得する", func(t *testing.T) {
		r, mock, err := setup4RecordInfrastructure()
		require.NoError(t, err)

		mock.ExpectQuery(regexp.QuoteMeta(
			`SELECT * FROM "records" WHERE records.user_id = $1 AND "records"."deleted_at" IS NULL ORDER BY event_date DESC NULLS LAST, created_at DESC LIMIT $2 OFFSET $3`,
		)).WithArgs(uid, limit, 10).WillReturnRows(newRecordRowsForDeckTests(time.Now().Local(), uid, "", ""))

		expectRecordTagsQuery(mock)

		records, err := r.FindByUserIdWithFilter(context.Background(), uid, &entity.RecordListFilter{}, limit, 10, time.Time{}, time.Time{})

		require.NoError(t, err)
		require.Equal(t, 1, len(records))
		require.Equal(t, uid, records[0].UserId)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("正常系_filterがnilでも本人の記録に限って取得する", func(t *testing.T) {
		r, mock, err := setup4RecordInfrastructure()
		require.NoError(t, err)

		mock.ExpectQuery(regexp.QuoteMeta(
			`SELECT * FROM "records" WHERE records.user_id = $1 AND "records"."deleted_at" IS NULL ORDER BY event_date DESC NULLS LAST, created_at DESC LIMIT $2`,
		)).WithArgs(uid, limit).WillReturnRows(sqlmock.NewRows([]string{"id"}))

		records, err := r.FindByUserIdWithFilter(context.Background(), uid, nil, limit, 0, time.Time{}, time.Time{})

		require.NoError(t, err)
		require.Empty(t, records)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("正常系_deck_idとカーソルを指定しても本人の記録に限る", func(t *testing.T) {
		r, mock, err := setup4RecordInfrastructure()
		require.NoError(t, err)

		mock.ExpectQuery(regexp.QuoteMeta(
			`SELECT * FROM "records" WHERE records.user_id = $1 AND records.official_event_id != 0 AND records.deck_id = $2 AND (((event_date < $3 AND event_date IS NOT NULL) OR (event_date = $4 AND created_at < $5) OR event_date IS NULL)) AND "records"."deleted_at" IS NULL ORDER BY event_date DESC NULLS LAST, created_at DESC LIMIT $6`,
		)).WithArgs(uid, deckId, cursorEventDate, cursorEventDate, cursorCreatedAt, limit).
			WillReturnRows(newRecordRowsForDeckTests(time.Now().Local(), uid, deckId, ""))

		expectRecordTagsQuery(mock)

		filter := &entity.RecordListFilter{EventType: "official", DeckId: deckId}
		records, err := r.FindByUserIdWithFilter(context.Background(), uid, filter, limit, 0, cursorEventDate, cursorCreatedAt)

		require.NoError(t, err)
		require.Equal(t, 1, len(records))
		require.Equal(t, deckId, records[0].DeckId)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("正常系_日付の無い区間のカーソルの続きを取得する", func(t *testing.T) {
		r, mock, err := setup4RecordInfrastructure()
		require.NoError(t, err)

		mock.ExpectQuery(regexp.QuoteMeta(
			`SELECT * FROM "records" WHERE records.user_id = $1 AND ((event_date IS NULL AND created_at < $2)) AND "records"."deleted_at" IS NULL ORDER BY event_date DESC NULLS LAST, created_at DESC LIMIT $3`,
		)).WithArgs(uid, cursorCreatedAt, limit).WillReturnRows(sqlmock.NewRows([]string{"id"}))

		records, err := r.FindByUserIdWithFilter(context.Background(), uid, &entity.RecordListFilter{}, limit, 0, time.Time{}, cursorCreatedAt)

		require.NoError(t, err)
		require.Empty(t, records)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("正常系_期間とタグと種別とキーワードを条件に足す", func(t *testing.T) {
		r, mock, err := setup4RecordInfrastructure()
		require.NoError(t, err)

		// キーワードの引数は、ひらがなをカタカナに寄せて LIKE のワイルドカードを無効にしたもの
		pattern := `%サーナイト\%%`
		keywordArgs := make([]driver.Value, recordKeywordPlaceholders)
		for i := range keywordArgs {
			keywordArgs[i] = pattern
		}

		args := append([]driver.Value{uid, "2026-11-01", "2026-11-30", "01JTAG00000000000000000000", 1}, keywordArgs...)
		args = append(args, limit)

		mock.ExpectQuery(regexp.QuoteMeta(
			`SELECT * FROM "records" WHERE records.user_id = $1 AND records.event_date >= CAST($2 AS DATE) AND records.event_date <= CAST($3 AS DATE)` +
				` AND (EXISTS (SELECT 1 FROM record_tags rt WHERE rt.record_id = records.id AND rt.tag_id = $4))` +
				` AND (EXISTS (SELECT 1 FROM official_events oe WHERE oe.id = records.official_event_id AND oe.type_id = $5))` +
				` AND ((translate(COALESCE(records.memo, ''),`,
		)).WithArgs(args...).WillReturnRows(sqlmock.NewRows([]string{"id"}))

		filter := &entity.RecordListFilter{
			From:                "2026-11-01",
			To:                  "2026-11-30",
			TagId:               "01JTAG00000000000000000000",
			OfficialEventTypeId: 1,
			Keywords:            []string{"さーないと%"},
		}
		records, err := r.FindByUserIdWithFilter(context.Background(), uid, filter, limit, 0, time.Time{}, time.Time{})

		require.NoError(t, err)
		require.Empty(t, records)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func test_RecordInfrastructure_FindByDeckCodeId(t *testing.T) {
	r, mock, err := setup4RecordInfrastructure()
	require.NoError(t, err)

	uid := "CeQ0Oa9g9uRThL11lj4l45VAg8p1"
	deckCodeId := "01JHAKSVXZ4XW91TDQ8EDP1N8C"
	limit := 1
	offset := 10 // 0 だと GORM が OFFSET 句を省くため、句が出る値にする

	mock.ExpectQuery(regexp.QuoteMeta(
		`SELECT * FROM "records" WHERE (user_id = $1 AND deck_code_id = $2) AND "records"."deleted_at" IS NULL ORDER BY event_date DESC NULLS LAST, created_at DESC LIMIT $3 OFFSET $4`,
	)).WithArgs(
		uid,
		deckCodeId,
		limit,
		offset,
	).WillReturnRows(newRecordRowsForDeckTests(time.Now().Local(), uid, "", deckCodeId))

	expectRecordTagsQuery(mock)

	records, err := r.FindByDeckCodeId(context.Background(), uid, deckCodeId, limit, offset)

	require.NoError(t, err)
	require.Equal(t, 1, len(records))
	require.Equal(t, uid, records[0].UserId)
	require.Equal(t, deckCodeId, records[0].DeckCodeId)
	require.NoError(t, mock.ExpectationsWereMet())
}

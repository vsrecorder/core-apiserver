package infrastructure

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

var mcpRecordColumns = []string{
	"id", "created_at", "event_date", "ignore_stats_flg", "memo",
	"official_event_id", "tonamel_event_id", "unofficial_event_id",
	"official_event_title", "official_event_type_name", "official_event_league_title",
	"official_event_shop_name", "official_event_venue",
	"tonamel_event_title", "unofficial_event_title",
	"deck_id", "deck_name", "deck_code_id", "deck_code", "regulation_name",
}

var mcpRecordTagColumns = []string{
	"owner_id", "id", "created_at", "updated_at", "user_id", "name", "color", "preset_flg", "preset_category", "text_color",
}

// mcpRecordRowValues は mcpRecordColumns の並びで1行ぶんの値を作る。指定しない列は NULL。
func mcpRecordRowValues(values map[string]driver.Value) []driver.Value {
	row := make([]driver.Value, 0, len(mcpRecordColumns))
	for _, column := range mcpRecordColumns {
		row = append(row, values[column])
	}

	return row
}

func TestMcpRecordInfrastructure(t *testing.T) {
	const (
		uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		// 一覧・個別取得のどちらでも外してはいけない条件。
		// 自由形式イベントとデッキは持ち主が一致するものだけを繋ぎ、消したものは繋がない。
		joinPattern = `FROM records AS r\s+LEFT JOIN official_events oe\s+ON oe.id = r.official_event_id\s+` +
			`LEFT JOIN tonamel_events te\s+ON te.id = r.tonamel_event_id\s+` +
			`LEFT JOIN unofficial_events ue\s+ON ue.id = r.unofficial_event_id AND ue.user_id = r.user_id AND ue.deleted_at IS NULL\s+` +
			`LEFT JOIN decks d\s+ON d.id = r.deck_id AND d.user_id = r.user_id AND d.deleted_at IS NULL\s+` +
			`LEFT JOIN deck_codes dc\s+ON dc.id = r.deck_code_id AND dc.deck_id = d.id AND dc.user_id = r.user_id AND dc.deleted_at IS NULL\s+` +
			`LEFT JOIN regulations reg\s+ON reg.id = r.regulation_id\s+`
		// 条件が複数あるとき、GORM は先頭の条件を括弧で包む
		ownerPattern = `WHERE \(?r.user_id = \$1 AND r.deleted_at IS NULL\)?`
		orderPattern = ` ORDER BY r.event_date DESC NULLS LAST, r.id DESC LIMIT \$`
		tagPattern   = `FROM "record_tags" JOIN tags ON tags.id = record_tags.tag_id AND tags.deleted_at IS NULL WHERE record_tags.record_id IN`
	)

	createdAt := time.Date(2026, 12, 5, 21, 0, 0, 0, time.Local)

	t.Run("FindByUserId", func(t *testing.T) {
		t.Run("正常系_本人の記録を名前つきで返しタグは1クエリでまとめて引く", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpRecord(db)

			rows := sqlmock.NewRows(mcpRecordColumns).
				AddRow(mcpRecordRowValues(map[string]driver.Value{
					"id": "rec-2", "created_at": createdAt, "ignore_stats_flg": false, "memo": "メモ",
					// DATE は UTC の 0 時で返る。日本時間へ直すと 9 時になるだけだが、
					// 逆に JST の 0 時を UTC へ直すと前日になる。Location を変換しないこと。
					"event_date":        time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
					"official_event_id": int64(1001), "official_event_title": "シティリーグ",
					"official_event_type_name": "シティリーグ", "official_event_league_title": "マスター",
					"official_event_venue": "会場A",
					"deck_id":              "deck-1", "deck_name": "リザードン", "deck_code_id": "dc-1", "deck_code": "aaaaaa-bbbbbb-cccccc",
					"regulation_name": "スタンダード",
				})...).
				AddRow(mcpRecordRowValues(map[string]driver.Value{
					"id": "rec-1", "created_at": createdAt, "ignore_stats_flg": true,
				})...)

			// 一覧のメモは先頭 501 文字(上限 + 1)だけを読む(entity/mcp_limit.go)
			mock.ExpectQuery(`LEFT\(r\.memo, 501\)\s+AS memo,[\s\S]*`+joinPattern+ownerPattern+orderPattern+`2`).
				WithArgs(uid, 20).
				WillReturnRows(rows)
			mock.ExpectQuery(tagPattern+` \(\$1,\$2\) ORDER BY record_tags.position ASC, tags.created_at DESC`).
				WithArgs("rec-2", "rec-1").
				WillReturnRows(sqlmock.NewRows(mcpRecordTagColumns).
					AddRow("rec-2", "tag-1", createdAt, createdAt, uid, "調整中", "", false, "", "").
					// 他人が作ったタグ(保存時の検証が入る前に付けられたものを想定)は出さない
					AddRow("rec-2", "tag-9", createdAt, createdAt, "CeQ0Oa9g9uRThL11lj4l45VAg8p1", "他人のタグ", "", false, "", "").
					// プリセットは誰のものでもないので出す
					AddRow("rec-2", "tag-2", createdAt, createdAt, "", "🥇 優勝", "#FFB900", true, "placement", "#461901"))

			got, err := r.FindByUserId(context.Background(), uid, &entity.McpRecordFilter{Limit: 20})

			require.NoError(t, err)
			require.Len(t, got, 2)

			require.Equal(t, "rec-2", got[0].ID)
			require.Equal(t, createdAt, got[0].CreatedAt)
			require.Equal(t, "2026-12-05", got[0].EventDate)
			require.Equal(t, &entity.McpRecordEvent{
				Type: entity.McpEventTypeOfficial, Title: "シティリーグ", Category: "シティリーグ", League: "マスター", Place: "会場A",
			}, got[0].Event)
			require.Equal(t, "deck-1", got[0].DeckId)
			require.Equal(t, "リザードン", got[0].DeckName)
			require.Equal(t, "dc-1", got[0].DeckCodeId)
			require.Equal(t, "aaaaaa-bbbbbb-cccccc", got[0].DeckCode)
			require.Equal(t, "スタンダード", got[0].Regulation)
			require.Equal(t, "メモ", got[0].Memo)
			require.Equal(t, []string{"調整中", "🥇 優勝"}, got[0].Tags)

			// 参照先が何も無い記録は、空の文字列と空のタグ一覧(nil ではない)で返る
			require.Equal(t, "rec-1", got[1].ID)
			require.Empty(t, got[1].EventDate)
			require.Nil(t, got[1].Event)
			require.Empty(t, got[1].DeckId)
			require.Empty(t, got[1].DeckName)
			require.Empty(t, got[1].Memo)
			require.True(t, got[1].IgnoreStatsFlg)
			require.NotNil(t, got[1].Tags)
			require.Empty(t, got[1].Tags)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("正常系_イベントの種類と開催場所を行から決める", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpRecord(db)

			rows := sqlmock.NewRows(mcpRecordColumns).
				// 店舗名があれば会場より店舗名を出す(ジムバトルなど)
				AddRow(mcpRecordRowValues(map[string]driver.Value{
					"id": "rec-4", "created_at": createdAt, "ignore_stats_flg": false,
					"official_event_id": int64(1002), "official_event_title": "ジムバトル",
					"official_event_shop_name": "ショップB", "official_event_venue": "会場B",
				})...).
				AddRow(mcpRecordRowValues(map[string]driver.Value{
					"id": "rec-3", "created_at": createdAt, "ignore_stats_flg": false,
					"official_event_id": int64(0), "tonamel_event_id": "tnm01", "tonamel_event_title": "オンライン大会",
				})...).
				AddRow(mcpRecordRowValues(map[string]driver.Value{
					"id": "rec-2", "created_at": createdAt, "ignore_stats_flg": false,
					"official_event_id": int64(0), "tonamel_event_id": "", "unofficial_event_id": "ue-1", "unofficial_event_title": "自主大会",
				})...).
				// 他人の(または消した)自由形式イベントを指す記録。種類は分かるが名前は繋がれず NULL
				AddRow(mcpRecordRowValues(map[string]driver.Value{
					"id": "rec-1", "created_at": createdAt, "ignore_stats_flg": false,
					"unofficial_event_id": "ue-other",
				})...).
				// ID が 0 や空文字で入っている記録は、イベント無しとして扱う
				AddRow(mcpRecordRowValues(map[string]driver.Value{
					"id": "rec-0", "created_at": createdAt, "ignore_stats_flg": false,
					"official_event_id": int64(0), "tonamel_event_id": "", "unofficial_event_id": "",
				})...)

			mock.ExpectQuery(ownerPattern).WillReturnRows(rows)
			mock.ExpectQuery(tagPattern).WillReturnRows(sqlmock.NewRows(mcpRecordTagColumns))

			got, err := r.FindByUserId(context.Background(), uid, &entity.McpRecordFilter{Limit: 20})

			require.NoError(t, err)
			require.Len(t, got, 5)
			require.Equal(t, &entity.McpRecordEvent{Type: entity.McpEventTypeOfficial, Title: "ジムバトル", Place: "ショップB"}, got[0].Event)
			require.Equal(t, &entity.McpRecordEvent{Type: entity.McpEventTypeTonamel, Title: "オンライン大会"}, got[1].Event)
			require.Equal(t, &entity.McpRecordEvent{Type: entity.McpEventTypeUnofficial, Title: "自主大会"}, got[2].Event)
			require.Equal(t, &entity.McpRecordEvent{Type: entity.McpEventTypeUnofficial}, got[3].Event)
			require.Nil(t, got[4].Event)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("正常系_絞り込みは本人の条件に足す形で付く", func(t *testing.T) {
			tests := []struct {
				name    string
				filter  entity.McpRecordFilter
				pattern string
				args    []driver.Value
			}{
				{
					"期間は文字列をDATEに直して両端を含めて比べる",
					entity.McpRecordFilter{From: "2026-12-01", To: "2026-12-31"},
					` AND r.event_date >= CAST\(\$2 AS DATE\) AND r.event_date <= CAST\(\$3 AS DATE\)` + orderPattern + `4`,
					[]driver.Value{uid, "2026-12-01", "2026-12-31", 20},
				},
				{
					"開始日だけ",
					entity.McpRecordFilter{From: "2026-12-01"},
					` AND r.event_date >= CAST\(\$2 AS DATE\)` + orderPattern + `3`,
					[]driver.Value{uid, "2026-12-01", 20},
				},
				{
					"デッキ",
					entity.McpRecordFilter{DeckId: "deck-1"},
					` AND r.deck_id = \$2` + orderPattern + `3`,
					[]driver.Value{uid, "deck-1", 20},
				},
				{
					"公式イベント",
					entity.McpRecordFilter{EventType: entity.McpEventTypeOfficial},
					` AND r.official_event_id != 0` + orderPattern + `2`,
					[]driver.Value{uid, 20},
				},
				{
					"Tonamel",
					entity.McpRecordFilter{EventType: entity.McpEventTypeTonamel},
					` AND r.tonamel_event_id != ''` + orderPattern + `2`,
					[]driver.Value{uid, 20},
				},
				{
					"自由形式イベント",
					entity.McpRecordFilter{EventType: entity.McpEventTypeUnofficial},
					` AND r.unofficial_event_id != ''` + orderPattern + `2`,
					[]driver.Value{uid, 20},
				},
				// 種別は、繋いである公式イベントの種別の ID で絞る(引数は名前。公式イベントに紐づかない記録は当たらない)
				{
					"公式イベントの種別",
					entity.McpRecordFilter{EventCategory: "シティリーグ"},
					` AND oe.type_id = \$2` + orderPattern + `3`,
					[]driver.Value{uid, int64(2), 20},
				},
				{
					"公式イベントとその種別",
					entity.McpRecordFilter{EventType: entity.McpEventTypeOfficial, EventCategory: "ジムイベント"},
					` AND r.official_event_id != 0 AND oe.type_id = \$2` + orderPattern + `3`,
					[]driver.Value{uid, int64(4), 20},
				},
				// 続きの位置の条件は OR を含むので、実装側で括弧に包んでいる(GORM もさらに包むので二重になる)。
				// 括弧が外れると OR が本人の条件より弱く結び付き、他人の記録まで拾う。
				{
					"日付のある位置からの続きは古い日と同じ日の古いIDと日付の無い記録",
					entity.McpRecordFilter{Cursor: &entity.McpRecordCursor{EventDate: "2026-12-05", ID: "rec-2"}},
					` AND \(\(r.event_date < CAST\(\$2 AS DATE\) OR \(r.event_date = CAST\(\$3 AS DATE\) AND r.id < \$4\) OR r.event_date IS NULL\)\)` + orderPattern + `5`,
					[]driver.Value{uid, "2026-12-05", "2026-12-05", "rec-2", 20},
				},
				{
					"日付の無い位置からの続きは日付の無い記録だけ",
					entity.McpRecordFilter{Cursor: &entity.McpRecordCursor{ID: "rec-2"}},
					` AND \(\(r.event_date IS NULL AND r.id < \$2\)\)` + orderPattern + `3`,
					[]driver.Value{uid, "rec-2", 20},
				},
				{
					"すべてを組み合わせても本人の条件が先頭に残る",
					entity.McpRecordFilter{
						From: "2026-11-01", To: "2026-11-30", DeckId: "deck-1", EventType: entity.McpEventTypeOfficial,
						Cursor: &entity.McpRecordCursor{EventDate: "2026-11-15", ID: "rec-9"},
					},
					` AND r.event_date >= CAST\(\$2 AS DATE\) AND r.event_date <= CAST\(\$3 AS DATE\) AND r.deck_id = \$4 AND r.official_event_id != 0` +
						` AND \(\(r.event_date < CAST\(\$5 AS DATE\) OR \(r.event_date = CAST\(\$6 AS DATE\) AND r.id < \$7\) OR r.event_date IS NULL\)\)` + orderPattern + `8`,
					[]driver.Value{uid, "2026-11-01", "2026-11-30", "deck-1", "2026-11-15", "2026-11-15", "rec-9", 20},
				},
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					db, mock := setupSqlmockDB(t)
					r := NewMcpRecord(db)

					mock.ExpectQuery(ownerPattern + tt.pattern).
						WithArgs(tt.args...).
						WillReturnRows(sqlmock.NewRows(mcpRecordColumns))

					filter := tt.filter
					filter.Limit = 20
					got, err := r.FindByUserId(context.Background(), uid, &filter)

					require.NoError(t, err)
					// 記録が無ければタグは引かない(EXPECT していないクエリが出れば sqlmock が落とす)
					require.NotNil(t, got)
					require.Empty(t, got)
					require.NoError(t, mock.ExpectationsWereMet())
				})
			}
		})

		t.Run("異常系_記録の取得エラーをそのまま返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpRecord(db)

			mock.ExpectQuery(ownerPattern).WillReturnError(sql.ErrConnDone)

			_, err := r.FindByUserId(context.Background(), uid, &entity.McpRecordFilter{Limit: 20})

			require.ErrorIs(t, err, sql.ErrConnDone)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_タグの取得エラーなら記録も返さない", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpRecord(db)

			mock.ExpectQuery(ownerPattern).WillReturnRows(sqlmock.NewRows(mcpRecordColumns).
				AddRow(mcpRecordRowValues(map[string]driver.Value{"id": "rec-1", "created_at": createdAt, "ignore_stats_flg": false})...))
			mock.ExpectQuery(tagPattern).WillReturnError(sql.ErrConnDone)

			got, err := r.FindByUserId(context.Background(), uid, &entity.McpRecordFilter{Limit: 20})

			require.ErrorIs(t, err, sql.ErrConnDone)
			require.Nil(t, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	})

	t.Run("FindByIdAndUserId", func(t *testing.T) {
		const idPattern = `WHERE r.id = \$1 AND r.user_id = \$2 AND r.deleted_at IS NULL LIMIT \$3`

		t.Run("正常系_IDと持ち主の両方で絞って1件返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpRecord(db)

			// user_id を条件から外すと、記録の ID を知っているだけで他人の記録が読める
			// 1件のメモは先頭 2,001 文字(上限 + 1)だけを読む
			mock.ExpectQuery(`LEFT\(r\.memo, 2001\)\s+AS memo,[\s\S]*`+joinPattern+idPattern).
				WithArgs("rec-1", uid, 1).
				WillReturnRows(sqlmock.NewRows(mcpRecordColumns).
					AddRow(mcpRecordRowValues(map[string]driver.Value{
						"id": "rec-1", "created_at": createdAt, "ignore_stats_flg": false,
						"event_date": time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), "regulation_name": "殿堂",
					})...))
			mock.ExpectQuery(tagPattern + ` \(\$1\)`).
				WithArgs("rec-1").
				WillReturnRows(sqlmock.NewRows(mcpRecordTagColumns).
					AddRow("rec-1", "tag-1", createdAt, createdAt, uid, "本番", "", false, "", ""))

			got, err := r.FindByIdAndUserId(context.Background(), "rec-1", uid)

			require.NoError(t, err)
			require.Equal(t, "rec-1", got.ID)
			require.Equal(t, "2026-12-05", got.EventDate)
			require.Equal(t, "殿堂", got.Regulation)
			require.Equal(t, []string{"本番"}, got.Tags)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_該当行が無ければタグを引かずに見つからないを返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpRecord(db)

			mock.ExpectQuery(idPattern).
				WithArgs("rec-other", uid, 1).
				WillReturnRows(sqlmock.NewRows(mcpRecordColumns))

			got, err := r.FindByIdAndUserId(context.Background(), "rec-other", uid)

			require.ErrorIs(t, err, apperror.ErrRecordNotFound)
			require.Nil(t, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_取得エラーは見つからないに化けさせずそのまま返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpRecord(db)

			mock.ExpectQuery(idPattern).WillReturnError(sql.ErrConnDone)

			_, err := r.FindByIdAndUserId(context.Background(), "rec-1", uid)

			require.ErrorIs(t, err, sql.ErrConnDone)
			require.NotErrorIs(t, err, apperror.ErrRecordNotFound)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	})
}

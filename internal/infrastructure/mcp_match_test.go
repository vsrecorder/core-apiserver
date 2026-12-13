package infrastructure

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

var (
	mcpMatchColumns = []string{
		"id", "created_at", "record_id", "user_id", "bo3_flg", "group_match_flg",
		"qualifying_round_flg", "final_tournament_flg", "default_victory_flg", "default_defeat_flg",
		"victory_flg", "draw_flg", "group_match_victory_flg", "opponents_deck_info", "memo", "position", "match_order", "event_date",
	}
	mcpGameColumns = []string{
		"id", "created_at", "match_id", "user_id", "go_first", "winning_flg", "your_prize_cards", "opponents_prize_cards", "memo",
	}
)

// 並び・絞り込み・続きの位置が実際の DB で正しく働くことは、結合テスト
// (TestIntegrationMcpMatchRepository)で確かめている。ここでは、どの条件のときも
// 持ち主の絞り込みが SQL から外れないことと、引数が条件に入ることを確かめる。
func TestMcpMatchInfrastructure(t *testing.T) {
	const (
		uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		// 記録の中の並び順は、絞り込む前の「本人の・消していない対戦」だけで数える。
		// 対戦も記録も持ち主で絞る($1 と $2 はどちらも利用者の ID)。
		// 数える順は get_record と同じ(position → 最初のゲームを作った順 → ID)。
		fromPattern = `FROM \(SELECT mm\.\*, ROW_NUMBER\(\) OVER \(PARTITION BY mm\.record_id ORDER BY mm\.position ASC, ` +
			`\(SELECT MIN\(g\.created_at\) FROM games g WHERE g\.match_id = mm\.id AND g\.deleted_at IS NULL\) ASC NULLS LAST, ` +
			`mm\.id ASC\) AS match_order ` +
			`FROM matches AS mm WHERE mm\.user_id = \$1 AND mm\.deleted_at IS NULL\) AS m ` +
			`JOIN records r ON r\.id = m\.record_id AND r\.user_id = \$2 AND r\.deleted_at IS NULL`
		orderPattern = ` ORDER BY r\.event_date DESC NULLS LAST, r\.id DESC, m\.match_order ASC LIMIT \$`
		// 属する記録は、もう一度持ち主で絞って引く
		recordPattern = `FROM records AS r\s+LEFT JOIN official_events oe .* ` +
			`WHERE r\.id IN \(\$1(,\$\d+)*\) AND r\.user_id = \$\d+ AND r\.deleted_at IS NULL$`
		// ゲームも持ち主で絞る
		gamePattern = `FROM games AS g WHERE g\.match_id IN \(\$1(,\$\d+)*\) AND g\.user_id = \$\d+ AND g\.deleted_at IS NULL ` +
			`ORDER BY g\.created_at ASC, g\.id ASC$`
		spritePattern = `FROM "match_pokemon_sprites" WHERE match_id IN`
		tagPattern    = `FROM "match_tags" JOIN tags ON tags\.id = match_tags\.tag_id AND tags\.deleted_at IS NULL WHERE match_tags\.match_id IN`
	)

	createdAt := time.Date(2026, 12, 5, 21, 0, 0, 0, time.Local)

	t.Run("FindByUserId", func(t *testing.T) {
		t.Run("正常系_本人の対戦に記録とゲームとスプライトとタグをまとめて付けて返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpMatch(db)

			// メモは先頭 2,001 文字(上限 + 1)だけを読む。全文を読んでから切ると、メモを上限まで
			// 書いた対戦を並べるだけで API サーバのメモリを使い切れる(entity/mcp_limit.go)
			mock.ExpectQuery(`LEFT\(COALESCE\(m\.memo, ''\), 2001\)\s+AS memo,[\s\S]*`+fromPattern+orderPattern+`3$`).
				WithArgs(uid, uid, 31).
				WillReturnRows(sqlmock.NewRows(mcpMatchColumns).
					AddRow("mat-2", createdAt, "rec-2", uid, true, false, true, false, false, false, false, false, false, "ドラパルトex", "負け", 4, 2, "2026-12-05").
					AddRow("mat-3", createdAt, "rec-2", uid, false, false, false, true, false, false, true, false, false, "", "", 9, 3, "2026-12-05").
					AddRow("mat-1", createdAt, "rec-1", uid, false, false, false, false, false, false, true, false, false, "サーナイトex", "", 0, 1, ""))
			// 記録は重複なく、対戦が現れた順にまとめて1回で引く。記録のメモは返さないので読まない(長さ 0)
			mock.ExpectQuery(`LEFT\(r\.memo, 0\)\s+AS memo,[\s\S]*`+recordPattern).
				WithArgs("rec-2", "rec-1", uid).
				WillReturnRows(sqlmock.NewRows(mcpRecordColumns).
					AddRow(mcpRecordRowValues(map[string]driver.Value{
						"id": "rec-2", "created_at": createdAt, "event_date": time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), "ignore_stats_flg": true,
						"official_event_id": 0, "deck_id": "deck-1", "deck_name": "リザードン",
					})...).
					AddRow(mcpRecordRowValues(map[string]driver.Value{
						"id": "rec-1", "created_at": createdAt, "ignore_stats_flg": false, "official_event_id": 0,
					})...))
			// ゲームのメモも先頭 2,001 文字だけを読む
			mock.ExpectQuery(`LEFT\(COALESCE\(g\.memo, ''\), 2001\)\s+AS memo `+gamePattern).
				WithArgs("mat-2", "mat-3", "mat-1", uid).
				WillReturnRows(sqlmock.NewRows(mcpGameColumns).
					AddRow("gam-1", createdAt, "mat-2", uid, true, false, 3, 6, "1ゲーム目").
					AddRow("gam-2", createdAt, "mat-2", uid, false, false, 1, 6, ""))
			mock.ExpectQuery(spritePattern).
				WithArgs("mat-2", "mat-3", "mat-1").
				WillReturnRows(sqlmock.NewRows(append([]string{"match_id"}, mcpSpriteColumns...)).
					AddRow("mat-2", 1, "0887"))
			mock.ExpectQuery(tagPattern).
				WithArgs("mat-2", "mat-3", "mat-1").
				WillReturnRows(sqlmock.NewRows(mcpRecordTagColumns).
					AddRow("mat-2", "tag-1", createdAt, createdAt, uid, "事故", "", false, "", "").
					// 他人が作ったタグは出さない
					AddRow("mat-2", "tag-9", createdAt, createdAt, "CeQ0Oa9g9uRThL11lj4l45VAg8p1", "他人のタグ", "", false, "", "").
					// プリセットは誰のものでもないので出す
					AddRow("mat-1", "tag-2", createdAt, createdAt, "", "先攻", "", true, "turn", ""))

			// 続きがあるかを知るために、渡した件数より1件多く引く
			got, next, err := r.FindByUserId(context.Background(), uid, &entity.McpMatchFilter{Limit: 30})

			require.NoError(t, err)
			require.Len(t, got, 3)
			// 引いた行が件数以下なら、続きは無い
			require.Nil(t, next)

			// 並びは SQL が返した順のまま。記録の中の並び順は SQL が数えた値(position ではない)
			require.Equal(t, "mat-2", got[0].Match.ID)
			require.Equal(t, 2, got[0].Order)
			require.Equal(t, 4, got[0].Match.Position)
			require.Equal(t, "rec-2", got[0].Record.ID)
			require.Equal(t, "2026-12-05", got[0].Record.EventDate)
			require.Equal(t, "リザードン", got[0].Record.DeckName)
			require.True(t, got[0].Record.IgnoreStatsFlg)
			require.Equal(t, "ドラパルトex", got[0].Match.OpponentsDeckInfo)
			require.Equal(t, "負け", got[0].Match.Memo)
			require.True(t, got[0].Match.BO3Flg)
			require.True(t, got[0].Match.QualifyingRoundFlg)
			require.Len(t, got[0].Match.Games, 2)
			require.Equal(t, "gam-1", got[0].Match.Games[0].ID)
			require.Equal(t, "1ゲーム目", got[0].Match.Games[0].Memo)
			require.Len(t, got[0].Match.PokemonSprites, 1)
			require.Equal(t, "0887", got[0].Match.PokemonSprites[0].ID)
			require.Len(t, got[0].Match.Tags, 1)
			require.Equal(t, "事故", got[0].Match.Tags[0].Name)

			// 同じ記録の対戦は、同じ記録の情報を指す
			require.Equal(t, 3, got[1].Order)
			require.Same(t, got[0].Record, got[1].Record)
			require.True(t, got[1].Match.FinalTournamentFlg)
			require.Empty(t, got[1].Match.Games)
			// タグが無くても空の配列(nil ではない)
			require.NotNil(t, got[1].Match.Tags)
			require.Empty(t, got[1].Match.Tags)

			require.Equal(t, "rec-1", got[2].Record.ID)
			require.Equal(t, 1, got[2].Order)
			require.Len(t, got[2].Match.Tags, 1)
			require.Equal(t, "先攻", got[2].Match.Tags[0].Name)

			// 使用デッキ・対戦相手を指す識別子は引かない
			for _, hit := range got {
				require.Empty(t, hit.Match.DeckId)
				require.Empty(t, hit.Match.DeckCodeId)
				require.Empty(t, hit.Match.OpponentsUserId)
			}

			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("正常系_絞り込みの引数がどれも持ち主の条件に足す形で入る", func(t *testing.T) {
			tests := []struct {
				name    string
				filter  entity.McpMatchFilter
				pattern string
				args    []driver.Value
			}{
				// % と _ と \ は「その文字そのもの」として探す。探す先は表記のゆれを寄せてから比べる
				{
					"相手のデッキ", entity.McpMatchFilter{OpponentDeck: `100%_ex\`},
					` WHERE translate\(m\.opponents_deck_info, \$3, \$4\) ILIKE \$5 ESCAPE '\\'`,
					[]driver.Value{mcpFoldFrom, mcpFoldTo, `%100\%\_ex\\%`},
				},
				// 探す語も同じ形に寄せる(空白を除く・全角の英数記号を半角に・ひらがなをカタカナに)。
				// 全角の ％ と ＿ は半角になってから、文字そのものとして探すようエスケープされる
				{
					"相手のデッキ(表記のゆれ)", entity.McpMatchFilter{OpponentDeck: "どらぱると ｅｘ　１００％＿"},
					` WHERE translate\(m\.opponents_deck_info, \$3, \$4\) ILIKE \$5 ESCAPE '\\'`,
					[]driver.Value{mcpFoldFrom, mcpFoldTo, `%ドラパルトex100\%\_%`},
				},
				{"勝ち", entity.McpMatchFilter{Result: "win"}, ` WHERE m\.victory_flg AND NOT m\.draw_flg`, nil},
				{"負け", entity.McpMatchFilter{Result: "lose"}, ` WHERE NOT m\.victory_flg AND NOT m\.draw_flg`, nil},
				{"引き分け", entity.McpMatchFilter{Result: "draw"}, ` WHERE m\.draw_flg`, nil},
				// 使用デッキは記録の側で絞る
				{"使用デッキ", entity.McpMatchFilter{DeckId: "deck-1"}, ` WHERE r\.deck_id = \$3`, []driver.Value{"deck-1"}},
				{
					"期間", entity.McpMatchFilter{From: "2026-11-01", To: "2026-11-30"},
					` WHERE r\.event_date >= CAST\(\$3 AS DATE\) AND r\.event_date <= CAST\(\$4 AS DATE\)`,
					[]driver.Value{"2026-11-01", "2026-11-30"},
				},
				{"公式イベント", entity.McpMatchFilter{EventType: entity.McpEventTypeOfficial}, ` WHERE r\.official_event_id != 0`, nil},
				{"Tonamel", entity.McpMatchFilter{EventType: entity.McpEventTypeTonamel}, ` WHERE r\.tonamel_event_id != ''`, nil},
				{"自由形式", entity.McpMatchFilter{EventType: entity.McpEventTypeUnofficial}, ` WHERE r\.unofficial_event_id != ''`, nil},
				{"決勝トーナメント", entity.McpMatchFilter{Stage: entity.McpMatchStageFinal}, ` WHERE m\.final_tournament_flg`, nil},
				{
					"予選", entity.McpMatchFilter{Stage: entity.McpMatchStageQualifying},
					` WHERE m\.qualifying_round_flg AND NOT m\.final_tournament_flg`, nil,
				},
				{"メモあり", entity.McpMatchFilter{HasMemo: true}, ` WHERE m\.memo <> ''`, nil},
				// 公式イベントの種別は、記録の公式イベントを主キーで引いて、種別の ID で確かめる(引数は名前)
				{
					"公式イベントの種別", entity.McpMatchFilter{EventCategory: "シティリーグ"},
					` WHERE EXISTS \(SELECT 1 FROM official_events oe WHERE oe\.id = r\.official_event_id AND oe\.type_id = \$3\)`,
					[]driver.Value{int64(2)},
				},
				// メモの語は、対戦のメモか、その対戦の本人のゲームのメモ(削除済みを除く)に含まれていれば当たる。
				// % と _ と \ は「その文字そのもの」として探す。OR は括弧の中に閉じている
				// (外れると、持ち主の条件より弱く結び付いて他人の対戦まで拾う)。
				{
					"メモの語", entity.McpMatchFilter{MemoQuery: `50%_off\`},
					` WHERE \(translate\(m\.memo, \$3, \$4\) ILIKE \$5 ESCAPE '\\' OR EXISTS \(` +
						`SELECT 1 FROM games mg WHERE mg\.match_id = m\.id AND mg\.user_id = \$6 AND mg\.deleted_at IS NULL ` +
						`AND translate\(mg\.memo, \$7, \$8\) ILIKE \$9 ESCAPE '\\'\)\)`,
					[]driver.Value{mcpFoldFrom, mcpFoldTo, `%50\%\_off\\%`, uid, mcpFoldFrom, mcpFoldTo, `%50\%\_off\\%`},
				},
				{
					"種別とメモの語", entity.McpMatchFilter{EventCategory: "ジムイベント", HasMemo: true, MemoQuery: "事故"},
					` WHERE \(EXISTS \(SELECT 1 FROM official_events oe WHERE oe\.id = r\.official_event_id AND oe\.type_id = \$3\)\) AND m\.memo <> '' ` +
						`AND \(\(translate\(m\.memo, \$4, \$5\) ILIKE \$6 ESCAPE '\\' OR EXISTS \(` +
						`SELECT 1 FROM games mg WHERE mg\.match_id = m\.id AND mg\.user_id = \$7 AND mg\.deleted_at IS NULL ` +
						`AND translate\(mg\.memo, \$8, \$9\) ILIKE \$10 ESCAPE '\\'\)\)\)`,
					[]driver.Value{int64(4), mcpFoldFrom, mcpFoldTo, "%事故%", uid, mcpFoldFrom, mcpFoldTo, "%事故%"},
				},
				{
					"続きの位置(日付あり)", entity.McpMatchFilter{Cursor: &entity.McpMatchCursor{EventDate: "2026-12-05", RecordID: "rec-2", Order: 3}},
					` WHERE \(r\.event_date < CAST\(\$3 AS DATE\) ` +
						`OR \(r\.event_date = CAST\(\$4 AS DATE\) AND \(r\.id < \$5 OR \(r\.id = \$6 AND m\.match_order > \$7\)\)\) ` +
						`OR r\.event_date IS NULL\)`,
					[]driver.Value{"2026-12-05", "2026-12-05", "rec-2", "rec-2", 3},
				},
				{
					"続きの位置(日付なし)", entity.McpMatchFilter{Cursor: &entity.McpMatchCursor{RecordID: "rec-2", Order: 3}},
					` WHERE \(r\.event_date IS NULL AND \(r\.id < \$3 OR \(r\.id = \$4 AND m\.match_order > \$5\)\)\)`,
					[]driver.Value{"rec-2", "rec-2", 3},
				},
				{
					"全部", entity.McpMatchFilter{
						OpponentDeck: "ドラパルト", Result: "lose", DeckId: "deck-1", From: "2026-11-01", To: "2026-11-30",
						EventType: entity.McpEventTypeOfficial, Stage: entity.McpMatchStageFinal, HasMemo: true,
						Cursor: &entity.McpMatchCursor{RecordID: "rec-2", Order: 3},
					},
					` WHERE translate\(m\.opponents_deck_info, \$3, \$4\) ILIKE \$5 ESCAPE '\\' AND \(?NOT m\.victory_flg AND NOT m\.draw_flg\)? AND r\.deck_id = \$6 ` +
						`AND r\.event_date >= CAST\(\$7 AS DATE\) AND r\.event_date <= CAST\(\$8 AS DATE\) AND r\.official_event_id != 0 ` +
						`AND m\.final_tournament_flg AND m\.memo <> '' ` +
						// 条件が複数あるとき、GORM は括弧つきの条件をもう一度括弧で包む
						`AND \(\(r\.event_date IS NULL AND \(r\.id < \$9 OR \(r\.id = \$10 AND m\.match_order > \$11\)\)\)\)`,
					[]driver.Value{mcpFoldFrom, mcpFoldTo, "%ドラパルト%", "deck-1", "2026-11-01", "2026-11-30", "rec-2", "rec-2", 3},
				},
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					db, mock := setupSqlmockDB(t)
					r := NewMcpMatch(db)

					filter := tt.filter
					filter.Limit = 10

					args := append([]driver.Value{uid, uid}, tt.args...)
					args = append(args, 11)

					// 絞り込みは、持ち主で絞った対戦と記録(fromPattern)の後ろに付く
					mock.ExpectQuery(fromPattern + tt.pattern + orderPattern + `\d+$`).
						WithArgs(args...).
						WillReturnRows(sqlmock.NewRows(mcpMatchColumns))

					got, next, err := r.FindByUserId(context.Background(), uid, &filter)

					require.NoError(t, err)
					require.Nil(t, next)
					// 当たる対戦が無ければ空のスライス(nil ではない)を返し、ほかのテーブルは引かない
					require.NotNil(t, got)
					require.Empty(t, got)
					require.NoError(t, mock.ExpectationsWereMet())
				})
			}
		})

		t.Run("正常系_記録が引けなかった対戦は返さないが続きの位置は引いた行から決める", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpMatch(db)

			mock.ExpectQuery(fromPattern).
				WillReturnRows(sqlmock.NewRows(mcpMatchColumns).
					AddRow("mat-1", createdAt, "rec-1", uid, false, false, false, false, false, false, true, false, false, "", "", 0, 1, "2026-12-05").
					AddRow("mat-2", createdAt, "rec-gone", uid, false, false, false, false, false, false, true, false, false, "", "", 0, 1, "2026-12-04").
					// 3件目は「続きがある」ことを知るためだけに引いた行
					AddRow("mat-3", createdAt, "rec-3", uid, false, false, false, false, false, false, true, false, false, "", "", 0, 1, "2026-12-03"))
			// 2つのクエリの間に rec-gone が消された
			mock.ExpectQuery(recordPattern).
				WithArgs("rec-1", "rec-gone", uid).
				WillReturnRows(sqlmock.NewRows(mcpRecordColumns).
					AddRow(mcpRecordRowValues(map[string]driver.Value{
						"id": "rec-1", "created_at": createdAt, "ignore_stats_flg": false, "official_event_id": 0,
					})...))
			// 件数を超えた行(mat-3)のぶんは引かない
			mock.ExpectQuery(gamePattern).WithArgs("mat-1", "mat-2", uid).WillReturnRows(sqlmock.NewRows(mcpGameColumns))
			mock.ExpectQuery(spritePattern).WillReturnRows(sqlmock.NewRows(append([]string{"match_id"}, mcpSpriteColumns...)))
			mock.ExpectQuery(tagPattern).WillReturnRows(sqlmock.NewRows(mcpRecordTagColumns))

			got, next, err := r.FindByUserId(context.Background(), uid, &entity.McpMatchFilter{Limit: 2})

			require.NoError(t, err)
			require.Len(t, got, 1)
			require.Equal(t, "mat-1", got[0].Match.ID)
			// 返す対戦が件数より少なくなっても、続きがあることは変わらない。位置は、落とした行も含めて
			// 件数ぶんの最後の行(mat-2)。返した対戦の数で決めると、ここで「続きなし」と答えてしまう
			require.Equal(t, &entity.McpMatchCursor{EventDate: "2026-12-04", RecordID: "rec-gone", Order: 1}, next)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("正常系_続きがあれば件数で切り最後の対戦の位置を返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpMatch(db)

			mock.ExpectQuery(fromPattern+orderPattern+`3$`).
				WithArgs(uid, uid, 3).
				WillReturnRows(sqlmock.NewRows(mcpMatchColumns).
					AddRow("mat-1", createdAt, "rec-2", uid, false, false, false, false, false, false, true, false, false, "", "", 1, 1, "2026-12-05").
					// 対戦した日の無い記録の対戦が最後だった場合、位置の日付は空文字
					AddRow("mat-2", createdAt, "rec-1", uid, false, false, false, false, false, false, true, false, false, "", "", 5, 4, "").
					AddRow("mat-3", createdAt, "rec-1", uid, false, false, false, false, false, false, true, false, false, "", "", 6, 5, ""))
			mock.ExpectQuery(recordPattern).
				WithArgs("rec-2", "rec-1", uid).
				WillReturnRows(sqlmock.NewRows(mcpRecordColumns).
					AddRow(mcpRecordRowValues(map[string]driver.Value{
						"id": "rec-2", "created_at": createdAt, "event_date": time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
						"ignore_stats_flg": false, "official_event_id": 0,
					})...).
					AddRow(mcpRecordRowValues(map[string]driver.Value{
						"id": "rec-1", "created_at": createdAt, "ignore_stats_flg": false, "official_event_id": 0,
					})...))
			mock.ExpectQuery(gamePattern).WithArgs("mat-1", "mat-2", uid).WillReturnRows(sqlmock.NewRows(mcpGameColumns))
			mock.ExpectQuery(spritePattern).WithArgs("mat-1", "mat-2").WillReturnRows(sqlmock.NewRows(append([]string{"match_id"}, mcpSpriteColumns...)))
			mock.ExpectQuery(tagPattern).WithArgs("mat-1", "mat-2").WillReturnRows(sqlmock.NewRows(mcpRecordTagColumns))

			got, next, err := r.FindByUserId(context.Background(), uid, &entity.McpMatchFilter{Limit: 2})

			require.NoError(t, err)
			require.Len(t, got, 2)
			require.Equal(t, "mat-2", got[1].Match.ID)
			// 位置は並び順(match_order)で持つ。position(5)ではない
			require.Equal(t, &entity.McpMatchCursor{EventDate: "", RecordID: "rec-1", Order: 4}, next)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("正常系_記録を指定すると並び順を数える前にその記録へ絞り件数は切らない", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpMatch(db)

			// get_record が使う。持ち主の条件は外れず、LIMIT は付かない
			mock.ExpectQuery(`FROM matches AS mm WHERE \(?mm\.user_id = \$1 AND mm\.deleted_at IS NULL\)? AND mm\.record_id = \$2\) AS m `+
				`JOIN records r ON r\.id = m\.record_id AND r\.user_id = \$3 AND r\.deleted_at IS NULL `+
				`ORDER BY r\.event_date DESC NULLS LAST, r\.id DESC, m\.match_order ASC$`).
				WithArgs(uid, "rec-1", uid).
				WillReturnRows(sqlmock.NewRows(mcpMatchColumns))

			got, next, err := r.FindByUserId(context.Background(), uid, &entity.McpMatchFilter{RecordId: "rec-1"})

			require.NoError(t, err)
			require.Empty(t, got)
			require.Nil(t, next)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_途中の取得エラーなら対戦も返さない", func(t *testing.T) {
			matchRows := func() *sqlmock.Rows {
				return sqlmock.NewRows(mcpMatchColumns).
					AddRow("mat-1", createdAt, "rec-1", uid, false, false, false, false, false, false, true, false, false, "", "", 0, 1, "")
			}
			recordRows := func() *sqlmock.Rows {
				return sqlmock.NewRows(mcpRecordColumns).
					AddRow(mcpRecordRowValues(map[string]driver.Value{
						"id": "rec-1", "created_at": createdAt, "ignore_stats_flg": false, "official_event_id": 0,
					})...)
			}

			// 何番目のクエリで失敗するか
			for failAt := 0; failAt < 5; failAt++ {
				db, mock := setupSqlmockDB(t)
				r := NewMcpMatch(db)

				steps := []func() *sqlmock.ExpectedQuery{
					func() *sqlmock.ExpectedQuery { return mock.ExpectQuery(fromPattern).WillReturnRows(matchRows()) },
					func() *sqlmock.ExpectedQuery { return mock.ExpectQuery(recordPattern).WillReturnRows(recordRows()) },
					func() *sqlmock.ExpectedQuery {
						return mock.ExpectQuery(gamePattern).WillReturnRows(sqlmock.NewRows(mcpGameColumns))
					},
					func() *sqlmock.ExpectedQuery {
						return mock.ExpectQuery(spritePattern).WillReturnRows(sqlmock.NewRows(append([]string{"match_id"}, mcpSpriteColumns...)))
					},
					func() *sqlmock.ExpectedQuery {
						return mock.ExpectQuery(tagPattern).WillReturnRows(sqlmock.NewRows(mcpRecordTagColumns))
					},
				}

				for step := 0; step < failAt; step++ {
					steps[step]()
				}
				steps[failAt]().WillReturnError(sql.ErrConnDone)

				got, next, err := r.FindByUserId(context.Background(), uid, &entity.McpMatchFilter{Limit: 31})

				require.ErrorIs(t, err, sql.ErrConnDone, "failAt=%d", failAt)
				require.Nil(t, got, "failAt=%d", failAt)
				require.Nil(t, next, "failAt=%d", failAt)
				require.NoError(t, mock.ExpectationsWereMet(), "failAt=%d", failAt)
			}
		})
	})
}

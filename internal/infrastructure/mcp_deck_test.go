package infrastructure

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

var (
	mcpDeckColumns        = []string{"id", "created_on", "archived", "name"}
	mcpDeckVersionColumns = []string{"id", "created_on", "code", "memo"}
	mcpSpriteColumns      = []string{"position", "pokemon_sprite_id"}
)

func TestMcpDeckInfrastructure(t *testing.T) {
	const (
		uid   = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		other = "CeQ0Oa9g9uRThL11lj4l45VAg8p1"

		// 作成日は SQL の側で文字列にする(タイムゾーンで日付がずれないように)
		selectPattern = `SELECT\s+d.id\s+AS id,\s+to_char\(d.created_at, 'YYYY-MM-DD'\) AS created_on,\s+` +
			`\(d.archived_at IS NOT NULL\)\s+AS archived,\s+d.name\s+AS name FROM decks AS d `
		// 条件が複数あるとき、GORM は先頭の条件を括弧で包む
		ownerPattern = `WHERE \(?d.user_id = \$1 AND d.deleted_at IS NULL\)?`
		// 最新のデッキコードは、本人が作った・消していないものの中から選ぶ
		latestCodePattern = `SELECT DISTINCT ON \(dc.deck_id\) dc.deck_id AS deck_id, dc.code AS code FROM deck_codes AS dc ` +
			`WHERE dc.deck_id IN \(\$1(,\$\d+)*\) AND dc.user_id = \$\d+ AND dc.deleted_at IS NULL ` +
			`ORDER BY dc.deck_id, dc.created_at DESC, dc.updated_at DESC`
		deckTagPattern    = `FROM "deck_tags" JOIN tags ON tags.id = deck_tags.tag_id AND tags.deleted_at IS NULL WHERE deck_tags.deck_id IN`
		deckSpritePattern = `FROM "deck_pokemon_sprites" WHERE deck_id IN .* ORDER BY position ASC`
	)

	createdAt := time.Date(2026, 12, 5, 21, 0, 0, 0, time.Local)

	t.Run("FindByUserId", func(t *testing.T) {
		t.Run("正常系_本人のデッキに最新のコードとタグとスプライトをまとめて付けて返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpDeck(db)

			mock.ExpectQuery(selectPattern+ownerPattern+` AND d.archived_at IS NULL ORDER BY d.id DESC LIMIT \$2`).
				WithArgs(uid, 51).
				WillReturnRows(sqlmock.NewRows(mcpDeckColumns).
					AddRow("deck-2", "2026-12-05", false, "リザードン").
					AddRow("deck-1", "2026-11-01", false, "コードの無いデッキ"))
			mock.ExpectQuery(latestCodePattern).
				WithArgs("deck-2", "deck-1", uid).
				WillReturnRows(sqlmock.NewRows([]string{"deck_id", "code"}).
					AddRow("deck-2", "aaaaaa-bbbbbb-cccccc"))
			mock.ExpectQuery(deckTagPattern+` \(\$1,\$2\) ORDER BY deck_tags.position ASC, tags.created_at DESC`).
				WithArgs("deck-2", "deck-1").
				WillReturnRows(sqlmock.NewRows(mcpRecordTagColumns).
					AddRow("deck-2", "tag-1", createdAt, createdAt, uid, "大会用", "", false, "", "").
					// 他人が作ったタグ(保存時の検証が入る前に付けられたものを想定)は出さない
					AddRow("deck-2", "tag-9", createdAt, createdAt, other, "他人のタグ", "", false, "", "").
					// プリセットは誰のものでもないので出す
					AddRow("deck-2", "tag-2", createdAt, createdAt, "", "ACE SPEC", "", true, "acespec", ""))
			mock.ExpectQuery(deckSpritePattern).
				WithArgs("deck-2", "deck-1").
				WillReturnRows(sqlmock.NewRows(append([]string{"deck_id"}, mcpSpriteColumns...)).
					AddRow("deck-2", 1, "0006").
					AddRow("deck-2", 2, "0025"))

			got, err := r.FindByUserId(context.Background(), uid, &entity.McpDeckFilter{Limit: 51})

			require.NoError(t, err)
			require.Equal(t, []*entity.McpDeck{
				{
					ID: "deck-2", CreatedOn: "2026-12-05", Name: "リザードン", LatestDeckCode: "aaaaaa-bbbbbb-cccccc",
					Tags: []string{"大会用", "ACE SPEC"}, PokemonSpriteIds: []string{"0006", "0025"}, PokemonNames: []string{},
				},
				// 付いているものが何も無いデッキは、空文字と空の配列(nil ではない)で返る
				{
					ID: "deck-1", CreatedOn: "2026-11-01", Name: "コードの無いデッキ",
					Tags: []string{}, PokemonSpriteIds: []string{}, PokemonNames: []string{},
				},
			}, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("正常系_アーカイブ済みを含める指定と続きの位置は本人の条件に足す形で付く", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpDeck(db)

			// アーカイブ済みを含めるときは archived_at の条件が付かない。続きは ID がより小さいもの
			mock.ExpectQuery(selectPattern+ownerPattern+` AND d.id < \$2 ORDER BY d.id DESC LIMIT \$3`).
				WithArgs(uid, "deck-5", 10).
				WillReturnRows(sqlmock.NewRows(mcpDeckColumns).AddRow("deck-4", "2026-10-01", true, "前の環境のデッキ"))
			mock.ExpectQuery(latestCodePattern).WithArgs("deck-4", uid).
				WillReturnRows(sqlmock.NewRows([]string{"deck_id", "code"}).AddRow("deck-4", nil))
			mock.ExpectQuery(deckTagPattern).WillReturnRows(sqlmock.NewRows(mcpRecordTagColumns))
			mock.ExpectQuery(deckSpritePattern).WillReturnRows(sqlmock.NewRows(append([]string{"deck_id"}, mcpSpriteColumns...)))

			got, err := r.FindByUserId(context.Background(), uid, &entity.McpDeckFilter{IncludeArchived: true, Limit: 10, Cursor: "deck-5"})

			require.NoError(t, err)
			require.Len(t, got, 1)
			require.True(t, got[0].Archived)
			// コードが未登録(NULL)のバージョンは空文字になる
			require.Empty(t, got[0].LatestDeckCode)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("正常系_デッキが無ければコードもタグも引かない", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpDeck(db)

			mock.ExpectQuery(ownerPattern).WillReturnRows(sqlmock.NewRows(mcpDeckColumns))

			got, err := r.FindByUserId(context.Background(), uid, &entity.McpDeckFilter{Limit: 51})

			require.NoError(t, err)
			require.NotNil(t, got)
			require.Empty(t, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_途中の取得エラーならデッキも返さない", func(t *testing.T) {
			deckRows := func() *sqlmock.Rows {
				return sqlmock.NewRows(mcpDeckColumns).AddRow("deck-1", "2026-11-01", false, "デッキ")
			}

			db, mock := setupSqlmockDB(t)
			mock.ExpectQuery(ownerPattern).WillReturnError(sql.ErrConnDone)
			got, err := NewMcpDeck(db).FindByUserId(context.Background(), uid, &entity.McpDeckFilter{Limit: 51})
			require.ErrorIs(t, err, sql.ErrConnDone)
			require.Nil(t, got)
			require.NoError(t, mock.ExpectationsWereMet())

			db, mock = setupSqlmockDB(t)
			mock.ExpectQuery(ownerPattern).WillReturnRows(deckRows())
			mock.ExpectQuery(latestCodePattern).WillReturnError(sql.ErrConnDone)
			got, err = NewMcpDeck(db).FindByUserId(context.Background(), uid, &entity.McpDeckFilter{Limit: 51})
			require.ErrorIs(t, err, sql.ErrConnDone)
			require.Nil(t, got)
			require.NoError(t, mock.ExpectationsWereMet())

			db, mock = setupSqlmockDB(t)
			mock.ExpectQuery(ownerPattern).WillReturnRows(deckRows())
			mock.ExpectQuery(latestCodePattern).WillReturnRows(sqlmock.NewRows([]string{"deck_id", "code"}))
			mock.ExpectQuery(deckTagPattern).WillReturnError(sql.ErrConnDone)
			got, err = NewMcpDeck(db).FindByUserId(context.Background(), uid, &entity.McpDeckFilter{Limit: 51})
			require.ErrorIs(t, err, sql.ErrConnDone)
			require.Nil(t, got)
			require.NoError(t, mock.ExpectationsWereMet())

			db, mock = setupSqlmockDB(t)
			mock.ExpectQuery(ownerPattern).WillReturnRows(deckRows())
			mock.ExpectQuery(latestCodePattern).WillReturnRows(sqlmock.NewRows([]string{"deck_id", "code"}))
			mock.ExpectQuery(deckTagPattern).WillReturnRows(sqlmock.NewRows(mcpRecordTagColumns))
			mock.ExpectQuery(deckSpritePattern).WillReturnError(sql.ErrConnDone)
			got, err = NewMcpDeck(db).FindByUserId(context.Background(), uid, &entity.McpDeckFilter{Limit: 51})
			require.ErrorIs(t, err, sql.ErrConnDone)
			require.Nil(t, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	})

	t.Run("FindByIdAndUserId", func(t *testing.T) {
		const idPattern = `WHERE d.id = \$1 AND d.user_id = \$2 AND d.deleted_at IS NULL LIMIT \$3`

		t.Run("正常系_IDと持ち主の両方で絞って1件返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpDeck(db)

			// user_id を条件から外すと、デッキの ID を知っているだけで他人のデッキが読める
			mock.ExpectQuery(selectPattern+idPattern).
				WithArgs("deck-1", uid, 1).
				WillReturnRows(sqlmock.NewRows(mcpDeckColumns).AddRow("deck-1", "2026-11-01", true, "リザードン"))
			mock.ExpectQuery(latestCodePattern).WithArgs("deck-1", uid).
				WillReturnRows(sqlmock.NewRows([]string{"deck_id", "code"}).AddRow("deck-1", "aaaaaa-bbbbbb-cccccc"))
			mock.ExpectQuery(deckTagPattern + ` \(\$1\)`).WithArgs("deck-1").
				WillReturnRows(sqlmock.NewRows(mcpRecordTagColumns))
			mock.ExpectQuery(deckSpritePattern).WithArgs("deck-1").
				WillReturnRows(sqlmock.NewRows(append([]string{"deck_id"}, mcpSpriteColumns...)).AddRow("deck-1", 1, "0006"))

			got, err := r.FindByIdAndUserId(context.Background(), "deck-1", uid)

			require.NoError(t, err)
			require.Equal(t, "deck-1", got.ID)
			require.Equal(t, "2026-11-01", got.CreatedOn)
			require.True(t, got.Archived)
			require.Equal(t, "aaaaaa-bbbbbb-cccccc", got.LatestDeckCode)
			require.Equal(t, []string{"0006"}, got.PokemonSpriteIds)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_該当行が無ければ何も引かずに見つからないを返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpDeck(db)

			mock.ExpectQuery(idPattern).WithArgs("deck-other", uid, 1).WillReturnRows(sqlmock.NewRows(mcpDeckColumns))

			got, err := r.FindByIdAndUserId(context.Background(), "deck-other", uid)

			require.ErrorIs(t, err, apperror.ErrRecordNotFound)
			require.Nil(t, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_取得エラーは見つからないに化けさせずそのまま返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpDeck(db)

			mock.ExpectQuery(idPattern).WillReturnError(sql.ErrConnDone)

			_, err := r.FindByIdAndUserId(context.Background(), "deck-1", uid)

			require.ErrorIs(t, err, sql.ErrConnDone)
			require.NotErrorIs(t, err, apperror.ErrRecordNotFound)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	})

	t.Run("FindVersionsByDeckIdAndUserId", func(t *testing.T) {
		const (
			// user_id を条件から外すと、他人が同じデッキへ足したバージョンのコードとメモが出る
			// メモは先頭 2,001 文字(上限 + 1)だけを読み、バージョンは新しい順に 100 件まで
			// (上限なしで読むと、作り込んだデッキ1件で API サーバのメモリを使い切れる。entity/mcp_limit.go)
			versionPattern = `SELECT dc.id AS id, to_char\(dc.created_at, 'YYYY-MM-DD'\) AS created_on, dc.code AS code, LEFT\(dc.memo, 2001\) AS memo ` +
				`FROM deck_codes AS dc WHERE dc.deck_id = \$1 AND dc.user_id = \$2 AND dc.deleted_at IS NULL ` +
				`ORDER BY dc.created_at DESC, dc.updated_at DESC, dc.id DESC LIMIT \$3$`
			versionTagPattern    = `FROM "deck_code_tags" JOIN tags ON tags.id = deck_code_tags.tag_id AND tags.deleted_at IS NULL WHERE deck_code_tags.deck_code_id IN`
			versionSpritePattern = `FROM "deck_code_pokemon_sprites" WHERE deck_code_id IN .* ORDER BY position ASC`
		)

		t.Run("正常系_本人が作ったバージョンを新しい順にタグとスプライトつきで返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpDeck(db)

			mock.ExpectQuery(versionPattern).
				WithArgs("deck-1", uid, 100).
				WillReturnRows(sqlmock.NewRows(mcpDeckVersionColumns).
					AddRow("dc-2", "2026-12-05", "aaaaaa-bbbbbb-cccccc", "ボスの指令を3枚に").
					AddRow("dc-1", "2026-11-01", nil, nil))
			mock.ExpectQuery(versionTagPattern+` \(\$1,\$2\)`).
				WithArgs("dc-2", "dc-1").
				WillReturnRows(sqlmock.NewRows(mcpRecordTagColumns).
					AddRow("dc-2", "tag-1", createdAt, createdAt, uid, "優勝", "", false, "", "").
					AddRow("dc-2", "tag-9", createdAt, createdAt, other, "他人のタグ", "", false, "", "").
					AddRow("dc-1", "tag-2", createdAt, createdAt, "", "ACE SPEC", "", true, "acespec", ""))
			mock.ExpectQuery(versionSpritePattern).
				WithArgs("dc-2", "dc-1").
				WillReturnRows(sqlmock.NewRows(append([]string{"deck_code_id"}, mcpSpriteColumns...)).
					AddRow("dc-2", 1, "0006"))

			got, err := r.FindVersionsByDeckIdAndUserId(context.Background(), "deck-1", uid)

			require.NoError(t, err)
			require.Equal(t, []*entity.McpDeckVersion{
				{
					ID: "dc-2", CreatedOn: "2026-12-05", DeckCode: "aaaaaa-bbbbbb-cccccc", Memo: "ボスの指令を3枚に",
					Tags: []string{"優勝"}, PokemonSpriteIds: []string{"0006"}, PokemonNames: []string{},
				},
				// コードもメモも NULL のバージョンは空文字で返る
				{
					ID: "dc-1", CreatedOn: "2026-11-01",
					Tags: []string{"ACE SPEC"}, PokemonSpriteIds: []string{}, PokemonNames: []string{},
				},
			}, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("正常系_バージョンが無ければ空を返しタグもスプライトも引かない", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpDeck(db)

			mock.ExpectQuery(versionPattern).WillReturnRows(sqlmock.NewRows(mcpDeckVersionColumns))

			got, err := r.FindVersionsByDeckIdAndUserId(context.Background(), "deck-1", uid)

			require.NoError(t, err)
			require.NotNil(t, got)
			require.Empty(t, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_途中の取得エラーをそのまま返す", func(t *testing.T) {
			versionRows := func() *sqlmock.Rows {
				return sqlmock.NewRows(mcpDeckVersionColumns).AddRow("dc-1", "2026-11-01", nil, nil)
			}

			db, mock := setupSqlmockDB(t)
			mock.ExpectQuery(versionPattern).WillReturnError(sql.ErrConnDone)
			_, err := NewMcpDeck(db).FindVersionsByDeckIdAndUserId(context.Background(), "deck-1", uid)
			require.ErrorIs(t, err, sql.ErrConnDone)

			db, mock = setupSqlmockDB(t)
			mock.ExpectQuery(versionPattern).WillReturnRows(versionRows())
			mock.ExpectQuery(versionTagPattern).WillReturnError(sql.ErrConnDone)
			_, err = NewMcpDeck(db).FindVersionsByDeckIdAndUserId(context.Background(), "deck-1", uid)
			require.ErrorIs(t, err, sql.ErrConnDone)

			db, mock = setupSqlmockDB(t)
			mock.ExpectQuery(versionPattern).WillReturnRows(versionRows())
			mock.ExpectQuery(versionTagPattern).WillReturnRows(sqlmock.NewRows(mcpRecordTagColumns))
			mock.ExpectQuery(versionSpritePattern).WillReturnError(sql.ErrConnDone)
			_, err = NewMcpDeck(db).FindVersionsByDeckIdAndUserId(context.Background(), "deck-1", uid)
			require.ErrorIs(t, err, sql.ErrConnDone)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	})

	t.Run("FindNamesByIdsAndUserId", func(t *testing.T) {
		// 他人のデッキと消したデッキの名前は引かない
		const namePattern = `SELECT d.id AS id, d.name AS name FROM decks AS d WHERE d.id IN \(\$1,\$2\) AND d.user_id = \$3 AND d.deleted_at IS NULL`

		t.Run("正常系_本人のデッキの名前だけをIDとの対応で返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpDeck(db)

			mock.ExpectQuery(namePattern).
				WithArgs("deck-1", "deck-other", uid).
				WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("deck-1", "リザードン"))

			got, err := r.FindNamesByIdsAndUserId(context.Background(), []string{"deck-1", "deck-other"}, uid)

			require.NoError(t, err)
			require.Equal(t, map[string]string{"deck-1": "リザードン"}, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("正常系_IDが空なら引かずに空の対応を返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpDeck(db)

			got, err := r.FindNamesByIdsAndUserId(context.Background(), []string{}, uid)

			require.NoError(t, err)
			require.NotNil(t, got)
			require.Empty(t, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_取得エラーをそのまま返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewMcpDeck(db)

			mock.ExpectQuery(`FROM decks AS d`).WillReturnError(sql.ErrConnDone)

			got, err := r.FindNamesByIdsAndUserId(context.Background(), []string{"deck-1"}, uid)

			require.ErrorIs(t, err, sql.ErrConnDone)
			require.Nil(t, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	})
}

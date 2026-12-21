package infrastructure

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// 記録の一覧の絞り込みで選べるデッキ(FindSelectableByUserId)を、実DBで確かめる。
//
// sqlmock では分からないこと: 記録の無いデッキ・対戦の無い記録のデッキも返るか。削除済みのデッキは
// 記録に残っているときだけ返るか。利用中かどうかの判定が記録の一覧の deck_status と揃っているか。
// 記録で使ったデッキが2行にならないか(UNION)。他人のデッキが混ざらないか。
func TestIntegrationDeckFindSelectable(t *testing.T) {
	db := setupIntegrationDB(t, "deck_pokemon_sprites", "matches", "records", "decks")

	const (
		uid   = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		other = "KBp7roRDZobZg1t0OPzFR1kvLeO2"
	)

	exec := func(sql string, args ...any) {
		t.Helper()
		require.NoError(t, db.Exec(sql, args...).Error)
	}

	exec(`INSERT INTO pokemon_sprites (id, name) VALUES ('ud-it-0006', 'リザードン'), ('ud-it-0025', 'ピカチュウ')
		ON CONFLICT (id) DO NOTHING`)

	// du-1 利用中(対戦あり) / du-2 利用中(対戦の無い記録だけ) / du-3 アーカイブ済み / du-4 削除済み(記録あり) /
	// du-5 削除済みの記録でしか使っていない / du-6 記録で使っていない / du-7 他人のデッキ /
	// du-8 アーカイブ済みで記録で使っていない / du-9 削除済みで記録で使っていない
	exec(`INSERT INTO decks (id, created_at, updated_at, deleted_at, archived_at, user_id, name) VALUES
		('du-1', now(), now(), NULL,  NULL,  ?, '対戦ありのデッキ'),
		('du-2', now(), now(), NULL,  NULL,  ?, '対戦なしのデッキ'),
		('du-3', now(), now(), NULL,  now(), ?, 'アーカイブ済みのデッキ'),
		('du-4', now(), now(), now(), NULL,  ?, '削除済みのデッキ'),
		('du-5', now(), now(), NULL,  NULL,  ?, '消した記録のデッキ'),
		('du-6', now(), now(), NULL,  NULL,  ?, '記録の無いデッキ'),
		('du-7', now(), now(), NULL,  NULL,  ?, '他人のデッキ'),
		('du-8', now(), now(), NULL,  now(), ?, '記録の無いアーカイブ済みのデッキ'),
		('du-9', now(), now(), now(), NULL,  ?, '記録の無い削除済みのデッキ')`,
		uid, uid, uid, uid, uid, uid, other, uid, uid)
	exec(`INSERT INTO deck_pokemon_sprites (deck_id, position, pokemon_sprite_id) VALUES
		('du-2', 2, 'ud-it-0025'), ('du-2', 1, 'ud-it-0006'), ('du-3', 1, 'ud-it-0025')`)

	// du-1 は2つの記録で使う(1件にまとまる)。デッキの無い記録(NULL・空)も混ぜる。
	// ru-leg は本人の記録に他人のデッキ(du-7)が付いたもの(2026-09-17 より前は API を直接呼べば付けられた)、
	// ru-gone はデッキの行が無いもの。どちらも候補に出さない
	exec(`INSERT INTO records (id, created_at, updated_at, deleted_at, user_id, official_event_id, tonamel_event_id, unofficial_event_id, deck_id) VALUES
		('ru-1',   now(), now(), NULL,  ?, NULL, '', '', 'du-1'),
		('ru-1b',  now(), now(), NULL,  ?, NULL, '', '', 'du-1'),
		('ru-2',   now(), now(), NULL,  ?, NULL, '', '', 'du-2'),
		('ru-3',   now(), now(), NULL,  ?, NULL, '', '', 'du-3'),
		('ru-4',   now(), now(), NULL,  ?, NULL, '', '', 'du-4'),
		('ru-5',   now(), now(), now(), ?, NULL, '', '', 'du-5'),
		('ru-nil', now(), now(), NULL,  ?, NULL, '', '', NULL),
		('ru-emp', now(), now(), NULL,  ?, NULL, '', '', ''),
		('ru-oth', now(), now(), NULL,  ?, NULL, '', '', 'du-7'),
		('ru-leg', now(), now(), NULL,  ?, NULL, '', '', 'du-7'),
		('ru-gone', now(), now(), NULL, ?, NULL, '', '', 'du-x')`,
		uid, uid, uid, uid, uid, uid, uid, uid, other, uid, uid)
	exec(`INSERT INTO matches (id, created_at, updated_at, record_id, user_id, bo3_flg, qualifying_round_flg, final_tournament_flg, victory_flg)
		VALUES ('mu-1', now(), now(), 'ru-1', ?, false, false, false, true)`, uid)

	decks, err := NewDeck(db).FindSelectableByUserId(context.Background(), uid)
	require.NoError(t, err)

	type row struct {
		id, name string
		archived bool
		sprites  []string
	}
	got := []row{}
	for _, deck := range decks {
		sprites := []string{}
		for _, sprite := range deck.PokemonSprites {
			sprites = append(sprites, sprite.ID)
		}
		got = append(got, row{deck.Id, deck.Name, deck.Archived, sprites})
	}

	// ID の新しい順。記録の無いデッキ(du-5・du-6・du-8)と対戦の無い記録のデッキ(du-2)も返る。
	// 削除済みのデッキは記録に残っている du-4 だけで、アーカイブ済みの側。他人の du-7 は、本人の記録に
	// 付いていても出ない。デッキの行が無い du-x も出ない
	require.Equal(t, []row{
		{"du-8", "記録の無いアーカイブ済みのデッキ", true, []string{}},
		{"du-6", "記録の無いデッキ", false, []string{}},
		{"du-5", "消した記録のデッキ", false, []string{}},
		{"du-4", "削除済みのデッキ", true, []string{}},
		{"du-3", "アーカイブ済みのデッキ", true, []string{"ud-it-0025"}},
		{"du-2", "対戦なしのデッキ", false, []string{"ud-it-0006", "ud-it-0025"}},
		{"du-1", "対戦ありのデッキ", false, []string{}},
	}, got)

	t.Run("正常系_デッキも記録も無ければ空を返す", func(t *testing.T) {
		decks, err := NewDeck(db).FindSelectableByUserId(context.Background(), "no-such-user")
		require.NoError(t, err)
		require.Empty(t, decks)
	})
}

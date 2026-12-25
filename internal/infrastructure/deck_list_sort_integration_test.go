package infrastructure

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

// デッキの一覧の並び(DeckListFilter.Sort)と件数(CountByUserIdWithFilter)を、実DBで確かめる。
//
// sqlmock では分からないこと: 最近使った順で、使っていないデッキが最後に来るか(NULLS LAST)。対戦した日の無い
// 記録が作成日で数えられるか。対戦数が、カードに出す数字(DeckUsageStat の全期間・不戦を除く集計)と同じか。
// 同じ値のデッキどうしが登録の新しい順になるか。カーソルで続きを辿って、抜けも余分も無いか。
// 削除済みの記録・他人の記録が並びに混ざらないか。
func TestIntegrationDeckListSort(t *testing.T) {
	db := setupIntegrationDB(
		t, "deck_tags", "deck_code_tags", "deck_code_pokemon_sprites", "deck_pokemon_sprites", "user_favorite_decks",
		"record_tags", "games", "matches", "records", "deck_codes", "tags", "decks", "official_events",
	)

	const (
		uid   = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		other = "KBp7roRDZobZg1t0OPzFR1kvLeO2"
	)

	exec := func(sql string, args ...any) {
		t.Helper()
		require.NoError(t, db.Exec(sql, args...).Error)
	}

	// 登録日時は1日ずつずらす(同じ値のデッキどうしの順が決まる)。
	//   s-1 最後に使った日 12-10、対戦 3(ほかに不戦勝 1・対戦単位の集計対象外 1)
	//   s-2 お気に入り。最後に使った日 12-20、対戦 1
	//   s-3 対戦した日の無い記録だけ(作成日 12-15)、対戦 0
	//   s-4 使っていない(削除済みの記録と、他人の記録でだけ使われている)
	//   s-5 最後に使った日 12-22(集計対象外の記録)、対戦 3(集計対象外の記録の 4 戦は数えない)
	//   s-6 使っていない
	//   s-7 最後に使った日 12-10(s-1 と同じ日)、対戦 0
	//   s-a アーカイブ済み / s-del 削除済み / s-oth 他人のデッキ
	exec(`INSERT INTO decks (id, created_at, updated_at, deleted_at, archived_at, user_id, name) VALUES
		('s-1',   '2026-10-01 10:00:00.123456', now(), NULL,  NULL,  ?, 'デッキ1'),
		('s-2',   '2026-10-02 10:00', now(), NULL,  NULL,  ?, 'デッキ2'),
		('s-3',   '2026-10-03 10:00', now(), NULL,  NULL,  ?, 'デッキ3'),
		('s-4',   '2026-10-04 10:00', now(), NULL,  NULL,  ?, 'デッキ4'),
		('s-5',   '2026-10-05 10:00', now(), NULL,  NULL,  ?, 'デッキ5'),
		('s-6',   '2026-10-06 10:00', now(), NULL,  NULL,  ?, 'デッキ6'),
		('s-7',   '2026-10-08 10:00', now(), NULL,  NULL,  ?, 'デッキ7'),
		('s-a',   '2026-10-07 10:00', now(), NULL,  now(), ?, '昔のデッキ'),
		('s-del', '2026-10-09 10:00', now(), now(), NULL,  ?, '消したデッキ'),
		('s-oth', '2026-10-10 10:00', now(), NULL,  NULL,  ?, '他人のデッキ')`,
		uid, uid, uid, uid, uid, uid, uid, uid, uid, other)

	exec(`INSERT INTO user_favorite_decks (user_id, deck_id, created_at) VALUES (?, 's-2', now())`, uid)

	exec(`INSERT INTO records (id, created_at, updated_at, deleted_at, user_id, event_date, tonamel_event_id, unofficial_event_id, deck_id, ignore_stats_flg) VALUES
		('sr-1a',   '2026-12-10 20:00', now(), NULL,  ?, '2026-12-10', '', '', 's-1', false),
		('sr-1b',   '2026-11-01 20:00', now(), NULL,  ?, '2026-11-01', '', '', 's-1', false),
		('sr-2',    '2026-12-20 20:00', now(), NULL,  ?, '2026-12-20', '', '', 's-2', false),
		('sr-3',    '2026-12-15 09:00', now(), NULL,  ?, NULL,         '', '', 's-3', false),
		('sr-4del', '2026-12-25 20:00', now(), now(), ?, '2026-12-25', '', '', 's-4', false),
		('sr-4oth', '2026-12-24 20:00', now(), NULL,  ?, '2026-12-24', '', '', 's-4', false),
		('sr-5',    '2026-12-10 21:00', now(), NULL,  ?, '2026-12-10', '', '', 's-5', false),
		('sr-5x',   '2026-12-22 20:00', now(), NULL,  ?, '2026-12-22', '', '', 's-5', true),
		('sr-7',    '2026-12-10 22:00', now(), NULL,  ?, '2026-12-10', '', '', 's-7', false),
		('sr-a',    '2026-12-30 20:00', now(), NULL,  ?, '2026-12-30', '', '', 's-a', false)`,
		uid, uid, uid, uid, uid, other, uid, uid, uid, uid)

	// 対戦。列は (id, 記録, 利用者, 不戦勝, 集計対象外, 削除済み)
	match := func(id string, recordId string, userId string, defaultVictory bool, ignoreStats bool, deleted bool) {
		t.Helper()
		exec(`INSERT INTO matches (id, created_at, updated_at, deleted_at, record_id, user_id, bo3_flg,
				qualifying_round_flg, final_tournament_flg, default_victory_flg, victory_flg, ignore_stats_flg)
			VALUES (?, now(), now(), CASE WHEN ? THEN now() ELSE NULL END, ?, ?, false, false, false, ?, true, ?)`,
			id, deleted, recordId, userId, defaultVictory, ignoreStats)
	}
	// s-1: 数える対戦は 3(sr-1a の 1 と sr-1b の 2)。不戦勝・集計対象外・削除済みは数えない
	match("sm-1a-1", "sr-1a", uid, false, false, false)
	match("sm-1a-2", "sr-1a", uid, true, false, false)
	match("sm-1a-3", "sr-1a", uid, false, true, false)
	match("sm-1a-4", "sr-1a", uid, false, false, true)
	match("sm-1b-1", "sr-1b", uid, false, false, false)
	match("sm-1b-2", "sr-1b", uid, false, false, false)
	// s-2: 1
	match("sm-2-1", "sr-2", uid, false, false, false)
	// s-4: 削除済みの記録と他人の記録の対戦は数えない
	for i := 0; i < 5; i++ {
		match("sm-4del-"+strconv.Itoa(i), "sr-4del", uid, false, false, false)
		match("sm-4oth-"+strconv.Itoa(i), "sr-4oth", other, false, false, false)
	}
	// s-5: 3。集計対象外の記録(sr-5x)の 4 戦は数えない
	for i := 0; i < 3; i++ {
		match("sm-5-"+strconv.Itoa(i), "sr-5", uid, false, false, false)
	}
	for i := 0; i < 4; i++ {
		match("sm-5x-"+strconv.Itoa(i), "sr-5x", uid, false, false, false)
	}
	// s-a: 9
	for i := 0; i < 9; i++ {
		match("sm-a-"+strconv.Itoa(i), "sr-a", uid, false, false, false)
	}

	r := NewDeck(db)
	ctx := context.Background()

	idsOf := func(decks []*entity.Deck) []string {
		ret := []string{}
		for _, deck := range decks {
			ret = append(ret, deck.ID)
		}
		return ret
	}

	// 先頭のページ(カーソルなし)を、全件が収まる件数で取る
	first := func(archived bool, filter *entity.DeckListFilter) []*entity.Deck {
		t.Helper()
		decks, err := r.FindByUserIdWithFilter(ctx, uid, archived, filter, 100, 0, time.Time{})
		require.NoError(t, err)
		return decks
	}

	// limit 件ずつ、返ったデッキの並べ替えの値と登録日時をカーソルにして最後まで辿る。
	// ページごとの ID を返す(お気に入りは先頭のページと本来の位置の2回返る)
	walk := func(sort string, limit int, base entity.DeckListFilter) [][]string {
		t.Helper()

		var pages [][]string
		var cursor *entity.DeckListSortCursor
		for i := 0; i < 20; i++ {
			filter := base
			filter.Sort = sort
			filter.SortCursor = cursor

			decks, err := r.FindByUserIdWithFilter(ctx, uid, false, &filter, limit, 0, time.Time{})
			require.NoError(t, err)
			if len(decks) == 0 {
				return pages
			}

			pages = append(pages, idsOf(decks))
			last := decks[len(decks)-1]
			cursor = &entity.DeckListSortCursor{Value: last.ListSortValue, CreatedAt: last.CreatedAt}
		}

		t.Fatal("カーソルが進まず、一覧が終わらない")
		return nil
	}

	t.Run("正常系_最近使った順は最後に使った日の新しい順で_使っていないデッキは最後", func(t *testing.T) {
		decks := first(false, &entity.DeckListFilter{Sort: entity.DeckListSortRecent})

		// 先頭はお気に入り(s-2)。残りは最後に使った日の新しい順。s-7 と s-1 は同じ日なので登録の新しい順。
		// s-3 は対戦した日の無い記録だけだが、作成日(12-15)で「使った」側に並ぶ。
		// s-5 は集計対象外の記録(12-22)も「使った」に数える。使っていない s-6・s-4 は最後に登録の新しい順
		require.Equal(t, []string{"s-2", "s-5", "s-3", "s-7", "s-1", "s-6", "s-4"}, idsOf(decks))

		values := map[string]string{}
		for _, deck := range decks {
			values[deck.ID] = deck.ListSortValue
		}
		require.Equal(t, map[string]string{
			"s-2": "2026-12-20", "s-5": "2026-12-22", "s-3": "2026-12-15", "s-7": "2026-12-10", "s-1": "2026-12-10",
			"s-6": "", "s-4": "",
		}, values)
	})

	t.Run("正常系_対戦数の多い順はカードに出す対戦数と同じ数で並ぶ", func(t *testing.T) {
		decks := first(false, &entity.DeckListFilter{Sort: entity.DeckListSortMatches})

		// 先頭はお気に入り(s-2)。s-5 と s-1 は同じ 3 戦なので登録の新しい順。対戦の無いデッキは 0 で最後
		require.Equal(t, []string{"s-2", "s-5", "s-1", "s-7", "s-6", "s-4", "s-3"}, idsOf(decks))

		// カードに出す対戦数(全期間・不戦を除く集計)と同じ数であること。集計に出ないデッキは 0
		stat, err := NewDeckUsageStat(db).FindDeckUsageStat(ctx, uid, repository.StatPeriod{}, 0, true)
		require.NoError(t, err)
		counts := map[string]int{}
		for _, usage := range stat.Decks {
			counts[usage.DeckId] = usage.Count
		}
		require.Equal(t, 3, counts["s-1"])
		for _, deck := range decks {
			require.Equal(t, strconv.Itoa(counts[deck.ID]), deck.ListSortValue, deck.ID)
		}
	})

	t.Run("正常系_並びを指定してもカーソルで最後まで辿れる", func(t *testing.T) {
		// お気に入り(s-2)は先頭のページと本来の位置の2回返る(登録の新しい順と同じ。画面が取得済みを除く)。
		// それ以外は、どのデッキも1回ずつ、並びどおりに返る
		require.Equal(t,
			[][]string{{"s-2", "s-5"}, {"s-2", "s-3"}, {"s-7", "s-1"}, {"s-6", "s-4"}},
			walk(entity.DeckListSortRecent, 2, entity.DeckListFilter{}),
		)
		require.Equal(t,
			[][]string{{"s-2", "s-5"}, {"s-1", "s-2"}, {"s-7", "s-6"}, {"s-4", "s-3"}},
			walk(entity.DeckListSortMatches, 2, entity.DeckListFilter{}),
		)
	})

	t.Run("正常系_並びは絞り込みと一緒に効く", func(t *testing.T) {
		used := entity.DeckListFilter{UsageStatus: entity.DeckListUsageStatusUsed}
		require.Equal(t,
			[][]string{{"s-2", "s-5", "s-3"}, {"s-7", "s-1"}},
			// 先頭のページのお気に入りは本来の位置(2番目)でも返るが、同じページの中なので1回だけ
			walk(entity.DeckListSortRecent, 3, used),
		)

		unused := entity.DeckListFilter{UsageStatus: entity.DeckListUsageStatusUnused}
		require.Equal(t, [][]string{{"s-6", "s-4"}}, walk(entity.DeckListSortRecent, 3, unused))
		require.Equal(t, [][]string{{"s-6", "s-4"}}, walk(entity.DeckListSortMatches, 3, unused))
	})

	t.Run("正常系_アーカイブ済みの一覧も並べ替えられる", func(t *testing.T) {
		decks := first(true, &entity.DeckListFilter{Sort: entity.DeckListSortMatches})
		require.Equal(t, []string{"s-a"}, idsOf(decks))
		require.Equal(t, "9", decks[0].ListSortValue)

		decks = first(true, &entity.DeckListFilter{Sort: entity.DeckListSortRecent})
		require.Equal(t, []string{"s-a"}, idsOf(decks))
		require.Equal(t, "2026-12-30", decks[0].ListSortValue)
	})

	t.Run("正常系_並びを指定しなければ登録の新しい順のままで_並べ替えの値は空", func(t *testing.T) {
		decks := first(false, nil)
		require.Equal(t, []string{"s-2", "s-7", "s-6", "s-5", "s-4", "s-3", "s-1"}, idsOf(decks))
		for _, deck := range decks {
			require.Empty(t, deck.ListSortValue)
		}
	})

	t.Run("正常系_件数は条件に当たる本人のデッキの数で_並びとカーソルに関係しない", func(t *testing.T) {
		count := func(archived bool, filter *entity.DeckListFilter) int {
			t.Helper()
			n, err := r.CountByUserIdWithFilter(ctx, uid, archived, filter)
			require.NoError(t, err)
			return n
		}

		// 削除済み(s-del)・他人のデッキ(s-oth)は数えない
		require.Equal(t, 7, count(false, nil))
		require.Equal(t, 1, count(true, nil))
		require.Equal(t, 5, count(false, &entity.DeckListFilter{UsageStatus: entity.DeckListUsageStatusUsed}))
		require.Equal(t, 2, count(false, &entity.DeckListFilter{UsageStatus: entity.DeckListUsageStatusUnused}))
		require.Equal(t, 1, count(false, &entity.DeckListFilter{Keywords: []string{"デッキ5"}}))
		require.Equal(t, 0, count(false, &entity.DeckListFilter{Keywords: []string{"他人"}}))

		// 並びと、続きのカーソルを付けても同じ
		require.Equal(t, 7, count(false, &entity.DeckListFilter{
			Sort:       entity.DeckListSortMatches,
			SortCursor: &entity.DeckListSortCursor{Value: "0", CreatedAt: time.Date(2026, 10, 5, 0, 0, 0, 0, time.Local)},
		}))
	})

	// 使用デッキの選択肢(FindAll)。利用中のデッキだけを、お気に入りを先頭にして返す
	t.Run("正常系_選択肢は並びを指定しなければ登録の新しい順", func(t *testing.T) {
		decks, err := r.FindAll(ctx, uid, "")
		require.NoError(t, err)
		require.Equal(t, []string{"s-2", "s-7", "s-6", "s-5", "s-4", "s-3", "s-1"}, idsOf(decks))
	})

	t.Run("正常系_選択肢の最近使った順は_使った日と登録した日の新しいほうで並ぶ", func(t *testing.T) {
		// 登録したばかりでまだ使っていないデッキ(12-18 登録)。一覧の最近使った順では最後だが、
		// 選択肢では登録した日で比べて上に出る(登録してすぐ記録を付けるときに、いちばん下にしない)
		exec(`INSERT INTO decks (id, created_at, updated_at, deleted_at, archived_at, user_id, name)
			VALUES ('s-new', '2026-12-18 10:00', now(), NULL, NULL, ?, '登録したばかり')`, uid)
		t.Cleanup(func() { exec(`DELETE FROM decks WHERE id = 's-new'`) })

		decks, err := r.FindAll(ctx, uid, entity.DeckAllSortActivity)
		require.NoError(t, err)

		// 先頭はお気に入り(s-2)。s-5(12-22 に使った)→ s-new(12-18 に登録)→ s-3(12-15)→
		// s-7・s-1(どちらも 12-10 に使った。登録の新しい順)→ 使っていない s-6(10-06 登録)・s-4(10-04 登録)。
		// アーカイブ済み(s-a)・削除済み(s-del)・他人のデッキ(s-oth)は返さない
		require.Equal(t, []string{"s-2", "s-5", "s-new", "s-3", "s-7", "s-1", "s-6", "s-4"}, idsOf(decks))

		// 最後に使った日も返す(選択肢の行に出す)。一覧の最近使った順と同じ値で、使っていなければ空
		lastUsed := map[string]string{}
		for _, deck := range decks {
			lastUsed[deck.ID] = deck.ListSortValue
		}
		recentValues := map[string]string{}
		for _, deck := range first(false, &entity.DeckListFilter{Sort: entity.DeckListSortRecent}) {
			recentValues[deck.ID] = deck.ListSortValue
		}
		require.Equal(t, recentValues, lastUsed)
		require.Equal(t, "2026-12-22", lastUsed["s-5"])
		require.Equal(t, "", lastUsed["s-new"])

		// 並びを指定しない取得では入らない
		plain, err := r.FindAll(ctx, uid, "")
		require.NoError(t, err)
		for _, deck := range plain {
			require.Equal(t, "", deck.ListSortValue, deck.ID)
		}

		// 一覧の最近使った順では、使っていないデッキは最後(登録の新しい順)
		require.Equal(t,
			[]string{"s-2", "s-5", "s-3", "s-7", "s-1", "s-new", "s-6", "s-4"},
			idsOf(first(false, &entity.DeckListFilter{Sort: entity.DeckListSortRecent})),
		)
	})

	// ここから先はお気に入りを外した状態(先頭への繰り上げが無い、並びそのもの)で確かめる
	t.Run("正常系_お気に入りが無ければ1件ずつでも並びどおりに辿れる", func(t *testing.T) {
		exec(`DELETE FROM user_favorite_decks WHERE user_id = ?`, uid)

		// 同じ値のデッキ(s-7 と s-1、s-5 と s-1 など)の間でページが切れても、抜けも余分も無い
		require.Equal(t,
			[][]string{{"s-5"}, {"s-2"}, {"s-3"}, {"s-7"}, {"s-1"}, {"s-6"}, {"s-4"}},
			walk(entity.DeckListSortRecent, 1, entity.DeckListFilter{}),
		)
		require.Equal(t,
			[][]string{{"s-5"}, {"s-1"}, {"s-2"}, {"s-7"}, {"s-6"}, {"s-4"}, {"s-3"}},
			walk(entity.DeckListSortMatches, 1, entity.DeckListFilter{}),
		)
	})

	t.Run("異常系_知らない並びと_並びに合わないカーソルの値はエラーにする", func(t *testing.T) {
		_, err := r.FindByUserIdWithFilter(ctx, uid, false, &entity.DeckListFilter{Sort: "name"}, 10, 0, time.Time{})
		require.Error(t, err)

		at := time.Date(2026, 10, 5, 0, 0, 0, 0, time.Local)
		_, err = r.FindByUserIdWithFilter(ctx, uid, false, &entity.DeckListFilter{
			Sort: entity.DeckListSortMatches, SortCursor: &entity.DeckListSortCursor{Value: "2026-12-10", CreatedAt: at},
		}, 10, 0, time.Time{})
		require.Error(t, err)

		_, err = r.FindByUserIdWithFilter(ctx, uid, false, &entity.DeckListFilter{
			Sort: entity.DeckListSortRecent, SortCursor: &entity.DeckListSortCursor{Value: "3", CreatedAt: at},
		}, 10, 0, time.Time{})
		require.Error(t, err)
	})
}

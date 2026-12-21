package infrastructure

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

// MCP の成績の推移(get_stats_trend)・イベントでの絞り込み(event_type / event_category)・
// 相手デッキ別の先攻後攻・メモの語での検索(memo_query)を、実DBで確かめる。
//
// sqlmock では分からないこと: DATE_TRUNC の週が月曜始まりで、日本時間の暦日のまま区切られるか。
// イベントの条件が、環境の例外イベントの OR と正しく AND で組み合わさるか。ILIKE のエスケープが
// PostgreSQL で効くか。集計の問い合わせ(4 種類)すべてに絞り込みが付いているか。
func TestIntegrationMcpStatFilters(t *testing.T) {
	db := setupIntegrationDB(
		t, "match_tags", "match_pokemon_sprites", "games", "record_tags", "matches", "records", "tags",
		"deck_pokemon_sprites", "deck_codes", "decks", "unofficial_events", "tonamel_events", "official_events",
	)

	const (
		uid   = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		other = "KBp7roRDZobZg1t0OPzFR1kvLeO2"
	)

	exec := func(sql string, args ...any) {
		t.Helper()
		require.NoError(t, db.Exec(sql, args...).Error)
	}

	// 公式イベント(シティリーグとジムイベント)
	exec(`INSERT INTO official_events (id, title, address, date, type_id, type_name) VALUES
		(9401, 'シティリーグ シーズン2', '東京都', '2026-10-10', 2, 'シティリーグ'),
		(9402, 'ジムバトル', '東京都', '2026-11-03', 4, 'ジムイベント')`)

	exec(`INSERT INTO decks (id, created_at, updated_at, user_id, name) VALUES
		('deck-sf1', now(), now(), ?, 'デッキ1'), ('deck-sf2', now(), now(), ?, 'デッキ2')`, uid, uid)

	// 記録。2026-11-30 と 12-07 は月曜、12-06 は日曜(週の境目)
	exec(`INSERT INTO records (id, created_at, updated_at, deleted_at, user_id, event_date, official_event_id, tonamel_event_id, unofficial_event_id, deck_id, ignore_stats_flg) VALUES
		('rec-sf1',    now(), now(), NULL,  ?, '2026-10-10', 9401, '',         '',      'deck-sf1', false),
		('rec-sf2',    now(), now(), NULL,  ?, '2026-11-03', 9402, '',         '',      'deck-sf1', false),
		('rec-sf3',    now(), now(), NULL,  ?, '2026-11-30', NULL, 'tn000001', '',      'deck-sf2', false),
		('rec-sf4',    now(), now(), NULL,  ?, '2026-12-06', NULL, '',         'ue-sf1', NULL,      false),
		('rec-sf5',    now(), now(), NULL,  ?, '2026-12-07', NULL, NULL,       NULL,    'deck-sf1', false),
		('rec-sf-ign', now(), now(), NULL,  ?, '2026-11-10', 9401, '',         '',      'deck-sf1', true),
		('rec-sf-nod', now(), now(), NULL,  ?, NULL,         NULL, '',         '',      'deck-sf1', false),
		('rec-sf-del', now(), now(), now(), ?, '2026-11-11', 9401, '',         '',      'deck-sf1', false),
		('rec-sf-oth', now(), now(), NULL,  ?, '2026-11-05', 9401, '',         '',      '',         false)`,
		uid, uid, uid, uid, uid, uid, uid, uid, other)

	// 対戦。引き分けは BO3 だけ(制約)。mat-sf7 は不戦勝
	exec(`INSERT INTO matches (id, created_at, updated_at, record_id, user_id, bo3_flg, qualifying_round_flg, final_tournament_flg,
	                           default_victory_flg, victory_flg, draw_flg, opponents_deck_info, memo, position) VALUES
		('mat-sf1',  now(), now(), 'rec-sf1',    ?, false, false, false, false, true,  false, 'ドラパルトex', '',                  1),
		('mat-sf2',  now(), now(), 'rec-sf1',    ?, true,  false, false, false, false, false, 'ドラパルトex', '手札事故で負け',    2),
		('mat-sf3',  now(), now(), 'rec-sf2',    ?, false, false, false, false, true,  false, 'ドラパルトex', NULL,                1),
		('mat-sf4',  now(), now(), 'rec-sf2',    ?, true,  false, false, false, false, true,  'サーナイトex', '',                  2),
		('mat-sf5',  now(), now(), 'rec-sf3',    ?, false, false, false, false, false, false, 'ドラパルトex', '',                  1),
		('mat-sf6',  now(), now(), 'rec-sf4',    ?, false, false, false, false, true,  false, 'サーナイトex', '',                  1),
		('mat-sf7',  now(), now(), 'rec-sf4',    ?, false, false, false, true,  true,  false, '',             '',                  2),
		('mat-sf8',  now(), now(), 'rec-sf5',    ?, false, false, false, false, true,  false, 'ドラパルトex', 'JIKO 100%_勝ち',    1),
		('mat-sf9',  now(), now(), 'rec-sf-ign', ?, false, false, false, false, true,  false, 'ドラパルトex', '事故',              1),
		('mat-sf10', now(), now(), 'rec-sf-nod', ?, false, false, false, false, true,  false, 'ドラパルトex', '',                  1),
		('mat-sf11', now(), now(), 'rec-sf-del', ?, false, false, false, false, true,  false, 'ドラパルトex', '事故',              1),
		('mat-sfo',  now(), now(), 'rec-sf-oth', ?, false, false, false, false, true,  false, 'ドラパルトex', '事故',              1)`,
		uid, uid, uid, uid, uid, uid, uid, uid, uid, uid, uid, other)

	// ゲーム。gm-sf8 は先攻後攻を入れていない(NULL)。gm-sf1x は、本人の対戦に他人が足したゲーム
	exec(`INSERT INTO games (id, created_at, updated_at, deleted_at, match_id, user_id, go_first, winning_flg, memo) VALUES
		('gm-sf1',  now(), now(), NULL,  'mat-sf1', ?, true,  true,  ''),
		('gm-sf1x', now(), now(), NULL,  'mat-sf1', ?, NULL,  NULL,  '事故'),
		('gm-sf2a', now(), now(), NULL,  'mat-sf2', ?, true,  false, ''),
		('gm-sf2b', now(), now(), NULL,  'mat-sf2', ?, false, true,  ''),
		('gm-sf2c', now(), now(), NULL,  'mat-sf2', ?, true,  false, ''),
		('gm-sf2d', now(), now(), now(), 'mat-sf2', ?, true,  true,  '消したゲームの事故'),
		('gm-sf3',  now(), now(), NULL,  'mat-sf3', ?, false, true,  ''),
		('gm-sf4a', now(), now(), NULL,  'mat-sf4', ?, true,  true,  'サイド落ちの事故'),
		('gm-sf4b', now(), now(), NULL,  'mat-sf4', ?, false, false, ''),
		('gm-sf5',  now(), now(), NULL,  'mat-sf5', ?, false, false, ''),
		('gm-sf8',  now(), now(), NULL,  'mat-sf8', ?, NULL,  true,  ''),
		('gm-sfo',  now(), now(), NULL,  'mat-sfo', ?, true,  true,  '')`,
		uid, other, uid, uid, uid, uid, uid, uid, uid, uid, uid, other)

	u := usecase.NewMcp(
		NewMcpRecord(db), NewMcpDeck(db), NewMcpMatch(db), NewMatch(db), NewPokemonSpriteName(db),
		NewUserStat(db), NewDeckUsageStat(db), NewOpponentDeckUsageStat(db), NewUserStatHistory(db),
		NewEnvironment(db), NewOfficialEventEnvironment(db), NewChampionshipSeries(db),
		NewUserGym(db), NewOfficialEvent(db),
		usecase.NewDesignation(NewDesignation(db), NewDesignationStats(db), NewChampionshipSeries(db), NewUserPlayer(db)),
		NewUser(db), NewUserPlayer(db),
		// カードリストは使わない(このテストは成績の絞り込みだけを見る)
		NewDeckCard("http://127.0.0.1:0"),
	)

	ctx := context.Background()
	day := func(year int, month time.Month, d int) time.Time {
		return time.Date(year, month, d, 0, 0, 0, 0, time.Local)
	}

	t.Run("全体の成績をイベントの種類と種別で絞れる", func(t *testing.T) {
		tests := []struct {
			name    string
			filter  entity.McpStatFilter
			records int
			matches int
			wins    int
			losses  int
		}{
			// 集計から外した記録・削除した記録・他人の記録は、どの条件でも入らない
			{"絞らない", entity.McpStatFilter{}, 6, 9, 6, 2},
			{"公式イベント", entity.McpStatFilter{EventType: entity.McpEventTypeOfficial}, 2, 4, 2, 1},
			{"Tonamel", entity.McpStatFilter{EventType: entity.McpEventTypeTonamel}, 1, 1, 0, 1},
			{"自分で作ったイベント", entity.McpStatFilter{EventType: entity.McpEventTypeUnofficial}, 1, 2, 2, 0},
			{"自分で作ったイベントで不戦を除く", entity.McpStatFilter{EventType: entity.McpEventTypeUnofficial, ExcludeDefaultMatches: true}, 1, 1, 1, 0},
			{"シティリーグ", entity.McpStatFilter{EventCategory: "シティリーグ"}, 1, 2, 1, 1},
			{"ジムイベント", entity.McpStatFilter{EventCategory: "ジムイベント"}, 1, 2, 1, 0},
			{"公式イベントでシティリーグ", entity.McpStatFilter{EventType: entity.McpEventTypeOfficial, EventCategory: "シティリーグ"}, 1, 2, 1, 1},
			{"記録の無い種別", entity.McpStatFilter{EventCategory: "大型大会"}, 0, 0, 0, 0},
			// 期間との組み合わせは、両方に当てはまる記録だけ
			{"11月の公式イベント", entity.McpStatFilter{YearMonth: "2026-11", EventType: entity.McpEventTypeOfficial}, 1, 2, 1, 0},
			{"11月のシティリーグ", entity.McpStatFilter{YearMonth: "2026-11", EventCategory: "シティリーグ"}, 0, 0, 0, 0},
			{"12/7の週のTonamel", entity.McpStatFilter{Week: "2026-12-09", EventType: entity.McpEventTypeTonamel}, 0, 0, 0, 0},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				stat, err := u.GetOverallStats(ctx, uid, &tt.filter)

				require.NoError(t, err)
				require.Equal(t, tt.records, stat.TotalRecords, "記録の数")
				require.Equal(t, tt.matches, stat.TotalMatches, "対戦の数")
				require.Equal(t, tt.wins, stat.Wins, "勝ち")
				require.Equal(t, tt.losses, stat.Losses, "負け")
			})
		}
	})

	// 環境の例外イベントは「期間内 OR 例外イベント」の形になる。イベントの条件がその外側に AND で
	// 付いていないと、例外イベントの記録が、イベントの条件に合わなくても入ってしまう。
	t.Run("イベントの条件は期間の例外イベントのORの外側にANDで付く", func(t *testing.T) {
		period := repository.StatPeriod{
			From: day(2026, 11, 1), To: day(2026, 12, 1),
			BaseFrom: day(2026, 10, 1), BaseTo: day(2027, 1, 1),
			IncludeOfficialEventIds: []uint{9401},
		}

		// 絞らなければ、11 月の記録(rec-sf2・rec-sf3)と例外イベントの記録(rec-sf1)で 5 対戦
		stat, err := NewUserStat(db).FindUserStat(ctx, uid, period, 0, false)
		require.NoError(t, err)
		require.Equal(t, 5, stat.TotalMatches)
		require.Equal(t, 3, stat.TotalRecords)

		period.Event = repository.StatEventFilter{Type: entity.McpEventTypeTonamel}
		stat, err = NewUserStat(db).FindUserStat(ctx, uid, period, 0, false)
		require.NoError(t, err)
		require.Equal(t, 1, stat.TotalMatches)
		require.Equal(t, 1, stat.TotalRecords)

		period.Event = repository.StatEventFilter{OfficialEventCategory: "ジムイベント"}
		stat, err = NewUserStat(db).FindUserStat(ctx, uid, period, 0, false)
		require.NoError(t, err)
		require.Equal(t, 2, stat.TotalMatches)
		require.Equal(t, 1, stat.TotalRecords)
	})

	t.Run("使用デッキ別の成績をデッキで絞っても値は絞らないときの同じ行と一致する", func(t *testing.T) {
		all, err := u.GetDeckStats(ctx, uid, &entity.McpStatFilter{}, "")
		require.NoError(t, err)
		require.Len(t, all.Decks, 2)

		for _, want := range all.Decks {
			got, err := u.GetDeckStats(ctx, uid, &entity.McpStatFilter{}, want.DeckId)

			require.NoError(t, err)
			require.Equal(t, all.TotalMatches, got.TotalMatches)
			require.Equal(t, []*entity.DeckUsage{want}, got.Decks)
		}
	})

	t.Run("使用デッキ別の成績をイベントで絞れる", func(t *testing.T) {
		stats, err := u.GetDeckStats(ctx, uid, &entity.McpStatFilter{EventCategory: "シティリーグ"}, "")

		require.NoError(t, err)
		require.Equal(t, 2, stats.TotalMatches)
		require.Len(t, stats.Decks, 1)
		deck := stats.Decks[0]
		require.Equal(t, "deck-sf1", deck.DeckId)
		require.Equal(t, "デッキ1", deck.Name)
		require.Equal(t, 2, deck.Count)
		require.Equal(t, 1, deck.Wins)
		// 先攻 3 ゲーム(1 勝)、後攻 2 ゲーム(1 勝)。削除したゲームは数えない。先攻後攻を入れていない
		// ゲーム(gm-sf1x)は後攻に数える(相手デッキ別の先攻後攻も、これと同じ数え方にしてある)
		require.Equal(t, 3, deck.GoFirstCount)
		require.Equal(t, 1, deck.GoFirstWins)
		require.Equal(t, 2, deck.GoSecondCount)
		require.Equal(t, 1, deck.GoSecondWins)

		stats, err = u.GetDeckStats(ctx, uid, &entity.McpStatFilter{EventType: entity.McpEventTypeTonamel}, "")
		require.NoError(t, err)
		require.Equal(t, 1, stats.TotalMatches)
		require.Len(t, stats.Decks, 1)
		require.Equal(t, "deck-sf2", stats.Decks[0].DeckId)

		// デッキを設定していない記録しか無い種類では、行が無い(対戦 0 のデッキの行も出さない)
		stats, err = u.GetDeckStats(ctx, uid, &entity.McpStatFilter{EventType: entity.McpEventTypeUnofficial}, "")
		require.NoError(t, err)
		require.Zero(t, stats.TotalMatches)
		require.Empty(t, stats.Decks)
	})

	turns := func(firstGames, firstWins, secondGames, secondWins int) *entity.OpponentDeckTurns {
		return &entity.OpponentDeckTurns{GoFirstCount: firstGames, GoFirstWins: firstWins, GoSecondCount: secondGames, GoSecondWins: secondWins}
	}

	t.Run("相手デッキ別の成績に先攻と後攻のゲームの成績が入る", func(t *testing.T) {
		stats, err := u.GetOpponentDeckStats(ctx, uid, &entity.McpStatFilter{}, "", 0)

		require.NoError(t, err)
		require.Equal(t, 8, stats.TotalMatches)
		require.Len(t, stats.Decks, 2)

		dragapult := stats.Decks[0]
		require.Equal(t, "ドラパルトex", dragapult.DeckInfo)
		require.Equal(t, 6, dragapult.Count)
		require.Equal(t, 4, dragapult.Wins)
		require.Equal(t, 2, dragapult.Losses)
		// 先攻: gm-sf1(勝)・gm-sf2a(負)・gm-sf2c(負)。後攻: gm-sf2b(勝)・gm-sf3(勝)・gm-sf5(負)と、
		// 先攻後攻を入れていない gm-sf8・gm-sf1x(使用デッキ別と同じく後攻に数え、勝ちには数えない)。
		// 削除した gm-sf2d は数えない。ゲームの無い対戦(mat-sf10)は対戦にだけ数える
		require.Equal(t, turns(3, 1, 5, 2), dragapult.Turns)

		gardevoir := stats.Decks[1]
		require.Equal(t, "サーナイトex", gardevoir.DeckInfo)
		require.Equal(t, 2, gardevoir.Count)
		require.Equal(t, 1, gardevoir.Wins)
		require.Equal(t, 0, gardevoir.Losses)
		require.Equal(t, turns(1, 1, 1, 0), gardevoir.Turns)
	})

	t.Run("相手デッキ別の成績をイベントとデッキで絞ると先攻後攻もその対戦だけになる", func(t *testing.T) {
		stats, err := u.GetOpponentDeckStats(ctx, uid, &entity.McpStatFilter{EventCategory: "シティリーグ"}, "", 0)
		require.NoError(t, err)
		require.Equal(t, 2, stats.TotalMatches)
		require.Len(t, stats.Decks, 1)
		require.Equal(t, turns(3, 1, 2, 1), stats.Decks[0].Turns)

		stats, err = u.GetOpponentDeckStats(ctx, uid, &entity.McpStatFilter{EventType: entity.McpEventTypeTonamel}, "deck-sf2", 0)
		require.NoError(t, err)
		require.Equal(t, 1, stats.TotalMatches)
		require.Equal(t, turns(0, 0, 1, 0), stats.Decks[0].Turns)

		// 条件に合う対戦が無ければ、ゲームを数える問い合わせまで進まずに空で返る
		stats, err = u.GetOpponentDeckStats(ctx, uid, &entity.McpStatFilter{EventCategory: "大型大会"}, "", 0)
		require.NoError(t, err)
		require.Zero(t, stats.TotalMatches)
		require.Empty(t, stats.Decks)
	})

	t.Run("画面向けの相手デッキ別の集計は先攻後攻を数えない", func(t *testing.T) {
		stat, err := NewOpponentDeckUsageStat(db).FindOpponentDeckUsageStat(ctx, uid, repository.StatPeriod{}, "", 0, false)

		require.NoError(t, err)
		require.Len(t, stat.Decks, 2)
		require.Nil(t, stat.Decks[0].Turns)
		require.Nil(t, stat.Decks[1].Turns)
	})

	type bucket struct {
		start   time.Time
		matches int
		wins    int
		losses  int
	}
	trend := func(t *testing.T, filter entity.McpStatsTrendFilter) []bucket {
		t.Helper()

		found, err := u.GetStatsTrend(ctx, uid, &filter)
		require.NoError(t, err)

		buckets := make([]bucket, 0, len(found))
		for _, b := range found {
			buckets = append(buckets, bucket{b.Start, b.TotalMatches, b.Wins, b.Losses})
		}

		return buckets
	}

	t.Run("成績の推移を月ごとに返し対戦の無い月も0で返す", func(t *testing.T) {
		got := trend(t, entity.McpStatsTrendFilter{Unit: entity.McpStatsTrendUnitMonth, From: day(2026, 9, 1), To: day(2027, 1, 1)})

		// 11/30 の記録は 11 月、12/6・12/7 の記録は 12 月。対戦した日の無い記録はどの月にも入らない
		require.Equal(t, []bucket{
			{day(2026, 9, 1), 0, 0, 0},
			{day(2026, 10, 1), 2, 1, 1},
			{day(2026, 11, 1), 3, 1, 1},
			{day(2026, 12, 1), 3, 3, 0},
		}, got)
	})

	// 期間を付けずに呼ばれても、対戦した日の無い記録(区切りを決められない)で失敗しない。
	// MCP からは必ず期間が付くので届かないが、口としては期間なしでも呼べる。
	t.Run("成績の推移は期間なしで呼んでも対戦した日の無い記録で失敗しない", func(t *testing.T) {
		found, err := NewUserStatHistory(db).FindUserStatTrend(ctx, uid, entity.McpStatsTrendUnitMonth, repository.StatPeriod{}, "", false)
		require.NoError(t, err)

		got := make([]bucket, 0, len(found))
		for _, b := range found {
			got = append(got, bucket{b.Start, b.TotalMatches, b.Wins, b.Losses})
		}

		// 対戦した日の無い記録の対戦(mat-sf10)は、どの月にも入らない
		require.Equal(t, []bucket{
			{day(2026, 10, 1), 2, 1, 1},
			{day(2026, 11, 1), 3, 1, 1},
			{day(2026, 12, 1), 3, 3, 0},
		}, got)
	})

	t.Run("成績の推移を週ごとに返し週は月曜に始まり日曜に終わる", func(t *testing.T) {
		got := trend(t, entity.McpStatsTrendFilter{Unit: entity.McpStatsTrendUnitWeek, From: day(2026, 11, 23), To: day(2026, 12, 14)})

		// 11/30(月)と 12/6(日)は同じ週、12/7(月)は次の週
		require.Equal(t, []bucket{
			{day(2026, 11, 23), 0, 0, 0},
			{day(2026, 11, 30), 3, 2, 1},
			{day(2026, 12, 7), 1, 1, 0},
		}, got)
	})

	t.Run("成績の推移をデッキとイベントと不戦の除外で絞れる", func(t *testing.T) {
		from, to := day(2026, 10, 1), day(2027, 1, 1)
		month := entity.McpStatsTrendUnitMonth

		require.Equal(t, []bucket{
			{day(2026, 10, 1), 2, 1, 1},
			{day(2026, 11, 1), 2, 1, 0},
			{day(2026, 12, 1), 1, 1, 0},
		}, trend(t, entity.McpStatsTrendFilter{Unit: month, From: from, To: to, DeckId: "deck-sf1"}))

		require.Equal(t, []bucket{
			{day(2026, 10, 1), 2, 1, 1},
			{day(2026, 11, 1), 0, 0, 0},
			{day(2026, 12, 1), 0, 0, 0},
		}, trend(t, entity.McpStatsTrendFilter{Unit: month, From: from, To: to, EventCategory: "シティリーグ"}))

		require.Equal(t, []bucket{
			{day(2026, 10, 1), 0, 0, 0},
			{day(2026, 11, 1), 0, 0, 0},
			{day(2026, 12, 1), 1, 1, 0},
		}, trend(t, entity.McpStatsTrendFilter{Unit: month, From: from, To: to, EventType: entity.McpEventTypeUnofficial, ExcludeDefaultMatches: true}))

		// 範囲の外の月は、対戦があっても返さない
		require.Equal(t, []bucket{
			{day(2026, 11, 1), 3, 1, 1},
		}, trend(t, entity.McpStatsTrendFilter{Unit: month, From: day(2026, 11, 1), To: day(2026, 12, 1)}))
	})

	t.Run("成績の推移の合計は同じ期間の全体の成績と一致する", func(t *testing.T) {
		total := 0
		for _, b := range trend(t, entity.McpStatsTrendFilter{Unit: entity.McpStatsTrendUnitMonth, From: day(2026, 11, 1), To: day(2026, 12, 1)}) {
			total += b.matches
		}

		stat, err := u.GetOverallStats(ctx, uid, &entity.McpStatFilter{YearMonth: "2026-11"})
		require.NoError(t, err)
		require.Equal(t, stat.TotalMatches, total)
	})

	matchIds := func(t *testing.T, filter entity.McpMatchFilter) []string {
		t.Helper()

		filter.Limit = 30
		list, next, err := u.ListMatches(ctx, uid, &filter)
		require.NoError(t, err)
		require.Nil(t, next)

		ids := make([]string, 0, len(list.Hits))
		for _, hit := range list.Hits {
			ids = append(ids, hit.Match.ID)
		}

		return ids
	}

	t.Run("対戦をメモに含まれる語で探せる", func(t *testing.T) {
		// 対戦のメモ(mat-sf2)・ゲームのメモ(mat-sf4)のどちらでも当たる。集計から外した記録の対戦
		// (mat-sf9)も、対戦の検索には出る。他人が足したゲームのメモ(mat-sf1)・削除したゲームのメモ・
		// 削除した記録の対戦(mat-sf11)・他人の対戦(mat-sfo)は当たらない
		require.Equal(t, []string{"mat-sf9", "mat-sf4", "mat-sf2"}, matchIds(t, entity.McpMatchFilter{MemoQuery: "事故"}))

		// 削除したゲームのメモにしか無い語では当たらない(mat-sf2 は対戦のメモの「事故」で当たっているだけ)
		require.Empty(t, matchIds(t, entity.McpMatchFilter{MemoQuery: "消したゲーム"}))

		// 大文字と小文字は区別しない
		require.Equal(t, []string{"mat-sf8"}, matchIds(t, entity.McpMatchFilter{MemoQuery: "jiko"}))

		// LIKE の記号は文字として探す(エスケープしないと % はどのメモにも当たる)
		require.Equal(t, []string{"mat-sf8"}, matchIds(t, entity.McpMatchFilter{MemoQuery: "%"}))
		require.Equal(t, []string{"mat-sf8"}, matchIds(t, entity.McpMatchFilter{MemoQuery: "_"}))
		require.Equal(t, []string{"mat-sf8"}, matchIds(t, entity.McpMatchFilter{MemoQuery: "100%_勝"}))
		require.Empty(t, matchIds(t, entity.McpMatchFilter{MemoQuery: `\`}))

		// ほかの条件と組み合わせられる
		require.Equal(t, []string{"mat-sf2"}, matchIds(t, entity.McpMatchFilter{MemoQuery: "事故", Result: string(entity.MatchResultLose)}))
		require.Equal(t, []string{"mat-sf4"}, matchIds(t, entity.McpMatchFilter{MemoQuery: "事故", EventCategory: "ジムイベント"}))
		require.Empty(t, matchIds(t, entity.McpMatchFilter{MemoQuery: "見つからない語"}))
	})

	t.Run("対戦と記録を公式イベントの種別で絞れる", func(t *testing.T) {
		require.Equal(t, []string{"mat-sf9", "mat-sf1", "mat-sf2"}, matchIds(t, entity.McpMatchFilter{EventCategory: "シティリーグ"}))
		require.Equal(t, []string{"mat-sf3", "mat-sf4"}, matchIds(t, entity.McpMatchFilter{EventCategory: "ジムイベント"}))
		require.Empty(t, matchIds(t, entity.McpMatchFilter{EventCategory: "大型大会"}))

		recordIds := func(category string) []string {
			records, _, err := u.ListRecords(ctx, uid, &entity.McpRecordFilter{EventCategory: category, Limit: 20})
			require.NoError(t, err)

			ids := make([]string, 0, len(records))
			for _, record := range records {
				ids = append(ids, record.ID)
			}

			return ids
		}

		require.Equal(t, []string{"rec-sf-ign", "rec-sf1"}, recordIds("シティリーグ"))
		require.Equal(t, []string{"rec-sf2"}, recordIds("ジムイベント"))
		require.Empty(t, recordIds("その他"))
	})

	// ほかの検証の件数を変えないよう、表記のゆれを確かめるための記録と対戦は、最後に足す。
	t.Run("対戦を表記のゆれがあっても探せる", func(t *testing.T) {
		exec(`INSERT INTO records (id, created_at, updated_at, deleted_at, user_id, event_date, official_event_id, tonamel_event_id, unofficial_event_id, deck_id, ignore_stats_flg) VALUES
			('rec-sf-fold', now(), now(), NULL, ?, '2026-01-05', NULL, '', '', 'deck-sf1', false)`, uid)
		// mat-sff1 は空白と全角の英字、mat-sff2 はひらがなと全角の空白と全角の記号で保存されている
		exec(`INSERT INTO matches (id, created_at, updated_at, record_id, user_id, bo3_flg, qualifying_round_flg, final_tournament_flg,
		                           default_victory_flg, victory_flg, draw_flg, opponents_deck_info, memo, position) VALUES
			('mat-sff1', now(), now(), 'rec-sf-fold', ?, false, false, false, false, true, false, 'リザードン ｅｘ',       'ボスの指令 を引けず',   1),
			('mat-sff2', now(), now(), 'rec-sf-fold', ?, false, false, false, false, true, false, 'りざーどん　ＥＸ（悪）', 'ＡＣＥ　ＳＰＥＣ１００％', 2)`,
			uid, uid)
		exec(`INSERT INTO games (id, created_at, updated_at, match_id, user_id, go_first, winning_flg, memo) VALUES
			('gm-sff1', now(), now(), 'mat-sff1', ?, true, true, 'さいど おちが ひどい')`, uid)

		// 相手のデッキ。探す語と保存された表記の、空白・全角半角・ひらがなカタカナ・大文字小文字が違っても当たる
		for _, query := range []string{"リザードンex", "リザードン ex", "リザードンｅｘ", "りざーどんEX", "リザードン　ＥＸ", "りざ ーどん"} {
			require.Equal(t, []string{"mat-sff1", "mat-sff2"}, matchIds(t, entity.McpMatchFilter{OpponentDeck: query}), query)
		}
		require.Equal(t, []string{"mat-sff2"}, matchIds(t, entity.McpMatchFilter{OpponentDeck: "ex(悪)"}))
		require.Equal(t, []string{"mat-sff2"}, matchIds(t, entity.McpMatchFilter{OpponentDeck: "EX （悪）"}))

		// これまでどおりの表記でも、これまでどおり当たる(寄せても、当たっていたものは外れない)
		require.Contains(t, matchIds(t, entity.McpMatchFilter{OpponentDeck: "ドラパルトex"}), "mat-sf1")
		require.Contains(t, matchIds(t, entity.McpMatchFilter{OpponentDeck: "どらぱると ｅｘ"}), "mat-sf1")
		require.NotContains(t, matchIds(t, entity.McpMatchFilter{OpponentDeck: "ドラパルトex"}), "mat-sff1")

		// メモの語。対戦のメモでも、ゲームのメモでも同じ
		require.Equal(t, []string{"mat-sff1"}, matchIds(t, entity.McpMatchFilter{MemoQuery: "ボスの指令を引けず"}))
		require.Equal(t, []string{"mat-sff1"}, matchIds(t, entity.McpMatchFilter{MemoQuery: "ぼすの指令"}))
		require.Equal(t, []string{"mat-sff2"}, matchIds(t, entity.McpMatchFilter{MemoQuery: "ace spec"}))
		require.Equal(t, []string{"mat-sff2"}, matchIds(t, entity.McpMatchFilter{MemoQuery: "SPEC100%"}))
		require.Equal(t, []string{"mat-sff1"}, matchIds(t, entity.McpMatchFilter{MemoQuery: "サイドオチガヒドイ"}))
		// 漢字とかなの違いは寄せない
		require.Empty(t, matchIds(t, entity.McpMatchFilter{MemoQuery: "サイドオチガ酷い"}))

		// 全角の ％ も、探す語の % は文字として探す(どのメモにも当たる、にはならない)
		require.Equal(t, []string{"mat-sf8", "mat-sff2"}, matchIds(t, entity.McpMatchFilter{MemoQuery: "％"}))

		// 空白だけの語は絞り込まない(寄せると何も残らない)
		require.Len(t, matchIds(t, entity.McpMatchFilter{OpponentDeck: "　"}), len(matchIds(t, entity.McpMatchFilter{})))
	})
}

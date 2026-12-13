package infrastructure

import (
	"context"
	"database/sql"
	"regexp"
	"strconv"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

func setup4OpponentDeckUsageStatInfrastructure() (repository.OpponentDeckUsageStatInterface, sqlmock.Sqlmock, error) {
	mockDB, mock, err := sqlmock.New()
	if err != nil {
		return nil, nil, err
	}

	db, err := gorm.Open(
		postgres.New(postgres.Config{
			Conn: mockDB,
		}),
		&gorm.Config{},
	)
	if err != nil {
		return nil, nil, err
	}

	return NewOpponentDeckUsageStat(db), mock, nil
}

// opponentMatchesLimit は、対戦を読む問い合わせの LIMIT に渡る値(上限を超えたかを知るために1件多い)。
const opponentMatchesLimit = entity.OpponentDeckUsageStatMaxMatches + 1

// opponentMatchesSQL は、対戦を読む問い合わせの全文を返す。where は絞り込みの条件、limitArg は
// LIMIT のプレースホルダの番号。対戦は新しい順で返り、実装が古い順へ戻すので、モックの行は新しい順に並べる。
func opponentMatchesSQL(where string, limitArg int) string {
	return `WITH matched AS MATERIALIZED (` +
		`SELECT matches.id AS match_id, matches.opponents_deck_info AS deck_info, matches.victory_flg AS victory_flg, matches.draw_flg AS draw_flg, ` +
		`records.event_date AS event_date, records.created_at AS record_created_at, matches.position AS position, matches.created_at AS match_created_at ` +
		`FROM "matches" JOIN records ON matches.record_id = records.id WHERE ` + where + `) ` +
		`SELECT match_id, deck_info, victory_flg, draw_flg FROM matched ` +
		`ORDER BY event_date DESC, record_created_at DESC, position DESC, match_created_at DESC, match_id DESC LIMIT $` + strconv.Itoa(limitArg)
}

func TestOpponentDeckUsageStatInfrastructure(t *testing.T) {
	for scenario, fn := range map[string]func(t *testing.T){
		"SameDeckInfoDifferentSpritesAreTreatedAsDifferentDecks": test_OpponentDeckUsageStatInfrastructure_SameDeckInfoDifferentSpritesAreTreatedAsDifferentDecks,
		"SameDeckInfoSameSpritesAreAggregated":                   test_OpponentDeckUsageStatInfrastructure_SameDeckInfoSameSpritesAreAggregated,
		"NoMatches":                                              test_OpponentDeckUsageStatInfrastructure_NoMatches,
		"FilterByDeckIdUsesRecordsDeckId":                        test_OpponentDeckUsageStatInfrastructure_FilterByDeckIdUsesRecordsDeckId,
		"ExcludesDefaultMatches":                                 test_OpponentDeckUsageStatInfrastructure_ExcludesDefaultMatches,
		"MatchResultsKeepChronologicalSeqAcrossDecks":            test_OpponentDeckUsageStatInfrastructure_MatchResultsKeepChronologicalSeqAcrossDecks,
		"TruncatesToNewestMatchesOverLimit":                      test_OpponentDeckUsageStatInfrastructure_TruncatesToNewestMatchesOverLimit,
		"NotTruncatedAtExactlyLimit":                             test_OpponentDeckUsageStatInfrastructure_NotTruncatedAtExactlyLimit,
		"WithTurnsCountsGamesPerOpponentDeck":                    test_OpponentDeckUsageStatInfrastructure_WithTurnsCountsGamesPerOpponentDeck,
		"WithTurnsNoMatchesSkipsGames":                           test_OpponentDeckUsageStatInfrastructure_WithTurnsNoMatchesSkipsGames,
		"WithTurnsGamesErrorIsReturned":                          test_OpponentDeckUsageStatInfrastructure_WithTurnsGamesErrorIsReturned,
	} {
		t.Run(scenario, func(t *testing.T) {
			fn(t)
		})
	}
}

func test_OpponentDeckUsageStatInfrastructure_SameDeckInfoDifferentSpritesAreTreatedAsDifferentDecks(t *testing.T) {
	i, mock, err := setup4OpponentDeckUsageStatInfrastructure()
	require.NoError(t, err)

	userId := "user-01"

	matchRows := sqlmock.NewRows([]string{"match_id", "deck_info", "victory_flg"}).
		AddRow("match-02", "リザードンex", false).
		AddRow("match-01", "リザードンex", true)

	mock.ExpectQuery(regexp.QuoteMeta(opponentMatchesSQL(
		`records.user_id = $1 AND records.deleted_at IS NULL AND records.ignore_stats_flg = false AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false AND matches.opponents_deck_info != ''`, 2,
	))).WithArgs(userId, opponentMatchesLimit).WillReturnRows(matchRows)

	spriteRows := sqlmock.NewRows([]string{"match_id", "position", "pokemon_sprite_id"}).
		AddRow("match-01", 1, "0006").
		AddRow("match-02", 1, "0025")

	mock.ExpectQuery(regexp.QuoteMeta(
		`SELECT * FROM "match_pokemon_sprites" WHERE match_id IN ($1,$2) ORDER BY position ASC`,
	)).WithArgs("match-01", "match-02").WillReturnRows(spriteRows)

	stat, err := i.FindOpponentDeckUsageStat(context.Background(), userId, repository.StatPeriod{}, "", 0, false)

	require.NoError(t, err)
	require.Equal(t, 2, stat.TotalMatches)
	// デッキ名は同じだがスプライトが異なるため、2件の別デッキとして集計される
	require.Len(t, stat.Decks, 2)
	for _, d := range stat.Decks {
		require.Equal(t, "リザードンex", d.DeckInfo)
		require.Equal(t, 1, d.Count)
	}
}

func test_OpponentDeckUsageStatInfrastructure_SameDeckInfoSameSpritesAreAggregated(t *testing.T) {
	i, mock, err := setup4OpponentDeckUsageStatInfrastructure()
	require.NoError(t, err)

	userId := "user-02"

	matchRows := sqlmock.NewRows([]string{"match_id", "deck_info", "victory_flg"}).
		AddRow("match-02", "リザードンex", false).
		AddRow("match-01", "リザードンex", true)

	mock.ExpectQuery(regexp.QuoteMeta(opponentMatchesSQL(
		`records.user_id = $1 AND records.deleted_at IS NULL AND records.ignore_stats_flg = false AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false AND matches.opponents_deck_info != ''`, 2,
	))).WithArgs(userId, opponentMatchesLimit).WillReturnRows(matchRows)

	spriteRows := sqlmock.NewRows([]string{"match_id", "position", "pokemon_sprite_id"}).
		AddRow("match-01", 1, "0006").
		AddRow("match-02", 1, "0006")

	mock.ExpectQuery(regexp.QuoteMeta(
		`SELECT * FROM "match_pokemon_sprites" WHERE match_id IN ($1,$2) ORDER BY position ASC`,
	)).WithArgs("match-01", "match-02").WillReturnRows(spriteRows)

	stat, err := i.FindOpponentDeckUsageStat(context.Background(), userId, repository.StatPeriod{}, "", 0, false)

	require.NoError(t, err)
	require.Equal(t, 2, stat.TotalMatches)
	// デッキ名・スプライト構成が同じなので1件に集計される
	require.Len(t, stat.Decks, 1)
	require.Equal(t, "リザードンex", stat.Decks[0].DeckInfo)
	require.Equal(t, 2, stat.Decks[0].Count)
	require.Equal(t, 1, stat.Decks[0].Wins)
	require.Equal(t, 1, stat.Decks[0].Losses)
	require.InDelta(t, 0.5, stat.Decks[0].WinRate, 0.0001)
	// 画面向けの集計は先攻・後攻を数えない(ゲームを引く問い合わせを EXPECT していない)。
	require.Nil(t, stat.Decks[0].Turns)
}

func test_OpponentDeckUsageStatInfrastructure_NoMatches(t *testing.T) {
	i, mock, err := setup4OpponentDeckUsageStatInfrastructure()
	require.NoError(t, err)

	userId := "user-03"

	matchRows := sqlmock.NewRows([]string{"match_id", "deck_info", "victory_flg"})

	mock.ExpectQuery(regexp.QuoteMeta(opponentMatchesSQL(
		`records.user_id = $1 AND records.deleted_at IS NULL AND records.ignore_stats_flg = false AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false AND matches.opponents_deck_info != ''`, 2,
	))).WithArgs(userId, opponentMatchesLimit).WillReturnRows(matchRows)

	stat, err := i.FindOpponentDeckUsageStat(context.Background(), userId, repository.StatPeriod{}, "", 0, false)

	require.NoError(t, err)
	require.Equal(t, 0, stat.TotalMatches)
	require.Empty(t, stat.Decks)
}

// 「自分のデッキ」セレクタは records.deck_id を基準に選択肢を作っているため（deck_usage_stat.go参照）、
// deck_id 絞り込みも records.deck_id を使う必要がある。
// matches.deck_id はマッチ作成時点の値のまま更新されないため、記録編集後のデッキ変更やアーカイブ済みデッキ選択時に
// records.deck_id とズレて対戦相手デッキが見つからなくなる不具合の再発防止テスト。
func test_OpponentDeckUsageStatInfrastructure_FilterByDeckIdUsesRecordsDeckId(t *testing.T) {
	i, mock, err := setup4OpponentDeckUsageStatInfrastructure()
	require.NoError(t, err)

	userId := "user-04"
	deckId := "deck-01"

	matchRows := sqlmock.NewRows([]string{"match_id", "deck_info", "victory_flg"}).
		AddRow("match-01", "リザードンex", true)

	mock.ExpectQuery(regexp.QuoteMeta(opponentMatchesSQL(
		`(records.user_id = $1 AND records.deleted_at IS NULL AND records.ignore_stats_flg = false AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false AND matches.opponents_deck_info != '') AND records.deck_id = $2`, 3,
	))).WithArgs(userId, deckId, opponentMatchesLimit).WillReturnRows(matchRows)

	spriteRows := sqlmock.NewRows([]string{"match_id", "position", "pokemon_sprite_id"}).
		AddRow("match-01", 1, "0006")

	mock.ExpectQuery(regexp.QuoteMeta(
		`SELECT * FROM "match_pokemon_sprites" WHERE match_id IN ($1) ORDER BY position ASC`,
	)).WithArgs("match-01").WillReturnRows(spriteRows)

	stat, err := i.FindOpponentDeckUsageStat(context.Background(), userId, repository.StatPeriod{}, deckId, 0, false)

	require.NoError(t, err)
	require.Equal(t, 1, stat.TotalMatches)
	require.Len(t, stat.Decks, 1)
	require.NoError(t, mock.ExpectationsWereMet())
}

// 不戦勝/不戦敗の除外を指定すると、対戦の抽出に条件が付くことを検証する。
// 入力画面は不戦を選ぶと相手デッキ名を消すため通常は空で外れるが、それに頼らない。
func test_OpponentDeckUsageStatInfrastructure_ExcludesDefaultMatches(t *testing.T) {
	i, mock, err := setup4OpponentDeckUsageStatInfrastructure()
	require.NoError(t, err)

	userId := "user-01"

	matchRows := sqlmock.NewRows([]string{"match_id", "deck_info", "victory_flg"}).
		AddRow("match-01", "リザードンex", true)

	mock.ExpectQuery(`SELECT matches\.id AS match_id.*FROM "matches".*matches\.default_victory_flg = false AND matches\.default_defeat_flg = false`).
		WithArgs(userId, opponentMatchesLimit).
		WillReturnRows(matchRows)

	mock.ExpectQuery(regexp.QuoteMeta(
		`SELECT * FROM "match_pokemon_sprites" WHERE match_id IN ($1) ORDER BY position ASC`,
	)).WithArgs("match-01").WillReturnRows(
		sqlmock.NewRows([]string{"match_id", "position", "pokemon_sprite_id"}),
	)

	stat, err := i.FindOpponentDeckUsageStat(context.Background(), userId, repository.StatPeriod{}, "", 0, true)

	require.NoError(t, err)
	require.Equal(t, 1, stat.TotalMatches)
	require.Len(t, stat.Decks, 1)
	require.NoError(t, mock.ExpectationsWereMet())
}

// 対戦ごとの勝敗は、行をまたいだ通し番号(古い順)と勝ち/負け/引き分けを持つ。
// 表記ゆれで割れた行を利用側でまとめ直しても、対戦の順番を復元できること。
func test_OpponentDeckUsageStatInfrastructure_MatchResultsKeepChronologicalSeqAcrossDecks(t *testing.T) {
	i, mock, err := setup4OpponentDeckUsageStatInfrastructure()
	require.NoError(t, err)

	userId := "user-seq"

	matchRows := sqlmock.NewRows([]string{"match_id", "deck_info", "victory_flg", "draw_flg"}).
		AddRow("match-04", "リザードンex", true, false).
		AddRow("match-03", "リザードンex", false, true).
		AddRow("match-02", "リザードン", true, false).
		AddRow("match-01", "リザードンex", false, false)

	mock.ExpectQuery(regexp.QuoteMeta(opponentMatchesSQL(
		`records.user_id = $1 AND records.deleted_at IS NULL AND records.ignore_stats_flg = false AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false AND matches.opponents_deck_info != ''`, 2,
	))).WithArgs(userId, opponentMatchesLimit).WillReturnRows(matchRows)

	spriteRows := sqlmock.NewRows([]string{"match_id", "position", "pokemon_sprite_id"}).
		AddRow("match-01", 1, "0006").
		AddRow("match-02", 1, "0006").
		AddRow("match-03", 1, "0006").
		AddRow("match-04", 1, "0006")

	mock.ExpectQuery(regexp.QuoteMeta(
		`SELECT * FROM "match_pokemon_sprites" WHERE match_id IN ($1,$2,$3,$4) ORDER BY position ASC`,
	)).WithArgs("match-01", "match-02", "match-03", "match-04").WillReturnRows(spriteRows)

	stat, err := i.FindOpponentDeckUsageStat(context.Background(), userId, repository.StatPeriod{}, "", 0, false)

	require.NoError(t, err)
	require.Len(t, stat.Decks, 2)

	results := map[string][]entity.OpponentDeckMatchResult{}
	for _, d := range stat.Decks {
		for _, r := range d.MatchResults {
			results[d.DeckInfo] = append(results[d.DeckInfo], *r)
		}
	}
	require.Equal(t, []entity.OpponentDeckMatchResult{
		{Seq: 0, Result: entity.OpponentDeckMatchResultLoss},
		{Seq: 2, Result: entity.OpponentDeckMatchResultDraw},
		{Seq: 3, Result: entity.OpponentDeckMatchResultWin},
	}, results["リザードンex"])
	require.Equal(t, []entity.OpponentDeckMatchResult{
		{Seq: 1, Result: entity.OpponentDeckMatchResultWin},
	}, results["リザードン"])
}

// 上限を小さくしたリポジトリを作る(上限そのものの 10000 件をモックで並べないため)。
func setup4OpponentDeckUsageStatInfrastructureWithLimit(maxMatches int) (*OpponentDeckUsageStat, sqlmock.Sqlmock, error) {
	i, mock, err := setup4OpponentDeckUsageStatInfrastructure()
	if err != nil {
		return nil, nil, err
	}

	impl := i.(*OpponentDeckUsageStat)
	impl.maxMatches = maxMatches

	return impl, mock, nil
}

// 条件に合う対戦が上限を超えていたら、新しいほうから上限の数だけで集計し、打ち切ったことを返す。
// 上限が無いと、対戦を大量に作り込んだ利用者の集計1回が、対戦の数だけメモリを使う。
func test_OpponentDeckUsageStatInfrastructure_TruncatesToNewestMatchesOverLimit(t *testing.T) {
	i, mock, err := setup4OpponentDeckUsageStatInfrastructureWithLimit(3)
	require.NoError(t, err)

	userId := "user-many"

	// 上限 3 に対して、DB は 1 件多い 4 件(新しい順)を返す。いちばん古い match-02 は集計に入らない。
	matchRows := sqlmock.NewRows([]string{"match_id", "deck_info", "victory_flg", "draw_flg"}).
		AddRow("match-05", "リザードンex", true, false).
		AddRow("match-04", "ドラパルトex", false, false).
		AddRow("match-03", "リザードンex", false, true).
		AddRow("match-02", "古いデッキ", true, false)

	mock.ExpectQuery(regexp.QuoteMeta(opponentMatchesSQL(
		`records.user_id = $1 AND records.deleted_at IS NULL AND records.ignore_stats_flg = false AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false AND matches.opponents_deck_info != ''`, 2,
	))).WithArgs(userId, 4).WillReturnRows(matchRows)

	// スプライトを読むのも、集計に入る3件ぶんだけ(古い順)。
	mock.ExpectQuery(regexp.QuoteMeta(
		`SELECT * FROM "match_pokemon_sprites" WHERE match_id IN ($1,$2,$3) ORDER BY position ASC`,
	)).WithArgs("match-03", "match-04", "match-05").WillReturnRows(
		sqlmock.NewRows([]string{"match_id", "position", "pokemon_sprite_id"}),
	)

	stat, err := i.FindOpponentDeckUsageStat(context.Background(), userId, repository.StatPeriod{}, "", 0, false)

	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
	require.True(t, stat.Truncated)
	require.Equal(t, 3, stat.TotalMatches)
	require.Len(t, stat.Decks, 2)

	// 対戦の多い順。通し番号は、集計に入った対戦の中での古い順。
	require.Equal(t, "リザードンex", stat.Decks[0].DeckInfo)
	require.Equal(t, 2, stat.Decks[0].Count)
	require.Equal(t, []*entity.OpponentDeckMatchResult{
		{Seq: 0, Result: entity.OpponentDeckMatchResultDraw},
		{Seq: 2, Result: entity.OpponentDeckMatchResultWin},
	}, stat.Decks[0].MatchResults)
	require.Equal(t, "ドラパルトex", stat.Decks[1].DeckInfo)
	require.Equal(t, []*entity.OpponentDeckMatchResult{
		{Seq: 1, Result: entity.OpponentDeckMatchResultLoss},
	}, stat.Decks[1].MatchResults)
}

// ちょうど上限の数なら、打ち切りにはならない(1件多く読んで、超えたときだけ印を立てる)。
func test_OpponentDeckUsageStatInfrastructure_NotTruncatedAtExactlyLimit(t *testing.T) {
	i, mock, err := setup4OpponentDeckUsageStatInfrastructureWithLimit(3)
	require.NoError(t, err)

	userId := "user-exact"

	matchRows := sqlmock.NewRows([]string{"match_id", "deck_info", "victory_flg", "draw_flg"}).
		AddRow("match-03", "リザードンex", true, false).
		AddRow("match-02", "リザードンex", false, false).
		AddRow("match-01", "リザードンex", true, false)

	mock.ExpectQuery(regexp.QuoteMeta(opponentMatchesSQL(
		`records.user_id = $1 AND records.deleted_at IS NULL AND records.ignore_stats_flg = false AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false AND matches.opponents_deck_info != ''`, 2,
	))).WithArgs(userId, 4).WillReturnRows(matchRows)

	mock.ExpectQuery(regexp.QuoteMeta(
		`SELECT * FROM "match_pokemon_sprites" WHERE match_id IN ($1,$2,$3) ORDER BY position ASC`,
	)).WithArgs("match-01", "match-02", "match-03").WillReturnRows(
		sqlmock.NewRows([]string{"match_id", "position", "pokemon_sprite_id"}),
	)

	stat, err := i.FindOpponentDeckUsageStat(context.Background(), userId, repository.StatPeriod{}, "", 0, false)

	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
	require.False(t, stat.Truncated)
	require.Equal(t, 3, stat.TotalMatches)
}

// opponentTurnsSQL は、対戦ごとに先攻・後攻のゲームを数える問い合わせの全文を返す。
func opponentTurnsSQL(matchIdArgs string) string {
	return `SELECT games.match_id AS match_id, COUNT(games.id) AS game_count, ` +
		`SUM(CASE WHEN games.go_first THEN 1 ELSE 0 END) AS go_first_count, ` +
		`SUM(CASE WHEN games.go_first AND games.winning_flg THEN 1 ELSE 0 END) AS go_first_wins, ` +
		`SUM(CASE WHEN games.go_first = false AND games.winning_flg THEN 1 ELSE 0 END) AS go_second_wins ` +
		`FROM "games" WHERE games.match_id IN (` + matchIdArgs + `) AND games.deleted_at IS NULL GROUP BY "games"."match_id"`
}

// 先攻・後攻のゲームの成績は MCP の get_opponent_deck_stats だけが使う。対戦ごとに数えたものを、
// 相手デッキ(デッキ名とスプライトの組)の行へ足し込む。
func test_OpponentDeckUsageStatInfrastructure_WithTurnsCountsGamesPerOpponentDeck(t *testing.T) {
	i, mock, err := setup4OpponentDeckUsageStatInfrastructure()
	require.NoError(t, err)

	userId := "user-turns-01"

	matchRows := sqlmock.NewRows([]string{"match_id", "deck_info", "victory_flg"}).
		AddRow("match-04", "ゲームなし", true).
		AddRow("match-03", "ドラパルトex", false).
		AddRow("match-02", "リザードンex", false).
		AddRow("match-01", "リザードンex", true)

	mock.ExpectQuery(regexp.QuoteMeta(opponentMatchesSQL(
		`records.user_id = $1 AND records.deleted_at IS NULL AND records.ignore_stats_flg = false AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false AND matches.opponents_deck_info != ''`, 2,
	))).WithArgs(userId, opponentMatchesLimit).WillReturnRows(matchRows)

	mock.ExpectQuery(regexp.QuoteMeta(
		`SELECT * FROM "match_pokemon_sprites" WHERE match_id IN ($1,$2,$3,$4) ORDER BY position ASC`,
	)).WithArgs("match-01", "match-02", "match-03", "match-04").
		WillReturnRows(sqlmock.NewRows([]string{"match_id", "position", "pokemon_sprite_id"}))

	// match-01: 3ゲーム(先攻2・うち勝ち1、後攻1・勝ち1)。match-02: 2ゲーム(先攻0、後攻2・勝ち0)。
	// match-03: 1ゲーム(先攻1・勝ち0)。match-04 はゲームが記録されていないので行が返らない。
	mock.ExpectQuery(regexp.QuoteMeta(opponentTurnsSQL(`$1,$2,$3,$4`))).
		WithArgs("match-01", "match-02", "match-03", "match-04").
		WillReturnRows(sqlmock.NewRows([]string{"match_id", "game_count", "go_first_count", "go_first_wins", "go_second_wins"}).
			AddRow("match-01", 3, 2, 1, 1).
			AddRow("match-02", 2, 0, 0, 0).
			AddRow("match-03", 1, 1, 0, 0),
		)

	stat, err := i.FindOpponentDeckUsageStatWithTurns(context.Background(), userId, repository.StatPeriod{}, "", 0, false)

	require.NoError(t, err)
	require.Len(t, stat.Decks, 3)

	byName := map[string]*entity.OpponentDeckUsage{}
	for _, d := range stat.Decks {
		byName[d.DeckInfo] = d
	}

	// 同じ相手デッキの2対戦(match-01・match-02)のゲームを足し合わせる。後攻の数はゲーム数−先攻。
	require.Equal(t, &entity.OpponentDeckTurns{GoFirstCount: 2, GoFirstWins: 1, GoSecondCount: 3, GoSecondWins: 1}, byName["リザードンex"].Turns)
	require.Equal(t, &entity.OpponentDeckTurns{GoFirstCount: 1}, byName["ドラパルトex"].Turns)
	// ゲームが記録されていない対戦だけの相手デッキは、nil ではなく 0 件で返す(数えたうえで 0)。
	require.Equal(t, &entity.OpponentDeckTurns{}, byName["ゲームなし"].Turns)

	// 対戦の勝敗の集計は、先攻・後攻を数えても変わらない。
	require.Equal(t, 2, byName["リザードンex"].Count)
	require.Equal(t, 1, byName["リザードンex"].Wins)
	require.NoError(t, mock.ExpectationsWereMet())
}

func test_OpponentDeckUsageStatInfrastructure_WithTurnsNoMatchesSkipsGames(t *testing.T) {
	i, mock, err := setup4OpponentDeckUsageStatInfrastructure()
	require.NoError(t, err)

	userId := "user-turns-02"

	mock.ExpectQuery(regexp.QuoteMeta(opponentMatchesSQL(
		`records.user_id = $1 AND records.deleted_at IS NULL AND records.ignore_stats_flg = false AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false AND matches.opponents_deck_info != ''`, 2,
	))).WithArgs(userId, opponentMatchesLimit).WillReturnRows(sqlmock.NewRows([]string{"match_id", "deck_info", "victory_flg"}))

	// 対戦が無ければ、スプライトもゲームも引かない(EXPECT していない問い合わせが出れば sqlmock が落とす)。
	stat, err := i.FindOpponentDeckUsageStatWithTurns(context.Background(), userId, repository.StatPeriod{}, "", 0, false)

	require.NoError(t, err)
	require.Equal(t, 0, stat.TotalMatches)
	require.Empty(t, stat.Decks)
	require.NoError(t, mock.ExpectationsWereMet())
}

func test_OpponentDeckUsageStatInfrastructure_WithTurnsGamesErrorIsReturned(t *testing.T) {
	i, mock, err := setup4OpponentDeckUsageStatInfrastructure()
	require.NoError(t, err)

	userId := "user-turns-03"

	mock.ExpectQuery(regexp.QuoteMeta(opponentMatchesSQL(
		`records.user_id = $1 AND records.deleted_at IS NULL AND records.ignore_stats_flg = false AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false AND matches.opponents_deck_info != ''`, 2,
	))).WithArgs(userId, opponentMatchesLimit).
		WillReturnRows(sqlmock.NewRows([]string{"match_id", "deck_info", "victory_flg"}).AddRow("match-01", "リザードンex", true))

	mock.ExpectQuery(regexp.QuoteMeta(
		`SELECT * FROM "match_pokemon_sprites" WHERE match_id IN ($1) ORDER BY position ASC`,
	)).WithArgs("match-01").WillReturnRows(sqlmock.NewRows([]string{"match_id", "position", "pokemon_sprite_id"}))

	mock.ExpectQuery(regexp.QuoteMeta(opponentTurnsSQL(`$1`))).WithArgs("match-01").WillReturnError(sql.ErrConnDone)

	// ゲームを数えられなかったら、先攻・後攻だけ 0 にした集計を返さずに失敗にする。
	stat, err := i.FindOpponentDeckUsageStatWithTurns(context.Background(), userId, repository.StatPeriod{}, "", 0, false)

	require.ErrorIs(t, err, sql.ErrConnDone)
	require.Nil(t, stat)
	require.NoError(t, mock.ExpectationsWereMet())
}

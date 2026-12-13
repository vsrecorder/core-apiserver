package infrastructure

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

// 対戦単位の集計対象外(matches.ignore_stats_flg)が、実DBのスキーマと噛み合い、
// 個人の戦績・勝率推移・デッキ使用率・バージョン別の成績・相手デッキ分布・相手デッキの候補の
// どれからも外れることを確かめる。記録そのもの(記録数)は数え続ける。
func TestIntegrationMatchIgnoreStats(t *testing.T) {
	db := setupIntegrationDB(t, "games", "match_pokemon_sprites", "matches", "records", "decks")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	const deckId = "deck-match-ignore"
	const deckCodeId = "dc-match-ignore"
	const recordId = "rec-match-ignore"

	now := time.Now().Local().Truncate(time.Microsecond)
	eventDate := time.Date(2026, 7, 15, 0, 0, 0, 0, time.Local)
	fromDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)
	toDate := fromDate.AddDate(0, 1, 0)
	period := repository.StatPeriod{From: fromDate, To: toDate, BaseFrom: fromDate, BaseTo: toDate}

	require.NoError(t, db.Create(&model.Deck{
		ID: deckId, CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "テストデッキ",
	}).Error)
	require.NoError(t, db.Create(&model.Record{
		ID: recordId, CreatedAt: now, UpdatedAt: now, UserId: uid, DeckId: deckId, DeckCodeId: deckCodeId,
		EventDate: eventDate, RegulationId: entity.RegulationIdStandard,
	}).Error)

	createMatch := func(matchId string, victory bool, opponentsDeckInfo string, ignoreStats bool) {
		t.Helper()

		require.NoError(t, db.Create(&model.Match{
			ID: matchId, CreatedAt: now, UpdatedAt: now, RecordId: recordId, UserId: uid,
			DeckId: deckId, VictoryFlg: victory, OpponentsDeckInfo: opponentsDeckInfo, IgnoreStatsFlg: ignoreStats,
		}).Error)
	}

	// 1勝1敗を数え、レギュレーション外のカードを使われた1戦(勝ち)は外す
	createMatch("mat-1", true, "リザードンex", false)
	createMatch("mat-2", false, "リザードンex", false)
	createMatch("mat-ignored", true, "イカサマデッキ", true)

	ctx := context.Background()
	standard := entity.RegulationIdStandard

	t.Run("正常系_保存したフラグを読み戻せる", func(t *testing.T) {
		match, err := NewMatch(db).FindById(ctx, "mat-ignored")
		require.NoError(t, err)
		require.True(t, match.IgnoreStatsFlg)

		matches, err := NewMatch(db).FindByRecordId(ctx, recordId)
		require.NoError(t, err)
		ignored := map[string]bool{}
		for _, m := range matches {
			ignored[m.ID] = m.IgnoreStatsFlg
		}
		require.Equal(t, map[string]bool{"mat-1": false, "mat-2": false, "mat-ignored": true}, ignored)
	})

	t.Run("正常系_記録の勝敗の集計には外した対戦も残す", func(t *testing.T) {
		// 記録カードの「何勝何敗」は、その日に実際にあったことの記録なので、外した対戦も数える
		summaries, err := NewMatch(db).FindSummariesByRecordIds(ctx, uid, []string{recordId})
		require.NoError(t, err)
		require.Len(t, summaries, 1)
		require.Equal(t, 3, summaries[0].Total)
		require.Equal(t, 2, summaries[0].Wins)
	})

	t.Run("正常系_戦績は外した対戦を数えず_記録数は変わらない", func(t *testing.T) {
		stat, err := NewUserStat(db).FindUserStat(ctx, uid, period, standard, false)

		require.NoError(t, err)
		require.Equal(t, 1, stat.TotalRecords)
		require.Equal(t, 2, stat.TotalMatches)
		require.Equal(t, 1, stat.Wins)
		require.Equal(t, 1, stat.Losses)
	})

	t.Run("正常系_月毎の勝率推移は外した対戦を数えない", func(t *testing.T) {
		history, err := NewUserStatHistory(db).FindUserStatHistory(ctx, uid, fromDate, toDate, "", standard, false)

		require.NoError(t, err)
		require.Len(t, history, 1)
		require.Equal(t, 2, history[0].TotalMatches)
		require.Equal(t, 1, history[0].Wins)
	})

	t.Run("正常系_デッキ使用率とバージョン別の成績は外した対戦を数えない", func(t *testing.T) {
		stat, err := NewDeckUsageStat(db).FindDeckUsageStat(ctx, uid, period, standard, false)

		require.NoError(t, err)
		require.Len(t, stat.Decks, 1)
		require.Equal(t, 2, stat.Decks[0].Count)
		require.Equal(t, 1, stat.Decks[0].Wins)

		codeStat, err := NewDeckUsageStat(db).FindDeckCodeUsageStat(ctx, uid, deckId, false)

		require.NoError(t, err)
		total := codeStat.UnassignedCount
		for _, v := range codeStat.DeckCodes {
			total += v.Count
		}
		require.Equal(t, 2, total)
	})

	t.Run("正常系_相手デッキ分布は外した対戦の相手を数えない", func(t *testing.T) {
		stat, err := NewOpponentDeckUsageStat(db).FindOpponentDeckUsageStat(ctx, uid, period, "", standard, false)

		require.NoError(t, err)
		require.Equal(t, 2, stat.TotalMatches)
		for _, deck := range stat.Decks {
			require.NotEqual(t, "イカサマデッキ", deck.DeckInfo)
		}
	})

	t.Run("正常系_相手デッキの候補に外した対戦の相手を出さない", func(t *testing.T) {
		candidates, err := NewOpponentDeckCandidate(db).FindOpponentDeckCandidates(ctx, &repository.OpponentDeckCandidateFilter{
			UserId: uid, Since: now.Add(-time.Hour), Limit: 10,
		})

		require.NoError(t, err)
		require.Len(t, candidates, 1)
		require.Equal(t, "リザードンex", candidates[0].OpponentsDeckInfo)
	})
}

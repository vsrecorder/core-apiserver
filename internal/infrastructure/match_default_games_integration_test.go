package infrastructure

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

// 不戦勝・不戦敗は対戦が行われていないので、ゲームを持たない(entity.IsValidMatchResult)。
// 通常の対戦を不戦勝・不戦敗に直したら、それまでのゲームは残さない。
// 2026-12-18 の本番では、検証が入る 2026-07-27 より前に作られた 24 件の不戦勝・不戦敗に
// ゲームが残っていた(その分は論理削除した)。
func TestIntegrationMatchUpdateToDefaultRemovesGames(t *testing.T) {
	db := setupIntegrationDB(t, "games", "match_pokemon_sprites", "match_tags", "matches", "records")
	r := NewMatch(db)
	ctx := context.Background()

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	const recordId = "rec-default-games"
	past := time.Date(2026, 7, 1, 12, 0, 0, 0, time.Local)

	require.NoError(t, db.Create(&model.Record{
		ID: recordId, CreatedAt: past, UpdatedAt: past, UserId: uid,
		EventDate: past, RegulationId: entity.RegulationIdStandard,
	}).Error)

	newGame := func(matchId string, index int, winning bool) *entity.Game {
		return entity.NewGame(
			matchId+"-g"+string(rune('0'+index)), past.Add(time.Duration(index)*time.Second), matchId, uid,
			index%2 == 1, winning, 0, 0, "",
		)
	}
	newMatch := func(id string, bo3, defaultVictory, defaultDefeat, victory bool, games []*entity.Game) *entity.Match {
		return entity.NewMatch(
			id, past, recordId, "", "", uid, "",
			bo3, false, false, false, defaultVictory, defaultDefeat, victory, false, false,
			"", "", games, nil,
		)
	}
	liveGames := func(matchId string) int64 {
		var n int64
		require.NoError(t, db.Raw(`SELECT count(*) FROM games WHERE match_id = ? AND deleted_at IS NULL`, matchId).Scan(&n).Error)
		return n
	}

	t.Run("正常系_BO1の勝ちを不戦勝に直すとゲームが残らない", func(t *testing.T) {
		const id = "mat-default-bo1"
		require.NoError(t, r.Create(ctx, newMatch(id, false, false, false, true, []*entity.Game{newGame(id, 1, true)})))
		require.Equal(t, int64(1), liveGames(id))

		require.NoError(t, r.Update(ctx, newMatch(id, false, true, false, true, nil)))

		require.Zero(t, liveGames(id))
		got, err := r.FindById(ctx, id)
		require.NoError(t, err)
		require.True(t, got.DefaultVictoryFlg)
		require.Empty(t, got.Games)
	})

	t.Run("正常系_BO3の負けを不戦敗に直すとゲームが残らない", func(t *testing.T) {
		const id = "mat-default-bo3"
		require.NoError(t, r.Create(ctx, newMatch(id, true, false, false, false, []*entity.Game{
			newGame(id, 1, true), newGame(id, 2, false), newGame(id, 3, false),
		})))
		require.Equal(t, int64(3), liveGames(id))

		require.NoError(t, r.Update(ctx, newMatch(id, true, false, true, false, []*entity.Game{})))

		require.Zero(t, liveGames(id))
	})
}

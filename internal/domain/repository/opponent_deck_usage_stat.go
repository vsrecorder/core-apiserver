package repository

import (
	"context"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

type OpponentDeckUsageStatInterface interface {
	FindOpponentDeckUsageStat(
		ctx context.Context,
		userId string,
		period StatPeriod,
		deckId string,
		regulationId uint,
		// excludeDefaultMatches が true なら不戦勝/不戦敗(default_victory_flg /
		// default_defeat_flg)を集計から外す。不戦は対戦が行われていないため、
		// 相手デッキ名が記録されていても「そのデッキと当たった1戦」には数えない。
		excludeDefaultMatches bool,
	) (*entity.OpponentDeckUsageStat, error)

	// FindOpponentDeckUsageStatWithTurns は FindOpponentDeckUsageStat と同じ集計に、相手デッキごとの
	// 先攻・後攻のゲームの成績(OpponentDeckUsage.Turns)を足して返す。ゲームを数える問い合わせが
	// 1本増えるので、使う側(MCP の get_opponent_deck_stats)だけがこちらを呼ぶ。
	FindOpponentDeckUsageStatWithTurns(
		ctx context.Context,
		userId string,
		period StatPeriod,
		deckId string,
		regulationId uint,
		excludeDefaultMatches bool,
	) (*entity.OpponentDeckUsageStat, error)
}

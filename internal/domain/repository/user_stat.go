package repository

import (
	"context"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

type UserStatInterface interface {
	FindUserStat(
		ctx context.Context,
		userId string,
		period StatPeriod,
		regulationId uint,
		// excludeDefaultMatches が true なら不戦勝/不戦敗(default_victory_flg /
		// default_defeat_flg)を対戦の集計から外す。記録数・イベント数は
		// 「記録した回数」であって対戦の有無とは無関係なので、この指定でも変わらない。
		excludeDefaultMatches bool,
	) (*entity.UserStat, error)

	// FindOfficialEventTypeCounts は期間内に参加した公式イベントを (種別, タイトル) ごとに数える。
	// 数え方は FindUserStat の OfficialEventCount と同じ(同じイベントの記録は1回)で、
	// 合計はそれと一致する。不戦勝/不戦敗の除外は対戦の集計にだけ効くので、ここには無い。
	FindOfficialEventTypeCounts(
		ctx context.Context,
		userId string,
		period StatPeriod,
		regulationId uint,
	) ([]*entity.OfficialEventTypeCount, error)
}

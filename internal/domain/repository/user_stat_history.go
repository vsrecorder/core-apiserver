package repository

import (
	"context"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

type UserStatHistoryInterface interface {
	// excludeDefaultMatches が true なら不戦勝/不戦敗(default_victory_flg /
	// default_defeat_flg)を月ごとの集計から外す。
	FindUserStatHistory(ctx context.Context, userId string, fromDate time.Time, toDate time.Time, deckId string, regulationId uint, excludeDefaultMatches bool) ([]*entity.UserStatMonthly, error)

	// FindUserStatTrend は、period に当てはまる対戦を unit(entity.McpStatsTrendUnitMonth /
	// McpStatsTrendUnitWeek。週は月曜始まり)ごとに分けて、古い順に返す。数え方は
	// FindUserStatHistory と同じ(利用者が成績の集計から外した記録は含まない。デッキは記録の
	// 使用デッキで絞る)。対戦が1つも無い区切りは返さない。対戦した日の無い記録は、どの区切りにも
	// 入らないので数えない。
	// period は期間(From / To)とイベントでの絞り込み(Event)を使う。
	FindUserStatTrend(ctx context.Context, userId string, unit string, period StatPeriod, deckId string, excludeDefaultMatches bool) ([]*entity.StatTrendBucket, error)

	// FindUserStatMatchResults は、期間(fromDate 以上 toDate 未満)の対戦を、対戦した順(古い順)に
	// 1件ずつ返す。最長の連勝のように、集計では出せず並びが要るものを数えるために使う
	// (entity.NewUserStatHighlights)。数える対戦は FindUserStatHistory と同じ
	// (利用者が成績の集計から外した記録・対戦は含まない)。
	FindUserStatMatchResults(ctx context.Context, userId string, fromDate time.Time, toDate time.Time, excludeDefaultMatches bool) ([]*entity.UserStatMatchResult, error)
}

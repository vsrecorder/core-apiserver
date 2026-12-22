package repository

import (
	"context"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

type MatchInterface interface {
	FindById(
		ctx context.Context,
		id string,
	) (*entity.Match, error)

	FindByRecordId(
		ctx context.Context,
		recordId string,
	) ([]*entity.Match, error)

	FindByUserId(
		ctx context.Context,
		userId string,
		limit int,
	) ([]*entity.Match, error)

	// FindSummariesByRecordIds は recordIds のうち userId が所有する記録について、
	// 対戦の集計を返す。他人の記録・存在しない記録はエラーにせず結果から除外する。
	// 対戦が1件も無い自分の記録は total=0 の集計として含める。
	FindSummariesByRecordIds(
		ctx context.Context,
		userId string,
		recordIds []string,
	) ([]*entity.MatchSummary, error)

	// FindNextTriesByUserId は、userId の対戦のうち、メモに「次に試すこと：」の行がある対戦を
	// 記録の開催日の新しい順に最大 limit 件返す(行の中身が空の対戦は数えない)。
	// 開催日が since より前の記録、削除した記録・対戦は含めない。
	// deckId を渡せばその記録のデッキで、excludeRecordId を渡せばその記録を除いて絞る(空なら絞らない)。
	FindNextTriesByUserId(
		ctx context.Context,
		userId string,
		deckId string,
		excludeRecordId string,
		since time.Time,
		limit int,
	) ([]*entity.MatchNextTry, error)

	// LockAndCountByRecordId は、recordId の記録への対戦結果の追加を直列化するロックを取り
	// (トランザクションの終わりまで)、その記録の未削除の対戦結果の数を返す。
	// 「数える」と「1件足す」の間に別の追加が割り込まないよう、トランザクションの中で呼ぶこと。
	LockAndCountByRecordId(
		ctx context.Context,
		recordId string,
	) (int, error)

	Create(
		ctx context.Context,
		entity *entity.Match,
	) error

	Update(
		ctx context.Context,
		entity *entity.Match,
	) error

	Delete(
		ctx context.Context,
		id string,
	) error

	Reorder(
		ctx context.Context,
		recordId string,
		orders []*entity.MatchOrder,
	) error
}

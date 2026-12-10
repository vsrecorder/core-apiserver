package repository

import (
	"context"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// McpRecordInterface は、外部の AI エージェントへ返す形の記録を引く読み取り専用のリポジトリ。
//
// どのメソッドも userId を必ず条件に含め、その利用者の記録だけを返す。
// 所有者の確認を呼び出し側に任せない(渡し忘れると他人の記録が外部へ出るため)。
type McpRecordInterface interface {
	// FindByUserId は userId の記録を、対戦した日の新しい順(同じ日は ID の新しい順、
	// 対戦した日が未設定のものは最後)に返す。Summary は詰めない。
	FindByUserId(
		ctx context.Context,
		userId string,
		filter *entity.McpRecordFilter,
	) ([]*entity.McpRecord, error)

	// FindByIdAndUserId は userId の記録を1件返す。Summary は詰めない。
	// 存在しない・削除済み・他人の記録は、区別せず apperror.ErrRecordNotFound を返す。
	FindByIdAndUserId(
		ctx context.Context,
		id string,
		userId string,
	) (*entity.McpRecord, error)
}

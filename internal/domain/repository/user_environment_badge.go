package repository

import (
	"context"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

type UserEnvironmentBadgeInterface interface {
	FindByUserId(
		ctx context.Context,
		userId string,
	) ([]*entity.UserEnvironmentBadge, error)

	// Save は同じユーザ・同じ環境の行があれば達成日時を上書きする(upsert)。判定基準を
	// 変えたあとにバックフィル(cmd/backfill-user-environment-badges)で付け直すために使う。
	Save(
		ctx context.Context,
		entity *entity.UserEnvironmentBadge,
	) error

	// CreateIfAbsent は同じユーザ・同じ環境の行が無いときだけ保存し、保存したかを返す。
	// 既にあれば何も変えずに false を返す。対戦作成時のリアルタイムの付与で使う。
	// Save(upsert)だと、同じ人の対戦作成が並行したときに2件目も成功してしまい、
	// 獲得通知が二重に残るため(2件目は false を受けて通知ごとロールバックする)。
	CreateIfAbsent(
		ctx context.Context,
		entity *entity.UserEnvironmentBadge,
	) (bool, error)

	// DeleteByUserId は退会時に、そのユーザの獲得環境バッジをまとめて削除する。
	// このテーブルは論理削除を持たないため行ごと物理削除する。
	DeleteByUserId(
		ctx context.Context,
		uid string,
	) error
}

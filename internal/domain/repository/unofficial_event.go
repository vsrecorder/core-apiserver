package repository

import (
	"context"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

type UnofficialEventInterface interface {
	FindById(
		ctx context.Context,
		id string,
	) (*entity.UnofficialEvent, error)

	// IsReferencedByPublicRecord は、論理削除されていない公開記録(private_flg = false)から
	// 参照されているかを返す。持ち主以外にイベントを見せてよいかの判定に使う。
	IsReferencedByPublicRecord(
		ctx context.Context,
		id string,
	) (bool, error)

	Save(
		ctx context.Context,
		entity *entity.UnofficialEvent,
	) error

	Delete(
		ctx context.Context,
		id string,
	) error
}

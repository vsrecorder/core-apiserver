package repository

import (
	"context"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// McpDeckInterface は、外部の AI エージェントへ返す形のデッキを引く読み取り専用のリポジトリ。
//
// McpRecordInterface と同じく、どのメソッドも userId を必ず条件に含め、その利用者のデッキだけを返す。
// 削除済みのデッキ・デッキコードは返さない。PokemonNames と Usage は詰めない(usecase が詰める)。
type McpDeckInterface interface {
	// FindByUserId は userId のデッキを新しい順(ID の降順)に返す。
	FindByUserId(
		ctx context.Context,
		userId string,
		filter *entity.McpDeckFilter,
	) ([]*entity.McpDeck, error)

	// FindByIdAndUserId は userId のデッキを1件返す。
	// 存在しない・削除済み・他人のデッキは、区別せず apperror.ErrRecordNotFound を返す。
	FindByIdAndUserId(
		ctx context.Context,
		id string,
		userId string,
	) (*entity.McpDeck, error)

	// FindVersionsByDeckIdAndUserId は deckId のバージョン(デッキコード)のうち、userId が作ったものを
	// 新しい順に返す。1件も無ければ空のスライスを返す。
	// 返すのは entity.McpDeckVersionsMaxCount 件までで、メモは先頭
	// entity.McpDeckVersionMemoMaxLength + 1 文字まで(entity/mcp_limit.go)。
	FindVersionsByDeckIdAndUserId(
		ctx context.Context,
		deckId string,
		userId string,
	) ([]*entity.McpDeckVersion, error)

	// FindNamesByIdsAndUserId は deckIds のうち userId のデッキ(削除済みを除く)の名前を、
	// id → name の対応で返す。他人のデッキ・削除済みのデッキ・存在しない ID は含まれない。
	FindNamesByIdsAndUserId(
		ctx context.Context,
		deckIds []string,
		userId string,
	) (map[string]string, error)
}

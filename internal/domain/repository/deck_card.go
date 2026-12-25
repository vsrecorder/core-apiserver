package repository

import (
	"context"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// DeckCardInterface はデッキコードからカード情報を引く外部サービス(deckcard-api)への問い合わせ。
type DeckCardInterface interface {
	// FindDeckCardList はデッキコードのカードリストを返す。
	// 公式サイトに無いコードは apperror.ErrDeckCodeInvalid、デッキとして読めなかったものは
	// apperror.ErrDeckUnreadable。届かない・時間切れ・壊れた応答は、それ以外の error を返す。
	FindDeckCardList(
		ctx context.Context,
		deckCode string,
	) (*entity.DeckCardList, error)
}

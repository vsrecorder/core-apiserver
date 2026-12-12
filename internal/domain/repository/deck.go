package repository

import (
	"context"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

type DeckInterface interface {
	FindAll(
		ctx context.Context,
		uid string,
	) ([]*entity.Deck, error)

	// FindUsedByUserId は本人の記録で使ったデッキを、ID(ULID)の新しい順に返す。
	// アーカイブ済み・削除済みのデッキも含む(Archived で見分ける)。
	FindUsedByUserId(
		ctx context.Context,
		uid string,
	) ([]*entity.UsedDeck, error)

	FindById(
		ctx context.Context,
		id string,
	) (*entity.Deck, error)

	FindByUserId(
		ctx context.Context,
		uid string,
		archivedFlg bool,
		limit int,
		offset int,
	) ([]*entity.Deck, error)

	FindByUserIdOnCursor(
		ctx context.Context,
		uid string,
		archivedFlg bool,
		limit int,
		cursor time.Time,
	) ([]*entity.Deck, error)

	// DeleteByUserId は退会時に、そのユーザのデッキ(アーカイブ済みを含む)と、
	// それらのデッキに紐づくデッキコードをまとめて論理削除する。
	// デッキを1件ずつ Delete するとデッキ数に比例してクエリが増えるため、
	// 退会処理ではこちらを使う。
	DeleteByUserId(
		ctx context.Context,
		uid string,
	) error

	// ReplacePokemonSprites はデッキのスプライトだけを sprites に置き換える(全削除して入れ直す)。
	// 最新バージョンのスプライトをデッキへ写すときに使う。名前や公開設定など本体には触れない。
	// 存在しないスプライトIDは ErrInvalidReference を返す。
	ReplacePokemonSprites(
		ctx context.Context,
		deckId string,
		sprites []*entity.PokemonSprite,
	) error

	Save(
		ctx context.Context,
		entity *entity.Deck,
	) error

	Delete(
		ctx context.Context,
		id string,
	) error
}

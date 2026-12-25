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

	// FindSelectableByUserId は記録の一覧の絞り込みで選べるデッキを、ID(ULID)の新しい順に返す。
	// 本人のデッキすべて(利用中・アーカイブ済み)と、本人の記録に残っている削除済みのデッキ(Archived で見分ける)。
	FindSelectableByUserId(
		ctx context.Context,
		uid string,
	) ([]*entity.SelectableDeck, error)

	FindById(
		ctx context.Context,
		id string,
	) (*entity.Deck, error)

	// FindByUserIdWithFilter は uid のデッキを、絞り込み(filter)を効かせて新しい順(登録した順)に返す。
	// archivedFlg が false なら利用中、true ならアーカイブ済みのデッキ。
	// cursor がゼロ値なら offset から、そうでなければ登録日時が cursor より前のデッキを返す。
	// 利用中の一覧を先頭(cursor なし)から取るときだけ、お気に入りのデッキを先頭に置く。
	//
	// 実装は、どの絞り込みを指定しても user_id = uid の条件を外してはならない(一覧は本人のデッキだけを返す)。
	// filter が nil なら絞り込まない。
	FindByUserIdWithFilter(
		ctx context.Context,
		uid string,
		archivedFlg bool,
		filter *entity.DeckListFilter,
		limit int,
		offset int,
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

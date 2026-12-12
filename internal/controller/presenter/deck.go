package presenter

import (
	"encoding/base64"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// newDeckResponse は entity.Deck を DeckResponse に変換する共通処理。
// 各レスポンス(一覧/詳細/作成/更新/アーカイブ/お気に入り)で同じマッピングを使う。
func newDeckResponse(deck *entity.Deck) dto.DeckResponse {
	pokemonSpritesResponse := []*dto.PokemonSpriteResponse{}
	for _, pokemonSprite := range deck.PokemonSprites {
		pokemonSpritesResponse = append(pokemonSpritesResponse, &dto.PokemonSpriteResponse{
			ID:       pokemonSprite.ID,
			Position: pokemonSprite.Position,
		})
	}

	return dto.DeckResponse{
		ID:          deck.ID,
		CreatedAt:   deck.CreatedAt,
		ArchivedAt:  deck.ArchivedAt,
		FavoritedAt: deck.FavoritedAt,
		UserId:      deck.UserId,
		Name:        deck.Name,
		PrivateFlg:  deck.PrivateFlg,
		// 新バージョン作成時のタグ・スプライトの継承などで使うため、最新バージョンの
		// 付与タグとスプライトも返す(newDeckCodeResponse が載せる)。
		LatestDeckCode: newDeckCodeResponse(deck.LatestDeckCode),
		PokemonSprites: pokemonSpritesResponse,
		Tags:           newTagResponses(deck.Tags),
	}
}

// newDeckDataList はカーソルページング用の DeckData 配列を作る。
func newDeckDataList(decks []*entity.Deck) []*dto.DeckData {
	ret := []*dto.DeckData{}
	for _, deck := range decks {
		res := newDeckResponse(deck)
		ret = append(ret, &dto.DeckData{
			Cursor: base64.StdEncoding.EncodeToString([]byte(deck.CreatedAt.Format(time.RFC3339))),
			Data:   &res,
		})
	}
	return ret
}

func NewDeckGetAllResponse(
	decks []*entity.Deck,
) *dto.DeckGetAllResponse {
	ret := dto.DeckGetAllResponse{}
	for _, deck := range decks {
		ret = append(ret, newDeckResponse(deck))
	}

	return &ret
}

func NewDeckGetSelectableResponse(
	decks []*entity.SelectableDeck,
) dto.DeckGetSelectableResponse {
	ret := dto.DeckGetSelectableResponse{}
	for _, deck := range decks {
		sprites := []*dto.PokemonSpriteResponse{}
		for _, sprite := range deck.PokemonSprites {
			sprites = append(sprites, &dto.PokemonSpriteResponse{
				ID:       sprite.ID,
				Position: sprite.Position,
			})
		}
		ret = append(ret, dto.DeckSelectableResponse{
			ID:             deck.Id,
			Name:           deck.Name,
			Archived:       deck.Archived,
			PokemonSprites: sprites,
		})
	}

	return ret
}

func NewDeckGetByIdResponse(
	deck *entity.Deck,
) *dto.DeckGetByIdResponse {
	return &dto.DeckGetByIdResponse{
		DeckResponse: newDeckResponse(deck),
	}
}

func NewDeckGetByUserIdResponse(
	archived bool,
	limit int,
	offset int,
	cursor time.Time,
	decks []*entity.Deck,
) *dto.DeckGetByUserIdResponse {
	return &dto.DeckGetByUserIdResponse{
		Archived: archived,
		Limit:    limit,
		Offset:   offset,
		Cursor:   base64.StdEncoding.EncodeToString([]byte(cursor.Format(time.RFC3339))),
		Decks:    newDeckDataList(decks),
	}
}

func NewDeckCreateResponse(
	deck *entity.Deck,
) *dto.DeckCreateResponse {
	return &dto.DeckCreateResponse{
		DeckResponse: newDeckResponse(deck),
	}
}

func NewDeckUpdateResponse(
	deck *entity.Deck,
) *dto.DeckUpdateResponse {
	return &dto.DeckUpdateResponse{
		DeckResponse: newDeckResponse(deck),
	}
}

func NewDeckArchiveResponse(
	deck *entity.Deck,
) *dto.DeckArchiveResponse {
	return &dto.DeckArchiveResponse{
		DeckResponse: newDeckResponse(deck),
	}
}

func NewDeckFavoriteResponse(
	deck *entity.Deck,
) *dto.DeckFavoriteResponse {
	return &dto.DeckFavoriteResponse{
		DeckResponse: newDeckResponse(deck),
	}
}

func NewDeckUnfavoriteResponse(
	deck *entity.Deck,
) *dto.DeckUnfavoriteResponse {
	return &dto.DeckUnfavoriteResponse{
		DeckResponse: newDeckResponse(deck),
	}
}

func NewDeckUnarchiveResponse(
	deck *entity.Deck,
) *dto.DeckUnarchiveResponse {
	return &dto.DeckUnarchiveResponse{
		DeckResponse: newDeckResponse(deck),
	}
}

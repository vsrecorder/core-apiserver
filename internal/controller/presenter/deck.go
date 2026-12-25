package presenter

import (
	"encoding/base64"
	"encoding/json"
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

/*
 * encodeDeckSortCursor は、並び(sort)を指定した一覧の、デッキ1件ぶんのカーソルを作る
 * (helper.ParseQueryDeckSortCursor と対)。並べ替えの値と登録日時を持つ。
 * 登録日時は切り捨てずに持つ(同じ値のデッキどうしの順を、登録日時だけで決めるため)。
 */
func encodeDeckSortCursor(sort string, value string, createdAt time.Time) string {
	b, _ := json.Marshal(struct {
		Sort      string `json:"sort"`
		Value     string `json:"value"`
		CreatedAt string `json:"created_at"`
	}{
		Sort:      sort,
		Value:     value,
		CreatedAt: createdAt.Format(time.RFC3339Nano),
	})
	return base64.StdEncoding.EncodeToString(b)
}

// newDeckDataList はカーソルページング用の DeckData 配列を作る。
// カーソルは、登録の新しい順(sort が空)なら登録日時、並びを指定したときは並べ替えの値と登録日時。
func newDeckDataList(decks []*entity.Deck, sort string) []*dto.DeckData {
	ret := []*dto.DeckData{}
	for _, deck := range decks {
		res := newDeckResponse(deck)
		cursor := base64.StdEncoding.EncodeToString([]byte(deck.CreatedAt.Format(time.RFC3339)))
		if sort != "" {
			cursor = encodeDeckSortCursor(sort, deck.ListSortValue, deck.CreatedAt)
		}
		// 最近使った順では、並べ替えの値(最後に使った日。使っていなければ空文字)をカードに出せるよう返す
		if sort == entity.DeckListSortRecent {
			lastUsedOn := deck.ListSortValue
			res.LastUsedOn = &lastUsedOn
		}
		ret = append(ret, &dto.DeckData{
			Cursor: cursor,
			Data:   &res,
		})
	}
	return ret
}

// NewDeckGetAllResponse は利用中のデッキの全件の応答を作る。
// sort が選択肢の並び(entity.DeckAllSortActivity)のときは、最後に使った日(使っていなければ空文字)を付ける。
// 選択肢の行に、並びの基準と同じ日を出すため。並びを指定しない呼び出しでは項目ごと省く。
func NewDeckGetAllResponse(
	decks []*entity.Deck,
	sort string,
) *dto.DeckGetAllResponse {
	ret := dto.DeckGetAllResponse{}
	for _, deck := range decks {
		res := newDeckResponse(deck)
		if sort == entity.DeckAllSortActivity {
			lastUsedOn := deck.ListSortValue
			res.LastUsedOn = &lastUsedOn
		}
		ret = append(ret, res)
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

// NewDeckGetByUserIdResponse は本人のデッキの一覧の応答を作る。
// sort は一覧の並び(各デッキのカーソルの形を決める)。totalCount は条件に当たるデッキの件数で、nil なら項目ごと省く。
func NewDeckGetByUserIdResponse(
	archived bool,
	limit int,
	offset int,
	cursor time.Time,
	sort string,
	totalCount *int,
	decks []*entity.Deck,
) *dto.DeckGetByUserIdResponse {
	return &dto.DeckGetByUserIdResponse{
		Archived:   archived,
		Limit:      limit,
		Offset:     offset,
		Cursor:     base64.StdEncoding.EncodeToString([]byte(cursor.Format(time.RFC3339))),
		TotalCount: totalCount,
		Decks:      newDeckDataList(decks, sort),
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

package dto

import "time"

type DeckCreateRequest struct {
	Name               string                  `json:"name"`
	PrivateFlg         bool                    `json:"private_flg"`
	DeckCode           string                  `json:"deck_code"`
	PrivateDeckCodeFlg bool                    `json:"private_deck_code_flg"`
	PokemonSprites     []*PokemonSpriteRequest `json:"pokemon_sprites"`
	TagIds             []string                `json:"tag_ids"`
}

type DeckUpdateRequest struct {
	Name           string                  `json:"name"`
	PrivateFlg     bool                    `json:"private_flg"`
	PokemonSprites []*PokemonSpriteRequest `json:"pokemon_sprites"`
	TagIds         []string                `json:"tag_ids"`
}

type DeckData struct {
	Cursor string        `json:"cursor"`
	Data   *DeckResponse `json:"data"`
}

type DeckResponse struct {
	ID             string                   `json:"id"`
	CreatedAt      time.Time                `json:"created_at"`
	ArchivedAt     time.Time                `json:"archived_at"`
	FavoritedAt    time.Time                `json:"favorited_at"`
	UserId         string                   `json:"user_id"`
	Name           string                   `json:"name"`
	PrivateFlg     bool                     `json:"private_flg"`
	LatestDeckCode DeckCodeResponse         `json:"latest_deck_code"`
	PokemonSprites []*PokemonSpriteResponse `json:"pokemon_sprites"`
	Tags           []*TagResponse           `json:"tags"`
	// LastUsedOn は、本人の記録で最後に使った日("2006-01-02")。一度も使っていなければ空文字。
	// 一覧を最近使った順(sort=recent)で取ったときと、全件を選択肢の並び(sort=activity)で取ったときだけ返す
	// (並びの理由をカード・選択肢の行に出すため)。ほかでは項目ごと省く。
	LastUsedOn *string `json:"last_used_on,omitempty"`
}

type DeckGetAllResponse []DeckResponse

// DeckSelectableResponse は GET /decks/selectable の1件(記録の一覧の絞り込みで選べるデッキ)。
// 記録の一覧の絞り込みの候補に要る項目だけを返す。
type DeckSelectableResponse struct {
	ID             string                   `json:"id"`
	Name           string                   `json:"name"`
	Archived       bool                     `json:"archived"`
	PokemonSprites []*PokemonSpriteResponse `json:"pokemon_sprites"`
}

type DeckGetSelectableResponse []DeckSelectableResponse

type DeckGetByIdResponse struct {
	DeckResponse
}

type DeckGetByUserIdResponse struct {
	Archived bool   `json:"archived"`
	Limit    int    `json:"limit"`
	Offset   int    `json:"offset"`
	Cursor   string `json:"cursor"`
	// TotalCount は、同じ条件(利用中かどうか・絞り込み)に当たるデッキの件数(続きをすべて辿ったときの合計)。
	// 先頭のページ(カーソルなし・offset 0)でだけ返す。続きのページと、数えられなかったときは項目ごと省く。
	TotalCount *int        `json:"total_count,omitempty"`
	Decks      []*DeckData `json:"decks"`
}

type DeckCreateResponse struct {
	DeckResponse
}

type DeckUpdateResponse struct {
	DeckResponse
}

type DeckArchiveResponse struct {
	DeckResponse
}

type DeckUnarchiveResponse struct {
	DeckResponse
}

type DeckFavoriteResponse struct {
	DeckResponse
}

type DeckUnfavoriteResponse struct {
	DeckResponse
}

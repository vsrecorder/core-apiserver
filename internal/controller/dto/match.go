package dto

import "time"

type MatchRequest struct {
	RecordId   string `json:"record_id"`
	DeckId     string `json:"deck_id"`
	DeckCodeId string `json:"deck_code_id"`
	// キーは応答(MatchResponse)と同じ opponents_user_id。2026-11-29 までは opponentes_user_id と
	// 綴りを誤っていて、webapp が送る値を受け取れていなかった(常に空文字として保存されていた)。
	OpponentsUserId      string                  `json:"opponents_user_id"`
	BO3Flg               bool                    `json:"bo3_flg"`
	GroupMatchFlg        bool                    `json:"group_match_flg"`
	QualifyingRoundFlg   bool                    `json:"qualifying_round_flg"`
	FinalTournamentFlg   bool                    `json:"final_tournament_flg"`
	DefaultVictoryFlg    bool                    `json:"default_victory_flg"`
	DefaultDefeatFlg     bool                    `json:"default_defeat_flg"`
	VictoryFlg           bool                    `json:"victory_flg"`
	DrawFlg              bool                    `json:"draw_flg"`
	GroupMatchVictoryFlg bool                    `json:"group_match_victory_flg"`
	OpponentsDeckInfo    string                  `json:"opponents_deck_info"`
	Memo                 string                  `json:"memo"`
	Games                []*GameRequest          `json:"games"`
	PokemonSprites       []*PokemonSpriteRequest `json:"pokemon_sprites"`
	TagIds               []string                `json:"tag_ids"`
	// IgnoreStatsFlg はこの対戦を戦績集計から外すかどうか。省略(null)は「指定なし」で、
	// 作成では含める、更新では今の値のまま(usecase.MatchParam.IgnoreStatsFlg を参照)。
	IgnoreStatsFlg *bool `json:"ignore_stats_flg"`
}

type MatchCreateRequest struct {
	MatchRequest
}

type MatchUpdateRequest struct {
	MatchRequest
}

type MatchResponse struct {
	ID                   string                   `json:"id"`
	CreatedAt            time.Time                `json:"created_at"`
	RecordId             string                   `json:"record_id"`
	DeckId               string                   `json:"deck_id"`
	DeckCodeId           string                   `json:"deck_code_id"`
	UserId               string                   `json:"user_id"`
	OpponentsUserId      string                   `json:"opponents_user_id"`
	BO3Flg               bool                     `json:"bo3_flg"`
	GroupMatchFlg        bool                     `json:"group_match_flg"`
	QualifyingRoundFlg   bool                     `json:"qualifying_round_flg"`
	FinalTournamentFlg   bool                     `json:"final_tournament_flg"`
	DefaultVictoryFlg    bool                     `json:"default_victory_flg"`
	DefaultDefeatFlg     bool                     `json:"default_defeat_flg"`
	VictoryFlg           bool                     `json:"victory_flg"`
	DrawFlg              bool                     `json:"draw_flg"`
	GroupMatchVictoryFlg bool                     `json:"group_match_victory_flg"`
	OpponentsDeckInfo    string                   `json:"opponents_deck_info"`
	Memo                 string                   `json:"memo"`
	Games                []*GameResponse          `json:"games"`
	PokemonSprites       []*PokemonSpriteResponse `json:"pokemon_sprites"`
	Tags                 []*TagResponse           `json:"tags"`
	IgnoreStatsFlg       bool                     `json:"ignore_stats_flg"`
}

type MatchGetByIdResponse struct {
	MatchResponse
}

type MatchGetByRecordIdResponse struct {
	MatchResponse
}

type MatchCreateResponse struct {
	MatchResponse
}

type MatchUpdateResponse struct {
	MatchResponse
}

type MatchOrderItem struct {
	Id                 string `json:"id"`
	QualifyingRoundFlg bool   `json:"qualifying_round_flg"`
	FinalTournamentFlg bool   `json:"final_tournament_flg"`
}

type MatchReorderRequest struct {
	Matches []*MatchOrderItem `json:"matches"`
}

// MatchSummaryResponse は1つの記録に紐づく対戦の集計。
// 記録一覧のカードが使うのは勝敗数とチーム戦/BO3の有無だけのため、
// 対戦一覧(MatchResponse)ではなくこの形で返す。
type MatchSummaryResponse struct {
	RecordId      string `json:"record_id"`
	Total         int    `json:"total"`
	Wins          int    `json:"wins"`
	Losses        int    `json:"losses"`
	Draws         int    `json:"draws"`
	HasGroupMatch bool   `json:"has_group_match"`
	HasBo3        bool   `json:"has_bo3"`
	// LastMatchAt はこの記録の対戦のうち、いちばん新しい作成日時。対戦が0件なら null。
	LastMatchAt *time.Time `json:"last_match_at"`
}

// MatchGetNextTriesQuery は GET /matches/next_tries の絞り込み(検証済み)。
type MatchGetNextTriesQuery struct {
	// DeckId はこのデッキの記録だけに絞る(空なら絞らない)
	DeckId string
	// ExcludeRecordId はこの記録を除く(記録中の大会のメモを、その大会の画面に出さないため)
	ExcludeRecordId string
	Limit           int
}

// MatchNextTryResponse は対戦メモの「次に試すこと：」の行1件と、それを書いた対戦の情報。
type MatchNextTryResponse struct {
	MatchId  string `json:"match_id"`
	RecordId string `json:"record_id"`
	DeckId   string `json:"deck_id"`
	// EventDate は記録の開催日(YYYY-MM-DD)
	EventDate         string `json:"event_date"`
	OpponentsDeckInfo string `json:"opponents_deck_info"`
	VictoryFlg        bool   `json:"victory_flg"`
	DrawFlg           bool   `json:"draw_flg"`
	// PokemonSprites は相手のデッキのスプライト(付けていなければ空配列)。対戦の応答と同じ形
	PokemonSprites []*PokemonSpriteResponse `json:"pokemon_sprites"`
	// Text は行の頭(「次に試すこと：」)を除いた中身
	Text string `json:"text"`
}

// MatchGetNextTriesResponse は GET /matches/next_tries の応答。
type MatchGetNextTriesResponse struct {
	NextTries []*MatchNextTryResponse `json:"next_tries"`
}

// MatchGetSummariesResponse は GET /matches/summary の応答。
// 後から件数や打ち切りの情報を足せるよう、配列を直に返さずオブジェクトで包む。
type MatchGetSummariesResponse struct {
	Summaries []*MatchSummaryResponse `json:"summaries"`
}

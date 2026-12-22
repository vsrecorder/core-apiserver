package dto

type DeckUsageItemResponse struct {
	DeckId            string  `json:"deck_id"`
	Name              string  `json:"name"`
	Count             int     `json:"count"`
	UsageRate         float64 `json:"usage_rate"`
	Wins              int     `json:"wins"`
	Losses            int     `json:"losses"`
	WinRate           float64 `json:"win_rate"`
	GameCount         int     `json:"game_count"`
	GoFirstCount      int     `json:"go_first_count"`
	GoSecondCount     int     `json:"go_second_count"`
	GoFirstRate       float64 `json:"go_first_rate"`
	GoFirstWins       int     `json:"go_first_wins"`
	GoFirstWinRate    float64 `json:"go_first_win_rate"`
	GoSecondWins      int     `json:"go_second_wins"`
	GoSecondWinRate   float64 `json:"go_second_win_rate"`
	IgnoredCount      int     `json:"ignored_count,omitempty"`
	DefaultMatchCount int     `json:"default_match_count,omitempty"`
	// IgnoredMatchCount は対戦単位で集計から外した対戦数(記録ごと外したぶんは ignored_count)。
	IgnoredMatchCount int `json:"ignored_match_count,omitempty"`
	// PokemonSprites はこの行の成績に対応するスプライト(期間中の対戦で使ったバージョンのもの)。
	PokemonSprites []*PokemonSpriteResponse `json:"pokemon_sprites"`
	// DeckPokemonSprites はデッキ自体のいまのスプライト。期間によって変わらないので、
	// 「どのデッキか」を示す用途(デッキの選択肢のアイコンなど)はこちらを使う。
	DeckPokemonSprites []*PokemonSpriteResponse `json:"deck_pokemon_sprites"`
}

type DeckUsageStatResponse struct {
	UserId    string `json:"user_id"`
	Week      string `json:"week,omitempty"`
	YearMonth string `json:"year_month,omitempty"`
	// 暦年(YYYY)で絞ったときだけ入る
	Year                 string                   `json:"year,omitempty"`
	EnvironmentId        string                   `json:"environment_id,omitempty"`
	Season               string                   `json:"season,omitempty"`
	StandardRegulationId string                   `json:"standard_regulation_id,omitempty"`
	RegulationId         uint                     `json:"regulation_id,omitempty"`
	TotalRecords         int                      `json:"total_records"`
	Decks                []*DeckUsageItemResponse `json:"decks"`
}

type DeckCodeUsageItemResponse struct {
	DeckCodeId string  `json:"deck_code_id"`
	Count      int     `json:"count"`
	Wins       int     `json:"wins"`
	Losses     int     `json:"losses"`
	Draws      int     `json:"draws"`
	WinRate    float64 `json:"win_rate"`
}

type DeckCodeUsageStatResponse struct {
	UserId          string                       `json:"user_id"`
	DeckId          string                       `json:"deck_id"`
	DeckCodes       []*DeckCodeUsageItemResponse `json:"deck_codes"`
	UnassignedCount int                          `json:"unassigned_count"`
}

package dto

type OpponentDeckUsageItemResponse struct {
	DeckInfo       string                   `json:"deck_info"`
	Count          int                      `json:"count"`
	UsageRate      float64                  `json:"usage_rate"`
	Wins           int                      `json:"wins"`
	Losses         int                      `json:"losses"`
	WinRate        float64                  `json:"win_rate"`
	PokemonSprites []*PokemonSpriteResponse `json:"pokemon_sprites"`
	// with_match_results=true のときだけ返す(全期間の集計では件数が多くなるため既定では省く)
	MatchResults []*OpponentDeckMatchResultResponse `json:"match_results,omitempty"`
}

// OpponentDeckMatchResultResponse は対戦1件の勝敗。seq は集計対象の対戦を古い順に並べた通し番号で、
// 同じレスポンスの中なら行をまたいで比べられる。result は win / loss / draw。
type OpponentDeckMatchResultResponse struct {
	Seq    int    `json:"seq"`
	Result string `json:"result"`
}

// OpponentDeckUsageStatResponse は相手デッキ別の集計。
//
// matches_truncated は、条件に合う対戦が上限(entity.OpponentDeckUsageStatMaxMatches)を超えていて、
// 新しいほうから上限の数だけで集計したときだけ true を返す(total_matches も上限の数になる)。
type OpponentDeckUsageStatResponse struct {
	UserId               string                           `json:"user_id"`
	Week                 string                           `json:"week,omitempty"`
	YearMonth            string                           `json:"year_month,omitempty"`
	EnvironmentId        string                           `json:"environment_id,omitempty"`
	Season               string                           `json:"season,omitempty"`
	StandardRegulationId string                           `json:"standard_regulation_id,omitempty"`
	RegulationId         uint                             `json:"regulation_id,omitempty"`
	DeckId               string                           `json:"deck_id,omitempty"`
	TotalMatches         int                              `json:"total_matches"`
	MatchesTruncated     bool                             `json:"matches_truncated,omitempty"`
	Decks                []*OpponentDeckUsageItemResponse `json:"decks"`
}

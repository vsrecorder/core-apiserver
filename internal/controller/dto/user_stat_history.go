package dto

type UserStatHistoryItem struct {
	YearMonth    string  `json:"year_month"`
	TotalMatches int     `json:"total_matches"`
	Wins         int     `json:"wins"`
	Losses       int     `json:"losses"`
	WinRate      float64 `json:"win_rate"`
}

type UserStatHistoryResponse struct {
	UserId string `json:"user_id"`
	Period string `json:"period"`
	Season string `json:"season,omitempty"`
	// period が "year" のときの暦年(YYYY)。未指定(今年)で呼ばれたときは空のまま
	Year         string `json:"year,omitempty"`
	DeckId       string `json:"deck_id,omitempty"`
	RegulationId uint   `json:"regulation_id,omitempty"`
	// omitempty を付けない理由は UserStatResponse と同じ
	ExcludeDefaultMatches bool                  `json:"exclude_default_matches"`
	History               []UserStatHistoryItem `json:"history"`
}

type UserStatWinStreakResponse struct {
	Count int `json:"count"`
	// 連勝の最初と最後の対戦の日(YYYY-MM-DD)
	FromDate string `json:"from_date"`
	ToDate   string `json:"to_date"`
}

type UserStatBusiestDayResponse struct {
	Date         string `json:"date"`
	TotalMatches int    `json:"total_matches"`
	Wins         int    `json:"wins"`
	Losses       int    `json:"losses"`
}

// UserStatHighlightsResponse は暦年の「いちばん」。対戦が無ければどちらも null、
// 勝ちが無ければ longest_win_streak は null。
type UserStatHighlightsResponse struct {
	UserId string `json:"user_id"`
	// 指定された暦年(YYYY)。未指定(今年)で呼ばれたときは空のまま
	Year string `json:"year,omitempty"`
	// omitempty を付けない理由は UserStatResponse と同じ
	ExcludeDefaultMatches bool                        `json:"exclude_default_matches"`
	LongestWinStreak      *UserStatWinStreakResponse  `json:"longest_win_streak"`
	BusiestDay            *UserStatBusiestDayResponse `json:"busiest_day"`
}

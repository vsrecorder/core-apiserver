package dto

import "time"

type ResultResponse struct {
	PlayerId   string `json:"player_id"`
	PlayerName string `json:"player_name"`
	Rank       uint   `json:"rank"`
	Point      uint   `json:"point"`
	DeckCode   string `json:"deck_code"`
}

type EventResultResponse struct {
	CityleagueScheduleId string            `json:"cityleague_schedule_id"`
	OfficialEventId      uint              `json:"official_event_id"`
	LeagueType           uint              `json:"league_type"`
	Date                 time.Time         `json:"date"`
	EventDetailResultURL string            `json:"event_detail_result_url"`
	Results              []*ResultResponse `json:"results"`
}

// CityleagueResultEventResponse は入賞者を含まない、イベント単位の応答。
type CityleagueResultEventResponse struct {
	OfficialEventId uint      `json:"official_event_id"`
	LeagueType      uint      `json:"league_type"`
	Date            time.Time `json:"date"`
	// 会場。同じ日・同じリーグの先頭の数件にだけ付く(開催日のページの先頭に並ぶ大会)。
	// 全件に付けると応答が倍近くになり、受け取る webapp のキャッシュの上限(2MB)に早く届くため
	ShopName       string `json:"shop_name,omitempty"`
	PrefectureName string `json:"prefecture_name,omitempty"`
}

type CityleagueResultGetEventsResponse struct {
	Count  int                              `json:"count"`
	Events []*CityleagueResultEventResponse `json:"events"`
}

// CityleagueResultWinnerResponse は、イベント1件の優勝者(1位)。
type CityleagueResultWinnerResponse struct {
	OfficialEventId      uint   `json:"official_event_id"`
	CityleagueScheduleId string `json:"cityleague_schedule_id"`
	PlayerName           string `json:"player_name"`
	DeckCode             string `json:"deck_code"`
}

type CityleagueResultGetWinnersResponse struct {
	Count   int                               `json:"count"`
	Winners []*CityleagueResultWinnerResponse `json:"winners"`
}

type CityleagueResultGetResponse struct {
	LeagueType   uint                   `json:"league_type"`
	FromDate     time.Time              `json:"from_date"`
	ToDate       time.Time              `json:"to_date"`
	Count        int                    `json:"count"`
	EventResults []*EventResultResponse `json:"event_results"`
}

type CityleagueResultGetByOfficialEventIdResponse struct {
	EventResultResponse
}

type CityleagueResultGetByCityleagueScheduleIdResponse struct {
	CityleagueResultGetResponse
}

type CityleagueResultGetByDateResponse struct {
	CityleagueResultGetResponse
}

type CityleagueResultGetByTermResponse struct {
	CityleagueResultGetResponse
}

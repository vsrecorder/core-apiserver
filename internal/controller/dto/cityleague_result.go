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

// CityleagueResultShopResponse は、結果が登録されているシティリーグを開催した店舗(会場)1件。
type CityleagueResultShopResponse struct {
	ShopId         uint   `json:"shop_id"`
	ShopName       string `json:"shop_name"`
	PrefectureId   uint   `json:"prefecture_id"`
	PrefectureName string `json:"prefecture_name"`
	// 都道府県より後ろの住所
	Address string `json:"address"`
	URL     string `json:"url"`
	// いちばん新しいイベントに付いていた店舗名(開催当時の表記)
	EventShopName string `json:"event_shop_name"`
	// いちばん新しいイベントの住所(都道府県から始まる、開催当時の表記)。店舗の外の会場で開いたときや
	// 移転したときは、店舗の住所(prefecture_name + address)と食い違う
	EventAddress string `json:"event_address"`
	// 店舗マスタに名前のある店舗か。false の店舗は、名前・都道府県・住所をイベントの表記から埋めてある
	Listed     bool      `json:"listed"`
	EventCount int       `json:"event_count"`
	FirstDate  time.Time `json:"first_date"`
	LastDate   time.Time `json:"last_date"`
}

type CityleagueResultGetShopsResponse struct {
	Count int                             `json:"count"`
	Shops []*CityleagueResultShopResponse `json:"shops"`
}

// CityleagueResultShopEventResponse は、店舗で開催されたイベント1件と、その優勝者(1位)。
type CityleagueResultShopEventResponse struct {
	OfficialEventId      uint      `json:"official_event_id"`
	CityleagueScheduleId string    `json:"cityleague_schedule_id"`
	LeagueType           uint      `json:"league_type"`
	Date                 time.Time `json:"date"`
	PlayerName           string    `json:"player_name"`
	DeckCode             string    `json:"deck_code"`
}

type CityleagueResultGetShopEventsResponse struct {
	Shop   *CityleagueResultShopResponse        `json:"shop"`
	Count  int                                  `json:"count"`
	Events []*CityleagueResultShopEventResponse `json:"events"`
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

package dto

import "time"

type ShopResponse struct {
	ID             uint   `json:"id"`
	Name           string `json:"name"`
	ZipCode        string `json:"zip_code"`
	PrefectureId   uint   `json:"prefecture_id"`
	PrefectureName string `json:"prefecture_name"`
	Address        string `json:"address"`
	Tel            string `json:"tel"`
	BusinessHours  string `json:"business_hours"`
	URL            string `json:"url"`
}

type ShopGetResponse struct {
	Keyword string          `json:"keyword"`
	Count   int             `json:"count"`
	Shops   []*ShopResponse `json:"shops"`
}

// ShopOfficialEventGetResponse は店舗と、その店舗で期間内に開催される公式イベントを返す。
// 記録した直後に「この店の次の予定」を見せるために使う(Myジムに未登録の店舗も引ける)。
type ShopOfficialEventGetResponse struct {
	StartDate      time.Time                `json:"start_date"`
	EndDate        time.Time                `json:"end_date"`
	Shop           *ShopResponse            `json:"shop"`
	Count          int                      `json:"count"`
	OfficialEvents []*OfficialEventResponse `json:"official_events"`
}

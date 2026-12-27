package entity

import (
	"time"
)

type EventResult struct {
	PlayerId   string
	PlayerName string
	Rank       uint
	Point      uint
	DeckCode   string
}

func NewEventResult(
	playerId string,
	playerName string,
	rank uint,
	point uint,
	deckCode string,
) *EventResult {
	return &EventResult{
		PlayerId:   playerId,
		PlayerName: playerName,
		Rank:       rank,
		Point:      point,
		DeckCode:   deckCode,
	}
}

// CityleagueResultEvent は結果が登録されているイベントを、入賞者を含めずに表す。
// sitemap の生成のように、入賞者を必要としない用途で使う。
type CityleagueResultEvent struct {
	OfficialEventId uint
	LeagueType      uint
	EventDate       time.Time
	// 会場の店舗名と都道府県。同じ日・同じリーグの先頭の数件にだけ入れ、ほかは空文字
	ShopName       string
	PrefectureName string
}

func NewCityleagueResultEvent(
	officialEventId uint,
	leagueType uint,
	eventDate time.Time,
	shopName string,
	prefectureName string,
) *CityleagueResultEvent {
	return &CityleagueResultEvent{
		OfficialEventId: officialEventId,
		LeagueType:      leagueType,
		EventDate:       eventDate,
		ShopName:        shopName,
		PrefectureName:  prefectureName,
	}
}

// CityleagueResultWinner は、イベント1件の優勝者(1位)を表す。
//
// 月・シーズン・環境ごとのまとめ(webapp のハブ)は、数百件のイベントの各行に優勝者を添える。
// 入賞者つきの結果(CityleagueResult)は1イベント16人ぶんあり、期間も31日までしか引けないので、
// 優勝者だけを1回で引けるようにこの形を別に持つ。
type CityleagueResultWinner struct {
	OfficialEventId uint
	// デッキの種類(バトラボの分類)が付くシーズンかどうかを、受け取った側が見分けるのに使う
	CityleagueScheduleId string
	// players に行が無いとき(名前の取り込みの遅れ)は空文字
	PlayerName string
	DeckCode   string
}

func NewCityleagueResultWinner(
	officialEventId uint,
	cityleagueScheduleId string,
	playerName string,
	deckCode string,
) *CityleagueResultWinner {
	return &CityleagueResultWinner{
		OfficialEventId:      officialEventId,
		CityleagueScheduleId: cityleagueScheduleId,
		PlayerName:           playerName,
		DeckCode:             deckCode,
	}
}

// CityleagueResultShop は、結果が登録されているシティリーグを開催した店舗(会場)1件と、その件数を表す。
//
// webapp の「店舗から探す」(店舗の索引と、店舗ごとの結果の一覧)に使う。イベントの一覧
// (CityleagueResultEvent)は店舗を一部の行にしか付けず、公式イベントは 186 日ぶんずつしか引けないので、
// 全期間を店舗ごとに畳んだ形を別に持つ。
type CityleagueResultShop struct {
	ShopId uint
	// 店舗マスタ(shops)の今の店舗名。店舗マスタに名前が無い店舗(Listed が false)は EventShopName と同じ
	ShopName string
	// 店舗マスタの都道府県。店舗マスタに無い店舗は、いちばん新しいイベントの住所の先頭から求める
	// (求められなければ 0・「不明」のまま)
	PrefectureId   uint
	PrefectureName string
	// 都道府県より後ろの住所。店舗マスタの住所で、店舗マスタに無い店舗はいちばん新しいイベントの住所から
	// 都道府県を除いたもの。どちらも無ければ空文字
	Address string
	// 店舗マスタの URL。未登録の店舗は空文字
	URL string
	// いちばん新しいイベントに付いていた店舗名。イベントの側は開催当時の表記のままなので、
	// 店舗マスタの名前(ShopName)と食い違うことがある(移転・改称)
	EventShopName string
	// いちばん新しいイベントの住所(「千葉県習志野市…」のように都道府県から始まる、開催当時の表記)。
	// 店舗マスタの住所(Address)と食い違うことがある(店舗の外の会場での開催・移転)
	EventAddress string
	// 店舗マスタに名前のある店舗か。公式サイトの店舗一覧から外れた店舗は、行は残るが名前・都道府県・
	// 住所が空になる(2026-12 時点で、結果のある 252 店舗のうち 8 店舗)
	Listed bool
	// 結果が登録されているイベントの数
	EventCount int
	// 結果が登録されているイベントの、いちばん古い開催日といちばん新しい開催日
	FirstDate time.Time
	LastDate  time.Time
}

func NewCityleagueResultShop(
	shopId uint,
	shopName string,
	prefectureId uint,
	prefectureName string,
	address string,
	url string,
	eventShopName string,
	eventAddress string,
	listed bool,
	eventCount int,
	firstDate time.Time,
	lastDate time.Time,
) *CityleagueResultShop {
	return &CityleagueResultShop{
		ShopId:         shopId,
		ShopName:       shopName,
		PrefectureId:   prefectureId,
		PrefectureName: prefectureName,
		Address:        address,
		URL:            url,
		EventShopName:  eventShopName,
		EventAddress:   eventAddress,
		Listed:         listed,
		EventCount:     eventCount,
		FirstDate:      firstDate,
		LastDate:       lastDate,
	}
}

// CityleagueResultShopEvent は、店舗で開催されたイベント1件と、その優勝者(1位)を表す。
type CityleagueResultShopEvent struct {
	OfficialEventId uint
	// デッキの種類(バトラボの分類)が付くシーズンかどうかを、受け取った側が見分けるのに使う
	CityleagueScheduleId string
	LeagueType           uint
	EventDate            time.Time
	// 1位の行が無いイベント・players に行が無い選手(名前の取り込みの遅れ)は空文字
	PlayerName string
	// 1位の行が無いイベントは空文字
	DeckCode string
}

func NewCityleagueResultShopEvent(
	officialEventId uint,
	cityleagueScheduleId string,
	leagueType uint,
	eventDate time.Time,
	playerName string,
	deckCode string,
) *CityleagueResultShopEvent {
	return &CityleagueResultShopEvent{
		OfficialEventId:      officialEventId,
		CityleagueScheduleId: cityleagueScheduleId,
		LeagueType:           leagueType,
		EventDate:            eventDate,
		PlayerName:           playerName,
		DeckCode:             deckCode,
	}
}

// PlayerCityleagueResult は「あるプレイヤーIDの入賞1件」を、開催イベントの情報込みで表す。
//
// イベント単位でまとめる CityleagueResult と違い、入賞1件を1要素として扱う。
// ホームの称号のパネルの「入賞したシティリーグ」は、自分の入賞を1件=1枚のカードとして
// 並べるため、イベント単位の入れ子は不要な一方、大会名・店舗名は各カードに必要になる。
// 呼び出し側(webapp)がイベント情報を別途引くとカード数だけ往復が増えるので、
// リポジトリ層で official_events を結合して1回の取得で完結させる。
type PlayerCityleagueResult struct {
	CityleagueScheduleId string
	OfficialEventId      uint
	LeagueType           uint
	EventDate            time.Time
	Rank                 uint
	Point                uint
	DeckCode             string
	EventTitle           string
	ShopName             string
	PrefectureName       string
	EnvironmentTitle     string
}

func NewPlayerCityleagueResult(
	cityleagueScheduleId string,
	officialEventId uint,
	leagueType uint,
	eventDate time.Time,
	rank uint,
	point uint,
	deckCode string,
	eventTitle string,
	shopName string,
	prefectureName string,
	environmentTitle string,
) *PlayerCityleagueResult {
	return &PlayerCityleagueResult{
		CityleagueScheduleId: cityleagueScheduleId,
		OfficialEventId:      officialEventId,
		LeagueType:           leagueType,
		EventDate:            eventDate,
		Rank:                 rank,
		Point:                point,
		DeckCode:             deckCode,
		EventTitle:           eventTitle,
		ShopName:             shopName,
		PrefectureName:       prefectureName,
		EnvironmentTitle:     environmentTitle,
	}
}

type CityleagueResult struct {
	CityleagueScheduleId string
	OfficialEventId      uint
	LeagueType           uint
	EventDate            time.Time
	EventResults         []*EventResult
}

func NewCityleagueResult(
	cityleagueScheduleId string,
	officialEventId uint,
	leagueType uint,
	eventDate time.Time,
	eventResults []*EventResult,
) *CityleagueResult {
	return &CityleagueResult{
		CityleagueScheduleId: cityleagueScheduleId,
		OfficialEventId:      officialEventId,
		LeagueType:           leagueType,
		EventDate:            eventDate,
		EventResults:         eventResults,
	}
}

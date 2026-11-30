package entity

type UserStat struct {
	UserId               string
	TotalRecords         int
	OfficialEventCount   int
	TonamelEventCount    int
	UnofficialEventCount int
	TotalMatches         int
	Wins                 int
	Losses               int
	WinRate              float64
	// OfficialEventTypes は参加した公式イベントを (種別, タイトル) ごとに数えた内訳。
	// 合計は OfficialEventCount と一致する。種類への振り分け(ジムバトル・シティリーグ等)は
	// タイトルの文言で決まり、その判定は表示側(webapp)が持つため、ここでは生の組で返す。
	// 集計していないときは nil。
	OfficialEventTypes []*OfficialEventTypeCount
}

// OfficialEventTypeCount は同じ (種別, タイトル) の公式イベントに何回参加したか。
// 同じイベントの記録が何件あっても1回と数える。
type OfficialEventTypeCount struct {
	TypeId uint
	Title  string
	Count  int
}

func NewUserStat(
	userId string,
	totalRecords int,
	officialEventCount int,
	tonamelEventCount int,
	unofficialEventCount int,
	totalMatches int,
	wins int,
	losses int,
	winRate float64,
) *UserStat {
	return &UserStat{
		UserId:               userId,
		TotalRecords:         totalRecords,
		OfficialEventCount:   officialEventCount,
		TonamelEventCount:    tonamelEventCount,
		UnofficialEventCount: unofficialEventCount,
		TotalMatches:         totalMatches,
		Wins:                 wins,
		Losses:               losses,
		WinRate:              winRate,
	}
}

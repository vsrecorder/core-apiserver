package usecase

import "time"

// yearLayout は year パラメータ(暦年)の形式。
const yearLayout = "2006"

// yearRange は year(暦年を表す "YYYY"。空文字なら now が属する年)を、その年の1月1日0時から
// 翌年1月1日0時(exclusive上限)までの期間に変換する。時刻計算は now のロケーション
// (Asia/Tokyo)で行う。
//
// season(チャンピオンシップシリーズ。秋始まり)とは別の区切りで、年のバトルレポートが使う。
func yearRange(year string, now time.Time) (fromDate time.Time, toDate time.Time, err error) {
	y := now.Year()

	if year != "" {
		t, perr := time.Parse(yearLayout, year)
		if perr != nil {
			return time.Time{}, time.Time{}, perr
		}
		y = t.Year()
	}

	fromDate = time.Date(y, time.January, 1, 0, 0, 0, 0, now.Location())

	return fromDate, fromDate.AddDate(1, 0, 0), nil
}

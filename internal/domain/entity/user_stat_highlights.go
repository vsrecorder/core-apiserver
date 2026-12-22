package entity

// UserStatMatchResult は、ハイライト(最長の連勝・いちばん対戦した日)を数えるための対戦1件。
// 対戦した順(古い順)に並べて使う。
type UserStatMatchResult struct {
	// EventDate は対戦した日(記録の開催日。YYYY-MM-DD)
	EventDate string
	Victory   bool
	Draw      bool
}

// UserStatWinStreak は期間の中でいちばん長く続いた連勝。
type UserStatWinStreak struct {
	Count int
	// FromDate / ToDate は連勝の最初と最後の対戦の日(YYYY-MM-DD)。1日の中で終わっていれば同じ日
	FromDate string
	ToDate   string
}

// UserStatBusiestDay は期間の中でいちばん多く対戦した日。
type UserStatBusiestDay struct {
	Date         string
	TotalMatches int
	Wins         int
	Losses       int
}

// UserStatHighlights は期間の中の「いちばん」を集めたもの(年のバトルレポートが使う)。
// 対戦が1つも無ければどちらも nil。勝ちが1つも無ければ LongestWinStreak は nil。
type UserStatHighlights struct {
	LongestWinStreak *UserStatWinStreak
	BusiestDay       *UserStatBusiestDay
}

// NewUserStatHighlights は、対戦した順(古い順)に並んだ対戦からハイライトを数える。
//
//   - 連勝は勝ちが続いた数。負けと引き分けで途切れる。同じ長さの連勝が複数あれば新しいほうを返す
//     (ふりかえりで思い出しやすいのは最近のほう)。
//   - いちばん対戦した日は対戦数で決める。同じ数なら勝ちの多い日、それも同じなら新しい日。
func NewUserStatHighlights(results []*UserStatMatchResult) *UserStatHighlights {
	highlights := &UserStatHighlights{}

	var current *UserStatWinStreak
	days := map[string]*UserStatBusiestDay{}
	// 日の並び(古い順)。map は順序を持たないので別に持つ
	var dayOrder []string

	for _, result := range results {
		if result.Victory {
			if current == nil {
				current = &UserStatWinStreak{FromDate: result.EventDate}
			}
			current.Count++
			current.ToDate = result.EventDate

			// >= なので、同じ長さなら後から来た(新しい)連勝で置き換わる
			if highlights.LongestWinStreak == nil || current.Count >= highlights.LongestWinStreak.Count {
				streak := *current
				highlights.LongestWinStreak = &streak
			}
		} else {
			current = nil
		}

		day, ok := days[result.EventDate]
		if !ok {
			day = &UserStatBusiestDay{Date: result.EventDate}
			days[result.EventDate] = day
			dayOrder = append(dayOrder, result.EventDate)
		}
		day.TotalMatches++
		if result.Victory {
			day.Wins++
		} else if !result.Draw {
			day.Losses++
		}
	}

	for _, date := range dayOrder {
		day := days[date]
		best := highlights.BusiestDay
		// dayOrder は古い順なので、同点のときに >= で置き換えれば新しい日が残る
		if best == nil ||
			day.TotalMatches > best.TotalMatches ||
			(day.TotalMatches == best.TotalMatches && day.Wins >= best.Wins) {
			highlights.BusiestDay = day
		}
	}

	return highlights
}

package entity

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewUserStatHighlights(t *testing.T) {
	win := func(date string) *UserStatMatchResult { return &UserStatMatchResult{EventDate: date, Victory: true} }
	loss := func(date string) *UserStatMatchResult { return &UserStatMatchResult{EventDate: date} }
	draw := func(date string) *UserStatMatchResult { return &UserStatMatchResult{EventDate: date, Draw: true} }

	t.Run("対戦が無ければどちらも無い", func(t *testing.T) {
		highlights := NewUserStatHighlights(nil)

		require.Nil(t, highlights.LongestWinStreak)
		require.Nil(t, highlights.BusiestDay)
	})

	t.Run("勝ちが無ければ連勝は無く、いちばん対戦した日だけ返す", func(t *testing.T) {
		highlights := NewUserStatHighlights([]*UserStatMatchResult{loss("2026-07-19"), loss("2026-07-19")})

		require.Nil(t, highlights.LongestWinStreak)
		require.Equal(t, &UserStatBusiestDay{Date: "2026-07-19", TotalMatches: 2, Wins: 0, Losses: 2}, highlights.BusiestDay)
	})

	t.Run("連勝は日をまたいで続き、負けで途切れる", func(t *testing.T) {
		highlights := NewUserStatHighlights([]*UserStatMatchResult{
			win("2026-07-01"),
			loss("2026-07-01"),
			win("2026-07-05"),
			win("2026-07-05"),
			win("2026-07-12"),
			loss("2026-07-12"),
			win("2026-07-20"),
		})

		require.Equal(t, &UserStatWinStreak{Count: 3, FromDate: "2026-07-05", ToDate: "2026-07-12"}, highlights.LongestWinStreak)
	})

	t.Run("引き分けでも連勝は途切れ、引き分けは負けに数えない", func(t *testing.T) {
		highlights := NewUserStatHighlights([]*UserStatMatchResult{
			win("2026-08-01"),
			win("2026-08-01"),
			draw("2026-08-01"),
			win("2026-08-01"),
		})

		require.Equal(t, 2, highlights.LongestWinStreak.Count)
		require.Equal(t, &UserStatBusiestDay{Date: "2026-08-01", TotalMatches: 4, Wins: 3, Losses: 0}, highlights.BusiestDay)
	})

	t.Run("同じ長さの連勝が複数あれば新しいほうを返す", func(t *testing.T) {
		highlights := NewUserStatHighlights([]*UserStatMatchResult{
			win("2026-03-01"),
			win("2026-03-01"),
			loss("2026-03-01"),
			win("2026-09-10"),
			win("2026-09-11"),
			loss("2026-09-11"),
		})

		require.Equal(t, &UserStatWinStreak{Count: 2, FromDate: "2026-09-10", ToDate: "2026-09-11"}, highlights.LongestWinStreak)
	})

	t.Run("いちばん対戦した日は対戦数で決め、同じ数なら勝ちの多い日、それも同じなら新しい日", func(t *testing.T) {
		// 対戦数で決まる
		highlights := NewUserStatHighlights([]*UserStatMatchResult{
			win("2026-05-01"), win("2026-05-01"),
			loss("2026-06-01"), loss("2026-06-01"), loss("2026-06-01"),
		})
		require.Equal(t, "2026-06-01", highlights.BusiestDay.Date)

		// 同じ数なら勝ちの多い日
		highlights = NewUserStatHighlights([]*UserStatMatchResult{
			win("2026-05-01"), win("2026-05-01"),
			win("2026-06-01"), loss("2026-06-01"),
		})
		require.Equal(t, "2026-05-01", highlights.BusiestDay.Date)

		// 勝ちも同じなら新しい日
		highlights = NewUserStatHighlights([]*UserStatMatchResult{
			win("2026-05-01"), loss("2026-05-01"),
			loss("2026-06-01"), win("2026-06-01"),
		})
		require.Equal(t, "2026-06-01", highlights.BusiestDay.Date)
	})
}

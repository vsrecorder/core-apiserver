package presenter

import (
	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

func NewUserStatHistoryResponse(
	userId string,
	period string,
	season string,
	year string,
	deckId string,
	regulationId uint,
	excludeDefaultMatches bool,
	history []*entity.UserStatMonthly,
) *dto.UserStatHistoryResponse {
	items := make([]dto.UserStatHistoryItem, 0, len(history))
	for _, h := range history {
		items = append(items, dto.UserStatHistoryItem{
			YearMonth:    h.YearMonth,
			TotalMatches: h.TotalMatches,
			Wins:         h.Wins,
			Losses:       h.Losses,
			WinRate:      h.WinRate,
		})
	}
	return &dto.UserStatHistoryResponse{
		UserId:                userId,
		Period:                period,
		Season:                season,
		Year:                  year,
		DeckId:                deckId,
		RegulationId:          regulationId,
		ExcludeDefaultMatches: excludeDefaultMatches,
		History:               items,
	}
}

func NewUserStatHighlightsResponse(
	userId string,
	year string,
	excludeDefaultMatches bool,
	highlights *entity.UserStatHighlights,
) *dto.UserStatHighlightsResponse {
	res := &dto.UserStatHighlightsResponse{
		UserId:                userId,
		Year:                  year,
		ExcludeDefaultMatches: excludeDefaultMatches,
	}

	if streak := highlights.LongestWinStreak; streak != nil {
		res.LongestWinStreak = &dto.UserStatWinStreakResponse{
			Count:    streak.Count,
			FromDate: streak.FromDate,
			ToDate:   streak.ToDate,
		}
	}
	if day := highlights.BusiestDay; day != nil {
		res.BusiestDay = &dto.UserStatBusiestDayResponse{
			Date:         day.Date,
			TotalMatches: day.TotalMatches,
			Wins:         day.Wins,
			Losses:       day.Losses,
		}
	}

	return res
}

package presenter

import (
	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

func NewUserStatResponse(
	stats *entity.UserStat,
	week string,
	yearMonth string,
	year string,
	environmentId string,
	season string,
	standardRegulationId string,
	regulationId uint,
	excludeDefaultMatches bool,
) *dto.UserStatResponse {
	// nil(集計していない)でも JSON では空配列にする
	types := make([]dto.OfficialEventTypeCountResponse, 0, len(stats.OfficialEventTypes))
	for _, t := range stats.OfficialEventTypes {
		types = append(types, dto.OfficialEventTypeCountResponse{
			TypeId: t.TypeId,
			Title:  t.Title,
			Count:  t.Count,
		})
	}

	return &dto.UserStatResponse{
		UserId:                stats.UserId,
		Week:                  week,
		YearMonth:             yearMonth,
		Year:                  year,
		EnvironmentId:         environmentId,
		Season:                season,
		StandardRegulationId:  standardRegulationId,
		RegulationId:          regulationId,
		ExcludeDefaultMatches: excludeDefaultMatches,
		TotalRecords:          stats.TotalRecords,
		OfficialEventCount:    stats.OfficialEventCount,
		TonamelEventCount:     stats.TonamelEventCount,
		UnofficialEventCount:  stats.UnofficialEventCount,
		TotalMatches:          stats.TotalMatches,
		Wins:                  stats.Wins,
		Losses:                stats.Losses,
		WinRate:               stats.WinRate,
		OfficialEventTypes:    types,
	}
}

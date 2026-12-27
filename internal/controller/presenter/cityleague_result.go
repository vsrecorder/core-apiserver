package presenter

import (
	"fmt"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

func NewCityleagueResultGetEventsResponse(
	count int,
	cityleagueResultEvents []*entity.CityleagueResultEvent,
) *dto.CityleagueResultGetEventsResponse {
	events := []*dto.CityleagueResultEventResponse{}

	for _, cityleagueResultEvent := range cityleagueResultEvents {
		events = append(events, &dto.CityleagueResultEventResponse{
			OfficialEventId: cityleagueResultEvent.OfficialEventId,
			LeagueType:      cityleagueResultEvent.LeagueType,
			Date: time.Date(
				cityleagueResultEvent.EventDate.Year(),
				cityleagueResultEvent.EventDate.Month(),
				cityleagueResultEvent.EventDate.Day(),
				0, 0, 0, 0, time.Local,
			),
			ShopName:       cityleagueResultEvent.ShopName,
			PrefectureName: cityleagueResultEvent.PrefectureName,
		})
	}

	return &dto.CityleagueResultGetEventsResponse{
		Count:  count,
		Events: events,
	}
}

func NewCityleagueResultGetWinnersResponse(
	count int,
	cityleagueResultWinners []*entity.CityleagueResultWinner,
) *dto.CityleagueResultGetWinnersResponse {
	winners := []*dto.CityleagueResultWinnerResponse{}

	for _, cityleagueResultWinner := range cityleagueResultWinners {
		winners = append(winners, &dto.CityleagueResultWinnerResponse{
			OfficialEventId:      cityleagueResultWinner.OfficialEventId,
			CityleagueScheduleId: cityleagueResultWinner.CityleagueScheduleId,
			PlayerName:           cityleagueResultWinner.PlayerName,
			DeckCode:             cityleagueResultWinner.DeckCode,
		})
	}

	return &dto.CityleagueResultGetWinnersResponse{
		Count:   count,
		Winners: winners,
	}
}

func NewCityleagueResultGetByDateResponse(
	leagueType uint,
	date time.Time,
	count int,
	cityleagueResults []*entity.CityleagueResult,
) *dto.CityleagueResultGetByDateResponse {
	eventResults := []*dto.EventResultResponse{}

	for _, cityleagueResult := range cityleagueResults {
		results := []*dto.ResultResponse{}

		for _, result := range cityleagueResult.EventResults {
			results = append(results, &dto.ResultResponse{
				PlayerId:   result.PlayerId,
				PlayerName: result.PlayerName,
				Rank:       result.Rank,
				Point:      result.Point,
				DeckCode:   result.DeckCode,
			})
		}

		eventResults = append(eventResults, &dto.EventResultResponse{
			CityleagueScheduleId: cityleagueResult.CityleagueScheduleId,
			OfficialEventId:      cityleagueResult.OfficialEventId,
			LeagueType:           cityleagueResult.LeagueType,
			Date:                 time.Date(cityleagueResult.EventDate.Year(), cityleagueResult.EventDate.Month(), cityleagueResult.EventDate.Day(), 0, 0, 0, 0, time.Local),
			EventDetailResultURL: fmt.Sprintf("https://players.pokemon-card.com/event/detail/%d/result", cityleagueResult.OfficialEventId),
			Results:              results,
		})
	}

	return &dto.CityleagueResultGetByDateResponse{
		CityleagueResultGetResponse: dto.CityleagueResultGetResponse{
			LeagueType:   leagueType,
			FromDate:     date.In(time.Local),
			ToDate:       date.In(time.Local),
			Count:        count,
			EventResults: eventResults,
		},
	}
}

func NewCityleagueResultGetByTermResponse(
	leagueType uint,
	fromDate time.Time,
	toDate time.Time,
	count int,
	cityleagueResults []*entity.CityleagueResult,
) *dto.CityleagueResultGetByDateResponse {
	eventResults := []*dto.EventResultResponse{}

	for _, cityleagueResult := range cityleagueResults {
		results := []*dto.ResultResponse{}

		for _, result := range cityleagueResult.EventResults {
			results = append(results, &dto.ResultResponse{
				PlayerId:   result.PlayerId,
				PlayerName: result.PlayerName,
				Rank:       result.Rank,
				Point:      result.Point,
				DeckCode:   result.DeckCode,
			})
		}

		eventResults = append(eventResults, &dto.EventResultResponse{
			CityleagueScheduleId: cityleagueResult.CityleagueScheduleId,
			OfficialEventId:      cityleagueResult.OfficialEventId,
			LeagueType:           cityleagueResult.LeagueType,
			Date:                 time.Date(cityleagueResult.EventDate.Year(), cityleagueResult.EventDate.Month(), cityleagueResult.EventDate.Day(), 0, 0, 0, 0, time.Local),
			EventDetailResultURL: fmt.Sprintf("https://players.pokemon-card.com/event/detail/%d/result", cityleagueResult.OfficialEventId),
			Results:              results,
		})
	}

	return &dto.CityleagueResultGetByDateResponse{
		CityleagueResultGetResponse: dto.CityleagueResultGetResponse{
			LeagueType:   leagueType,
			FromDate:     fromDate.In(time.Local),
			ToDate:       toDate.In(time.Local),
			Count:        count,
			EventResults: eventResults,
		},
	}
}

func NewCityleagueResultGetByOfficialEventIdResponse(
	cityleagueResult *entity.CityleagueResult,
) *dto.CityleagueResultGetByOfficialEventIdResponse {
	results := []*dto.ResultResponse{}

	for _, result := range cityleagueResult.EventResults {
		results = append(results, &dto.ResultResponse{
			PlayerId:   result.PlayerId,
			PlayerName: result.PlayerName,
			Rank:       result.Rank,
			Point:      result.Point,
			DeckCode:   result.DeckCode,
		})
	}

	return &dto.CityleagueResultGetByOfficialEventIdResponse{
		EventResultResponse: dto.EventResultResponse{
			CityleagueScheduleId: cityleagueResult.CityleagueScheduleId,
			OfficialEventId:      cityleagueResult.OfficialEventId,
			LeagueType:           cityleagueResult.LeagueType,
			Date:                 time.Date(cityleagueResult.EventDate.Year(), cityleagueResult.EventDate.Month(), cityleagueResult.EventDate.Day(), 0, 0, 0, 0, time.Local),
			EventDetailResultURL: fmt.Sprintf("https://players.pokemon-card.com/event/detail/%d/result", cityleagueResult.OfficialEventId),
			Results:              results,
		},
	}
}

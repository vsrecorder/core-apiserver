package presenter

import (
	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

func NewDeckUsageStatResponse(
	stat *entity.DeckUsageStat,
	week string,
	yearMonth string,
	year string,
	environmentId string,
	season string,
	standardRegulationId string,
	regulationId uint,
) *dto.DeckUsageStatResponse {
	decks := []*dto.DeckUsageItemResponse{}
	for _, deck := range stat.Decks {
		pokemonSprites := []*dto.PokemonSpriteResponse{}
		for _, pokemonSprite := range deck.PokemonSprites {
			pokemonSprites = append(pokemonSprites, &dto.PokemonSpriteResponse{
				ID:       pokemonSprite.ID,
				Position: pokemonSprite.Position,
			})
		}

		deckPokemonSprites := []*dto.PokemonSpriteResponse{}
		for _, pokemonSprite := range deck.DeckPokemonSprites {
			deckPokemonSprites = append(deckPokemonSprites, &dto.PokemonSpriteResponse{
				ID:       pokemonSprite.ID,
				Position: pokemonSprite.Position,
			})
		}

		decks = append(decks, &dto.DeckUsageItemResponse{
			DeckId:             deck.DeckId,
			Name:               deck.Name,
			Count:              deck.Count,
			UsageRate:          deck.UsageRate,
			Wins:               deck.Wins,
			Losses:             deck.Losses,
			WinRate:            deck.WinRate,
			GameCount:          deck.GameCount,
			GoFirstCount:       deck.GoFirstCount,
			GoSecondCount:      deck.GoSecondCount,
			GoFirstRate:        deck.GoFirstRate,
			GoFirstWins:        deck.GoFirstWins,
			GoFirstWinRate:     deck.GoFirstWinRate,
			GoSecondWins:       deck.GoSecondWins,
			GoSecondWinRate:    deck.GoSecondWinRate,
			IgnoredCount:       deck.IgnoredCount,
			DefaultMatchCount:  deck.DefaultMatchCount,
			IgnoredMatchCount:  deck.IgnoredMatchCount,
			PokemonSprites:     pokemonSprites,
			DeckPokemonSprites: deckPokemonSprites,
		})
	}

	return &dto.DeckUsageStatResponse{
		UserId:               stat.UserId,
		Week:                 week,
		YearMonth:            yearMonth,
		Year:                 year,
		EnvironmentId:        environmentId,
		Season:               season,
		StandardRegulationId: standardRegulationId,
		RegulationId:         regulationId,
		TotalRecords:         stat.TotalRecords,
		Decks:                decks,
	}
}

func NewDeckCodeUsageStatResponse(stat *entity.DeckCodeUsageStat) *dto.DeckCodeUsageStatResponse {
	deckcodes := []*dto.DeckCodeUsageItemResponse{}
	for _, dc := range stat.DeckCodes {
		deckcodes = append(deckcodes, &dto.DeckCodeUsageItemResponse{
			DeckCodeId: dc.DeckCodeId,
			Count:      dc.Count,
			Wins:       dc.Wins,
			Losses:     dc.Losses,
			Draws:      dc.Draws,
			WinRate:    dc.WinRate,
		})
	}

	return &dto.DeckCodeUsageStatResponse{
		UserId:          stat.UserId,
		DeckId:          stat.DeckId,
		DeckCodes:       deckcodes,
		UnassignedCount: stat.UnassignedCount,
	}
}

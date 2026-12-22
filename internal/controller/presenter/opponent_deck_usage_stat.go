package presenter

import (
	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

func NewOpponentDeckUsageStatResponse(
	stat *entity.OpponentDeckUsageStat,
	week string,
	yearMonth string,
	year string,
	environmentId string,
	season string,
	standardRegulationId string,
	regulationId uint,
	deckId string,
	// 対戦ごとの勝敗(match_results)を含めるか
	withMatchResults bool,
) *dto.OpponentDeckUsageStatResponse {
	decks := []*dto.OpponentDeckUsageItemResponse{}
	for _, deck := range stat.Decks {
		pokemonSprites := []*dto.PokemonSpriteResponse{}
		for _, pokemonSprite := range deck.PokemonSprites {
			pokemonSprites = append(pokemonSprites, &dto.PokemonSpriteResponse{
				ID:       pokemonSprite.ID,
				Position: pokemonSprite.Position,
			})
		}

		var matchResults []*dto.OpponentDeckMatchResultResponse
		if withMatchResults {
			matchResults = make([]*dto.OpponentDeckMatchResultResponse, 0, len(deck.MatchResults))
			for _, r := range deck.MatchResults {
				matchResults = append(matchResults, &dto.OpponentDeckMatchResultResponse{
					Seq:    r.Seq,
					Result: r.Result,
				})
			}
		}

		decks = append(decks, &dto.OpponentDeckUsageItemResponse{
			DeckInfo:       deck.DeckInfo,
			Count:          deck.Count,
			UsageRate:      deck.UsageRate,
			Wins:           deck.Wins,
			Losses:         deck.Losses,
			WinRate:        deck.WinRate,
			PokemonSprites: pokemonSprites,
			MatchResults:   matchResults,
		})
	}

	return &dto.OpponentDeckUsageStatResponse{
		UserId:               stat.UserId,
		Week:                 week,
		YearMonth:            yearMonth,
		Year:                 year,
		EnvironmentId:        environmentId,
		Season:               season,
		StandardRegulationId: standardRegulationId,
		RegulationId:         regulationId,
		DeckId:               deckId,
		TotalMatches:         stat.TotalMatches,
		MatchesTruncated:     stat.Truncated,
		Decks:                decks,
	}
}

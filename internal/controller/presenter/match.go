package presenter

import (
	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

func NewMatchGetByIdResponse(
	match *entity.Match,
) *dto.MatchGetByIdResponse {
	gamesResponse := []*dto.GameResponse{}

	for _, game := range match.Games {
		gamesResponse = append(
			gamesResponse,
			&dto.GameResponse{
				ID:                  game.ID,
				CreatedAt:           game.CreatedAt,
				MatchId:             match.ID,
				UserId:              match.UserId,
				GoFirst:             game.GoFirst,
				WinningFlg:          game.WinningFlg,
				YourPrizeCards:      game.YourPrizeCards,
				OpponentsPrizeCards: game.OpponentsPrizeCards,
				Memo:                game.Memo,
			},
		)
	}

	pokemonSpritesResponse := []*dto.PokemonSpriteResponse{}
	for _, pokemonSprite := range match.PokemonSprites {
		pokemonSpritesResponse = append(pokemonSpritesResponse, &dto.PokemonSpriteResponse{
			ID:       pokemonSprite.ID,
			Position: pokemonSprite.Position,
		})
	}

	return &dto.MatchGetByIdResponse{
		MatchResponse: dto.MatchResponse{
			ID:                   match.ID,
			CreatedAt:            match.CreatedAt,
			RecordId:             match.RecordId,
			DeckId:               match.DeckId,
			DeckCodeId:           match.DeckCodeId,
			UserId:               match.UserId,
			OpponentsUserId:      match.OpponentsUserId,
			BO3Flg:               match.BO3Flg,
			GroupMatchFlg:        match.GroupMatchFlg,
			QualifyingRoundFlg:   match.QualifyingRoundFlg,
			FinalTournamentFlg:   match.FinalTournamentFlg,
			DefaultVictoryFlg:    match.DefaultVictoryFlg,
			DefaultDefeatFlg:     match.DefaultDefeatFlg,
			VictoryFlg:           match.VictoryFlg,
			DrawFlg:              match.DrawFlg,
			GroupMatchVictoryFlg: match.GroupMatchVictoryFlg,
			OpponentsDeckInfo:    match.OpponentsDeckInfo,
			Memo:                 match.Memo,
			Games:                gamesResponse,
			PokemonSprites:       pokemonSpritesResponse,
			Tags:                 newTagResponses(match.Tags),
			IgnoreStatsFlg:       match.IgnoreStatsFlg,
		},
	}
}

func NewMatchGetByRecordIdResponse(
	matches []*entity.Match,
) []*dto.MatchResponse {
	matchesResponse := []*dto.MatchResponse{}

	for _, match := range matches {
		gamesResponse := []*dto.GameResponse{}
		for _, game := range match.Games {
			gamesResponse = append(
				gamesResponse,
				&dto.GameResponse{
					ID:                  game.ID,
					CreatedAt:           game.CreatedAt,
					MatchId:             match.ID,
					UserId:              match.UserId,
					GoFirst:             game.GoFirst,
					WinningFlg:          game.WinningFlg,
					YourPrizeCards:      game.YourPrizeCards,
					OpponentsPrizeCards: game.OpponentsPrizeCards,
					Memo:                game.Memo,
				},
			)
		}

		pokemonSpritesResponse := []*dto.PokemonSpriteResponse{}
		for _, pokemonSprite := range match.PokemonSprites {
			pokemonSpritesResponse = append(pokemonSpritesResponse, &dto.PokemonSpriteResponse{
				ID:       pokemonSprite.ID,
				Position: pokemonSprite.Position,
			})
		}

		matchesResponse = append(
			matchesResponse,
			&dto.MatchResponse{
				ID:                   match.ID,
				CreatedAt:            match.CreatedAt,
				RecordId:             match.RecordId,
				DeckId:               match.DeckId,
				DeckCodeId:           match.DeckCodeId,
				UserId:               match.UserId,
				OpponentsUserId:      match.OpponentsUserId,
				BO3Flg:               match.BO3Flg,
				GroupMatchFlg:        match.GroupMatchFlg,
				QualifyingRoundFlg:   match.QualifyingRoundFlg,
				FinalTournamentFlg:   match.FinalTournamentFlg,
				DefaultVictoryFlg:    match.DefaultVictoryFlg,
				DefaultDefeatFlg:     match.DefaultDefeatFlg,
				VictoryFlg:           match.VictoryFlg,
				DrawFlg:              match.DrawFlg,
				GroupMatchVictoryFlg: match.GroupMatchVictoryFlg,
				OpponentsDeckInfo:    match.OpponentsDeckInfo,
				Memo:                 match.Memo,
				Games:                gamesResponse,
				PokemonSprites:       pokemonSpritesResponse,
				Tags:                 newTagResponses(match.Tags),
				IgnoreStatsFlg:       match.IgnoreStatsFlg,
			},
		)
	}

	return matchesResponse
}

func NewMatchCreateResponse(
	match *entity.Match,
) *dto.MatchCreateResponse {
	gamesResponse := []*dto.GameResponse{}

	for _, game := range match.Games {
		gamesResponse = append(
			gamesResponse,
			&dto.GameResponse{
				ID:                  game.ID,
				CreatedAt:           game.CreatedAt,
				MatchId:             match.ID,
				UserId:              match.UserId,
				GoFirst:             game.GoFirst,
				WinningFlg:          game.WinningFlg,
				YourPrizeCards:      game.YourPrizeCards,
				OpponentsPrizeCards: game.OpponentsPrizeCards,
				Memo:                game.Memo,
			},
		)
	}

	pokemonSpritesResponse := []*dto.PokemonSpriteResponse{}
	for _, pokemonSprite := range match.PokemonSprites {
		pokemonSpritesResponse = append(pokemonSpritesResponse, &dto.PokemonSpriteResponse{
			ID:       pokemonSprite.ID,
			Position: pokemonSprite.Position,
		})
	}

	return &dto.MatchCreateResponse{
		MatchResponse: dto.MatchResponse{
			ID:                   match.ID,
			CreatedAt:            match.CreatedAt,
			RecordId:             match.RecordId,
			DeckId:               match.DeckId,
			DeckCodeId:           match.DeckCodeId,
			UserId:               match.UserId,
			OpponentsUserId:      match.OpponentsUserId,
			BO3Flg:               match.BO3Flg,
			GroupMatchFlg:        match.GroupMatchFlg,
			QualifyingRoundFlg:   match.QualifyingRoundFlg,
			FinalTournamentFlg:   match.FinalTournamentFlg,
			DefaultVictoryFlg:    match.DefaultVictoryFlg,
			DefaultDefeatFlg:     match.DefaultDefeatFlg,
			VictoryFlg:           match.VictoryFlg,
			DrawFlg:              match.DrawFlg,
			GroupMatchVictoryFlg: match.GroupMatchVictoryFlg,
			OpponentsDeckInfo:    match.OpponentsDeckInfo,
			Memo:                 match.Memo,
			Games:                gamesResponse,
			PokemonSprites:       pokemonSpritesResponse,
			Tags:                 newTagResponses(match.Tags),
			IgnoreStatsFlg:       match.IgnoreStatsFlg,
		},
	}
}

func NewMatchUpdateResponse(
	match *entity.Match,
) *dto.MatchUpdateResponse {
	gamesResponse := []*dto.GameResponse{}

	for _, game := range match.Games {
		gamesResponse = append(
			gamesResponse,
			&dto.GameResponse{
				ID:                  game.ID,
				CreatedAt:           game.CreatedAt,
				MatchId:             match.ID,
				UserId:              match.UserId,
				GoFirst:             game.GoFirst,
				WinningFlg:          game.WinningFlg,
				YourPrizeCards:      game.YourPrizeCards,
				OpponentsPrizeCards: game.OpponentsPrizeCards,
				Memo:                game.Memo,
			},
		)
	}

	pokemonSpritesResponse := []*dto.PokemonSpriteResponse{}
	for _, pokemonSprite := range match.PokemonSprites {
		pokemonSpritesResponse = append(pokemonSpritesResponse, &dto.PokemonSpriteResponse{
			ID:       pokemonSprite.ID,
			Position: pokemonSprite.Position,
		})
	}

	return &dto.MatchUpdateResponse{
		MatchResponse: dto.MatchResponse{
			ID:                   match.ID,
			CreatedAt:            match.CreatedAt,
			RecordId:             match.RecordId,
			DeckId:               match.DeckId,
			DeckCodeId:           match.DeckCodeId,
			UserId:               match.UserId,
			OpponentsUserId:      match.OpponentsUserId,
			BO3Flg:               match.BO3Flg,
			GroupMatchFlg:        match.GroupMatchFlg,
			QualifyingRoundFlg:   match.QualifyingRoundFlg,
			FinalTournamentFlg:   match.FinalTournamentFlg,
			DefaultVictoryFlg:    match.DefaultVictoryFlg,
			DefaultDefeatFlg:     match.DefaultDefeatFlg,
			VictoryFlg:           match.VictoryFlg,
			DrawFlg:              match.DrawFlg,
			GroupMatchVictoryFlg: match.GroupMatchVictoryFlg,
			OpponentsDeckInfo:    match.OpponentsDeckInfo,
			Memo:                 match.Memo,
			Games:                gamesResponse,
			PokemonSprites:       pokemonSpritesResponse,
			Tags:                 newTagResponses(match.Tags),
			IgnoreStatsFlg:       match.IgnoreStatsFlg,
		},
	}
}

func NewMatchGetSummariesResponse(
	summaries []*entity.MatchSummary,
) *dto.MatchGetSummariesResponse {
	summariesResponse := []*dto.MatchSummaryResponse{}

	for _, summary := range summaries {
		summariesResponse = append(
			summariesResponse,
			&dto.MatchSummaryResponse{
				RecordId:      summary.RecordId,
				Total:         summary.Total,
				Wins:          summary.Wins,
				Losses:        summary.Losses,
				Draws:         summary.Draws,
				HasGroupMatch: summary.HasGroupMatch,
				HasBo3:        summary.HasBo3,
				LastMatchAt:   summary.LastMatchAt,
			},
		)
	}

	return &dto.MatchGetSummariesResponse{
		Summaries: summariesResponse,
	}
}

func NewMatchGetNextTriesResponse(
	nextTries []*entity.MatchNextTry,
) *dto.MatchGetNextTriesResponse {
	res := []*dto.MatchNextTryResponse{}

	for _, nextTry := range nextTries {
		sprites := []*dto.PokemonSpriteResponse{}
		for _, sprite := range nextTry.PokemonSprites {
			sprites = append(sprites, &dto.PokemonSpriteResponse{ID: sprite.ID, Position: sprite.Position})
		}

		res = append(res, &dto.MatchNextTryResponse{
			MatchId:  nextTry.MatchId,
			RecordId: nextTry.RecordId,
			DeckId:   nextTry.DeckId,
			// DATE は UTC 0時で返るので、そのまま暦日として書く(時間帯を変えると日がずれる)
			EventDate:         nextTry.EventDate.Format("2006-01-02"),
			OpponentsDeckInfo: nextTry.OpponentsDeckInfo,
			VictoryFlg:        nextTry.VictoryFlg,
			DrawFlg:           nextTry.DrawFlg,
			PokemonSprites:    sprites,
			Text:              nextTry.Text,
		})
	}

	return &dto.MatchGetNextTriesResponse{NextTries: res}
}

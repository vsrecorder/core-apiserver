package infrastructure

import (
	"context"
	"database/sql"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// matchNextTryScanFactor は、行の中身が空でないものを limit 件そろえるために、DB から読む行数の倍率。
// LIKE で拾った行のうち、行の頭が文の途中にあるもの・中身が空のものは Go 側で落とすので、少し多めに読む。
const matchNextTryScanFactor = 5

// matchNextTryResult は FindNextTriesByUserId のクエリの1行。
type matchNextTryResult struct {
	MatchId           string
	RecordId          string
	DeckId            sql.NullString
	EventDate         time.Time
	OpponentsDeckInfo string
	VictoryFlg        bool
	DrawFlg           bool
	Memo              string
	Sprite1           string
	Sprite2           string
}

func (i *Match) FindNextTriesByUserId(
	ctx context.Context,
	userId string,
	deckId string,
	excludeRecordId string,
	since time.Time,
	limit int,
) ([]*entity.MatchNextTry, error) {
	if limit <= 0 {
		return []*entity.MatchNextTry{}, nil
	}

	var results []matchNextTryResult

	// 認可はこのクエリの WHERE(matches.user_id と records.user_id)で完結させる。
	// デッキは記録のものを使う(対戦のデッキは記録に従う。core #117)。
	// 開催日が無い記録は作成日で数える。日付の比べ方は暦日(GORM の DATE は UTC 0時で返るため、
	// 引数も 'YYYY-MM-DD' の文字列で渡して date として比べる)。
	tx := dbWithDeadline(ctx, i.db).Table(
		"matches",
	).Select(`
		matches.id AS match_id,
		matches.record_id AS record_id,
		records.deck_id AS deck_id,
		COALESCE(records.event_date, records.created_at::date) AS event_date,
		COALESCE(matches.opponents_deck_info, '') AS opponents_deck_info,
		matches.victory_flg AS victory_flg,
		matches.draw_flg AS draw_flg,
		matches.memo AS memo,
		COALESCE(s1.pokemon_sprite_id, '') AS sprite1,
		COALESCE(s2.pokemon_sprite_id, '') AS sprite2`,
	).Joins(
		"JOIN records ON records.id = matches.record_id AND records.deleted_at IS NULL",
	).Joins(
		// 相手のデッキのスプライト。主キーが (match_id, position) なので行は増えない
		"LEFT JOIN match_pokemon_sprites s1 ON s1.match_id = matches.id AND s1.position = 1",
	).Joins(
		"LEFT JOIN match_pokemon_sprites s2 ON s2.match_id = matches.id AND s2.position = 2",
	).Where(
		"matches.user_id = ? AND records.user_id = ? AND matches.deleted_at IS NULL",
		userId, userId,
	).Where(
		"matches.memo LIKE ?", "%"+entity.MatchNextTryLabel+"%",
	).Where(
		"COALESCE(records.event_date, records.created_at::date) >= ?::date", since.Format("2006-01-02"),
	)

	if deckId != "" {
		tx = tx.Where("records.deck_id = ?", deckId)
	}
	if excludeRecordId != "" {
		tx = tx.Where("records.id <> ?", excludeRecordId)
	}

	tx = tx.Order(
		"event_date DESC, matches.created_at DESC, matches.id DESC",
	).Limit(limit * matchNextTryScanFactor).Scan(&results)

	if tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	nextTries := make([]*entity.MatchNextTry, 0, limit)
	for _, result := range results {
		text := entity.ExtractMatchNextTry(result.Memo)
		if text == "" {
			continue
		}

		sprites := []*entity.PokemonSprite{}
		if result.Sprite1 != "" {
			sprites = append(sprites, entity.NewPokemonSpriteWithPosition(result.Sprite1, 1))
		}
		if result.Sprite2 != "" {
			sprites = append(sprites, entity.NewPokemonSpriteWithPosition(result.Sprite2, 2))
		}

		nextTries = append(nextTries, &entity.MatchNextTry{
			MatchId:           result.MatchId,
			RecordId:          result.RecordId,
			DeckId:            result.DeckId.String,
			EventDate:         result.EventDate,
			OpponentsDeckInfo: result.OpponentsDeckInfo,
			VictoryFlg:        result.VictoryFlg,
			DrawFlg:           result.DrawFlg,
			PokemonSprites:    sprites,
			Text:              text,
		})
		if len(nextTries) == limit {
			break
		}
	}

	return nextTries, nil
}

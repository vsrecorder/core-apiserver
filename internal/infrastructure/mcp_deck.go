package infrastructure

import (
	"context"
	"database/sql"
	"fmt"

	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

type McpDeck struct {
	db *gorm.DB
}

func NewMcpDeck(
	db *gorm.DB,
) repository.McpDeckInterface {
	return &McpDeck{db}
}

type mcpDeckRow struct {
	ID        string
	CreatedOn string
	Archived  bool
	Name      string
}

// 作成日は SQL で文字列にする。created_at は日本時間の壁時計の値を持つ TIMESTAMP(タイムゾーンなし)で、
// to_char はそれを変換せずに年月日へ直す。time.Time で受けて Go 側で整形すると、接続や
// プロセスのタイムゾーンしだいで前日・翌日にずれる。
const mcpDeckSelect = `
	d.id                                AS id,
	to_char(d.created_at, 'YYYY-MM-DD') AS created_on,
	(d.archived_at IS NOT NULL)         AS archived,
	d.name                              AS name`

type mcpLatestDeckCodeRow struct {
	DeckId string
	Code   *string
}

type mcpDeckVersionRow struct {
	ID        string
	CreatedOn string
	Code      *string
	Memo      *string
}

type mcpDeckNameRow struct {
	ID   string
	Name string
}

func (i *McpDeck) FindByUserId(
	ctx context.Context,
	userId string,
	filter *entity.McpDeckFilter,
) ([]*entity.McpDeck, error) {
	tx := i.db.WithContext(ctx).
		Table("decks AS d").
		Select(mcpDeckSelect).
		Where("d.user_id = ? AND d.deleted_at IS NULL", userId)

	if !filter.IncludeArchived {
		tx = tx.Where("d.archived_at IS NULL")
	}

	if filter.Cursor != "" {
		tx = tx.Where("d.id < ?", filter.Cursor)
	}

	// ID(ULID)の降順 = 作成の新しい順。created_at ではなく ID だけで並べるのは、順序が一意に決まり、
	// 続きの位置を ID 1つで正確に指せるため(McpRecord と同じ考え方)。
	var rows []*mcpDeckRow
	if err := tx.Order("d.id DESC").Limit(filter.Limit).Scan(&rows).Error; err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	return i.newMcpDecks(ctx, rows, userId)
}

func (i *McpDeck) FindByIdAndUserId(
	ctx context.Context,
	id string,
	userId string,
) (*entity.McpDeck, error) {
	var rows []*mcpDeckRow

	// user_id を条件から外さないこと。デッキの ID は公開のデッキから誰でも知り得る。
	err := i.db.WithContext(ctx).
		Table("decks AS d").
		Select(mcpDeckSelect).
		Where("d.id = ? AND d.user_id = ? AND d.deleted_at IS NULL", id, userId).
		Limit(1).
		Scan(&rows).Error
	if err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	if len(rows) == 0 {
		return nil, apperror.ErrRecordNotFound
	}

	decks, err := i.newMcpDecks(ctx, rows, userId)
	if err != nil {
		return nil, err
	}

	return decks[0], nil
}

/*
 * newMcpDecks は行をエンティティへ詰め替え、最新のデッキコード・タグ・スプライトをそれぞれ
 * 1クエリでまとめて引いて付ける(デッキが何件でもクエリは3本)。
 *
 * デッキコードは userId が作ったものだけを見る。deck_codes.deck_id は、今は保存時に本人のデッキか
 * 検証しているが(usecase/ownership.go)、それ以前に他人のデッキへ足されたバージョンが残っていても、
 * 他人が登録したコードを出さないため。タグも同じ理由で、userId のものとプリセットだけを付ける。
 */
func (i *McpDeck) newMcpDecks(
	ctx context.Context,
	rows []*mcpDeckRow,
	userId string,
) ([]*entity.McpDeck, error) {
	decks := make([]*entity.McpDeck, 0, len(rows))
	if len(rows) == 0 {
		return decks, nil
	}

	deckIds := make([]string, 0, len(rows))
	for _, row := range rows {
		deckIds = append(deckIds, row.ID)
	}

	// 「最新」の決め方は既存のデッキ一覧(infrastructure.Deck)と同じ(作成の新しい順、同時刻なら更新の新しい順)。
	var codeRows []*mcpLatestDeckCodeRow
	err := i.db.WithContext(ctx).
		Table("deck_codes AS dc").
		Select("DISTINCT ON (dc.deck_id) dc.deck_id AS deck_id, dc.code AS code").
		Where("dc.deck_id IN ? AND dc.user_id = ? AND dc.deleted_at IS NULL", deckIds, userId).
		Order("dc.deck_id, dc.created_at DESC, dc.updated_at DESC").
		Scan(&codeRows).Error
	if err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	codeByDeckId := make(map[string]string, len(codeRows))
	for _, row := range codeRows {
		codeByDeckId[row.DeckId] = stringOrEmpty(row.Code)
	}

	tagsByDeckId, err := findTagsByDeckIds(ctx, i.db, deckIds)
	if err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	spritesByDeckId, err := findDeckPokemonSpritesByDeckIds(ctx, i.db, deckIds)
	if err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	for _, row := range rows {
		decks = append(decks, &entity.McpDeck{
			ID:               row.ID,
			CreatedOn:        row.CreatedOn,
			Archived:         row.Archived,
			Name:             row.Name,
			LatestDeckCode:   codeByDeckId[row.ID],
			Tags:             mcpOwnTagNames(tagsByDeckId[row.ID], userId),
			PokemonSpriteIds: mcpSpriteIds(spritesByDeckId[row.ID]),
			PokemonNames:     []string{},
		})
	}

	return decks, nil
}

func (i *McpDeck) FindVersionsByDeckIdAndUserId(
	ctx context.Context,
	deckId string,
	userId string,
) ([]*entity.McpDeckVersion, error) {
	// user_id を条件から外さないこと(理由は newMcpDecks のコメントを参照)。
	var rows []*mcpDeckVersionRow
	err := i.db.WithContext(ctx).
		Table("deck_codes AS dc").
		// メモは先頭だけを読み、バージョンは新しい順に上限の数まで(entity/mcp_limit.go)。
		// 上限から外れた古いバージョンで記録した対戦は、usecase が「どのバージョンにも入らない対戦」に足す。
		Select(fmt.Sprintf(
			"dc.id AS id, to_char(dc.created_at, 'YYYY-MM-DD') AS created_on, dc.code AS code, LEFT(dc.memo, %d) AS memo",
			mcpMemoReadLength(entity.McpDeckVersionMemoMaxLength),
		)).
		Where("dc.deck_id = ? AND dc.user_id = ? AND dc.deleted_at IS NULL", deckId, userId).
		Order("dc.created_at DESC, dc.updated_at DESC, dc.id DESC").
		Limit(entity.McpDeckVersionsMaxCount).
		Scan(&rows).Error
	if err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	versions := make([]*entity.McpDeckVersion, 0, len(rows))
	if len(rows) == 0 {
		return versions, nil
	}

	deckCodeIds := make([]string, 0, len(rows))
	for _, row := range rows {
		deckCodeIds = append(deckCodeIds, row.ID)
	}

	tagsByDeckCodeId, err := findTagsByDeckCodeIds(ctx, i.db, deckCodeIds)
	if err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	spritesByDeckCodeId, err := findDeckCodePokemonSpritesByDeckCodeIds(ctx, i.db, deckCodeIds)
	if err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	for _, row := range rows {
		versions = append(versions, &entity.McpDeckVersion{
			ID:               row.ID,
			CreatedOn:        row.CreatedOn,
			DeckCode:         stringOrEmpty(row.Code),
			Memo:             stringOrEmpty(row.Memo),
			Tags:             mcpOwnTagNames(tagsByDeckCodeId[row.ID], userId),
			PokemonSpriteIds: mcpSpriteIds(spritesByDeckCodeId[row.ID]),
			PokemonNames:     []string{},
		})
	}

	return versions, nil
}

func (i *McpDeck) FindNamesByIdsAndUserId(
	ctx context.Context,
	deckIds []string,
	userId string,
) (map[string]string, error) {
	names := map[string]string{}
	if len(deckIds) == 0 {
		return names, nil
	}

	var rows []*mcpDeckNameRow
	err := i.db.WithContext(ctx).
		Table("decks AS d").
		Select("d.id AS id, d.name AS name").
		Where("d.id IN ? AND d.user_id = ? AND d.deleted_at IS NULL", deckIds, userId).
		Scan(&rows).Error
	if err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	for _, row := range rows {
		names[row.ID] = row.Name
	}

	return names, nil
}

// mcpOwnTagNames は tags のうち userId のものとプリセットの名前を返す(newMcpDecks のコメントを参照)。
func mcpOwnTagNames(tags []*entity.Tag, userId string) []string {
	names := make([]string, 0, len(tags))
	for _, tag := range tags {
		if tag.PresetFlg || tag.UserId == userId {
			names = append(names, tag.Name)
		}
	}

	return names
}

func mcpSpriteIds(sprites []*entity.PokemonSprite) []string {
	ids := make([]string, 0, len(sprites))
	for _, sprite := range sprites {
		ids = append(ids, sprite.ID)
	}

	return ids
}

type mcpDeckCodeVersionRow struct {
	DeckId    string
	DeckName  string
	CreatedOn string
	Latest    bool
}

func (i *McpDeck) FindVersionByDeckCodeAndUserId(
	ctx context.Context,
	deckCode string,
	userId string,
) (*entity.McpDeckCodeVersion, error) {
	// バージョンとデッキの両方で user_id を条件にする(理由は newMcpDecks のコメントを参照)。
	// 「最新のバージョンか」は、FindVersionsByDeckIdAndUserId と同じ並び(作成日時・更新日時・ID)で
	// それより新しい本人のバージョンが無いかで決める。
	var rows []*mcpDeckCodeVersionRow
	err := i.db.WithContext(ctx).
		Table("deck_codes AS dc").
		Joins("JOIN decks AS d ON d.id = dc.deck_id").
		Select(`d.id AS deck_id, d.name AS deck_name, to_char(dc.created_at, 'YYYY-MM-DD') AS created_on,
			NOT EXISTS (
				SELECT 1 FROM deck_codes AS newer
				WHERE newer.deck_id = dc.deck_id AND newer.user_id = dc.user_id AND newer.deleted_at IS NULL
					AND (newer.created_at, newer.updated_at, newer.id) > (dc.created_at, dc.updated_at, dc.id)
			) AS latest`).
		Where("dc.code = ? AND dc.user_id = ? AND dc.deleted_at IS NULL", deckCode, userId).
		Where("d.user_id = ? AND d.deleted_at IS NULL", userId).
		Order("dc.created_at DESC, dc.updated_at DESC, dc.id DESC").
		Limit(1).
		Scan(&rows).Error
	if err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	if len(rows) == 0 {
		return nil, apperror.ErrRecordNotFound
	}

	row := rows[0]
	return &entity.McpDeckCodeVersion{
		DeckId:    row.DeckId,
		DeckName:  row.DeckName,
		CreatedOn: row.CreatedOn,
		Latest:    row.Latest,
	}, nil
}

// mcpUnownedDeckCodeRow は、ClassifyUnownedDeckCode の問い合わせの結果。
type mcpUnownedDeckCodeRow struct {
	DeletedVersion bool
	DeletedDeck    bool
	StrayVersion   bool
	OtherUser      bool
}

func (i *McpDeck) ClassifyUnownedDeckCode(
	ctx context.Context,
	deckCode string,
	userId string,
) (entity.McpRejectedDeckCodeKind, error) {
	// 断ったときにだけ流す(deck_codes.code に索引は無いが、断るのは日に数回なので足さない)。
	// 削除済みの行も数えるので、gorm の論理削除の条件が付かない Raw で書く。
	var row mcpUnownedDeckCodeRow
	err := i.db.WithContext(ctx).Raw(`
		SELECT
			COALESCE(bool_or(dc.user_id = @uid AND dc.deleted_at IS NOT NULL
				AND d.user_id = @uid AND d.deleted_at IS NULL), false) AS deleted_version,
			COALESCE(bool_or(dc.user_id = @uid AND d.user_id = @uid AND d.deleted_at IS NOT NULL), false) AS deleted_deck,
			COALESCE(bool_or(dc.user_id = @uid AND (d.id IS NULL OR d.user_id <> @uid)), false) AS stray_version,
			COALESCE(bool_or(dc.user_id <> @uid), false) AS other_user
		FROM deck_codes AS dc
		LEFT JOIN decks AS d ON d.id = dc.deck_id
		WHERE dc.code = @code`,
		sql.Named("uid", userId), sql.Named("code", deckCode),
	).Scan(&row).Error
	if err != nil {
		logError(ctx, err)
		return "", wrapError(err)
	}

	switch {
	case row.DeletedVersion:
		return entity.McpRejectedDeckCodeDeletedVersion, nil
	case row.DeletedDeck:
		return entity.McpRejectedDeckCodeDeletedDeck, nil
	case row.StrayVersion:
		return entity.McpRejectedDeckCodeStrayVersion, nil
	case row.OtherUser:
		return entity.McpRejectedDeckCodeOtherUser, nil
	default:
		return entity.McpRejectedDeckCodeUnregistered, nil
	}
}

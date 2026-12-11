package infrastructure

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

type McpRecord struct {
	db *gorm.DB
}

func NewMcpRecord(
	db *gorm.DB,
) repository.McpRecordInterface {
	return &McpRecord{db}
}

// mcpRecordRow は mcpRecordSelect の1行。参照先が無い列は NULL になるためポインタで受ける。
type mcpRecordRow struct {
	ID             string
	CreatedAt      time.Time
	EventDate      *time.Time
	IgnoreStatsFlg bool
	Memo           *string

	OfficialEventId   *uint
	TonamelEventId    *string
	UnofficialEventId *string

	OfficialEventTitle       *string
	OfficialEventTypeName    *string
	OfficialEventLeagueTitle *string
	OfficialEventShopName    *string
	OfficialEventVenue       *string
	TonamelEventTitle        *string
	UnofficialEventTitle     *string

	DeckId         *string
	DeckName       *string
	DeckCodeId     *string
	DeckCode       *string
	RegulationName *string
}

// mcpRecordSelect は記録1件ぶんの SELECT 句。メモは先頭の memoLength 文字だけを読む
// (全文を読んでから切るのでは、読み込んだ分のメモリを使ってしまう。entity/mcp_limit.go)。
// 読む長さは呼び出し側の定数なので、引数にせず SQL に書き込む。
func mcpRecordSelect(memoLength int) string {
	return fmt.Sprintf(mcpRecordSelectFormat, memoLength)
}

const mcpRecordSelectFormat = `
	r.id                  AS id,
	r.created_at          AS created_at,
	r.event_date          AS event_date,
	r.ignore_stats_flg    AS ignore_stats_flg,
	LEFT(r.memo, %d)      AS memo,
	r.official_event_id   AS official_event_id,
	r.tonamel_event_id    AS tonamel_event_id,
	r.unofficial_event_id AS unofficial_event_id,
	oe.title              AS official_event_title,
	oe.type_name          AS official_event_type_name,
	oe.league_title       AS official_event_league_title,
	oe.shop_name          AS official_event_shop_name,
	oe.venue              AS official_event_venue,
	te.title              AS tonamel_event_title,
	ue.title              AS unofficial_event_title,
	d.id                  AS deck_id,
	d.name                AS deck_name,
	dc.id                 AS deck_code_id,
	dc.code               AS deck_code,
	reg.name              AS regulation_name`

/*
 * mcpRecordJoins は記録に、名前を引くための参照先を繋ぐ。1記録につき各参照先は高々1行なので、
 * 繋いでも記録の行数は増えない。
 *
 * 自由形式イベントとデッキは「その記録の持ち主のもの」に限って繋ぐ(user_id の一致)。
 * 参照先が本人のものかは今は保存時に検証しているが(usecase/ownership.go)、それ以前に作られた
 * 記録が他人のイベントやデッキを指している場合に、他人が付けた名前を外部へ出さないため。
 * デッキコードは繋いだデッキ(=本人のデッキ)に属するものに限る。
 *
 * 削除済みのイベント・デッキ・デッキコードは繋がない(名前は空になる)。利用者が消したものを、
 * 記録に残った ID をたどって外部へ出さない。
 */
const mcpRecordJoins = `
	LEFT JOIN official_events oe
	       ON oe.id = r.official_event_id
	LEFT JOIN tonamel_events te
	       ON te.id = r.tonamel_event_id
	LEFT JOIN unofficial_events ue
	       ON ue.id = r.unofficial_event_id AND ue.user_id = r.user_id AND ue.deleted_at IS NULL
	LEFT JOIN decks d
	       ON d.id = r.deck_id AND d.user_id = r.user_id AND d.deleted_at IS NULL
	LEFT JOIN deck_codes dc
	       ON dc.id = r.deck_code_id AND dc.deck_id = d.id AND dc.user_id = r.user_id AND dc.deleted_at IS NULL
	LEFT JOIN regulations reg
	       ON reg.id = r.regulation_id`

// 対戦した日の新しい順。未設定(NULL)は最後。同じ日は ID(ULID)の新しい順にする。
// created_at ではなく ID を使うのは、同じ時刻に作られた記録があっても順序が一意に決まり、
// 続きの位置(McpRecordCursor)が1件を正確に指せるため。
const mcpRecordOrder = "r.event_date DESC NULLS LAST, r.id DESC"

func (i *McpRecord) FindByUserId(
	ctx context.Context,
	userId string,
	filter *entity.McpRecordFilter,
) ([]*entity.McpRecord, error) {
	tx := i.db.WithContext(ctx).
		Table("records AS r").
		Select(mcpRecordSelect(mcpMemoReadLength(entity.McpRecordListMemoMaxLength))).
		Joins(mcpRecordJoins).
		Where("r.user_id = ? AND r.deleted_at IS NULL", userId)

	// 日付は文字列を DATE に直して比べる。time.Time で渡すと、接続のタイムゾーンしだいで
	// 暦日が1日ずれる(event_date は時刻を持たない DATE)。
	if filter.From != "" {
		tx = tx.Where("r.event_date >= CAST(? AS DATE)", filter.From)
	}
	if filter.To != "" {
		tx = tx.Where("r.event_date <= CAST(? AS DATE)", filter.To)
	}

	if filter.DeckId != "" {
		tx = tx.Where("r.deck_id = ?", filter.DeckId)
	}

	// 既存の一覧(infrastructure.Record.FindByUserId)と同じ判定。
	switch filter.EventType {
	case entity.McpEventTypeOfficial:
		tx = tx.Where("r.official_event_id != 0")
	case entity.McpEventTypeTonamel:
		tx = tx.Where("r.tonamel_event_id != ''")
	case entity.McpEventTypeUnofficial:
		tx = tx.Where("r.unofficial_event_id != ''")
	}

	// 公式イベントの種別。上で繋いだ公式イベント(oe)の種別の ID で絞る
	// (公式イベントに紐づかない記録は oe が NULL なので当たらない)。
	if filter.EventCategory != "" {
		tx = tx.Where("oe.type_id = ?", entity.McpOfficialEventTypeId(filter.EventCategory))
	}

	if cursor := filter.Cursor; cursor != nil {
		if cursor.EventDate != "" {
			// 日付のある区間の途中。より古い日・同じ日でより古い ID・日付の無いもの(最後に並ぶ)が続き。
			tx = tx.Where(
				"(r.event_date < CAST(? AS DATE) OR (r.event_date = CAST(? AS DATE) AND r.id < ?) OR r.event_date IS NULL)",
				cursor.EventDate, cursor.EventDate, cursor.ID,
			)
		} else {
			// 日付の無い区間の途中。続きは日付の無いものだけ。
			tx = tx.Where("(r.event_date IS NULL AND r.id < ?)", cursor.ID)
		}
	}

	var rows []*mcpRecordRow
	if err := tx.Order(mcpRecordOrder).Limit(filter.Limit).Scan(&rows).Error; err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	return i.newMcpRecords(ctx, rows, userId)
}

func (i *McpRecord) FindByIdAndUserId(
	ctx context.Context,
	id string,
	userId string,
) (*entity.McpRecord, error) {
	var rows []*mcpRecordRow

	// user_id を条件から外さないこと。記録の ID は公開の記録から誰でも知り得る。
	err := i.db.WithContext(ctx).
		Table("records AS r").
		Select(mcpRecordSelect(mcpMemoReadLength(entity.McpRecordMemoMaxLength))).
		Joins(mcpRecordJoins).
		Where("r.id = ? AND r.user_id = ? AND r.deleted_at IS NULL", id, userId).
		Limit(1).
		Scan(&rows).Error
	if err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	if len(rows) == 0 {
		return nil, apperror.ErrRecordNotFound
	}

	records, err := i.newMcpRecords(ctx, rows, userId)
	if err != nil {
		return nil, err
	}

	return records[0], nil
}

// newMcpRecords は行をエンティティへ詰め替え、タグの名前を1クエリでまとめて引いて付ける。
//
// タグは userId のものとプリセット(運営が用意した全ユーザー共通のもの)だけを付ける。
// 付与の表(record_tags)はタグの持ち主を持たないので、過去に他人のタグが付けられていた場合に
// 他人が作ったタグの名前を出さないため(mcpRecordJoins が持ち主で絞るのと同じ考え方)。
func (i *McpRecord) newMcpRecords(
	ctx context.Context,
	rows []*mcpRecordRow,
	userId string,
) ([]*entity.McpRecord, error) {
	records := make([]*entity.McpRecord, 0, len(rows))
	if len(rows) == 0 {
		return records, nil
	}

	recordIds := make([]string, 0, len(rows))
	for _, row := range rows {
		recordIds = append(recordIds, row.ID)
	}

	tagsByRecordId, err := findTagsByRecordIds(ctx, i.db, recordIds)
	if err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	for _, row := range rows {
		record := newMcpRecordEntity(row)
		for _, tag := range tagsByRecordId[row.ID] {
			if tag.PresetFlg || tag.UserId == userId {
				record.Tags = append(record.Tags, tag.Name)
			}
		}

		records = append(records, record)
	}

	return records, nil
}

func newMcpRecordEntity(row *mcpRecordRow) *entity.McpRecord {
	record := &entity.McpRecord{
		ID:             row.ID,
		CreatedAt:      row.CreatedAt,
		Event:          newMcpRecordEvent(row),
		DeckId:         stringOrEmpty(row.DeckId),
		DeckName:       stringOrEmpty(row.DeckName),
		DeckCodeId:     stringOrEmpty(row.DeckCodeId),
		DeckCode:       stringOrEmpty(row.DeckCode),
		Regulation:     stringOrEmpty(row.RegulationName),
		IgnoreStatsFlg: row.IgnoreStatsFlg,
		Memo:           stringOrEmpty(row.Memo),
		Tags:           []string{},
	}

	// DATE は時刻 0 時の time.Time で返る。Location を変換せず、その値の年月日をそのまま使う
	// (変換すると、返ってきた Location しだいで前日・翌日にずれる)。
	if row.EventDate != nil {
		record.EventDate = row.EventDate.Format(time.DateOnly)
	}

	return record
}

// newMcpRecordEvent は記録が紐づくイベントを返す。どれにも紐づかなければ nil。
// 種類の判定は一覧の絞り込み(FindByUserId)と同じ順・同じ条件にしてある。
func newMcpRecordEvent(row *mcpRecordRow) *entity.McpRecordEvent {
	switch {
	case row.OfficialEventId != nil && *row.OfficialEventId != 0:
		place := stringOrEmpty(row.OfficialEventShopName)
		if place == "" {
			place = stringOrEmpty(row.OfficialEventVenue)
		}

		return &entity.McpRecordEvent{
			Type:     entity.McpEventTypeOfficial,
			Title:    stringOrEmpty(row.OfficialEventTitle),
			Category: stringOrEmpty(row.OfficialEventTypeName),
			League:   stringOrEmpty(row.OfficialEventLeagueTitle),
			Place:    place,
		}
	case stringOrEmpty(row.TonamelEventId) != "":
		return &entity.McpRecordEvent{
			Type:  entity.McpEventTypeTonamel,
			Title: stringOrEmpty(row.TonamelEventTitle),
		}
	case stringOrEmpty(row.UnofficialEventId) != "":
		return &entity.McpRecordEvent{
			Type:  entity.McpEventTypeUnofficial,
			Title: stringOrEmpty(row.UnofficialEventTitle),
		}
	}

	return nil
}

// mcpMemoReadLength は、上限が maxLength 文字のメモを DB から読むときの長さ。
// 1文字多く読むのは、返す側(presenter)が「上限を超えているか」(memo_truncated)を知るため。
func mcpMemoReadLength(maxLength int) int {
	return maxLength + 1
}

func stringOrEmpty(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}

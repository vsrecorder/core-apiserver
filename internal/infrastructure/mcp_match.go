package infrastructure

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

type McpMatch struct {
	db *gorm.DB
}

func NewMcpMatch(
	db *gorm.DB,
) repository.McpMatchInterface {
	return &McpMatch{db}
}

// mcpMatchRow は mcpMatchSelect の1行。
type mcpMatchRow struct {
	ID                   string    `gorm:"column:id"`
	CreatedAt            time.Time `gorm:"column:created_at"`
	RecordId             string    `gorm:"column:record_id"`
	UserId               string    `gorm:"column:user_id"`
	BO3Flg               bool      `gorm:"column:bo3_flg"`
	GroupMatchFlg        bool      `gorm:"column:group_match_flg"`
	QualifyingRoundFlg   bool      `gorm:"column:qualifying_round_flg"`
	FinalTournamentFlg   bool      `gorm:"column:final_tournament_flg"`
	DefaultVictoryFlg    bool      `gorm:"column:default_victory_flg"`
	DefaultDefeatFlg     bool      `gorm:"column:default_defeat_flg"`
	VictoryFlg           bool      `gorm:"column:victory_flg"`
	DrawFlg              bool      `gorm:"column:draw_flg"`
	GroupMatchVictoryFlg bool      `gorm:"column:group_match_victory_flg"`
	OpponentsDeckInfo    string    `gorm:"column:opponents_deck_info"`
	Memo                 string    `gorm:"column:memo"`
	Position             int       `gorm:"column:position"`
	IgnoreStatsFlg       bool      `gorm:"column:ignore_stats_flg"`
	MatchOrder           int       `gorm:"column:match_order"`
	// EventDate は属する記録の対戦した日(YYYY-MM-DD。未設定なら空文字)。続きの位置を作るのに使う。
	EventDate string `gorm:"column:event_date"`
}

// メモは先頭だけを読む。全文を読んでから切るのでは、読み込んだ分のメモリを使ってしまう
// (entity/mcp_limit.go)。読む長さは定数なので、引数にせず SQL に書き込む。
//
// 対戦の deck_id・deck_code_id・opponents_user_id は引かない。使用デッキは記録の側を正とし
// (成績の集計と同じ)、対戦相手を指す識別子は外へ出さない(ADR の D5)。
var mcpMatchSelect = fmt.Sprintf(`
	m.id                                 AS id,
	m.created_at                         AS created_at,
	m.record_id                          AS record_id,
	m.user_id                            AS user_id,
	m.bo3_flg                            AS bo3_flg,
	m.group_match_flg                    AS group_match_flg,
	m.qualifying_round_flg               AS qualifying_round_flg,
	m.final_tournament_flg               AS final_tournament_flg,
	m.default_victory_flg                AS default_victory_flg,
	m.default_defeat_flg                 AS default_defeat_flg,
	m.victory_flg                        AS victory_flg,
	m.draw_flg                           AS draw_flg,
	m.group_match_victory_flg            AS group_match_victory_flg,
	COALESCE(m.opponents_deck_info, '')  AS opponents_deck_info,
	LEFT(COALESCE(m.memo, ''), %d)       AS memo,
	m.position                           AS position,
	m.ignore_stats_flg                   AS ignore_stats_flg,
	m.match_order                        AS match_order,
	COALESCE(to_char(r.event_date, 'YYYY-MM-DD'), '') AS event_date`,
	mcpMemoReadLength(entity.McpMatchMemoMaxLength))

/*
 * mcpMatchOrderedSelect は、対戦に「記録の中での並び順」(match_order、1始まり)を付ける。
 *
 * 絞り込む前の、その利用者の対戦すべてに対して数える。絞り込んだあとで数えると、相手デッキなどの
 * 条件に当たった対戦だけで番号を振り直してしまい、get_record の並び順と合わなくなる。
 *
 * get_record もこのリポジトリで記録の対戦を引き、この番号を「何戦目か」として返す。数える場所が
 * ここ1か所なので、list_matches と get_record で同じ対戦が違う番号になることは無い。
 *
 * 並べ方は、画面の記録の詳細(Match.FindByRecordId)に合わせてある。画面は記録の対戦を
 * 「position の順、同じなら最初のゲームを作った順(ゲームの無い対戦は最後)」に並べる。position が
 * 同じ対戦は、並び順を持たない頃の記録(どれも 0)にある。ゲームの時刻も同じ(または、どれも
 * ゲームが無い)ときは、画面の順は決まっていない。ここでは ID(作った順)で決める。
 * 画面と違うのは、本人の対戦だけを数える点(他人が足した対戦は数えない)。
 */
const mcpMatchOrderedSelect = "mm.*, ROW_NUMBER() OVER (PARTITION BY mm.record_id ORDER BY mm.position ASC, " +
	"(SELECT MIN(g.created_at) FROM games g WHERE g.match_id = mm.id AND g.deleted_at IS NULL) ASC NULLS LAST, " +
	"mm.id ASC) AS match_order"

// 対戦した日の新しい順。未設定(NULL)は最後。同じ日は記録の ID(ULID)の新しい順にまとめ、
// 記録の中では並び順(1戦目から)。続きの位置(McpMatchCursor)と対になっている。
const mcpMatchOrder = "r.event_date DESC NULLS LAST, r.id DESC, m.match_order ASC"

// mcpGameRow はゲーム1件。
type mcpGameRow struct {
	ID                  string    `gorm:"column:id"`
	CreatedAt           time.Time `gorm:"column:created_at"`
	MatchId             string    `gorm:"column:match_id"`
	UserId              string    `gorm:"column:user_id"`
	GoFirst             bool      `gorm:"column:go_first"`
	WinningFlg          bool      `gorm:"column:winning_flg"`
	YourPrizeCards      uint      `gorm:"column:your_prize_cards"`
	OpponentsPrizeCards uint      `gorm:"column:opponents_prize_cards"`
	Memo                string    `gorm:"column:memo"`
}

// 先攻後攻・勝敗・サイドの列は NULL を許す定義なので、NULL は既定の値(false・0)として受ける。
var mcpGameSelect = fmt.Sprintf(`
	g.id                                    AS id,
	g.created_at                            AS created_at,
	g.match_id                              AS match_id,
	g.user_id                               AS user_id,
	COALESCE(g.go_first, false)             AS go_first,
	COALESCE(g.winning_flg, false)          AS winning_flg,
	COALESCE(g.your_prize_cards, 0)         AS your_prize_cards,
	COALESCE(g.opponents_prize_cards, 0)    AS opponents_prize_cards,
	LEFT(COALESCE(g.memo, ''), %d)          AS memo`,
	mcpMemoReadLength(entity.McpMatchMemoMaxLength))

func (i *McpMatch) FindByUserId(
	ctx context.Context,
	userId string,
	filter *entity.McpMatchFilter,
) ([]*entity.McpMatchHit, *entity.McpMatchCursor, error) {
	db := i.db.WithContext(ctx)

	// user_id を条件から外さないこと。対戦も記録も、その利用者のものだけを対象にする。
	// 対戦が自分の記録に付いているかは今は保存時に検証しているが、それ以前のデータに
	// 「他人の記録に付いた対戦」「自分の記録に他人が足した対戦」があっても、どちらも返さない。
	ordered := i.db.
		Table("matches AS mm").
		Select(mcpMatchOrderedSelect).
		Where("mm.user_id = ? AND mm.deleted_at IS NULL", userId)

	// 記録1件に絞るとき(get_record)。並び順は記録ごとに数えるので、内側で絞っても番号は変わらない。
	if filter.RecordId != "" {
		ordered = ordered.Where("mm.record_id = ?", filter.RecordId)
	}

	tx := db.
		Table("(?) AS m", ordered).
		Select(mcpMatchSelect).
		Joins("JOIN records r ON r.id = m.record_id AND r.user_id = ? AND r.deleted_at IS NULL", userId)

	// 相手のデッキは利用者が自由に入力した表記なので、部分一致で探す。空白・全角半角・ひらがなカタカナの
	// 違いは、両辺を同じ形に寄せて吸収する(mcp_search_fold.go)。寄せると何も残らない語(空白だけ)は絞らない。
	if opponentDeck := foldMcpSearchText(filter.OpponentDeck); opponentDeck != "" {
		tx = tx.Where(
			mcpFoldedSQL("m.opponents_deck_info")+` ILIKE ? ESCAPE '\'`,
			mcpFoldFrom, mcpFoldTo, "%"+escapeLikePattern(opponentDeck)+"%",
		)
	}

	// 勝敗の判定は entity.Match.Result と同じ(引き分け → 勝ち → それ以外は負け)。
	switch entity.MatchResult(filter.Result) {
	case entity.MatchResultWin:
		tx = tx.Where("m.victory_flg AND NOT m.draw_flg")
	case entity.MatchResultDraw:
		tx = tx.Where("m.draw_flg")
	case entity.MatchResultLose:
		tx = tx.Where("NOT m.victory_flg AND NOT m.draw_flg")
	}

	// 使用デッキは記録の側で絞る(対戦の側は、記録のデッキをあとから変えても更新されない)。
	if filter.DeckId != "" {
		tx = tx.Where("r.deck_id = ?", filter.DeckId)
	}

	// 日付は文字列を DATE に直して比べる(McpRecord.FindByUserId と同じ理由)。
	if filter.From != "" {
		tx = tx.Where("r.event_date >= CAST(? AS DATE)", filter.From)
	}
	if filter.To != "" {
		tx = tx.Where("r.event_date <= CAST(? AS DATE)", filter.To)
	}

	switch filter.EventType {
	case entity.McpEventTypeOfficial:
		tx = tx.Where("r.official_event_id != 0")
	case entity.McpEventTypeTonamel:
		tx = tx.Where("r.tonamel_event_id != ''")
	case entity.McpEventTypeUnofficial:
		tx = tx.Where("r.unofficial_event_id != ''")
	}

	// 公式イベントの種別。この問い合わせは公式イベントを繋いでいないので、主キーで引いて確かめる。
	if filter.EventCategory != "" {
		tx = tx.Where(
			"EXISTS (SELECT 1 FROM official_events oe WHERE oe.id = r.official_event_id AND oe.type_id = ?)",
			entity.McpOfficialEventTypeId(filter.EventCategory),
		)
	}

	// 段階の判定は、返すときの表記(presenter)と同じ順(決勝トーナメント → 予選)。
	switch filter.Stage {
	case entity.McpMatchStageFinal:
		tx = tx.Where("m.final_tournament_flg")
	case entity.McpMatchStageQualifying:
		tx = tx.Where("m.qualifying_round_flg AND NOT m.final_tournament_flg")
	}

	if filter.HasMemo {
		tx = tx.Where("m.memo <> ''")
	}

	if memoQuery := foldMcpSearchText(filter.MemoQuery); memoQuery != "" {
		// 対戦のメモか、その対戦のゲームごとのメモに含まれていれば当たる(返すゲームと同じく、
		// 本人のゲームだけを見る)。返すメモは先頭だけに切ることがあるが、探すのは全文。
		// 表記のゆれは相手のデッキと同じく、両辺を同じ形に寄せて吸収する。
		pattern := "%" + escapeLikePattern(memoQuery) + "%"
		tx = tx.Where(
			`(`+mcpFoldedSQL("m.memo")+` ILIKE ? ESCAPE '\' OR EXISTS (`+
				`SELECT 1 FROM games mg WHERE mg.match_id = m.id AND mg.user_id = ? AND mg.deleted_at IS NULL AND `+
				mcpFoldedSQL("mg.memo")+` ILIKE ? ESCAPE '\'))`,
			mcpFoldFrom, mcpFoldTo, pattern, userId, mcpFoldFrom, mcpFoldTo, pattern,
		)
	}

	if cursor := filter.Cursor; cursor != nil {
		if cursor.EventDate != "" {
			// 日付のある区間の途中。より古い日・同じ日でより古い記録・同じ記録の続き・
			// 日付の無いもの(最後に並ぶ)が続き。
			tx = tx.Where(
				"(r.event_date < CAST(? AS DATE)"+
					" OR (r.event_date = CAST(? AS DATE) AND (r.id < ? OR (r.id = ? AND m.match_order > ?)))"+
					" OR r.event_date IS NULL)",
				cursor.EventDate, cursor.EventDate, cursor.RecordID, cursor.RecordID, cursor.Order,
			)
		} else {
			// 日付の無い区間の途中。続きは日付の無いものだけ。
			tx = tx.Where(
				"(r.event_date IS NULL AND (r.id < ? OR (r.id = ? AND m.match_order > ?)))",
				cursor.RecordID, cursor.RecordID, cursor.Order,
			)
		}
	}

	tx = tx.Order(mcpMatchOrder)
	if filter.Limit > 0 {
		// 続きがあるかを知るために1件多く引く。
		tx = tx.Limit(filter.Limit + 1)
	}

	var rows []*mcpMatchRow
	if err := tx.Scan(&rows).Error; err != nil {
		logError(ctx, err)
		return nil, nil, wrapError(err)
	}

	// 続きの有無と位置は、この時点の行(DB が返したそのまま)で決める。下で記録を引き直したときに
	// 行を落とすことがあるので、落としたあとの件数で決めると、続きがあるのに「無い」と答えてしまう。
	var next *entity.McpMatchCursor
	if filter.Limit > 0 && len(rows) > filter.Limit {
		rows = rows[:filter.Limit]
		last := rows[len(rows)-1]
		next = &entity.McpMatchCursor{EventDate: last.EventDate, RecordID: last.RecordId, Order: last.MatchOrder}
	}

	hits := make([]*entity.McpMatchHit, 0, len(rows))
	if len(rows) == 0 {
		return hits, nil, nil
	}

	matchIds := make([]string, 0, len(rows))
	recordIds := make([]string, 0, len(rows))
	seenRecordIds := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		matchIds = append(matchIds, row.ID)

		if _, ok := seenRecordIds[row.RecordId]; !ok {
			seenRecordIds[row.RecordId] = struct{}{}
			recordIds = append(recordIds, row.RecordId)
		}
	}

	// 以下は対戦・記録が何件でも、それぞれ1クエリでまとめて引く。

	recordById, err := i.findRecordsByIds(ctx, recordIds, userId)
	if err != nil {
		return nil, nil, err
	}

	gamesByMatchId, err := i.findGamesByMatchIds(ctx, matchIds, userId)
	if err != nil {
		return nil, nil, err
	}

	spritesByMatchId, err := findMatchPokemonSpritesByMatchIds(ctx, db, matchIds)
	if err != nil {
		logError(ctx, err)
		return nil, nil, wrapError(err)
	}

	tagsByMatchId, err := findTagsByMatchIds(ctx, db, matchIds)
	if err != nil {
		logError(ctx, err)
		return nil, nil, wrapError(err)
	}

	for _, row := range rows {
		record, ok := recordById[row.RecordId]
		if !ok {
			// 絞り込みと同じ条件で引いているので通常は無い(2つのクエリの間に記録が消された場合だけ)。
			continue
		}

		match := entity.NewMatch(
			row.ID,
			row.CreatedAt,
			row.RecordId,
			"",
			"",
			row.UserId,
			"",
			row.BO3Flg,
			row.GroupMatchFlg,
			row.QualifyingRoundFlg,
			row.FinalTournamentFlg,
			row.DefaultVictoryFlg,
			row.DefaultDefeatFlg,
			row.VictoryFlg,
			row.DrawFlg,
			row.GroupMatchVictoryFlg,
			row.OpponentsDeckInfo,
			row.Memo,
			gamesByMatchId[row.ID],
			spritesByMatchId[row.ID],
		)
		match.Position = row.Position
		match.IgnoreStatsFlg = row.IgnoreStatsFlg

		// タグは userId のものとプリセットだけ(McpRecord.newMcpRecords と同じ理由)。
		match.Tags = []*entity.Tag{}
		for _, tag := range tagsByMatchId[row.ID] {
			if tag.PresetFlg || tag.UserId == userId {
				match.Tags = append(match.Tags, tag)
			}
		}

		hits = append(hits, &entity.McpMatchHit{
			Record: record,
			Order:  row.MatchOrder,
			Match:  match,
		})
	}

	return hits, next, nil
}

// findRecordsByIds は対戦が属する記録を、名前つきで引く(タグと勝敗の集計は付けない)。
// イベント名・デッキ名の繋ぎ方は記録の一覧と同じ(mcpRecordJoins)。
func (i *McpMatch) findRecordsByIds(
	ctx context.Context,
	recordIds []string,
	userId string,
) (map[string]*entity.McpRecord, error) {
	var rows []*mcpRecordRow

	err := i.db.WithContext(ctx).
		Table("records AS r").
		// 対戦の検索では記録のメモを返さないので、読まない(長さ 0)。
		Select(mcpRecordSelect(0)).
		Joins(mcpRecordJoins).
		Where("r.id IN ? AND r.user_id = ? AND r.deleted_at IS NULL", recordIds, userId).
		Scan(&rows).Error
	if err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	recordById := make(map[string]*entity.McpRecord, len(rows))
	for _, row := range rows {
		recordById[row.ID] = newMcpRecordEntity(row)
	}

	return recordById, nil
}

// findGamesByMatchIds は対戦のゲームを、対戦ごとに作った順(= 1ゲーム目から)で返す。
func (i *McpMatch) findGamesByMatchIds(
	ctx context.Context,
	matchIds []string,
	userId string,
) (map[string][]*entity.Game, error) {
	var rows []*mcpGameRow

	err := i.db.WithContext(ctx).
		Table("games AS g").
		Select(mcpGameSelect).
		Where("g.match_id IN ? AND g.user_id = ? AND g.deleted_at IS NULL", matchIds, userId).
		Order("g.created_at ASC, g.id ASC").
		Scan(&rows).Error
	if err != nil {
		logError(ctx, err)
		return nil, wrapError(err)
	}

	gamesByMatchId := make(map[string][]*entity.Game, len(matchIds))
	for _, row := range rows {
		gamesByMatchId[row.MatchId] = append(gamesByMatchId[row.MatchId], entity.NewGame(
			row.ID,
			row.CreatedAt,
			row.MatchId,
			row.UserId,
			row.GoFirst,
			row.WinningFlg,
			row.YourPrizeCards,
			row.OpponentsPrizeCards,
			row.Memo,
		))
	}

	return gamesByMatchId, nil
}

package infrastructure

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

type Record struct {
	db     *gorm.DB
	logger *slog.Logger
}

func NewRecord(
	db *gorm.DB,
	logger *slog.Logger,
) repository.RecordInterface {
	return &Record{db, logger}
}

// newRecordEntity は records の1行をエンティティへ変換する。
// 付与タグ(Tags)は別テーブルのため、ここでは詰めない。
func newRecordEntity(m *model.Record) *entity.Record {
	ret := entity.NewRecord(
		m.ID,
		m.CreatedAt,
		m.OfficialEventIdOrZero(),
		m.TonamelEventId,
		m.FriendId,
		m.UnofficialEventId,
		m.UserId,
		m.DeckId,
		m.DeckCodeId,
		m.EventDate,
		m.PrivateFlg,
		m.IgnoreStatsFlg,
		m.RegulationId,
		m.TCGMeisterURL,
		m.Memo,
	)
	ret.DeckRegisteredAt = m.DeckRegisteredAt

	return ret
}

// newRecordEntitiesWithTags は複数行をエンティティへ変換し、付与タグを1クエリで
// まとめて詰める。記録一覧は1ページで数十件返るため、記録ごとにタグを引くと
// そのままN+1になる(対戦結果の findTagsByMatchIds と同じ方針)。
func (i *Record) newRecordEntitiesWithTags(
	ctx context.Context,
	models []*model.Record,
) ([]*entity.Record, error) {
	if len(models) == 0 {
		return nil, nil
	}

	recordIds := make([]string, 0, len(models))
	for _, m := range models {
		recordIds = append(recordIds, m.ID)
	}

	tagsByRecordId, err := findTagsByRecordIds(ctx, i.db, recordIds)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	entities := make([]*entity.Record, 0, len(models))
	for _, m := range models {
		record := newRecordEntity(m)
		record.Tags = tagsByRecordId[m.ID]
		entities = append(entities, record)
	}

	return entities, nil
}

func (i *Record) FindById(
	ctx context.Context,
	id string,
) (*entity.Record, error) {
	var model model.Record

	if tx := i.db.Where("id = ?", id).First(&model); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, wrapError(tx.Error)
	}

	ret := newRecordEntity(&model)

	tagsByRecordId, err := findTagsByRecordIds(ctx, i.db, []string{id})
	if err != nil {
		logError(ctx, err)
		return nil, err
	}
	ret.Tags = tagsByRecordId[id]

	return ret, nil
}

// buildCursorCondition は ORDER BY event_date DESC NULLS LAST, created_at DESC に対応した
// カーソルページング用の WHERE 条件と引数を返す。
// cursorEventDate が非ゼロ（event_date あり区間）の場合:
//   - 同日のうち created_at が小さいレコードを含める
//   - event_date IS NULL のレコードは常に含める（全件 dated records の後続にある）
//
// cursorEventDate がゼロ（event_date IS NULL 区間）の場合:
//   - event_date IS NULL かつ created_at < cursorCreatedAt のみ返す
func buildCursorCondition(cursorEventDate, cursorCreatedAt time.Time) (string, []interface{}) {
	if !cursorEventDate.IsZero() {
		return "((event_date < ? AND event_date IS NOT NULL) OR (event_date = ? AND created_at < ?) OR event_date IS NULL)",
			[]interface{}{cursorEventDate, cursorEventDate, cursorCreatedAt}
	}
	return "(event_date IS NULL AND created_at < ?)", []interface{}{cursorCreatedAt}
}

/*
 * recordListEnvironmentCondition は、対戦環境で絞る条件を作る(統計の applyStatPeriod と同じ形)。
 *
 *	((event_date >= From AND event_date < To AND official_event_id NOT IN (Exclude)) OR official_event_id IN (Include))
 *
 * 日付は文字列を DATE に直して比べる(期間の絞り込みと同じ理由)。
 */
func recordListEnvironmentCondition(period *entity.RecordListEnvironmentPeriod) (string, []any) {
	conds := []string{"records.event_date >= CAST(? AS DATE)"}
	args := []any{period.From}

	if period.To != "" {
		conds = append(conds, "records.event_date < CAST(? AS DATE)")
		args = append(args, period.To)
	}

	// 公式イベントに紐づかない記録(official_event_id が NULL / 0)は除外の対象にならない。
	// NOT IN は NULL に対して不定になるため、明示的に許可する
	if len(period.ExcludeOfficialEventIds) > 0 {
		conds = append(conds, "(records.official_event_id IS NULL OR records.official_event_id NOT IN (?))")
		args = append(args, period.ExcludeOfficialEventIds)
	}

	cond := strings.Join(conds, " AND ")
	if len(period.IncludeOfficialEventIds) == 0 {
		return cond, args
	}

	// 全体を括弧で囲む。囲まないと、ほかの条件(user_id を含む)と AND でつないだときに
	// OR の右側だけで当たり、他人の記録が返る(GORM が括ることには頼らない)
	return "((" + cond + ") OR records.official_event_id IN (?))", append(args, period.IncludeOfficialEventIds)
}

// sqlCondition は WHERE に AND でつなぐ条件1つ(プレースホルダ付きの SQL と、その引数)。
type sqlCondition struct {
	sql  string
	args []any
}

/*
 * recordListPeriodConditions は、記録の一覧の期間の条件(対戦した日の範囲・対戦環境)を返す。
 * どの条件も列を records. で修飾しているので、records を引く副問い合わせにもそのまま使える
 * (デッキの一覧の「使った期間」が使う。Deck.FindByUserIdWithFilter)。
 *
 * シーズン・スタンダードレギュレーションは usecase が From / To に解決して渡すので、ここでは見ない。
 */
func recordListPeriodConditions(filter *entity.RecordListFilter) ([]sqlCondition, error) {
	var conds []sqlCondition

	// 日付は文字列を DATE に直して比べる。time.Time で渡すと、接続のタイムゾーンしだいで
	// 暦日が1日ずれる(event_date は時刻を持たない DATE。mcp_record.go と同じ)。
	if filter.From != "" {
		conds = append(conds, sqlCondition{"records.event_date >= CAST(? AS DATE)", []any{filter.From}})
	}

	if filter.To != "" {
		conds = append(conds, sqlCondition{"records.event_date <= CAST(? AS DATE)", []any{filter.To}})
	}

	if filter.EnvironmentId != "" {
		// 環境の範囲は usecase が環境の表と例外の表から解決して渡す。解決されていないまま
		// 環境の条件を落とすと、絞り込んだつもりで全期間を返すことになるのでエラーにする
		if filter.EnvironmentPeriod == nil {
			return nil, errors.New("environment period is not resolved")
		}
		cond, args := recordListEnvironmentCondition(filter.EnvironmentPeriod)
		conds = append(conds, sqlCondition{cond, args})
	}

	return conds, nil
}

// recordListOrder は記録の一覧の並び。buildCursorCondition と対になっている。
const recordListOrder = "event_date DESC NULLS LAST, created_at DESC"

/*
 * applyRecordListTagCondition は一覧のタグの条件を足す。
 *
 * 大会順位のプリセットどうしは「いずれか」(記録に付く順位は1つなので、「すべて」だと2つ選べば
 * 必ず0件になる)、それ以外のタグ(自分のタグ・ACE SPEC など)は「すべて」が付いた記録に当たる。
 * 順位か否かはタグの表で引く。表に無い ID は「すべて」の側に入れるので、記録に付いておらず0件になる
 * (知らない ID で条件が消えて全件が返る、ということは起きない)。1つだけなら、どちらでも意味が同じなので引かない。
 */
func (i *Record) applyRecordListTagCondition(ctx context.Context, db *gorm.DB, tx *gorm.DB, tagIds []string) (*gorm.DB, error) {
	const hasTag = "EXISTS (SELECT 1 FROM record_tags rt WHERE rt.record_id = records.id AND rt.tag_id = ?)"

	if len(tagIds) == 1 {
		return tx.Where(hasTag, tagIds[0]), nil
	}

	var placementIds []string
	if err := db.WithContext(ctx).Table("tags").
		Where("id IN ? AND preset_flg = true AND preset_category = ?", tagIds, entity.TagPresetCategoryPlacement).
		Pluck("id", &placementIds).Error; err != nil {
		logError(ctx, err)
		return nil, err
	}

	if len(placementIds) > 0 {
		tx = tx.Where("EXISTS (SELECT 1 FROM record_tags rt WHERE rt.record_id = records.id AND rt.tag_id IN ?)", placementIds)
	}
	for _, tagId := range tagIds {
		if !slices.Contains(placementIds, tagId) {
			tx = tx.Where(hasTag, tagId)
		}
	}
	return tx, nil
}

/*
 * recordListQuery は、uid の記録の一覧に絞り込み(filter)を掛けたクエリを返す。カーソル・並び・件数の上限は付けない。
 * 一覧(FindByUserIdWithFilter)と件数(CountByUserIdWithFilter)で共有し、「一覧に出る記録」と「数える記録」が
 * 食い違わないようにする。
 */
func (i *Record) recordListQuery(
	ctx context.Context,
	uid string,
	filter *entity.RecordListFilter,
) (*gorm.DB, error) {
	db := dbFromContext(ctx, i.db)

	// user_id を条件から外さないこと(リポジトリのインタフェースのコメント)。
	tx := db.WithContext(ctx).Model(&model.Record{}).Where("records.user_id = ?", uid)

	if filter == nil {
		filter = &entity.RecordListFilter{}
	}

	switch filter.EventType {
	case "official":
		tx = tx.Where("records.official_event_id != 0")
	case "tonamel":
		tx = tx.Where("records.tonamel_event_id != ''")
	case "unofficial":
		tx = tx.Where("records.unofficial_event_id != ''")
	}

	if filter.DeckId != "" {
		tx = tx.Where("records.deck_id = ?", filter.DeckId)
	}

	// 利用中のデッキの条件は GET /decks/all(Deck.FindAll)と同じ
	const inUseDeck = "EXISTS (SELECT 1 FROM decks d WHERE d.id = records.deck_id AND d.user_id = records.user_id" +
		" AND d.archived_at IS NULL AND d.deleted_at IS NULL)"
	switch filter.DeckStatus {
	case entity.RecordListDeckStatusInUse:
		tx = tx.Where(inUseDeck)
	case entity.RecordListDeckStatusArchived:
		// デッキを使っていない記録(deck_id が空・NULL)は当てない
		tx = tx.Where("COALESCE(records.deck_id, '') <> '' AND NOT " + inUseDeck)
	}

	switch filter.StatsStatus {
	case entity.RecordListStatsStatusIncluded:
		tx = tx.Where("records.ignore_stats_flg = ?", false)
	case entity.RecordListStatsStatusExcluded:
		tx = tx.Where("records.ignore_stats_flg = ?", true)
	}

	periodConds, err := recordListPeriodConditions(filter)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}
	for _, cond := range periodConds {
		tx = tx.Where(cond.sql, cond.args...)
	}

	if len(filter.TagIds) > 0 {
		if tx, err = i.applyRecordListTagCondition(ctx, db, tx, filter.TagIds); err != nil {
			return nil, err
		}
	}

	if filter.RegulationId != 0 {
		tx = tx.Where("records.regulation_id = ?", filter.RegulationId)
	}

	if filter.OfficialEventTypeId != 0 {
		// official_event_id が 0・NULL の記録は、当たる公式イベントが無いので外れる
		tx = tx.Where(
			"EXISTS (SELECT 1 FROM official_events oe WHERE oe.id = records.official_event_id AND oe.type_id = ?)",
			filter.OfficialEventTypeId,
		)
	}

	if len(filter.Keywords) > 0 {
		condition, args := recordKeywordQuery(filter.Keywords)
		tx = tx.Where(condition, args...)
	}

	return tx, nil
}

func (i *Record) FindByUserIdWithFilter(
	ctx context.Context,
	uid string,
	filter *entity.RecordListFilter,
	limit int,
	offset int,
	cursorEventDate time.Time,
	cursorCreatedAt time.Time,
) ([]*entity.Record, error) {
	tx, err := i.recordListQuery(ctx, uid, filter)
	if err != nil {
		return nil, err
	}

	if !cursorCreatedAt.IsZero() {
		cursorCond, cursorArgs := buildCursorCondition(cursorEventDate, cursorCreatedAt)
		tx = tx.Where(cursorCond, cursorArgs...)
	} else {
		tx = tx.Offset(offset)
	}

	var models []*model.Record
	if err := tx.Order(recordListOrder).Limit(limit).Find(&models).Error; err != nil {
		logError(ctx, err)
		return nil, err
	}

	return i.newRecordEntitiesWithTags(ctx, models)
}

/*
 * CountByUserIdWithFilter は、FindByUserIdWithFilter が絞り込み(filter)を掛けて返す記録の件数を返す
 * (続きをすべて辿ったときの合計)。user_id の条件は、どの絞り込みを指定しても外さない。
 */
func (i *Record) CountByUserIdWithFilter(
	ctx context.Context,
	uid string,
	filter *entity.RecordListFilter,
) (int, error) {
	tx, err := i.recordListQuery(ctx, uid, filter)
	if err != nil {
		return 0, err
	}

	var count int64
	if err := tx.Count(&count).Error; err != nil {
		logError(ctx, err)
		return 0, err
	}

	return int(count), nil
}

func (i *Record) FindByOfficialEventId(
	ctx context.Context,
	officialEventId uint,
	limit int,
	offset int,
) ([]*entity.Record, error) {
	var models []*model.Record

	if tx := i.db.Where("official_event_id = ? AND private_flg = ?", officialEventId, false).Limit(limit).Offset(offset).Order("event_date DESC NULLS LAST, created_at DESC").Find(&models); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	return i.newRecordEntitiesWithTags(ctx, models)
}

func (i *Record) FindByTonamelEventId(
	ctx context.Context,
	tonamelEventId string,
	limit int,
	offset int,
) ([]*entity.Record, error) {
	var models []*model.Record

	if tx := i.db.Where("tonamel_event_id = ? AND private_flg = ?", tonamelEventId, false).Limit(limit).Offset(offset).Order("event_date DESC NULLS LAST, created_at DESC").Find(&models); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	return i.newRecordEntitiesWithTags(ctx, models)
}

// デッキ・デッキコードで絞る一覧には必ず user_id を含める。deck_id / deck_code_id は
// 公開記録などから他人にも知られうる値なので、それだけで絞ると
// 他人の非公開記録まで返してしまう(認可は上位層ではなくクエリで完結させる)。
func (i *Record) FindByDeckCodeId(
	ctx context.Context,
	uid string,
	deckCodeId string,
	limit int,
	offset int,
) ([]*entity.Record, error) {
	var models []*model.Record

	if tx := i.db.Where("user_id = ? AND deck_code_id = ?", uid, deckCodeId).Limit(limit).Offset(offset).Order("event_date DESC NULLS LAST, created_at DESC").Find(&models); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	return i.newRecordEntitiesWithTags(ctx, models)
}

func (i *Record) DeleteByUserId(
	ctx context.Context,
	uid string,
) error {
	db := dbFromContext(ctx, i.db)

	return db.Transaction(func(tx *gorm.DB) error {
		// 消す順序は「参照する側が先」。records / matches は論理削除のため、先に消すと
		// 以降のサブクエリが deleted_at IS NULL で0件になり、子の行が消し残る。
		//
		// 各サブクエリは毎回 tx.Model(...) から組み立てる。GORM の *gorm.DB は
		// 条件を積んでいくため、同じインスタンスを使い回すと条件が混ざる。
		//
		// サブクエリは Unscoped にして、論理削除済みの親も拾う。記録や対戦を1件ずつ消したときは
		// 親を論理削除するだけで、スプライト・タグの行は残る。deleted_at IS NULL のままだと、
		// その後に退会したとき、論理削除済みの親にぶら下がった行が消し残る
		// (cmd/check-deleted-users-data が leak として報告する。2026-11-29 に修正)。
		recordIds := func() *gorm.DB {
			return tx.Unscoped().Model(&model.Record{}).Select("id").Where("user_id = ?", uid)
		}
		// 対戦結果は「自分が作ったもの」と「自分の記録に紐づくもの」の両方を対象にする。
		// 通常この2つは一致するが、片方だけの孤立行が残らないよう両側から拾う。
		matchIds := func() *gorm.DB {
			return tx.Unscoped().Model(&model.Match{}).Select("id").Where(
				"user_id = ? OR record_id IN (?)", uid, recordIds(),
			)
		}

		// 対戦結果に紐づく中間テーブル。論理削除を持たないため物理削除する。
		if tx := tx.Where("match_id IN (?)", matchIds()).Delete(&model.MatchPokemonSprite{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		if tx := tx.Where("match_id IN (?)", matchIds()).Delete(&model.MatchTag{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		// 記録に紐づく中間テーブル。
		if tx := tx.Where("record_id IN (?)", recordIds()).Delete(&model.RecordTag{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		// 対局(games)
		if tx := tx.Where(
			"user_id = ? OR match_id IN (?)", uid, matchIds(),
		).Delete(&model.Game{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		// 対戦結果(matches)
		if tx := tx.Where(
			"user_id = ? OR record_id IN (?)", uid, recordIds(),
		).Delete(&model.Match{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		// 自由形式イベント(unofficial_events): 記録から参照されているものだけでなく、
		// どの記録からも参照されないまま残った作りかけのものも user_id から消す。
		if tx := tx.Where("user_id = ?", uid).Delete(&model.UnofficialEvent{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		// 記録(records)
		if tx := tx.Where("user_id = ?", uid).Delete(&model.Record{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		return nil
	}, &sql.TxOptions{Isolation: sql.LevelDefault})
}

// normalizeRegulationId は未設定(0)のレギュレーションを、DB側の DEFAULT と同じ
// スタンダードへ寄せる。records.regulation_id は regulations へのFK制約付きで
// 0のままでは保存できないため、Save(GORMは全カラムを書く)の前に必ず通す。
// Save の引数名 entity が entity パッケージを隠すため、関数へ切り出している。
func normalizeRegulationId(record *entity.Record) uint {
	return entity.NormalizeRegulationId(record.RegulationId)
}

func (i *Record) Save(
	ctx context.Context,
	entity *entity.Record,
) error {
	model := model.NewRecord(
		entity.ID,
		entity.CreatedAt,
		entity.OfficialEventId,
		entity.TonamelEventId,
		entity.FriendId,
		entity.UserId,
		entity.DeckId,
		entity.DeckCodeId,
		entity.PrivateFlg,
		entity.IgnoreStatsFlg,
		normalizeRegulationId(entity),
		entity.TCGMeisterURL,
		entity.Memo,
		entity.EventDate,
		entity.UnofficialEventId,
	)
	model.DeckRegisteredAt = entity.DeckRegisteredAt

	// 記録本体とタグの付与を1つのトランザクションにまとめられるよう、
	// ctx にトランザクションがあればそれを使う(usecase.Record.Create/Update)。
	db := dbFromContext(ctx, i.db)
	if tx := db.Save(model); tx.Error != nil {
		logError(ctx, tx.Error)
		// official_events に無いイベントを指す記録は、FK制約(23503)で保存できない。
		return wrapForeignKeyViolation(tx.Error)
	}

	// 記録の対戦のデッキとバージョンを、記録と同じにそろえる(同じトランザクションの中で)。
	//
	// 対戦は deck_id / deck_code_id を自分の列にも持つ(作ったときに記録から写す)。記録のデッキや
	// バージョンをあとで変えても対戦の列は古いままで、2026-12-17 の本番では対戦 17,044 件のうち
	// 1,907 件が記録と食い違っていた。食い違ったまま古いバージョンを削除すると(削除の判定は記録しか
	// 見ない)、その対戦は削除済みのバージョンを指して残る。
	// 集計はどれも記録の側を使う(deck_usage_stat.go などのコメント)ので、そろえても成績は変わらない。
	// updated_at は動かさない(対戦そのものを編集したわけではない)。
	if tx := db.Exec(`
		UPDATE matches
		SET deck_id = records.deck_id, deck_code_id = records.deck_code_id
		FROM records
		WHERE records.id = ?
		  AND matches.record_id = records.id
		  AND matches.deleted_at IS NULL
		  AND (matches.deck_id IS DISTINCT FROM records.deck_id OR matches.deck_code_id IS DISTINCT FROM records.deck_code_id)
	`, model.ID); tx.Error != nil {
		logError(ctx, tx.Error)
		return tx.Error
	}

	return nil
}

func (i *Record) Delete(
	ctx context.Context,
	id string,
) error {
	db := dbFromContext(ctx, i.db)

	// 削除対象の record が参照している自由形式イベント(unofficial_event)を把握するため、
	// 先に record を取得しておく
	var record model.Record
	if tx := db.Where("id = ?", id).First(&record); tx.Error != nil {
		logError(ctx, tx.Error)
		return wrapError(tx.Error)
	}

	return db.Transaction(func(tx *gorm.DB) error {
		// 対局(games)は、マッチを1件ずつ引いてから消すとマッチ数に比例してクエリが増える。
		// 消す対象はサブクエリで指定できるため、マッチ数によらず1文で済ませる。
		// 退会処理(usecase.User.Delete)は記録の数だけこの削除を呼ぶので、
		// ここが記録数×マッチ数に膨らむと1トランザクションの保持時間がそのまま延びる。
		if tx := tx.Where(
			"match_id IN (?)",
			tx.Model(&model.Match{}).Select("id").Where("record_id = ?", id),
		).Delete(&model.Game{}); tx.Error != nil {
			return tx.Error
		}

		if tx := tx.Where("record_id = ?", id).Delete(&model.Match{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		if tx := tx.Where("id = ?", id).Delete(&model.Record{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		// 自由形式イベントを参照していた場合、紐づく unofficial_event も削除する(孤立行を残さない)。
		//
		// 消すのは記録の持ち主のイベントだけにする。記録の作成・更新は usecase 側で他人のイベントを
		// 紐づけられないようにしているが(usecase/ownership.go)、それより前に作られた記録や、
		// usecase を通らない経路で入った記録が他人のイベントを指していても、相手のイベントは消さない。
		if record.UnofficialEventId != "" {
			if tx := tx.Where(
				"id = ? AND user_id = ?", record.UnofficialEventId, record.UserId,
			).Delete(&model.UnofficialEvent{}); tx.Error != nil {
				logError(ctx, tx.Error)
				return tx.Error
			}
		}

		return nil
	}, &sql.TxOptions{Isolation: sql.LevelDefault})
}

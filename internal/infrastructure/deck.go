package infrastructure

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

type Deck struct {
	db *gorm.DB
}

func NewDeck(
	db *gorm.DB,
) repository.DeckInterface {
	return &Deck{db}
}

// attachLatestDeckCodeTags は、各 deck の LatestDeckCode に付与タグとスプライトをまとめてロードして載せる。
// deck の読み出しは deck 本体のタグ(findTagsByDeckIds)しか積まないため、レスポンスの
// latest_deck_code.tags を正しく返す(新バージョン作成時のタグ継承などで使う)にはこれを併用する。
func attachLatestDeckCodeTags(ctx context.Context, db *gorm.DB, decks []*entity.Deck) error {
	ids := make([]string, 0, len(decks))
	for _, d := range decks {
		if d != nil && d.LatestDeckCode != nil && d.LatestDeckCode.ID != "" {
			ids = append(ids, d.LatestDeckCode.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}

	tagsByDeckCodeId, err := findTagsByDeckCodeIds(ctx, db, ids)
	if err != nil {
		logError(ctx, err)
		return err
	}

	// バージョンのスプライト(未設定なら空)。新バージョン作成時の初期値(直前のバージョンの
	// 設定を引き継ぐ)に使う。デッキ自体のスプライト(deck.PokemonSprites)はこれで置き換えない。
	spritesByDeckCodeId, err := findDeckCodePokemonSpritesByDeckCodeIds(ctx, db, ids)
	if err != nil {
		logError(ctx, err)
		return err
	}

	for _, d := range decks {
		if d != nil && d.LatestDeckCode != nil {
			d.LatestDeckCode.Tags = tagsByDeckCodeId[d.LatestDeckCode.ID]
			d.LatestDeckCode.PokemonSprites = spritesByDeckCodeId[d.LatestDeckCode.ID]
		}
	}
	return nil
}

func (i *Deck) FindAll(
	ctx context.Context,
	uid string,
) ([]*entity.Deck, error) {
	var deckJoinDeckCodes []*model.DeckJoinDeckCode

	tx := i.db.Table(
		"decks",
	).Select(`
			decks.id AS deck_id,
			decks.created_at AS deck_created_at,
			decks.updated_at AS deck_updated_at,
			decks.deleted_at AS deck_deleted_at,
			decks.archived_at AS deck_archived_at,
			user_favorite_decks.created_at AS deck_favorited_at,
			decks.user_id AS deck_user_id,
			decks.name AS deck_name,
			decks.private_flg AS deck_private_flg,
			deck_codes.id AS deck_code_id,
			deck_codes.created_at AS deck_code_created_at,
			deck_codes.updated_at AS deck_code_updated_at,
			deck_codes.deleted_at AS deck_code_deleted_at,
			deck_codes.user_id AS deck_code_user_id,
			deck_codes.deck_id AS deck_code_deck_id,
			deck_codes.code AS deck_code_code,
			deck_codes.private_code_flg AS deck_code_private_code_flg,
			deck_codes.memo AS deck_code_memo
		`,
	).Joins(`
			LEFT JOIN (
				SELECT DISTINCT ON (deck_id)
					id,
					created_at,
					updated_at,
					deleted_at,
					user_id,
					deck_id,
					code,
					private_code_flg,
					memo
				FROM deck_codes
				WHERE user_id = ? AND deleted_at IS NULL
				ORDER BY deck_id, created_at DESC, updated_at DESC
			) AS deck_codes ON decks.id = deck_codes.deck_id
			LEFT JOIN user_favorite_decks
				ON user_favorite_decks.deck_id = decks.id
				AND user_favorite_decks.user_id = decks.user_id
		`, uid,
	).Where(
		"decks.user_id = ? AND decks.archived_at IS NULL AND decks.deleted_at IS NULL", uid,
	).Order(
		// お気に入りのデッキを先頭に置く(記録作成時のデッキ選択で最初に現れるようにする)。
		// PostgreSQL では false < true のため、JOIN が当たった(= IS NULL が false の)
		// お気に入りが先に来る。残りは従来どおり新しい順。
		"user_favorite_decks.created_at IS NULL, decks.created_at DESC",
	).Scan(&deckJoinDeckCodes)

	if tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	if len(deckJoinDeckCodes) == 0 {
		return []*entity.Deck{}, nil
	}

	spritesByDeckId, err := findDeckPokemonSpritesByDeckIds(ctx, i.db, deckIdsOf(deckJoinDeckCodes))
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	tagsByDeckId, err := findTagsByDeckIds(ctx, i.db, deckIdsOf(deckJoinDeckCodes))
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	var ret []*entity.Deck

	for _, djdc := range deckJoinDeckCodes {
		pokemonSprites := spritesByDeckId[djdc.DeckID]

		deck := entity.NewDeck(
			djdc.DeckID,
			djdc.DeckCreatedAt,
			djdc.DeckArchivedAt.Time,
			djdc.DeckFavoritedAt.Time,
			djdc.DeckUserId,
			djdc.DeckName,
			djdc.DeckPrivateFlg,
			entity.NewDeckCode(
				djdc.DeckCodeID,
				djdc.DeckCodeCreatedAt,
				djdc.DeckCodeUserId,
				djdc.DeckCodeDeckId,
				djdc.DeckCodeCode,
				djdc.DeckCodePrivateCodeFlg,
				djdc.DeckCodeMemo,
			),
			pokemonSprites,
		)
		deck.Tags = tagsByDeckId[djdc.DeckID]
		ret = append(ret, deck)
	}

	// latest_deck_code の付与タグをまとめてロードして載せる。
	if err := attachLatestDeckCodeTags(ctx, i.db, ret); err != nil {
		logError(ctx, err)
		return nil, err
	}

	return ret, nil
}

// selectableDeckResult は FindSelectableByUserId の1行。
type selectableDeckResult struct {
	Id       string
	Name     string
	Archived bool
}

// FindSelectableByUserId は記録の一覧の絞り込みで選べるデッキを、ID(ULID)の新しい順に返す。
//
// 本人のデッキすべて(利用中・アーカイブ済み。記録で使っていないデッキも含む)と、本人の記録(削除済みを
// 除く)に残っているデッキ。後者は削除済みのデッキを名前ごと拾うため(記録で使っていない削除済みの
// デッキは出さない)。利用中かどうか(archived の反対)は、記録の一覧の deck_status(record.go の
// inUseDeck)と同じ条件で決める。両方に当たるデッキは同じ行になり、UNION で1つにまとまる。
//
// 記録に残っているデッキも、本人のデッキに限る。2026-09-17 より前は記録に他人のデッキを付けられた
// (API を直接呼べば)ため、そうした記録から他人のデッキの名前とスプライトを返さないように。
// そうした記録(と、デッキの行が無い記録)は候補には出ないが、deck_status=archived には当たる。
func (i *Deck) FindSelectableByUserId(
	ctx context.Context,
	uid string,
) ([]*entity.SelectableDeck, error) {
	var results []selectableDeckResult

	if tx := i.db.WithContext(ctx).Raw(`
		SELECT
			decks.id AS id,
			COALESCE(decks.name, '') AS name,
			decks.archived_at IS NOT NULL AS archived
		FROM decks
		WHERE decks.user_id = ? AND decks.deleted_at IS NULL
		UNION
		SELECT
			used.deck_id AS id,
			COALESCE(decks.name, '') AS name,
			NOT (decks.archived_at IS NULL AND decks.deleted_at IS NULL) AS archived
		FROM (
			SELECT DISTINCT deck_id, user_id
			FROM records
			WHERE user_id = ? AND deleted_at IS NULL AND COALESCE(deck_id, '') <> ''
		) AS used
		JOIN decks ON decks.id = used.deck_id AND decks.user_id = used.user_id
		ORDER BY id DESC
	`, uid, uid).Scan(&results); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	ids := make([]string, 0, len(results))
	for _, r := range results {
		ids = append(ids, r.Id)
	}
	spritesByDeckId, err := findDeckPokemonSpritesByDeckIds(ctx, i.db, ids)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	ret := make([]*entity.SelectableDeck, 0, len(results))
	for _, r := range results {
		ret = append(ret, &entity.SelectableDeck{
			Id:             r.Id,
			Name:           r.Name,
			Archived:       r.Archived,
			PokemonSprites: spritesByDeckId[r.Id],
		})
	}

	return ret, nil
}

func (i *Deck) FindById(
	ctx context.Context,
	id string,
) (*entity.Deck, error) {
	// idの存在確認
	if tx := i.db.Where("id = ?", id).First(&model.Deck{}); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, wrapError(tx.Error)
	}

	var deckJoinDeckCodes *model.DeckJoinDeckCode

	tx := i.db.Table(
		"decks",
	).Select(`
		decks.id AS deck_id,
		decks.created_at AS deck_created_at,
		decks.updated_at AS deck_updated_at,
		decks.deleted_at AS deck_deleted_at,
		decks.archived_at AS deck_archived_at,
		user_favorite_decks.created_at AS deck_favorited_at,
		decks.user_id AS deck_user_id,
		decks.name AS deck_name,
		decks.private_flg AS deck_private_flg,
		deck_codes.id AS deck_code_id,
		deck_codes.created_at AS deck_code_created_at,
		deck_codes.updated_at AS deck_code_updated_at,
		deck_codes.deleted_at AS deck_code_deleted_at,
		deck_codes.user_id AS deck_code_user_id,
		deck_codes.deck_id AS deck_code_deck_id,
		deck_codes.code AS deck_code_code,
		deck_codes.private_code_flg AS deck_code_private_code_flg,
		deck_codes.memo AS deck_code_memo
	`,
	).Joins(`
		LEFT JOIN (
			SELECT DISTINCT ON (deck_id)
				id,
				created_at,
				updated_at,
				deleted_at,
				user_id,
				deck_id,
				code,
				private_code_flg,
				memo
			FROM deck_codes
			WHERE deck_id = ? AND deleted_at IS NULL
			ORDER BY deck_id, created_at DESC, updated_at DESC
		) AS deck_codes ON decks.id = deck_codes.deck_id
			LEFT JOIN user_favorite_decks
				ON user_favorite_decks.deck_id = decks.id
				AND user_favorite_decks.user_id = decks.user_id
	`, id,
	).Where(
		"decks.id = ? AND decks.deleted_at IS NULL", id,
	).Scan(&deckJoinDeckCodes)

	if tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	var deckPokemonSpriteModels []*model.DeckPokemonSprite
	if tx := i.db.Where("deck_id = ?", deckJoinDeckCodes.DeckID).Order("position ASC").Find(&deckPokemonSpriteModels); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	var pokemonSprites []*entity.PokemonSprite
	for _, deckPokemonSpriteModel := range deckPokemonSpriteModels {
		entity := entity.NewPokemonSpriteWithPosition(deckPokemonSpriteModel.PokemonSpriteId, deckPokemonSpriteModel.Position)
		pokemonSprites = append(pokemonSprites, entity)
	}

	tagsByDeckId, err := findTagsByDeckIds(ctx, i.db, []string{deckJoinDeckCodes.DeckID})
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	ret := entity.NewDeck(
		deckJoinDeckCodes.DeckID,
		deckJoinDeckCodes.DeckCreatedAt,
		deckJoinDeckCodes.DeckArchivedAt.Time,
		deckJoinDeckCodes.DeckFavoritedAt.Time,
		deckJoinDeckCodes.DeckUserId,
		deckJoinDeckCodes.DeckName,
		deckJoinDeckCodes.DeckPrivateFlg,
		entity.NewDeckCode(
			deckJoinDeckCodes.DeckCodeID,
			deckJoinDeckCodes.DeckCodeCreatedAt,
			deckJoinDeckCodes.DeckCodeUserId,
			deckJoinDeckCodes.DeckCodeDeckId,
			deckJoinDeckCodes.DeckCodeCode,
			deckJoinDeckCodes.DeckCodePrivateCodeFlg,
			deckJoinDeckCodes.DeckCodeMemo,
		),
		pokemonSprites,
	)
	ret.Tags = tagsByDeckId[deckJoinDeckCodes.DeckID]

	// latest_deck_code の付与タグをロードして載せる。
	if err := attachLatestDeckCodeTags(ctx, i.db, []*entity.Deck{ret}); err != nil {
		logError(ctx, err)
		return nil, err
	}

	return ret, nil
}

// deckListSelect は、デッキの一覧で decks と最新の deck_codes を JOIN して取り出す列(model.DeckJoinDeckCode)。
const deckListSelect = `
			decks.id AS deck_id,
			decks.created_at AS deck_created_at,
			decks.updated_at AS deck_updated_at,
			decks.deleted_at AS deck_deleted_at,
			decks.archived_at AS deck_archived_at,
			user_favorite_decks.created_at AS deck_favorited_at,
			decks.user_id AS deck_user_id,
			decks.name AS deck_name,
			decks.private_flg AS deck_private_flg,
			deck_codes.id AS deck_code_id,
			deck_codes.created_at AS deck_code_created_at,
			deck_codes.updated_at AS deck_code_updated_at,
			deck_codes.deleted_at AS deck_code_deleted_at,
			deck_codes.user_id AS deck_code_user_id,
			deck_codes.deck_id AS deck_code_deck_id,
			deck_codes.code AS deck_code_code,
			deck_codes.private_code_flg AS deck_code_private_code_flg,
			deck_codes.memo AS deck_code_memo
		`

// deckListJoins は、デッキごとの最新のデッキコード(利用者のもの)と、お気に入りの JOIN。引数は利用者の ID。
const deckListJoins = `
			LEFT JOIN (
				SELECT DISTINCT ON (deck_id)
					id,
					created_at,
					updated_at,
					deleted_at,
					user_id,
					deck_id,
					code,
					private_code_flg,
					memo
				FROM deck_codes
				WHERE user_id = ? AND deleted_at IS NULL
				ORDER BY deck_id, created_at DESC, updated_at DESC
			) AS deck_codes ON decks.id = deck_codes.deck_id
			LEFT JOIN user_favorite_decks
				ON user_favorite_decks.deck_id = decks.id
				AND user_favorite_decks.user_id = decks.user_id
		`

/*
 * deckListTagConditions は一覧のタグの条件を返す。
 *
 * ACE SPEC のプリセットどうしは「いずれか」(デッキに入る ACE SPEC は1枚なので、「すべて」だと2つ選べば
 * ほぼ必ず0件になる)、それ以外のタグ(自分のタグなど)は「すべて」が付いたデッキに当たる。
 * ACE SPEC か否かはタグの表で引く。表に無い ID は「すべて」の側に入れるので、デッキに付いておらず0件になる
 * (知らない ID で条件が消えて全件が返る、ということは起きない)。1つだけなら、どちらでも意味が同じなので引かない。
 * 記録の一覧の大会順位(Record.applyRecordListTagCondition)と同じ考え方。
 */
func deckListTagConditions(ctx context.Context, db *gorm.DB, tagIds []string) ([]sqlCondition, error) {
	const hasTag = "EXISTS (SELECT 1 FROM deck_tags dt WHERE dt.deck_id = decks.id AND dt.tag_id = ?)"

	if len(tagIds) == 1 {
		return []sqlCondition{{hasTag, []any{tagIds[0]}}}, nil
	}

	var aceSpecIds []string
	if err := db.Table("tags").
		Where("id IN ? AND preset_flg = true AND preset_category = ?", tagIds, entity.TagPresetCategoryAceSpec).
		Pluck("id", &aceSpecIds).Error; err != nil {
		return nil, err
	}

	var conds []sqlCondition
	if len(aceSpecIds) > 0 {
		conds = append(conds, sqlCondition{
			"EXISTS (SELECT 1 FROM deck_tags dt WHERE dt.deck_id = decks.id AND dt.tag_id IN ?)",
			[]any{aceSpecIds},
		})
	}
	for _, tagId := range tagIds {
		if !slices.Contains(aceSpecIds, tagId) {
			conds = append(conds, sqlCondition{hasTag, []any{tagId}})
		}
	}

	return conds, nil
}

/*
 * deckListUsageCondition は「記録で使ったかどうか」と「使った期間」の条件を返す。条件が無ければ ok=false。
 *
 * 使ったデッキは、本人の記録(削除済みを除く)の使用デッキになっているデッキ。期間があれば、その期間の
 * 記録だけで判定する(期間の条件は記録の一覧と同じ。recordListPeriodConditions)。
 * 期間だけを指定したときは「その期間に使ったデッキ」、unused と合わせたときは「その期間に使っていないデッキ」。
 * 記録は持ち主(records.user_id)がデッキの持ち主と同じものだけを数える(2026-09-17 より前は、API を直接
 * 呼べば他人のデッキを記録に付けられたため)。
 */
func deckListUsageCondition(filter *entity.DeckListFilter) (cond sqlCondition, ok bool, err error) {
	hasPeriod := filter.UsedPeriod.HasPeriod()
	if filter.UsageStatus == "" && !hasPeriod {
		return sqlCondition{}, false, nil
	}

	sql := "EXISTS (SELECT 1 FROM records WHERE records.deck_id = decks.id AND records.user_id = decks.user_id" +
		" AND records.deleted_at IS NULL"
	var args []any

	if hasPeriod {
		periodConds, err := recordListPeriodConditions(filter.UsedPeriod)
		if err != nil {
			return sqlCondition{}, false, err
		}
		for _, periodCond := range periodConds {
			sql += " AND " + periodCond.sql
			args = append(args, periodCond.args...)
		}
	}
	sql += ")"

	if filter.UsageStatus == entity.DeckListUsageStatusUnused {
		sql = "NOT " + sql
	}

	return sqlCondition{sql, args}, true, nil
}

/*
 * FindByUserIdWithFilter は uid のデッキを、絞り込み(filter)を効かせて新しい順(登録した順)に返す。
 *
 * archivedFlg が false なら利用中、true ならアーカイブ済みのデッキ。削除済みは返さない。
 * cursor がゼロ値なら offset から、そうでなければ登録日時が cursor より前のデッキを返す。
 * 利用中の一覧を先頭(cursor なし)から取るときだけ、お気に入りのデッキを先頭に置く。カーソルで取る
 * 2ページ目以降でも先頭に差し込むと、本来そのデッキが現れるページとで重複して返ることになるため。
 *
 * user_id の条件は、どの絞り込みを指定しても外さない(一覧は本人のデッキだけを返す)。
 * 条件は1本の文字列にまとめて渡す。OR を含む条件(対戦環境の例外)は条件の側で括ってある。
 *
 * 以前は「利用中かアーカイブ済みか」「カーソルの有無」で分かれた4本のクエリだったが、絞り込みを足すのを機に
 * 1本にまとめた(記録の一覧の Record.FindByUserIdWithFilter と同じ作り)。
 */
func (i *Deck) FindByUserIdWithFilter(
	ctx context.Context,
	uid string,
	archivedFlg bool,
	filter *entity.DeckListFilter,
	limit int,
	offset int,
	cursor time.Time,
) ([]*entity.Deck, error) {
	db := dbFromContext(ctx, i.db).WithContext(ctx)

	if filter == nil {
		filter = &entity.DeckListFilter{}
	}

	var conds []string
	var args []any
	add := func(cond sqlCondition) {
		conds = append(conds, cond.sql)
		args = append(args, cond.args...)
	}

	if !cursor.IsZero() {
		add(sqlCondition{"decks.created_at < ?", []any{cursor}})
	}

	// user_id を条件から外さないこと(リポジトリのインタフェースのコメント)。
	add(sqlCondition{"decks.user_id = ?", []any{uid}})

	if archivedFlg {
		add(sqlCondition{sql: "decks.archived_at IS NOT NULL"})
	} else {
		add(sqlCondition{sql: "decks.archived_at IS NULL"})
	}
	add(sqlCondition{sql: "decks.deleted_at IS NULL"})

	if len(filter.Keywords) > 0 {
		cond, keywordArgs := deckKeywordQuery(filter.Keywords)
		add(sqlCondition{cond, keywordArgs})
	}

	if len(filter.TagIds) > 0 {
		tagConds, err := deckListTagConditions(ctx, db, filter.TagIds)
		if err != nil {
			logError(ctx, err)
			return nil, err
		}
		for _, cond := range tagConds {
			add(cond)
		}
	}

	usageCond, hasUsageCond, err := deckListUsageCondition(filter)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}
	if hasUsageCond {
		add(usageCond)
	}

	order := "decks.created_at DESC"
	if !archivedFlg && cursor.IsZero() {
		// お気に入りのデッキを一覧の先頭に置く。PostgreSQL では false < true のため、JOIN が当たった
		// (= IS NULL が false の)お気に入りが先に来る。残りは新しい順。
		order = "user_favorite_decks.created_at IS NULL, decks.created_at DESC"
	}

	tx := db.Table(
		"decks",
	).Select(
		deckListSelect,
	).Joins(
		deckListJoins, uid,
	).Where(
		strings.Join(conds, " AND "), args...,
	).Order(
		order,
	).Limit(
		limit,
	)
	if cursor.IsZero() {
		tx = tx.Offset(offset)
	}

	var deckJoinDeckCodes []*model.DeckJoinDeckCode
	if err := tx.Scan(&deckJoinDeckCodes).Error; err != nil {
		logError(ctx, err)
		return nil, err
	}

	if len(deckJoinDeckCodes) == 0 {
		return []*entity.Deck{}, nil
	}

	spritesByDeckId, err := findDeckPokemonSpritesByDeckIds(ctx, i.db, deckIdsOf(deckJoinDeckCodes))
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	tagsByDeckId, err := findTagsByDeckIds(ctx, i.db, deckIdsOf(deckJoinDeckCodes))
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	var ret []*entity.Deck

	for _, djdc := range deckJoinDeckCodes {
		pokemonSprites := spritesByDeckId[djdc.DeckID]

		deck := entity.NewDeck(
			djdc.DeckID,
			djdc.DeckCreatedAt,
			djdc.DeckArchivedAt.Time,
			djdc.DeckFavoritedAt.Time,
			djdc.DeckUserId,
			djdc.DeckName,
			djdc.DeckPrivateFlg,
			entity.NewDeckCode(
				djdc.DeckCodeID,
				djdc.DeckCodeCreatedAt,
				djdc.DeckCodeUserId,
				djdc.DeckCodeDeckId,
				djdc.DeckCodeCode,
				djdc.DeckCodePrivateCodeFlg,
				djdc.DeckCodeMemo,
			),
			pokemonSprites,
		)
		deck.Tags = tagsByDeckId[djdc.DeckID]
		ret = append(ret, deck)
	}

	// latest_deck_code の付与タグをまとめてロードして載せる。
	if err := attachLatestDeckCodeTags(ctx, i.db, ret); err != nil {
		logError(ctx, err)
		return nil, err
	}

	return ret, nil
}

func (i *Deck) DeleteByUserId(
	ctx context.Context,
	uid string,
) error {
	db := dbFromContext(ctx, i.db)

	// アーカイブ済みデッキも含めて全件対象にする
	return db.Transaction(func(tx *gorm.DB) error {
		// 消す順序は「参照する側が先」。decks / deck_codes は論理削除のため、先に消すと
		// 以降のサブクエリが deleted_at IS NULL で0件になり、子の行が消し残る。
		//
		// 各サブクエリは毎回 tx.Model(...) から組み立てる。GORM の *gorm.DB は
		// 条件を積んでいくため、同じインスタンスを使い回すと条件が混ざる。
		//
		// サブクエリは Unscoped にして、論理削除済みの親も拾う。デッキやデッキコードを1件ずつ
		// 消したときはスプライト・タグの行が残るため、deleted_at IS NULL のままだと退会時に
		// 消し残る(cmd/check-deleted-users-data が leak として報告する。2026-11-29 に修正)。
		deckIds := func() *gorm.DB {
			return tx.Unscoped().Model(&model.Deck{}).Select("id").Where("user_id = ?", uid)
		}

		// デッキコードに紐づくタグを、デッキコードより先に消す。
		if tx := tx.Where(
			"deck_code_id IN (?)",
			tx.Unscoped().Model(&model.DeckCode{}).Select("id").Where("deck_id IN (?)", deckIds()),
		).Delete(&model.DeckCodeTag{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		// デッキコードのスプライトも同様に、デッキコードより先に消す。
		if tx := tx.Where(
			"deck_code_id IN (?)",
			tx.Unscoped().Model(&model.DeckCode{}).Select("id").Where("deck_id IN (?)", deckIds()),
		).Delete(&model.DeckCodePokemonSprite{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		// デッキコードを先に消す。decks を先に消すとサブクエリが0件になり消し残る。
		// ここで消えるのは「このユーザのデッキに紐づくコード」であり、
		// 作成者が他人のものも含む(デッキが消える以上、残しても参照先が無い)。
		if tx := tx.Where("deck_id IN (?)", deckIds()).Delete(&model.DeckCode{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		// デッキに紐づくタグ・スプライト・お気に入りも、decks を消す前にまとめて消す。
		// 論理削除の decks と違いこちらは実削除のため、消し残すと
		// 参照先の無い行が残る。
		if tx := tx.Where("deck_id IN (?)", deckIds()).Delete(&model.DeckTag{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		if tx := tx.Where("deck_id IN (?)", deckIds()).Delete(&model.DeckPokemonSprite{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		if tx := tx.Where("deck_id IN (?)", deckIds()).Delete(&model.UserFavoriteDeck{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		if tx := tx.Where("user_id = ?", uid).Delete(&model.Deck{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		return nil
	}, &sql.TxOptions{Isolation: sql.LevelDefault})
}

// Save はデッキ本体とタグの付与を1つのトランザクションにまとめられるよう、
// ctx にトランザクションがあればそれを使う(usecase.Deck.Create)。
func (i *Deck) Save(
	ctx context.Context,
	entity *entity.Deck,
) error {
	archivedAt := sql.NullTime{}
	archivedAt.Time = entity.ArchivedAt

	if entity.ArchivedAt.IsZero() {
		archivedAt.Valid = false
	} else {
		archivedAt.Valid = true
	}

	// お気に入りは user_favorite_decks で管理しているため、ここでは書き戻さない。
	deck := model.NewDeck(
		entity.ID,
		entity.CreatedAt,
		archivedAt,
		entity.UserId,
		entity.Name,
		entity.PrivateFlg,
	)

	var deckPokemonSpriteModals []*model.DeckPokemonSprite
	for i, pokemonSprite := range entity.PokemonSprites {
		// position が指定されていればスロットとして使う。
		// 未指定(0)は後方互換のため配列インデックスから採番する。
		position := pokemonSprite.Position
		if position == 0 {
			position = uint(i + 1)
		}
		deckPokemonSpriteModals = append(deckPokemonSpriteModals, model.NewDeckPokemonSprite(entity.ID, position, pokemonSprite.ID))
	}

	if entity.LatestDeckCode != nil {
		deckcode := model.NewDeckCode(
			entity.LatestDeckCode.ID,
			entity.LatestDeckCode.CreatedAt,
			entity.LatestDeckCode.UserId,
			entity.LatestDeckCode.DeckId,
			entity.LatestDeckCode.Code,
			entity.LatestDeckCode.PrivateCodeFlg,
			entity.LatestDeckCode.Memo,
		)

		return dbFromContext(ctx, i.db).Transaction(func(tx *gorm.DB) error {
			// Deck を先に保存して FK 制約を満たす
			if err := tx.Save(deck).Error; err != nil {
				logError(ctx, err)
				return err
			}

			if tx := tx.Where("deck_id = ?", entity.ID).Delete(&model.DeckPokemonSprite{}); tx.Error != nil {
				logError(ctx, tx.Error)
				return tx.Error
			}

			for _, deckPokemonSpriteModal := range deckPokemonSpriteModals {
				if err := tx.Save(deckPokemonSpriteModal).Error; err != nil {
					logError(ctx, err)
					// 存在しないスプライトIDは外部キーで弾かれる。クライアント起因なので 400 で返せるよう変換する。
					return wrapForeignKeyViolation(err)
				}
			}

			// デッキコードのIDが空でない場合は保存する
			if deckcode.ID != "" {
				if err := tx.Save(deckcode).Error; err != nil {
					logError(ctx, err)
					return err
				}
			}

			return nil
		}, &sql.TxOptions{Isolation: sql.LevelDefault})
	} else {
		return dbFromContext(ctx, i.db).Transaction(func(tx *gorm.DB) error {
			// Deck を先に保存して FK 制約を満たす
			if err := tx.Save(deck).Error; err != nil {
				logError(ctx, err)
				return err
			}

			if tx := tx.Where("deck_id = ?", entity.ID).Delete(&model.DeckPokemonSprite{}); tx.Error != nil {
				logError(ctx, tx.Error)
				return tx.Error
			}

			for _, deckPokemonSpriteModal := range deckPokemonSpriteModals {
				if err := tx.Save(deckPokemonSpriteModal).Error; err != nil {
					logError(ctx, err)
					// 存在しないスプライトIDは外部キーで弾かれる。クライアント起因なので 400 で返せるよう変換する。
					return wrapForeignKeyViolation(err)
				}
			}

			return nil
		}, &sql.TxOptions{Isolation: sql.LevelDefault})
	}
}

// ReplacePokemonSprites はデッキのスプライトだけを置き換える(本体には触れない)。
func (i *Deck) ReplacePokemonSprites(
	ctx context.Context,
	deckId string,
	sprites []*entity.PokemonSprite,
) error {
	return dbFromContext(ctx, i.db).Transaction(func(tx *gorm.DB) error {
		if tx := tx.Where("deck_id = ?", deckId).Delete(&model.DeckPokemonSprite{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		for idx, sprite := range sprites {
			// position 未指定(0)は配列インデックスから採番する(Save と同じ規約)。
			position := sprite.Position
			if position == 0 {
				position = uint(idx + 1)
			}

			if err := tx.Create(model.NewDeckPokemonSprite(deckId, position, sprite.ID)).Error; err != nil {
				logError(ctx, err)
				return wrapForeignKeyViolation(err)
			}
		}

		return nil
	})
}

func (i *Deck) Delete(
	ctx context.Context,
	id string,
) error {
	db := dbFromContext(ctx, i.db)

	var deckCodes []*model.DeckCode
	if tx := db.Where("deck_id = ?", id).Order("created_at ASC").Find(&deckCodes); tx.Error != nil {
		logError(ctx, tx.Error)
		return tx.Error
	}

	return db.Transaction(func(tx *gorm.DB) error {
		for _, deckCode := range deckCodes {
			if tx := tx.Where("id = ?", deckCode.ID).Delete(&model.DeckCode{}); tx.Error != nil {
				logError(ctx, tx.Error)
				return tx.Error
			}
		}

		// このデッキへのお気に入りも解除する。decks は論理削除だがこちらは実削除のため、
		// 残すと参照先の無い行になり、お気に入りの件数にも数えられてしまう。
		if tx := tx.Where("deck_id = ?", id).Delete(&model.UserFavoriteDeck{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		if tx := tx.Where("id = ?", id).Delete(&model.Deck{}); tx.Error != nil {
			logError(ctx, tx.Error)
			return tx.Error
		}

		return nil
	}, &sql.TxOptions{Isolation: sql.LevelDefault})
}

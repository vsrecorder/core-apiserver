package infrastructure

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

type CityleagueResult struct {
	db *gorm.DB
}

func NewCityleagueResult(
	db *gorm.DB,
) repository.CityleagueResultInterface {
	return &CityleagueResult{db}
}

// cityleague_results は入賞者1人につき1レコードを持つため、イベント単位の情報は
// 同じ値が入賞者の人数分だけ重複する。GROUP BY でイベント単位に畳んでから返す。
type cityleagueResultEventRow struct {
	OfficialEventId uint
	LeagueType      uint
	EventDate       time.Time
	ShopName        string
	PrefectureName  string
}

// cityleagueResultEventVenueCount は、FindEvents が会場を付ける、同じ日・同じリーグの先頭の件数。
// webapp が開催日のページの読み込み中に並べるカードの枚数(2枚)に合わせる。
const cityleagueResultEventVenueCount = 2

func (i *CityleagueResult) FindEvents(
	ctx context.Context,
	leagueType uint,
	fromDate time.Time,
	toDate time.Time,
) ([]*entity.CityleagueResultEvent, error) {
	// 入賞者の行(10万行ほど)を畳んでから会場を結合する。先に結合して店舗名でも GROUP BY すると、
	// 並べ替えが重くなり全期間で7倍かかる(2026-12-24 実測 40ms → 280ms)。
	//
	// position は、同じ日・同じリーグの中での順番。結果の一覧(FindByTerm)と同じく、追加された
	// 新しい順(orderByAddedDesc)に数える。
	events := i.db.Model(&model.CityleagueResult{}).
		Select(
			"official_event_id, league_type, event_date," +
				" ROW_NUMBER() OVER (PARTITION BY event_date, league_type" +
				" ORDER BY MIN(created_at) DESC, official_event_id ASC) AS position",
		).
		Group("official_event_id, league_type, event_date")

	if leagueType != 0 {
		events = events.Where("league_type = ?", leagueType)
	}

	if !fromDate.IsZero() && !toDate.IsZero() {
		events = events.Where("event_date >= ? AND event_date <= ?", fromDate, toDate)
	}

	// webapp が、開催日のページの先頭に並ぶ会場を入賞者を取らずに知るために、先頭の数件にだけ会場を付ける。
	// official_events や shops の行が欠けていても、結果のあるイベントは落とさないので LEFT JOIN にする
	var rows []*cityleagueResultEventRow
	if tx := i.db.Table("(?) AS events", events).
		Select(
			"events.official_event_id, events.league_type, events.event_date,"+
				" COALESCE(official_events.shop_name, '') AS shop_name,"+
				" COALESCE(prefectures.name, '') AS prefecture_name",
		).
		Joins(
			"LEFT JOIN official_events ON official_events.id = events.official_event_id AND events.position <= ?",
			cityleagueResultEventVenueCount,
		).
		Joins("LEFT JOIN shops ON shops.id = official_events.shop_id").
		Joins("LEFT JOIN prefectures ON prefectures.id = shops.prefecture_id").
		Order("events.event_date DESC, events.league_type ASC, events.position ASC").
		Scan(&rows); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	ret := []*entity.CityleagueResultEvent{}
	for _, row := range rows {
		ret = append(ret, entity.NewCityleagueResultEvent(
			row.OfficialEventId,
			row.LeagueType,
			row.EventDate,
			row.ShopName,
			row.PrefectureName,
		))
	}

	return ret, nil
}

// cityleagueResultWinnerRow は FindWinners の結果を受けるスキャン用の行。
type cityleagueResultWinnerRow struct {
	OfficialEventId      uint
	CityleagueScheduleId string
	PlayerName           string
	DeckCode             string
}

func (i *CityleagueResult) FindWinners(
	ctx context.Context,
	leagueType uint,
	fromDate time.Time,
	toDate time.Time,
) ([]*entity.CityleagueResultWinner, error) {
	// 1位の行だけを event_date の索引(idx_cityleague_results_event_date)で期間から引く。
	// 名前は players が持ち、取り込みが遅れて行が無いこともあるので LEFT JOIN にする(名前は空文字)。
	// 同じイベントに1位が2行あっても(取り込みの不整合)並びがぶれないよう、player_id まで並べる
	query := i.db.Table("cityleague_results").
		Select(
			"cityleague_results.official_event_id AS official_event_id,"+
				"cityleague_results.cityleague_schedule_id AS cityleague_schedule_id,"+
				"COALESCE(players.name, '') AS player_name,"+
				"cityleague_results.deck_code AS deck_code",
		).
		Joins("LEFT JOIN players ON players.id = cityleague_results.player_id").
		Where("cityleague_results.rank = ?", 1).
		Where(
			"cityleague_results.event_date >= ? AND cityleague_results.event_date <= ?",
			fromDate, toDate,
		)

	if leagueType != 0 {
		query = query.Where("cityleague_results.league_type = ?", leagueType)
	}

	var rows []*cityleagueResultWinnerRow
	if tx := query.Order(
		"cityleague_results.event_date DESC, cityleague_results.official_event_id ASC, cityleague_results.player_id ASC",
	).Scan(&rows); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	ret := []*entity.CityleagueResultWinner{}
	for _, row := range rows {
		ret = append(ret, entity.NewCityleagueResultWinner(
			row.OfficialEventId,
			row.CityleagueScheduleId,
			row.PlayerName,
			row.DeckCode,
		))
	}

	return ret, nil
}

// playerCityleagueResultRow は FindByPlayerId の結合結果を受けるスキャン用の行。
// official_events(+shops・prefectures)を結合するため、cityleague_results の
// モデルだけでは受けきれない。
type playerCityleagueResultRow struct {
	CityleagueScheduleId string
	OfficialEventId      uint
	LeagueType           uint
	EventDate            time.Time
	Rank                 uint
	Point                uint
	DeckCode             string
	EventTitle           string
	ShopName             string
	PrefectureName       string
	EnvironmentTitle     string
}

func (i *CityleagueResult) FindByPlayerId(
	ctx context.Context,
	playerId string,
	fromDate time.Time,
	toDate time.Time,
) ([]*entity.PlayerCityleagueResult, error) {
	// 大会名・店舗名・都道府県は official_events 側にしかないが、対象は1プレイヤーの入賞
	// (1シーズンでも数件)に限られるため、結合の追加コストは無視できる。呼び出し側で
	// イベントを引き直すと入賞の件数だけ往復が増えるので、ここで一度に揃える。
	// official_events 側の行が欠けていても入賞自体は表示したいのでLEFT JOINにする。
	query := i.db.Table("cityleague_results").
		Select(
			"cityleague_results.cityleague_schedule_id AS cityleague_schedule_id,"+
				"cityleague_results.official_event_id AS official_event_id,"+
				"cityleague_results.league_type AS league_type,"+
				"cityleague_results.event_date AS event_date,"+
				"cityleague_results.rank AS rank,"+
				"cityleague_results.point AS point,"+
				"cityleague_results.deck_code AS deck_code,"+
				"official_events.title AS event_title,"+
				"official_events.shop_name AS shop_name,"+
				"prefectures.name AS prefecture_name,"+
				"environments.title AS environment_title",
		).
		Joins(
			"LEFT JOIN official_events ON official_events.id = cityleague_results.official_event_id",
		).
		Joins(
			"LEFT JOIN shops ON shops.id = official_events.shop_id",
		).
		Joins(
			"LEFT JOIN prefectures ON prefectures.id = shops.prefecture_id",
		).
		Joins(
			"LEFT JOIN official_event_environments AS oee ON oee.official_event_id = cityleague_results.official_event_id",
		).
		// 対戦環境は開催日が属する期間で引く(official_event.go の結合と同じ考え方)。
		// official_events.date ではなく cityleague_results.event_date を基準にするのは、
		// official_events 側の行が欠けていても環境名は出したいため。
		//
		// 開催日時点の最新弾がカードプールに入らない大会は、開催日から引くと環境がズレる。
		// official_event_environments に例外登録があればそちらを優先する
		// (adr/official-event-environment-override.md)。
		Joins(
			"LEFT JOIN environments ON environments.id = COALESCE(oee.environment_id, (SELECT e.id FROM environments AS e WHERE e.from_date <= cityleague_results.event_date AND e.to_date >= cityleague_results.event_date))",
		).
		Where("cityleague_results.player_id = ?", playerId)

	// シーズン期間は [fromDate, toDate) の半開区間(usecase/season.go の取り決め)。
	if !fromDate.IsZero() {
		query = query.Where("cityleague_results.event_date >= ?", fromDate)
	}
	if !toDate.IsZero() {
		query = query.Where("cityleague_results.event_date < ?", toDate)
	}

	var rows []*playerCityleagueResultRow
	if tx := query.Order(
		"cityleague_results.event_date DESC, cityleague_results.rank ASC, cityleague_results.official_event_id ASC",
	).Scan(&rows); tx.Error != nil {
		return nil, tx.Error
	}

	ret := []*entity.PlayerCityleagueResult{}
	for _, row := range rows {
		ret = append(ret, entity.NewPlayerCityleagueResult(
			row.CityleagueScheduleId,
			row.OfficialEventId,
			row.LeagueType,
			row.EventDate,
			row.Rank,
			row.Point,
			row.DeckCode,
			row.EventTitle,
			row.ShopName,
			row.PrefectureName,
			row.EnvironmentTitle,
		))
	}

	return ret, nil
}

// cityleagueResultWithPlayerRow は入賞1件を、players から引いたプレイヤー名と合わせて受ける行。
// 名前は cityleague_results ではなく players が持つ(db/schema.sql の players のコメント参照)。
type cityleagueResultWithPlayerRow struct {
	model.CityleagueResult
	PlayerName string
}

// cityleagueResultWithPlayerColumns は入賞者を返す読み出しの SELECT 句。
// cityleague_results.* にしないのは、player_name 列を消す移行の途中(古い列が残っている間)に
// 同名の列が2つ並ばないようにするため。
const cityleagueResultWithPlayerColumns = "cityleague_results.cityleague_schedule_id," +
	"cityleague_results.official_event_id," +
	"cityleague_results.league_type," +
	"cityleague_results.event_date," +
	"cityleague_results.player_id," +
	"COALESCE(players.name, '') AS player_name," +
	"cityleague_results.rank," +
	"cityleague_results.point," +
	"cityleague_results.deck_code"

// withPlayer は入賞者に players の名前を結合したクエリを返す。
// 結果テーブルから players への外部キーは無く、名前の取り込みが遅れて行が無いこともあるので
// LEFT JOIN にして入賞自体は落とさない(名前は空文字)。
// players にも created_at があるため、ORDER BY・WHERE で created_at を使うときは表名を付ける。
func (i *CityleagueResult) withPlayer() *gorm.DB {
	return i.db.Table("cityleague_results").
		Select(cityleagueResultWithPlayerColumns).
		Joins("LEFT JOIN players ON players.id = cityleague_results.player_id")
}

func (i *CityleagueResult) FindByOfficialEventId(
	ctx context.Context,
	officialEventId uint,
) (*entity.CityleagueResult, error) {
	var models []*cityleagueResultWithPlayerRow
	if tx := i.withPlayer().Where("official_event_id = ?", officialEventId).Order("point DESC, player_id ASC").Find(&models); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	var eventResults []*entity.EventResult
	for _, model := range models {
		eventResults = append(eventResults, entity.NewEventResult(
			model.PlayerId,
			model.PlayerName,
			model.Rank,
			model.Point,
			model.DeckCode,
		))
	}

	if len(models) == 0 {
		return nil, apperror.ErrRecordNotFound
	}

	ret := entity.NewCityleagueResult(
		models[0].CityleagueScheduleId,
		models[0].OfficialEventId,
		models[0].LeagueType,
		models[0].EventDate,
		eventResults,
	)

	return ret, nil
}

func (i *CityleagueResult) FindByCityleagueScheduleId(
	ctx context.Context,
	leagueType uint,
	cityleagueScheduleId string,
) ([]*entity.CityleagueResult, error) {
	var models []*cityleagueResultWithPlayerRow
	if tx := i.withPlayer().Where("league_type = ? AND cityleague_schedule_id = ?", leagueType, cityleagueScheduleId).Order("event_date DESC, league_type ASC, official_event_id ASC, point DESC, player_id ASC").Find(&models); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	// OfficialEventId別にCityleagueResultをまとめる
	var oeList []uint
	oeMap := make(map[uint][]*cityleagueResultWithPlayerRow)
	for _, model := range models {
		if len(oeMap[model.OfficialEventId]) == 0 {
			oeList = append(oeList, model.OfficialEventId)
		}
		oeMap[model.OfficialEventId] = append(oeMap[model.OfficialEventId], model)
	}

	var ret []*entity.CityleagueResult
	for _, officialEventId := range oeList {
		cityleagueResults := oeMap[officialEventId]
		var eventResults []*entity.EventResult
		for _, cr := range cityleagueResults {
			eventResults = append(eventResults, entity.NewEventResult(
				cr.PlayerId,
				cr.PlayerName,
				cr.Rank,
				cr.Point,
				cr.DeckCode,
			))
		}

		if len(cityleagueResults) == 0 {
			continue
		}

		ret = append(ret, entity.NewCityleagueResult(
			cityleagueResults[0].CityleagueScheduleId,
			cityleagueResults[0].OfficialEventId,
			cityleagueResults[0].LeagueType,
			cityleagueResults[0].EventDate,
			eventResults,
		))
	}

	return ret, nil
}

// orderByAddedDesc は、大会(official_event_id)を結果が追加された新しい順に並べる ORDER BY の項。
//
// 大会結果一覧(webapp の /cityleague_results)は開催日ごとに1日ずつ読み込み、同じ開催日の中を
// この順に並べる(直近に取り込まれた大会ほど上に出す)。
// created_at は入賞者1人につき1行ずつ入り、同じ大会の中でも取り込みの間隔ぶん少しずつずれる。
// 行単位で並べると同じ大会の入賞者が point 順にならないので、大会ごとの最初の取り込み時刻
// (MIN)にそろえてから並べる。同時刻(created_at 追加前からある行など)は従来の順に落ちる。
//
// players を結合したクエリで使うため、同名の列がある created_at には表名を付ける。
const orderByAddedDesc = "MIN(cityleague_results.created_at) OVER (PARTITION BY cityleague_results.official_event_id) DESC"

func (i *CityleagueResult) FindByDate(
	ctx context.Context,
	leagueType uint,
	date time.Time,
) ([]*entity.CityleagueResult, error) {
	var models []*cityleagueResultWithPlayerRow
	if leagueType == 0 {
		if tx := i.withPlayer().Where("event_date = ?", date).Order(orderByAddedDesc + ", league_type ASC, official_event_id ASC, point DESC, player_id ASC").Find(&models); tx.Error != nil {
			logError(ctx, tx.Error)
			return nil, tx.Error
		}
	} else {
		if tx := i.withPlayer().Where("league_type = ? AND event_date = ?", leagueType, date).Order(orderByAddedDesc + ", league_type ASC, official_event_id ASC, point DESC, player_id ASC").Find(&models); tx.Error != nil {
			logError(ctx, tx.Error)
			return nil, tx.Error
		}
	}

	// OfficialEventId別にCityleagueResultをまとめる
	var oeList []uint
	oeMap := make(map[uint][]*cityleagueResultWithPlayerRow)
	for _, model := range models {
		if len(oeMap[model.OfficialEventId]) == 0 {
			oeList = append(oeList, model.OfficialEventId)
		}
		oeMap[model.OfficialEventId] = append(oeMap[model.OfficialEventId], model)
	}

	var ret []*entity.CityleagueResult
	for _, officialEventId := range oeList {
		cityleagueResults := oeMap[officialEventId]
		var eventResults []*entity.EventResult
		for _, cr := range cityleagueResults {
			eventResults = append(eventResults, entity.NewEventResult(
				cr.PlayerId,
				cr.PlayerName,
				cr.Rank,
				cr.Point,
				cr.DeckCode,
			))
		}

		if len(cityleagueResults) == 0 {
			continue
		}

		ret = append(ret, entity.NewCityleagueResult(
			cityleagueResults[0].CityleagueScheduleId,
			cityleagueResults[0].OfficialEventId,
			cityleagueResults[0].LeagueType,
			cityleagueResults[0].EventDate,
			eventResults,
		))
	}

	return ret, nil
}

func (i *CityleagueResult) FindByTerm(
	ctx context.Context,
	leagueType uint,
	fromDate time.Time,
	toDate time.Time,
) ([]*entity.CityleagueResult, error) {
	var models []*cityleagueResultWithPlayerRow
	if leagueType == 0 {
		if tx := i.withPlayer().Where("event_date >= ? AND event_date <= ?", fromDate, toDate).Order("event_date DESC, " + orderByAddedDesc + ", league_type ASC, official_event_id ASC, point DESC, player_id ASC").Find(&models); tx.Error != nil {
			logError(ctx, tx.Error)
			return nil, tx.Error
		}
	} else {
		if tx := i.withPlayer().Where("league_type = ? AND event_date >= ? AND event_date <= ?", leagueType, fromDate, toDate).Order("event_date DESC, " + orderByAddedDesc + ", league_type ASC, official_event_id ASC, point DESC, player_id ASC").Find(&models); tx.Error != nil {
			logError(ctx, tx.Error)
			return nil, tx.Error
		}
	}

	// OfficialEventId別にCityleagueResultをまとめる
	var oeList []uint
	oeMap := make(map[uint][]*cityleagueResultWithPlayerRow)
	for _, model := range models {
		if len(oeMap[model.OfficialEventId]) == 0 {
			oeList = append(oeList, model.OfficialEventId)
		}
		oeMap[model.OfficialEventId] = append(oeMap[model.OfficialEventId], model)
	}

	var ret []*entity.CityleagueResult
	for _, officialEventId := range oeList {
		cityleagueResults := oeMap[officialEventId]
		var eventResults []*entity.EventResult
		for _, cr := range cityleagueResults {
			eventResults = append(eventResults, entity.NewEventResult(
				cr.PlayerId,
				cr.PlayerName,
				cr.Rank,
				cr.Point,
				cr.DeckCode,
			))
		}

		if len(cityleagueResults) == 0 {
			continue
		}

		ret = append(ret, entity.NewCityleagueResult(
			cityleagueResults[0].CityleagueScheduleId,
			cityleagueResults[0].OfficialEventId,
			cityleagueResults[0].LeagueType,
			cityleagueResults[0].EventDate,
			eventResults,
		))
	}

	return ret, nil
}

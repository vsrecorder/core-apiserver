package infrastructure

import (
	"context"

	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

type UserStat struct {
	db *gorm.DB
}

func NewUserStat(
	db *gorm.DB,
) repository.UserStatInterface {
	return &UserStat{db}
}

type matchStatsResult struct {
	TotalMatches int
	Wins         int
	Draws        int
}

// recordStatsResult は records を1回走査して得る集計値。
// 記録数と、公式/Tonamel/自由形式イベントの種類数を条件付き集計でまとめて数える。
type recordStatsResult struct {
	RecordCount          int
	OfficialEventCount   int
	TonamelEventCount    int
	UnofficialEventCount int
}

func (i *UserStat) FindUserStat(
	ctx context.Context,
	userId string,
	period repository.StatPeriod,
	regulationId uint,
	excludeDefaultMatches bool,
) (*entity.UserStat, error) {
	var matchResult matchStatsResult

	matchQuery := dbWithDeadline(ctx, i.db).Table("matches").
		Select("COUNT(*) AS total_matches, SUM(CASE WHEN matches.victory_flg = true THEN 1 ELSE 0 END) AS wins, SUM(CASE WHEN matches.draw_flg = true THEN 1 ELSE 0 END) AS draws").
		Joins("JOIN records ON records.id = matches.record_id AND records.deleted_at IS NULL AND records.ignore_stats_flg = false").
		Where("matches.user_id = ? AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false", userId)

	// レギュレーション(スタンダード/エクストラ/殿堂)での絞り込み。0 は絞り込みなし。
	if regulationId != 0 {
		matchQuery = matchQuery.Where("records.regulation_id = ?", regulationId)
	}

	// 不戦勝/不戦敗の除外は対戦の集計にだけ効かせる。下の records の集計(記録数・
	// イベント数)は「記録した回数」であって対戦の有無とは無関係なため、触らない。
	matchQuery = applyExcludeDefaultMatches(matchQuery, excludeDefaultMatches)

	matchQuery = applyStatPeriod(matchQuery, period)

	if tx := matchQuery.Scan(&matchResult); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	// 記録数と各イベント種類数は、いずれも同じ records の同じ絞り込みに対する集計なので、
	// 記録を4回走査せず1回にまとめる。イベント種類数は「その条件に当てはまる値だけを
	// DISTINCT で数える」ため、CASE で条件外を NULL にして COUNT(DISTINCT ...) に渡す
	// （COUNT は NULL を数えないので、絞り込んでから DISTINCT するのと同じ結果になる）。
	var recordResult recordStatsResult
	recordQuery := dbWithDeadline(ctx, i.db).Table("records").
		Select("COUNT(*) AS record_count, "+
			"COUNT(DISTINCT CASE WHEN official_event_id != 0 THEN official_event_id END) AS official_event_count, "+
			"COUNT(DISTINCT CASE WHEN tonamel_event_id != '' THEN tonamel_event_id END) AS tonamel_event_count, "+
			"COUNT(DISTINCT CASE WHEN unofficial_event_id != '' THEN unofficial_event_id END) AS unofficial_event_count").
		Where("user_id = ? AND deleted_at IS NULL AND ignore_stats_flg = false", userId)

	if regulationId != 0 {
		recordQuery = recordQuery.Where("regulation_id = ?", regulationId)
	}

	recordQuery = applyStatPeriod(recordQuery, period)

	if tx := recordQuery.Scan(&recordResult); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	// 引き分けは負けに数えない。勝率も分母から除外する(勝ち/(勝ち+負け))。
	losses := matchResult.TotalMatches - matchResult.Wins - matchResult.Draws

	var winRate float64
	if decided := matchResult.Wins + losses; decided > 0 {
		winRate = float64(matchResult.Wins) / float64(decided)
	}

	return entity.NewUserStat(userId, recordResult.RecordCount, recordResult.OfficialEventCount, recordResult.TonamelEventCount, recordResult.UnofficialEventCount, matchResult.TotalMatches, matchResult.Wins, losses, winRate), nil
}

type officialEventTypeCountResult struct {
	TypeId uint
	Title  string
	Count  int
}

func (i *UserStat) FindOfficialEventTypeCounts(
	ctx context.Context,
	userId string,
	period repository.StatPeriod,
	regulationId uint,
) ([]*entity.OfficialEventTypeCount, error) {
	// 参加した公式イベントの ID を先に重複なく取り出し、それを official_events に当てて
	// (種別, タイトル) ごとに数える。FindUserStat の official_event_count と同じ絞り込みなので、
	// 件数の合計はそれと一致する。records と official_events を直接 JOIN すると
	// 同名の列(id など)の取り違えが起きやすく、期間の条件(applyStatPeriod)も
	// records.* で書かれているため、記録側は副問い合わせに閉じ込める。
	participated := i.db.Table("records").
		Select("DISTINCT records.official_event_id").
		Where("records.user_id = ? AND records.deleted_at IS NULL AND records.ignore_stats_flg = false AND records.official_event_id != 0", userId)

	if regulationId != 0 {
		participated = participated.Where("records.regulation_id = ?", regulationId)
	}

	participated = applyStatPeriod(participated, period)

	var rows []officialEventTypeCountResult
	tx := i.db.Table("official_events").
		// type_id は NULL を許す列なので、受け側の uint に入るよう 0 に寄せる
		Select("COALESCE(official_events.type_id, 0) AS type_id, official_events.title, COUNT(*) AS count").
		Where("official_events.id IN (?)", participated).
		Group("official_events.type_id, official_events.title").
		// 並びは表示側が決め直すが、応答を安定させるため決定的にしておく
		Order("count DESC, type_id, official_events.title").
		Scan(&rows)
	if tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	counts := make([]*entity.OfficialEventTypeCount, 0, len(rows))
	for _, row := range rows {
		counts = append(counts, &entity.OfficialEventTypeCount{
			TypeId: row.TypeId,
			Title:  row.Title,
			Count:  row.Count,
		})
	}

	return counts, nil
}

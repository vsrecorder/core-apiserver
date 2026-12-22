package infrastructure

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

type UserStatHistory struct {
	db *gorm.DB
}

func NewUserStatHistory(db *gorm.DB) repository.UserStatHistoryInterface {
	return &UserStatHistory{db}
}

type monthlyMatchResult struct {
	YearMonth    string
	TotalMatches int
	Wins         int
	Draws        int
}

func (i *UserStatHistory) FindUserStatHistory(
	ctx context.Context,
	userId string,
	fromDate time.Time,
	toDate time.Time,
	deckId string,
	regulationId uint,
	excludeDefaultMatches bool,
) ([]*entity.UserStatMonthly, error) {
	var results []monthlyMatchResult

	query := i.db.Table("matches").
		Select(
			"TO_CHAR(DATE_TRUNC('month', records.event_date), 'YYYY-MM') AS year_month, "+
				"COUNT(*) AS total_matches, "+
				"SUM(CASE WHEN matches.victory_flg = true THEN 1 ELSE 0 END) AS wins, "+
				"SUM(CASE WHEN matches.draw_flg = true THEN 1 ELSE 0 END) AS draws",
		).
		Joins("JOIN records ON records.id = matches.record_id AND records.deleted_at IS NULL AND records.ignore_stats_flg = false").
		Where("matches.user_id = ? AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false", userId).
		Where("records.event_date >= ? AND records.event_date < ?", fromDate, toDate)

	if deckId != "" {
		// デッキセレクタは records.deck_id を基準に選択肢を作っている（deck_usage_stat.go参照）。
		// matches.deck_id はマッチ作成時点の値がコピーされたまま更新されないため、
		// 記録後にデッキを変更した対戦がズレて、選択肢に出ているデッキの推移が
		// 実際より少なく（別のデッキでは多く）出てしまう。
		// そのため records.deck_id で絞り込み、選択肢と実データの基準を一致させる。
		query = query.Where("records.deck_id = ?", deckId)
	}

	// レギュレーション(スタンダード/エクストラ/殿堂)での絞り込み。0 は絞り込みなし。
	if regulationId != 0 {
		query = query.Where("records.regulation_id = ?", regulationId)
	}

	// 不戦勝/不戦敗は対戦が行われていないため、指定されたときは月ごとの集計から外す
	query = applyExcludeDefaultMatches(query, excludeDefaultMatches)

	tx := query.
		Group("DATE_TRUNC('month', records.event_date)").
		Order("DATE_TRUNC('month', records.event_date) ASC").
		Scan(&results)

	if tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	history := make([]*entity.UserStatMonthly, 0, len(results))
	for _, r := range results {
		// 引き分けは負けに数えない。勝率も分母から除外する(勝ち/(勝ち+負け))。
		losses := r.TotalMatches - r.Wins - r.Draws
		var winRate float64
		if decided := r.Wins + losses; decided > 0 {
			winRate = float64(r.Wins) / float64(decided)
		}
		history = append(history, entity.NewUserStatMonthly(r.YearMonth, r.TotalMatches, r.Wins, losses, winRate))
	}

	return history, nil
}

type statTrendBucketResult struct {
	// BucketStart は区切りの初日(YYYY-MM-DD)。DATE をそのまま time.Time で受けると UTC の 0 時に
	// なり、日本時間の暦日とずれるので、文字列で受けて日本時間の 0 時に直す。
	BucketStart  string
	TotalMatches int
	Wins         int
	Draws        int
}

func (i *UserStatHistory) FindUserStatTrend(
	ctx context.Context,
	userId string,
	unit string,
	period repository.StatPeriod,
	deckId string,
	excludeDefaultMatches bool,
) ([]*entity.StatTrendBucket, error) {
	// DATE_TRUNC の単位は引数で受けず、ここで決めた文字列だけを SQL に入れる。
	// 'week' は月曜始まり(ISO)で、画面の週の集計(usecase.weekRange)と同じ区切り。
	truncUnit := "month"
	if unit == entity.McpStatsTrendUnitWeek {
		truncUnit = "week"
	}
	bucket := "DATE_TRUNC('" + truncUnit + "', records.event_date)"

	var results []statTrendBucketResult

	query := dbWithDeadline(ctx, i.db).Table("matches").
		Select(
			"TO_CHAR("+bucket+", 'YYYY-MM-DD') AS bucket_start, "+
				"COUNT(*) AS total_matches, "+
				"SUM(CASE WHEN matches.victory_flg = true THEN 1 ELSE 0 END) AS wins, "+
				"SUM(CASE WHEN matches.draw_flg = true THEN 1 ELSE 0 END) AS draws",
		).
		Joins("JOIN records ON records.id = matches.record_id AND records.deleted_at IS NULL AND records.ignore_stats_flg = false").
		// 対戦した日の無い記録は区切りを決められない(区切りが NULL の行になり、下の日付の読み取りで
		// 失敗する)。期間を付けて呼ぶぶんには元から当たらないが、期間なしで呼ばれても壊れないようにする。
		Where("matches.user_id = ? AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false AND records.event_date IS NOT NULL", userId)

	query = applyStatPeriod(query, period)

	if deckId != "" {
		// 記録の使用デッキで絞る(FindUserStatHistory と同じ理由)。
		query = query.Where("records.deck_id = ?", deckId)
	}

	query = applyExcludeDefaultMatches(query, excludeDefaultMatches)

	if tx := query.Group(bucket).Order(bucket + " ASC").Scan(&results); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	buckets := make([]*entity.StatTrendBucket, 0, len(results))
	for _, r := range results {
		start, err := time.ParseInLocation("2006-01-02", r.BucketStart, time.Local)
		if err != nil {
			logError(ctx, err)
			return nil, err
		}

		// 引き分けは負けに数えない。勝率も分母から除外する(勝ち/(勝ち+負け))。
		losses := r.TotalMatches - r.Wins - r.Draws
		var winRate float64
		if decided := r.Wins + losses; decided > 0 {
			winRate = float64(r.Wins) / float64(decided)
		}

		buckets = append(buckets, &entity.StatTrendBucket{
			Start:        start,
			TotalMatches: r.TotalMatches,
			Wins:         r.Wins,
			Losses:       losses,
			WinRate:      winRate,
		})
	}

	return buckets, nil
}

type userStatMatchResultRow struct {
	// DATE をそのまま time.Time で受けると UTC の 0 時になり日本時間の暦日とずれるので、文字列で受ける
	EventDate  string
	VictoryFlg bool
	DrawFlg    bool
}

func (i *UserStatHistory) FindUserStatMatchResults(
	ctx context.Context,
	userId string,
	fromDate time.Time,
	toDate time.Time,
	excludeDefaultMatches bool,
) ([]*entity.UserStatMatchResult, error) {
	var rows []userStatMatchResultRow

	query := dbWithDeadline(ctx, i.db).Table("matches").
		Select(
			"TO_CHAR(records.event_date, 'YYYY-MM-DD') AS event_date, "+
				"matches.victory_flg AS victory_flg, "+
				"matches.draw_flg AS draw_flg",
		).
		Joins("JOIN records ON records.id = matches.record_id AND records.deleted_at IS NULL AND records.ignore_stats_flg = false").
		Where("matches.user_id = ? AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false", userId).
		Where("records.event_date >= ? AND records.event_date < ?", fromDate, toDate)

	// 不戦勝/不戦敗は対戦が行われていないので、指定されたときは並びから外す(連勝に数えず、連勝も切らない)
	query = applyExcludeDefaultMatches(query, excludeDefaultMatches)

	// 対戦した順。同じ日の記録は作った順、記録の中は画面と同じ position の順。
	// 最後の id は、ほかがすべて同じときにも並びを一意にするため(呼ぶたびに連勝の数が変わらないように)
	tx := query.
		Order("records.event_date ASC, records.created_at ASC, records.id ASC, matches.position ASC, matches.created_at ASC, matches.id ASC").
		Scan(&rows)
	if tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	results := make([]*entity.UserStatMatchResult, 0, len(rows))
	for _, row := range rows {
		results = append(results, &entity.UserStatMatchResult{
			EventDate: row.EventDate,
			Victory:   row.VictoryFlg,
			Draw:      row.DrawFlg,
		})
	}

	return results, nil
}

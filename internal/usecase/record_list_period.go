package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

/*
 * 一覧の絞り込みの期間(対戦環境・シーズン・スタンダードレギュレーション)の解決。
 *
 * 記録の一覧(Record.FindByUserIdWithFilter)と、デッキの一覧の「使った期間」(Deck.FindByUserIdWithFilter)が使う。
 * どちらも期間は entity.RecordListFilter の期間の項目で持ち、リポジトリへ渡す前にここで解決する
 * (リポジトリは環境・シーズン・レギュレーションの表を引かない)。
 */

// recordListPeriodRepos は、期間の解決に使うリポジトリの束。
type recordListPeriodRepos struct {
	// environment / officialEventEnvironment は、対戦環境の範囲(統計と同じ buildStatPeriod)を解決するために使う。
	environment              repository.EnvironmentInterface
	officialEventEnvironment repository.OfficialEventEnvironmentInterface
	// championshipSeries / standardRegulation は、シーズン・スタンダードレギュレーションの期間
	// (統計と同じ from_date〜to_date)を引くために使う。
	championshipSeries repository.ChampionshipSeriesInterface
	standardRegulation repository.StandardRegulationInterface
}

/*
 * resolve は、絞り込みの期間のうちシーズン・スタンダードレギュレーション・対戦環境を解決した写しを返す
 * (呼び出し元の filter は書き換えない)。どれも指定されていなければ filter をそのまま返す。nil なら nil。
 * 知らないシーズン・レギュレーション・環境なら apperror.ErrSeasonNotFound / ErrStandardRegulationNotFound /
 * ErrEnvironmentNotFound を返す。
 */
func (r recordListPeriodRepos) resolve(
	ctx context.Context,
	filter *entity.RecordListFilter,
) (*entity.RecordListFilter, error) {
	if filter != nil && (filter.Season != "" || filter.StandardRegulationId != "") {
		resolved, err := r.resolvePeriod(ctx, filter)
		if err != nil {
			return nil, err
		}
		filter = resolved
	}

	if filter != nil && filter.EnvironmentId != "" {
		resolved, err := r.resolveEnvironment(ctx, filter)
		if err != nil {
			return nil, err
		}
		filter = resolved
	}

	return filter, nil
}

/*
 * resolvePeriod は、一覧の絞り込みのシーズン・スタンダードレギュレーションを、それぞれの
 * 期間(統計の season / standard_regulation_id と同じ from_date〜to_date)に解決し、From / To を狭める。
 * 日付の指定(From / To)と同時に指定されていれば、すべての期間の交差になる。交差が空なら From > To になり、
 * リポジトリは0件を返す。呼び出し元の filter は書き換えず、範囲を詰めた写しを返す。
 * 知らないシーズン・レギュレーションなら apperror.ErrSeasonNotFound / ErrStandardRegulationNotFound を返す。
 */
func (r recordListPeriodRepos) resolvePeriod(
	ctx context.Context,
	filter *entity.RecordListFilter,
) (*entity.RecordListFilter, error) {
	resolved := *filter

	// from は含む日、toExclusive は含まない日(翌日0時)。From / To はどちらも含む日で持つ
	narrow := func(from time.Time, toExclusive time.Time) {
		fromDate := from.Format(time.DateOnly)
		toDate := toExclusive.AddDate(0, 0, -1).Format(time.DateOnly)
		// YYYY-MM-DD どうしは文字列の大小が日付の前後と一致する
		if resolved.From == "" || fromDate > resolved.From {
			resolved.From = fromDate
		}
		if resolved.To == "" || toDate < resolved.To {
			resolved.To = toDate
		}
	}

	if filter.Season != "" {
		from, to, err := seasonRange(ctx, r.championshipSeries, filter.Season, timeNow())
		if err != nil {
			if errors.Is(err, apperror.ErrRecordNotFound) {
				return nil, apperror.ErrSeasonNotFound
			}
			return nil, err
		}
		narrow(from, to)
	}

	if filter.StandardRegulationId != "" {
		reg, err := r.standardRegulation.FindById(ctx, filter.StandardRegulationId)
		if err != nil {
			if errors.Is(err, apperror.ErrRecordNotFound) {
				return nil, apperror.ErrStandardRegulationNotFound
			}
			logError(ctx, err)
			return nil, err
		}
		// to_date は含む日なので、翌日を含まない上限にする(統計の StatPeriodFor と同じ)
		from := time.Date(reg.FromDate.Year(), reg.FromDate.Month(), reg.FromDate.Day(), 0, 0, 0, 0, time.Local)
		to := time.Date(reg.ToDate.Year(), reg.ToDate.Month(), reg.ToDate.Day(), 0, 0, 0, 0, time.Local).AddDate(0, 0, 1)
		narrow(from, to)
	}

	return &resolved, nil
}

/*
 * resolveEnvironment は、一覧の絞り込みの対戦環境を、環境別の成績と同じ範囲に解決する
 * (buildStatPeriod: いまの環境は終了日で区切らない・開催日と環境がずれる公式イベントの例外を効かせる)。
 * 呼び出し元の filter は書き換えず、範囲を詰めた写しを返す。
 * 知らない環境なら apperror.ErrEnvironmentNotFound を返す。
 */
func (r recordListPeriodRepos) resolveEnvironment(
	ctx context.Context,
	filter *entity.RecordListFilter,
) (*entity.RecordListFilter, error) {
	period, err := buildStatPeriod(ctx, r.environment, r.officialEventEnvironment, filter.EnvironmentId, time.Time{}, time.Time{})
	if err != nil {
		if errors.Is(err, apperror.ErrRecordNotFound) {
			return nil, apperror.ErrEnvironmentNotFound
		}
		return nil, err
	}

	// period.From / To は環境の暦日の 0 時(time.Local)。日付だけを渡す
	envPeriod := &entity.RecordListEnvironmentPeriod{
		From:                    period.From.Format(time.DateOnly),
		IncludeOfficialEventIds: period.IncludeOfficialEventIds,
		ExcludeOfficialEventIds: period.ExcludeOfficialEventIds,
	}
	if !period.To.IsZero() {
		envPeriod.To = period.To.Format(time.DateOnly)
	}

	resolved := *filter
	resolved.EnvironmentPeriod = envPeriod
	return &resolved, nil
}

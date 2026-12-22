package usecase

import (
	"context"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

type UserStatHistoryInterface interface {
	GetUserStatHistory(
		ctx context.Context,
		userId string,
		period string,
		season string,
		// year は period が "year" のときの暦年 YYYY。空文字なら今年
		year string,
		deckId string,
		regulationId uint,
		// excludeDefaultMatches が true なら不戦勝/不戦敗を集計から外す
		excludeDefaultMatches bool,
	) ([]*entity.UserStatMonthly, error)

	// GetUserStatHighlights は、暦年 year(YYYY。空文字なら今年)の「いちばん」
	// (最長の連勝・いちばん対戦した日)を返す。年のバトルレポートが使う。
	GetUserStatHighlights(
		ctx context.Context,
		userId string,
		year string,
		// excludeDefaultMatches が true なら不戦勝/不戦敗を数えない(連勝にも入れず、連勝も切らない)
		excludeDefaultMatches bool,
	) (*entity.UserStatHighlights, error)
}

type UserStatHistory struct {
	repo                   repository.UserStatHistoryInterface
	championshipSeriesRepo repository.ChampionshipSeriesInterface
}

func NewUserStatHistory(
	repo repository.UserStatHistoryInterface,
	championshipSeriesRepo repository.ChampionshipSeriesInterface,
) UserStatHistoryInterface {
	return &UserStatHistory{repo, championshipSeriesRepo}
}

func (u *UserStatHistory) GetUserStatHistory(
	ctx context.Context,
	userId string,
	period string,
	season string,
	year string,
	deckId string,
	regulationId uint,
	excludeDefaultMatches bool,
) ([]*entity.UserStatMonthly, error) {
	now := time.Now().Local()
	thisMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
	nextMonth := thisMonth.AddDate(0, 1, 0)

	var fromDate, toDate time.Time
	var err error

	switch period {
	case "3months":
		fromDate = thisMonth.AddDate(0, -2, 0)
		toDate = nextMonth
	case "6months":
		fromDate = thisMonth.AddDate(0, -5, 0)
		toDate = nextMonth
	case "year":
		// 暦年(1月〜12月)。年のバトルレポートの「月ごとの対戦数」が使う
		fromDate, toDate, err = yearRange(year, now)
		if err != nil {
			logError(ctx, err)
			return nil, err
		}
	default: // "season"
		fromDate, toDate, err = seasonRange(ctx, u.championshipSeriesRepo, season, now)
		if err != nil {
			logError(ctx, err)
			return nil, err
		}
	}

	return u.repo.FindUserStatHistory(ctx, userId, fromDate, toDate, deckId, regulationId, excludeDefaultMatches)
}

func (u *UserStatHistory) GetUserStatHighlights(
	ctx context.Context,
	userId string,
	year string,
	excludeDefaultMatches bool,
) (*entity.UserStatHighlights, error) {
	fromDate, toDate, err := yearRange(year, time.Now().Local())
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	results, err := u.repo.FindUserStatMatchResults(ctx, userId, fromDate, toDate, excludeDefaultMatches)
	if err != nil {
		return nil, err
	}

	return entity.NewUserStatHighlights(results), nil
}

package usecase

import (
	"context"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

type CityleagueResultInterface interface {
	FindEvents(
		ctx context.Context,
		leagueType uint,
		fromDate time.Time,
		toDate time.Time,
	) ([]*entity.CityleagueResultEvent, error)

	FindWinners(
		ctx context.Context,
		leagueType uint,
		fromDate time.Time,
		toDate time.Time,
	) ([]*entity.CityleagueResultWinner, error)

	FindWinnersByOfficialEventIds(
		ctx context.Context,
		officialEventIds []uint,
	) ([]*entity.CityleagueResultWinner, error)

	FindShops(
		ctx context.Context,
	) ([]*entity.CityleagueResultShop, error)

	FindShopEvents(
		ctx context.Context,
		shopId uint,
	) (*entity.CityleagueResultShop, []*entity.CityleagueResultShopEvent, error)

	FindByOfficialEventId(
		ctx context.Context,
		officialEventId uint,
	) (*entity.CityleagueResult, error)

	FindByCityleagueScheduleId(
		ctx context.Context,
		leagueType uint,
		cityleagueScheduleId string,
	) ([]*entity.CityleagueResult, error)

	FindByDate(
		ctx context.Context,
		leagueType uint,
		date time.Time,
	) ([]*entity.CityleagueResult, error)

	FindByTerm(
		ctx context.Context,
		leagueType uint,
		fromDate time.Time,
		toDate time.Time,
	) ([]*entity.CityleagueResult, error)
}

type CityleagueResult struct {
	repository CityleagueResultInterface
}

func NewCityleagueResult(
	repository CityleagueResultInterface,
) *CityleagueResult {
	return &CityleagueResult{repository}
}

func (u *CityleagueResult) FindEvents(
	ctx context.Context,
	leagueType uint,
	fromDate time.Time,
	toDate time.Time,
) ([]*entity.CityleagueResultEvent, error) {
	return u.repository.FindEvents(ctx, leagueType, fromDate, toDate)
}

func (u *CityleagueResult) FindWinners(
	ctx context.Context,
	leagueType uint,
	fromDate time.Time,
	toDate time.Time,
) ([]*entity.CityleagueResultWinner, error) {
	return u.repository.FindWinners(ctx, leagueType, fromDate, toDate)
}

func (u *CityleagueResult) FindWinnersByOfficialEventIds(
	ctx context.Context,
	officialEventIds []uint,
) ([]*entity.CityleagueResultWinner, error) {
	return u.repository.FindWinnersByOfficialEventIds(ctx, officialEventIds)
}

func (u *CityleagueResult) FindShops(
	ctx context.Context,
) ([]*entity.CityleagueResultShop, error) {
	return u.repository.FindShops(ctx)
}

func (u *CityleagueResult) FindShopEvents(
	ctx context.Context,
	shopId uint,
) (*entity.CityleagueResultShop, []*entity.CityleagueResultShopEvent, error) {
	return u.repository.FindShopEvents(ctx, shopId)
}

func (u *CityleagueResult) FindByOfficialEventId(
	ctx context.Context,
	officialEventId uint,
) (*entity.CityleagueResult, error) {
	return u.repository.FindByOfficialEventId(ctx, officialEventId)
}

func (u *CityleagueResult) FindByCityleagueScheduleId(
	ctx context.Context,
	leagueType uint,
	cityleagueScheduleId string,
) ([]*entity.CityleagueResult, error) {
	return u.repository.FindByCityleagueScheduleId(ctx, leagueType, cityleagueScheduleId)
}

func (u *CityleagueResult) FindByDate(
	ctx context.Context,
	leagueType uint,
	date time.Time,
) ([]*entity.CityleagueResult, error) {
	return u.repository.FindByDate(ctx, leagueType, date)
}

func (u *CityleagueResult) FindByTerm(
	ctx context.Context,
	leagueType uint,
	fromDate time.Time,
	toDate time.Time,
) ([]*entity.CityleagueResult, error) {
	return u.repository.FindByTerm(ctx, leagueType, fromDate, toDate)
}

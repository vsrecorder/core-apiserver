package controller

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/controller/apierror"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
	"github.com/vsrecorder/core-apiserver/internal/controller/presenter"
	"github.com/vsrecorder/core-apiserver/internal/controller/validation"
	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

const (
	CityleagueResultsPath       = "/cityleague_results"
	CityleagueResultEventsPath  = "/events"
	CityleagueResultWinnersPath = "/winners"
)

type CityleagueResult struct {
	router  *gin.Engine
	usecase usecase.CityleagueResultInterface
}

func NewCityleagueResult(
	router *gin.Engine,
	usecase usecase.CityleagueResultInterface,
) *CityleagueResult {
	return &CityleagueResult{router, usecase}
}

func (c *CityleagueResult) RegisterRoute(relativePath string) {
	r := c.router.Group(relativePath + CityleagueResultsPath)
	r.GET(
		"",
		validation.CityleagueResultGetByDateMiddleware(),
		c.GetByDate,
		validation.CityleagueResultGetByTermMiddleware(),
		c.GetByTerm,
		validation.CityleagueResultGetByOfficialEventIdMiddleware(),
		c.GetByOfficialEventId,
		c.Get,
	)
	r.GET(
		CityleagueResultEventsPath,
		validation.CityleagueResultGetEventsMiddleware(),
		c.GetEvents,
	)
	r.GET(
		CityleagueResultWinnersPath,
		validation.CityleagueResultGetWinnersMiddleware(),
		c.GetWinners,
	)
}

// GetEvents は結果が登録されているイベントを、入賞者を含めずに返す。
// 入賞者まで返す "" のハンドラは全期間で十数MBに達するため、イベントの識別子と開催日だけを
// 必要とする用途（webapp の sitemap 生成など）はこちらを使う。
func (c *CityleagueResult) GetEvents(ctx *gin.Context) {
	leagueType := helper.GetLeagueType(ctx)
	fromDate := helper.GetFromDate(ctx)
	toDate := helper.GetToDate(ctx)

	cityleagueResultEvents, err := c.usecase.FindEvents(ctx.Request.Context(), leagueType, fromDate, toDate)
	if err != nil {
		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	res := presenter.NewCityleagueResultGetEventsResponse(len(cityleagueResultEvents), cityleagueResultEvents)

	ctx.JSON(http.StatusOK, res)
}

// GetWinners は期間内のイベントの優勝者(1位)だけを返す。
// webapp の月・シーズン・環境ごとのまとめが、数百件のイベントの各行に優勝デッキを添えるために使う。
// 入賞者つきの "" のハンドラは31日までしか引けず、イベントごとに引くと数百回の往復になる。
func (c *CityleagueResult) GetWinners(ctx *gin.Context) {
	leagueType := helper.GetLeagueType(ctx)
	fromDate := helper.GetFromDate(ctx)
	toDate := helper.GetToDate(ctx)

	cityleagueResultWinners, err := c.usecase.FindWinners(ctx.Request.Context(), leagueType, fromDate, toDate)
	if err != nil {
		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	res := presenter.NewCityleagueResultGetWinnersResponse(len(cityleagueResultWinners), cityleagueResultWinners)

	ctx.JSON(http.StatusOK, res)
}

func (c *CityleagueResult) GetByDate(ctx *gin.Context) {
	leagueType := helper.GetLeagueType(ctx)
	date := helper.GetDate(ctx)

	if date.Equal((time.Time{})) {
		return
	}

	cityleagueResults, err := c.usecase.FindByDate(ctx.Request.Context(), leagueType, date)
	if err != nil {
		if errors.Is(err, apperror.ErrRecordNotFound) {
			apierror.ErrNotFound.JSON(ctx, err)
			return
		}

		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	res := presenter.NewCityleagueResultGetByDateResponse(leagueType, date, len(cityleagueResults), cityleagueResults)

	ctx.JSON(http.StatusOK, res)
	ctx.Abort()
}

func (c *CityleagueResult) GetByTerm(ctx *gin.Context) {
	leagueType := helper.GetLeagueType(ctx)
	fromDate := helper.GetFromDate(ctx)
	toDate := helper.GetToDate(ctx)

	if (fromDate.Equal(time.Time{})) && (toDate.Equal(time.Time{})) {
		return
	}

	cityleagueResults, err := c.usecase.FindByTerm(ctx.Request.Context(), leagueType, fromDate, toDate)
	if err != nil {
		if errors.Is(err, apperror.ErrRecordNotFound) {
			apierror.ErrNotFound.JSON(ctx, err)
			return
		}

		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	res := presenter.NewCityleagueResultGetByTermResponse(leagueType, fromDate, toDate, len(cityleagueResults), cityleagueResults)

	ctx.JSON(http.StatusOK, res)
	ctx.Abort()
}

func (c *CityleagueResult) GetByOfficialEventId(ctx *gin.Context) {
	id := helper.GetOfficialEventId(ctx)

	if id == 0 {
		return
	}

	cityleagueResults, err := c.usecase.FindByOfficialEventId(ctx.Request.Context(), id)
	if err != nil {
		if errors.Is(err, apperror.ErrRecordNotFound) {
			apierror.ErrNotFound.JSON(ctx, err)
			return
		}

		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	res := presenter.NewCityleagueResultGetByOfficialEventIdResponse(cityleagueResults)

	ctx.JSON(http.StatusOK, res)
	ctx.Abort()
}

func (c *CityleagueResult) Get(ctx *gin.Context) {
	leagueType := helper.GetLeagueType(ctx)
	date := time.Now()
	fromDate := date.AddDate(0, 0, -6)
	fromDate = time.Date(fromDate.Year(), fromDate.Month(), fromDate.Day(), 0, 0, 0, 0, time.Local)
	toDate := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.Local)

	cityleagueResults, err := c.usecase.FindByTerm(ctx.Request.Context(), leagueType, fromDate, toDate)
	if err != nil {
		if errors.Is(err, apperror.ErrRecordNotFound) {
			apierror.ErrNotFound.JSON(ctx, err)
			return
		}

		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	res := presenter.NewCityleagueResultGetByTermResponse(leagueType, fromDate, toDate, len(cityleagueResults), cityleagueResults)

	ctx.JSON(http.StatusOK, res)
}

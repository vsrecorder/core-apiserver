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
	CityleagueResultShopsPath   = "/shops"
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
	r.GET(
		CityleagueResultShopsPath,
		c.GetShops,
	)
	r.GET(
		CityleagueResultShopsPath+"/:shop_id",
		validation.CityleagueResultGetShopEventsMiddleware(),
		c.GetShopEvents,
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
//
// official_event_ids でイベントIDを並べたときは、期間ではなくそのイベントの優勝者を返す。
// webapp の大会ページの関連リンク・最新の大会の各行が、数件〜20件ほどのイベントに優勝者を添えるために使う。
// 以前はイベントごとに入賞者つきの結果(official_event_id)を引いていて、大会ページ1枚で7回ほどの往復と、
// 入賞者全員ぶんの読み込みになっていた(2026-12-30 に AI クローラが集中したとき、webapp のワーカーが落ちた)。
func (c *CityleagueResult) GetWinners(ctx *gin.Context) {
	if officialEventIds := helper.GetOfficialEventIds(ctx); len(officialEventIds) > 0 {
		cityleagueResultWinners, err := c.usecase.FindWinnersByOfficialEventIds(ctx.Request.Context(), officialEventIds)
		if err != nil {
			apierror.ErrInternalServerError.JSON(ctx, err)
			return
		}

		res := presenter.NewCityleagueResultGetWinnersResponse(len(cityleagueResultWinners), cityleagueResultWinners)

		ctx.JSON(http.StatusOK, res)
		return
	}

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

// GetShops は、結果が登録されているイベントを開催した店舗を、件数と開催日の幅つきで返す。
// webapp の「店舗から探す」の索引と、サイトマップに使う。
//
// 店舗マスタも結果も公式サイトが公開している情報なので、ほかの結果の API と同じく認証は要求しない。
func (c *CityleagueResult) GetShops(ctx *gin.Context) {
	cityleagueResultShops, err := c.usecase.FindShops(ctx.Request.Context())
	if err != nil {
		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	res := presenter.NewCityleagueResultGetShopsResponse(cityleagueResultShops)

	ctx.JSON(http.StatusOK, res)
}

// GetShopEvents は、店舗と、その店舗で開催された結果のあるイベントを優勝者(1位)つきで返す。
// webapp の店舗ごとのページに使う。イベントの一覧(/events)は店舗を一部の行にしか付けず、
// 公式イベントは 186 日ぶんずつしか引けないので、店舗を指定して全期間を1回で引けるようにする。
// 1店舗のイベントは多くて 200 件ほど(2026-12 時点の最多は 160 件)。
func (c *CityleagueResult) GetShopEvents(ctx *gin.Context) {
	shopId := helper.GetShopId(ctx)

	cityleagueResultShop, cityleagueResultShopEvents, err := c.usecase.FindShopEvents(ctx.Request.Context(), shopId)
	if err != nil {
		if errors.Is(err, apperror.ErrRecordNotFound) {
			apierror.ErrNotFound.JSON(ctx, err)
			return
		}

		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	res := presenter.NewCityleagueResultGetShopEventsResponse(cityleagueResultShop, cityleagueResultShopEvents)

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

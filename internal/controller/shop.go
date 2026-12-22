package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/controller/apierror"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
	"github.com/vsrecorder/core-apiserver/internal/controller/presenter"
	"github.com/vsrecorder/core-apiserver/internal/controller/validation"
	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

const (
	ShopsPath = "/shops"
)

type Shop struct {
	router  *gin.Engine
	usecase usecase.ShopInterface
}

func NewShop(
	router *gin.Engine,
	usecase usecase.ShopInterface,
) *Shop {
	return &Shop{router, usecase}
}

func (c *Shop) RegisterRoute(relativePath string) {
	r := c.router.Group(relativePath + ShopsPath)
	r.GET(
		"",
		validation.ShopGetMiddleware(),
		c.Get,
	)
	r.GET(
		"/:shop_id"+OfficialEventsPath,
		validation.ShopOfficialEventGetMiddleware(),
		c.GetOfficialEvents,
	)
}

// Get は店舗を検索する。Myジムに登録する店舗を選ぶために使う。
//
// 店舗マスタは公式サイトが公開している情報のため認証は要求しない
// (official_events / cityleague_schedules と同じ扱い)。
func (c *Shop) Get(ctx *gin.Context) {
	keyword := helper.GetKeyword(ctx)
	limit := helper.GetLimit(ctx)

	shops, err := c.usecase.Find(ctx.Request.Context(), keyword, limit)
	if err != nil {
		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	res := presenter.NewShopGetResponse(keyword, shops)

	ctx.JSON(http.StatusOK, res)
}

// GetOfficialEvents は店舗と、その店舗で期間内に開催される公式イベントを返す。
//
// 記録した直後に「この店の次の予定」を見せて Myジムへの登録を勧めるために使う。
// 店舗マスタも公式イベントも公式サイトが公開している情報なので、Get と同じく認証は要求しない。
func (c *Shop) GetOfficialEvents(ctx *gin.Context) {
	shopId := helper.GetShopId(ctx)
	startDate := helper.GetStartDate(ctx)
	endDate := helper.GetEndDate(ctx)

	shop, officialEvents, err := c.usecase.FindOfficialEvents(
		ctx.Request.Context(),
		shopId,
		startDate,
		endDate,
	)
	if err != nil {
		if errors.Is(err, apperror.ErrRecordNotFound) {
			apierror.ErrNotFound.JSON(ctx, err)
			return
		}

		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	res := presenter.NewShopOfficialEventGetResponse(startDate, endDate, shop, officialEvents)

	ctx.JSON(http.StatusOK, res)
}

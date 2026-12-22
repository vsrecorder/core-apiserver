package validation

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/controller/apierror"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
)

// shopEventsRangeMaxDays は店舗の予定を1度に引ける期間の最大日数。
//
// 認証の要らない API なので、上限が無いと1リクエストで店舗の全期間を引けてしまう。
// 呼び出し側(記録直後の「次の予定」)は2週間ぶんを引くので、それに対して余裕を取る。
const shopEventsRangeMaxDays = 31

func ShopGetMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		keyword, err := helper.ParseQueryKeyword(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		// キーワードが無いと店舗マスタの先頭 limit 件が返るだけで意味がなく、
		// 「検索したのに探している店が出ない」と読めてしまうため弾く。
		if keyword == "" {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		// 既定件数と上限は usecase.Shop が持つ。ここは形式だけを見て 0(未指定)を通す。
		limit, err := helper.ParseQueryLimitOptional(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		helper.SetKeyword(ctx, keyword)
		helper.SetLimit(ctx, limit)
	}
}

func ShopOfficialEventGetMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		shopId, err := helper.ParseParamShopId(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		startDate, err := helper.ParseQueryStartDate(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		endDate, err := helper.ParseQueryEndDate(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		// startDate > endDate の場合
		if endDate.Before(startDate) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if endDate.Sub(startDate) > shopEventsRangeMaxDays*24*time.Hour {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		helper.SetShopId(ctx, shopId)
		helper.SetStartDate(ctx, startDate)
		helper.SetEndDate(ctx, endDate)
	}
}

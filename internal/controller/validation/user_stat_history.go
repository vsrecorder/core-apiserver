package validation

import (
	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/controller/apierror"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
)

func UserStatHistoryGetMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		period := helper.GetQueryPeriod(ctx)
		switch period {
		case "3months", "6months", "season", "year":
		case "":
			period = "3months"
		default:
			apierror.ErrBadRequest.JSON(ctx)
			return
		}
		helper.SetPeriod(ctx, period)

		season, err := helper.ParseQuerySeason(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		helper.SetSeason(ctx, season)

		// period=year のときの暦年(YYYY)。未指定なら今年。ほかの period では見ない
		year, err := helper.ParseQueryYear(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		helper.SetYear(ctx, year)

		helper.SetDeckId(ctx, helper.GetQueryDeckId(ctx))

		// レギュレーション区分(スタンダード/エクストラ/殿堂)での絞り込み
		helper.SetRegulationId(ctx, helper.ParseQueryRegulationId(ctx))

		// 不戦勝/不戦敗を集計から外すかどうか
		excludeDefaultMatches, err := helper.ParseQueryExcludeDefaultMatches(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		helper.SetExcludeDefaultMatches(ctx, excludeDefaultMatches)
	}
}

func UserStatHighlightsGetMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		// 暦年(YYYY)。未指定なら今年
		year, err := helper.ParseQueryYear(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		helper.SetYear(ctx, year)

		// 不戦勝/不戦敗を数えないかどうか
		excludeDefaultMatches, err := helper.ParseQueryExcludeDefaultMatches(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		helper.SetExcludeDefaultMatches(ctx, excludeDefaultMatches)
	}
}

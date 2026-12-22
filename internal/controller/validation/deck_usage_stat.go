package validation

import (
	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/controller/apierror"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
)

func DeckUsageStatGetMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		allTime, err := helper.ParseQueryAllTime(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		helper.SetAllTime(ctx, allTime)

		yearMonth, err := helper.ParseQueryYearMonth(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		helper.SetYearMonth(ctx, yearMonth)

		// 暦年(1月1日〜12月31日)での絞り込み。年のバトルレポートが使う
		year, err := helper.ParseQueryYear(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		helper.SetYear(ctx, year)

		// 週(月曜始まり)での絞り込み。週内の任意日 YYYY-MM-DD を受け、月曜への正規化は usecase 側が行う
		week, err := helper.ParseQueryWeek(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		helper.SetWeek(ctx, week)

		environmentId := helper.GetQueryEnvironmentId(ctx)
		helper.SetEnvironmentId(ctx, environmentId)

		season, err := helper.ParseQuerySeason(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		helper.SetSeason(ctx, season)

		// 期間の絞り込みに使うスタンダードレギュレーション(マーク期間)
		standardRegulationId := helper.GetQueryStandardRegulationId(ctx)
		helper.SetStandardRegulationId(ctx, standardRegulationId)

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

// DeckCodeUsageStatGetMiddleware はバージョン別成績の取得条件を検証する。
// deck_id は必須。無いとユーザーの全デッキの対戦がバージョン別に混ざって返ってしまい、
// 画面側で使い道がないため 400 にする。
func DeckCodeUsageStatGetMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		deckId := helper.GetQueryDeckId(ctx)
		if deckId == "" || exceedsLength(deckId, MaxEntityIdLength) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}
		helper.SetDeckId(ctx, deckId)

		excludeDefaultMatches, err := helper.ParseQueryExcludeDefaultMatches(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		helper.SetExcludeDefaultMatches(ctx, excludeDefaultMatches)
	}
}

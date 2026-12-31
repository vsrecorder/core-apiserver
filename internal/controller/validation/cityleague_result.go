package validation

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/controller/apierror"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
)

// cityleagueResultsRangeMaxDays はシティリーグ結果(入賞者つき)を1度に引ける期間の最大日数。
//
// 期間は呼び出し側が指定し、ログインなしで呼べる。cityleague_results は入賞者1人につき1行で
// 12万行を超えており、上限が無いと全期間を1回指定されるだけで、その全行にプレイヤー名を結合して
// 返すことになる(応答は約15MB)。作業機で測ると、その1回でプロセスのメモリが 36MB から 117MB に
// 増え、4本重ねると 455MB になった(2026-11-26)。本番のコンテナの上限
// (docker-compose.yml の mem_limit。当時は 128MB、今は 256MB)を、数回で超えられる。
//
// 正規の利用で最も長いのは、webapp の結果一覧が1回に遡る14日ぶん(CITYLEAGUE_SEARCH_DAYS)。
// 過去2週間の本番のログでも最長は4日だった。約2倍の余裕を取る。31日ぶんでも応答は 0.6MB ほど。
//
// 入賞者を含まない /events は全期間でも 0.7MB で、sitemap とハブが全期間で使うので絞らない。
const cityleagueResultsRangeMaxDays = 31

func CityleagueResultGetEventsMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		leagueType, err := helper.ParseQueryLeagueType(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		fromDate, err := helper.ParseQueryFromDate(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		toDate, err := helper.ParseQueryToDate(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		// from_date と to_date は両方指定するか、両方省略する（両方省略時は全期間が対象）
		if (fromDate.Equal(time.Time{})) != (toDate.Equal(time.Time{})) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		// fromDate > toDate の場合
		if !fromDate.Before(toDate) && !fromDate.Equal(toDate) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		helper.SetLeagueType(ctx, leagueType)
		helper.SetFromDate(ctx, fromDate)
		helper.SetToDate(ctx, toDate)
	}
}

// cityleagueResultWinnersRangeMaxDays は、優勝者(1イベント1行)を1度に引ける期間の最大日数。
//
// webapp が月・シーズン・環境ごとのまとめに使う。シーズンは長くて2か月ほど(2023〜2027 シーズンで
// 最長 64 日)、環境も数か月。1年ぶんでも 3,000 行・0.4MB ほどで、入賞者つきの結果(31日まで)より
// ずっと軽いが、行は毎シーズン増え続けるので全期間は引かせない。
const cityleagueResultWinnersRangeMaxDays = 366

// cityleagueResultWinnersMaxEventIds は、優勝者をイベントIDで引くとき(official_event_ids)に1度に並べられる件数の上限。
//
// webapp が大会ページの関連リンク・最新の大会の各行に優勝者を添えるのに使う(多くて 20 件ほど)。
// 1件は索引(idx_cityleague_results_official_event_id)で引く1位の1行だけなので軽いが、URL の長さと
// IN の並びが際限なく伸びないよう上限を置く。
const cityleagueResultWinnersMaxEventIds = 100

func CityleagueResultGetWinnersMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		// イベントIDで引く(official_event_ids)。期間・リーグとは同時に指定させない
		// (どちらで絞ったのかが曖昧になるため)。
		officialEventIds, err := helper.ParseQueryOfficialEventIds(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		if officialEventIds != nil {
			if helper.GetQueryFromDate(ctx) != "" || helper.GetQueryToDate(ctx) != "" || helper.GetQueryLeagueType(ctx) != "" {
				apierror.ErrBadRequest.JSON(ctx)
				return
			}

			if len(officialEventIds) > cityleagueResultWinnersMaxEventIds {
				apierror.ErrBadRequest.JSON(ctx)
				return
			}

			helper.SetOfficialEventIds(ctx, officialEventIds)
			return
		}

		leagueType, err := helper.ParseQueryLeagueType(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		fromDate, err := helper.ParseQueryFromDate(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		toDate, err := helper.ParseQueryToDate(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		// 期間は必ず指定する(/events と違い、全期間は引かせない)
		if fromDate.IsZero() || toDate.IsZero() {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		// fromDate > toDate の場合
		if fromDate.After(toDate) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if toDate.Sub(fromDate) > cityleagueResultWinnersRangeMaxDays*24*time.Hour {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		helper.SetLeagueType(ctx, leagueType)
		helper.SetFromDate(ctx, fromDate)
		helper.SetToDate(ctx, toDate)
	}
}

// CityleagueResultGetShopEventsMiddleware は、店舗ごとの結果の一覧(/shops/:shop_id)のパスを確かめる。
func CityleagueResultGetShopEventsMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		shopId, err := helper.ParseParamShopId(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		helper.SetShopId(ctx, shopId)
	}
}

func CityleagueResultGetByDateMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		leagueType, err := helper.ParseQueryLeagueType(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		date, err := helper.ParseQueryDate(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		helper.SetLeagueType(ctx, leagueType)
		helper.SetDate(ctx, date)
	}
}

func CityleagueResultGetByTermMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		leagueType, err := helper.ParseQueryLeagueType(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		fromDate, err := helper.ParseQueryFromDate(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		toDate, err := helper.ParseQueryToDate(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		if (fromDate.Equal(time.Time{})) != (toDate.Equal(time.Time{})) {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		// fromDate > toDate の場合
		if !fromDate.Before(toDate) && !fromDate.Equal(toDate) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if toDate.Sub(fromDate) > cityleagueResultsRangeMaxDays*24*time.Hour {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		helper.SetLeagueType(ctx, leagueType)
		helper.SetFromDate(ctx, fromDate)
		helper.SetToDate(ctx, toDate)
	}
}

func CityleagueResultGetByOfficialEventIdMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		officialEventId, err := helper.ParseQueryOfficialEventId(ctx)

		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		helper.SetOfficialEventId(ctx, officialEventId)
	}
}

package validation

import (
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/controller/apierror"
	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/ratelimit"
)

// 発行の連打を抑えるレート制限。普通は預け先ごとに1回しか呼ばれない。
// 使える本数の上限(usecase.MaxApiTokensPerUser)は別にあるが、発行と失効を繰り返して
// 行を増やし続けることはできるので、回数でも絞る。
var apiTokenCreateLimiterByUID = ratelimit.New(10, time.Hour)

// isValidApiTokenName はトークンの名前として受け付けるかを返す(前後の空白は呼び出し側で除く)。
// 画面に出すだけの文字列だが、改行などの制御文字は一覧の表示を崩すので弾く。
func isValidApiTokenName(name string) bool {
	if name == "" || exceedsLength(name, entity.ApiTokenNameMaxLength) {
		return false
	}

	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}

	return true
}

func ApiTokenCreateMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		req := dto.ApiTokenCreateRequest{}
		if err := ctx.ShouldBindJSON(&req); err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		req.Name = strings.TrimSpace(req.Name)
		if !isValidApiTokenName(req.Name) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		// 省略時は既定の日数にする。選べない日数を黙って丸めることはしない
		// (利用者が選んだつもりの期限と、実際の期限が食い違うため)。
		if req.ExpiresInDays == 0 {
			req.ExpiresInDays = entity.ApiTokenDefaultLifetimeDays
		}
		if !entity.IsValidApiTokenLifetimeDays(req.ExpiresInDays) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !apiTokenCreateLimiterByUID.Allow(helper.GetUID(ctx)) {
			apierror.ErrTooManyRequests.JSON(ctx)
			return
		}

		helper.SetApiTokenCreateRequest(ctx, req)
	}
}

// ApiTokenDeleteMiddleware は失効させるトークンの ID(パスの :id)の形だけを見る。
// 存在・所有者はここでは確かめない(リポジトリが user_id を条件に含めて失効させる)。
func ApiTokenDeleteMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		id := helper.GetId(ctx)
		if id == "" || exceedsLength(id, MaxEntityIdLength) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}
	}
}

package validation

import (
	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/controller/apierror"
	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

func DeckCodeCreateMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		req := dto.DeckCodeCreateRequest{}
		if err := ctx.ShouldBindJSON(&req); err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		if req.Code == "" || exceedsLength(req.Code, MaxDeckCodeLength) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		// デッキコードは公式サイトのURLとストレージのキーにそのまま使うため、文字種を限定する。
		if !entity.IsValidDeckCodeFormat(req.Code) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if exceedsLength(req.Memo, MaxMemoLength) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		// デッキコードが公式サイトに実在するかは確かめない(形式だけ上で検証する)。
		// 確かめると作成のたびに www.pokemon-card.com へ問い合わせることになり、利用者が
		// 増えたときの外部APIへの負荷が読めないため。webapp が入力時に確認している。
		// サーバ側の確認処理(checkDeckCode)は使われないまま残っていたので 2026-11-29 に消した。
		// 戻すときはコミット 6f39225 の validation/util.go を参照する。

		if !validateTagIds(req.TagIds) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !validatePokemonSprites(req.PokemonSprites) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		helper.SetDeckCodeCreateRequest(ctx, req)
	}
}

func DeckCodeUpdateMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		req := dto.DeckCodeUpdateRequest{}
		if err := ctx.ShouldBindJSON(&req); err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		if exceedsLength(req.Memo, MaxMemoLength) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !validateTagIds(req.TagIds) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !validatePokemonSprites(req.PokemonSprites) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		helper.SetDeckCodeUpdateRequest(ctx, req)
	}
}

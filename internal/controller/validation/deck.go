package validation

import (
	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/controller/apierror"
	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

func DeckGetMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		limit, err := helper.ParseQueryLimit(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		offset, err := helper.ParseQueryOffset(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		cursor, err := helper.ParseQuerySingleCursor(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		archived, err := helper.ParseQueryArchive(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		helper.SetLimit(ctx, limit)
		helper.SetOffset(ctx, offset)
		helper.SetCursor(ctx, cursor)
		helper.SetArchived(ctx, archived)
	}
}

func DeckCreateMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		// private_flg を省いた要求は非公開として扱う。bool の既定値(false)のままだと公開になり、
		// 他人から GET /decks/:id とデッキコード(メモを含む)を読まれる。JSON に無いキーは
		// ShouldBindJSON が上書きしないので、先に入れた true が残る。webapp は常に true を送る。
		req := dto.DeckCreateRequest{PrivateFlg: true}
		if err := ctx.ShouldBindJSON(&req); err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		if req.Name == "" || exceedsLength(req.Name, MaxDeckNameLength) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		// 長さ・文字種の確認は外部APIへの問い合わせ前に行う。
		if exceedsLength(req.DeckCode, MaxDeckCodeLength) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if req.DeckCode != "" {
			// デッキコードは公式サイトのURLとストレージのキーにそのまま使うため、文字種を限定する。
			if !entity.IsValidDeckCodeFormat(req.DeckCode) {
				apierror.ErrBadRequest.JSON(ctx)
				return
			}

			// デッキコードが公式サイトに実在するかは確かめない(形式だけ上で検証する)。
			// 確かめると作成のたびに www.pokemon-card.com へ問い合わせることになり、利用者が
			// 増えたときの外部APIへの負荷が読めないため。webapp が入力時に確認している。
			// サーバ側の確認処理(checkDeckCode)は使われないまま残っていたので 2026-11-29 に消した。
			// 戻すときはコミット 6f39225 の validation/util.go を参照する。
		}

		if !validatePokemonSprites(req.PokemonSprites) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !validateTagIds(req.TagIds) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		helper.SetDeckCreateRequest(ctx, req)
	}
}

func DeckUpdateMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		// private_flg を省いた要求は非公開として扱う。bool の既定値(false)のままだと公開になり、
		// 他人から GET /decks/:id とデッキコード(メモを含む)を読まれる。JSON に無いキーは
		// ShouldBindJSON が上書きしないので、先に入れた true が残る。webapp は常に true を送る。
		req := dto.DeckUpdateRequest{PrivateFlg: true}
		if err := ctx.ShouldBindJSON(&req); err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		if req.Name == "" || exceedsLength(req.Name, MaxDeckNameLength) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !validatePokemonSprites(req.PokemonSprites) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !validateTagIds(req.TagIds) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		helper.SetDeckUpdateRequest(ctx, req)
	}
}

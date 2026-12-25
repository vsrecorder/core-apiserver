package validation

import (
	"errors"
	"time"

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

		archived, err := helper.ParseQueryArchive(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		filter, err := parseDeckListFilter(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		// 並び(sort)。知らない値を既定の並びに丸めない(並べ替えたつもりで登録順を見ることになるため)。
		// カーソルの形は並びで変わる。登録の新しい順は登録日時だけ、並びを指定したときは並べ替えの値も持つ
		sort := helper.GetQuerySort(ctx)
		if !entity.IsValidDeckListSort(sort) {
			apierror.ErrBadRequest.JSON(ctx, errors.New("invalid sort"))
			return
		}
		filter.Sort = sort

		var cursor time.Time
		if sort == "" {
			if cursor, err = helper.ParseQuerySingleCursor(ctx); err != nil {
				apierror.ErrBadRequest.JSON(ctx, err)
				return
			}
		} else {
			if filter.SortCursor, err = helper.ParseQueryDeckSortCursor(ctx, sort); err != nil {
				apierror.ErrBadRequest.JSON(ctx, err)
				return
			}
		}

		helper.SetLimit(ctx, limit)
		helper.SetOffset(ctx, offset)
		helper.SetCursor(ctx, cursor)
		helper.SetArchived(ctx, archived)
		helper.SetDeckListFilter(ctx, filter)
	}
}

/*
 * parseDeckListFilter は GET /decks の絞り込みを読む。
 *
 * 並び(sort)とカーソルは絞り込みではないので、ここでは読まない(DeckGetMiddleware が読む)。
 *
 *   - keyword: 空白区切りの語(すべてを含むデッキ)。長すぎる・語が多すぎるなら 400
 *   - tag_id: デッキに付いているタグ。カンマ区切りで最大 10 個(ACE SPEC どうしは「いずれか」、ほかは「すべて」)
 *   - usage_status: 記録で使ったかどうか(used / unused)。ほかの値なら 400
 *   - from_date / to_date / environment_id / season / standard_regulation_id: 使った期間。
 *     その期間の記録で使ったデッキ(usage_status=unused なら、その期間に使っていないデッキ)。
 *     読み方と 400 にする値は記録の一覧(GET /records)の期間と同じ
 *
 * 知らない値を「絞り込まない」に丸めない。丸めると、利用者は絞り込んだつもりで全件を見ることになるため。
 */
func parseDeckListFilter(ctx *gin.Context) (*entity.DeckListFilter, error) {
	filter := &entity.DeckListFilter{}

	var err error
	if filter.Keywords, err = parseListKeywords(ctx); err != nil {
		return nil, err
	}

	if filter.TagIds, err = parseListTagIds(ctx); err != nil {
		return nil, err
	}

	switch value := helper.GetQueryUsageStatus(ctx); value {
	case "":
	case entity.DeckListUsageStatusUsed, entity.DeckListUsageStatusUnused:
		filter.UsageStatus = value
	default:
		return nil, errors.New("invalid usage_status")
	}

	period := &entity.RecordListFilter{}
	if err := parseListPeriod(ctx, period); err != nil {
		return nil, err
	}
	if period.HasPeriod() {
		filter.UsedPeriod = period
	}

	return filter, nil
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

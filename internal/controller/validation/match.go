package validation

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/controller/apierror"
	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// isValidMatchRequest はMatchの作成/更新リクエストの整合性を検証する。
//
// 作成と更新で満たすべき整合性は同一のため、両Middlewareからこの関数を呼ぶ。
// (以前は同じ検証を各Middlewareに二重実装しており、更新側にだけ
//
//	GroupMatchVictoryFlgの検証が無い、といった乖離が生まれていた)
func isValidMatchRequest(req dto.MatchRequest) bool {
	// RecordIdが空
	if req.RecordId == "" {
		return false
	}

	// 自由入力欄が上限を超えている。memoはDB上TEXTで上限が無いため歯止めをかける
	if exceedsLength(req.Memo, MaxMemoLength) {
		return false
	}

	if exceedsLength(req.OpponentsDeckInfo, MaxOpponentsDeckInfoLength) {
		return false
	}

	// 参照先IDが列幅を超えていると保存時にDBエラー(500)になるため、入口で弾く
	if !isValidOptionalId(req.RecordId, MaxEntityIdLength) ||
		!isValidOptionalId(req.DeckId, MaxEntityIdLength) ||
		!isValidOptionalId(req.DeckCodeId, MaxEntityIdLength) ||
		!isValidOptionalId(req.OpponentsUserId, MaxUserIdLength) {
		return false
	}

	if !validatePokemonSprites(req.PokemonSprites) {
		return false
	}

	if !validateTagIds(req.TagIds) {
		return false
	}

	gameWinningFlgs := make([]bool, 0, len(req.Games))
	for _, g := range req.Games {
		if g == nil {
			return false
		}

		if exceedsLength(g.Memo, MaxMemoLength) {
			return false
		}

		gameWinningFlgs = append(gameWinningFlgs, g.WinningFlg)
	}

	// フラグ同士・ゲーム数・勝敗整合の検証は domain 層の単一関数に集約している
	// (usecase 層でも同じ関数を使い、検証の二重実装による乖離を防ぐ)
	return entity.IsValidMatchResult(entity.MatchResultInput{
		BO3Flg:               req.BO3Flg,
		GroupMatchFlg:        req.GroupMatchFlg,
		DefaultVictoryFlg:    req.DefaultVictoryFlg,
		DefaultDefeatFlg:     req.DefaultDefeatFlg,
		VictoryFlg:           req.VictoryFlg,
		DrawFlg:              req.DrawFlg,
		GroupMatchVictoryFlg: req.GroupMatchVictoryFlg,
		GameWinningFlgs:      gameWinningFlgs,
	})
}

func MatchCreateMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		req := dto.MatchCreateRequest{}
		if err := ctx.ShouldBindJSON(&req); err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		if !isValidMatchRequest(req.MatchRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		helper.SetMatchCreateRequest(ctx, req)
	}
}

func MatchUpdateMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		req := dto.MatchUpdateRequest{}
		if err := ctx.ShouldBindJSON(&req); err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		if !isValidMatchRequest(req.MatchRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		helper.SetMatchUpdateRequest(ctx, req)
	}
}

func MatchReorderMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		req := dto.MatchReorderRequest{}
		if err := ctx.ShouldBindJSON(&req); err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		// matchesが空
		if len(req.Matches) == 0 {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		// idが空の要素が含まれている
		for _, m := range req.Matches {
			if m.Id == "" {
				apierror.ErrBadRequest.JSON(ctx)
				return
			}
		}

		helper.SetMatchReorderRequest(ctx, req)
	}
}

// MatchGetSummariesMiddleware は GET /matches/summary の record_ids を検証する。
//
// 未指定・空はエラーにせず空の集計対象として通す(記録一覧の初期表示など、
// 対象が0件のまま呼ばれる経路があるため)。上限超過だけを400で弾く。
func MatchGetSummariesMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		recordIds, err := helper.ParseQueryRecordIds(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		helper.SetRecordIds(ctx, recordIds)
	}
}

// ulidLength は ULID の文字数(クエリで受け取る ID の検証に使う)。
const ulidLength = 26

const (
	// matchNextTriesDefaultLimit / matchNextTriesMaxLimit は GET /matches/next_tries の件数の既定と上限。
	matchNextTriesDefaultLimit = 3
	matchNextTriesMaxLimit     = 10
)

// MatchGetNextTriesMiddleware は GET /matches/next_tries の deck_id・exclude_record_id・limit を検証する。
// ID は渡すなら ULID の長さ(26文字)、limit は 1〜10(未指定は 3)。
func MatchGetNextTriesMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		deckId := strings.TrimSpace(ctx.Query("deck_id"))
		if deckId != "" && len(deckId) != ulidLength {
			apierror.ErrBadRequest.JSON(ctx, errors.New("deck_id が正しくありません"))
			return
		}

		excludeRecordId := strings.TrimSpace(ctx.Query("exclude_record_id"))
		if excludeRecordId != "" && len(excludeRecordId) != ulidLength {
			apierror.ErrBadRequest.JSON(ctx, errors.New("exclude_record_id が正しくありません"))
			return
		}

		limit := matchNextTriesDefaultLimit
		if raw := strings.TrimSpace(ctx.Query("limit")); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > matchNextTriesMaxLimit {
				apierror.ErrBadRequest.JSON(ctx, fmt.Errorf("limit は 1〜%d で指定してください", matchNextTriesMaxLimit))
				return
			}
			limit = n
		}

		helper.SetMatchGetNextTriesQuery(ctx, dto.MatchGetNextTriesQuery{
			DeckId:          deckId,
			ExcludeRecordId: excludeRecordId,
			Limit:           limit,
		})
	}
}

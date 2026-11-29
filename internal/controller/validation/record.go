package validation

import (
	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/controller/apierror"
	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

func RecordGetMiddleware() gin.HandlerFunc {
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

		cursorEventDate, cursorCreatedAt, err := helper.ParseQueryCursor(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		eventType, err := helper.ParseQueryEventType(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		helper.SetLimit(ctx, limit)
		helper.SetOffset(ctx, offset)
		helper.SetCursorEventDate(ctx, cursorEventDate)
		helper.SetCursorCreatedAt(ctx, cursorCreatedAt)
		helper.SetEventType(ctx, eventType)

		helper.SetDeckId(ctx, helper.GetQueryDeckId(ctx))
	}
}

func RecordCreateMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		// private_flg を省いた要求は非公開として扱う。bool の既定値(false)のままだと公開になり、
		// 他人から GET /records/:id でメモ・TCG マイスターの URL ごと読まれる。JSON に無いキーは
		// ShouldBindJSON が上書きしないので、先に入れた true が残る。webapp は常に値を送る。
		req := dto.RecordCreateRequest{RecordRequest: dto.RecordRequest{PrivateFlg: true}}
		if err := ctx.ShouldBindJSON(&req); err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		if !isValidRecordEventSource(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidRecordTonamelEventId(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !entity.IsValidRecordEventDate(req.RecordRequest.EventDate) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidRecordLength(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidTCGMeisterURL(req.RecordRequest.TCGMeisterURL) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidRecordRegulation(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !validateTagIds(req.TagIds) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		helper.SetRecordCreateRequest(ctx, req)
	}
}

func RecordUpdateMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		// private_flg を省いた要求は非公開として扱う。bool の既定値(false)のままだと公開になり、
		// 他人から GET /records/:id でメモ・TCG マイスターの URL ごと読まれる。JSON に無いキーは
		// ShouldBindJSON が上書きしないので、先に入れた true が残る。webapp は常に値を送る。
		req := dto.RecordUpdateRequest{RecordRequest: dto.RecordRequest{PrivateFlg: true}}
		if err := ctx.ShouldBindJSON(&req); err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		if !isValidRecordEventSource(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidRecordTonamelEventId(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !entity.IsValidRecordEventDate(req.RecordRequest.EventDate) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidRecordLength(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidTCGMeisterURL(req.RecordRequest.TCGMeisterURL) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidRecordRegulation(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !validateTagIds(req.TagIds) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		helper.SetRecordUpdateRequest(ctx, req)
	}
}

// isValidRecordTonamelEventId は Tonamel 記録の大会IDが形式どおりかを確認する。
// 未指定(他のイベント種別)は対象外。形式の根拠は entity.IsValidTonamelEventId を参照。
func isValidRecordTonamelEventId(req dto.RecordRequest) bool {
	if req.TonamelEventId == "" {
		return true
	}

	return entity.IsValidTonamelEventId(req.TonamelEventId)
}

/*
記録の紐づくイベントは以下の4種類のうち、ちょうど1つだけ指定されている必要がある。
2つ以上指定されている場合も、1つも指定されていない場合も bad request とする。
  - 公式イベント   : OfficialEventId
  - Tonamel       : TonamelEventId
  - フレンド対戦   : FriendId
  - 自由形式       : UnofficialEventId
*/
func isValidRecordEventSource(req dto.RecordRequest) bool {
	// 整合ルールは domain 層の単一関数に集約している
	// (usecase 層でも同じ関数を使い、検証の二重実装による乖離を防ぐ)
	return entity.IsValidRecordEventSource(entity.RecordEventSource{
		OfficialEventId:   req.OfficialEventId,
		TonamelEventId:    req.TonamelEventId,
		FriendId:          req.FriendId,
		UnofficialEventId: req.UnofficialEventId,
	})
}

// isValidRecordRegulation はレギュレーションが regulations に存在するIDかを確認する。
// 未指定(0)は許容し、usecase 層で既定のスタンダードへ寄せる
// (regulation_id を送らない旧クライアントからの記録作成を弾かないため)。
func isValidRecordRegulation(req dto.RecordRequest) bool {
	return entity.IsValidRegulationId(entity.NormalizeRegulationId(req.RegulationId))
}

// isValidRecordLength は自由入力欄と参照先IDが上限内に収まっているかを確認する。
// memo と tcg_meister_url はDB上TEXTで上限が無いため、ここで歯止めをかける。
// 参照先ID(friend_id / unofficial_event_id / deck_id / deck_code_id)は列幅(VARCHAR)を
// 超えると保存時にDBエラー(500)になるため、入口で 400 にする。
func isValidRecordLength(req dto.RecordRequest) bool {
	if exceedsLength(req.Memo, MaxMemoLength) {
		return false
	}

	if exceedsLength(req.TCGMeisterURL, MaxURLLength) {
		return false
	}

	if !isValidOptionalId(req.FriendId, MaxUserIdLength) ||
		!isValidOptionalId(req.UnofficialEventId, MaxEntityIdLength) ||
		!isValidOptionalId(req.DeckId, MaxEntityIdLength) ||
		!isValidOptionalId(req.DeckCodeId, MaxEntityIdLength) {
		return false
	}

	return true
}

package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/controller/apierror"
	"github.com/vsrecorder/core-apiserver/internal/controller/auth/authentication"
	"github.com/vsrecorder/core-apiserver/internal/controller/auth/authorization"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
	"github.com/vsrecorder/core-apiserver/internal/controller/presenter"
	"github.com/vsrecorder/core-apiserver/internal/controller/validation"
	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

const (
	RecordsPath = "/records"
)

type Record struct {
	router     *gin.Engine
	repository repository.RecordInterface
	usecase    usecase.RecordInterface
}

func NewRecord(
	router *gin.Engine,
	repository repository.RecordInterface,
	usecase usecase.RecordInterface,
) *Record {
	return &Record{router, repository, usecase}
}

func (c *Record) RegisterRoute(relativePath string) {
	r := c.router.Group(relativePath + RecordsPath)
	//
	// 一覧は本人の記録だけを返す。ログインしていなければ 401。
	//
	// 以前は未ログインの要求に、全ユーザーの公開設定(private_flg = false)の記録を、メモ・
	// TCG マイスターの URL・フレンド ID・ユーザー ID ごと返していた。webapp にはこの一覧を
	// 使う画面が無く(BFF の /api/records もログイン必須)、nginx が /api/v1beta をそのまま
	// 公開しているため、製品のどこからも使われない口から誰でも一覧できた
	// (2026-10-31 のセキュリティ精査の M-4)。
	// 他人の記録を見せる機能(みんなの公開記録など)を作るときは、ここを開け直すのではなく、
	// 返す項目を明示的に絞った専用の API を別に用意すること。
	//
	r.GET(
		"",
		authentication.RequiredAuthenticationMiddleware(),
		validation.RecordGetMiddleware(),
		c.GetByUserId,
	)
	r.GET(
		"/:id",
		authentication.OptionalAuthenticationMiddleware(),
		authorization.RecordGetByIdAuthorizationMiddleware(c.repository),
		c.GetById,
	)
	r.POST(
		"",
		authentication.RequiredAuthenticationMiddleware(),
		validation.RecordCreateMiddleware(),
		c.Create,
	)
	r.PUT(
		"/:id",
		authentication.RequiredAuthenticationMiddleware(),
		authorization.RecordUpdateAuthorizationMiddleware(c.repository),
		validation.RecordUpdateMiddleware(),
		c.Update,
	)
	r.DELETE(
		"/:id",
		authentication.RequiredAuthenticationMiddleware(),
		authorization.RecordDeleteAuthorizationMiddleware(c.repository),
		c.Delete,
	)
}

// GetByUserId は本人の記録の一覧を返す。絞り込み(種類・使用デッキ・期間・キーワード・タグ・
// 公式イベントの種別)は RecordGetMiddleware が検査して載せたものを、そのまま渡す。
// cursor があればその続き、無ければ先頭から offset 件を飛ばした位置から返す。
func (c *Record) GetByUserId(ctx *gin.Context) {
	uid := helper.GetUID(ctx)
	if uid == "" {
		return
	}

	limit := helper.GetLimit(ctx)
	offset := helper.GetOffset(ctx)
	cursorEventDate := helper.GetCursorEventDate(ctx)
	cursorCreatedAt := helper.GetCursorCreatedAt(ctx)
	filter := helper.GetRecordListFilter(ctx)

	records, err := c.usecase.FindByUserIdWithFilter(ctx.Request.Context(), uid, filter, limit, offset, cursorEventDate, cursorCreatedAt)
	if err != nil {
		// 知らない対戦環境・シーズン・レギュレーションで絞ろうとした(入力の誤り)
		if errors.Is(err, apperror.ErrEnvironmentNotFound) || errors.Is(err, apperror.ErrSeasonNotFound) ||
			errors.Is(err, apperror.ErrStandardRegulationNotFound) {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	// 絞り込みに当たる記録の件数は、先頭のページでだけ数える(続きのページでは変わらないので数え直さない)。
	// 数えられなくても一覧は返す(件数は画面の補助の表示で、一覧そのものではない。失敗はユースケースが記録する)
	var totalCount *int
	if isFirstPage := cursorCreatedAt.IsZero() && offset == 0; isFirstPage {
		if count, err := c.usecase.CountByUserIdWithFilter(ctx.Request.Context(), uid, filter); err == nil {
			totalCount = &count
		}
	}

	res := presenter.NewRecordGetByUserIdResponse(limit, offset, cursorEventDate, cursorCreatedAt, totalCount, records)

	ctx.JSON(http.StatusOK, res)
}

func (c *Record) GetById(ctx *gin.Context) {
	id := helper.GetId(ctx)

	record, err := c.usecase.FindById(ctx.Request.Context(), id)
	if err != nil {
		if errors.Is(err, apperror.ErrRecordNotFound) {
			apierror.ErrNotFound.JSON(ctx, err)
			return
		}

		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	res := presenter.NewRecordGetByIdResponse(record)

	ctx.JSON(http.StatusOK, res)
}

func (c *Record) Create(ctx *gin.Context) {
	req := helper.GetRecordCreateRequest(ctx)
	uid := helper.GetUID(ctx)

	param := usecase.NewRecordParam(
		req.OfficialEventId,
		req.TonamelEventId,
		req.FriendId,
		req.UnofficialEventId,
		uid,
		req.DeckId,
		req.DeckCodeId,
		req.EventDate,
		req.PrivateFlg,
		req.IgnoreStatsFlg,
		req.RegulationId,
		req.TCGMeisterURL,
		req.Memo,
	)
	// TagIds は NewRecordParam の引数に含めていないため、ここで直接設定する。
	param.TagIds = req.TagIds

	record, err := c.usecase.Create(ctx.Request.Context(), param)
	if err != nil {
		// 記録の整合性エラーは 400。middleware を通れば通常は発生しないが、
		// usecase 層でも検証しているため防御的に 400 を返す。
		if errors.Is(err, apperror.ErrInvalidRecord) {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		// deck_id / deck_code_id が存在しない、または他人のもの(usecase は区別しない)。
		if errors.Is(err, apperror.ErrRecordNotFound) {
			apierror.ErrNotFound.JSON(ctx, err)
			return
		}
		// official_event_id の指す公式イベントが無い(FK制約で断られた)。
		if errors.Is(err, apperror.ErrInvalidReference) {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	res := presenter.NewRecordCreateResponse(record)

	ctx.JSON(http.StatusCreated, res)
}

func (c *Record) Update(ctx *gin.Context) {
	req := helper.GetRecordUpdateRequest(ctx)
	id := helper.GetId(ctx)
	uid := helper.GetUID(ctx)

	param := usecase.NewRecordParam(
		req.OfficialEventId,
		req.TonamelEventId,
		req.FriendId,
		req.UnofficialEventId,
		uid,
		req.DeckId,
		req.DeckCodeId,
		req.EventDate,
		req.PrivateFlg,
		req.IgnoreStatsFlg,
		req.RegulationId,
		req.TCGMeisterURL,
		req.Memo,
	)
	// TagIds は NewRecordParam の引数に含めていないため、ここで直接設定する。
	param.TagIds = req.TagIds

	record, err := c.usecase.Update(ctx.Request.Context(), id, param)
	if err != nil {
		// 記録の整合性エラーは 400。
		if errors.Is(err, apperror.ErrInvalidRecord) {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		// deck_id / deck_code_id が存在しない、または他人のもの(usecase は区別しない)。
		if errors.Is(err, apperror.ErrRecordNotFound) {
			apierror.ErrNotFound.JSON(ctx, err)
			return
		}
		// official_event_id の指す公式イベントが無い(FK制約で断られた)。
		if errors.Is(err, apperror.ErrInvalidReference) {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	res := presenter.NewRecordUpdateResponse(record)

	ctx.JSON(http.StatusOK, res)
}

func (c *Record) Delete(ctx *gin.Context) {
	id := helper.GetId(ctx)

	if err := c.usecase.Delete(ctx.Request.Context(), id); err != nil {
		if err == apperror.ErrRecordNotFound {
			apierror.ErrBadRequestNotFound.JSON(ctx, err)
			return
		}

		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	ctx.JSON(http.StatusNoContent, gin.H{})
}

package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/controller/apierror"
	"github.com/vsrecorder/core-apiserver/internal/controller/auth/authentication"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
	"github.com/vsrecorder/core-apiserver/internal/controller/presenter"
	"github.com/vsrecorder/core-apiserver/internal/controller/validation"
	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

const (
	ApiTokensPath = "/api_tokens"
)

// ApiToken は個人用アクセストークンの発行・一覧・失効(adr/personal-access-token-and-mcp.md)。
//
// ここのルートは webapp の設定画面から呼ぶ管理用で、認証は既存の JWT。
// 個人用アクセストークン自身ではここを呼べない(トークンを持つ外部のサービスが、
// 自分で新しいトークンを発行して期限を延ばし続けることを防ぐため)。
type ApiToken struct {
	router  *gin.Engine
	usecase usecase.ApiTokenInterface
	access  McpAccess
}

func NewApiToken(
	router *gin.Engine,
	usecase usecase.ApiTokenInterface,
	access McpAccess,
) *ApiToken {
	return &ApiToken{router, usecase, access}
}

// enabledMiddleware は運用者が環境変数で発行を止められるようにするためのキルスイッチ。
//
// 掛けるのは発行だけ。一覧と失効は無効のときも通す(機能を止めている間も、利用者が
// 自分のトークンを確かめて失効させられるようにするため)。
// 認証の前に置き、止めているときは JWT の検証もしない。
func (c *ApiToken) enabledMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if !c.access.Enabled() {
			apierror.ErrApiTokenDisabled.JSON(ctx)
			return
		}
	}
}

// allowedUserMiddleware は、許す利用者を絞っているとき(McpAccess)に、それ以外の利用者の発行を断る。
// uid を見るので認証のあとに置く。断るときは止めているときと同じ 503 にする。
func (c *ApiToken) allowedUserMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if !c.access.Allows(helper.GetUID(ctx)) {
			apierror.ErrApiTokenDisabled.JSON(ctx)
			return
		}
	}
}

// RegisterRoute は個人用アクセストークンのルートを /users 配下に登録する。
//
// uid はパスパラメータではなく認証済みトークンから取る(my_gyms / push_subscriptions と同じ)。
// 本人しか扱わないので、/users/:id/... の形にして他人の ID を指定できる余地を作らない。
func (c *ApiToken) RegisterRoute(relativePath string) {
	r := c.router.Group(relativePath + UsersPath + ApiTokensPath)
	r.GET(
		"",
		authentication.RequiredAuthenticationMiddleware(),
		c.Get,
	)
	r.POST(
		"",
		c.enabledMiddleware(),
		authentication.RequiredAuthenticationMiddleware(),
		c.allowedUserMiddleware(),
		validation.ApiTokenCreateMiddleware(),
		c.Create,
	)
	r.DELETE(
		"/:id",
		authentication.RequiredAuthenticationMiddleware(),
		validation.ApiTokenDeleteMiddleware(),
		c.Delete,
	)
}

func (c *ApiToken) Get(ctx *gin.Context) {
	uid := helper.GetUID(ctx)

	tokens, err := c.usecase.Find(ctx.Request.Context(), uid)
	if err != nil {
		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	// enabled は「この利用者に」発行を許すか。webapp はこれを見て欄を出すかどうかを決めるので、
	// 許す利用者を絞っている間は、許した利用者にだけ欄が出る。
	res := presenter.NewApiTokenGetResponse(tokens, timeNow(), c.access.Allows(uid))

	ctx.JSON(http.StatusOK, res)
}

func (c *ApiToken) Create(ctx *gin.Context) {
	uid := helper.GetUID(ctx)
	req := helper.GetApiTokenCreateRequest(ctx)

	token, plaintext, err := c.usecase.Create(ctx.Request.Context(), uid, req.Name, req.ExpiresInDays)
	if err != nil {
		// 上限に達している。どれを失効させるかは利用者に選ばせる
		if errors.Is(err, apperror.ErrTooManyApiTokens) {
			apierror.ErrTooManyApiTokens.JSON(ctx, err)
			return
		}

		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	res := presenter.NewApiTokenCreateResponse(token, plaintext, timeNow())

	// 平文を含む応答なので、途中の経路(webapp の fetch キャッシュを含む)に残させない。
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusCreated, res)
}

// Delete はトークンを失効させる。既に失効済み・存在しない・他人のものを指定されても 204 を返す
// (失効の結果として「使えない」状態は同じで、ID の存在も教えないため)。
func (c *ApiToken) Delete(ctx *gin.Context) {
	uid := helper.GetUID(ctx)
	id := helper.GetId(ctx)

	if err := c.usecase.Revoke(ctx.Request.Context(), uid, id); err != nil {
		apierror.ErrInternalServerError.JSON(ctx, err)
		return
	}

	ctx.Status(http.StatusNoContent)
}

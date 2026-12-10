package presenter

import (
	"time"

	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

func newApiTokenResponse(token *entity.ApiToken, now time.Time) *dto.ApiTokenResponse {
	res := &dto.ApiTokenResponse{
		ID:        token.ID,
		Name:      token.Name,
		TokenHint: token.TokenHint,
		CreatedAt: token.CreatedAt,
		ExpiresAt: token.ExpiresAt,
		Expired:   token.IsExpired(now),
	}

	if !token.LastUsedAt.IsZero() {
		lastUsedAt := token.LastUsedAt
		res.LastUsedAt = &lastUsedAt
	}

	return res
}

// NewApiTokenGetResponse は一覧の応答を作る。now は期限切れの判定に使う現在時刻、
// enabled はこの利用者に発行と MCP を許しているか(運用者のスイッチ。利用者ごとの値)。
func NewApiTokenGetResponse(
	tokens []*entity.ApiToken,
	now time.Time,
	enabled bool,
) *dto.ApiTokenGetResponse {
	ret := []*dto.ApiTokenResponse{}

	for _, token := range tokens {
		ret = append(ret, newApiTokenResponse(token, now))
	}

	return &dto.ApiTokenGetResponse{
		Enabled:   enabled,
		Limit:     usecase.MaxApiTokensPerUser,
		ApiTokens: ret,
	}
}

// NewApiTokenCreateResponse は発行の応答を作る。平文を載せるのはここだけ。
func NewApiTokenCreateResponse(
	token *entity.ApiToken,
	plaintext string,
	now time.Time,
) *dto.ApiTokenCreateResponse {
	return &dto.ApiTokenCreateResponse{
		ApiTokenResponse: *newApiTokenResponse(token, now),
		Token:            plaintext,
	}
}

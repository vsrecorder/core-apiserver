package infrastructure

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

// 個人用アクセストークンの認証で流れる照会(照合・最終利用日時の更新)が、ctx の期限で止まることを
// 実DBで確かめる(authentication の apiTokenAuthTimeout)。期限を渡し忘れても、sqlmock やモックでは
// 分からない(クエリは同じ結果を返す)。
func TestIntegrationApiTokenAuthQueriesCarryDeadline(t *testing.T) {
	db := setupIntegrationDB(t, "api_tokens")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	now := time.Now().Local().Truncate(time.Microsecond)
	hash := entity.HashApiToken("vsr_pat_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")

	require.NoError(t, db.Create(&model.ApiToken{
		ID: "token-1", CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "テスト",
		TokenHash: hash, TokenHint: "AAAA", ExpiresAt: now.Add(24 * time.Hour),
	}).Error)

	probe := &queryDeadlineProbe{}
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("api_token_deadline_probe:query", probe.observe))
	require.NoError(t, db.Callback().Update().After("gorm:update").Register("api_token_deadline_probe:update", probe.observe))

	repository := NewApiToken(db)

	t.Run("正常系_期限の付いたctxで呼ぶと照合も最終利用日時の更新も期限つきで流れる", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		probe.reset()

		token, err := repository.FindByTokenHash(ctx, hash)
		require.NoError(t, err)
		require.Equal(t, "token-1", token.ID)

		require.NoError(t, repository.TouchLastUsedAt(ctx, "token-1", now, now.Add(-time.Hour)))

		total, missing := probe.result()
		require.Equal(t, 2, total)
		require.Empty(t, missing)

		// 更新は実際に入っている
		var stored model.ApiToken
		require.NoError(t, db.First(&stored, "id = ?", "token-1").Error)
		require.NotNil(t, stored.LastUsedAt)
	})

	t.Run("異常系_期限が切れたctxでは照会せずに失敗を返す", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()

		_, err := repository.FindByTokenHash(ctx, hash)
		require.Error(t, err)

		require.Error(t, repository.TouchLastUsedAt(ctx, "token-1", now.Add(time.Minute), now.Add(time.Minute)))
	})
}

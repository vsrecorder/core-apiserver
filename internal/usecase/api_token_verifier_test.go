package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
)

func TestApiTokenVerifier(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local)

	const plaintext = "vsr_pat_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	hash := entity.HashApiToken(plaintext)

	// usableToken は now の時点で使える、一度も使われていないトークンを作る
	usableToken := func() *entity.ApiToken {
		return entity.NewApiToken("token-1", now.Add(-24*time.Hour), "user-1", "Muse", hash, "AAAA", now.Add(24*time.Hour))
	}

	t.Run("正常系_使えるトークンならIDと持ち主を返し最終利用日時を記録する", func(t *testing.T) {
		overrideTimeNow(t, now)
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		v := NewApiTokenVerifier(repo)

		// 平文そのものではなくハッシュで引く
		repo.EXPECT().FindByTokenHash(gomock.Any(), hash).Return(usableToken(), nil)
		repo.EXPECT().TouchLastUsedAt(gomock.Any(), "token-1", now, now.Add(-time.Hour)).Return(nil)

		tokenId, uid, ok, err := v.VerifyApiToken(context.Background(), plaintext)

		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, "token-1", tokenId)
		require.Equal(t, "user-1", uid)
	})

	t.Run("正常系_1時間以内に使われていれば最終利用日時を書かない", func(t *testing.T) {
		overrideTimeNow(t, now)
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		v := NewApiTokenVerifier(repo)

		token := usableToken()
		token.LastUsedAt = now.Add(-59 * time.Minute)

		// TouchLastUsedAt の EXPECT を置かないので、書き込みに進めば gomock が落とす
		repo.EXPECT().FindByTokenHash(gomock.Any(), hash).Return(token, nil)

		_, _, ok, err := v.VerifyApiToken(context.Background(), plaintext)

		require.NoError(t, err)
		require.True(t, ok)
	})

	t.Run("正常系_最後に使われてから1時間を超えていれば最終利用日時を更新する", func(t *testing.T) {
		overrideTimeNow(t, now)
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		v := NewApiTokenVerifier(repo)

		token := usableToken()
		token.LastUsedAt = now.Add(-61 * time.Minute)

		repo.EXPECT().FindByTokenHash(gomock.Any(), hash).Return(token, nil)
		repo.EXPECT().TouchLastUsedAt(gomock.Any(), "token-1", now, now.Add(-time.Hour)).Return(nil)

		_, _, ok, err := v.VerifyApiToken(context.Background(), plaintext)

		require.NoError(t, err)
		require.True(t, ok)
	})

	t.Run("正常系_最終利用日時の記録に失敗しても要求は通す", func(t *testing.T) {
		overrideTimeNow(t, now)
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		v := NewApiTokenVerifier(repo)

		repo.EXPECT().FindByTokenHash(gomock.Any(), hash).Return(usableToken(), nil)
		repo.EXPECT().TouchLastUsedAt(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(errors.New("db down"))

		_, uid, ok, err := v.VerifyApiToken(context.Background(), plaintext)

		// 表示用の値を書けなかっただけで、認証の結果は変えない
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, "user-1", uid)
	})

	t.Run("異常系_形の違う値はDBを引かずに断る", func(t *testing.T) {
		values := []string{
			"", "vsr_pat_", "eyJhbGciOiJIUzI1NiJ9.eyJ1aWQiOiJ4In0.sig", "AAAA",
			// 目印は合っているが、乱数部分の長さや文字が違う
			"vsr_pat_short", plaintext + "A", plaintext[:len(plaintext)-1] + "+", plaintext[:len(plaintext)-1] + " ",
		}

		for _, value := range values {
			mockCtrl := gomock.NewController(t)
			repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
			v := NewApiTokenVerifier(repo)

			// EXPECT を置かないので、DB を引けば gomock が落とす
			tokenId, uid, ok, err := v.VerifyApiToken(context.Background(), value)

			require.NoError(t, err, "%q", value)
			require.False(t, ok, "%q", value)
			require.Empty(t, tokenId)
			require.Empty(t, uid)
		}
	})

	t.Run("異常系_存在しないトークンは断る", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		v := NewApiTokenVerifier(repo)

		repo.EXPECT().FindByTokenHash(gomock.Any(), hash).Return(nil, apperror.ErrRecordNotFound)

		_, _, ok, err := v.VerifyApiToken(context.Background(), plaintext)

		// 「見つからない」は障害ではないので err にしない(呼び出し側が 401 にする)
		require.NoError(t, err)
		require.False(t, ok)
	})

	t.Run("異常系_失効させたトークンは期限内でも断り最終利用日時も書かない", func(t *testing.T) {
		overrideTimeNow(t, now)
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		v := NewApiTokenVerifier(repo)

		token := usableToken()
		token.RevokedAt = now.Add(-time.Second)

		repo.EXPECT().FindByTokenHash(gomock.Any(), hash).Return(token, nil)

		tokenId, uid, ok, err := v.VerifyApiToken(context.Background(), plaintext)

		require.NoError(t, err)
		require.False(t, ok)
		// 断るときは持ち主も返さない(呼び出し側が誤って使えないように)
		require.Empty(t, tokenId)
		require.Empty(t, uid)
	})

	t.Run("異常系_期限ちょうどのトークンは断る", func(t *testing.T) {
		overrideTimeNow(t, now)
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		v := NewApiTokenVerifier(repo)

		token := usableToken()
		token.ExpiresAt = now

		repo.EXPECT().FindByTokenHash(gomock.Any(), hash).Return(token, nil)

		_, _, ok, err := v.VerifyApiToken(context.Background(), plaintext)

		require.NoError(t, err)
		require.False(t, ok)
	})

	t.Run("正常系_期限の1秒前までは通す", func(t *testing.T) {
		overrideTimeNow(t, now)
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		v := NewApiTokenVerifier(repo)

		token := usableToken()
		token.ExpiresAt = now.Add(time.Second)

		repo.EXPECT().FindByTokenHash(gomock.Any(), hash).Return(token, nil)
		repo.EXPECT().TouchLastUsedAt(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)

		_, _, ok, err := v.VerifyApiToken(context.Background(), plaintext)

		require.NoError(t, err)
		require.True(t, ok)
	})

	t.Run("異常系_照会に失敗したらエラーを返し通さない", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		v := NewApiTokenVerifier(repo)

		repo.EXPECT().FindByTokenHash(gomock.Any(), hash).Return(nil, errors.New("db down"))

		_, _, ok, err := v.VerifyApiToken(context.Background(), plaintext)

		// DB が引けないときに「存在しない」と同じ扱いにすると、障害が 401 に化けて気づけない
		require.Error(t, err)
		require.False(t, ok)
	})
}

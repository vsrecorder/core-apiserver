package usecase

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
)

// passthroughApiTokenTransaction は、中の関数をそのまま実行するだけのトランザクション管理を返す。
func passthroughApiTokenTransaction(mockCtrl *gomock.Controller) *mock_repository.MockTransactionManager {
	transactionManager := mock_repository.NewMockTransactionManager(mockCtrl)
	transactionManager.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		},
	).AnyTimes()

	return transactionManager
}

func TestApiTokenUsecase(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local)

	// usableTokens は now の時点で使えるトークンを n 本作る
	usableTokens := func(n int) []*entity.ApiToken {
		tokens := make([]*entity.ApiToken, 0, n)
		for i := 0; i < n; i++ {
			tokens = append(tokens, entity.NewApiToken(
				fmt.Sprintf("token-%d", i), now.Add(-time.Hour), "user-1", "Muse", "hash", "abcd", now.Add(time.Hour),
			))
		}

		return tokens
	}

	t.Run("Create_正常系_平文を返しハッシュと末尾だけを保存する", func(t *testing.T) {
		overrideTimeNow(t, now)
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		u := NewApiToken(repo, passthroughApiTokenTransaction(mockCtrl))

		repo.EXPECT().LockByUserId(gomock.Any(), "user-1").Return(nil)
		repo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(nil, nil)
		var saved *entity.ApiToken
		repo.EXPECT().Create(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, token *entity.ApiToken) error {
				saved = token
				return nil
			},
		)

		token, plaintext, err := u.Create(context.Background(), "user-1", "Muse", 90)

		require.NoError(t, err)
		require.Same(t, saved, token)
		require.True(t, entity.IsApiTokenFormat(plaintext))

		require.NotEmpty(t, saved.ID)
		require.Equal(t, "user-1", saved.UserId)
		require.Equal(t, "Muse", saved.Name)
		require.Equal(t, now, saved.CreatedAt)
		require.Equal(t, now.Add(90*24*time.Hour), saved.ExpiresAt)
		require.False(t, saved.IsRevoked())
		require.True(t, saved.LastUsedAt.IsZero())

		// 保存するのは平文から導いた値だけで、平文そのものはどの項目にも入れない
		require.Equal(t, entity.HashApiToken(plaintext), saved.TokenHash)
		require.Equal(t, entity.ApiTokenHint(plaintext), saved.TokenHint)
		require.NotContains(t, saved.TokenHash, plaintext)
		require.NotEqual(t, plaintext, saved.Name)
	})

	t.Run("Create_正常系_選んだ日数ぶん先を期限にする", func(t *testing.T) {
		for _, days := range []int{30, 90, 365} {
			overrideTimeNow(t, now)
			mockCtrl := gomock.NewController(t)
			repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
			u := NewApiToken(repo, passthroughApiTokenTransaction(mockCtrl))

			repo.EXPECT().LockByUserId(gomock.Any(), "user-1").Return(nil)
			repo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(nil, nil)
			repo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)

			token, _, err := u.Create(context.Background(), "user-1", "Muse", days)

			require.NoError(t, err)
			require.Equal(t, now.Add(time.Duration(days)*24*time.Hour), token.ExpiresAt, "%d日", days)
		}
	})

	t.Run("Create_正常系_上限より1本少なければ発行できる", func(t *testing.T) {
		overrideTimeNow(t, now)
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		u := NewApiToken(repo, passthroughApiTokenTransaction(mockCtrl))

		repo.EXPECT().LockByUserId(gomock.Any(), "user-1").Return(nil)
		repo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(usableTokens(MaxApiTokensPerUser-1), nil)
		repo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)

		_, _, err := u.Create(context.Background(), "user-1", "Muse", 90)

		require.NoError(t, err)
	})

	t.Run("Create_異常系_使えるトークンが上限に達していたら保存せずに断る", func(t *testing.T) {
		overrideTimeNow(t, now)
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		u := NewApiToken(repo, passthroughApiTokenTransaction(mockCtrl))

		// Create の EXPECT を置かないので、保存に進めば gomock が落とす
		repo.EXPECT().LockByUserId(gomock.Any(), "user-1").Return(nil)
		repo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(usableTokens(MaxApiTokensPerUser), nil)

		token, plaintext, err := u.Create(context.Background(), "user-1", "Muse", 90)

		require.ErrorIs(t, err, apperror.ErrTooManyApiTokens)
		require.Nil(t, token)
		require.Empty(t, plaintext)
	})

	t.Run("Create_正常系_期限切れは上限に数えない", func(t *testing.T) {
		overrideTimeNow(t, now)
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		u := NewApiToken(repo, passthroughApiTokenTransaction(mockCtrl))

		// 上限ぶん並んでいても、1本が期限切れなら使えるのは上限より1本少ない
		tokens := usableTokens(MaxApiTokensPerUser)
		tokens[0].ExpiresAt = now

		repo.EXPECT().LockByUserId(gomock.Any(), "user-1").Return(nil)
		repo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(tokens, nil)
		repo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)

		_, _, err := u.Create(context.Background(), "user-1", "Muse", 90)

		require.NoError(t, err)
	})

	t.Run("Create_異常系_一覧の取得エラーなら保存せずに返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		u := NewApiToken(repo, passthroughApiTokenTransaction(mockCtrl))

		repo.EXPECT().LockByUserId(gomock.Any(), "user-1").Return(nil)
		repo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(nil, errors.New("db down"))

		_, plaintext, err := u.Create(context.Background(), "user-1", "Muse", 90)

		require.Error(t, err)
		require.Empty(t, plaintext)
	})

	t.Run("Create_異常系_保存エラーなら平文を返さない", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		u := NewApiToken(repo, passthroughApiTokenTransaction(mockCtrl))

		repo.EXPECT().LockByUserId(gomock.Any(), "user-1").Return(nil)
		repo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(nil, nil)
		repo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(errors.New("db down"))

		token, plaintext, err := u.Create(context.Background(), "user-1", "Muse", 90)

		// 保存できていない平文を渡すと、利用者は使えない鍵を預け先に入れてしまう
		require.Error(t, err)
		require.Nil(t, token)
		require.Empty(t, plaintext)
	})

	t.Run("Create_正常系_本数を数える前にユーザ単位のロックを取る", func(t *testing.T) {
		overrideTimeNow(t, now)
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)

		// 数える→足すを1つのトランザクションの中で、ロックのあとに行う。
		// ロックより先に数えると、同時に来た要求が両方とも「上限未満」と判断して上限を超える。
		inTransaction := false
		transactionManager := mock_repository.NewMockTransactionManager(mockCtrl)
		transactionManager.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(
			func(ctx context.Context, fn func(context.Context) error) error {
				inTransaction = true
				defer func() { inTransaction = false }()
				return fn(ctx)
			},
		)
		u := NewApiToken(repo, transactionManager)

		gomock.InOrder(
			repo.EXPECT().LockByUserId(gomock.Any(), "user-1").DoAndReturn(func(context.Context, string) error {
				require.True(t, inTransaction)
				return nil
			}),
			repo.EXPECT().FindByUserId(gomock.Any(), "user-1").DoAndReturn(func(context.Context, string) ([]*entity.ApiToken, error) {
				require.True(t, inTransaction)
				return nil, nil
			}),
			repo.EXPECT().Create(gomock.Any(), gomock.Any()).DoAndReturn(func(context.Context, *entity.ApiToken) error {
				require.True(t, inTransaction)
				return nil
			}),
		)

		_, _, err := u.Create(context.Background(), "user-1", "Muse", 90)

		require.NoError(t, err)
	})

	t.Run("Create_異常系_ロックを取れなければ数えも保存もしない", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		u := NewApiToken(repo, passthroughApiTokenTransaction(mockCtrl))

		// FindByUserId と Create の EXPECT を置かないので、進めば gomock が落とす
		repo.EXPECT().LockByUserId(gomock.Any(), "user-1").Return(errors.New("db down"))

		token, plaintext, err := u.Create(context.Background(), "user-1", "Muse", 90)

		require.Error(t, err)
		require.Nil(t, token)
		require.Empty(t, plaintext)
	})

	t.Run("Create_異常系_トランザクションの確定に失敗したら平文を返さない", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)

		// 中の処理は成功したが、確定(COMMIT)で失敗した場合。行は残っていないので、
		// 平文を返すと「発行できたように見えるが使えないキー」を渡すことになる。
		transactionManager := mock_repository.NewMockTransactionManager(mockCtrl)
		transactionManager.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(
			func(ctx context.Context, fn func(context.Context) error) error {
				require.NoError(t, fn(ctx))
				return errors.New("commit failed")
			},
		)
		u := NewApiToken(repo, transactionManager)

		repo.EXPECT().LockByUserId(gomock.Any(), "user-1").Return(nil)
		repo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(nil, nil)
		repo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)

		token, plaintext, err := u.Create(context.Background(), "user-1", "Muse", 90)

		require.Error(t, err)
		require.Nil(t, token)
		require.Empty(t, plaintext)
	})

	t.Run("Find_正常系_リポジトリの結果をそのまま返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		u := NewApiToken(repo, passthroughApiTokenTransaction(mockCtrl))

		tokens := usableTokens(2)
		repo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(tokens, nil)

		got, err := u.Find(context.Background(), "user-1")

		require.NoError(t, err)
		require.Equal(t, tokens, got)
	})

	t.Run("Find_異常系_取得エラーをそのまま返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		u := NewApiToken(repo, passthroughApiTokenTransaction(mockCtrl))

		repo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(nil, errors.New("db down"))

		_, err := u.Find(context.Background(), "user-1")

		require.Error(t, err)
	})

	t.Run("Revoke_正常系_本人のIDと現在時刻で失効させる", func(t *testing.T) {
		overrideTimeNow(t, now)
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		u := NewApiToken(repo, passthroughApiTokenTransaction(mockCtrl))

		repo.EXPECT().RevokeByUserIdAndId(gomock.Any(), "user-1", "token-1", now).Return(nil)

		require.NoError(t, u.Revoke(context.Background(), "user-1", "token-1"))
	})

	t.Run("Revoke_異常系_更新エラーをそのまま返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockApiTokenInterface(mockCtrl)
		u := NewApiToken(repo, passthroughApiTokenTransaction(mockCtrl))

		repo.EXPECT().RevokeByUserIdAndId(gomock.Any(), "user-1", "token-1", gomock.Any()).Return(errors.New("db down"))

		require.Error(t, u.Revoke(context.Background(), "user-1", "token-1"))
	})
}

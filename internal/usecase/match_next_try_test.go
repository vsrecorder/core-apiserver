package usecase

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
)

func TestMatchUsecase_FindNextTries(t *testing.T) {
	t.Run("正常系_今日(JST)から30日前の0時を起点に、絞り込みをそのまま渡す", func(t *testing.T) {
		// 12/22 00:30 JST(UTC では 12/21 15:30)。JST の暦日で数えることを確かめる
		orig := matchNextTryNow
		matchNextTryNow = func() time.Time { return time.Date(2026, 12, 21, 15, 30, 0, 0, time.UTC) }
		t.Cleanup(func() { matchNextTryNow = orig })

		mockCtrl := gomock.NewController(t)
		mockRepository := mock_repository.NewMockMatchInterface(mockCtrl)
		u := &Match{repository: mockRepository}

		want := []*entity.MatchNextTry{{MatchId: "m1", Text: "ボス温存"}}
		mockRepository.EXPECT().FindNextTriesByUserId(
			gomock.Any(), "uid", "deck", "record", gomock.Any(), 3,
		).DoAndReturn(func(_ context.Context, _, _, _ string, since time.Time, _ int) ([]*entity.MatchNextTry, error) {
			require.Equal(t, "2026-11-22", since.Format("2006-01-02"))
			require.Equal(t, 0, since.Hour())
			return want, nil
		})

		got, err := u.FindNextTries(context.Background(), "uid", "deck", "record", 3)
		require.NoError(t, err)
		require.Equal(t, want, got)
	})
}

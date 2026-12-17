package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
	"go.uber.org/mock/gomock"
)

// spyMatchDeletedBadgeEvaluation は、対戦結果が記録から外れたときの連続記録の作り直し
// (EvaluateOnMatchDeleted)が誰の分で呼ばれたかを記録するスタブ。err を入れると作り直しが
// 失敗した想定になる。
type spyMatchDeletedBadgeEvaluation struct {
	stubBadgeEvaluation
	deletedUserIds *[]string
	err            error
}

func (s spyMatchDeletedBadgeEvaluation) EvaluateOnMatchDeleted(
	ctx context.Context,
	userId string,
) error {
	*s.deletedUserIds = append(*s.deletedUserIds, userId)
	return s.err
}

func newMatchStreakTestUsecase(
	t *testing.T,
	recomputeErr error,
) (MatchInterface, *mock_repository.MockMatchInterface, *mock_repository.MockRecordInterface, *[]string) {
	t.Helper()

	mockCtrl := gomock.NewController(t)
	matchRepository := mock_repository.NewMockMatchInterface(mockCtrl)
	recordRepository := mock_repository.NewMockRecordInterface(mockCtrl)

	var deletedUserIds []string
	badgeEvaluation := spyMatchDeletedBadgeEvaluation{deletedUserIds: &deletedUserIds, err: recomputeErr}

	u := NewMatch(matchRepository, recordRepository, stubTagRepository{}, badgeEvaluation, stubDesignationEvaluation{}, stubEnvironmentBadgeEvaluation{}, stubTransactionManager{})

	return u, matchRepository, recordRepository, &deletedUserIds
}

func TestMatchUsecase_Delete_RecomputesStreak(t *testing.T) {
	t.Run("正常系_対戦結果を消すと持ち主の連続記録を作り直す", func(t *testing.T) {
		u, matchRepository, _, deletedUserIds := newMatchStreakTestUsecase(t, nil)

		matchRepository.EXPECT().FindById(gomock.Any(), "match-1").Return(&entity.Match{ID: "match-1", UserId: "user-1"}, nil)
		matchRepository.EXPECT().Delete(gomock.Any(), "match-1").Return(nil)

		require.NoError(t, u.Delete(context.Background(), "match-1"))
		require.Equal(t, []string{"user-1"}, *deletedUserIds)
	})

	t.Run("正常系_作り直しに失敗しても削除は成功で返す", func(t *testing.T) {
		u, matchRepository, _, deletedUserIds := newMatchStreakTestUsecase(t, errors.New("streak recompute failed"))

		matchRepository.EXPECT().FindById(gomock.Any(), "match-1").Return(&entity.Match{ID: "match-1", UserId: "user-1"}, nil)
		matchRepository.EXPECT().Delete(gomock.Any(), "match-1").Return(nil)

		require.NoError(t, u.Delete(context.Background(), "match-1"))
		require.Equal(t, []string{"user-1"}, *deletedUserIds)
	})

	t.Run("異常系_削除に失敗したら作り直さない", func(t *testing.T) {
		u, matchRepository, _, deletedUserIds := newMatchStreakTestUsecase(t, nil)

		matchRepository.EXPECT().FindById(gomock.Any(), "match-1").Return(&entity.Match{ID: "match-1", UserId: "user-1"}, nil)
		matchRepository.EXPECT().Delete(gomock.Any(), "match-1").Return(errors.New("db down"))

		require.Error(t, u.Delete(context.Background(), "match-1"))
		require.Empty(t, *deletedUserIds)
	})
}

func TestMatchUsecase_Update_RecomputesStreakWhenRecordChanges(t *testing.T) {
	now := time.Now().Local()

	newParam := func(recordId string) *MatchParam {
		return NewMatchParam(recordId, "", "", "user-1", "", false, false, false, false, false, false, true, false, false, "", "", []*GameParam{NewGameParam(true, true, 0, 0, "")}, nil)
	}
	current := func(recordId string) *entity.Match {
		return entity.NewMatch("match-1", now, recordId, "", "", "user-1", "", false, false, false, false, false, false, true, false, false, "", "",
			[]*entity.Game{entity.NewGame("game-1", now, "match-1", "user-1", true, true, 0, 0, "")}, nil)
	}

	t.Run("正常系_別の記録へ付け替えると連続記録を作り直す", func(t *testing.T) {
		u, matchRepository, recordRepository, deletedUserIds := newMatchStreakTestUsecase(t, nil)

		matchRepository.EXPECT().FindById(gomock.Any(), "match-1").Return(current("record-1"), nil)
		recordRepository.EXPECT().FindById(gomock.Any(), "record-2").Return(&entity.Record{ID: "record-2", UserId: "user-1"}, nil)
		matchRepository.EXPECT().Update(gomock.Any(), gomock.Any()).Return(nil)

		ret, err := u.Update(context.Background(), "match-1", newParam("record-2"))

		require.NoError(t, err)
		require.Equal(t, "record-2", ret.RecordId)
		require.Equal(t, []string{"user-1"}, *deletedUserIds)
	})

	t.Run("正常系_同じ記録のままの更新では作り直さない", func(t *testing.T) {
		u, matchRepository, recordRepository, deletedUserIds := newMatchStreakTestUsecase(t, nil)

		matchRepository.EXPECT().FindById(gomock.Any(), "match-1").Return(current("record-1"), nil)
		recordRepository.EXPECT().FindById(gomock.Any(), "record-1").Return(&entity.Record{ID: "record-1", UserId: "user-1"}, nil)
		matchRepository.EXPECT().Update(gomock.Any(), gomock.Any()).Return(nil)

		_, err := u.Update(context.Background(), "match-1", newParam("record-1"))

		require.NoError(t, err)
		require.Empty(t, *deletedUserIds)
	})

	t.Run("正常系_作り直しに失敗しても更新は成功で返す", func(t *testing.T) {
		u, matchRepository, recordRepository, deletedUserIds := newMatchStreakTestUsecase(t, errors.New("streak recompute failed"))

		matchRepository.EXPECT().FindById(gomock.Any(), "match-1").Return(current("record-1"), nil)
		recordRepository.EXPECT().FindById(gomock.Any(), "record-2").Return(&entity.Record{ID: "record-2", UserId: "user-1"}, nil)
		matchRepository.EXPECT().Update(gomock.Any(), gomock.Any()).Return(nil)

		_, err := u.Update(context.Background(), "match-1", newParam("record-2"))

		require.NoError(t, err)
		require.Equal(t, []string{"user-1"}, *deletedUserIds)
	})
}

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

// environmentBadgeCall は EvaluateOnMatchCreated に渡された値。
type environmentBadgeCall struct {
	userId          string
	matchId         string
	officialEventId uint
	basisTime       time.Time
}

// spyEnvironmentBadgeEvaluation は EvaluateOnMatchCreated の呼び出しを記録する。
type spyEnvironmentBadgeEvaluation struct {
	stubEnvironmentBadgeEvaluation
	calls *[]environmentBadgeCall
}

func (s spyEnvironmentBadgeEvaluation) EvaluateOnMatchCreated(
	ctx context.Context,
	userId string,
	match *entity.Match,
	officialEventId uint,
	basisTime time.Time,
) (*entity.Environment, error) {
	*s.calls = append(*s.calls, environmentBadgeCall{userId, match.ID, officialEventId, basisTime})
	return nil, nil
}

// 環境バッジは対戦の作成時に判定するため、記録をあとから公式イベントに付け替えたり開催日を
// 動かしたりすると判定を通らない(2026-12-18 に本番で取りこぼし 2 件)。記録の編集でも、
// 公式イベントか開催日が変わったときは、その記録で最も早く作った対戦で判定し直す。
func TestRecordUsecase_Update_EvaluatesEnvironmentBadge(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	recordId := "01KCSRY5ZR2E4NKF8P7H0QX4A1"
	beforeDate := time.Date(2026, 12, 6, 0, 0, 0, 0, time.Local)
	afterDate := time.Date(2026, 12, 7, 0, 0, 0, 0, time.Local)
	base := time.Date(2026, 12, 7, 20, 0, 0, 0, time.Local)

	newMatch := func(id string, createdAt time.Time) *entity.Match {
		return entity.NewMatch(id, createdAt, recordId, "", "", uid, "", false, false, false, false, false, false, true, false, false, "", "", nil, nil)
	}

	// update は beforeEvent・beforeDate の記録を param で更新し、判定の呼び出しを返す。
	// matches が nil なら、対戦を引きに行かないことも確かめる。
	update := func(t *testing.T, beforeEvent uint, param *RecordParam, matches []*entity.Match) []environmentBadgeCall {
		t.Helper()

		mockCtrl := gomock.NewController(t)
		recordRepo := mock_repository.NewMockRecordInterface(mockCtrl)
		matchRepo := mock_repository.NewMockMatchInterface(mockCtrl)

		var calls []environmentBadgeCall
		u := NewRecord(
			testLogger(),
			recordRepo,
			stubDeckRepository{},
			stubDeckCodeRepository{},
			stubOwnedUnofficialEventRepository{owner: uid},
			stubTagRepository{},
			stubBadgeEvaluation{},
			stubDesignationEvaluation{},
			&stubTonamelEventFetcher{},
			&stubTonamelEventStore{},
			stubTransactionManager{},
			nil,
			nil,
			nil,
			nil,
			WithRecordEnvironmentBadge(spyEnvironmentBadgeEvaluation{calls: &calls}, matchRepo),
		)

		before := entity.NewRecord(
			recordId, base.Add(-time.Hour), beforeEvent, "", "", "", uid, "", "", beforeDate, false, false, entity.RegulationIdStandard, "", "",
		)
		recordRepo.EXPECT().FindById(gomock.Any(), recordId).Return(before, nil)
		recordRepo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
		if matches != nil {
			matchRepo.EXPECT().FindByRecordId(gomock.Any(), recordId).Return(matches, nil)
		}

		_, err := u.Update(context.Background(), recordId, param)
		require.NoError(t, err)

		return calls
	}

	twoMatches := func() []*entity.Match {
		return []*entity.Match{
			newMatch("01KCSRY5ZR2E4NKF8P7H0QX4B2", base.Add(time.Minute)),
			newMatch("01KCSRY5ZR2E4NKF8P7H0QX4B1", base),
		}
	}

	t.Run("正常系_公式イベントに付け替えると、最も早く作った対戦で判定する", func(t *testing.T) {
		param := NewRecordParam(1112094, "", "", "", uid, "", "", beforeDate, false, false, entity.RegulationIdStandard, "", "")

		calls := update(t, 0, param, twoMatches())

		require.Equal(t, []environmentBadgeCall{{uid, "01KCSRY5ZR2E4NKF8P7H0QX4B1", 1112094, beforeDate}}, calls)
	})

	t.Run("正常系_別の公式イベントに付け替えても判定する", func(t *testing.T) {
		param := NewRecordParam(1113193, "", "", "", uid, "", "", beforeDate, false, false, entity.RegulationIdStandard, "", "")

		calls := update(t, 1112094, param, twoMatches())

		require.Len(t, calls, 1)
		require.Equal(t, uint(1113193), calls[0].officialEventId)
	})

	t.Run("正常系_開催日を動かすと、新しい開催日で判定する", func(t *testing.T) {
		param := NewRecordParam(1112094, "", "", "", uid, "", "", afterDate, false, false, entity.RegulationIdStandard, "", "")

		calls := update(t, 1112094, param, twoMatches())

		require.Len(t, calls, 1)
		require.True(t, calls[0].basisTime.Equal(afterDate))
	})

	t.Run("正常系_公式イベントも開催日も変わらなければ判定しない", func(t *testing.T) {
		param := NewRecordParam(1112094, "", "", "", uid, "", "", beforeDate, false, false, entity.RegulationIdStandard, "", "メモだけ変える")

		require.Empty(t, update(t, 1112094, param, nil))
	})

	t.Run("正常系_公式イベントから外したときは判定しない", func(t *testing.T) {
		// 公式イベントから自由形式のイベントに付け替える(環境バッジは公式イベントの記録だけが対象)
		param := NewRecordParam(0, "", "", "01KCSRY5ZR2E4NKF8P7H0QX4C1", uid, "", "", beforeDate, false, false, entity.RegulationIdStandard, "", "")

		require.Empty(t, update(t, 1112094, param, nil))
	})

	t.Run("正常系_対戦がまだ無ければ判定しない", func(t *testing.T) {
		param := NewRecordParam(1112094, "", "", "", uid, "", "", beforeDate, false, false, entity.RegulationIdStandard, "", "")

		require.Empty(t, update(t, 0, param, []*entity.Match{}))
	})
}

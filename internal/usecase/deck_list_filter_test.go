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

// デッキの一覧の「使った期間」は、記録の一覧と同じ期間に解決してからリポジトリへ渡す
// (対戦環境は buildStatPeriod の範囲、シーズン・スタンダードレギュレーションは From / To)。
func TestDeckUsecase_FindByUserIdWithFilter_UsedPeriod(t *testing.T) {
	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	original := timeNow
	timeNow = func() time.Time { return time.Date(2026, 12, 12, 10, 0, 0, 0, time.Local) }
	t.Cleanup(func() { timeNow = original })

	m6a := &entity.Environment{ID: "m6a", FromDate: time.Date(2026, 9, 16, 0, 0, 0, 0, time.Local), ToDate: time.Date(2026, 11, 26, 0, 0, 0, 0, time.Local)}
	m7 := &entity.Environment{ID: "m7", FromDate: time.Date(2026, 11, 27, 0, 0, 0, 0, time.Local), ToDate: time.Date(2026, 12, 10, 0, 0, 0, 0, time.Local)}
	// GORM の DATE は UTC の0時で返る(暦日だけを使う)
	series2026 := &entity.ChampionshipSeries{ID: "series_2026", FromDate: time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC), ToDate: time.Date(2026, 8, 31, 0, 0, 0, 0, time.UTC)}
	hij := &entity.StandardRegulation{ID: "HIJ", FromDate: time.Date(2026, 1, 23, 0, 0, 0, 0, time.UTC), ToDate: time.Date(2027, 1, 21, 0, 0, 0, 0, time.UTC)}

	type mocks struct {
		decks        *mock_repository.MockDeckInterface
		environments *mock_repository.MockEnvironmentInterface
		series       *mock_repository.MockChampionshipSeriesInterface
		regulations  *mock_repository.MockStandardRegulationInterface
	}

	setup := func(t *testing.T) (mocks, DeckInterface) {
		ctrl := gomock.NewController(t)
		m := mocks{
			decks:        mock_repository.NewMockDeckInterface(ctrl),
			environments: mock_repository.NewMockEnvironmentInterface(ctrl),
			series:       mock_repository.NewMockChampionshipSeriesInterface(ctrl),
			regulations:  mock_repository.NewMockStandardRegulationInterface(ctrl),
		}
		overrides := mock_repository.NewMockOfficialEventEnvironmentInterface(ctrl)
		// 9001 は m6a の期間外の開催だが m6a、9002 は m6a の期間内の開催だが m7 として扱う
		overrides.EXPECT().FindAll(gomock.Any()).Return(map[uint]string{9001: "m6a", 9002: "m7"}, nil).AnyTimes()
		m.environments.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(m7, nil).AnyTimes()

		usecase := NewDeck(
			m.decks, nil, nil, stubTagRepository{}, stubTransactionManager{}, stubBadgeEvaluation{}, nil, nil,
			WithDeckListPeriod(m.environments, overrides, m.series, m.regulations),
		)
		return m, usecase
	}

	t.Run("正常系_絞り込みが無ければそのまま渡す", func(t *testing.T) {
		m, usecase := setup(t)
		m.decks.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, false, (*entity.DeckListFilter)(nil), 10, 0, time.Time{}).Return([]*entity.Deck{}, nil)

		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, false, nil, 10, 0, time.Time{})
		require.NoError(t, err)
	})

	t.Run("正常系_日付だけの期間は解決せずそのまま渡す", func(t *testing.T) {
		m, usecase := setup(t)
		filter := &entity.DeckListFilter{
			Keywords:   []string{"サーナイト"},
			UsedPeriod: &entity.RecordListFilter{From: "2026-11-01", To: "2026-11-30"},
		}
		m.decks.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, true, filter, 10, 0, time.Time{}).Return([]*entity.Deck{}, nil)

		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, true, filter, 10, 0, time.Time{})
		require.NoError(t, err)
	})

	t.Run("正常系_対戦環境は期間と例外の公式イベントに解決して渡す", func(t *testing.T) {
		m, usecase := setup(t)
		m.environments.EXPECT().FindById(gomock.Any(), "m6a").Return(m6a, nil)

		filter := &entity.DeckListFilter{
			TagIds:      []string{"01KTAG00000000000000000001"},
			UsageStatus: entity.DeckListUsageStatusUnused,
			UsedPeriod:  &entity.RecordListFilter{EnvironmentId: "m6a"},
		}
		want := &entity.DeckListFilter{
			TagIds:      []string{"01KTAG00000000000000000001"},
			UsageStatus: entity.DeckListUsageStatusUnused,
			UsedPeriod: &entity.RecordListFilter{
				EnvironmentId: "m6a",
				EnvironmentPeriod: &entity.RecordListEnvironmentPeriod{
					From:                    "2026-09-16",
					To:                      "2026-11-27", // 終了日を含むので翌日を上限にする
					IncludeOfficialEventIds: []uint{9001},
					ExcludeOfficialEventIds: []uint{9002},
				},
			},
		}
		m.decks.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, false, want, 10, 0, time.Time{}).Return([]*entity.Deck{}, nil)

		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, false, filter, 10, 0, time.Time{})
		require.NoError(t, err)
		// 呼び出し元の filter は書き換えない
		require.Nil(t, filter.UsedPeriod.EnvironmentPeriod)
	})

	t.Run("正常系_シーズンとレギュレーションは期間の交差に解決して渡す", func(t *testing.T) {
		m, usecase := setup(t)
		m.series.EXPECT().FindById(gomock.Any(), "series_2026").Return(series2026, nil)
		m.regulations.EXPECT().FindById(gomock.Any(), "HIJ").Return(hij, nil)

		filter := &entity.DeckListFilter{UsedPeriod: &entity.RecordListFilter{Season: "2026", StandardRegulationId: "HIJ"}}
		want := &entity.DeckListFilter{UsedPeriod: &entity.RecordListFilter{
			Season: "2026", StandardRegulationId: "HIJ", From: "2026-01-23", To: "2026-08-31",
		}}
		m.decks.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, false, want, 10, 0, time.Time{}).Return([]*entity.Deck{}, nil)

		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, false, filter, 10, 0, time.Time{})
		require.NoError(t, err)
		// 呼び出し元の filter は書き換えない
		require.Empty(t, filter.UsedPeriod.From)
		require.Empty(t, filter.UsedPeriod.To)
	})

	t.Run("異常系_知らない期間はそのエラーを返しリポジトリを呼ばない", func(t *testing.T) {
		m, usecase := setup(t)
		m.environments.EXPECT().FindById(gomock.Any(), "zz9").Return(nil, apperror.ErrRecordNotFound)
		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, false,
			&entity.DeckListFilter{UsedPeriod: &entity.RecordListFilter{EnvironmentId: "zz9"}}, 10, 0, time.Time{})
		require.ErrorIs(t, err, apperror.ErrEnvironmentNotFound)

		m.series.EXPECT().FindById(gomock.Any(), "series_1999").Return(nil, apperror.ErrRecordNotFound)
		_, err = usecase.FindByUserIdWithFilter(context.Background(), uid, false,
			&entity.DeckListFilter{UsedPeriod: &entity.RecordListFilter{Season: "1999"}}, 10, 0, time.Time{})
		require.ErrorIs(t, err, apperror.ErrSeasonNotFound)

		m.regulations.EXPECT().FindById(gomock.Any(), "ZZZ").Return(nil, apperror.ErrRecordNotFound)
		_, err = usecase.FindByUserIdWithFilter(context.Background(), uid, false,
			&entity.DeckListFilter{UsedPeriod: &entity.RecordListFilter{StandardRegulationId: "ZZZ"}}, 10, 0, time.Time{})
		require.ErrorIs(t, err, apperror.ErrStandardRegulationNotFound)
	})

	// 期間を解決する依存が無いまま条件を落とすと、絞り込んだつもりで全デッキを返すことになる
	t.Run("異常系_期間を解決する依存が無ければエラーにする", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		decks := mock_repository.NewMockDeckInterface(ctrl)
		usecase := NewDeck(decks, nil, nil, stubTagRepository{}, stubTransactionManager{}, stubBadgeEvaluation{}, nil, nil)

		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, false,
			&entity.DeckListFilter{UsedPeriod: &entity.RecordListFilter{EnvironmentId: "m7"}}, 10, 0, time.Time{})
		require.Error(t, err)
	})
}

// 一覧の絞り込みで選べるタグは、デッキに付いているタグをそのまま返す。
func TestDeckUsecase_FindFilterTagsByUserId(t *testing.T) {
	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	t.Run("正常系_デッキに付いているタグを返す", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		tags := mock_repository.NewMockTagInterface(ctrl)
		usecase := NewDeck(nil, nil, nil, tags, stubTransactionManager{}, stubBadgeEvaluation{}, nil, nil)

		want := []*entity.Tag{{ID: "01KTAG00000000000000000001", Name: "大会用"}}
		tags.EXPECT().FindAttachedToDecksByUserId(gomock.Any(), uid).Return(want, nil)

		got, err := usecase.FindFilterTagsByUserId(context.Background(), uid)
		require.NoError(t, err)
		require.Equal(t, want, got)
	})

	t.Run("異常系_リポジトリのエラーをそのまま返す", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		tags := mock_repository.NewMockTagInterface(ctrl)
		usecase := NewDeck(nil, nil, nil, tags, stubTransactionManager{}, stubBadgeEvaluation{}, nil, nil)

		tags.EXPECT().FindAttachedToDecksByUserId(gomock.Any(), uid).Return(nil, errors.New("db down"))

		_, err := usecase.FindFilterTagsByUserId(context.Background(), uid)
		require.Error(t, err)
	})
}

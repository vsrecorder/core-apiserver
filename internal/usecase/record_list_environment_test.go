package usecase

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
)

// 記録の一覧を対戦環境で絞るときは、環境別の成績(buildStatPeriod)と同じ範囲に解決してから
// リポジトリへ渡す。いまの環境は終了日で区切らず、開催日と環境がずれる公式イベントの例外を効かせる。
func TestRecordUsecase_FindByUserIdWithFilter_Environment(t *testing.T) {
	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	original := timeNow
	timeNow = func() time.Time { return time.Date(2026, 12, 12, 10, 0, 0, 0, time.Local) }
	t.Cleanup(func() { timeNow = original })

	m6a := &entity.Environment{ID: "m6a", FromDate: time.Date(2026, 9, 16, 0, 0, 0, 0, time.Local), ToDate: time.Date(2026, 11, 26, 0, 0, 0, 0, time.Local)}
	// いまの環境。環境の表の終了日(12/10)を過ぎたまま、次の環境が登録されていない
	m7 := &entity.Environment{ID: "m7", FromDate: time.Date(2026, 11, 27, 0, 0, 0, 0, time.Local), ToDate: time.Date(2026, 12, 10, 0, 0, 0, 0, time.Local)}

	setup := func(t *testing.T) (*mock_repository.MockRecordInterface, *mock_repository.MockEnvironmentInterface, RecordInterface) {
		ctrl := gomock.NewController(t)
		records := mock_repository.NewMockRecordInterface(ctrl)
		environments := mock_repository.NewMockEnvironmentInterface(ctrl)
		overrides := mock_repository.NewMockOfficialEventEnvironmentInterface(ctrl)
		// 9001 は m6a の期間外の開催だが m6a、9002 は m6a の期間内の開催だが m7 として扱う
		overrides.EXPECT().FindAll(gomock.Any()).Return(map[uint]string{9001: "m6a", 9002: "m7"}, nil).AnyTimes()
		environments.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(m7, nil).AnyTimes()

		usecase := NewRecord(
			testLogger(), records, stubDeckRepository{}, stubDeckCodeRepository{}, stubOwnedUnofficialEventRepository{},
			stubTagRepository{}, stubBadgeEvaluation{}, stubDesignationEvaluation{}, &stubTonamelEventFetcher{},
			&stubTonamelEventStore{}, stubTransactionManager{}, environments, overrides, nil, nil,
		)
		return records, environments, usecase
	}

	t.Run("正常系_過去の環境は期間と例外の公式イベントに解決して渡す", func(t *testing.T) {
		records, environments, usecase := setup(t)
		environments.EXPECT().FindById(gomock.Any(), "m6a").Return(m6a, nil)

		filter := &entity.RecordListFilter{EnvironmentId: "m6a", DeckId: "deck-a"}
		want := &entity.RecordListFilter{
			EnvironmentId: "m6a",
			DeckId:        "deck-a",
			EnvironmentPeriod: &entity.RecordListEnvironmentPeriod{
				From:                    "2026-09-16",
				To:                      "2026-11-27", // 終了日を含むので翌日を上限にする
				IncludeOfficialEventIds: []uint{9001},
				ExcludeOfficialEventIds: []uint{9002},
			},
		}
		records.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, want, 10, 0, time.Time{}, time.Time{}).Return([]*entity.Record{}, nil)

		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, filter, 10, 0, time.Time{}, time.Time{})
		require.NoError(t, err)
		// 呼び出し元の filter は書き換えない
		require.Nil(t, filter.EnvironmentPeriod)
	})

	t.Run("正常系_いまの環境は終了日で区切らない", func(t *testing.T) {
		records, environments, usecase := setup(t)
		environments.EXPECT().FindById(gomock.Any(), "m7").Return(m7, nil)

		want := &entity.RecordListFilter{
			EnvironmentId: "m7",
			EnvironmentPeriod: &entity.RecordListEnvironmentPeriod{
				From:                    "2026-11-27",
				IncludeOfficialEventIds: []uint{9002},
				ExcludeOfficialEventIds: []uint{9001},
			},
		}
		records.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, want, 10, 0, time.Time{}, time.Time{}).Return([]*entity.Record{}, nil)

		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, &entity.RecordListFilter{EnvironmentId: "m7"}, 10, 0, time.Time{}, time.Time{})
		require.NoError(t, err)
	})

	t.Run("異常系_知らない環境はErrEnvironmentNotFoundを返しリポジトリを呼ばない", func(t *testing.T) {
		_, environments, usecase := setup(t)
		environments.EXPECT().FindById(gomock.Any(), "zz9").Return(nil, apperror.ErrRecordNotFound)

		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, &entity.RecordListFilter{EnvironmentId: "zz9"}, 10, 0, time.Time{}, time.Time{})
		require.ErrorIs(t, err, apperror.ErrEnvironmentNotFound)
	})
}

// 記録の一覧をシーズン・スタンダードレギュレーションで絞るときは、統計と同じ from_date〜to_date に
// 解決して From / To(両端を含む日)を狭める。ほかの期間と同時に指定されれば交差になる。
func TestRecordUsecase_FindByUserIdWithFilter_SeasonAndRegulation(t *testing.T) {
	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	original := timeNow
	timeNow = func() time.Time { return time.Date(2026, 12, 12, 10, 0, 0, 0, time.Local) }
	t.Cleanup(func() { timeNow = original })

	// GORM の DATE は UTC の0時で返る(暦日だけを使う)
	series2026 := &entity.ChampionshipSeries{ID: "series_2026", FromDate: time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC), ToDate: time.Date(2026, 8, 31, 0, 0, 0, 0, time.UTC)}
	hij := &entity.StandardRegulation{ID: "HIJ", FromDate: time.Date(2026, 1, 23, 0, 0, 0, 0, time.UTC), ToDate: time.Date(2027, 1, 21, 0, 0, 0, 0, time.UTC)}

	setup := func(t *testing.T) (*mock_repository.MockRecordInterface, *mock_repository.MockChampionshipSeriesInterface, *mock_repository.MockStandardRegulationInterface, RecordInterface) {
		ctrl := gomock.NewController(t)
		records := mock_repository.NewMockRecordInterface(ctrl)
		series := mock_repository.NewMockChampionshipSeriesInterface(ctrl)
		regulations := mock_repository.NewMockStandardRegulationInterface(ctrl)

		usecase := NewRecord(
			testLogger(), records, stubDeckRepository{}, stubDeckCodeRepository{}, stubOwnedUnofficialEventRepository{},
			stubTagRepository{}, stubBadgeEvaluation{}, stubDesignationEvaluation{}, &stubTonamelEventFetcher{},
			&stubTonamelEventStore{}, stubTransactionManager{}, nil, nil, series, regulations,
		)
		return records, series, regulations, usecase
	}

	t.Run("正常系_シーズンはその期間の初日から最終日までに解決する", func(t *testing.T) {
		records, series, _, usecase := setup(t)
		series.EXPECT().FindById(gomock.Any(), "series_2026").Return(series2026, nil)

		filter := &entity.RecordListFilter{Season: "2026", DeckId: "deck-a"}
		want := &entity.RecordListFilter{Season: "2026", DeckId: "deck-a", From: "2025-09-01", To: "2026-08-31"}
		records.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, want, 10, 0, time.Time{}, time.Time{}).Return([]*entity.Record{}, nil)

		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, filter, 10, 0, time.Time{}, time.Time{})
		require.NoError(t, err)
		// 呼び出し元の filter は書き換えない
		require.Empty(t, filter.From)
		require.Empty(t, filter.To)
	})

	t.Run("正常系_レギュレーションはその適用期間に解決する", func(t *testing.T) {
		records, _, regulations, usecase := setup(t)
		regulations.EXPECT().FindById(gomock.Any(), "HIJ").Return(hij, nil)

		want := &entity.RecordListFilter{StandardRegulationId: "HIJ", From: "2026-01-23", To: "2027-01-21"}
		records.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, want, 10, 0, time.Time{}, time.Time{}).Return([]*entity.Record{}, nil)

		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, &entity.RecordListFilter{StandardRegulationId: "HIJ"}, 10, 0, time.Time{}, time.Time{})
		require.NoError(t, err)
	})

	t.Run("正常系_日付・シーズン・レギュレーションを同時に指定すると交差になる", func(t *testing.T) {
		records, series, regulations, usecase := setup(t)
		series.EXPECT().FindById(gomock.Any(), "series_2026").Return(series2026, nil)
		regulations.EXPECT().FindById(gomock.Any(), "HIJ").Return(hij, nil)

		filter := &entity.RecordListFilter{Season: "2026", StandardRegulationId: "HIJ", From: "2025-12-01", To: "2026-12-31"}
		// 始まりはレギュレーション(1/23)、終わりはシーズン(8/31)が狭い
		want := &entity.RecordListFilter{Season: "2026", StandardRegulationId: "HIJ", From: "2026-01-23", To: "2026-08-31"}
		records.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, want, 10, 0, time.Time{}, time.Time{}).Return([]*entity.Record{}, nil)

		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, filter, 10, 0, time.Time{}, time.Time{})
		require.NoError(t, err)
	})

	t.Run("正常系_日付の指定のほうが狭ければそれを残す", func(t *testing.T) {
		records, series, _, usecase := setup(t)
		series.EXPECT().FindById(gomock.Any(), "series_2026").Return(series2026, nil)

		filter := &entity.RecordListFilter{Season: "2026", From: "2026-03-01", To: "2026-03-31"}
		want := &entity.RecordListFilter{Season: "2026", From: "2026-03-01", To: "2026-03-31"}
		records.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, want, 10, 0, time.Time{}, time.Time{}).Return([]*entity.Record{}, nil)

		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, filter, 10, 0, time.Time{}, time.Time{})
		require.NoError(t, err)
	})

	t.Run("異常系_知らないシーズンはErrSeasonNotFoundを返しリポジトリを呼ばない", func(t *testing.T) {
		_, series, _, usecase := setup(t)
		series.EXPECT().FindById(gomock.Any(), "series_1999").Return(nil, apperror.ErrRecordNotFound)

		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, &entity.RecordListFilter{Season: "1999"}, 10, 0, time.Time{}, time.Time{})
		require.ErrorIs(t, err, apperror.ErrSeasonNotFound)
	})

	t.Run("異常系_知らないレギュレーションはErrStandardRegulationNotFoundを返しリポジトリを呼ばない", func(t *testing.T) {
		_, _, regulations, usecase := setup(t)
		regulations.EXPECT().FindById(gomock.Any(), "ZZZ").Return(nil, apperror.ErrRecordNotFound)

		_, err := usecase.FindByUserIdWithFilter(context.Background(), uid, &entity.RecordListFilter{StandardRegulationId: "ZZZ"}, 10, 0, time.Time{}, time.Time{})
		require.ErrorIs(t, err, apperror.ErrStandardRegulationNotFound)
	})
}

package usecase

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
)

func TestCurrentSeasonLabel(t *testing.T) {
	t.Run("正常系_championship_seriesでnowを含む行のIDからseason識別子を返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		now := time.Date(2026, 9, 15, 12, 0, 0, 0, time.Local)
		cs := entity.NewChampionshipSeries(
			"series_2027", "チャンピオンシップシリーズ2027",
			time.Date(2026, 9, 1, 0, 0, 0, 0, time.Local),
			time.Date(2027, 8, 31, 0, 0, 0, 0, time.Local),
		)
		repo.EXPECT().FindByDate(gomock.Any(), now).Return(cs, nil)

		label, err := CurrentSeasonLabel(t.Context(), repo, now)

		require.NoError(t, err)
		require.Equal(t, "2027", label)
	})

	t.Run("異常系_該当するシーズンがchampionship_seriesに無ければエラーを返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		now := time.Date(2026, 9, 15, 12, 0, 0, 0, time.Local)
		repo.EXPECT().FindByDate(gomock.Any(), now).Return(nil, apperror.ErrRecordNotFound)

		_, err := CurrentSeasonLabel(t.Context(), repo, now)

		require.Error(t, err)
	})
}

func TestSeasonRange(t *testing.T) {
	now := time.Date(2026, 1, 10, 0, 0, 0, 0, time.Local)

	t.Run("正常系_season空文字ならFindByDateでnowが属する現在のシーズンの期間を返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		cs := entity.NewChampionshipSeries(
			"series_2026", "チャンピオンシップシリーズ2026",
			time.Date(2025, 9, 1, 0, 0, 0, 0, time.Local),
			time.Date(2026, 8, 31, 0, 0, 0, 0, time.Local),
		)
		repo.EXPECT().FindByDate(gomock.Any(), now).Return(cs, nil)

		fromDate, toDate, err := seasonRange(t.Context(), repo, "", now)

		require.NoError(t, err)
		require.Equal(t, time.Date(2025, 9, 1, 0, 0, 0, 0, time.Local), fromDate)
		require.Equal(t, time.Date(2026, 9, 1, 0, 0, 0, 0, time.Local), toDate)
	})

	t.Run("正常系_season指定時はFindByIdで series_+season の期間を返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		cs := entity.NewChampionshipSeries(
			"series_2024", "チャンピオンシップシリーズ2024",
			time.Date(2023, 9, 1, 0, 0, 0, 0, time.Local),
			time.Date(2024, 8, 31, 0, 0, 0, 0, time.Local),
		)
		repo.EXPECT().FindById(gomock.Any(), "series_2024").Return(cs, nil)

		fromDate, toDate, err := seasonRange(t.Context(), repo, "2024", now)

		require.NoError(t, err)
		require.Equal(t, time.Date(2023, 9, 1, 0, 0, 0, 0, time.Local), fromDate)
		require.Equal(t, time.Date(2024, 9, 1, 0, 0, 0, 0, time.Local), toDate)
	})

	t.Run("異常系_championship_seriesに該当行が無ければエラーを返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		repo.EXPECT().FindById(gomock.Any(), "series_not-a-year").Return(nil, apperror.ErrRecordNotFound)

		_, _, err := seasonRange(t.Context(), repo, "not-a-year", now)

		require.Error(t, err)
	})
}

func TestPreviousSeasonRange(t *testing.T) {
	now := time.Date(2026, 1, 10, 0, 0, 0, 0, time.Local)

	t.Run("正常系_season空文字なら現在のシーズンのひとつ前の期間を返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		current := entity.NewChampionshipSeries(
			"series_2026", "チャンピオンシップシリーズ2026",
			time.Date(2025, 9, 1, 0, 0, 0, 0, time.Local),
			time.Date(2026, 8, 31, 0, 0, 0, 0, time.Local),
		)
		previous := entity.NewChampionshipSeries(
			"series_2025", "チャンピオンシップシリーズ2025",
			time.Date(2024, 9, 1, 0, 0, 0, 0, time.Local),
			time.Date(2025, 8, 31, 0, 0, 0, 0, time.Local),
		)

		repo.EXPECT().FindByDate(gomock.Any(), now).Return(current, nil)
		repo.EXPECT().FindByDate(gomock.Any(), time.Date(2025, 8, 31, 0, 0, 0, 0, time.Local)).Return(previous, nil)

		fromDate, toDate, exists, err := previousSeasonRange(t.Context(), repo, "", now)

		require.NoError(t, err)
		require.True(t, exists)
		require.Equal(t, time.Date(2024, 9, 1, 0, 0, 0, 0, time.Local), fromDate)
		require.Equal(t, time.Date(2025, 9, 1, 0, 0, 0, 0, time.Local), toDate)
	})

	t.Run("正常系_season指定時はその年のひとつ前のシーズン期間を返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		current := entity.NewChampionshipSeries(
			"series_2024", "チャンピオンシップシリーズ2024",
			time.Date(2023, 9, 1, 0, 0, 0, 0, time.Local),
			time.Date(2024, 8, 31, 0, 0, 0, 0, time.Local),
		)
		previous := entity.NewChampionshipSeries(
			"series_2023", "チャンピオンシップシリーズ2023",
			time.Date(2022, 9, 1, 0, 0, 0, 0, time.Local),
			time.Date(2023, 8, 31, 0, 0, 0, 0, time.Local),
		)

		repo.EXPECT().FindById(gomock.Any(), "series_2024").Return(current, nil)
		repo.EXPECT().FindByDate(gomock.Any(), time.Date(2023, 8, 31, 0, 0, 0, 0, time.Local)).Return(previous, nil)

		fromDate, toDate, exists, err := previousSeasonRange(t.Context(), repo, "2024", now)

		require.NoError(t, err)
		require.True(t, exists)
		require.Equal(t, time.Date(2022, 9, 1, 0, 0, 0, 0, time.Local), fromDate)
		require.Equal(t, time.Date(2023, 9, 1, 0, 0, 0, 0, time.Local), toDate)
	})

	t.Run("正常系_最古のシーズン指定時はexists=falseを返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		// championship_seriesの先頭行(=これ以前のシーズンはテーブルに存在しない)
		oldest := entity.NewChampionshipSeries(
			"series_2023", "チャンピオンシップシリーズ2023",
			time.Date(2022, 9, 1, 0, 0, 0, 0, time.Local),
			time.Date(2023, 8, 31, 0, 0, 0, 0, time.Local),
		)

		repo.EXPECT().FindById(gomock.Any(), "series_2023").Return(oldest, nil)
		repo.EXPECT().FindByDate(gomock.Any(), time.Date(2022, 8, 31, 0, 0, 0, 0, time.Local)).Return(nil, apperror.ErrRecordNotFound)

		_, _, exists, err := previousSeasonRange(t.Context(), repo, "2023", now)

		require.NoError(t, err)
		require.False(t, exists)
	})

	t.Run("異常系_指定されたseasonがchampionship_seriesに無ければエラーを返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		repo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		repo.EXPECT().FindById(gomock.Any(), "series_not-a-year").Return(nil, apperror.ErrRecordNotFound)

		_, _, _, err := previousSeasonRange(t.Context(), repo, "not-a-year", now)

		require.Error(t, err)
	})
}

func TestStatPeriodFor(t *testing.T) {
	now := time.Date(2026, 1, 10, 0, 0, 0, 0, time.Local)

	t.Run("正常系_いずれも未指定ならゼロ値を返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		environmentRepo := mock_repository.NewMockEnvironmentInterface(mockCtrl)
		// 指定する環境はどれも終了日を過ぎているので「現在の環境か」を問い合わせる。
		// 次の環境が登録済み(=指定した環境は現在の環境ではない)として、終了日で区切らせる。
		environmentRepo.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(
			entity.NewEnvironment("later", "後の環境", time.Date(2099, 1, 1, 0, 0, 0, 0, time.Local), time.Date(2099, 12, 31, 0, 0, 0, 0, time.Local)), nil,
		).AnyTimes()
		standardRegulationRepo := mock_repository.NewMockStandardRegulationInterface(mockCtrl)
		// 例外イベント(official_event_environments)自体の検証は environment_scope_test.go で行う。
		// ここでは期間の組み立てだけを見たいので、環境指定時に引かれても例外なし(nil)を返す。
		officialEventEnvironmentRepo := mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl)
		officialEventEnvironmentRepo.EXPECT().FindAll(gomock.Any()).Return(nil, nil).AnyTimes()
		championshipSeriesRepo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		period, err := StatPeriodFor(
			t.Context(), environmentRepo, officialEventEnvironmentRepo, standardRegulationRepo, championshipSeriesRepo,
			"", "", "", now,
		)

		require.NoError(t, err)
		require.True(t, period.From.IsZero())
		require.True(t, period.To.IsZero())
	})

	t.Run("正常系_environmentIdのみ指定でその環境の期間を返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		environmentRepo := mock_repository.NewMockEnvironmentInterface(mockCtrl)
		// 指定する環境はどれも終了日を過ぎているので「現在の環境か」を問い合わせる。
		// 次の環境が登録済み(=指定した環境は現在の環境ではない)として、終了日で区切らせる。
		environmentRepo.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(
			entity.NewEnvironment("later", "後の環境", time.Date(2099, 1, 1, 0, 0, 0, 0, time.Local), time.Date(2099, 12, 31, 0, 0, 0, 0, time.Local)), nil,
		).AnyTimes()
		standardRegulationRepo := mock_repository.NewMockStandardRegulationInterface(mockCtrl)
		// 例外イベント(official_event_environments)自体の検証は environment_scope_test.go で行う。
		// ここでは期間の組み立てだけを見たいので、環境指定時に引かれても例外なし(nil)を返す。
		officialEventEnvironmentRepo := mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl)
		officialEventEnvironmentRepo.EXPECT().FindAll(gomock.Any()).Return(nil, nil).AnyTimes()
		championshipSeriesRepo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		env := entity.NewEnvironment(
			"sv9a", "熱風のアリーナ",
			time.Date(2025, 3, 14, 0, 0, 0, 0, time.Local),
			time.Date(2025, 4, 17, 0, 0, 0, 0, time.Local),
		)
		environmentRepo.EXPECT().FindById(gomock.Any(), "sv9a").Return(env, nil)

		period, err := StatPeriodFor(
			t.Context(), environmentRepo, officialEventEnvironmentRepo, standardRegulationRepo, championshipSeriesRepo,
			"sv9a", "", "", now,
		)

		require.NoError(t, err)
		require.Equal(t, time.Date(2025, 3, 14, 0, 0, 0, 0, time.Local), period.From)
		require.Equal(t, time.Date(2025, 4, 18, 0, 0, 0, 0, time.Local), period.To)
	})

	t.Run("正常系_season指定時はseasonRangeの期間を返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		environmentRepo := mock_repository.NewMockEnvironmentInterface(mockCtrl)
		// 指定する環境はどれも終了日を過ぎているので「現在の環境か」を問い合わせる。
		// 次の環境が登録済み(=指定した環境は現在の環境ではない)として、終了日で区切らせる。
		environmentRepo.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(
			entity.NewEnvironment("later", "後の環境", time.Date(2099, 1, 1, 0, 0, 0, 0, time.Local), time.Date(2099, 12, 31, 0, 0, 0, 0, time.Local)), nil,
		).AnyTimes()
		standardRegulationRepo := mock_repository.NewMockStandardRegulationInterface(mockCtrl)
		// 例外イベント(official_event_environments)自体の検証は environment_scope_test.go で行う。
		// ここでは期間の組み立てだけを見たいので、環境指定時に引かれても例外なし(nil)を返す。
		officialEventEnvironmentRepo := mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl)
		officialEventEnvironmentRepo.EXPECT().FindAll(gomock.Any()).Return(nil, nil).AnyTimes()
		championshipSeriesRepo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		cs := entity.NewChampionshipSeries(
			"series_2024", "チャンピオンシップシリーズ2024",
			time.Date(2023, 9, 1, 0, 0, 0, 0, time.Local),
			time.Date(2024, 8, 31, 0, 0, 0, 0, time.Local),
		)
		championshipSeriesRepo.EXPECT().FindById(gomock.Any(), "series_2024").Return(cs, nil)

		period, err := StatPeriodFor(
			t.Context(), environmentRepo, officialEventEnvironmentRepo, standardRegulationRepo, championshipSeriesRepo,
			"", "2024", "", now,
		)

		require.NoError(t, err)
		require.Equal(t, time.Date(2023, 9, 1, 0, 0, 0, 0, time.Local), period.From)
		require.Equal(t, time.Date(2024, 9, 1, 0, 0, 0, 0, time.Local), period.To)
	})

	t.Run("正常系_season+regulationは期間の交差を取る", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		environmentRepo := mock_repository.NewMockEnvironmentInterface(mockCtrl)
		// 指定する環境はどれも終了日を過ぎているので「現在の環境か」を問い合わせる。
		// 次の環境が登録済み(=指定した環境は現在の環境ではない)として、終了日で区切らせる。
		environmentRepo.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(
			entity.NewEnvironment("later", "後の環境", time.Date(2099, 1, 1, 0, 0, 0, 0, time.Local), time.Date(2099, 12, 31, 0, 0, 0, 0, time.Local)), nil,
		).AnyTimes()
		standardRegulationRepo := mock_repository.NewMockStandardRegulationInterface(mockCtrl)
		// 例外イベント(official_event_environments)自体の検証は environment_scope_test.go で行う。
		// ここでは期間の組み立てだけを見たいので、環境指定時に引かれても例外なし(nil)を返す。
		officialEventEnvironmentRepo := mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl)
		officialEventEnvironmentRepo.EXPECT().FindAll(gomock.Any()).Return(nil, nil).AnyTimes()
		championshipSeriesRepo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		cs := entity.NewChampionshipSeries(
			"series_2026", "チャンピオンシップシリーズ2026",
			time.Date(2025, 9, 1, 0, 0, 0, 0, time.Local),
			time.Date(2026, 8, 31, 0, 0, 0, 0, time.Local),
		)
		championshipSeriesRepo.EXPECT().FindById(gomock.Any(), "series_2026").Return(cs, nil)

		reg := entity.NewStandardRegulation(
			"GHI", "G・H・I",
			time.Date(2025, 1, 24, 0, 0, 0, 0, time.Local),
			time.Date(2025, 12, 18, 0, 0, 0, 0, time.Local),
		)
		standardRegulationRepo.EXPECT().FindById(gomock.Any(), "GHI").Return(reg, nil)

		period, err := StatPeriodFor(
			t.Context(), environmentRepo, officialEventEnvironmentRepo, standardRegulationRepo, championshipSeriesRepo,
			"", "2026", "GHI", now,
		)

		require.NoError(t, err)
		// season(2025-09-01〜2026-09-01)とregulation(2025-01-24〜2025-12-19)の交差
		require.Equal(t, time.Date(2025, 9, 1, 0, 0, 0, 0, time.Local), period.From)
		require.Equal(t, time.Date(2025, 12, 19, 0, 0, 0, 0, time.Local), period.To)
	})

	t.Run("異常系_environmentIdが見つからなければエラーを返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		environmentRepo := mock_repository.NewMockEnvironmentInterface(mockCtrl)
		// 指定する環境はどれも終了日を過ぎているので「現在の環境か」を問い合わせる。
		// 次の環境が登録済み(=指定した環境は現在の環境ではない)として、終了日で区切らせる。
		environmentRepo.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(
			entity.NewEnvironment("later", "後の環境", time.Date(2099, 1, 1, 0, 0, 0, 0, time.Local), time.Date(2099, 12, 31, 0, 0, 0, 0, time.Local)), nil,
		).AnyTimes()
		standardRegulationRepo := mock_repository.NewMockStandardRegulationInterface(mockCtrl)
		// 例外イベント(official_event_environments)自体の検証は environment_scope_test.go で行う。
		// ここでは期間の組み立てだけを見たいので、環境指定時に引かれても例外なし(nil)を返す。
		officialEventEnvironmentRepo := mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl)
		officialEventEnvironmentRepo.EXPECT().FindAll(gomock.Any()).Return(nil, nil).AnyTimes()
		championshipSeriesRepo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		environmentRepo.EXPECT().FindById(gomock.Any(), "unknown").Return(nil, apperror.ErrRecordNotFound)

		_, err := StatPeriodFor(
			t.Context(), environmentRepo, officialEventEnvironmentRepo, standardRegulationRepo, championshipSeriesRepo,
			"unknown", "", "", now,
		)

		require.Error(t, err)
	})

	t.Run("異常系_regulationIdが見つからなければエラーを返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		environmentRepo := mock_repository.NewMockEnvironmentInterface(mockCtrl)
		// 指定する環境はどれも終了日を過ぎているので「現在の環境か」を問い合わせる。
		// 次の環境が登録済み(=指定した環境は現在の環境ではない)として、終了日で区切らせる。
		environmentRepo.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(
			entity.NewEnvironment("later", "後の環境", time.Date(2099, 1, 1, 0, 0, 0, 0, time.Local), time.Date(2099, 12, 31, 0, 0, 0, 0, time.Local)), nil,
		).AnyTimes()
		standardRegulationRepo := mock_repository.NewMockStandardRegulationInterface(mockCtrl)
		// 例外イベント(official_event_environments)自体の検証は environment_scope_test.go で行う。
		// ここでは期間の組み立てだけを見たいので、環境指定時に引かれても例外なし(nil)を返す。
		officialEventEnvironmentRepo := mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl)
		officialEventEnvironmentRepo.EXPECT().FindAll(gomock.Any()).Return(nil, nil).AnyTimes()
		championshipSeriesRepo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

		standardRegulationRepo.EXPECT().FindById(gomock.Any(), "unknown").Return(nil, apperror.ErrRecordNotFound)

		_, err := StatPeriodFor(
			t.Context(), environmentRepo, officialEventEnvironmentRepo, standardRegulationRepo, championshipSeriesRepo,
			"", "", "unknown", now,
		)

		require.Error(t, err)
	})
}

package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
)

func setup4UserStatUsecase(t *testing.T) (
	*mock_repository.MockUserStatInterface,
	*mock_repository.MockEnvironmentInterface,
	*mock_repository.MockStandardRegulationInterface,
	*mock_repository.MockChampionshipSeriesInterface,
	UserStatInterface,
) {
	mockCtrl := gomock.NewController(t)
	mockUserStatRepo := mock_repository.NewMockUserStatInterface(mockCtrl)
	mockEnvironmentRepo := mock_repository.NewMockEnvironmentInterface(mockCtrl)
	mockOfficialEventEnvironmentRepo := mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl)
	// 環境の例外イベント(official_event_environments)そのものの検証は
	// environment_scope_test.go で行う。ここでは期間の組み立てだけを見たいので、
	// 環境指定時に引かれても例外なし(nil)を返す。
	mockOfficialEventEnvironmentRepo.EXPECT().FindAll(gomock.Any()).Return(nil, nil).AnyTimes()
	mockRegulationRepo := mock_repository.NewMockStandardRegulationInterface(mockCtrl)
	mockSeriesRepo := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)

	// 公式イベントの種類別の内訳は TestUserStatUsecase_OfficialEventTypes で見る。
	// ここでは期間の組み立てだけを見たいので、引かれても内訳なしを返す。
	mockUserStatRepo.EXPECT().FindOfficialEventTypeCounts(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()

	usecase := NewUserStat(mockUserStatRepo, mockEnvironmentRepo, mockOfficialEventEnvironmentRepo, mockRegulationRepo, mockSeriesRepo)

	return mockUserStatRepo, mockEnvironmentRepo, mockRegulationRepo, mockSeriesRepo, usecase
}

func TestUserStatUsecase_GetUserStat(t *testing.T) {
	userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	stat := &entity.UserStat{}

	t.Run("正常系_year_month指定時はその月の期間で集計する", func(t *testing.T) {
		mockUserStatRepo, _, _, _, usecase := setup4UserStatUsecase(t)

		fromDate := time.Date(2026, 6, 1, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)

		mockUserStatRepo.EXPECT().FindUserStat(context.Background(), userId, statPeriodOf(fromDate, toDate), uint(0), false).Return(stat, nil)

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "2026-06", "", "", "", "", 0, false)

		require.NoError(t, err)
		require.Equal(t, stat, ret)
	})

	t.Run("正常系_week指定時はその週(月曜0時〜翌月曜0時)の期間で集計する", func(t *testing.T) {
		mockUserStatRepo, _, _, _, usecase := setup4UserStatUsecase(t)

		// 週内の任意日(水曜)を渡しても、その週の月曜始まりに正規化される
		fromDate := time.Date(2026, 8, 17, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2026, 8, 24, 0, 0, 0, 0, time.Local)

		mockUserStatRepo.EXPECT().FindUserStat(context.Background(), userId, statPeriodOf(fromDate, toDate), uint(0), false).Return(stat, nil)

		ret, err := usecase.GetUserStat(context.Background(), userId, "2026-08-19", "", "", "", "", "", 0, false)

		require.NoError(t, err)
		require.Equal(t, stat, ret)
	})

	t.Run("正常系_weekとyear_monthの両方が指定されたらweekを優先する", func(t *testing.T) {
		mockUserStatRepo, _, _, _, usecase := setup4UserStatUsecase(t)

		fromDate := time.Date(2026, 8, 17, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2026, 8, 24, 0, 0, 0, 0, time.Local)

		mockUserStatRepo.EXPECT().FindUserStat(context.Background(), userId, statPeriodOf(fromDate, toDate), uint(0), false).Return(stat, nil)

		ret, err := usecase.GetUserStat(context.Background(), userId, "2026-08-17", "2026-06", "", "", "", "", 0, false)

		require.NoError(t, err)
		require.Equal(t, stat, ret)
	})

	t.Run("正常系_year指定時はその年(1月1日〜翌年1月1日)の期間で集計する", func(t *testing.T) {
		mockUserStatRepo, _, _, _, usecase := setup4UserStatUsecase(t)

		fromDate := time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local)

		mockUserStatRepo.EXPECT().FindUserStat(context.Background(), userId, statPeriodOf(fromDate, toDate), uint(0), true).Return(stat, nil)

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "", "2026", "", "", "", 0, true)

		require.NoError(t, err)
		require.Equal(t, stat, ret)
	})

	t.Run("正常系_year_monthとyearの両方が指定されたらyear_monthを優先する", func(t *testing.T) {
		mockUserStatRepo, _, _, _, usecase := setup4UserStatUsecase(t)

		fromDate := time.Date(2026, 6, 1, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)

		mockUserStatRepo.EXPECT().FindUserStat(context.Background(), userId, statPeriodOf(fromDate, toDate), uint(0), false).Return(stat, nil)

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "2026-06", "2025", "", "", "", 0, false)

		require.NoError(t, err)
		require.Equal(t, stat, ret)
	})

	t.Run("正常系_yearとseasonの両方が指定されたらyearを優先する(シーズンは引かない)", func(t *testing.T) {
		mockUserStatRepo, _, _, _, usecase := setup4UserStatUsecase(t)

		fromDate := time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local)

		mockUserStatRepo.EXPECT().FindUserStat(context.Background(), userId, statPeriodOf(fromDate, toDate), uint(0), false).Return(stat, nil)

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "", "2026", "", "2027", "", 0, false)

		require.NoError(t, err)
		require.Equal(t, stat, ret)
	})

	t.Run("異常系_yearの形式が不正ならエラーを返す", func(t *testing.T) {
		_, _, _, _, usecase := setup4UserStatUsecase(t)

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "", "26", "", "", "", 0, false)

		require.Error(t, err)
		require.Nil(t, ret)
	})

	t.Run("異常系_weekの形式が不正ならエラーを返す", func(t *testing.T) {
		_, _, _, _, usecase := setup4UserStatUsecase(t)

		ret, err := usecase.GetUserStat(context.Background(), userId, "2026/08/17", "", "", "", "", "", 0, false)

		require.Error(t, err)
		require.Nil(t, ret)
	})

	t.Run("正常系_すべて未指定なら当月の期間で集計する", func(t *testing.T) {
		mockUserStatRepo, _, _, _, usecase := setup4UserStatUsecase(t)

		// 月末の23:59でも「当月」の期間になることを固定時刻で検証する
		overrideTimeNow(t, time.Date(2026, 7, 31, 23, 59, 59, 0, time.Local))

		fromDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2026, 8, 1, 0, 0, 0, 0, time.Local)

		mockUserStatRepo.EXPECT().FindUserStat(context.Background(), userId, statPeriodOf(fromDate, toDate), uint(0), false).Return(stat, nil)

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "", "", "", "", "", 0, false)

		require.NoError(t, err)
		require.Equal(t, stat, ret)
	})

	t.Run("正常系_season指定時はチャンピオンシップシリーズの期間で集計する", func(t *testing.T) {
		mockUserStatRepo, _, _, mockSeriesRepo, usecase := setup4UserStatUsecase(t)

		cs := &entity.ChampionshipSeries{
			ID:       "series_2026",
			FromDate: time.Date(2025, 7, 1, 0, 0, 0, 0, time.Local),
			ToDate:   time.Date(2026, 6, 30, 0, 0, 0, 0, time.Local),
		}

		// seasonにはchampionship_series.idの接頭辞を除いた識別子が渡される
		mockSeriesRepo.EXPECT().FindById(context.Background(), "series_2026").Return(cs, nil)

		fromDate := time.Date(2025, 7, 1, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local) // to_dateの翌日0時がexclusive上限

		mockUserStatRepo.EXPECT().FindUserStat(context.Background(), userId, statPeriodOf(fromDate, toDate), uint(0), false).Return(stat, nil)

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "", "", "", "2026", "", 0, false)

		require.NoError(t, err)
		require.Equal(t, stat, ret)
	})

	t.Run("正常系_environment指定時は環境の期間で集計する", func(t *testing.T) {
		mockUserStatRepo, mockEnvironmentRepo, _, _, usecase := setup4UserStatUsecase(t)
		// 今日を環境の期間内に固定する(終了日を過ぎると「現在の環境か」の問い合わせが増える)
		overrideTimeNow(t, time.Date(2026, 7, 15, 12, 0, 0, 0, time.Local))

		env := entity.NewEnvironment(
			"sv11",
			"ブラックボルト/ホワイトフレア",
			time.Date(2026, 6, 6, 0, 0, 0, 0, time.Local),
			time.Date(2026, 7, 31, 0, 0, 0, 0, time.Local),
		)

		mockEnvironmentRepo.EXPECT().FindById(context.Background(), "sv11").Return(env, nil)

		fromDate := time.Date(2026, 6, 6, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2026, 8, 1, 0, 0, 0, 0, time.Local) // to_dateの翌日0時がexclusive上限

		// 環境以外の条件が無いので、例外イベントを拾い直す範囲(BaseFrom/BaseTo)は無制限のまま。
		mockUserStatRepo.EXPECT().FindUserStat(
			context.Background(),
			userId,
			repository.StatPeriod{From: fromDate, To: toDate},
			uint(0),
			false,
		).Return(stat, nil)

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "", "", "sv11", "", "", 0, false)

		require.NoError(t, err)
		require.Equal(t, stat, ret)
	})

	t.Run("正常系_year_monthとenvironmentの両指定時は期間の交差を取る", func(t *testing.T) {
		mockUserStatRepo, mockEnvironmentRepo, _, _, usecase := setup4UserStatUsecase(t)
		// 今日を環境の期間内に固定する(終了日を過ぎると「現在の環境か」の問い合わせが増える)
		overrideTimeNow(t, time.Date(2026, 7, 15, 12, 0, 0, 0, time.Local))

		// 環境期間: 2026-06-06〜2026-07-31、year_month: 2026-06
		env := entity.NewEnvironment(
			"sv11",
			"ブラックボルト/ホワイトフレア",
			time.Date(2026, 6, 6, 0, 0, 0, 0, time.Local),
			time.Date(2026, 7, 31, 0, 0, 0, 0, time.Local),
		)

		mockEnvironmentRepo.EXPECT().FindById(context.Background(), "sv11").Return(env, nil)

		// 交差: from=環境の開始(6/6)、to=月末翌日(7/1)
		fromDate := time.Date(2026, 6, 6, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)

		// 例外イベントを拾い直す範囲(BaseFrom/BaseTo)は環境以外の条件、つまり year_month の
		// 1ヶ月になる(環境の期間まで広げてしまうと、他の条件との交差が壊れる)。
		mockUserStatRepo.EXPECT().FindUserStat(
			context.Background(),
			userId,
			repository.StatPeriod{
				From:     fromDate,
				To:       toDate,
				BaseFrom: time.Date(2026, 6, 1, 0, 0, 0, 0, time.Local),
				BaseTo:   time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local),
			},
			uint(0),
			false,
		).Return(stat, nil)

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "2026-06", "", "sv11", "", "", 0, false)

		require.NoError(t, err)
		require.Equal(t, stat, ret)
	})

	t.Run("正常系_regulation指定時はレギュレーションの期間で集計する", func(t *testing.T) {
		mockUserStatRepo, _, mockRegulationRepo, _, usecase := setup4UserStatUsecase(t)

		reg := &entity.StandardRegulation{
			ID:       "regulation-g",
			FromDate: time.Date(2026, 1, 24, 0, 0, 0, 0, time.Local),
			ToDate:   time.Date(2027, 1, 22, 0, 0, 0, 0, time.Local),
		}

		mockRegulationRepo.EXPECT().FindById(context.Background(), "regulation-g").Return(reg, nil)

		fromDate := time.Date(2026, 1, 24, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2027, 1, 23, 0, 0, 0, 0, time.Local) // to_dateの翌日0時がexclusive上限

		mockUserStatRepo.EXPECT().FindUserStat(context.Background(), userId, statPeriodOf(fromDate, toDate), uint(0), false).Return(stat, nil)

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "", "", "", "", "regulation-g", 0, false)

		require.NoError(t, err)
		require.Equal(t, stat, ret)
	})

	t.Run("異常系_year_monthの形式が不正ならエラーを返す", func(t *testing.T) {
		_, _, _, _, usecase := setup4UserStatUsecase(t)

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "202606", "", "", "", "", 0, false)

		require.Error(t, err)
		require.Nil(t, ret)
	})

	t.Run("異常系_環境の取得エラーをそのまま返す", func(t *testing.T) {
		_, mockEnvironmentRepo, _, _, usecase := setup4UserStatUsecase(t)

		mockEnvironmentRepo.EXPECT().FindById(context.Background(), "sv11").Return(nil, errors.New(""))

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "", "", "sv11", "", "", 0, false)

		require.Error(t, err)
		require.Nil(t, ret)
	})

	t.Run("異常系_レギュレーションの取得エラーをそのまま返す", func(t *testing.T) {
		_, _, mockRegulationRepo, _, usecase := setup4UserStatUsecase(t)

		mockRegulationRepo.EXPECT().FindById(context.Background(), "regulation-g").Return(nil, errors.New(""))

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "", "", "", "", "regulation-g", 0, false)

		require.Error(t, err)
		require.Nil(t, ret)
	})

	t.Run("異常系_シーズンの取得エラーをそのまま返す", func(t *testing.T) {
		_, _, _, mockSeriesRepo, usecase := setup4UserStatUsecase(t)

		mockSeriesRepo.EXPECT().FindById(context.Background(), "series_2026").Return(nil, errors.New(""))

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "", "", "", "2026", "", 0, false)

		require.Error(t, err)
		require.Nil(t, ret)
	})

	t.Run("異常系_集計リポジトリのエラーをそのまま返す", func(t *testing.T) {
		mockUserStatRepo, _, _, _, usecase := setup4UserStatUsecase(t)

		mockUserStatRepo.EXPECT().FindUserStat(context.Background(), userId, gomock.Any(), uint(0), false).Return(nil, errors.New(""))

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "2026-06", "", "", "", "", 0, false)

		require.Error(t, err)
		require.Nil(t, ret)
	})
}

func TestUserStatUsecase_OfficialEventTypes(t *testing.T) {
	userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	fromDate := time.Date(2026, 6, 1, 0, 0, 0, 0, time.Local)
	toDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)

	setup := func(t *testing.T) (*mock_repository.MockUserStatInterface, UserStatInterface) {
		mockCtrl := gomock.NewController(t)
		mockUserStatRepo := mock_repository.NewMockUserStatInterface(mockCtrl)

		usecase := NewUserStat(
			mockUserStatRepo,
			mock_repository.NewMockEnvironmentInterface(mockCtrl),
			mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl),
			mock_repository.NewMockStandardRegulationInterface(mockCtrl),
			mock_repository.NewMockChampionshipSeriesInterface(mockCtrl),
		)

		return mockUserStatRepo, usecase
	}

	t.Run("正常系_戦績と同じ期間・レギュレーションで内訳を数えて戦績に付ける", func(t *testing.T) {
		mockUserStatRepo, usecase := setup(t)

		types := []*entity.OfficialEventTypeCount{
			{TypeId: 4, Title: "ジムバトル", Count: 3},
			{TypeId: 2, Title: "シティリーグ シーズン1", Count: 1},
		}

		mockUserStatRepo.EXPECT().FindUserStat(context.Background(), userId, statPeriodOf(fromDate, toDate), uint(1), true).Return(&entity.UserStat{OfficialEventCount: 4}, nil)
		// 不戦の除外は対戦の集計にだけ効くので、内訳には渡らない
		mockUserStatRepo.EXPECT().FindOfficialEventTypeCounts(context.Background(), userId, statPeriodOf(fromDate, toDate), uint(1)).Return(types, nil)

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "2026-06", "", "", "", "", 1, true)

		require.NoError(t, err)
		require.Equal(t, 4, ret.OfficialEventCount)
		require.Equal(t, types, ret.OfficialEventTypes)
	})

	t.Run("異常系_内訳の集計エラーをそのまま返す", func(t *testing.T) {
		mockUserStatRepo, usecase := setup(t)

		mockUserStatRepo.EXPECT().FindUserStat(gomock.Any(), userId, gomock.Any(), uint(0), false).Return(&entity.UserStat{OfficialEventCount: 1}, nil)
		mockUserStatRepo.EXPECT().FindOfficialEventTypeCounts(gomock.Any(), userId, gomock.Any(), uint(0)).Return(nil, errors.New(""))

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "2026-06", "", "", "", "", 0, false)

		require.Error(t, err)
		require.Nil(t, ret)
	})

	t.Run("正常系_公式イベントが0件なら内訳を問い合わせず空で返す", func(t *testing.T) {
		mockUserStatRepo, usecase := setup(t)

		// FindOfficialEventTypeCounts の EXPECT が無いので、呼ばれれば失敗する
		mockUserStatRepo.EXPECT().FindUserStat(gomock.Any(), userId, gomock.Any(), uint(0), false).Return(&entity.UserStat{TonamelEventCount: 2}, nil)

		ret, err := usecase.GetUserStat(context.Background(), userId, "", "2026-06", "", "", "", "", 0, false)

		require.NoError(t, err)
		require.NotNil(t, ret.OfficialEventTypes)
		require.Empty(t, ret.OfficialEventTypes)
	})
}

package usecase

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
)

func TestBuildStatPeriod(t *testing.T) {
	// 今日を m6 の期間内に固定する。終了日を過ぎた環境だけは「現在の環境か」を問い合わせる
	// ため、実際の日付のままだと下のケースの前提(問い合わせない)が日付で変わってしまう。
	// 終了日を過ぎたときの振る舞いは TestBuildStatPeriodAfterToDate で見る。
	overrideTimeNow(t, time.Date(2026, 8, 15, 12, 0, 0, 0, time.Local))

	// チャンピオンズリーグ2027横浜(2026-09-20〜22)は m6a(09-16〜)の期間に開催されるが、
	// カードプールは m6(ストームエメラルダ)まで、という実際のケースを模した値。
	m6 := entity.NewEnvironment(
		"m6", "ストームエメラルダ",
		time.Date(2026, 7, 31, 0, 0, 0, 0, time.Local),
		time.Date(2026, 9, 15, 0, 0, 0, 0, time.Local),
	)
	clYokohama := []uint{1113193, 1113194}
	// 例外テーブルの全件(CL2027横浜の2件だけが m6 として登録されている状態)
	overrides := map[uint]string{1113193: "m6", 1113194: "m6"}

	t.Run("正常系_環境未指定なら渡された期間をそのまま使う", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		environmentRepo := mock_repository.NewMockEnvironmentInterface(mockCtrl)
		officialEventEnvironmentRepo := mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl)

		from := time.Date(2026, 9, 1, 0, 0, 0, 0, time.Local)
		to := time.Date(2026, 10, 1, 0, 0, 0, 0, time.Local)

		period, err := buildStatPeriod(t.Context(), environmentRepo, officialEventEnvironmentRepo, "", from, to)

		require.NoError(t, err)
		require.Equal(t, statPeriodOf(from, to), period)
	})

	t.Run("正常系_環境指定時は期間と例外イベントを持たせる", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		environmentRepo := mock_repository.NewMockEnvironmentInterface(mockCtrl)
		officialEventEnvironmentRepo := mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl)

		environmentRepo.EXPECT().FindById(gomock.Any(), "m6").Return(m6, nil)
		officialEventEnvironmentRepo.EXPECT().FindAll(gomock.Any()).Return(overrides, nil)

		period, err := buildStatPeriod(t.Context(), environmentRepo, officialEventEnvironmentRepo, "m6", time.Time{}, time.Time{})

		require.NoError(t, err)
		// to_dateの翌日0時がexclusive上限
		require.Equal(t, time.Date(2026, 7, 31, 0, 0, 0, 0, time.Local), period.From)
		require.Equal(t, time.Date(2026, 9, 16, 0, 0, 0, 0, time.Local), period.To)
		// 環境以外の条件が無いので、例外イベントを拾い直す範囲は無制限のまま。
		// ここに環境の期間を入れてしまうと、期間外の例外イベントを二度と拾えなくなる。
		require.True(t, period.BaseFrom.IsZero())
		require.True(t, period.BaseTo.IsZero())
		// 環境の期間外(9/20〜22)に開催されるが、m6として集計する
		require.Equal(t, clYokohama, period.IncludeOfficialEventIds)
		// m6として登録されたイベントを除外してはいけない
		require.Empty(t, period.ExcludeOfficialEventIds)
	})

	// 別の環境(m6a)を見るときは、同じイベントが逆に除外側へ回る。
	t.Run("正常系_他の環境に登録されたイベントは除外側に入る", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		environmentRepo := mock_repository.NewMockEnvironmentInterface(mockCtrl)
		officialEventEnvironmentRepo := mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl)

		m6a := entity.NewEnvironment(
			"m6a", "30th CELEBRATION",
			time.Date(2026, 9, 16, 0, 0, 0, 0, time.Local),
			time.Date(2026, 11, 26, 0, 0, 0, 0, time.Local),
		)

		environmentRepo.EXPECT().FindById(gomock.Any(), "m6a").Return(m6a, nil)
		officialEventEnvironmentRepo.EXPECT().FindAll(gomock.Any()).Return(overrides, nil)

		period, err := buildStatPeriod(t.Context(), environmentRepo, officialEventEnvironmentRepo, "m6a", time.Time{}, time.Time{})

		require.NoError(t, err)
		require.Empty(t, period.IncludeOfficialEventIds)
		// 開催日は m6a の期間内だが、m6として登録されているので集計から外す
		require.Equal(t, clYokohama, period.ExcludeOfficialEventIds)
	})

	// 環境と他の条件は交差を取る仕様なので、例外イベントを拾い直す範囲(BaseFrom/BaseTo)は
	// 環境の期間で広げてはいけない。
	t.Run("正常系_他の条件と併用時は交差を取りBaseは他の条件のまま", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		environmentRepo := mock_repository.NewMockEnvironmentInterface(mockCtrl)
		officialEventEnvironmentRepo := mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl)

		environmentRepo.EXPECT().FindById(gomock.Any(), "m6").Return(m6, nil)
		officialEventEnvironmentRepo.EXPECT().FindAll(gomock.Any()).Return(overrides, nil)

		// year_month=2026-09 相当
		baseFrom := time.Date(2026, 9, 1, 0, 0, 0, 0, time.Local)
		baseTo := time.Date(2026, 10, 1, 0, 0, 0, 0, time.Local)

		period, err := buildStatPeriod(t.Context(), environmentRepo, officialEventEnvironmentRepo, "m6", baseFrom, baseTo)

		require.NoError(t, err)
		// 交差: from=月初(9/1)、to=環境の終端翌日(9/16)
		require.Equal(t, baseFrom, period.From)
		require.Equal(t, time.Date(2026, 9, 16, 0, 0, 0, 0, time.Local), period.To)
		require.Equal(t, baseFrom, period.BaseFrom)
		require.Equal(t, baseTo, period.BaseTo)
	})

	// 例外テーブルが引けないまま期間だけで集計すると、環境の数字が黙ってズレる。
	t.Run("異常系_例外テーブルの取得に失敗したらエラーを返す", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		environmentRepo := mock_repository.NewMockEnvironmentInterface(mockCtrl)
		officialEventEnvironmentRepo := mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl)

		environmentRepo.EXPECT().FindById(gomock.Any(), "m6").Return(m6, nil)
		officialEventEnvironmentRepo.EXPECT().FindAll(gomock.Any()).Return(nil, errors.New("db error"))

		period, err := buildStatPeriod(t.Context(), environmentRepo, officialEventEnvironmentRepo, "m6", time.Time{}, time.Time{})

		require.Error(t, err)
		require.Equal(t, repository.StatPeriod{}, period)
	})
}

// 環境テーブルは次の環境が登録されるまで更新されないことがある。今日が終了日を過ぎていても、
// その環境が現在の環境(開始日が最新)なら終了日で区切らない。環境の判定(FindByDate)では
// この環境になる記録が、統計から外れないようにするため。
func TestBuildStatPeriodAfterToDate(t *testing.T) {
	m6a := entity.NewEnvironment(
		"m6a", "30th CELEBRATION",
		time.Date(2026, 9, 16, 0, 0, 0, 0, time.Local),
		time.Date(2026, 11, 26, 0, 0, 0, 0, time.Local),
	)
	m7 := entity.NewEnvironment(
		"m7", "次の環境",
		time.Date(2026, 11, 27, 0, 0, 0, 0, time.Local),
		time.Date(2027, 2, 18, 0, 0, 0, 0, time.Local),
	)
	// m6a の終了日(11/26)を過ぎた日
	overrideTimeNow(t, time.Date(2026, 11, 29, 12, 0, 0, 0, time.Local))

	setup := func(t *testing.T) (*mock_repository.MockEnvironmentInterface, *mock_repository.MockOfficialEventEnvironmentInterface) {
		mockCtrl := gomock.NewController(t)
		environmentRepo := mock_repository.NewMockEnvironmentInterface(mockCtrl)
		officialEventEnvironmentRepo := mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl)
		environmentRepo.EXPECT().FindById(gomock.Any(), "m6a").Return(m6a, nil)
		return environmentRepo, officialEventEnvironmentRepo
	}

	t.Run("正常系_次の環境が未登録なら終了日で区切らない", func(t *testing.T) {
		environmentRepo, officialEventEnvironmentRepo := setup(t)
		environmentRepo.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(m6a, nil)
		officialEventEnvironmentRepo.EXPECT().FindAll(gomock.Any()).Return(map[uint]string{}, nil)

		period, err := buildStatPeriod(t.Context(), environmentRepo, officialEventEnvironmentRepo, "m6a", time.Time{}, time.Time{})

		require.NoError(t, err)
		require.Equal(t, time.Date(2026, 9, 16, 0, 0, 0, 0, time.Local), period.From)
		require.True(t, period.To.IsZero(), "上限は付けない")
	})

	t.Run("正常系_次の環境が未登録なら他の条件の上限だけが残る", func(t *testing.T) {
		environmentRepo, officialEventEnvironmentRepo := setup(t)
		environmentRepo.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(m6a, nil)
		officialEventEnvironmentRepo.EXPECT().FindAll(gomock.Any()).Return(map[uint]string{}, nil)

		// year_month=2026-11 相当
		baseFrom := time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)
		baseTo := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)

		period, err := buildStatPeriod(t.Context(), environmentRepo, officialEventEnvironmentRepo, "m6a", baseFrom, baseTo)

		require.NoError(t, err)
		require.Equal(t, baseFrom, period.From)
		require.Equal(t, baseTo, period.To, "11/27 以降も含む")
	})

	t.Run("正常系_次の環境が登録済みなら従来どおり終了日の翌日で区切る", func(t *testing.T) {
		environmentRepo, officialEventEnvironmentRepo := setup(t)
		environmentRepo.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(m7, nil)
		officialEventEnvironmentRepo.EXPECT().FindAll(gomock.Any()).Return(map[uint]string{}, nil)

		period, err := buildStatPeriod(t.Context(), environmentRepo, officialEventEnvironmentRepo, "m6a", time.Time{}, time.Time{})

		require.NoError(t, err)
		require.Equal(t, time.Date(2026, 11, 27, 0, 0, 0, 0, time.Local), period.To)
	})

	t.Run("異常系_現在の環境の取得に失敗したらエラーを返す", func(t *testing.T) {
		environmentRepo, officialEventEnvironmentRepo := setup(t)
		environmentRepo.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(nil, errors.New("db error"))

		period, err := buildStatPeriod(t.Context(), environmentRepo, officialEventEnvironmentRepo, "m6a", time.Time{}, time.Time{})

		require.Error(t, err)
		require.Equal(t, repository.StatPeriod{}, period)
	})
}

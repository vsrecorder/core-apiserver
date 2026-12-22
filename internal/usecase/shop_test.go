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

func setup4TestShopUsecase(t *testing.T) (ShopInterface, *mock_repository.MockShopInterface) {
	usecase, mockRepository, _ := setup4TestShopUsecaseWithEvents(t)

	return usecase, mockRepository
}

func setup4TestShopUsecaseWithEvents(t *testing.T) (
	ShopInterface,
	*mock_repository.MockShopInterface,
	*mock_repository.MockOfficialEventInterface,
) {
	mockCtrl := gomock.NewController(t)
	mockRepository := mock_repository.NewMockShopInterface(mockCtrl)
	mockOfficialEventRepository := mock_repository.NewMockOfficialEventInterface(mockCtrl)

	return NewShop(mockRepository, mockOfficialEventRepository), mockRepository, mockOfficialEventRepository
}

func TestShopUsecase(t *testing.T) {
	t.Run("Find", func(t *testing.T) {
		t.Run("正常系_limit未指定なら既定件数で引く", func(t *testing.T) {
			usecase, mockRepository := setup4TestShopUsecase(t)

			mockRepository.EXPECT().Find(
				context.Background(), "町田", ShopSearchDefaultLimit,
			).Return([]*entity.Shop{}, nil)

			_, err := usecase.Find(context.Background(), "町田", 0)

			require.NoError(t, err)
		})

		t.Run("正常系_limitが上限を超えていれば上限まで切り詰める", func(t *testing.T) {
			usecase, mockRepository := setup4TestShopUsecase(t)

			mockRepository.EXPECT().Find(
				context.Background(), "カードショップ", ShopSearchMaxLimit,
			).Return([]*entity.Shop{}, nil)

			_, err := usecase.Find(context.Background(), "カードショップ", ShopSearchMaxLimit+1000)

			require.NoError(t, err)
		})

		t.Run("正常系_指定した条件をそのままリポジトリへ渡す", func(t *testing.T) {
			usecase, mockRepository := setup4TestShopUsecase(t)

			shops := []*entity.Shop{newTestShop(10317)}
			mockRepository.EXPECT().Find(
				context.Background(), "カードショップ", 20,
			).Return(shops, nil)

			ret, err := usecase.Find(context.Background(), "カードショップ", 20)

			require.NoError(t, err)
			require.Len(t, ret, 1)
			require.Equal(t, uint(10317), ret[0].ID)
		})
	})

	t.Run("FindOfficialEvents", func(t *testing.T) {
		startDate := time.Date(2026, 12, 22, 0, 0, 0, 0, time.Local)
		endDate := time.Date(2027, 1, 4, 0, 0, 0, 0, time.Local)

		t.Run("正常系_店舗と、その店舗の期間内のイベントを返す", func(t *testing.T) {
			usecase, mockRepository, mockOfficialEventRepository := setup4TestShopUsecaseWithEvents(t)

			mockRepository.EXPECT().FindById(context.Background(), uint(10317)).Return(newTestShop(10317), nil)
			mockOfficialEventRepository.EXPECT().FindByShopIds(
				context.Background(), []uint{10317}, startDate, endDate,
			).Return([]*entity.OfficialEvent{{ID: 606466, ShopId: 10317}}, nil)

			shop, events, err := usecase.FindOfficialEvents(context.Background(), 10317, startDate, endDate)

			require.NoError(t, err)
			require.Equal(t, uint(10317), shop.ID)
			require.Len(t, events, 1)
			require.Equal(t, uint(606466), events[0].ID)
		})

		t.Run("異常系_店舗が無ければイベントを引かずに ErrRecordNotFound を返す", func(t *testing.T) {
			usecase, mockRepository, _ := setup4TestShopUsecaseWithEvents(t)

			// FindByShopIds の EXPECT を置かないので、呼ばれたらテストが落ちる
			mockRepository.EXPECT().FindById(context.Background(), uint(1)).Return(nil, apperror.ErrRecordNotFound)

			_, _, err := usecase.FindOfficialEvents(context.Background(), 1, startDate, endDate)

			require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		})

		t.Run("異常系_イベントの取得に失敗したらエラーを返す", func(t *testing.T) {
			usecase, mockRepository, mockOfficialEventRepository := setup4TestShopUsecaseWithEvents(t)

			mockRepository.EXPECT().FindById(context.Background(), uint(10317)).Return(newTestShop(10317), nil)
			mockOfficialEventRepository.EXPECT().FindByShopIds(
				context.Background(), []uint{10317}, startDate, endDate,
			).Return(nil, errors.New("db error"))

			_, _, err := usecase.FindOfficialEvents(context.Background(), 10317, startDate, endDate)

			require.Error(t, err)
		})
	})
}

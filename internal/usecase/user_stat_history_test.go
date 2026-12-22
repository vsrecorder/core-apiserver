package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
)

func TestUserStatHistoryUsecase(t *testing.T) {
	mockCtrl := gomock.NewController(t)
	mockRepository := mock_repository.NewMockUserStatHistoryInterface(mockCtrl)
	mockChampionshipSeriesRepository := mock_repository.NewMockChampionshipSeriesInterface(mockCtrl)
	usecase := NewUserStatHistory(mockRepository, mockChampionshipSeriesRepository)

	for scenario, fn := range map[string]func(
		t *testing.T,
		mockRepository *mock_repository.MockUserStatHistoryInterface,
		usecase UserStatHistoryInterface,
	){
		"GetUserStatHistory": test_UserStatHistoryUsecase_GetUserStatHistory,
	} {
		t.Run(scenario, func(t *testing.T) {
			fn(t, mockRepository, usecase)
		})
	}
}

func test_UserStatHistoryUsecase_GetUserStatHistory(t *testing.T, mockRepository *mock_repository.MockUserStatHistoryInterface, usecase UserStatHistoryInterface) {
	t.Run("正常系_deck_id指定時はそのままrepositoryに渡される", func(t *testing.T) {
		userId := "user-01"
		period := "3months"
		season := ""
		deckId := "deck-01"

		history := []*entity.UserStatMonthly{
			entity.NewUserStatMonthly("2026-06", 10, 6, 4, 0.6),
		}

		mockRepository.EXPECT().
			FindUserStatHistory(context.Background(), userId, gomock.Any(), gomock.Any(), deckId, uint(0), false).
			Return(history, nil)

		ret, err := usecase.GetUserStatHistory(context.Background(), userId, period, season, "", deckId, 0, false)

		require.NoError(t, err)
		require.Equal(t, history, ret)
	})

	t.Run("正常系_deck_id未指定でも空文字のまま渡される", func(t *testing.T) {
		userId := "user-02"
		period := "6months"
		season := ""
		deckId := ""

		mockRepository.EXPECT().
			FindUserStatHistory(context.Background(), userId, gomock.Any(), gomock.Any(), deckId, uint(0), false).
			Return([]*entity.UserStatMonthly{}, nil)

		ret, err := usecase.GetUserStatHistory(context.Background(), userId, period, season, "", deckId, 0, false)

		require.NoError(t, err)
		require.Empty(t, ret)
	})

	t.Run("正常系_period=yearは指定した年の1月〜12月を引く", func(t *testing.T) {
		userId := "user-03"

		history := []*entity.UserStatMonthly{
			entity.NewUserStatMonthly("2025-03", 10, 6, 4, 0.6),
		}

		fromDate := time.Date(2025, 1, 1, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local)

		mockRepository.EXPECT().
			FindUserStatHistory(context.Background(), userId, fromDate, toDate, "", uint(0), true).
			Return(history, nil)

		ret, err := usecase.GetUserStatHistory(context.Background(), userId, "year", "", "2025", "", 0, true)

		require.NoError(t, err)
		require.Equal(t, history, ret)
	})

	t.Run("正常系_period=yearでyear未指定なら今年を引く", func(t *testing.T) {
		userId := "user-04"

		now := time.Now().Local()
		fromDate := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, time.Local)
		toDate := time.Date(now.Year()+1, 1, 1, 0, 0, 0, 0, time.Local)

		mockRepository.EXPECT().
			FindUserStatHistory(context.Background(), userId, fromDate, toDate, "", uint(0), false).
			Return([]*entity.UserStatMonthly{}, nil)

		ret, err := usecase.GetUserStatHistory(context.Background(), userId, "year", "", "", "", 0, false)

		require.NoError(t, err)
		require.Empty(t, ret)
	})
}

func TestUserStatHistoryUsecase_GetUserStatHighlights(t *testing.T) {
	userId := "user-01"

	setup := func(t *testing.T) (*mock_repository.MockUserStatHistoryInterface, UserStatHistoryInterface) {
		mockCtrl := gomock.NewController(t)
		mockRepository := mock_repository.NewMockUserStatHistoryInterface(mockCtrl)
		return mockRepository, NewUserStatHistory(mockRepository, mock_repository.NewMockChampionshipSeriesInterface(mockCtrl))
	}

	t.Run("正常系_暦年の1月1日から翌年1月1日までの対戦でハイライトを数える", func(t *testing.T) {
		mockRepository, usecase := setup(t)

		fromDate := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.Local)

		mockRepository.EXPECT().
			FindUserStatMatchResults(context.Background(), userId, fromDate, toDate, true).
			Return([]*entity.UserStatMatchResult{
				{EventDate: "2026-07-19", Victory: true},
				{EventDate: "2026-07-19", Victory: true},
				{EventDate: "2026-07-20"},
			}, nil)

		ret, err := usecase.GetUserStatHighlights(context.Background(), userId, "2026", true)

		require.NoError(t, err)
		require.Equal(t, &entity.UserStatWinStreak{Count: 2, FromDate: "2026-07-19", ToDate: "2026-07-19"}, ret.LongestWinStreak)
		require.Equal(t, &entity.UserStatBusiestDay{Date: "2026-07-19", TotalMatches: 2, Wins: 2}, ret.BusiestDay)
	})

	t.Run("正常系_year未指定なら今年で数える", func(t *testing.T) {
		mockRepository, usecase := setup(t)

		thisYear := time.Now().Local().Year()
		fromDate := time.Date(thisYear, time.January, 1, 0, 0, 0, 0, time.Local)

		mockRepository.EXPECT().
			FindUserStatMatchResults(context.Background(), userId, fromDate, fromDate.AddDate(1, 0, 0), false).
			Return(nil, nil)

		ret, err := usecase.GetUserStatHighlights(context.Background(), userId, "", false)

		require.NoError(t, err)
		require.Nil(t, ret.LongestWinStreak)
		require.Nil(t, ret.BusiestDay)
	})

	t.Run("異常系_yearの形式が不正ならrepositoryを呼ばずにエラーを返す", func(t *testing.T) {
		_, usecase := setup(t)

		_, err := usecase.GetUserStatHighlights(context.Background(), userId, "26", false)

		require.Error(t, err)
	})

	t.Run("異常系_repositoryのエラーをそのまま返す", func(t *testing.T) {
		mockRepository, usecase := setup(t)

		mockRepository.EXPECT().
			FindUserStatMatchResults(context.Background(), userId, gomock.Any(), gomock.Any(), false).
			Return(nil, errors.New("db error"))

		_, err := usecase.GetUserStatHighlights(context.Background(), userId, "2026", false)

		require.Error(t, err)
	})
}

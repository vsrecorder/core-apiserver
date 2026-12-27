package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_usecase"
)

func setup4TestCityleagueResultController(t *testing.T, r *gin.Engine) (
	*CityleagueResult,
	*mock_usecase.MockCityleagueResultInterface,
) {
	mockCtrl := gomock.NewController(t)
	mockUsecase := mock_usecase.NewMockCityleagueResultInterface(mockCtrl)

	c := NewCityleagueResult(r, mockUsecase)
	c.RegisterRoute("")

	return c, mockUsecase
}

func TestCityleagueResultController(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for scenario, fn := range map[string]func(t *testing.T){
		"GetEvents":  test_CityleagueResultController_GetEvents,
		"GetWinners": test_CityleagueResultController_GetWinners,
		"GetByTerm":  test_CityleagueResultController_GetByTerm,
	} {
		t.Run(scenario, func(t *testing.T) {
			fn(t)
		})
	}
}

func test_CityleagueResultController_GetEvents(t *testing.T) {
	r := gin.Default()
	_, mockUsecase := setup4TestCityleagueResultController(t, r)

	eventDate, err := time.Parse(DateLayout, "2026-04-30")
	require.NoError(t, err)

	t.Run("正常系_クエリパラメータ無しの場合は全リーグ・全期間が対象になる", func(t *testing.T) {
		cityleagueResultEvents := []*entity.CityleagueResultEvent{
			{OfficialEventId: uint(952749), LeagueType: uint(1), EventDate: eventDate, ShopName: "GIRAFULL京都店", PrefectureName: "京都府"},
			{OfficialEventId: uint(952750), LeagueType: uint(2), EventDate: eventDate},
		}

		mockUsecase.EXPECT().FindEvents(
			gomock.Any(),
			uint(0),
			time.Time{},
			time.Time{},
		).Return(cityleagueResultEvents, nil)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, "/cityleague_results/events", nil)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)

		var res dto.CityleagueResultGetEventsResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, 2, res.Count)
		require.Len(t, res.Events, 2)
		require.Equal(t, uint(952749), res.Events[0].OfficialEventId)
		require.Equal(t, uint(1), res.Events[0].LeagueType)
		require.Equal(t, "GIRAFULL京都店", res.Events[0].ShopName)
		require.Equal(t, "京都府", res.Events[0].PrefectureName)
		// 会場の分からないイベントには、項目ごと付けない
		require.Equal(t, 1, strings.Count(w.Body.String(), "shop_name"))
		require.Equal(t, 1, strings.Count(w.Body.String(), "prefecture_name"))
		require.Equal(t, uint(952750), res.Events[1].OfficialEventId)

		// 入賞者を含めないことがこのエンドポイントの目的なので、応答に results が現れないことを確かめる
		require.NotContains(t, w.Body.String(), "player_id")
		require.NotContains(t, w.Body.String(), "deck_code")
	})

	t.Run("正常系_league_typeと期間で絞り込める", func(t *testing.T) {
		// helper のクエリパースは日付をローカルタイム（JST）として解釈するため、期待値もそれに合わせる
		fromDate := time.Date(2026, 4, 1, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2026, 4, 30, 0, 0, 0, 0, time.Local)

		cityleagueResultEvents := []*entity.CityleagueResultEvent{
			{OfficialEventId: uint(952749), LeagueType: uint(1), EventDate: eventDate},
		}

		mockUsecase.EXPECT().FindEvents(
			gomock.Any(),
			uint(1),
			fromDate,
			toDate,
		).Return(cityleagueResultEvents, nil)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(
			http.MethodGet,
			"/cityleague_results/events?league_type=1&from_date=2026-04-01&to_date=2026-04-30",
			nil,
		)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)

		var res dto.CityleagueResultGetEventsResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, 1, res.Count)
		require.Len(t, res.Events, 1)
		require.Equal(t, uint(952749), res.Events[0].OfficialEventId)
	})

	t.Run("異常系_from_dateのみ指定した場合は400を返す", func(t *testing.T) {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(
			http.MethodGet,
			"/cityleague_results/events?from_date=2026-04-01",
			nil,
		)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("異常系_from_dateがto_dateより後の場合は400を返す", func(t *testing.T) {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(
			http.MethodGet,
			"/cityleague_results/events?from_date=2026-04-30&to_date=2026-04-01",
			nil,
		)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("異常系_ユースケースがエラーを返した場合は500を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindEvents(
			gomock.Any(),
			uint(0),
			time.Time{},
			time.Time{},
		).Return(nil, errors.New("unexpected error"))

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, "/cityleague_results/events", nil)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

// 期間内のイベントの優勝者だけを返す。期間は必須で、幅に上限がある。
func test_CityleagueResultController_GetWinners(t *testing.T) {
	r := gin.Default()
	_, mockUsecase := setup4TestCityleagueResultController(t, r)

	// helper のクエリパースは日付をローカルタイム（JST）として解釈するため、期待値もそれに合わせる
	fromDate := time.Date(2026, 12, 5, 0, 0, 0, 0, time.Local)
	toDate := time.Date(2027, 1, 17, 0, 0, 0, 0, time.Local)

	t.Run("正常系_期間内の優勝者を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindWinners(
			gomock.Any(),
			uint(0),
			fromDate,
			toDate,
		).Return([]*entity.CityleagueResultWinner{
			entity.NewCityleagueResultWinner(uint(1170115), "2027s2", "ソラ", "kVVFvV-Vn0Idc-fvvFwk"),
			// 名前の取り込みが遅れているプレイヤーは、名前が空のまま返す
			entity.NewCityleagueResultWinner(uint(1170116), "2027s2", "", "QnQgLn-2nEdSg-nHLQnL"),
		}, nil)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(
			http.MethodGet,
			"/cityleague_results/winners?from_date=2026-12-05&to_date=2027-01-17",
			nil,
		)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)

		var res dto.CityleagueResultGetWinnersResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, 2, res.Count)
		require.Len(t, res.Winners, 2)
		require.Equal(t, uint(1170115), res.Winners[0].OfficialEventId)
		require.Equal(t, "2027s2", res.Winners[0].CityleagueScheduleId)
		require.Equal(t, "ソラ", res.Winners[0].PlayerName)
		require.Equal(t, "kVVFvV-Vn0Idc-fvvFwk", res.Winners[0].DeckCode)
		require.Equal(t, "", res.Winners[1].PlayerName)

		// プレイヤーID は返さない(名前だけで足りる)
		require.NotContains(t, w.Body.String(), "player_id")
	})

	t.Run("正常系_league_typeで絞り込める", func(t *testing.T) {
		mockUsecase.EXPECT().FindWinners(
			gomock.Any(),
			uint(1),
			fromDate,
			toDate,
		).Return([]*entity.CityleagueResultWinner{}, nil)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(
			http.MethodGet,
			"/cityleague_results/winners?league_type=1&from_date=2026-12-05&to_date=2027-01-17",
			nil,
		)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		// 該当が無いときは null ではなく空の配列で返す
		require.JSONEq(t, `{"count":0,"winners":[]}`, w.Body.String())
	})

	// gomock は期待していない呼び出しでテストを落とす。EXPECT を置かないことで「届かない」を確かめる
	t.Run("異常系_期間未指定は400を返し、ユースケースを呼ばない", func(t *testing.T) {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, "/cityleague_results/winners", nil)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("異常系_全期間の指定は400を返し、ユースケースを呼ばない", func(t *testing.T) {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(
			http.MethodGet,
			"/cityleague_results/winners?from_date=2015-01-01&to_date=2030-01-01",
			nil,
		)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("異常系_ユースケースがエラーを返した場合は500を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindWinners(
			gomock.Any(),
			uint(0),
			fromDate,
			toDate,
		).Return(nil, errors.New("unexpected error"))

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(
			http.MethodGet,
			"/cityleague_results/winners?from_date=2026-12-05&to_date=2027-01-17",
			nil,
		)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

// 期間で引く結果(入賞者つき)は、期間幅に上限がある。
// 経路全体(検証 → ハンドラ)で、上限を超えた要求がユースケースまで届かないことを確かめる。
func test_CityleagueResultController_GetByTerm(t *testing.T) {
	r := gin.Default()
	_, mockUsecase := setup4TestCityleagueResultController(t, r)

	t.Run("正常系_上限内の期間はユースケースへ渡す", func(t *testing.T) {
		fromDate := time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)
		toDate := time.Date(2026, 11, 14, 0, 0, 0, 0, time.Local)

		mockUsecase.EXPECT().FindByTerm(
			gomock.Any(),
			uint(1),
			fromDate,
			toDate,
		).Return([]*entity.CityleagueResult{
			entity.NewCityleagueResult("01KZNTTDTF88D814T7GQHGYNS1", uint(952749), uint(1), fromDate, nil),
		}, nil)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(
			http.MethodGet,
			"/cityleague_results?league_type=1&from_date=2026-11-01&to_date=2026-11-14",
			nil,
		)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
	})

	// gomock は期待していない呼び出しでテストを落とす。EXPECT を置かないことで「届かない」を確かめる
	t.Run("異常系_全期間の指定は400を返し、ユースケースを呼ばない", func(t *testing.T) {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(
			http.MethodGet,
			"/cityleague_results?from_date=2015-01-01&to_date=2030-01-01",
			nil,
		)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("異常系_上限を1日超える指定は400を返し、ユースケースを呼ばない", func(t *testing.T) {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(
			http.MethodGet,
			"/cityleague_results?league_type=1&from_date=2026-10-01&to_date=2026-11-02",
			nil,
		)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})
}

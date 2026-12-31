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
	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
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
		"GetEvents":     test_CityleagueResultController_GetEvents,
		"GetWinners":    test_CityleagueResultController_GetWinners,
		"GetShops":      test_CityleagueResultController_GetShops,
		"GetShopEvents": test_CityleagueResultController_GetShopEvents,
		"GetByTerm":     test_CityleagueResultController_GetByTerm,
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

	// イベントIDを並べたときは、期間ではなくそのイベントの優勝者を引く(FindWinners は呼ばない)
	t.Run("正常系_イベントIDで引いた優勝者を同じ形で返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindWinnersByOfficialEventIds(
			gomock.Any(),
			[]uint{1170116, 1170115, 952760},
		).Return([]*entity.CityleagueResultWinner{
			entity.NewCityleagueResultWinner(uint(1170115), "2027s2", "ソラ", "kVVFvV-Vn0Idc-fvvFwk"),
			entity.NewCityleagueResultWinner(uint(1170116), "2027s2", "", "QnQgLn-2nEdSg-nHLQnL"),
		}, nil)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(
			http.MethodGet,
			"/cityleague_results/winners?official_event_ids=1170116,1170115,952760",
			nil,
		)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.JSONEq(t, `{"count":2,"winners":[
			{"official_event_id":1170115,"cityleague_schedule_id":"2027s2","player_name":"ソラ","deck_code":"kVVFvV-Vn0Idc-fvvFwk"},
			{"official_event_id":1170116,"cityleague_schedule_id":"2027s2","player_name":"","deck_code":"QnQgLn-2nEdSg-nHLQnL"}
		]}`, w.Body.String())
	})

	t.Run("正常系_イベントIDで引いて該当が無ければ空の配列を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindWinnersByOfficialEventIds(
			gomock.Any(),
			[]uint{999},
		).Return([]*entity.CityleagueResultWinner{}, nil)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, "/cityleague_results/winners?official_event_ids=999", nil)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.JSONEq(t, `{"count":0,"winners":[]}`, w.Body.String())
	})

	t.Run("異常系_イベントIDと期間を同時に指定したら400を返し、ユースケースを呼ばない", func(t *testing.T) {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(
			http.MethodGet,
			"/cityleague_results/winners?official_event_ids=1170115&from_date=2026-12-05&to_date=2027-01-17",
			nil,
		)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("異常系_イベントIDで引いてユースケースがエラーを返した場合は500を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindWinnersByOfficialEventIds(
			gomock.Any(),
			[]uint{1170115},
		).Return(nil, errors.New("unexpected error"))

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, "/cityleague_results/winners?official_event_ids=1170115", nil)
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

// 結果のあるイベントを開催した店舗を、件数と開催日の幅つきで返す。
func test_CityleagueResultController_GetShops(t *testing.T) {
	r := gin.Default()
	_, mockUsecase := setup4TestCityleagueResultController(t, r)

	firstDate := time.Date(2022, 10, 13, 0, 0, 0, 0, time.Local)
	lastDate := time.Date(2026, 12, 24, 0, 0, 0, 0, time.Local)

	t.Run("正常系_店舗の一覧を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindShops(gomock.Any()).Return([]*entity.CityleagueResultShop{
			entity.NewCityleagueResultShop(
				uint(10377), "秋葉原チェルモ", uint(13), "東京都", "台東区上野6-3-15", "http://example.com/",
				"秋葉原チェルモ", "東京都台東区上野6-3-15", true, 160, firstDate, lastDate,
			),
		}, nil)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, "/cityleague_results/shops", nil)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)

		var res dto.CityleagueResultGetShopsResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, 1, res.Count)
		require.Len(t, res.Shops, 1)
		require.Equal(t, uint(10377), res.Shops[0].ShopId)
		require.Equal(t, "秋葉原チェルモ", res.Shops[0].ShopName)
		require.Equal(t, uint(13), res.Shops[0].PrefectureId)
		require.Equal(t, "東京都", res.Shops[0].PrefectureName)
		require.Equal(t, "台東区上野6-3-15", res.Shops[0].Address)
		require.Equal(t, "http://example.com/", res.Shops[0].URL)
		require.Equal(t, "秋葉原チェルモ", res.Shops[0].EventShopName)
		require.Equal(t, "東京都台東区上野6-3-15", res.Shops[0].EventAddress)
		require.True(t, res.Shops[0].Listed)
		require.Equal(t, 160, res.Shops[0].EventCount)
		require.True(t, firstDate.Equal(res.Shops[0].FirstDate))
		require.True(t, lastDate.Equal(res.Shops[0].LastDate))
	})

	t.Run("正常系_結果が無ければ空の配列を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindShops(gomock.Any()).Return([]*entity.CityleagueResultShop{}, nil)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, "/cityleague_results/shops", nil)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		// null ではなく [] で返す(受け取る側が配列として回せるように)
		require.Contains(t, w.Body.String(), `"shops":[]`)
	})

	t.Run("異常系_取得に失敗したら500を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindShops(gomock.Any()).Return(nil, errors.New("db error"))

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, "/cityleague_results/shops", nil)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

// 店舗と、その店舗で開催された結果のあるイベントを優勝者つきで返す。
func test_CityleagueResultController_GetShopEvents(t *testing.T) {
	r := gin.Default()
	_, mockUsecase := setup4TestCityleagueResultController(t, r)

	eventDate := time.Date(2026, 12, 24, 0, 0, 0, 0, time.Local)

	t.Run("正常系_店舗とイベントを返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindShopEvents(gomock.Any(), uint(10377)).Return(
			entity.NewCityleagueResultShop(
				uint(10377), "秋葉原チェルモ", uint(13), "東京都", "台東区上野6-3-15", "",
				"秋葉原チェルモ", "東京都台東区上野6-3-15", true, 2, eventDate, eventDate,
			),
			[]*entity.CityleagueResultShopEvent{
				entity.NewCityleagueResultShopEvent(uint(1170115), "2027s2", uint(1), eventDate, "ソラ", "kVVFvV-Vn0Idc-fvvFwk"),
				// 1位の行が無いイベントは、優勝者が空のまま返す
				entity.NewCityleagueResultShopEvent(uint(1170116), "2027s2", uint(3), eventDate, "", ""),
			},
			nil,
		)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, "/cityleague_results/shops/10377", nil)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)

		var res dto.CityleagueResultGetShopEventsResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, uint(10377), res.Shop.ShopId)
		require.Equal(t, "秋葉原チェルモ", res.Shop.ShopName)
		require.Equal(t, 2, res.Shop.EventCount)
		require.Equal(t, 2, res.Count)
		require.Len(t, res.Events, 2)
		require.Equal(t, uint(1170115), res.Events[0].OfficialEventId)
		require.Equal(t, "2027s2", res.Events[0].CityleagueScheduleId)
		require.Equal(t, uint(1), res.Events[0].LeagueType)
		require.True(t, eventDate.Equal(res.Events[0].Date))
		require.Equal(t, "ソラ", res.Events[0].PlayerName)
		require.Equal(t, "kVVFvV-Vn0Idc-fvvFwk", res.Events[0].DeckCode)
		require.Equal(t, "", res.Events[1].PlayerName)
		require.Equal(t, "", res.Events[1].DeckCode)
	})

	t.Run("異常系_店舗が無い・結果のあるイベントが無いときは404を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindShopEvents(gomock.Any(), uint(99999)).Return(nil, nil, apperror.ErrRecordNotFound)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, "/cityleague_results/shops/99999", nil)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("異常系_店舗IDが数字でない・0以下のときは400を返す", func(t *testing.T) {
		for _, shopId := range []string{"abc", "0", "-1", "1.5"} {
			w := httptest.NewRecorder()
			req, _ := http.NewRequest(http.MethodGet, "/cityleague_results/shops/"+shopId, nil)
			r.ServeHTTP(w, req)

			require.Equal(t, http.StatusBadRequest, w.Code, shopId)
		}
	})

	t.Run("異常系_取得に失敗したら500を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindShopEvents(gomock.Any(), uint(10377)).Return(nil, nil, errors.New("db error"))

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, "/cityleague_results/shops/10377", nil)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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

func setup4TestShopController(t *testing.T) (*Shop, *mock_usecase.MockShopInterface) {
	gin.SetMode(gin.TestMode)

	mockCtrl := gomock.NewController(t)
	mockUsecase := mock_usecase.NewMockShopInterface(mockCtrl)

	r := gin.Default()
	c := NewShop(r, mockUsecase)
	c.RegisterRoute("")

	return c, mockUsecase
}

func TestShopController(t *testing.T) {
	t.Run("Get", func(t *testing.T) {
		t.Run("正常系_キーワードで検索した店舗を返す", func(t *testing.T) {
			c, mockUsecase := setup4TestShopController(t)

			shops := []*entity.Shop{
				{ID: 10317, Name: "古本市場新琴似店", PrefectureId: 1, PrefectureName: "北海道"},
			}

			mockUsecase.EXPECT().Find(gomock.Any(), "古本市場", 0).Return(shops, nil)

			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", ShopsPath+"?keyword=古本市場", nil)
			c.router.ServeHTTP(w, req)

			var res dto.ShopGetResponse
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

			require.Equal(t, http.StatusOK, w.Code)
			require.Equal(t, "古本市場", res.Keyword)
			require.Equal(t, 1, res.Count)
			require.Equal(t, uint(10317), res.Shops[0].ID)
			require.Equal(t, "北海道", res.Shops[0].PrefectureName)
		})

		t.Run("正常系_該当が無ければ空配列を返す", func(t *testing.T) {
			c, mockUsecase := setup4TestShopController(t)

			mockUsecase.EXPECT().Find(gomock.Any(), "該当なし", 0).Return([]*entity.Shop{}, nil)

			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", ShopsPath+"?keyword=該当なし", nil)
			c.router.ServeHTTP(w, req)

			var res dto.ShopGetResponse
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

			require.Equal(t, http.StatusOK, w.Code)
			require.Equal(t, 0, res.Count)
			require.NotNil(t, res.Shops)
		})

		t.Run("異常系_キーワードが無ければ400を返す", func(t *testing.T) {
			c, _ := setup4TestShopController(t)

			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", ShopsPath, nil)
			c.router.ServeHTTP(w, req)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})

		t.Run("異常系_キーワードが空白だけなら400を返す", func(t *testing.T) {
			c, _ := setup4TestShopController(t)

			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", ShopsPath+"?keyword=%20%20", nil)
			c.router.ServeHTTP(w, req)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})

		t.Run("異常系_ユースケースが失敗したら500を返す", func(t *testing.T) {
			c, mockUsecase := setup4TestShopController(t)

			mockUsecase.EXPECT().Find(gomock.Any(), "町田", 0).Return(nil, errors.New("error"))

			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", ShopsPath+"?keyword=町田", nil)
			c.router.ServeHTTP(w, req)

			require.Equal(t, http.StatusInternalServerError, w.Code)
		})
	})

	t.Run("GetOfficialEvents", func(t *testing.T) {
		startDate := time.Date(2026, 12, 22, 0, 0, 0, 0, time.Local)
		endDate := time.Date(2027, 1, 4, 0, 0, 0, 0, time.Local)

		t.Run("正常系_店舗と期間内のイベントを返す(認証なし)", func(t *testing.T) {
			c, mockUsecase := setup4TestShopController(t)

			shop := &entity.Shop{ID: 10317, Name: "カードショップA"}
			officialEvents := []*entity.OfficialEvent{{ID: 606466, ShopId: 10317, ShopName: "カードショップA"}}

			mockUsecase.EXPECT().FindOfficialEvents(gomock.Any(), uint(10317), startDate, endDate).Return(shop, officialEvents, nil)

			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", ShopsPath+"/10317"+OfficialEventsPath+"?start_date=2026-12-22&end_date=2027-01-04", nil)
			c.router.ServeHTTP(w, req)

			var res dto.ShopOfficialEventGetResponse
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

			require.Equal(t, http.StatusOK, w.Code)
			require.Equal(t, uint(10317), res.Shop.ID)
			require.Equal(t, "カードショップA", res.Shop.Name)
			require.Equal(t, 1, res.Count)
			require.Equal(t, uint(606466), res.OfficialEvents[0].ID)
		})

		t.Run("正常系_イベントが無ければ空配列を返す", func(t *testing.T) {
			c, mockUsecase := setup4TestShopController(t)

			mockUsecase.EXPECT().FindOfficialEvents(gomock.Any(), uint(10317), startDate, endDate).Return(&entity.Shop{ID: 10317}, []*entity.OfficialEvent{}, nil)

			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", ShopsPath+"/10317"+OfficialEventsPath+"?start_date=2026-12-22&end_date=2027-01-04", nil)
			c.router.ServeHTTP(w, req)

			var res dto.ShopOfficialEventGetResponse
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

			require.Equal(t, http.StatusOK, w.Code)
			require.Equal(t, 0, res.Count)
			require.NotNil(t, res.OfficialEvents)
		})

		t.Run("正常系_期間が無ければ今日1日ぶんを引く", func(t *testing.T) {
			c, mockUsecase := setup4TestShopController(t)

			now := time.Now()
			today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)

			mockUsecase.EXPECT().FindOfficialEvents(gomock.Any(), uint(10317), today, today).Return(&entity.Shop{ID: 10317}, []*entity.OfficialEvent{}, nil)

			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", ShopsPath+"/10317"+OfficialEventsPath, nil)
			c.router.ServeHTTP(w, req)

			require.Equal(t, http.StatusOK, w.Code)
		})

		t.Run("異常系_店舗が無ければ404を返す", func(t *testing.T) {
			c, mockUsecase := setup4TestShopController(t)

			mockUsecase.EXPECT().FindOfficialEvents(gomock.Any(), uint(99999), startDate, endDate).Return(nil, nil, apperror.ErrRecordNotFound)

			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", ShopsPath+"/99999"+OfficialEventsPath+"?start_date=2026-12-22&end_date=2027-01-04", nil)
			c.router.ServeHTTP(w, req)

			require.Equal(t, http.StatusNotFound, w.Code)
		})

		t.Run("異常系_取得に失敗したら500を返す", func(t *testing.T) {
			c, mockUsecase := setup4TestShopController(t)

			mockUsecase.EXPECT().FindOfficialEvents(gomock.Any(), uint(10317), startDate, endDate).Return(nil, nil, errors.New("db error"))

			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", ShopsPath+"/10317"+OfficialEventsPath+"?start_date=2026-12-22&end_date=2027-01-04", nil)
			c.router.ServeHTTP(w, req)

			require.Equal(t, http.StatusInternalServerError, w.Code)
		})

		for _, tc := range []struct {
			name string
			path string
		}{
			{"店舗IDが数でない", "/abc" + OfficialEventsPath + "?start_date=2026-12-22&end_date=2027-01-04"},
			{"店舗IDが0", "/0" + OfficialEventsPath + "?start_date=2026-12-22&end_date=2027-01-04"},
			{"期間が逆順", "/10317" + OfficialEventsPath + "?start_date=2027-01-04&end_date=2026-12-22"},
			{"期間が長すぎる", "/10317" + OfficialEventsPath + "?start_date=2026-12-01&end_date=2027-01-04"},
		} {
			t.Run("異常系_"+tc.name+"なら400を返す", func(t *testing.T) {
				c, _ := setup4TestShopController(t)

				w := httptest.NewRecorder()
				req, _ := http.NewRequest("GET", ShopsPath+tc.path, nil)
				c.router.ServeHTTP(w, req)

				require.Equal(t, http.StatusBadRequest, w.Code)
			})
		}
	})
}

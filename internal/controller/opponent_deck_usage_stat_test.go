package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_usecase"
	"github.com/vsrecorder/core-apiserver/internal/testutil"
)

func setup4TestOpponentDeckUsageStatController(t *testing.T) (*OpponentDeckUsageStat, *mock_usecase.MockOpponentDeckUsageStatInterface, string) {
	t.Helper()

	gin.SetMode(gin.TestMode)

	secretKey, err := testutil.GenerateJWTSecret()
	require.NoError(t, err)
	t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

	mockCtrl := gomock.NewController(t)
	mockUsecase := mock_usecase.NewMockOpponentDeckUsageStatInterface(mockCtrl)

	r := gin.Default()
	c := NewOpponentDeckUsageStat(r, mockUsecase)
	c.RegisterRoute("")

	return c, mockUsecase, secretKey
}

func TestOpponentDeckUsageStatController_GetByUserId(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	t.Run("正常系_本人なら集計条件を渡して相手デッキ統計を返す", func(t *testing.T) {
		c, mockUsecase, secretKey := setup4TestOpponentDeckUsageStatController(t)

		deckId := "01HD7Y3K8D6FDHMHTZ2GT41TN2"

		mockUsecase.EXPECT().GetOpponentDeckUsageStat(gomock.Any(), uid, "", "2026-07", "", "", "", "", uint(0), deckId, false).
			Return(&entity.OpponentDeckUsageStat{}, nil)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", UsersPath+"/"+uid+OpponentDeckUsageStatsPath+"?year_month=2026-07&deck_id="+deckId, nil)
		setJWTAuthHeader(t, req, uid, secretKey)
		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
	})

	// 暦年(year)はクエリで受け取り、そのまま usecase に渡して応答にも載せる
	t.Run("正常系_yearを渡すとその年でユースケースを呼ぶ", func(t *testing.T) {
		c, mockUsecase, secretKey := setup4TestOpponentDeckUsageStatController(t)

		mockUsecase.EXPECT().GetOpponentDeckUsageStat(gomock.Any(), uid, "", "", "2026", "", "", "", uint(0), "", false).
			Return(&entity.OpponentDeckUsageStat{}, nil)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", UsersPath+"/"+uid+OpponentDeckUsageStatsPath+"?year=2026", nil)
		setJWTAuthHeader(t, req, uid, secretKey)
		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Body.String(), `"year":"2026"`)
	})

	t.Run("異常系_yearの形式が不正なら400を返す", func(t *testing.T) {
		c, _, secretKey := setup4TestOpponentDeckUsageStatController(t)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", UsersPath+"/"+uid+OpponentDeckUsageStatsPath+"?year=26", nil)
		setJWTAuthHeader(t, req, uid, secretKey)
		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	// 不戦勝/不戦敗の除外はクエリで受け取り、そのまま usecase に渡す(既定は含める)
	t.Run("正常系_exclude_default_matchesを渡すと除外指定でユースケースを呼ぶ", func(t *testing.T) {
		c, mockUsecase, secretKey := setup4TestOpponentDeckUsageStatController(t)

		mockUsecase.EXPECT().GetOpponentDeckUsageStat(gomock.Any(), uid, "", "", "", "", "", "", uint(0), "", true).
			Return(&entity.OpponentDeckUsageStat{}, nil)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", UsersPath+"/"+uid+OpponentDeckUsageStatsPath+"?exclude_default_matches=true", nil)
		setJWTAuthHeader(t, req, uid, secretKey)
		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("異常系_exclude_default_matchesが真偽値でなければ400を返す", func(t *testing.T) {
		c, _, secretKey := setup4TestOpponentDeckUsageStatController(t)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", UsersPath+"/"+uid+OpponentDeckUsageStatsPath+"?exclude_default_matches=yes", nil)
		setJWTAuthHeader(t, req, uid, secretKey)
		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	// 対戦が上限を超えて新しいほうだけで集計したときは、応答に印を付ける。超えていなければ項目ごと出さない
	// (これまでの応答と同じ形のまま)。
	t.Run("正常系_対戦が多くて打ち切ったときだけmatches_truncatedを返す", func(t *testing.T) {
		for truncated, want := range map[bool]bool{true: true, false: false} {
			c, mockUsecase, secretKey := setup4TestOpponentDeckUsageStatController(t)
			mockUsecase.EXPECT().GetOpponentDeckUsageStat(gomock.Any(), uid, "", "", "", "", "", "", uint(0), "", false).
				Return(&entity.OpponentDeckUsageStat{UserId: uid, TotalMatches: 3, Truncated: truncated}, nil)

			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", UsersPath+"/"+uid+OpponentDeckUsageStatsPath, nil)
			setJWTAuthHeader(t, req, uid, secretKey)
			c.router.ServeHTTP(w, req)

			require.Equal(t, http.StatusOK, w.Code)

			var body map[string]any
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			value, exists := body["matches_truncated"]
			require.Equal(t, want, exists, "truncated=%v", truncated)
			if want {
				require.Equal(t, true, value)
			}
		}
	})

	// 対戦ごとの勝敗は with_match_results=true のときだけ返す(既定は省いてレスポンスを小さく保つ)
	t.Run("正常系_with_match_resultsの有無で対戦ごとの勝敗を出し分ける", func(t *testing.T) {
		stat := &entity.OpponentDeckUsageStat{
			UserId:       uid,
			TotalMatches: 2,
			Decks: []*entity.OpponentDeckUsage{{
				DeckInfo: "リザードンex",
				Count:    2,
				Wins:     1,
				Losses:   1,
				MatchResults: []*entity.OpponentDeckMatchResult{
					{Seq: 0, Result: entity.OpponentDeckMatchResultLoss},
					{Seq: 1, Result: entity.OpponentDeckMatchResultWin},
				},
			}},
		}

		for query, want := range map[string]bool{"": false, "?with_match_results=false": false, "?with_match_results=true": true} {
			c, mockUsecase, secretKey := setup4TestOpponentDeckUsageStatController(t)
			mockUsecase.EXPECT().GetOpponentDeckUsageStat(gomock.Any(), uid, "", "", "", "", "", "", uint(0), "", false).
				Return(stat, nil)

			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", UsersPath+"/"+uid+OpponentDeckUsageStatsPath+query, nil)
			setJWTAuthHeader(t, req, uid, secretKey)
			c.router.ServeHTTP(w, req)

			require.Equal(t, http.StatusOK, w.Code, query)
			if want {
				require.Contains(t, w.Body.String(), `"match_results":[{"seq":0,"result":"loss"},{"seq":1,"result":"win"}]`, query)
			} else {
				require.NotContains(t, w.Body.String(), "match_results", query)
			}
		}
	})

	t.Run("異常系_with_match_resultsが真偽値でなければ400を返す", func(t *testing.T) {
		c, _, secretKey := setup4TestOpponentDeckUsageStatController(t)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", UsersPath+"/"+uid+OpponentDeckUsageStatsPath+"?with_match_results=yes", nil)
		setJWTAuthHeader(t, req, uid, secretKey)
		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("異常系_未認証なら401を返す", func(t *testing.T) {
		c, _, _ := setup4TestOpponentDeckUsageStatController(t)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", UsersPath+"/"+uid+OpponentDeckUsageStatsPath, nil)
		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("異常系_他人の統計は403を返す", func(t *testing.T) {
		c, _, secretKey := setup4TestOpponentDeckUsageStatController(t)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", UsersPath+"/"+uid+OpponentDeckUsageStatsPath, nil)
		setJWTAuthHeader(t, req, "KBp7roRDZobZg1t0OPzFR1kvLeO2", secretKey)
		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		c, mockUsecase, secretKey := setup4TestOpponentDeckUsageStatController(t)

		mockUsecase.EXPECT().GetOpponentDeckUsageStat(gomock.Any(), uid, "", "", "", "", "", "", uint(0), "", false).
			Return(nil, errors.New(""))

		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", UsersPath+"/"+uid+OpponentDeckUsageStatsPath, nil)
		setJWTAuthHeader(t, req, uid, secretKey)
		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

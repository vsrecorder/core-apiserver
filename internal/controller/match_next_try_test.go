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
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

func TestMatchController_GetNextTries(t *testing.T) {
	gin.SetMode(gin.TestMode)

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	deckId := "01HD7Y3K8D6FDHMHTZ2GT41DK1"
	recordId := "01HD7Y3K8D6FDHMHTZ2GT41TR1"
	path := MatchesPath + MatchesNextTriesPath

	get := func(t *testing.T, c *Match, query string, secretKey string, withAuth bool) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", path+query, nil)
		require.NoError(t, err)
		if withAuth {
			setJWTAuthHeader(t, req, uid, secretKey)
		}
		c.router.ServeHTTP(w, req)
		return w
	}

	t.Run("正常系_絞り込みを渡して次に試すことを返す", func(t *testing.T) {
		c, mockUsecase, secretKey := setup4TestMatchSummaryController(t)

		mockUsecase.EXPECT().FindNextTries(gomock.Any(), uid, deckId, recordId, 5).Return([]*entity.MatchNextTry{
			{
				MatchId:           "01HD7Y3K8D6FDHMHTZ2GT41MT1",
				RecordId:          "01HD7Y3K8D6FDHMHTZ2GT41TR2",
				DeckId:            deckId,
				EventDate:         time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
				OpponentsDeckInfo: "サーナイトex",
				VictoryFlg:        false,
				PokemonSprites:    []*entity.PokemonSprite{entity.NewPokemonSpriteWithPosition("0282", 1)},
				Text:              "ボスの指令は終盤まで残す",
			},
		}, nil)

		w := get(t, c, "?deck_id="+deckId+"&exclude_record_id="+recordId+"&limit=5", secretKey, true)
		require.Equal(t, http.StatusOK, w.Code)

		var res dto.MatchGetNextTriesResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		require.Len(t, res.NextTries, 1)
		require.Equal(t, "ボスの指令は終盤まで残す", res.NextTries[0].Text)
		require.Equal(t, "2026-12-20", res.NextTries[0].EventDate)
		require.Equal(t, "サーナイトex", res.NextTries[0].OpponentsDeckInfo)
		require.Len(t, res.NextTries[0].PokemonSprites, 1)
		require.Equal(t, "0282", res.NextTries[0].PokemonSprites[0].ID)
		require.Equal(t, uint(1), res.NextTries[0].PokemonSprites[0].Position)
		require.Equal(t, deckId, res.NextTries[0].DeckId)
	})

	t.Run("正常系_絞り込みなしは件数3で呼び、0件は空の配列で返す", func(t *testing.T) {
		c, mockUsecase, secretKey := setup4TestMatchSummaryController(t)

		mockUsecase.EXPECT().FindNextTries(gomock.Any(), uid, "", "", 3).Return([]*entity.MatchNextTry{}, nil)

		w := get(t, c, "", secretKey, true)
		require.Equal(t, http.StatusOK, w.Code)
		require.JSONEq(t, `{"next_tries":[]}`, w.Body.String())
	})

	t.Run("異常系_ログインしていなければ401", func(t *testing.T) {
		c, _, secretKey := setup4TestMatchSummaryController(t)

		w := get(t, c, "", secretKey, false)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("異常系_IDの長さや件数が正しくなければ400", func(t *testing.T) {
		for _, query := range []string{"?deck_id=short", "?exclude_record_id=short", "?limit=0", "?limit=11", "?limit=abc"} {
			c, _, secretKey := setup4TestMatchSummaryController(t)

			w := get(t, c, query, secretKey, true)
			require.Equal(t, http.StatusBadRequest, w.Code, query)
		}
	})

	t.Run("異常系_取り出しに失敗したら500", func(t *testing.T) {
		c, mockUsecase, secretKey := setup4TestMatchSummaryController(t)

		mockUsecase.EXPECT().FindNextTries(gomock.Any(), uid, "", "", 3).Return(nil, errors.New("db error"))

		w := get(t, c, "", secretKey, true)
		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

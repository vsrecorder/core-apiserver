package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/testutil"
)

// デッキ・デッキコードの作成では、公式サイトのデッキ結果ページを取得してストレージへ保存する。
// 公式サイトがメンテナンス中・混雑中(ページにカード情報が無い)なら 503、
// 存在しないデッキコードなら 400 を返す(どちらも 500 にしない)。
func TestDeckResultPageError_StatusCode(t *testing.T) {
	gin.SetMode(gin.TestMode)

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	// 混雑時のページで infrastructure が返すエラー(ErrUnderMaintenance を包んでいる)
	errBusy := fmt.Errorf("%w: deck result page has no card data (title: %q)",
		apperror.ErrUnderMaintenance, "ただいま、アクセスが集中しております。")

	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "メンテナンス中は503を返す", err: apperror.ErrUnderMaintenance, want: http.StatusServiceUnavailable},
		{name: "混雑中でカード情報が無いときは503を返す", err: errBusy, want: http.StatusServiceUnavailable},
		{name: "存在しないデッキコードは400を返す", err: apperror.ErrDeckCodeInvalid, want: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run("Deck_Create_異常系_"+tt.name, func(t *testing.T) {
			secretKey, err := testutil.GenerateJWTSecret()
			require.NoError(t, err)
			t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

			r := gin.Default()
			c, _, _, mockUsecase := setup4TestDeckController(t, r)

			mockUsecase.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil, tt.err)

			b, err := json.Marshal(dto.DeckCreateRequest{Name: "test", DeckCode: "5dbFbk-uBwjqP-VVk5Vv"})
			require.NoError(t, err)

			w := httptest.NewRecorder()
			req, err := http.NewRequest("POST", DecksPath, strings.NewReader(string(b)))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			setJWTAuthHeader(t, req, uid, secretKey)

			c.router.ServeHTTP(w, req)

			require.Equal(t, tt.want, w.Code)
		})

		t.Run("DeckCode_Create_異常系_"+tt.name, func(t *testing.T) {
			c, _, _, secretKey, _ := setup4TestDeckCodeController(t, stubDeckCodeUsecase{err: tt.err})

			b, err := json.Marshal(dto.DeckCodeCreateRequest{DeckId: testDeckCodeDeckId, Code: "5dbFbk-uBwjqP-VVk5Vv"})
			require.NoError(t, err)

			w := httptest.NewRecorder()
			req, err := http.NewRequest("POST", DeckCodesPath, strings.NewReader(string(b)))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			setJWTAuthHeader(t, req, uid, secretKey)

			c.router.ServeHTTP(w, req)

			require.Equal(t, tt.want, w.Code)
		})
	}
}

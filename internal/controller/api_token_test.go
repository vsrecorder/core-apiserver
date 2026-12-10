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
	"github.com/vsrecorder/core-apiserver/internal/testutil"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

const (
	testApiTokenUID = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	// testOtherUID は、許す利用者を絞ったときに許していない側の利用者
	testOtherUID   = "Hk3P9QwXy7LmN2bVc5Rt8ZsDfG41"
	testApiTokenId = "01HD7Y3K8D6FDHMHTZ2GT41TN2"
	// 検証を通らずに終わる平文の例。実在のトークンではない
	testApiTokenPlaintext = "vsr_pat_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
)

// testMcpAccess は、全員に許す(enabled が true)か誰にも許さない(false)McpAccess を返す。
func testMcpAccess(enabled bool) McpAccess {
	if enabled {
		return NewMcpAccess("true", McpAllowAllUsers)
	}

	return NewMcpAccess("", "")
}

func setup4TestApiTokenController(t *testing.T, enabled bool) (
	*ApiToken,
	*mock_usecase.MockApiTokenInterface,
	string,
) {
	return setup4TestApiTokenControllerWithAccess(t, testMcpAccess(enabled))
}

func setup4TestApiTokenControllerWithAccess(t *testing.T, access McpAccess) (
	*ApiToken,
	*mock_usecase.MockApiTokenInterface,
	string,
) {
	gin.SetMode(gin.TestMode)

	secretKey, err := testutil.GenerateJWTSecret()
	require.NoError(t, err)
	t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

	mockCtrl := gomock.NewController(t)
	mockUsecase := mock_usecase.NewMockApiTokenInterface(mockCtrl)

	r := gin.Default()
	c := NewApiToken(r, mockUsecase, access)
	c.RegisterRoute("")

	return c, mockUsecase, secretKey
}

func newApiTokenRequest(t *testing.T, method string, path string, body string, uid string, secretKey string) *http.Request {
	t.Helper()

	var req *http.Request
	var err error
	if body == "" {
		req, err = http.NewRequest(method, path, nil)
	} else {
		req, err = http.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	require.NoError(t, err)

	if uid != "" {
		setJWTAuthHeader(t, req, uid, secretKey)
	}

	return req
}

func TestApiTokenController(t *testing.T) {
	apiTokensPath := UsersPath + ApiTokensPath

	createdAt := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	expiresAt := createdAt.Add(90 * 24 * time.Hour)

	newToken := func() *entity.ApiToken {
		return entity.NewApiToken(
			testApiTokenId, createdAt, testApiTokenUID, "Muse",
			entity.HashApiToken(testApiTokenPlaintext), entity.ApiTokenHint(testApiTokenPlaintext), expiresAt,
		)
	}

	// 期限切れの判定に使う現在時刻を固定する(パッケージ変数なので並列実行しない)
	fixNow := func(t *testing.T, now time.Time) {
		t.Helper()

		original := timeNow
		timeNow = func() time.Time { return now }
		t.Cleanup(func() { timeNow = original })
	}

	t.Run("Get", func(t *testing.T) {
		t.Run("正常系_一覧を上限つきで返しハッシュは含めない", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenController(t, true)
			fixNow(t, createdAt.Add(time.Hour))

			used := newToken()
			used.LastUsedAt = createdAt.Add(30 * time.Minute)
			expired := newToken()
			expired.ID = "01HD7Y3K8D6FDHMHTZ2GT41TN3"
			expired.ExpiresAt = createdAt.Add(time.Minute)

			mockUsecase.EXPECT().Find(gomock.Any(), testApiTokenUID).Return([]*entity.ApiToken{used, expired}, nil)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "GET", apiTokensPath, "", testApiTokenUID, secretKey))

			var res dto.ApiTokenGetResponse
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

			require.Equal(t, http.StatusOK, w.Code)
			require.True(t, res.Enabled)
			require.Equal(t, usecase.MaxApiTokensPerUser, res.Limit)
			require.Len(t, res.ApiTokens, 2)

			require.Equal(t, testApiTokenId, res.ApiTokens[0].ID)
			require.Equal(t, "Muse", res.ApiTokens[0].Name)
			require.Equal(t, entity.ApiTokenHint(testApiTokenPlaintext), res.ApiTokens[0].TokenHint)
			require.True(t, expiresAt.Equal(res.ApiTokens[0].ExpiresAt))
			require.False(t, res.ApiTokens[0].Expired)
			require.NotNil(t, res.ApiTokens[0].LastUsedAt)

			// 期限切れは一覧に残し、切れていることを伝える。使われていなければ null
			require.True(t, res.ApiTokens[1].Expired)
			require.Nil(t, res.ApiTokens[1].LastUsedAt)

			// ハッシュも平文も応答のどこにも出さない
			require.NotContains(t, w.Body.String(), entity.HashApiToken(testApiTokenPlaintext))
			require.NotContains(t, w.Body.String(), testApiTokenPlaintext)
			require.NotContains(t, w.Body.String(), "token_hash")
		})

		t.Run("正常系_1本も無ければ空配列を返す", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenController(t, true)

			mockUsecase.EXPECT().Find(gomock.Any(), testApiTokenUID).Return([]*entity.ApiToken{}, nil)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "GET", apiTokensPath, "", testApiTokenUID, secretKey))

			require.Equal(t, http.StatusOK, w.Code)
			require.Contains(t, w.Body.String(), `"api_tokens":[]`)
		})

		t.Run("正常系_機能が無効でも一覧は返し無効であることを伝える", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenController(t, false)

			mockUsecase.EXPECT().Find(gomock.Any(), testApiTokenUID).Return([]*entity.ApiToken{newToken()}, nil)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "GET", apiTokensPath, "", testApiTokenUID, secretKey))

			var res dto.ApiTokenGetResponse
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

			require.Equal(t, http.StatusOK, w.Code)
			// 画面はこれを見て、発行のボタンを出さない
			require.False(t, res.Enabled)
			require.Len(t, res.ApiTokens, 1)
		})

		t.Run("正常系_許す利用者を絞っているときは許した利用者にだけ有効と伝える", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenControllerWithAccess(t, NewMcpAccess("true", testApiTokenUID))

			mockUsecase.EXPECT().Find(gomock.Any(), testApiTokenUID).Return([]*entity.ApiToken{}, nil)
			mockUsecase.EXPECT().Find(gomock.Any(), testOtherUID).Return([]*entity.ApiToken{newToken()}, nil)

			var res dto.ApiTokenGetResponse

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "GET", apiTokensPath, "", testApiTokenUID, secretKey))
			require.Equal(t, http.StatusOK, w.Code)
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
			require.True(t, res.Enabled)

			// ほかの利用者には無効と伝える(画面は、キーが無ければ欄を出さない)。一覧は返す
			w = httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "GET", apiTokensPath, "", testOtherUID, secretKey))
			require.Equal(t, http.StatusOK, w.Code)
			res = dto.ApiTokenGetResponse{}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
			require.False(t, res.Enabled)
			require.Len(t, res.ApiTokens, 1)
		})

		t.Run("異常系_未認証なら401を返す", func(t *testing.T) {
			c, _, secretKey := setup4TestApiTokenController(t, true)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "GET", apiTokensPath, "", "", secretKey))

			require.Equal(t, http.StatusUnauthorized, w.Code)
		})

		t.Run("異常系_個人用アクセストークン自身では呼べない", func(t *testing.T) {
			c, _, _ := setup4TestApiTokenController(t, true)

			// トークンを預かった外部のサービスが、発行や失効を自分で行えてはいけない
			req, err := http.NewRequest("GET", apiTokensPath, nil)
			require.NoError(t, err)
			req.Header.Set("Authorization", "Bearer "+testApiTokenPlaintext)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, req)

			require.Equal(t, http.StatusUnauthorized, w.Code)
		})

		t.Run("異常系_取得エラーなら500を返す", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenController(t, true)

			mockUsecase.EXPECT().Find(gomock.Any(), testApiTokenUID).Return(nil, errors.New("db down"))

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "GET", apiTokensPath, "", testApiTokenUID, secretKey))

			require.Equal(t, http.StatusInternalServerError, w.Code)
		})
	})

	t.Run("Create", func(t *testing.T) {
		t.Run("正常系_平文を1回だけ返しキャッシュさせない", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenController(t, true)
			fixNow(t, createdAt)

			mockUsecase.EXPECT().Create(gomock.Any(), testApiTokenUID, "Muse", 30).Return(newToken(), testApiTokenPlaintext, nil)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, `{"name":"Muse","expires_in_days":30}`, testApiTokenUID, secretKey))

			var res dto.ApiTokenCreateResponse
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

			require.Equal(t, http.StatusCreated, w.Code)
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			require.Equal(t, testApiTokenPlaintext, res.Token)
			require.Equal(t, testApiTokenId, res.ID)
			require.Equal(t, "Muse", res.Name)
			require.False(t, res.Expired)
			require.Nil(t, res.LastUsedAt)
			require.NotContains(t, w.Body.String(), entity.HashApiToken(testApiTokenPlaintext))
		})

		t.Run("正常系_期限を省略すると既定の日数で名前の前後の空白を除いて発行する", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenController(t, true)

			mockUsecase.EXPECT().
				Create(gomock.Any(), testApiTokenUID, "Muse", entity.ApiTokenDefaultLifetimeDays).
				Return(newToken(), testApiTokenPlaintext, nil)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, `{"name":"  Muse  "}`, testApiTokenUID, secretKey))

			require.Equal(t, http.StatusCreated, w.Code)
		})

		t.Run("異常系_不正な入力は400を返す", func(t *testing.T) {
			tests := []struct {
				name string
				body string
			}{
				{"JSONでない", `{`},
				{"名前が無い", `{"expires_in_days":90}`},
				{"名前が空白だけ", `{"name":"   ","expires_in_days":90}`},
				{"名前が33文字", `{"name":"` + strings.Repeat("あ", 33) + `"}`},
				{"名前に改行を含む", `{"name":"Muse\nx"}`},
				{"選べない日数", `{"name":"Muse","expires_in_days":60}`},
				{"負の日数", `{"name":"Muse","expires_in_days":-1}`},
				{"長すぎる日数", `{"name":"Muse","expires_in_days":36500}`},
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					// usecase の EXPECT を置かないので、発行に進めば gomock が落とす
					c, _, secretKey := setup4TestApiTokenController(t, true)

					w := httptest.NewRecorder()
					c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, tt.body, testApiTokenUID, secretKey))

					require.Equal(t, http.StatusBadRequest, w.Code)
				})
			}
		})

		t.Run("正常系_名前は32文字ちょうどまで受け付ける", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenController(t, true)

			name := strings.Repeat("あ", 32)
			mockUsecase.EXPECT().Create(gomock.Any(), testApiTokenUID, name, 90).Return(newToken(), testApiTokenPlaintext, nil)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, `{"name":"`+name+`","expires_in_days":90}`, testApiTokenUID, secretKey))

			require.Equal(t, http.StatusCreated, w.Code)
		})

		t.Run("異常系_上限に達していたら409を返す", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenController(t, true)

			mockUsecase.EXPECT().Create(gomock.Any(), testApiTokenUID, "Muse", 90).Return(nil, "", apperror.ErrTooManyApiTokens)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, `{"name":"Muse"}`, testApiTokenUID, secretKey))

			require.Equal(t, http.StatusConflict, w.Code)
		})

		t.Run("異常系_発行エラーなら500を返し平文を出さない", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenController(t, true)

			mockUsecase.EXPECT().Create(gomock.Any(), testApiTokenUID, "Muse", 90).Return(nil, "", errors.New("db down"))

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, `{"name":"Muse"}`, testApiTokenUID, secretKey))

			require.Equal(t, http.StatusInternalServerError, w.Code)
			require.NotContains(t, w.Body.String(), entity.ApiTokenPrefix)
		})

		t.Run("正常系_許す利用者を絞っているときも許した利用者は発行できる", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenControllerWithAccess(t, NewMcpAccess("true", " "+testApiTokenUID+" ,"))

			mockUsecase.EXPECT().Create(gomock.Any(), testApiTokenUID, "Muse", 30).Return(newToken(), testApiTokenPlaintext, nil)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, `{"name":"Muse","expires_in_days":30}`, testApiTokenUID, secretKey))

			require.Equal(t, http.StatusCreated, w.Code)
		})

		t.Run("異常系_許す利用者を絞っているときはほかの利用者の発行を503で断る", func(t *testing.T) {
			// usecase の EXPECT を置かないので、発行まで進めば gomock が落とす
			c, _, secretKey := setup4TestApiTokenControllerWithAccess(t, NewMcpAccess("true", testApiTokenUID))

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, `{"name":"Muse","expires_in_days":30}`, testOtherUID, secretKey))

			require.Equal(t, http.StatusServiceUnavailable, w.Code)
			require.Contains(t, w.Body.String(), "api token is currently disabled")

			// 未認証は、絞っていても 401(誰なのかが分からないので、許すかどうかを決められない)
			w = httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, `{"name":"Muse"}`, "", secretKey))

			require.Equal(t, http.StatusUnauthorized, w.Code)
		})

		t.Run("異常系_許していない利用者は何度試みても発行の回数の枠を使わない", func(t *testing.T) {
			c, _, secretKey := setup4TestApiTokenControllerWithAccess(t, NewMcpAccess("true", testApiTokenUID))

			// 発行は 1 時間 10 回まで(validation)。利用者の判定がその前にあるので、11 回目も 429 ではなく 503
			for i := 0; i < 12; i++ {
				w := httptest.NewRecorder()
				c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, `{"name":"Muse","expires_in_days":30}`, testOtherUID, secretKey))

				require.Equal(t, http.StatusServiceUnavailable, w.Code, "%d 回目", i+1)
			}
		})

		t.Run("異常系_スイッチが入っていても許す利用者を書いていなければ認証より前に503を返す", func(t *testing.T) {
			c, _, secretKey := setup4TestApiTokenControllerWithAccess(t, NewMcpAccess("true", ""))

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, `{"name":"Muse"}`, "", secretKey))

			require.Equal(t, http.StatusServiceUnavailable, w.Code)
		})

		t.Run("異常系_機能が無効なら認証より前に503を返す", func(t *testing.T) {
			c, _, secretKey := setup4TestApiTokenController(t, false)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, `{"name":"Muse"}`, testApiTokenUID, secretKey))

			require.Equal(t, http.StatusServiceUnavailable, w.Code)

			// 未認証でも同じ応答(無効のあいだは、発行の入口で何も判定しない)
			w = httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, `{"name":"Muse"}`, "", secretKey))

			require.Equal(t, http.StatusServiceUnavailable, w.Code)
		})

		t.Run("異常系_未認証なら401を返す", func(t *testing.T) {
			c, _, secretKey := setup4TestApiTokenController(t, true)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, `{"name":"Muse"}`, "", secretKey))

			require.Equal(t, http.StatusUnauthorized, w.Code)
		})

		t.Run("異常系_同じユーザーの連投は429で止める", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenController(t, true)

			// レート制限はプロセス内で uid ごとに数えるため、他のテストと uid を分ける
			const uid = "RateLimitApiTokenUid00000000"

			mockUsecase.EXPECT().Create(gomock.Any(), uid, "Muse", 90).Return(newToken(), testApiTokenPlaintext, nil).AnyTimes()

			lastCode := 0
			for i := 0; i < 11; i++ {
				w := httptest.NewRecorder()
				c.router.ServeHTTP(w, newApiTokenRequest(t, "POST", apiTokensPath, `{"name":"Muse"}`, uid, secretKey))
				lastCode = w.Code
			}

			require.Equal(t, http.StatusTooManyRequests, lastCode)
		})
	})

	t.Run("Delete", func(t *testing.T) {
		t.Run("正常系_失効させて204を返す", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenController(t, true)

			mockUsecase.EXPECT().Revoke(gomock.Any(), testApiTokenUID, testApiTokenId).Return(nil)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "DELETE", apiTokensPath+"/"+testApiTokenId, "", testApiTokenUID, secretKey))

			require.Equal(t, http.StatusNoContent, w.Code)
		})

		t.Run("正常系_機能が無効でも失効できる", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenController(t, false)

			mockUsecase.EXPECT().Revoke(gomock.Any(), testApiTokenUID, testApiTokenId).Return(nil)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "DELETE", apiTokensPath+"/"+testApiTokenId, "", testApiTokenUID, secretKey))

			require.Equal(t, http.StatusNoContent, w.Code)
		})

		t.Run("正常系_許す利用者を絞っているときもほかの利用者は失効できる", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenControllerWithAccess(t, NewMcpAccess("true", testApiTokenUID))

			mockUsecase.EXPECT().Revoke(gomock.Any(), testOtherUID, testApiTokenId).Return(nil)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "DELETE", apiTokensPath+"/"+testApiTokenId, "", testOtherUID, secretKey))

			require.Equal(t, http.StatusNoContent, w.Code)
		})

		t.Run("異常系_IDが長すぎれば400を返す", func(t *testing.T) {
			c, _, secretKey := setup4TestApiTokenController(t, true)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "DELETE", apiTokensPath+"/"+strings.Repeat("A", 27), "", testApiTokenUID, secretKey))

			require.Equal(t, http.StatusBadRequest, w.Code)
		})

		t.Run("異常系_未認証なら401を返す", func(t *testing.T) {
			c, _, secretKey := setup4TestApiTokenController(t, true)

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "DELETE", apiTokensPath+"/"+testApiTokenId, "", "", secretKey))

			require.Equal(t, http.StatusUnauthorized, w.Code)
		})

		t.Run("異常系_失効エラーなら500を返す", func(t *testing.T) {
			c, mockUsecase, secretKey := setup4TestApiTokenController(t, true)

			mockUsecase.EXPECT().Revoke(gomock.Any(), testApiTokenUID, testApiTokenId).Return(errors.New("db down"))

			w := httptest.NewRecorder()
			c.router.ServeHTTP(w, newApiTokenRequest(t, "DELETE", apiTokensPath+"/"+testApiTokenId, "", testApiTokenUID, secretKey))

			require.Equal(t, http.StatusInternalServerError, w.Code)
		})
	})
}

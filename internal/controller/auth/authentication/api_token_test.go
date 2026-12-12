package authentication

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
	"github.com/vsrecorder/core-apiserver/internal/logging"
	"github.com/vsrecorder/core-apiserver/internal/testutil"
)

const (
	testApiTokenPlaintext = "vsr_pat_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	testApiTokenUid       = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
)

// setApiTokenVerifierForTest はトークンの照会先を差し替え、テスト終了時に未設定へ戻す。
func setApiTokenVerifierForTest(t *testing.T, f func(ctx context.Context, plaintext string) (string, string, bool, error)) {
	t.Helper()

	SetApiTokenVerifier(ApiTokenVerifierFunc(f))
	t.Cleanup(func() { SetApiTokenVerifier(nil) })
}

// acceptApiToken は testApiTokenPlaintext だけを、指定したトークン ID のものとして通す。
// レート制限はトークン ID ごとにプロセス内で数えるので、テストごとに違う ID を渡すこと。
func acceptApiToken(t *testing.T, tokenId string) {
	t.Helper()

	setApiTokenVerifierForTest(t, func(_ context.Context, plaintext string) (string, string, bool, error) {
		if plaintext != testApiTokenPlaintext {
			return "", "", false, nil
		}

		return tokenId, testApiTokenUid, true, nil
	})
}

func newApiTokenContext(t *testing.T, authorization string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()

	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	req, err := http.NewRequest("POST", "/", nil)
	require.NoError(t, err)
	if authorization != "" {
		req.Header.Add("Authorization", authorization)
	}

	ctx.Request = req

	return ctx, w
}

func TestRequiredApiTokenMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("正常系_使えるトークンならuidとトークンIDを設定して通過する", func(t *testing.T) {
		allowAllUsers(t)
		acceptApiToken(t, "token-ok")

		ctx, w := newApiTokenContext(t, "Bearer "+testApiTokenPlaintext)

		RequiredApiTokenMiddleware()(ctx)

		require.False(t, ctx.IsAborted())
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, testApiTokenUid, helper.GetUID(ctx))
		require.Equal(t, "token-ok", helper.GetApiTokenId(ctx))

		// 以降のログに付くよう、Request の context にも載っている
		require.Equal(t, testApiTokenUid, logging.UIDFromContext(ctx.Request.Context()))
		require.Equal(t, "token-ok", logging.ApiTokenIDFromContext(ctx.Request.Context()))
	})

	t.Run("異常系_通らない要求はすべて401で返す", func(t *testing.T) {
		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		// webapp が発行する正規の JWT。既存のルートでは通るが、ここでは通さない
		jwt, err := generateToken(testApiTokenUid, secretKey)
		require.NoError(t, err)

		tests := []struct {
			name          string
			authorization string
		}{
			{"ヘッダが無い", ""},
			{"Bearerだけ", "Bearer "},
			{"存在しないトークン", "Bearer vsr_pat_BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"},
			{"webappのJWT", "Bearer " + jwt},
			{"Basic認証", "Basic dXNlcjpwYXNz"},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				allowAllUsers(t)
				acceptApiToken(t, "token-reject")

				ctx, w := newApiTokenContext(t, tt.authorization)

				RequiredApiTokenMiddleware()(ctx)

				// 403・404 は fail2ban が数えるので使わない
				require.True(t, ctx.IsAborted())
				require.Equal(t, http.StatusUnauthorized, w.Code)
				require.Empty(t, helper.GetUID(ctx))
			})
		}
	})

	t.Run("正常系_Bearerを付けずに平文だけを送っても検証へ渡り通過する", func(t *testing.T) {
		allowAllUsers(t)
		acceptApiToken(t, "token-no-bearer")

		// TrimPrefix は接頭辞が無ければ値を変えない。平文が正しければ通る(JWT の経路と同じ扱い)。
		ctx, w := newApiTokenContext(t, testApiTokenPlaintext)

		RequiredApiTokenMiddleware()(ctx)

		require.False(t, ctx.IsAborted())
		require.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("異常系_退会済みのユーザーのトークンは401で返す", func(t *testing.T) {
		setUserVerifierForTest(t, func(context.Context, string) (bool, error) { return false, nil })
		acceptApiToken(t, "token-withdrawn")

		ctx, w := newApiTokenContext(t, "Bearer "+testApiTokenPlaintext)

		RequiredApiTokenMiddleware()(ctx)

		require.True(t, ctx.IsAborted())
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("異常系_照会に失敗したら500で止める", func(t *testing.T) {
		allowAllUsers(t)
		setApiTokenVerifierForTest(t, func(context.Context, string) (string, string, bool, error) {
			return "", "", false, errors.New("db down")
		})

		ctx, w := newApiTokenContext(t, "Bearer "+testApiTokenPlaintext)

		RequiredApiTokenMiddleware()(ctx)

		require.True(t, ctx.IsAborted())
		require.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("異常系_照会先が未設定なら通さず500で止める", func(t *testing.T) {
		allowAllUsers(t)
		SetApiTokenVerifier(nil)

		ctx, w := newApiTokenContext(t, "Bearer "+testApiTokenPlaintext)

		RequiredApiTokenMiddleware()(ctx)

		// 検査を黙って省いて通す(fail open)ことはしない
		require.True(t, ctx.IsAborted())
		require.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("正常系_認証の照会には期限を付け後続のハンドラへは持ち越さない", func(t *testing.T) {
		var tokenCtx, userCtx context.Context

		setApiTokenVerifierForTest(t, func(ctx context.Context, _ string) (string, string, bool, error) {
			tokenCtx = ctx
			return "token-deadline", testApiTokenUid, true, nil
		})
		setUserVerifierForTest(t, func(ctx context.Context, _ string) (bool, error) {
			userCtx = ctx
			return true, nil
		})

		ctx, w := newApiTokenContext(t, "Bearer "+testApiTokenPlaintext)

		before := time.Now()
		RequiredApiTokenMiddleware()(ctx)

		require.False(t, ctx.IsAborted())
		require.Equal(t, http.StatusOK, w.Code)

		// トークンの照合にも、退会済みの確認にも、同じ期限が付いている
		for name, lookupCtx := range map[string]context.Context{"トークンの照合": tokenCtx, "退会済みの確認": userCtx} {
			require.NotNil(t, lookupCtx, name)

			deadline, ok := lookupCtx.Deadline()
			require.True(t, ok, name)
			require.WithinDuration(t, before.Add(apiTokenAuthTimeout), deadline, time.Second, name)

			// 認証が終わったら、照会用の ctx は片付ける
			require.ErrorIs(t, lookupCtx.Err(), context.Canceled, name)
		}

		// 後続のハンドラが受け取る要求の ctx には、認証用の期限を付けない
		// (付けると、MCP の処理が認証用の短い期限で止まる)
		_, ok := ctx.Request.Context().Deadline()
		require.False(t, ok)
		require.NoError(t, ctx.Request.Context().Err())
	})

	t.Run("異常系_照会が期限までに終わらなければ通さず500で止める", func(t *testing.T) {
		original := apiTokenAuthTimeout
		apiTokenAuthTimeout = 20 * time.Millisecond
		t.Cleanup(func() { apiTokenAuthTimeout = original })

		// DB が詰まっている(期限が来るまで返らない)。本物の照会は、期限が来るとその失敗を返す
		stuck := func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		}

		tests := []struct {
			name      string
			tokenErr  func(ctx context.Context) error
			activeErr func(ctx context.Context) error
		}{
			{"トークンの照合が詰まる", stuck, nil},
			{"退会済みの確認が詰まる", nil, stuck},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				setApiTokenVerifierForTest(t, func(ctx context.Context, _ string) (string, string, bool, error) {
					if tt.tokenErr != nil {
						return "", "", false, tt.tokenErr(ctx)
					}
					return "token-stuck", testApiTokenUid, true, nil
				})
				setUserVerifierForTest(t, func(ctx context.Context, _ string) (bool, error) {
					if tt.activeErr != nil {
						return false, tt.activeErr(ctx)
					}
					return true, nil
				})

				ctx, w := newApiTokenContext(t, "Bearer "+testApiTokenPlaintext)

				done := make(chan struct{})
				go func() {
					defer close(done)
					RequiredApiTokenMiddleware()(ctx)
				}()

				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Fatal("認証が期限を過ぎても戻らない")
				}

				// 確認できないまま通す(fail open)ことはしない
				require.True(t, ctx.IsAborted())
				require.Equal(t, http.StatusInternalServerError, w.Code)
			})
		}
	})

	t.Run("異常系_同じトークンの要求が上限を超えたら429で返し別のトークンは巻き込まない", func(t *testing.T) {
		allowAllUsers(t)

		// 平文ごとに別のトークン ID を返す(同じ利用者の2本のトークン)
		setApiTokenVerifierForTest(t, func(_ context.Context, plaintext string) (string, string, bool, error) {
			switch plaintext {
			case "vsr_pat_busy":
				return "token-busy", testApiTokenUid, true, nil
			case "vsr_pat_idle":
				return "token-idle", testApiTokenUid, true, nil
			}

			return "", "", false, nil
		})

		call := func(plaintext string) int {
			ctx, w := newApiTokenContext(t, "Bearer "+plaintext)
			RequiredApiTokenMiddleware()(ctx)

			return w.Code
		}

		for i := 0; i < ApiTokenRequestsPerMinute; i++ {
			require.Equal(t, http.StatusOK, call("vsr_pat_busy"), "%d回目", i+1)
		}

		require.Equal(t, http.StatusTooManyRequests, call("vsr_pat_busy"))
		require.Equal(t, http.StatusOK, call("vsr_pat_idle"))
	})
}

func TestApiTokenFromAuthorization(t *testing.T) {
	const token = testApiTokenPlaintext

	tests := []struct {
		name   string
		header string
		want   string
	}{
		{"標準の形", "Bearer " + token, token},
		{"方式の名前が小文字", "bearer " + token, token},
		{"方式の名前が大文字", "BEARER " + token, token},
		{"空白が2つ", "Bearer  " + token, token},
		{"前後に空白", "  Bearer " + token + " \t", token},
		{"方式の名前なし", token, token},
		{"空", "", ""},
		// 値が無いものは、何が返っても形が違うので検証で落ちる
		{"方式の名前だけ", "Bearer ", "Bearer"},
		{"方式の名前だけで空白なし", "Bearer", "Bearer"},
		// 別の方式はそのまま検証へ渡り、形が違うので落ちる
		{"Basic", "Basic dXNlcjpwYXNz", "Basic dXNlcjpwYXNz"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, apiTokenFromAuthorization(tt.header))
		})
	}
}

package internal

import (
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
	"github.com/vsrecorder/core-apiserver/internal/logging"
)

// MaxRequestBodyBytes はリクエストボディとして受け付ける最大サイズ。
// メモ欄などを含めても十分な余裕がある一方、巨大なJSONによってメモリを
// 圧迫されることを防げる大きさとして 1MiB を採用している。
const MaxRequestBodyBytes = 1 << 20

// BodySizeLimitMiddleware はリクエストボディをmaxBytesまでに制限する。
//
// 上限が無い場合、ShouldBindJSONはボディ全体をメモリへ読み込むため、
// 巨大なボディを送りつけるだけでメモリを枯渇させられる。上限を超えたボディは
// 読み取り時にエラーとなり、各バリデーションミドルウェアが400を返す。
func BodySizeLimitMiddleware(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)

		c.Next()
	}
}

func RequestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := uuid.NewString()

		c.Set("request_id", requestID)

		// request_id を Request の context にも載せる。controller が
		// ctx.Request.Context() を下層へ渡すことで、usecase / infrastructure の
		// ログにも同じ request_id が付き、1リクエストを層をまたいで追える。
		c.Request = c.Request.WithContext(
			logging.ContextWithRequestID(c.Request.Context(), requestID),
		)

		c.Writer.Header().Set("X-Request-ID", requestID)

		c.Next()
	}
}

// healthPath は死活確認の経路(cmd/core-apiserver の healthPath と同じ値)。
// docker の healthcheck が定期的に叩くため、アクセスログには残さない。
const healthPath = "/health"

// dbHealthPath は外形監視が DB まで届くかを確かめる経路(cmd/core-apiserver の dbHealthPath と同じ値)。
// 外形監視が定期的に叩くため、これもアクセスログには残さない。
const dbHealthPath = "/api/v1beta/health/db"

func AccessLogMiddleware(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		// 死活確認は30秒ごとに来る。通したままだと1日で数千行になり、
		// 調べたいログが埋もれる(応答できない状態は healthcheck の結果として
		// docker 側に残るので、ここで記録しなくても追える)。
		// DB の確認(dbHealthPath)も同じ扱い。ping の失敗は経路の側でエラーとしてログに残す。
		if c.Request.URL.Path == healthPath || c.Request.URL.Path == dbHealthPath {
			c.Next()
			return
		}

		startedAt := time.Now()

		// request_id と uid は ContextHandler が context から自動付与するため、
		// ここでは明示的に渡さない(渡すとJSONのキーが重複する)。
		logger.InfoContext(c.Request.Context(), "request started",
			slog.String("method", c.Request.Method),
			slog.String("url", c.Request.URL.String()),
		)

		defer func() {
			attrs := []any{
				slog.String("method", c.Request.Method),
				slog.String("url", c.Request.URL.String()),
				slog.Int("status_code", c.Writer.Status()),
				slog.Duration("latency", time.Since(startedAt)),
			}

			// player_id はバリデーションミドルウェアが設定するため、c.Next() 完了後で
			// あるこのdefer内でのみ参照できる。設定されないエンドポイントでは出力しない。
			if playerId := helper.GetPlayerId(c); playerId != "" {
				attrs = append(attrs, slog.String("player_id", playerId))
			}

			logger.InfoContext(c.Request.Context(), "request finished", attrs...)
		}()

		c.Next()
	}
}

// RecoveryMiddleware は panic を捕捉して 500 を返す。
//
// gin.Recovery() はスタックトレースを独自のテキスト形式で stderr へ書くため、
// 他のログと同じJSONとして集約・検索できない。gin側の書き出し先を nil にして
// その出力を止め、slog で JSON として出し直している。
// 応答は gin.Recovery() と同じくボディ無しの 500 のまま。
//
// なお書き出し先を nil にしたことで、クライアント切断(broken pipe)時に
// gin が出していたログも出なくなるが、これはクライアント都合の切断であり
// サーバ側で対処するものではない。
func RecoveryMiddleware(logger *slog.Logger) gin.HandlerFunc {
	return gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, recovered any) {
		logger.ErrorContext(c.Request.Context(), "panic recovered",
			slog.String("method", c.Request.Method),
			slog.String("url", c.Request.URL.String()),
			slog.Any("panic", recovered),
			// recover 済みでも、この defer はpanicしたフレームの上で動くため
			// スタックにはpanic発生箇所が含まれる。
			slog.String("stack", string(debug.Stack())),
		)

		c.AbortWithStatus(http.StatusInternalServerError)
	})
}

/*
 * CORSMiddleware は、ブラウザから別オリジンで呼ばれたときの許可を決める。
 *
 * ブラウザからこの API を直接呼ぶ経路は無い(webapp のサーバ経由で、同じオリジンの
 * /api/v1beta へ nginx が流す)。開発用の http://localhost:3000 は本番で許す理由が無いので
 * 外した(2026-10-31 のセキュリティ精査 L-1)。ローカルも https://local.vsrecorder.mobi 経由。
 *
 * exemptPaths に渡したパス(完全一致)は検査を通さない。gin-contrib/cors は、許可していない
 * オリジンの Origin ヘッダが付いた要求を、メソッドを問わず 403 で断る。MCP の経路
 * (controller.McpPath)は 403・404 を返さない決まりで(nginx の前段の fail2ban が数えて、
 * 預け先のサービスの送信元を締め出すため)、ブラウザで動く MCP クライアントが Origin を
 * 付けて来ると、正しいアクセスキーでも 403 になってしまう。
 *
 * 検査を外しても、別オリジンのブラウザから読めるようにはならない。CORS の応答ヘッダを
 * 一切返さないので、ブラウザは事前確認(OPTIONS)の段階で止める。そもそも MCP の経路は
 * Bearer のアクセスキーだけで認証し、ブラウザが自動で付ける資格情報(cookie)を使わないので、
 * 利用者のブラウザを踏み台にした要求は成り立たない。
 */
func CORSMiddleware(exemptPaths ...string) gin.HandlerFunc {
	handler := cors.New(cors.Config{
		AllowHeaders: []string{
			"Authorization",
			"Content-Type",
		},
		AllowMethods: []string{
			"GET",
			"POST",
			"PUT",
			"PATCH",
			"DELETE",
			"OPTIONS",
		},
		AllowOrigins: []string{
			"https://vsrecorder.mobi",
			"https://local.vsrecorder.mobi",
		},
		AllowCredentials: false,
		MaxAge:           1 * time.Hour,
	})

	exempt := make(map[string]struct{}, len(exemptPaths))
	for _, path := range exemptPaths {
		exempt[path] = struct{}{}
	}

	return func(c *gin.Context) {
		if _, ok := exempt[c.Request.URL.Path]; ok {
			return
		}

		handler(c)
	}
}

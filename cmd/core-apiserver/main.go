package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"github.com/vsrecorder/core-apiserver/internal"
	"github.com/vsrecorder/core-apiserver/internal/controller"
	"github.com/vsrecorder/core-apiserver/internal/controller/auth/authentication"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/postgres"
	"github.com/vsrecorder/core-apiserver/internal/logging"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
	"gorm.io/gorm"
)

const (
	ExitCodeOK = iota
	ExitCodeNG
)

const (
	relativePath = "/api/v1beta"
	appName      = "core-apiserver"

	// listenPort は HTTP を受けるポート。docker-compose.yml の ports と揃えること。
	listenPort = "8914"

	// healthPath は死活確認の経路。認証もDBアクセスも無い。
	healthPath = "/health"

	// healthCheckArg が渡された場合はサーバを起動せず、動いているプロセスへ
	// 死活確認だけを行って終了する(docker の healthcheck から使う)。
	healthCheckArg = "--health"
)

/*
 * runHealthCheck は自分自身の /health を叩き、応答できていれば 0 を返す。
 *
 * このイメージは distroless(gcr.io/distroless/static)で、shell も curl も wget も
 * 入っていない。そのため docker の healthcheck に書ける実行ファイルは、実質この
 * バイナリ自身しかない。CMD ["/core-apiserver", "--health"] の形で使う。
 *
 * DB は見ない。ここで判定したいのは「プロセスが起きて HTTP を受けられる」ことで、
 * DB の不調まで unhealthy に含めると、DB 復旧を待つあいだ `docker compose up --wait`
 * が終わらず、コンテナ自体は正常なのにデプロイが止まってしまう。
 */
func runHealthCheck() int {
	return runHealthCheckAt(listenPort)
}

// runHealthCheckAt は指定したポートの /health を叩く。
// ポートを引数にしているのは、テストが実際に待ち受けているサービスと衝突しないよう
// 空きポートを指せるようにするため(固定ポートだと、同じ機械で本体が動いているだけで落ちる)。
func runHealthCheckAt(port string) int {
	client := &http.Client{Timeout: 3 * time.Second}

	res, err := client.Get("http://127.0.0.1:" + port + healthPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "health check failed:", err)
		return ExitCodeNG
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "health check failed: status", res.StatusCode)
		return ExitCodeNG
	}

	return ExitCodeOK
}

/*
 * 外形監視が DB まで届くかを確かめる経路。webapp の /health(外形監視の口)から叩かれる。
 *
 *   GET /api/v1beta/health/db → 200 "ok"
 *                               503 "db unreachable" … DB に ping が通らない・時間切れ
 *
 * 死活の口は他にもあり、見ているものが違う。
 *   /livez    … nginx 自身が 200 を返す。GSLB の監視用(proxy リポジトリ)
 *   /health   … このサーバが HTTP を受けられるかだけ。DB は見ない(docker の healthcheck 用。
 *               DB まで見ると DB の不調でデプロイの待ち合わせが終わらなくなる。runHealthCheck を参照)
 *   ここ      … DB に ping が通るか。docker の healthcheck には使わないこと(同じ理由)
 *
 * /api/v1beta の下に置いているのは、本番の webapp が公開ドメイン(nginx)経由でこのサーバを呼ぶため。
 * nginx は /api/v1beta 配下しかこのサーバへ流さない。外からも叩けるが、返すのは "ok" か
 * "db unreachable" だけで、接続先やエラーの文言は出さない(ログにだけ残す)。
 * 認証は通さない(監視から叩けるように)。
 */
const dbHealthPath = relativePath + "/health/db"

// dbHealthTimeout は ping を待つ上限。webapp 側の待ち時間(3 秒)より短くして、
// webapp の時間切れ(api unreachable)ではなく db unreachable として見えるようにする。
const dbHealthTimeout = 2 * time.Second

// pinger は DB に ping を打てるもの(*sql.DB)。テストで差し替えるために切り出している。
type pinger interface {
	PingContext(ctx context.Context) error
}

func dbHealthHandler(db pinger) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		// 応答を覚えさせると障害や復旧を見誤るため、どこにもキャッシュさせない
		ctx.Header("Cache-Control", "no-store")

		c, cancel := context.WithTimeout(ctx.Request.Context(), dbHealthTimeout)
		defer cancel()

		if err := db.PingContext(c); err != nil {
			slog.ErrorContext(ctx.Request.Context(), "db health check failed", logging.Err(err))
			ctx.String(http.StatusServiceUnavailable, "db unreachable")
			return
		}

		ctx.String(http.StatusOK, "ok")
	}
}

// jwtSecretMinLength はVSRECORDER_JWT_SECRETに要求する最小文字数。
// HS256の鍵として妥当な強度(256bit相当)を下回る値を弾く。
const jwtSecretMinLength = 32

// validateJWTSecret はJWTの署名鍵として安全に使える値かを確認する。
//
// 未設定のまま起動すると、署名検証が空の鍵([]byte(""))で行われ、任意のuidを
// 名乗るトークンを誰でも偽造できてしまう。設定漏れは実行時に何のエラーも
// 出さないため、起動時に検知して落とす必要がある。
func validateJWTSecret(secret string) error {
	if secret == "" {
		return errors.New("VSRECORDER_JWT_SECRET is not set")
	}

	if len(secret) < jwtSecretMinLength {
		return fmt.Errorf(
			"VSRECORDER_JWT_SECRET must be at least %d characters, got %d",
			jwtSecretMinLength,
			len(secret),
		)
	}

	return nil
}

type APIServer struct {
	httpServer *http.Server
	db         *gorm.DB
}

// httpServerタイムアウト。タイムアウトを設定しない場合、ヘッダやボディを
// 少しずつ送り続ける接続(Slowloris)によってコネクションを占有され続ける。
const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 30 * time.Second
	writeTimeout      = 60 * time.Second
	idleTimeout       = 120 * time.Second
)

func NewAPIServer(addr string, handler http.Handler, db *gorm.DB) *APIServer {
	return &APIServer{
		httpServer: &http.Server{
			Addr:              addr,
			Handler:           handler,
			ReadHeaderTimeout: readHeaderTimeout,
			ReadTimeout:       readTimeout,
			WriteTimeout:      writeTimeout,
			IdleTimeout:       idleTimeout,
		},
		db: db,
	}
}

func (s *APIServer) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.httpServer.Addr)
	if err != nil {
		return fmt.Errorf("listen error: %w", err)
	}

	errCh := make(chan error, 1)

	go func() {
		if err := s.httpServer.Serve(ln); err != nil &&
			err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("http server error: %w", err)

	case <-ctx.Done():
		return s.Shutdown()
	}
}

func (s *APIServer) Shutdown() error {
	slog.Info("shutting down gracefully")

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := s.httpServer.Shutdown(ctx); err != nil {
		slog.ErrorContext(ctx, "server forced to shutdown", logging.Err(err))
		return err
	}

	slog.InfoContext(ctx, "cleanup: closing DB connection")

	if sqlDB, err := s.db.DB(); err != nil {
		slog.ErrorContext(ctx, "db close error", logging.Err(err))
	} else {
		if err := sqlDB.Close(); err != nil {
			slog.ErrorContext(ctx, "db close error", logging.Err(err))
		}
	}

	slog.InfoContext(ctx, "server exited cleanly")

	return nil
}

func main() {
	// 死活確認だけを行うモード。サーバも DB 接続も要らないので最初に処理する。
	if len(os.Args) > 1 && os.Args[1] == healthCheckArg {
		os.Exit(runHealthCheck())
	}

	// ロガーは何よりも先に初期化する。起動失敗(設定不備・DB接続失敗)は最も
	// 調べたいログなので、これらも他のログと同じJSON形式で出す必要がある。
	logger := logging.InitLogger(logging.Config{
		Level:   "info",
		AppName: appName,
	})

	// controller / usecase / infrastructure の各層は *slog.Logger をDIで受け取らず
	// slog のパッケージ関数を使うため、既定のロガーとして設定しておく。
	// これによりコンストラクタのシグネチャを変えずに全層でログを出力できる。
	slog.SetDefault(logger)

	// .env が無くても環境変数から設定できるため、読み込み失敗は起動を止めない。
	if err := godotenv.Load(); err != nil {
		slog.Warn("failed to load .env file", logging.Err(err))
	}

	if err := validateJWTSecret(os.Getenv("VSRECORDER_JWT_SECRET")); err != nil {
		slog.Error("failed to validate JWT secret", logging.Err(err))
		os.Exit(ExitCodeNG)
	}

	if _, err := config.LoadDefaultConfig(context.Background()); err != nil {
		slog.Error("failed to load default config", logging.Err(err))
		os.Exit(ExitCodeNG)
	}

	dbHostname := os.Getenv("DB_HOSTNAME")
	dbPort := os.Getenv("DB_PORT")
	userName := os.Getenv("DB_USER_NAME")
	userPassword := os.Getenv("DB_USER_PASSWORD")
	dbName := os.Getenv("DB_NAME")

	db, err := postgres.NewDB(dbHostname, dbPort, userName, userPassword, dbName)
	if err != nil {
		slog.Error("failed to connect database", logging.Err(err))
		os.Exit(ExitCodeNG)
	}

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()

	r.Use(
		internal.RequestIDMiddleware(),
		internal.AccessLogMiddleware(logger),
		internal.BodySizeLimitMiddleware(internal.MaxRequestBodyBytes),
		internal.RecoveryMiddleware(logger),
	)

	r.SetTrustedProxies(nil)
	// MCP の経路は CORS の検査を通さない(理由は internal.CORSMiddleware を参照)。
	r.Use(internal.CORSMiddleware(controller.McpPaths(relativePath)...))

	/*
	 * 死活確認。docker の healthcheck(--health)と、デプロイ後の待ち合わせから叩かれる。
	 *
	 * 認証もDBアクセスも持たせない。「応答できるか」だけを見る経路で、
	 * DB の状態まで混ぜると停止判定の意味が変わってしまう(runHealthCheck のコメント参照)。
	 *
	 * nginx は /api/v1beta 配下だけをこのサーバへ流すため、この経路は外部に露出しない。
	 */
	r.GET(healthPath, func(ctx *gin.Context) {
		ctx.String(http.StatusOK, "health")
	})

	// 外形監視(webapp の /health)が DB まで届くかを確かめる経路。上の /health とは役割が違う(dbHealthPath の説明を参照)
	sqlDB, err := db.DB()
	if err != nil {
		slog.Error("failed to get sql.DB", logging.Err(err))
		os.Exit(ExitCodeNG)
	}
	r.GET(dbHealthPath, dbHealthHandler(sqlDB))

	badgeEvaluation := usecase.NewBadgeEvaluation(
		infrastructure.NewBadgeDefinition(db),
		infrastructure.NewUserBadge(db),
		infrastructure.NewUserStreak(db),
		infrastructure.NewBadgeStats(db),
		infrastructure.NewNotification(db),
		infrastructure.NewChampionshipSeries(db),
		infrastructure.NewTransactionManager(db),
	)

	designationEvaluation := usecase.NewDesignationEvaluation(
		infrastructure.NewDesignation(db),
		infrastructure.NewDesignationStats(db),
		infrastructure.NewChampionshipSeries(db),
		infrastructure.NewNotification(db),
		infrastructure.NewUserPlayer(db),
	)

	environmentBadgeEvaluation := usecase.NewEnvironmentBadgeEvaluation(
		infrastructure.NewEnvironment(db),
		infrastructure.NewOfficialEventEnvironment(db),
		infrastructure.NewUserEnvironmentBadge(db),
		infrastructure.NewNotification(db),
		infrastructure.NewTransactionManager(db),
	)

	// 認証ミドルウェアは、トークンの uid が登録済みで退会していないユーザーかを確認する。
	// 未設定のままだと認証が必要な全ルートが 500 になる(fail closed)ので、ルート登録より前に置く。
	authentication.SetUserVerifier(usecase.NewActiveUserVerifier(infrastructure.NewUser(db)))

	controller.NewUser(
		logger,
		r,
		infrastructure.NewUser(db),
		usecase.NewUser(
			infrastructure.NewUser(db),
			infrastructure.NewRecord(db, logger),
			infrastructure.NewDeck(db),
			infrastructure.NewDeckCode(db),
			infrastructure.NewTag(db),
			infrastructure.NewUserFavoriteDeck(db),
			infrastructure.NewUserStreak(db),
			infrastructure.NewUserDailyActivity(db),
			infrastructure.NewUserBadge(db),
			infrastructure.NewUserEnvironmentBadge(db),
			infrastructure.NewNotification(db),
			infrastructure.NewUserPlayer(db),
			infrastructure.NewPushSubscription(db),
			infrastructure.NewPushDelivery(db),
			infrastructure.NewUserAcquisition(db),
			infrastructure.NewUserGym(db),
			infrastructure.NewDeckCodePost(db),
			infrastructure.NewApiToken(db),
			infrastructure.NewTransactionManager(db),
			badgeEvaluation,
		),
	).RegisterRoute(relativePath)

	// 大会情報は tonamel_events テーブルを先に引き、無いときだけ tonamel.com へ取りに行く
	// (未認証で叩ける経路なので、毎回外部サイトへ取りに行く作りにしない)。
	controller.NewTonamelEvent(
		r,
		usecase.NewTonamelEvent(
			infrastructure.NewTonamelEvent(logger),
			infrastructure.NewTonamelEventStore(db),
		),
	).RegisterRoute(relativePath)

	controller.NewOfficialEvent(
		r,
		usecase.NewOfficialEvent(
			infrastructure.NewOfficialEvent(db),
		),
	).RegisterRoute(relativePath)

	controller.NewShop(
		r,
		usecase.NewShop(
			infrastructure.NewShop(db),
			infrastructure.NewOfficialEvent(db),
		),
	).RegisterRoute(relativePath)

	controller.NewSiteStat(
		r,
		usecase.NewSiteStat(
			infrastructure.NewSiteStat(db),
		),
	).RegisterRoute(relativePath)

	controller.NewUserGym(
		r,
		usecase.NewUserGym(
			infrastructure.NewUserGym(db),
			infrastructure.NewShop(db),
			infrastructure.NewOfficialEvent(db),
			infrastructure.NewTransactionManager(db),
		),
	).RegisterRoute(relativePath)

	controller.NewUnofficialEvent(
		r,
		infrastructure.NewUnofficialEvent(db),
		usecase.NewUnofficialEvent(
			infrastructure.NewUnofficialEvent(db),
		),
	).RegisterRoute(relativePath)

	controller.NewDeck(
		logger,
		r,
		infrastructure.NewDeck(db),
		infrastructure.NewRecord(db, logger),
		usecase.NewDeck(
			infrastructure.NewDeck(db),
			infrastructure.NewDeckAsset(logger),
			infrastructure.NewUserFavoriteDeck(db),
			infrastructure.NewTag(db),
			infrastructure.NewTransactionManager(db),
			badgeEvaluation,
			infrastructure.NewDeckCodePost(db),
			infrastructure.NewDeckCode(db),
		),
	).RegisterRoute(relativePath)

	controller.NewDeckCode(
		logger,
		r,
		infrastructure.NewDeckCode(db),
		infrastructure.NewDeck(db),
		infrastructure.NewRecord(db, logger),
		usecase.NewDeckCode(
			infrastructure.NewDeckCode(db),
			infrastructure.NewDeck(db),
			infrastructure.NewDeckAsset(logger),
			infrastructure.NewTag(db),
			badgeEvaluation,
			infrastructure.NewTransactionManager(db),
			infrastructure.NewDeckCodePost(db),
		),
	).RegisterRoute(relativePath)

	controller.NewTag(
		r,
		infrastructure.NewTag(db),
		usecase.NewTag(
			infrastructure.NewTag(db),
		),
	).RegisterRoute(relativePath)

	controller.NewDeckCodePost(
		r,
		infrastructure.NewDeckCodePost(db),
		infrastructure.NewDeck(db),
		usecase.NewDeckCodePost(
			infrastructure.NewDeckCodePost(db),
			infrastructure.NewDeck(db),
			infrastructure.NewDeckCode(db),
			infrastructure.NewUser(db),
			infrastructure.NewEnvironment(db),
			infrastructure.NewChampionshipSeries(db),
			usecase.NewDesignation(
				infrastructure.NewDesignation(db),
				infrastructure.NewDesignationStats(db),
				infrastructure.NewChampionshipSeries(db),
				infrastructure.NewUserPlayer(db),
			),
			infrastructure.NewDeckCard(infrastructure.DeckCardAPIBaseURLFromEnv()),
		),
	).RegisterRoute(relativePath)

	controller.NewUserPlayer(
		logger,
		r,
		usecase.NewUserPlayer(
			infrastructure.NewUserPlayer(db),
			infrastructure.NewCityleagueResult(db),
			infrastructure.NewChampionshipSeries(db),
			infrastructure.NewTransactionManager(db),
		),
		infrastructure.NewChampionshipSeries(db),
		playersClubLinkingEnabled(),
	).RegisterRoute(relativePath)

	controller.NewRecord(
		r,
		infrastructure.NewRecord(db, logger),
		usecase.NewRecord(
			logger,
			infrastructure.NewRecord(db, logger),
			infrastructure.NewDeck(db),
			infrastructure.NewDeckCode(db),
			infrastructure.NewUnofficialEvent(db),
			infrastructure.NewTag(db),
			badgeEvaluation,
			designationEvaluation,
			infrastructure.NewTonamelEvent(logger),
			infrastructure.NewTonamelEventStore(db),
			infrastructure.NewTransactionManager(db),
			infrastructure.NewEnvironment(db),
			infrastructure.NewOfficialEventEnvironment(db),
			infrastructure.NewChampionshipSeries(db),
			infrastructure.NewStandardRegulation(db),
			usecase.WithRecordEnvironmentBadge(environmentBadgeEvaluation, infrastructure.NewMatch(db)),
		),
	).RegisterRoute(relativePath)

	controller.NewMatch(
		r,
		infrastructure.NewMatch(db),
		infrastructure.NewRecord(db, logger),
		usecase.NewMatch(
			infrastructure.NewMatch(db),
			infrastructure.NewRecord(db, logger),
			infrastructure.NewTag(db),
			badgeEvaluation,
			designationEvaluation,
			environmentBadgeEvaluation,
			infrastructure.NewTransactionManager(db),
		),
	).RegisterRoute(relativePath)

	controller.NewBadge(
		r,
		usecase.NewBadge(
			infrastructure.NewBadgeDefinition(db),
			infrastructure.NewUserBadge(db),
			infrastructure.NewBadgeStats(db),
			infrastructure.NewChampionshipSeries(db),
		),
		infrastructure.NewChampionshipSeries(db),
	).RegisterRoute(relativePath)

	controller.NewEnvironmentBadge(
		r,
		usecase.NewEnvironmentBadge(
			infrastructure.NewEnvironment(db),
			infrastructure.NewUserEnvironmentBadge(db),
		),
	).RegisterRoute(relativePath)

	controller.NewNotification(
		r,
		usecase.NewNotification(
			infrastructure.NewNotification(db),
		),
	).RegisterRoute(relativePath)

	controller.NewStreak(
		r,
		usecase.NewStreak(
			infrastructure.NewUserStreak(db),
		),
	).RegisterRoute(relativePath)

	controller.NewUserDailyActivity(
		r,
		usecase.NewUserDailyActivity(
			infrastructure.NewUserDailyActivity(db),
		),
	).RegisterRoute(relativePath)

	// Web Push(B-1)。購読の登録・解除と、端末からの到達・タップ計測。送出そのものは cmd 配下のバッチが行う
	controller.NewPushSubscription(
		r,
		usecase.NewPushSubscription(
			infrastructure.NewPushSubscription(db),
		),
	).RegisterRoute(relativePath)

	// 個人用アクセストークン(AI エージェントなど外部のサービスに預ける読み取り専用の鍵)と、
	// それで本人のデータを読む MCP エンドポイント。どちらも VSRECORDER_MCP_ENABLED が "true" の
	// ときだけ有効にする(未設定は無効。adr/personal-access-token-and-mcp.md の D6)。
	// そのうえで、VSRECORDER_MCP_ALLOWED_USER_IDS(カンマ区切りの uid)に書いた利用者にだけ許す
	// (公開の前に、運用者が本番のデータで確かめるため)。全員に許すには "*" を書く。
	// 空・未設定なら誰にも許さない(書き損じが全員に開く側へ倒れないように。controller.McpAccess)。
	// 無効のときも、発行済みのトークンの一覧と失効は使える。
	mcpAccess := controller.NewMcpAccess(
		os.Getenv("VSRECORDER_MCP_ENABLED"),
		os.Getenv("VSRECORDER_MCP_ALLOWED_USER_IDS"),
	)
	// どの状態で動いているかを、デプロイのあと docker logs で確かめられるようにする(uid は出さない)
	switch {
	case !mcpAccess.SwitchedOn():
		slog.Info("mcp is disabled")
	case mcpAccess.AllowsAllUsers():
		slog.Info("mcp is enabled for all users")
	case mcpAccess.AllowedUserCount() > 0:
		slog.Info("mcp is enabled for allowed users only", "allowed_users", mcpAccess.AllowedUserCount())
	default:
		// スイッチは入っているのに、許す利用者が書かれていない。設定の書き損じの可能性が高い
		slog.Warn("mcp is switched on but no users are allowed: set VSRECORDER_MCP_ALLOWED_USER_IDS to user ids, or * for all users")
	}

	// トークンで認証するルート(MCP)は、平文を usecase.ApiTokenVerifier に照会する。
	// 未設定のままだとそのルートが 500 になる(fail closed)ので、ルート登録より前に置く。
	authentication.SetApiTokenVerifier(usecase.NewApiTokenVerifier(infrastructure.NewApiToken(db)))

	controller.NewApiToken(
		r,
		usecase.NewApiToken(
			infrastructure.NewApiToken(db),
			infrastructure.NewTransactionManager(db),
		),
		mcpAccess,
	).RegisterRoute(relativePath)

	controller.NewMcp(
		r,
		usecase.NewMcp(
			infrastructure.NewMcpRecord(db),
			infrastructure.NewMcpDeck(db),
			infrastructure.NewMcpMatch(db),
			infrastructure.NewMatch(db),
			infrastructure.NewPokemonSpriteName(db),
			infrastructure.NewUserStat(db),
			infrastructure.NewDeckUsageStat(db),
			infrastructure.NewOpponentDeckUsageStat(db),
			infrastructure.NewUserStatHistory(db),
			infrastructure.NewEnvironment(db),
			infrastructure.NewOfficialEventEnvironment(db),
			infrastructure.NewChampionshipSeries(db),
			infrastructure.NewUserGym(db),
			infrastructure.NewOfficialEvent(db),
			// 称号とランクは、画面の称号のパネルと同じ判定を使う
			usecase.NewDesignation(
				infrastructure.NewDesignation(db),
				infrastructure.NewDesignationStats(db),
				infrastructure.NewChampionshipSeries(db),
				infrastructure.NewUserPlayer(db),
			),
			infrastructure.NewUser(db),
			infrastructure.NewUserPlayer(db),
			// get_deck_cards のカードリスト(デッキコードの公開に使っているものと同じ接続先)
			infrastructure.NewDeckCard(infrastructure.DeckCardAPIBaseURLFromEnv()),
		),
		mcpAccess,
		// 連携を止めている間は、称号の案内で「連携できます」と言わない
		playersClubLinkingEnabled(),
	).RegisterRoute(relativePath)

	controller.NewPushDelivery(
		r,
		usecase.NewPushDelivery(
			infrastructure.NewPushDelivery(db),
			// タップされた push のもとになったアプリ内通知を既読にするために使う
			infrastructure.NewNotification(db),
		),
	).RegisterRoute(relativePath)

	// 流入元の記録(施策0-4)。webapp の authorize() が新規登録の直後に1回だけ叩く
	controller.NewUserAcquisition(
		r,
		usecase.NewUserAcquisition(
			infrastructure.NewUserAcquisition(db),
		),
	).RegisterRoute(relativePath)

	controller.NewDesignation(
		r,
		usecase.NewDesignation(
			infrastructure.NewDesignation(db),
			infrastructure.NewDesignationStats(db),
			infrastructure.NewChampionshipSeries(db),
			infrastructure.NewUserPlayer(db),
		),
		infrastructure.NewChampionshipSeries(db),
	).RegisterRoute(relativePath)

	controller.NewEnvironment(
		r,
		infrastructure.NewEnvironment(db),
	).RegisterRoute(relativePath)

	controller.NewCityleagueSchedule(
		r,
		infrastructure.NewCityleagueSchedule(db),
	).RegisterRoute(relativePath)

	controller.NewChampionsleagueSchedule(
		r,
		usecase.NewChampionsleagueSchedule(
			infrastructure.NewChampionsleagueSchedule(db),
		),
	).RegisterRoute(relativePath)

	controller.NewCityleagueResult(
		r,
		infrastructure.NewCityleagueResult(db),
	).RegisterRoute(relativePath)

	controller.NewChampionsleagueResult(
		r,
		usecase.NewChampionsleagueResult(
			infrastructure.NewChampionsleagueResult(db),
		),
	).RegisterRoute(relativePath)

	controller.NewStandardRegulation(
		r,
		infrastructure.NewStandardRegulation(db),
	).RegisterRoute(relativePath)

	controller.NewRegulation(
		r,
		usecase.NewRegulation(
			infrastructure.NewRegulation(db),
		),
	).RegisterRoute(relativePath)

	controller.NewChampionshipSeries(
		r,
		infrastructure.NewChampionshipSeries(db),
	).RegisterRoute(relativePath)

	controller.NewUserStat(
		r,
		usecase.NewUserStat(
			infrastructure.NewUserStat(db),
			infrastructure.NewEnvironment(db),
			infrastructure.NewOfficialEventEnvironment(db),
			infrastructure.NewStandardRegulation(db),
			infrastructure.NewChampionshipSeries(db),
		),
		usecase.NewUserStatHistory(
			infrastructure.NewUserStatHistory(db),
			infrastructure.NewChampionshipSeries(db),
		),
	).RegisterRoute(relativePath)

	controller.NewDeckUsageStat(
		r,
		usecase.NewDeckUsageStat(
			infrastructure.NewDeckUsageStat(db),
			infrastructure.NewEnvironment(db),
			infrastructure.NewOfficialEventEnvironment(db),
			infrastructure.NewStandardRegulation(db),
			infrastructure.NewChampionshipSeries(db),
		),
	).RegisterRoute(relativePath)

	controller.NewKizuna(
		r,
		usecase.NewKizuna(
			infrastructure.NewKizuna(db),
		),
	).RegisterRoute(relativePath)

	controller.NewOpponentDeckUsageStat(
		r,
		usecase.NewOpponentDeckUsageStat(
			infrastructure.NewOpponentDeckUsageStat(db),
			infrastructure.NewEnvironment(db),
			infrastructure.NewOfficialEventEnvironment(db),
			infrastructure.NewStandardRegulation(db),
			infrastructure.NewChampionshipSeries(db),
		),
	).RegisterRoute(relativePath)

	controller.NewOldestRecord(
		r,
		usecase.NewOldestRecord(
			infrastructure.NewOldestRecord(db),
		),
	).RegisterRoute(relativePath)

	// 相手デッキの入力候補(全ユーザーの対戦結果からの集計)。自分の対戦が無い人向けの候補で、
	// これまで GET /matches を流用していた用途を置き換える。
	controller.NewOpponentDeckCandidate(
		r,
		usecase.NewOpponentDeckCandidate(
			infrastructure.NewOpponentDeckCandidate(db),
		),
	).RegisterRoute(relativePath)

	// 自分の対戦結果に付けた相手デッキの一覧と、同じ組み合わせの対戦をまとめて置き換える一括編集。
	controller.NewOpponentDeck(
		r,
		usecase.NewOpponentDeck(
			infrastructure.NewOpponentDeck(db),
		),
	).RegisterRoute(relativePath)

	// 活動ログのカレンダー。記録・対戦結果・デッキ・デッキコードと参照先のイベント情報を
	// まとめて返し、呼び出し側が記録1件ごとにAPIを呼ばずに済むようにする。
	controller.NewCalendar(
		r,
		usecase.NewCalendar(
			logger,
			infrastructure.NewCalendar(db),
			infrastructure.NewTonamelEventStore(db),
		),
	).RegisterRoute(relativePath)

	// プラットフォーム全体の週次デッキ使用率（公開・非会員閲覧可）。
	controller.NewWeeklyDeckUsageStat(
		r,
		usecase.NewWeeklyDeckUsageStat(
			infrastructure.NewWeeklyDeckUsageStat(db),
		),
	).RegisterRoute(relativePath)

	{
		ctx, stop := signal.NotifyContext(
			context.Background(),
			syscall.SIGINT,
			syscall.SIGTERM,
		)
		defer stop()

		server := NewAPIServer(":"+listenPort, r, db)

		if err := server.Start(ctx); err != nil {
			slog.ErrorContext(ctx, "server error", logging.Err(err))
			os.Exit(ExitCodeNG)
		}

		os.Exit(ExitCodeOK)
	}
}

// playersClubLinkingEnabled は、プレイヤーズクラブとの連携(プレイヤーIDの登録)を受け付けているかを返す。
// 運用者が USERS_PLAYERS_LINKING_ENABLED=false で一時的に止められる(悪用が続いたときのため)。
// 連携の API(controller.UserPlayer)と、MCP の称号の案内(controller.Mcp)が同じ値を見る。
func playersClubLinkingEnabled() bool {
	return os.Getenv("USERS_PLAYERS_LINKING_ENABLED") != "false"
}

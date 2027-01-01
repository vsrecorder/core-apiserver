// notify-weekly-report は、毎週月曜にユーザーへ「先週」の通知を作成する定期バッチ(施策P-2)。
//
//   - 先週(月〜日)に1戦以上記録した人: 先週のバトルレポート(/users/report/weeks/{先週の月曜})への
//     誘導。購読の有無によらずアプリ内通知を作り、push 購読者には push も送る(記録の配当)
//   - 先週0戦の push 購読者: 先週の環境ニュース(使用率1位・いちばん伸びたデッキ。/deck_meta へ)。
//     配当が無い週でも毎週何かが届く状態を作る。購読していない人には作らない
//     (見られないアプリ内通知でベルに未読が溜まるだけになるため)
//
// 「記録すると資産が貯まり、貯まると見返したくなる」ループの後半を、ユーザー任せにせず
// プロダクト側から毎週起動することを狙う(pmf-plan-2026-08-27.md 施策P-2 /
// P2_WEEKLY_REPORT_PLAN.md)。
//
// 判定は usecase.NotifyUser が行う: 対象週の戦績を集計して 1戦以上ならレポート、0戦なら
// 環境ニュース。同じ週の通知が既にあれば作らない。週をキーにしているため cron の多重起動でも、
// 同じ -week を指定して再実行しても二重には作らない。環境ニュースは反応の無い人(直近4回
// 未タップかつ4週以上記録なし)には隔週だけ送り、環境データが無い週は送らない。
//
// 想定運用: OSのcronから毎週月曜朝に起動する(crontab例は config/crontab 参照)。
// B-1(Web Push)導入後は、アプリ内通知を作った上で購読端末へ push も送る。
// .env の VAPID_* が未設定なら push は送らずアプリ内通知だけになる。
//
// 使い方:
//
//	# 送信せず対象者と件数だけ確認する(デフォルト。対象週は先週)
//	go run ./cmd/notify-weekly-report
//
//	# 実際に通知を作成する
//	go run ./cmd/notify-weekly-report -dry-run=false
//
//	# 対象週を指定する(週内の任意日でよい。過去週のバックフィルや検証用)
//	go run ./cmd/notify-weekly-report -week=2026-08-17
//
//	# 特定ユーザーのみ対象にする(検証用)
//	go run ./cmd/notify-weekly-report -user-id=xxxxx -dry-run=false
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"time"

	"github.com/joho/godotenv"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/batchreport"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/postgres"
	"github.com/vsrecorder/core-apiserver/internal/logging"
	"github.com/vsrecorder/core-apiserver/internal/slack"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

const appName = "notify-weekly-report"

const (
	ExitCodeOK = iota
	ExitCodeNG
)

const weekDateLayout = "2006-01-02"

func main() {
	// ログは cmd/core-apiserver と同じJSON形式に揃える。これを呼ばないと slog の
	// 既定ハンドラ(テキスト)のままになり、usecase 層のログから layer やソース位置が
	// 落ちて、cron のログだけ他と違う読み方を強いられる。
	slog.SetDefault(logging.InitLogger(logging.Config{
		Level:   "info",
		AppName: appName,
	}))

	dryRun := flag.Bool("dry-run", true, "true の場合、通知は作成せず対象者の確認のみ行う")
	targetUserId := flag.String("user-id", "", "指定した場合、そのユーザーのみを対象にする(未指定なら全対象ユーザー)")
	weekFlag := flag.String("week", "", "対象週(週内の任意日 YYYY-MM-DD)。未指定なら先週")
	notifySlack := flag.Bool("notify-slack", false, "true の場合、失敗した利用者がいたら SLACK_WEBHOOK_URL へ通知する")
	flag.Parse()

	// .env が無くても環境変数から設定できるため、読み込み失敗は起動を止めない。
	if err := godotenv.Load(); err != nil {
		slog.Warn("failed to load .env file", logging.Err(err))
	}

	slackWebhookURL := os.Getenv("SLACK_WEBHOOK_URL")
	// 通知するつもりで通知できない状態は、黙って流して終わるより早く気付きたい
	if *notifySlack && slackWebhookURL == "" {
		slog.Error("SLACK_WEBHOOK_URL is not set: -notify-slack requires it")
		os.Exit(ExitCodeNG)
	}

	// 失敗を知らせる先(-notify-slack を付けたときだけ)。データベースに繋がらないなど、利用者ごとの
	// 処理に入る前に止まったときにも使うので、ここで用意する
	var notifyFailure batchreport.Notifier
	if *notifySlack {
		notifyFailure = func(message string) error { return slack.Notify(slackWebhookURL, message) }
	}

	monday, err := resolveTargetMonday(*weekFlag, time.Now())
	if err != nil {
		slog.Error("invalid -week", slog.String("week", *weekFlag), logging.Err(err))
		os.Exit(ExitCodeNG)
	}
	week := monday.Format(weekDateLayout)
	fromDate, toDate := monday, monday.AddDate(0, 0, 7)

	db, err := postgres.NewDB(
		os.Getenv("DB_HOSTNAME"),
		os.Getenv("DB_PORT"),
		os.Getenv("DB_USER_NAME"),
		os.Getenv("DB_USER_PASSWORD"),
		os.Getenv("DB_NAME"),
	)
	if err != nil {
		slog.Error("failed to connect database", logging.Err(err))
		os.Exit(batchreport.Abort(appName, "データベースに接続できませんでした", notifyFailure))
	}

	pushSender := infrastructure.NewWebPushSender(
		os.Getenv("VAPID_PUBLIC_KEY"),
		os.Getenv("VAPID_PRIVATE_KEY"),
		os.Getenv("VAPID_SUBJECT"),
	)
	if !pushSender.Enabled() {
		slog.Warn("web push is disabled: VAPID_PUBLIC_KEY / VAPID_PRIVATE_KEY / VAPID_SUBJECT are not set. in-app notifications only")
	}
	pushNotifier := usecase.NewPushNotifier(
		infrastructure.NewPushSubscription(db),
		infrastructure.NewPushDelivery(db),
		pushSender,
	)

	notifier := usecase.NewWeeklyReportNotifier(
		infrastructure.NewUserStat(db),
		infrastructure.NewDeckUsageStat(db),
		infrastructure.NewNotification(db),
		pushNotifier,
		infrastructure.NewPushSubscription(db),
		infrastructure.NewPushDelivery(db),
		infrastructure.NewUserStreak(db),
		infrastructure.NewWeeklyDeckUsageStat(db),
		infrastructure.NewPokemonSpriteName(db),
	)

	ctx := context.Background()

	var userIds []string
	if *targetUserId != "" {
		userIds = []string{*targetUserId}
	} else {
		userIds, err = findCandidateUserIds(db, fromDate, toDate)
		if err != nil {
			slog.Error("failed to list candidate users", logging.Err(err))
			os.Exit(batchreport.Abort(appName, "対象の利用者の一覧を取得できませんでした", notifyFailure))
		}
	}

	// dry-run はメッセージではなく属性で出す(分岐させると grep の条件が増える)
	batchAttrs := []any{
		slog.String("week", week),
		slog.Int("candidate_users", len(userIds)),
		slog.Bool("dry_run", *dryRun),
	}
	slog.Info("sending weekly-report", batchAttrs...)

	sent := 0
	failed := 0
	skipped := batchreport.NewSkipCounter(
		usecase.NotifyOutcomeNoMatchesNoPush,
		usecase.NotifyOutcomePushUnresponsive,
		usecase.NotifyOutcomeNoEnvironmentData,
		usecase.NotifyOutcomeAlreadyNotified,
	)
	for _, userId := range userIds {
		outcome, err := notifier.NotifyUser(ctx, userId, week, *dryRun)
		if err != nil {
			slog.Error("failed to notify user",
				slog.String("user_id", userId), slog.String("week", week), logging.Err(err))
			failed++
			continue
		}
		if outcome != usecase.NotifyOutcomeNotified {
			skipped.Add(outcome)
			slog.Info("skipped user",
				slog.String("user_id", userId), slog.String("week", week), slog.String("reason", string(outcome)), slog.Bool("dry_run", *dryRun))
			continue
		}

		sent++
		slog.Info("notified user",
			slog.String("user_id", userId), slog.String("week", week), slog.Bool("dry_run", *dryRun))
	}

	completed := append(batchAttrs, slog.Int("notified_users", sent))
	completed = append(completed, skipped.Attrs()...)
	slog.Info("completed", append(completed, slog.Int("failed_users", failed))...)

	// 1 人でも失敗していたら、まとめを出して非 0 で終える(理由は internal/batchreport)
	os.Exit(batchreport.Finish(
		batchreport.Result{AppName: appName, Candidates: len(userIds), Failed: failed},
		notifyFailure,
	))
}

// resolveTargetMonday は対象週の月曜0時(ローカル時刻)を返す。
// week が空なら「先週」(now が属する週の1つ前)、指定があればその日が属する週に正規化する。
func resolveTargetMonday(week string, now time.Time) (time.Time, error) {
	if week == "" {
		return mondayOf(now).AddDate(0, 0, -7), nil
	}

	t, err := time.ParseInLocation(weekDateLayout, week, now.Location())
	if err != nil {
		return time.Time{}, err
	}

	return mondayOf(t), nil
}

// mondayOf は t が属する週(月曜始まり)の月曜0時を返す。usecase/week.go の weekRange と同じ基準。
func mondayOf(t time.Time) time.Time {
	// time.Weekday は日曜=0 ... 土曜=6 なので (weekday+6)%7 で月曜からの経過日数へ変換する
	offset := (int(t.Weekday()) + 6) % 7

	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location()).AddDate(0, 0, -offset)
}

// findCandidateUserIds は「対象週に開催日(event_date)を持つ記録があるユーザー」と
// 「生きている push 購読を持つユーザー」の和集合を候補として返す。
// 前者はレポート、後者は(0戦なら)環境ニュースの対象。「1戦以上あるか」「集計対象外
// (ignore_stats_flg)を除いて残るか」の最終判定は usecase.NotifyUser が戦績集計で行う。
func findCandidateUserIds(db *gorm.DB, fromDate, toDate time.Time) ([]string, error) {
	var recorded []string
	if tx := db.Table("records").
		Where("deleted_at IS NULL").
		Where("event_date >= ? AND event_date < ?", fromDate, toDate).
		Distinct("user_id").
		Pluck("user_id", &recorded); tx.Error != nil {
		return nil, tx.Error
	}

	var subscribed []string
	if tx := db.Table("push_subscriptions").
		Where("revoked_at IS NULL").
		Distinct("user_id").
		Pluck("user_id", &subscribed); tx.Error != nil {
		return nil, tx.Error
	}

	seen := make(map[string]struct{}, len(recorded)+len(subscribed))
	userIds := make([]string, 0, len(recorded)+len(subscribed))
	for _, id := range append(recorded, subscribed...) {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		userIds = append(userIds, id)
	}
	return userIds, nil
}

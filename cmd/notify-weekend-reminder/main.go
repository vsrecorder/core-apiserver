// notify-weekend-reminder は、今週まだ記録がなく Web Push を購読しているユーザーへ、
// 今週の記録を想起させる通知(アプリ内通知 + push)を作成する定期バッチ(施策 B-2)。
//
// サイト外から週次で呼び戻す最初の装置。B-5(ストリーク途切れ防止 nudge)がアプリ内通知
// だけでは「サイトに来ない人に届かない」問題を、push を配達手段にして解く
// (B1_B2_PUSH_NOTIFICATION_PLAN.md §5.5 / B1_EXECUTION_STEPS.md Step 2-1)。
//
// 判定は usecase.RemindUser が行う:
//   - 記録経験者(user_streaks に行がある)で、今週(月曜以降)まだ記録が無い
//   - 生きている push 購読がある(購読していない人には物理的に届かないため対象外)
//   - 今週まだ週末リマインドを作っていない(同一週の二重送信ガード。cron 多重起動でも安全)
//   - 今週まだ B-5(連続記録の途切れ防止・日曜 20:00)を受け取っていない
//   - 直近4回連続で未タップかつ記録も無い人は隔週(ISO偶数週)だけ送る
//
// 1ユーザー週2通の上限(週末リマインド + nudge)は push 送出側(usecase.PushNotifier)が守る。
//
// 想定運用: OSのcronから毎週日曜 21:00 JST に起動する(crontab例は config/crontab 参照)。
// 2026-12-14 までは金曜 20:00 だった。文言は日曜の夜に合わせてあるので、日曜以外に
// 実際に送ろうとすると(-dry-run=false)、送らずに止まり、-notify-slack なら Slack へ知らせる。
// cron の書き換え忘れで、金曜に「今夜のうちに…明日の朝8時に」が届くのを防ぐため。
// 検証などで日曜以外に送るときは -any-day を付ける。
// VAPID 鍵(.env の VAPID_*)が未設定なら push は送らず、アプリ内通知だけが作られる。
//
// 使い方:
//
//	# 送信せず対象者と件数だけ確認する(デフォルト)
//	go run ./cmd/notify-weekend-reminder
//
//	# 実際に通知を作成し push を送る
//	go run ./cmd/notify-weekend-reminder -dry-run=false
//
//	# 特定ユーザーのみ対象にする(検証用)
//	go run ./cmd/notify-weekend-reminder -user-id=xxxxx -dry-run=false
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

const appName = "notify-weekend-reminder"

const (
	ExitCodeOK = iota
	ExitCodeNG
)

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
	notifySlack := flag.Bool("notify-slack", false, "true の場合、失敗した利用者がいたら SLACK_WEBHOOK_URL へ通知する")
	anyDay := flag.Bool("any-day", false, "true の場合、日曜以外でも送る(検証用。文言は日曜の夜に合わせてある)")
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

	// 文言(「今夜のうちに…明日の朝8時に」)は日曜の夜に合わせてある。cron を日曜へ移し忘れたまま
	// 金曜に動くと、意味の通らない通知が届く。送る前に止める(確認だけの dry-run は止めない)
	if !*dryRun && !*anyDay && !isSendDay(time.Now()) {
		slog.Error("not sunday in Asia/Tokyo: refusing to send. move the cron entry to sunday 21:00, or pass -any-day",
			slog.String("weekday", time.Now().In(jst).Weekday().String()))
		os.Exit(batchreport.Abort(appName, "日曜ではないので送りませんでした(cron が日曜 21:00 になっているか確かめてください)", notifyFailure))
	}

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

	reminder := usecase.NewWeekendReminder(
		infrastructure.NewUserStreak(db),
		infrastructure.NewPushSubscription(db),
		infrastructure.NewPushDelivery(db),
		infrastructure.NewNotification(db),
		usecase.NewPushNotifier(
			infrastructure.NewPushSubscription(db),
			infrastructure.NewPushDelivery(db),
			pushSender,
		),
	)

	ctx := context.Background()

	var userIds []string
	if *targetUserId != "" {
		userIds = []string{*targetUserId}
	} else {
		userIds, err = findCandidateUserIds(db)
		if err != nil {
			slog.Error("failed to list candidate users", logging.Err(err))
			os.Exit(batchreport.Abort(appName, "対象の利用者の一覧を取得できませんでした", notifyFailure))
		}
	}

	// dry-run はメッセージではなく属性で出す(分岐させると grep の条件が増える)
	batchAttrs := []any{
		slog.Int("subscribed_users", len(userIds)),
		slog.Bool("dry_run", *dryRun),
	}
	slog.Info("sending weekend-reminder", batchAttrs...)

	sent := 0
	failed := 0
	skipped := batchreport.NewSkipCounter(
		usecase.NotifyOutcomeRecordedThisWeek,
		usecase.NotifyOutcomePushUnresponsive,
		usecase.NotifyOutcomeNeverRecorded,
		usecase.NotifyOutcomeNoPushSubscription,
		usecase.NotifyOutcomeStreakNudgeSent,
		usecase.NotifyOutcomeAlreadyNotified,
	)
	for _, userId := range userIds {
		outcome, err := reminder.RemindUser(ctx, userId, *dryRun)
		if err != nil {
			slog.Error("failed to remind user", slog.String("user_id", userId), logging.Err(err))
			failed++
			continue
		}
		if outcome != usecase.NotifyOutcomeNotified {
			skipped.Add(outcome)
			slog.Info("skipped user",
				slog.String("user_id", userId), slog.String("reason", string(outcome)), slog.Bool("dry_run", *dryRun))
			continue
		}

		sent++
		slog.Info("reminded user", slog.String("user_id", userId), slog.Bool("dry_run", *dryRun))
	}

	completed := append(batchAttrs, slog.Int("reminded_users", sent))
	completed = append(completed, skipped.Attrs()...)
	slog.Info("completed", append(completed, slog.Int("failed_users", failed))...)

	// 1 人でも失敗していたら、まとめを出して非 0 で終える(理由は internal/batchreport)
	os.Exit(batchreport.Finish(
		batchreport.Result{AppName: appName, Candidates: len(userIds), Failed: failed},
		notifyFailure,
	))
}

// jst は送る曜日の判定に使う。本番のプロセスはもともと JST で動いているが、TZ の設定に頼らない。
var jst = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Tokyo"); err == nil {
		return loc
	}
	return time.FixedZone("JST", 9*60*60)
}()

// isSendDay は、t が日本時間で日曜かどうかを返す。
func isSendDay(t time.Time) bool {
	return t.In(jst).Weekday() == time.Sunday
}

// findCandidateUserIds は生きている push 購読を持つユーザーを候補として返す。
// 「今週まだ記録が無いか」「今週送信済みか」の最終判定は usecase.RemindUser が行う。
func findCandidateUserIds(db *gorm.DB) ([]string, error) {
	var userIds []string
	tx := db.Table("push_subscriptions").
		Where("revoked_at IS NULL").
		Distinct("user_id").
		Pluck("user_id", &userIds)
	if tx.Error != nil {
		return nil, tx.Error
	}
	return userIds, nil
}

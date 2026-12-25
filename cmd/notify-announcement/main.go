// notify-announcement は、運営からのお知らせ(機能の提供の終了・仕様の変更など)を、利用者の
// アプリ内通知へ配る運用コマンド。定期実行はせず、知らせることがあるときに手で流す。
//
// 判定基準:
//
//   - 配る先は、退会していない利用者(users.deleted_at IS NULL)全員。-user-id を付けると
//     その 1 人だけ(文面と見え方を、先に自分のアカウントで確かめるとき)。
//   - 作るのはアプリ内通知(カテゴリ announcement。通知ベルではメガホンのアイコン)だけで、
//     push は送らない(理由は usecase.AnnouncementNotifierInterface)。
//   - タイトルと本文は必須。通知ベルではタイトルは 1 行・本文は 2 行までしか出ないので、
//     長い説明はリンク先(-link-url。サイト内のパス)のページに書き、本文は要点だけにする。
//   - 列幅(タイトル 128 文字・本文 256 文字・リンク先 256 文字)を超える指定と、サイトの外へ
//     出るリンク先は、配る前に弾く。
//
// 冪等性: 同じ本文のお知らせがすでに届いている人には作らない。途中で止まっても、同じ引数で
// 流し直せば残りの人から続く。本文を 1 文字でも変えると別のお知らせとして全員に届くので、
// 流し直すときは引数をそのまま使うこと。
//
// 利用者ごとに処理し、1 人の失敗では止めない。失敗が 1 人でもあれば非 0 で終わり、
// -notify-slack を付けていれば SLACK_WEBHOOK_URL へ知らせる。
//
// 使い方:
//
//	# 配る人数を確認する(既定は dry-run。書き込みなし)
//	go run ./cmd/notify-announcement -title "お知らせ" -body "本文" -link-url /path
//
//	# 自分にだけ配って、通知ベルでの見え方を確かめる
//	go run ./cmd/notify-announcement -title "お知らせ" -body "本文" -link-url /path -user-id <user_id> -dry-run=false
//
//	# 全員に配る
//	go run ./cmd/notify-announcement -title "お知らせ" -body "本文" -link-url /path -dry-run=false
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"

	"github.com/joho/godotenv"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/batchreport"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/postgres"
	"github.com/vsrecorder/core-apiserver/internal/logging"
	"github.com/vsrecorder/core-apiserver/internal/slack"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

const appName = "notify-announcement"

const (
	ExitCodeOK = iota
	ExitCodeNG
)

// findRecipientUserIds は、お知らせを配る利用者(退会していない人)の ID を登録の古い順に返す。
// userId が空でなければその 1 人に絞る(退会済み・未登録なら空で返る)。
func findRecipientUserIds(db *gorm.DB, userId string) ([]string, error) {
	query := db.Table("users").Where("deleted_at IS NULL")
	if userId != "" {
		query = query.Where("id = ?", userId)
	}

	userIds := []string{}
	if tx := query.Order("created_at, id").Pluck("id", &userIds); tx.Error != nil {
		return nil, tx.Error
	}

	return userIds, nil
}

func main() {
	// ログは cmd/core-apiserver と同じJSON形式に揃える。これを呼ばないと slog の
	// 既定ハンドラ(テキスト)のままになり、usecase 層のログから layer やソース位置が落ちる。
	slog.SetDefault(logging.InitLogger(logging.Config{
		Level:   "info",
		AppName: appName,
	}))

	dryRun := flag.Bool("dry-run", true, "true の場合、通知は作成せず配る人数を確認するだけにする")
	title := flag.String("title", "", "お知らせのタイトル(必須。通知ベルでは 1 行で、あふれた分は省略される)")
	body := flag.String("body", "", "お知らせの本文(必須。通知ベルでは 2 行までしか出ない)")
	linkUrl := flag.String("link-url", "", "通知を押したときの移動先(サイト内のパス。省略すると移動しない)")
	userId := flag.String("user-id", "", "指定した場合、その利用者にだけ配る")
	notifySlack := flag.Bool("notify-slack", false, "true の場合、1 人でも失敗したら SLACK_WEBHOOK_URL へ通知する")
	flag.Parse()

	announcement := usecase.Announcement{Title: *title, Body: *body, LinkUrl: *linkUrl}
	if err := announcement.Validate(); err != nil {
		slog.Error("invalid announcement", logging.Err(err))
		flag.Usage()
		os.Exit(ExitCodeNG)
	}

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

	// 失敗を知らせる先(-notify-slack を付けたときだけ)
	var notifyFailure batchreport.Notifier
	if *notifySlack {
		notifyFailure = func(message string) error { return slack.Notify(slackWebhookURL, message) }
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

	userIds, err := findRecipientUserIds(db, *userId)
	if err != nil {
		slog.Error("failed to list recipient users", logging.Err(err))
		os.Exit(batchreport.Abort(appName, "お知らせを配る利用者の一覧を取得できませんでした", notifyFailure))
	}
	// -user-id の打ち間違い(未登録・退会済み)を、0 人で正常終了させない
	if *userId != "" && len(userIds) == 0 {
		slog.Error("no active user matched", slog.String("target_user_id", *userId))
		os.Exit(ExitCodeNG)
	}

	// dry-run と対象は属性で出す(メッセージを分岐させると grep の条件が増える)。
	// target_user_id が空文字なら全員が対象。
	batchAttrs := []any{
		slog.String("title", announcement.Title),
		slog.String("body", announcement.Body),
		slog.String("link_url", announcement.LinkUrl),
		slog.String("target_user_id", *userId),
		slog.Int("candidate_users", len(userIds)),
		slog.Bool("dry_run", *dryRun),
	}
	slog.Info("sending announcement", batchAttrs...)

	notifier := usecase.NewAnnouncementNotifier(infrastructure.NewNotification(db))

	ctx := context.Background()
	sent := 0
	skipped := 0
	failed := 0
	for _, id := range userIds {
		ok, err := notifier.Notify(ctx, id, announcement, *dryRun)
		if err != nil {
			slog.Error("failed to notify user", slog.String("user_id", id), logging.Err(err))
			failed++
			continue
		}
		if ok {
			sent++
		} else {
			// すでに同じ本文のお知らせが届いている人(流し直したとき)
			skipped++
		}
	}

	slog.Info("completed", append(batchAttrs,
		slog.Int("notified_users", sent), slog.Int("skipped_users", skipped), slog.Int("failed_users", failed))...)

	// 失敗した利用者が 1 人でもいれば、まとめを出して非 0 で終える(理由は internal/batchreport)
	os.Exit(batchreport.Finish(batchreport.Result{AppName: appName, Candidates: len(userIds), Failed: failed}, notifyFailure))
}

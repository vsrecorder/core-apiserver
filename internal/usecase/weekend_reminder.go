package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

const (
	// NotificationCategoryReminder は週末リマインドの通知カテゴリ。
	// webapp 側の NotificationCategory / ベルのアイコン対応表と一致させる。
	NotificationCategoryReminder = "reminder"

	// 2026-12-14 に、金曜 20:00「今週末、対戦の予定は？」から日曜 21:00「今週の対戦、記録しましたか？」へ
	// 作り直した(engagement-weekly-2026-12-14.md)。金曜の夜はまだ対戦していないので、開いても
	// 記録するものが無い。10/26〜12/07週の7週で 189 件送ってタップは2件だった。
	//
	// 日曜 21:00 にした理由(本番 DB・直近8週):
	//   - 土日の対戦の記録は、当日21時までに 80〜81%、当日中に 88% が付く。残りは翌日以降になる。
	//     日曜の夜なら、土曜に付け忘れた分と日曜の分の両方に声をかけられる
	//   - 月曜 08:00 のバトルレポート(notify-weekly-report)は、先週に開催日(event_date)のある記録を
	//     持ち、対戦結果(不戦勝・不戦敗を除く)が1戦以上ある人へ届く。日曜の夜に対戦結果まで記録すれば、
	//     翌朝そのレポートが届く。購読者がいちばん開く通知で、それを記録する理由として本文に書ける
	//
	// 二重送信の判定はカテゴリ(reminder)で行う。見出しを変えた週に、古い見出しの通知を見落として
	// 2通目を作らないため(reminder カテゴリを作るのはこのバッチだけ)。
	//
	// リンク先は /records/create(B-5 と同じ)。宛先は全員が記録経験者で、最短フォーム
	// /records/quick は記録のあるユーザーを /records/create へリダイレクトする。その際に
	// SW が付けたタップ計測の ?pd= が落ち、タップが1件も記録されていなかった(2026-10-20 判明)。
	weekendReminderTitle   = "今週の対戦、記録しましたか？"
	weekendReminderBody    = "今夜のうちに今週の対戦結果を記録すると、明日の朝8時に今週のバトルレポートが届きます"
	weekendReminderLinkUrl = "/records/create"

	// weekendReminderDedupScanLimit は二重送信判定で遡って確認する直近通知の件数(B-5 と同じ考え方)。
	weekendReminderDedupScanLimit = 30
)

type WeekendReminderInterface interface {
	// RemindUser は「今週まだ記録が無く、push の購読がある記録経験者」へ、今週の記録を想起させる
	// 通知を1件作成して push する。同じ週に既に送っていれば作らない(冪等)。
	// 同じ週に B-5(連続記録の途切れ防止・日曜 20:00)を受け取った人にも送らない。
	// dryRun=true の場合は作成対象かどうかだけを返し、通知は作らない。
	// 作らなかった理由は NotifyOutcome で分かる。
	RemindUser(ctx context.Context, userId string, dryRun bool) (NotifyOutcome, error)
}

type WeekendReminder struct {
	userStreakRepo       repository.UserStreakInterface
	pushSubscriptionRepo repository.PushSubscriptionInterface
	pushDeliveryRepo     repository.PushDeliveryInterface
	notificationRepo     repository.NotificationInterface
	pushNotifier         PushNotifierInterface
}

func NewWeekendReminder(
	userStreakRepo repository.UserStreakInterface,
	pushSubscriptionRepo repository.PushSubscriptionInterface,
	pushDeliveryRepo repository.PushDeliveryInterface,
	notificationRepo repository.NotificationInterface,
	pushNotifier PushNotifierInterface,
) WeekendReminderInterface {
	return &WeekendReminder{
		userStreakRepo:       userStreakRepo,
		pushSubscriptionRepo: pushSubscriptionRepo,
		pushDeliveryRepo:     pushDeliveryRepo,
		notificationRepo:     notificationRepo,
		pushNotifier:         pushNotifier,
	}
}

func (u *WeekendReminder) RemindUser(ctx context.Context, userId string, dryRun bool) (NotifyOutcome, error) {
	streak, err := u.userStreakRepo.FindByUserId(ctx, userId)
	if err != nil {
		logError(ctx, err)
		if errors.Is(err, apperror.ErrRecordNotFound) {
			// まだ一度も記録していない人は「週末に記録を思い出させる」対象ではない
			return NotifyOutcomeNeverRecorded, nil
		}
		return "", err
	}

	now := timeNow()
	thisMonday := mondayOf(now)

	// 今週(またはそれ以降)に既に記録済みなら想起は不要
	if !streak.LastRecordedWeek.Before(thisMonday) {
		return NotifyOutcomeRecordedThisWeek, nil
	}

	// 購読が無い人には物理的に届かない。アプリ内通知だけ作っても B-5 と同じ問題
	// (サイトに来ないと見えない)を繰り返すので、購読者だけに絞る
	subscriptions, err := u.pushSubscriptionRepo.FindLiveByUserId(ctx, userId)
	if err != nil {
		logError(ctx, err)
		return "", err
	}
	if len(subscriptions) == 0 {
		return NotifyOutcomeNoPushSubscription, nil
	}

	already, reason, err := u.alreadyNotifiedThisWeek(ctx, userId, thisMonday)
	if err != nil {
		logError(ctx, err)
		return "", err
	}
	if already {
		return reason, nil
	}

	quiet, err := isPushUnresponsive(ctx, u.pushDeliveryRepo, userId, PushCampaignWeekendReminder, streak.LastRecordedWeek, thisMonday)
	if err != nil {
		logError(ctx, err)
		return "", err
	}
	// 反応の無い人には隔週だけ送る。毎週撃つのは許諾取り消しの最短経路
	if quiet && !isEvenWeek(thisMonday) {
		return NotifyOutcomePushUnresponsive, nil
	}

	if dryRun {
		return NotifyOutcomeNotified, nil
	}

	id, err := generateId()
	if err != nil {
		logError(ctx, err)
		return "", err
	}

	notification := entity.NewNotification(
		id,
		now,
		userId,
		NotificationCategoryReminder,
		weekendReminderTitle,
		weekendReminderBody,
		weekendReminderLinkUrl,
	)

	if err := u.notificationRepo.Save(ctx, notification); err != nil {
		logError(ctx, err)
		return "", err
	}

	// D2: アプリ内通知を作った上で push を撃つ。push の失敗で通知作成は巻き戻さない
	if _, err := u.pushNotifier.Deliver(ctx, notification, PushCampaignWeekendReminder); err != nil {
		logWarn(ctx, err)
	}

	return NotifyOutcomeNotified, nil
}

// alreadyNotifiedThisWeek は、今週(月曜以降)に既にこのリマインドか B-5 の途切れ防止通知を
// 作っているかを、どちらだったかと合わせて返す(両方あれば、先に見つかったほう)。
//
//   - このリマインド: 判定先を notifications にしているのは、push が上限や鍵未設定で送られなかった週でも
//     同じ週に2通目のアプリ内通知を作らないため。見出しではなくカテゴリで見るのは、見出しを変えた週に
//     古い見出しの通知を見落とさないため
//   - B-5: 日曜 20:00 に「連続記録がとぎれそうです」を受け取った人は、このリマインドの宛先
//     (今週まだ記録が無い購読者)と重なる。1時間おいて同じことを2回言わない。B-5 のほうが
//     その人に向けた具体的な内容なので、そちらを残す
func (u *WeekendReminder) alreadyNotifiedThisWeek(ctx context.Context, userId string, thisMonday time.Time) (bool, NotifyOutcome, error) {
	notifications, err := u.notificationRepo.FindByUserId(ctx, userId, weekendReminderDedupScanLimit)
	if err != nil {
		return false, "", err
	}

	for _, n := range notifications {
		if n.CreatedAt.Before(thisMonday) {
			continue
		}
		if n.Category == NotificationCategoryReminder {
			return true, NotifyOutcomeAlreadyNotified, nil
		}
		if n.Category == NotificationCategoryStreak && n.Title == streakNudgeTitle {
			return true, NotifyOutcomeStreakNudgeSent, nil
		}
	}

	return false, "", nil
}

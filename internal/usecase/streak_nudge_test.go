package usecase

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
)

// fixedNow は判定を安定させるための固定「現在時刻」。2026-07-26(日)。
// mondayOf(fixedNow) = 2026-07-20(月) が「今週の月曜」となる。
var fixedNow = time.Date(2026, 7, 26, 12, 0, 0, 0, time.Local)

// weeksAgoMonday は今週の月曜から n 週前の月曜(00:00)を返す。last_recorded_week の生成用。
func weeksAgoMonday(n int) time.Time {
	return mondayOf(fixedNow).AddDate(0, 0, -7*n)
}

func withFixedNow(t *testing.T) {
	t.Helper()
	original := timeNow
	timeNow = func() time.Time { return fixedNow }
	t.Cleanup(func() { timeNow = original })
}

func TestStreakNudge_NudgeUser(t *testing.T) {
	t.Run("正常系_2週あいてフリーズ残り1(今週が瀬戸際)なら通知を作成する", func(t *testing.T) {
		withFixedNow(t)
		mockCtrl := gomock.NewController(t)
		userStreakRepo := mock_repository.NewMockUserStreakInterface(mockCtrl)
		notificationRepo := mock_repository.NewMockNotificationInterface(mockCtrl)
		pushNotifier := &stubPushNotifier{sent: 1}
		u := NewStreakNudge(userStreakRepo, notificationRepo, pushNotifier)

		// 最後の記録が2週前・フリーズ残り1 → 今週書けば残り1枠で継続、書かなければ来週は
		// 空白2週になって残り1では埋められずリセット
		stored := entity.NewUserStreak("user-1", 3, 5, StreakMaxFreezeCount-1, 0, weeksAgoMonday(2), time.Now())
		userStreakRepo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(stored, nil)
		notificationRepo.EXPECT().FindByUserId(gomock.Any(), "user-1", streakNudgeDedupScanLimit).Return(nil, nil)

		var saved *entity.Notification
		notificationRepo.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, n *entity.Notification) error {
				saved = n
				return nil
			},
		)

		outcome, err := u.NudgeUser(context.Background(), "user-1", false)

		require.NoError(t, err)
		require.Equal(t, NotifyOutcomeNotified, outcome)
		require.NotNil(t, saved)
		require.Equal(t, NotificationCategoryStreak, saved.Category)
		require.Equal(t, streakNudgeTitle, saved.Title)
		require.Equal(t, streakNudgeLinkUrl, saved.LinkUrl)
		require.Contains(t, saved.Body, "3週連続") // current_weeks=3 が本文に反映される
		// 連続記録は対戦結果の付いた記録の週だけを数えるので、対戦結果まで入れるよう伝える
		require.Contains(t, saved.Body, "対戦結果を1件記録すると")
		// 通知を作った上で push を撃つ(D2)。配達手段の追加であり判定は変わらない
		require.Equal(t, []string{PushCampaignStreakNudge}, pushNotifier.campaigns())
	})

	t.Run("正常系_最終記録週がDB由来のUTC日付でも2週あきを正しく数えて通知する", func(t *testing.T) {
		withFixedNow(t)
		mockCtrl := gomock.NewController(t)
		userStreakRepo := mock_repository.NewMockUserStreakInterface(mockCtrl)
		notificationRepo := mock_repository.NewMockNotificationInterface(mockCtrl)
		pushNotifier := &stubPushNotifier{sent: 1}
		u := NewStreakNudge(userStreakRepo, notificationRepo, pushNotifier)

		// last_recorded_week は DATE カラムのため UTC の 0時 として読み出される。
		// ローカルの月曜 0時 との瞬間差で週数を取ると 9時間分短くなって1週少なく見え、
		// 「2週あき・フリーズ残り1」の瀬戸際の週を取りこぼしていた。
		m := weeksAgoMonday(2)
		utcMonday := time.Date(m.Year(), m.Month(), m.Day(), 0, 0, 0, 0, time.UTC)
		stored := entity.NewUserStreak("user-1", 3, 5, StreakMaxFreezeCount-1, 0, utcMonday, time.Now())
		userStreakRepo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(stored, nil)
		notificationRepo.EXPECT().FindByUserId(gomock.Any(), "user-1", streakNudgeDedupScanLimit).Return(nil, nil)
		notificationRepo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)

		outcome, err := u.NudgeUser(context.Background(), "user-1", false)

		require.NoError(t, err)
		require.Equal(t, NotifyOutcomeNotified, outcome)
	})

	t.Run("正常系_1週あいてフリーズ満杯(今週が瀬戸際)なら通知を作成する", func(t *testing.T) {
		withFixedNow(t)
		mockCtrl := gomock.NewController(t)
		userStreakRepo := mock_repository.NewMockUserStreakInterface(mockCtrl)
		notificationRepo := mock_repository.NewMockNotificationInterface(mockCtrl)
		pushNotifier := &stubPushNotifier{sent: 1}
		u := NewStreakNudge(userStreakRepo, notificationRepo, pushNotifier)

		// 先週記録・フリーズ満杯 → 今週書けば継続、書かなければ来週はフリーズが無く途切れる
		stored := entity.NewUserStreak("user-1", 6, 6, StreakMaxFreezeCount, 0, weeksAgoMonday(1), time.Now())
		userStreakRepo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(stored, nil)
		notificationRepo.EXPECT().FindByUserId(gomock.Any(), "user-1", streakNudgeDedupScanLimit).Return(nil, nil)
		notificationRepo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)

		outcome, err := u.NudgeUser(context.Background(), "user-1", false)

		require.NoError(t, err)
		require.Equal(t, NotifyOutcomeNotified, outcome)
	})

	t.Run("対象外_1週あいてフリーズ空きあり(まだ猶予がある)なら送らない", func(t *testing.T) {
		withFixedNow(t)
		mockCtrl := gomock.NewController(t)
		userStreakRepo := mock_repository.NewMockUserStreakInterface(mockCtrl)
		notificationRepo := mock_repository.NewMockNotificationInterface(mockCtrl)
		pushNotifier := &stubPushNotifier{sent: 1}
		u := NewStreakNudge(userStreakRepo, notificationRepo, pushNotifier)

		// 先週記録・フリーズ未使用 → 今週サボっても来週フリーズで救えるので瀬戸際ではない
		stored := entity.NewUserStreak("user-1", 2, 2, 0, 0, weeksAgoMonday(1), time.Now())
		userStreakRepo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(stored, nil)
		// isLastChanceThisWeek で早期に対象外となるため、通知の照会も保存も呼ばれない

		outcome, err := u.NudgeUser(context.Background(), "user-1", false)

		require.NoError(t, err)
		require.Equal(t, NotifyOutcomeStreakFreezeLeft, outcome)
	})

	t.Run("対象外_2週あいてもフリーズが2つ以上残っていれば(来週も救える)送らない", func(t *testing.T) {
		withFixedNow(t)
		mockCtrl := gomock.NewController(t)
		userStreakRepo := mock_repository.NewMockUserStreakInterface(mockCtrl)
		notificationRepo := mock_repository.NewMockNotificationInterface(mockCtrl)
		pushNotifier := &stubPushNotifier{sent: 1}
		u := NewStreakNudge(userStreakRepo, notificationRepo, pushNotifier)

		// 2週前が最後(空白1週)・フリーズ未使用(残り3) → 今週サボっても来週は空白2週を残り3で埋められる
		stored := entity.NewUserStreak("user-1", 3, 5, 0, 0, weeksAgoMonday(2), time.Now())
		userStreakRepo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(stored, nil)

		outcome, err := u.NudgeUser(context.Background(), "user-1", false)

		require.NoError(t, err)
		require.Equal(t, NotifyOutcomeStreakFreezeLeft, outcome)
	})

	t.Run("正常系_3週あいてフリーズ残り2(今週が瀬戸際)なら通知を作成する", func(t *testing.T) {
		withFixedNow(t)
		mockCtrl := gomock.NewController(t)
		userStreakRepo := mock_repository.NewMockUserStreakInterface(mockCtrl)
		notificationRepo := mock_repository.NewMockNotificationInterface(mockCtrl)
		pushNotifier := &stubPushNotifier{sent: 1}
		u := NewStreakNudge(userStreakRepo, notificationRepo, pushNotifier)

		// 3週前が最後(空白2週)・使用済み1(残り2) → 今週書けば残り2で埋めて継続、
		// 書かなければ来週は空白3週で残り2を超えリセット
		stored := entity.NewUserStreak("user-1", 4, 4, 1, 0, weeksAgoMonday(3), time.Now())
		userStreakRepo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(stored, nil)
		notificationRepo.EXPECT().FindByUserId(gomock.Any(), "user-1", streakNudgeDedupScanLimit).Return(nil, nil)
		notificationRepo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)

		outcome, err := u.NudgeUser(context.Background(), "user-1", false)

		require.NoError(t, err)
		require.Equal(t, NotifyOutcomeNotified, outcome)
	})

	t.Run("対象外_今週すでに記録済みなら送らない", func(t *testing.T) {
		withFixedNow(t)
		mockCtrl := gomock.NewController(t)
		userStreakRepo := mock_repository.NewMockUserStreakInterface(mockCtrl)
		notificationRepo := mock_repository.NewMockNotificationInterface(mockCtrl)
		pushNotifier := &stubPushNotifier{sent: 1}
		u := NewStreakNudge(userStreakRepo, notificationRepo, pushNotifier)

		stored := entity.NewUserStreak("user-1", 4, 4, 0, 0, weeksAgoMonday(0), time.Now())
		userStreakRepo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(stored, nil)

		outcome, err := u.NudgeUser(context.Background(), "user-1", false)

		require.NoError(t, err)
		require.Equal(t, NotifyOutcomeRecordedThisWeek, outcome)
	})

	t.Run("対象外_既に途切れている(3週あき)なら送らない", func(t *testing.T) {
		withFixedNow(t)
		mockCtrl := gomock.NewController(t)
		userStreakRepo := mock_repository.NewMockUserStreakInterface(mockCtrl)
		notificationRepo := mock_repository.NewMockNotificationInterface(mockCtrl)
		pushNotifier := &stubPushNotifier{sent: 1}
		u := NewStreakNudge(userStreakRepo, notificationRepo, pushNotifier)

		// 3週前が最後(空白2週)・残り1 → 空白を埋め切れず既に途切れている
		stored := entity.NewUserStreak("user-1", 5, 5, StreakMaxFreezeCount-1, 0, weeksAgoMonday(3), time.Now())
		userStreakRepo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(stored, nil)

		outcome, err := u.NudgeUser(context.Background(), "user-1", false)

		require.NoError(t, err)
		require.Equal(t, NotifyOutcomeStreakBroken, outcome)
	})

	t.Run("対象外_今週すでにnudge済みなら2通目を作らない", func(t *testing.T) {
		withFixedNow(t)
		mockCtrl := gomock.NewController(t)
		userStreakRepo := mock_repository.NewMockUserStreakInterface(mockCtrl)
		notificationRepo := mock_repository.NewMockNotificationInterface(mockCtrl)
		pushNotifier := &stubPushNotifier{sent: 1}
		u := NewStreakNudge(userStreakRepo, notificationRepo, pushNotifier)

		stored := entity.NewUserStreak("user-1", 3, 5, StreakMaxFreezeCount-1, 0, weeksAgoMonday(2), time.Now())
		userStreakRepo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(stored, nil)

		// 今週の月曜以降に作られた nudge(同一見出し)が既に存在する
		existing := entity.NewNotification(
			"n-1", mondayOf(fixedNow).AddDate(0, 0, 1), "user-1",
			NotificationCategoryStreak, streakNudgeTitle, "既存の通知", streakNudgeLinkUrl,
		)
		notificationRepo.EXPECT().FindByUserId(gomock.Any(), "user-1", streakNudgeDedupScanLimit).
			Return([]*entity.Notification{existing}, nil)
		// Save は呼ばれない

		outcome, err := u.NudgeUser(context.Background(), "user-1", false)

		require.NoError(t, err)
		require.Equal(t, NotifyOutcomeAlreadyNotified, outcome)
	})

	t.Run("正常系_先週のnudgeと今週の別見出しの通知は同一週の判定に含めない(2通目を抑止しない)", func(t *testing.T) {
		withFixedNow(t)
		mockCtrl := gomock.NewController(t)
		userStreakRepo := mock_repository.NewMockUserStreakInterface(mockCtrl)
		notificationRepo := mock_repository.NewMockNotificationInterface(mockCtrl)
		pushNotifier := &stubPushNotifier{sent: 1}
		u := NewStreakNudge(userStreakRepo, notificationRepo, pushNotifier)

		stored := entity.NewUserStreak("user-1", 3, 5, StreakMaxFreezeCount-1, 0, weeksAgoMonday(2), time.Now())
		userStreakRepo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(stored, nil)

		// 先週作られた nudge と、今週の別見出しの通知 → どちらも今週のnudge抑止には効かない
		// (dedupは見出しの一致だけで判定するため、他の通知が混ざっても取りこぼさない)。
		lastWeekNudge := entity.NewNotification(
			"n-old", weeksAgoMonday(1), "user-1",
			NotificationCategoryStreak, streakNudgeTitle, "先週の通知", streakNudgeLinkUrl,
		)
		otherTitle := entity.NewNotification(
			"n-other", mondayOf(fixedNow).AddDate(0, 0, 1), "user-1",
			NotificationCategoryWeeklyReport, weeklyReportTitle, "本文", "/users",
		)
		notificationRepo.EXPECT().FindByUserId(gomock.Any(), "user-1", streakNudgeDedupScanLimit).
			Return([]*entity.Notification{otherTitle, lastWeekNudge}, nil)
		notificationRepo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)

		outcome, err := u.NudgeUser(context.Background(), "user-1", false)

		require.NoError(t, err)
		require.Equal(t, NotifyOutcomeNotified, outcome)
	})

	t.Run("dry-run_対象でも通知は作成せず「通知した」を返す", func(t *testing.T) {
		withFixedNow(t)
		mockCtrl := gomock.NewController(t)
		userStreakRepo := mock_repository.NewMockUserStreakInterface(mockCtrl)
		notificationRepo := mock_repository.NewMockNotificationInterface(mockCtrl)
		pushNotifier := &stubPushNotifier{sent: 1}
		u := NewStreakNudge(userStreakRepo, notificationRepo, pushNotifier)

		stored := entity.NewUserStreak("user-1", 3, 5, StreakMaxFreezeCount-1, 0, weeksAgoMonday(2), time.Now())
		userStreakRepo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(stored, nil)
		notificationRepo.EXPECT().FindByUserId(gomock.Any(), "user-1", streakNudgeDedupScanLimit).Return(nil, nil)
		// Save は呼ばれない

		outcome, err := u.NudgeUser(context.Background(), "user-1", true)

		require.NoError(t, err)
		require.Equal(t, NotifyOutcomeNotified, outcome)
		// dry-run では push も撃たない
		require.Empty(t, pushNotifier.campaigns())
	})

	t.Run("対象外_ストリーク行が無いユーザーは送らない", func(t *testing.T) {
		withFixedNow(t)
		mockCtrl := gomock.NewController(t)
		userStreakRepo := mock_repository.NewMockUserStreakInterface(mockCtrl)
		notificationRepo := mock_repository.NewMockNotificationInterface(mockCtrl)
		pushNotifier := &stubPushNotifier{sent: 1}
		u := NewStreakNudge(userStreakRepo, notificationRepo, pushNotifier)

		userStreakRepo.EXPECT().FindByUserId(gomock.Any(), "user-1").Return(nil, apperror.ErrRecordNotFound)

		outcome, err := u.NudgeUser(context.Background(), "user-1", false)

		require.NoError(t, err)
		require.Equal(t, NotifyOutcomeNeverRecorded, outcome)
	})
}

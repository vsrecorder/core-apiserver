package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/vsrecorder/core-apiserver/internal/infrastructure"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

// 実DBで、退会していない利用者だけが配る先になり、作った通知が notifications の制約
// (列幅・既読の印と時刻の一致)を通り、流し直しても二重に届かないことを検証する。
// VSRECORDER_TEST_DATABASE_URL 未設定時はスキップ(make integration-test で実行される)。
func TestIntegrationNotifyAnnouncement(t *testing.T) {
	dsn := os.Getenv("VSRECORDER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("VSRECORDER_TEST_DATABASE_URL が未設定のためスキップ(make integration-test で実行できます)")
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)

	for _, table := range []string{"notifications", "users"} {
		require.NoError(t, db.Exec("TRUNCATE TABLE "+table+" CASCADE").Error)
	}

	now := time.Now().Local().Truncate(time.Microsecond)
	older := "user-uid-000000000000announce1"
	newer := "user-uid-000000000000announce2"
	withdrawn := "user-uid-000000000000announce3"

	require.NoError(t, db.Create(model.NewUser(newer, now, "あとから登録した人", "")).Error)
	require.NoError(t, db.Create(model.NewUser(older, now.Add(-time.Hour), "先に登録した人", "")).Error)
	require.NoError(t, db.Create(model.NewUser(withdrawn, now.Add(-2*time.Hour), "退会した人", "")).Error)
	require.NoError(t, db.Exec("UPDATE users SET deleted_at = ? WHERE id = ?", now, withdrawn).Error)

	t.Run("正常系_配る先は退会していない利用者で登録の古い順", func(t *testing.T) {
		userIds, err := findRecipientUserIds(db, "")
		require.NoError(t, err)
		require.Equal(t, []string{older, newer}, userIds)
	})

	t.Run("正常系_利用者を指定するとその1人だけで退会済みや未登録は空になる", func(t *testing.T) {
		userIds, err := findRecipientUserIds(db, newer)
		require.NoError(t, err)
		require.Equal(t, []string{newer}, userIds)

		userIds, err = findRecipientUserIds(db, withdrawn)
		require.NoError(t, err)
		require.Empty(t, userIds)

		userIds, err = findRecipientUserIds(db, "unknown-user")
		require.NoError(t, err)
		require.Empty(t, userIds)
	})

	t.Run("正常系_配った通知は未読のお知らせとして届き流し直しても増えない", func(t *testing.T) {
		notifier := usecase.NewAnnouncementNotifier(infrastructure.NewNotification(db))
		announcement := usecase.Announcement{
			Title:   "「みんなの公開デッキ」提供終了のお知らせ",
			Body:    "みんなの公開デッキは提供を終了しました。公開中だったデッキはすべて非公開になっています。",
			LinkUrl: "/shared_decks",
		}
		ctx := context.Background()

		// dry-run は対象として数えるだけ
		ok, err := notifier.Notify(ctx, older, announcement, true)
		require.NoError(t, err)
		require.True(t, ok)

		var count int64
		require.NoError(t, db.Model(&model.Notification{}).Count(&count).Error)
		require.Equal(t, int64(0), count)

		for _, id := range []string{older, newer} {
			ok, err := notifier.Notify(ctx, id, announcement, false)
			require.NoError(t, err)
			require.True(t, ok)
		}

		// 流し直し
		ok, err = notifier.Notify(ctx, older, announcement, false)
		require.NoError(t, err)
		require.False(t, ok, "同じ本文のお知らせは二重に作らない")

		var notifications []model.Notification
		require.NoError(t, db.Order("user_id").Find(&notifications).Error)
		require.Len(t, notifications, 2)
		require.Equal(t, older, notifications[0].UserId)
		require.Equal(t, "announcement", notifications[0].Category)
		require.Equal(t, announcement.Title, notifications[0].Title)
		require.Equal(t, announcement.Body, notifications[0].Body)
		require.Equal(t, "/shared_decks", notifications[0].LinkUrl)
		require.False(t, notifications[0].IsRead)
		require.Nil(t, notifications[0].ReadAt)
	})
}

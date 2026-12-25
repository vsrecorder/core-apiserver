package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
)

func TestAnnouncementValidate(t *testing.T) {
	valid := Announcement{Title: "お知らせ", Body: "本文", LinkUrl: "/shared_decks"}

	t.Run("正常系_タイトルと本文があればリンク先は空でもよい", func(t *testing.T) {
		require.NoError(t, valid.Validate())
		require.NoError(t, Announcement{Title: "お知らせ", Body: "本文"}.Validate())
	})

	t.Run("正常系_列幅ちょうどの長さは通す", func(t *testing.T) {
		a := Announcement{
			Title:   strings.Repeat("あ", 128),
			Body:    strings.Repeat("い", 256),
			LinkUrl: "/" + strings.Repeat("a", 255),
		}

		require.NoError(t, a.Validate())
	})

	for _, tt := range []struct {
		name         string
		announcement Announcement
	}{
		{"異常系_タイトルが空", Announcement{Title: " ", Body: "本文"}},
		{"異常系_本文が空", Announcement{Title: "お知らせ", Body: "\n"}},
		{"異常系_タイトルが列幅を超える", Announcement{Title: strings.Repeat("あ", 129), Body: "本文"}},
		{"異常系_本文が列幅を超える", Announcement{Title: "お知らせ", Body: strings.Repeat("い", 257)}},
		{"異常系_リンク先が列幅を超える", Announcement{Title: "お知らせ", Body: "本文", LinkUrl: "/" + strings.Repeat("a", 256)}},
		{"異常系_リンク先がパスでない", Announcement{Title: "お知らせ", Body: "本文", LinkUrl: "https://example.com/"}},
		{"異常系_リンク先が別オリジンへ解決される", Announcement{Title: "お知らせ", Body: "本文", LinkUrl: "//example.com"}},
		{"異常系_リンク先がバックスラッシュで別オリジンへ解決される", Announcement{Title: "お知らせ", Body: "本文", LinkUrl: "/\\example.com"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.ErrorIs(t, tt.announcement.Validate(), ErrInvalidAnnouncement)
		})
	}
}

func TestAnnouncementNotifier(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.Local)
	announcement := Announcement{
		Title:   "「みんなの公開デッキ」提供終了のお知らせ",
		Body:    "みんなの公開デッキは提供を終了しました。",
		LinkUrl: "/shared_decks",
	}

	setup := func(t *testing.T) (*mock_repository.MockNotificationInterface, AnnouncementNotifierInterface) {
		t.Helper()
		ctrl := gomock.NewController(t)
		notificationRepo := mock_repository.NewMockNotificationInterface(ctrl)

		return notificationRepo, NewAnnouncementNotifier(notificationRepo)
	}

	t.Run("正常系_お知らせのカテゴリで未読の通知を1通作る", func(t *testing.T) {
		overrideTimeNow(t, now)
		notificationRepo, notifier := setup(t)

		notificationRepo.EXPECT().ExistsByUserIdAndCategoryAndBody(gomock.Any(), "user-1", NotificationCategoryAnnouncement, announcement.Body).Return(false, nil)

		var saved *entity.Notification
		notificationRepo.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(
			func(ctx context.Context, n *entity.Notification) error {
				saved = n
				return nil
			},
		)

		ok, err := notifier.Notify(context.Background(), "user-1", announcement, false)

		require.NoError(t, err)
		require.True(t, ok)
		require.NotEmpty(t, saved.ID)
		require.Equal(t, "user-1", saved.UserId)
		require.Equal(t, "announcement", saved.Category)
		require.Equal(t, announcement.Title, saved.Title)
		require.Equal(t, announcement.Body, saved.Body)
		require.Equal(t, "/shared_decks", saved.LinkUrl)
		require.Equal(t, now, saved.CreatedAt)
		require.False(t, saved.IsRead)
	})

	t.Run("正常系_同じ本文のお知らせが届いている人には二重に作らない", func(t *testing.T) {
		notificationRepo, notifier := setup(t)

		notificationRepo.EXPECT().ExistsByUserIdAndCategoryAndBody(gomock.Any(), "user-1", NotificationCategoryAnnouncement, announcement.Body).Return(true, nil)

		ok, err := notifier.Notify(context.Background(), "user-1", announcement, false)

		require.NoError(t, err)
		require.False(t, ok)
	})

	t.Run("正常系_dry-run では対象として数えるだけで保存しない", func(t *testing.T) {
		notificationRepo, notifier := setup(t)

		notificationRepo.EXPECT().ExistsByUserIdAndCategoryAndBody(gomock.Any(), "user-1", NotificationCategoryAnnouncement, announcement.Body).Return(false, nil)

		ok, err := notifier.Notify(context.Background(), "user-1", announcement, true)

		require.NoError(t, err)
		require.True(t, ok)
	})

	t.Run("異常系_中身が配れる形でなければ何も引かずに失敗する", func(t *testing.T) {
		_, notifier := setup(t)

		ok, err := notifier.Notify(context.Background(), "user-1", Announcement{Title: "お知らせ"}, false)

		require.ErrorIs(t, err, ErrInvalidAnnouncement)
		require.False(t, ok)
	})

	t.Run("異常系_重複の確認に失敗したら保存しない", func(t *testing.T) {
		notificationRepo, notifier := setup(t)
		failure := errors.New("db down")

		notificationRepo.EXPECT().ExistsByUserIdAndCategoryAndBody(gomock.Any(), "user-1", NotificationCategoryAnnouncement, announcement.Body).Return(false, failure)

		ok, err := notifier.Notify(context.Background(), "user-1", announcement, false)

		require.ErrorIs(t, err, failure)
		require.False(t, ok)
	})

	t.Run("異常系_保存に失敗したら作っていないと返す", func(t *testing.T) {
		notificationRepo, notifier := setup(t)
		failure := errors.New("db down")

		notificationRepo.EXPECT().ExistsByUserIdAndCategoryAndBody(gomock.Any(), "user-1", NotificationCategoryAnnouncement, announcement.Body).Return(false, nil)
		notificationRepo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(failure)

		ok, err := notifier.Notify(context.Background(), "user-1", announcement, false)

		require.ErrorIs(t, err, failure)
		require.False(t, ok)
	})
}

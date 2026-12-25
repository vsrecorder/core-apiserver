package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

const (
	// NotificationCategoryAnnouncement は運営からのお知らせ(機能の提供の終了など)。
	// webapp の NotificationCategory と一致させる(通知ベルではメガホンのアイコンで出る)。
	NotificationCategoryAnnouncement = "announcement"

	// notifications の列幅(db/schema.sql)。超えると保存で落ちるので、配る前に確かめる。
	announcementTitleMaxLength   = 128
	announcementBodyMaxLength    = 256
	announcementLinkUrlMaxLength = 256
)

// ErrInvalidAnnouncement は、お知らせの中身が配れる形になっていないことを表す。
var ErrInvalidAnnouncement = errors.New("invalid announcement")

// Announcement は運営から利用者へ配るお知らせ 1 件ぶんの中身。
type Announcement struct {
	Title string
	Body  string
	// LinkUrl は通知を押したときの移動先(サイト内のパス)。空なら移動しない。
	LinkUrl string
}

// Validate は、お知らせを通知として保存できるかを確かめる。
//
// タイトルと本文は必須で、列幅に収まること。リンク先は空か、サイト内のパス("/" で始まり、
// "//" や "/\" で始まらない)であること。webapp は別オリジンへ解決されるリンクを無視するが
// (utils/url の isSameOriginPath)、押しても動かない通知を配らないよう、ここでも弾く。
func (a Announcement) Validate() error {
	if strings.TrimSpace(a.Title) == "" {
		return fmt.Errorf("%w: title is empty", ErrInvalidAnnouncement)
	}
	if strings.TrimSpace(a.Body) == "" {
		return fmt.Errorf("%w: body is empty", ErrInvalidAnnouncement)
	}
	if n := utf8.RuneCountInString(a.Title); n > announcementTitleMaxLength {
		return fmt.Errorf("%w: title is %d characters (max %d)", ErrInvalidAnnouncement, n, announcementTitleMaxLength)
	}
	if n := utf8.RuneCountInString(a.Body); n > announcementBodyMaxLength {
		return fmt.Errorf("%w: body is %d characters (max %d)", ErrInvalidAnnouncement, n, announcementBodyMaxLength)
	}
	if a.LinkUrl != "" {
		if n := utf8.RuneCountInString(a.LinkUrl); n > announcementLinkUrlMaxLength {
			return fmt.Errorf("%w: link url is %d characters (max %d)", ErrInvalidAnnouncement, n, announcementLinkUrlMaxLength)
		}
		if !strings.HasPrefix(a.LinkUrl, "/") || strings.HasPrefix(a.LinkUrl, "//") || strings.HasPrefix(a.LinkUrl, "/\\") {
			return fmt.Errorf("%w: link url must be a path on this site", ErrInvalidAnnouncement)
		}
	}

	return nil
}

// AnnouncementNotifierInterface は、運営からのお知らせを利用者のアプリ内通知へ配る。
//
// 作るのはアプリ内通知だけで、push は送らない。お知らせは記録の配当(レポート)や本人の行動に
// 結び付く通知と違って全員へ同じ文面が届くので、端末を鳴らすかどうかは別に決める
// (鳴らすと決めたら、ほかの通知と同じく PushNotifier を通す)。
type AnnouncementNotifierInterface interface {
	// Notify は userId へお知らせを 1 通作る。作った(dry-run なら、作る対象だった)なら true。
	// 同じ本文のお知らせがすでに届いていれば、何もせず false を返す(再実行しても二重に届かない)。
	Notify(ctx context.Context, userId string, announcement Announcement, dryRun bool) (bool, error)
}

type AnnouncementNotifier struct {
	notificationRepo repository.NotificationInterface
}

func NewAnnouncementNotifier(
	notificationRepo repository.NotificationInterface,
) AnnouncementNotifierInterface {
	return &AnnouncementNotifier{notificationRepo}
}

func (u *AnnouncementNotifier) Notify(ctx context.Context, userId string, announcement Announcement, dryRun bool) (bool, error) {
	if err := announcement.Validate(); err != nil {
		logError(ctx, err)
		return false, err
	}

	// 途中で止まって流し直したときに、すでに届いている人へ二重に作らない。
	// お知らせはリンク先を持たないこともあるので、本文で見分ける。
	exists, err := u.notificationRepo.ExistsByUserIdAndCategoryAndBody(ctx, userId, NotificationCategoryAnnouncement, announcement.Body)
	if err != nil {
		logError(ctx, err)
		return false, err
	}
	if exists {
		return false, nil
	}

	if dryRun {
		return true, nil
	}

	id, err := generateId()
	if err != nil {
		logError(ctx, err)
		return false, err
	}

	notification := entity.NewNotification(
		id,
		timeNow(),
		userId,
		NotificationCategoryAnnouncement,
		announcement.Title,
		announcement.Body,
		announcement.LinkUrl,
	)

	if err := u.notificationRepo.Save(ctx, notification); err != nil {
		logError(ctx, err)
		return false, err
	}

	return true, nil
}

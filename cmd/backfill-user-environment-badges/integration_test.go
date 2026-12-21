package main

// 実Postgresに対するスモークテスト。
//
// classifyBadgeChange は「DATE列(records.event_date)から読んだ値を TIMESTAMP列
// (user_environment_badges.achieved_at)へ保存して読み戻しても、格納された値としては
// 同じ」という前提に立っている。この前提は列型とドライバの組み合わせで決まるため、
// sqlmockや単体テストでは検証できない。ここが崩れると再実行のたびに全行を上書きし、
// -dry-run が差分の確認として機能しなくなる。
//
// 実行には VSRECORDER_TEST_DATABASE_URL(gormのpostgres DSN)が必要で、未設定の場合は
// スキップされる。`make integration-test` で使い捨てのPostgresを起動して実行できる。

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

func TestIntegrationClassifyBadgeChangeAfterRoundTrip(t *testing.T) {
	dsn := os.Getenv("VSRECORDER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("VSRECORDER_TEST_DATABASE_URL が未設定のためスキップ(make integration-test で実行できます)")
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)

	const (
		userId = "backfillEnvBadgeRoundTripUser"
		// records.id は VARCHAR(26)(ULID)のため26文字に収める。
		recordId = "01JBACKFILLENVBADGEROUND01"
		// environments はdb/schema.sqlで投入済みのものを使う。
		environmentId = "m6"
	)

	// 他のテストのデータを巻き込まないよう、TRUNCATEではなく自分が作った行だけ消す。
	t.Cleanup(func() {
		db.Exec("DELETE FROM user_environment_badges WHERE user_id = ?", userId)
		db.Exec("DELETE FROM records WHERE id = ?", recordId)
	})
	db.Exec("DELETE FROM user_environment_badges WHERE user_id = ?", userId)
	db.Exec("DELETE FROM records WHERE id = ?", recordId)

	// 記録が指す公式イベント(records.official_event_id は外部キー)。
	require.NoError(t, db.Exec(
		`INSERT INTO official_events (id, title, address, date) VALUES (1, 'テスト大会', '東京都', '2026-08-14') ON CONFLICT (id) DO NOTHING`,
	).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO records (id, created_at, updated_at, user_id, official_event_id, event_date)
		 VALUES (?, '2026-08-14 10:11:12', '2026-08-14 10:11:12', ?, 1, '2026-08-14')`,
		recordId, userId,
	).Error)

	var record model.Record
	require.NoError(t, db.Where("id = ?", recordId).First(&record).Error)

	ctx := context.Background()
	basisTime := usecase.RecordBasisTime(record.EventDate, record.CreatedAt)
	repo := infrastructure.NewUserEnvironmentBadge(db)
	require.NoError(t, repo.Save(ctx, entity.NewUserEnvironmentBadge(
		userId, environmentId, recordId, "", basisTime, record.CreatedAt,
	)))

	var saved model.UserEnvironmentBadge
	require.NoError(t, db.Where("user_id = ?", userId).First(&saved).Error)

	t.Run("正常系_保存して読み戻した行は上書き対象にならない", func(t *testing.T) {
		require.Equal(t, badgeChangeNone, classifyBadgeChange(&saved, basisTime, record.CreatedAt))
	})

	t.Run("前提_DATE列由来の値は読み戻すとLocationが変わる", func(t *testing.T) {
		// time.Equal(瞬間の一致)で比べていた頃は、この差で全行が上書き対象になっていた。
		// この前提が崩れた(＝Equalでも一致するようになった)場合は sameStoredTime を見直すこと。
		require.False(t, saved.AchievedAt.Equal(basisTime))
		require.Equal(t, basisTime.Format("2006-01-02 15:04:05"), saved.AchievedAt.Format("2006-01-02 15:04:05"))
	})

	t.Run("正常系_達成日時が動く行は上書き対象になる", func(t *testing.T) {
		moved := basisTime.AddDate(0, 0, -1)

		require.Equal(t, badgeChangeUpdate, classifyBadgeChange(&saved, moved, record.CreatedAt))
		require.Equal(t, []string{"achieved_at"}, changedFields(&saved, moved, record.CreatedAt))
	})
}

// 新しく付与するバッジには、同じトランザクションで獲得の通知も作る(既読・既読の時刻あり)。
// 以前は通知を作らず backfill-notifications を後から流す2段の作りで、2段目を流し忘れた
// バッジが通知の無いまま残っていた(2026-12-18 に本番で1件)。
func TestIntegrationBackfillCreatesNotificationForNewBadge(t *testing.T) {
	dsn := os.Getenv("VSRECORDER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("VSRECORDER_TEST_DATABASE_URL が未設定のためスキップ(make integration-test で実行できます)")
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)

	const (
		userId   = "backfillEnvBadgeNotifyUser"
		recordId = "01JBACKFILLENVBADGENOTIFY1"
		matchId  = "01JBACKFILLENVBADGENOTIFY2"
	)

	cleanup := func() {
		db.Exec("DELETE FROM notifications WHERE user_id = ?", userId)
		db.Exec("DELETE FROM user_environment_badges WHERE user_id = ?", userId)
		db.Exec("DELETE FROM matches WHERE id = ?", matchId)
		db.Exec("DELETE FROM records WHERE id = ?", recordId)
		db.Exec("DELETE FROM users WHERE id = ?", userId)
	}
	t.Cleanup(cleanup)
	cleanup()

	// m6(2026-07-31〜09-15)の公式イベントで対戦した利用者。環境バッジはまだ無い。
	require.NoError(t, db.Exec(
		`INSERT INTO users (id, created_at, updated_at) VALUES (?, '2026-08-01 09:00:00', '2026-08-01 09:00:00')`, userId,
	).Error)
	// 記録が指す公式イベント(records.official_event_id は外部キー)。
	require.NoError(t, db.Exec(
		`INSERT INTO official_events (id, title, address, date) VALUES (1, 'テスト大会', '東京都', '2026-08-14') ON CONFLICT (id) DO NOTHING`,
	).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO records (id, created_at, updated_at, user_id, official_event_id, event_date)
		 VALUES (?, '2026-08-14 10:11:12', '2026-08-14 10:11:12', ?, 1, '2026-08-14')`,
		recordId, userId,
	).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO matches (id, created_at, updated_at, record_id, user_id, bo3_flg, qualifying_round_flg, final_tournament_flg, victory_flg)
		 VALUES (?, '2026-08-14 10:20:30', '2026-08-14 10:20:30', ?, ?, false, false, false, true)`,
		matchId, recordId, userId,
	).Error)

	environmentRepo := infrastructure.NewEnvironment(db)
	officialEventEnvironmentRepo := infrastructure.NewOfficialEventEnvironment(db)
	badgeRepo := infrastructure.NewUserEnvironmentBadge(db)
	transactionManager := infrastructure.NewTransactionManager(db)
	evaluation := usecase.NewEnvironmentBadgeEvaluation(
		environmentRepo, officialEventEnvironmentRepo, badgeRepo, infrastructure.NewNotification(db), transactionManager,
	)
	user := &model.User{ID: userId}
	ctx := context.Background()

	run := func(dryRun bool) backfillStats {
		t.Helper()
		stats, err := backfillUser(ctx, db, environmentRepo, officialEventEnvironmentRepo, badgeRepo, evaluation, transactionManager, user, dryRun)
		require.NoError(t, err)
		return stats
	}
	countNotifications := func() int64 {
		var n int64
		require.NoError(t, db.Raw(`SELECT count(*) FROM notifications WHERE user_id = ?`, userId).Scan(&n).Error)
		return n
	}

	t.Run("正常系_dry-runではバッジも通知も作らない", func(t *testing.T) {
		require.Equal(t, 1, run(true).created)

		var badges int64
		require.NoError(t, db.Raw(`SELECT count(*) FROM user_environment_badges WHERE user_id = ?`, userId).Scan(&badges).Error)
		require.Zero(t, badges)
		require.Zero(t, countNotifications())
	})

	t.Run("正常系_新しく付けたバッジに既読の通知が付く", func(t *testing.T) {
		require.Equal(t, 1, run(false).created)

		var row struct {
			EnvironmentId  string
			NotificationId string
			IsRead         bool
			ReadAtIsSet    bool
			ReadAtIsCreate bool
			Category       string
		}
		require.NoError(t, db.Raw(`
			SELECT b.environment_id, b.notification_id, n.is_read, n.read_at IS NOT NULL AS read_at_is_set,
			       n.read_at = n.created_at AS read_at_is_create, n.category
			FROM user_environment_badges b JOIN notifications n ON n.id = b.notification_id
			WHERE b.user_id = ?`, userId).Scan(&row).Error)
		require.Equal(t, "m6", row.EnvironmentId)
		require.NotEmpty(t, row.NotificationId)
		require.True(t, row.IsRead)
		require.True(t, row.ReadAtIsSet)
		require.True(t, row.ReadAtIsCreate)
		require.Equal(t, "badge", row.Category)
		require.Equal(t, int64(1), countNotifications())
	})

	t.Run("正常系_再実行しても通知は増えない", func(t *testing.T) {
		stats := run(false)
		require.Zero(t, stats.created)
		require.Zero(t, stats.updated)
		require.Equal(t, int64(1), countNotifications())
	})
}

package infrastructure

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

// 連続記録(user_streaks)は対戦結果の付いた記録だけで数える。2026-12-18 の本番では、
// 対戦結果の無い未来の大会の記録(12/20・12/27)で、来週の分まで連続記録が伸びていた。
func TestIntegrationBadgeStatsFindMatchedRecordDates(t *testing.T) {
	db := setupIntegrationDB(t, "matches", "records")
	r := NewBadgeStats(db)
	ctx := context.Background()

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	const otherUid = "other-user-matched-dates"
	day := func(month time.Month, d int) time.Time {
		return time.Date(2026, month, d, 12, 0, 0, 0, time.Local)
	}

	createRecord := func(id string, userId string, eventDate time.Time, createdAt time.Time) {
		t.Helper()
		require.NoError(t, db.Create(&model.Record{
			ID: id, CreatedAt: createdAt, UpdatedAt: createdAt, UserId: userId, EventDate: eventDate,
		}).Error)
	}
	createMatch := func(id string, recordId string, userId string) {
		t.Helper()
		require.NoError(t, db.Create(&model.Match{
			ID: id, CreatedAt: day(6, 1), UpdatedAt: day(6, 1), RecordId: recordId, UserId: userId,
		}).Error)
	}

	// 対戦結果の付いた記録(数える)
	createRecord("rec-md-a", uid, day(6, 1), day(6, 1))
	createMatch("mat-md-a", "rec-md-a", uid)
	// 対戦結果の無い記録(数えない。先に作っておいた大会の記録など)
	createRecord("rec-md-b", uid, day(6, 8), day(6, 1))
	// 対戦結果を消した記録(数えない)
	createRecord("rec-md-c", uid, day(6, 15), day(6, 15))
	createMatch("mat-md-c", "rec-md-c", uid)
	require.NoError(t, db.Delete(&model.Match{ID: "mat-md-c"}).Error)
	// 消した記録(対戦結果が残っていても数えない)
	createRecord("rec-md-d", uid, day(6, 22), day(6, 22))
	createMatch("mat-md-d", "rec-md-d", uid)
	require.NoError(t, db.Delete(&model.Record{ID: "rec-md-d"}).Error)
	// 対戦日の無い記録に対戦結果が2件(created_at で1回だけ数える)
	require.NoError(t, db.Exec(
		`INSERT INTO records (id, created_at, updated_at, user_id, event_date) VALUES (?, ?, ?, ?, NULL)`,
		"rec-md-e", day(6, 29), day(6, 29), uid,
	).Error)
	createMatch("mat-md-e1", "rec-md-e", uid)
	createMatch("mat-md-e2", "rec-md-e", uid)
	// ほかの人の記録(数えない)
	createRecord("rec-md-f", otherUid, day(6, 8), day(6, 8))
	createMatch("mat-md-f", "rec-md-f", otherUid)

	asDays := func(dates []time.Time) []string {
		ret := make([]string, 0, len(dates))
		for _, d := range dates {
			ret = append(ret, d.Format("2006-01-02"))
		}
		sort.Strings(ret)
		return ret
	}

	t.Run("正常系_対戦結果の残っている記録の日付だけを返す", func(t *testing.T) {
		dates, err := r.FindMatchedRecordDatesByUserId(ctx, uid)
		require.NoError(t, err)
		require.Equal(t, []string{"2026-06-01", "2026-06-29"}, asDays(dates))
	})

	t.Run("正常系_記録数のマイルストーン用の日付は対戦結果の有無を問わない", func(t *testing.T) {
		dates, err := r.FindRecordDatesByUserId(ctx, uid, time.Time{}, time.Time{})
		require.NoError(t, err)
		require.Equal(t, []string{"2026-06-01", "2026-06-08", "2026-06-15", "2026-06-29"}, asDays(dates))
	})

	t.Run("正常系_対戦結果を足すとその記録も数える", func(t *testing.T) {
		createMatch("mat-md-b", "rec-md-b", uid)
		t.Cleanup(func() {
			require.NoError(t, db.Session(&gorm.Session{}).Unscoped().Delete(&model.Match{ID: "mat-md-b"}).Error)
		})

		dates, err := r.FindMatchedRecordDatesByUserId(ctx, uid)
		require.NoError(t, err)
		require.Equal(t, []string{"2026-06-01", "2026-06-08", "2026-06-29"}, asDays(dates))
	})
}

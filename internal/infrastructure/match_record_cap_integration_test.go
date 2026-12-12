package infrastructure

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

// 1つの記録に入れられる対戦結果の上限(usecase.MaxMatchesPerRecord)の土台を実DBで確かめる。
// 数え方(削除済み・ほかの記録を数えない)と、同じ記録への追加が直列になることは、モックでは分からない。
func TestIntegrationMatchLockAndCountByRecordId(t *testing.T) {
	db := setupIntegrationDB(t, "matches", "records")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	now := time.Now().Local().Truncate(time.Microsecond)

	for _, id := range []string{"rec-target", "rec-other"} {
		require.NoError(t, db.Create(&model.Record{ID: id, CreatedAt: now, UpdatedAt: now, UserId: uid, EventDate: now}).Error)
	}

	createMatch := func(id string, recordId string, deleted bool) {
		t.Helper()

		match := &model.Match{ID: id, CreatedAt: now, UpdatedAt: now, RecordId: recordId, UserId: uid}
		require.NoError(t, db.Create(match).Error)
		if deleted {
			require.NoError(t, db.Model(match).Update("deleted_at", gorm.DeletedAt{Time: now, Valid: true}).Error)
		}
	}

	createMatch("match-1", "rec-target", false)
	createMatch("match-2", "rec-target", false)
	createMatch("match-deleted", "rec-target", true)
	createMatch("match-other", "rec-other", false)

	repository := NewMatch(db)
	transactionManager := NewTransactionManager(db)

	t.Run("正常系_その記録の未削除の対戦結果だけを数える", func(t *testing.T) {
		for recordId, want := range map[string]int{"rec-target": 2, "rec-other": 1, "rec-none": 0} {
			require.NoError(t, transactionManager.Do(context.Background(), func(ctx context.Context) error {
				got, err := repository.LockAndCountByRecordId(ctx, recordId)
				require.NoError(t, err)
				require.Equal(t, want, got, recordId)

				return nil
			}))
		}
	})

	t.Run("正常系_同じ記録への追加は前のトランザクションが終わるまで待ち別の記録は待たない", func(t *testing.T) {
		held := make(chan struct{})    // 1つ目がロックを取った
		release := make(chan struct{}) // 1つ目を終わらせる
		firstDone := make(chan error, 1)

		go func() {
			firstDone <- transactionManager.Do(context.Background(), func(ctx context.Context) error {
				if _, err := repository.LockAndCountByRecordId(ctx, "rec-target"); err != nil {
					return err
				}

				close(held)
				<-release

				// ロックを持っている間に1件足す(2つ目は、これが確定してから数える)
				return dbFromContext(ctx, db).Create(&model.Match{
					ID: "match-3", CreatedAt: now, UpdatedAt: now, RecordId: "rec-target", UserId: uid,
				}).Error
			})
		}()

		select {
		case <-held:
		case <-time.After(10 * time.Second):
			t.Fatal("1つ目のトランザクションがロックを取れない")
		}

		// 別の記録は待たされない
		require.NoError(t, transactionManager.Do(context.Background(), func(ctx context.Context) error {
			got, err := repository.LockAndCountByRecordId(ctx, "rec-other")
			require.NoError(t, err)
			require.Equal(t, 1, got)

			return nil
		}))

		// 同じ記録は、1つ目が終わるまで待つ
		type counted struct {
			count int
			err   error
		}
		second := make(chan counted, 1)

		go func() {
			var got counted
			got.err = transactionManager.Do(context.Background(), func(ctx context.Context) error {
				count, err := repository.LockAndCountByRecordId(ctx, "rec-target")
				got.count = count

				return err
			})
			second <- got
		}()

		select {
		case got := <-second:
			t.Fatalf("1つ目が終わる前に数えられた(直列になっていない): %+v", got)
		case <-time.After(500 * time.Millisecond):
		}

		close(release)
		require.NoError(t, <-firstDone)

		select {
		case got := <-second:
			require.NoError(t, got.err)
			// 1つ目が足した1件を含めて数える(割り込んでいたら 2 のままになる)
			require.Equal(t, 3, got.count)
		case <-time.After(10 * time.Second):
			t.Fatal("1つ目が終わっても2つ目が戻らない")
		}
	})
}

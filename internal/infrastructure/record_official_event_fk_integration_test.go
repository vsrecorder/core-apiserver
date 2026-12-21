package infrastructure

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// records.official_event_id は official_events への外部キーを持つ。
// 公式イベント以外の記録は 0 ではなく NULL で保存し、読み出しでは従来どおり 0 で返す。
func TestIntegrationRecordOfficialEventForeignKey(t *testing.T) {
	db := setupIntegrationDB(t, "games", "match_pokemon_sprites", "matches", "records", "official_events")

	const officialEventId = 700101
	eventDate := time.Date(2026, 12, 20, 0, 0, 0, 0, time.Local)
	insertOfficialEvents(t, db, officialEventId)

	repo := NewRecord(db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()

	newRecord := func(id string, eventId uint, friendId string) *entity.Record {
		return &entity.Record{
			ID: id, CreatedAt: time.Now(), UserId: "zor5SLfEfwfZ90yRVXzlxBEFARy2",
			OfficialEventId: eventId, FriendId: friendId, EventDate: eventDate, RegulationId: entity.RegulationIdStandard,
		}
	}
	isNull := func(id string) bool {
		t.Helper()
		var ret bool
		require.NoError(t, db.Raw(`SELECT official_event_id IS NULL FROM records WHERE id = ?`, id).Scan(&ret).Error)
		return ret
	}

	t.Run("正常系_公式イベント以外の記録はNULLで保存し0で読み出す", func(t *testing.T) {
		require.NoError(t, repo.Save(ctx, newRecord("rec-fk-friend", 0, "friend-1")))
		require.True(t, isNull("rec-fk-friend"))

		ret, err := repo.FindById(ctx, "rec-fk-friend")
		require.NoError(t, err)
		require.Equal(t, uint(0), ret.OfficialEventId)
	})

	t.Run("正常系_公式イベントの記録を保存し別の種類へ付け替えるとNULLになる", func(t *testing.T) {
		require.NoError(t, repo.Save(ctx, newRecord("rec-fk-official", officialEventId, "")))
		ret, err := repo.FindById(ctx, "rec-fk-official")
		require.NoError(t, err)
		require.Equal(t, uint(officialEventId), ret.OfficialEventId)

		require.NoError(t, repo.Save(ctx, newRecord("rec-fk-official", 0, "friend-1")))
		require.True(t, isNull("rec-fk-official"))
	})

	t.Run("異常系_存在しない公式イベントの記録はErrInvalidReferenceになる", func(t *testing.T) {
		require.ErrorIs(t, repo.Save(ctx, newRecord("rec-fk-missing", 799999, "")), apperror.ErrInvalidReference)
	})

	t.Run("異常系_記録が参照している公式イベントは消せない", func(t *testing.T) {
		require.NoError(t, repo.Save(ctx, newRecord("rec-fk-used", officialEventId, "")))
		err := db.Exec(`DELETE FROM official_events WHERE id = ?`, officialEventId).Error
		require.ErrorContains(t, err, "records_official_event_id_fkey")
	})
}

package infrastructure

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

// 記録を保存すると、その記録の対戦のデッキとバージョンが記録と同じにそろう(Record.Save)。
// 2026-12-17 の本番では、記録のバージョンをあとで変えた対戦が古いバージョンを指したまま残り、
// そのバージョンを削除すると対戦の編集の保存が 404 になっていた。
func TestIntegrationRecordSaveSyncsMatchDecks(t *testing.T) {
	db := setupIntegrationDB(t, "games", "match_pokemon_sprites", "matches", "records")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	const recordId = "rec-deck-sync"
	const otherRecordId = "rec-deck-sync-other"

	past := time.Date(2026, 7, 1, 12, 0, 0, 0, time.Local)
	eventDate := time.Date(2026, 7, 15, 0, 0, 0, 0, time.Local)

	require.NoError(t, db.Create(&model.Record{
		ID: recordId, CreatedAt: past, UpdatedAt: past, UserId: uid, DeckId: "deck-old", DeckCodeId: "dc-old",
		EventDate: eventDate, RegulationId: entity.RegulationIdStandard,
	}).Error)
	require.NoError(t, db.Create(&model.Record{
		ID: otherRecordId, CreatedAt: past, UpdatedAt: past, UserId: uid, DeckId: "deck-other", DeckCodeId: "dc-other",
		EventDate: eventDate, RegulationId: entity.RegulationIdStandard,
	}).Error)

	createMatch := func(id string, recordId string, deckId string, deckCodeId string) {
		t.Helper()
		require.NoError(t, db.Create(&model.Match{
			ID: id, CreatedAt: past, UpdatedAt: past, RecordId: recordId, UserId: uid, DeckId: deckId, DeckCodeId: deckCodeId,
		}).Error)
	}
	// 記録と同じもの・古いバージョンのまま・デッキ未設定のまま(記録より先に作った対戦)
	createMatch("mat-sync-same", recordId, "deck-old", "dc-old")
	createMatch("mat-sync-stale", recordId, "deck-old", "dc-older")
	createMatch("mat-sync-empty", recordId, "", "")
	// 削除済みの対戦と、別の記録の対戦は動かさない
	createMatch("mat-sync-deleted", recordId, "deck-old", "dc-older")
	require.NoError(t, db.Exec(`UPDATE matches SET deleted_at = ? WHERE id = 'mat-sync-deleted'`, past).Error)
	createMatch("mat-sync-other", otherRecordId, "deck-zzz", "dc-zzz")

	type row struct {
		ID         string
		DeckId     string
		DeckCodeId string
		UpdatedAt  time.Time
	}
	read := func(id string) row {
		t.Helper()
		var r row
		require.NoError(t, db.Session(&gorm.Session{}).Raw(`SELECT id, deck_id, deck_code_id, updated_at FROM matches WHERE id = ?`, id).Scan(&r).Error)
		return r
	}

	repo := NewRecord(db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()

	record, err := repo.FindById(ctx, recordId)
	require.NoError(t, err)
	record.DeckId = "deck-new"
	record.DeckCodeId = "dc-new"
	require.NoError(t, repo.Save(ctx, record))

	for _, id := range []string{"mat-sync-same", "mat-sync-stale", "mat-sync-empty"} {
		got := read(id)
		require.Equal(t, "deck-new", got.DeckId, id)
		require.Equal(t, "dc-new", got.DeckCodeId, id)
		// 対戦そのものを編集したわけではないので、更新日時は動かさない
		require.True(t, got.UpdatedAt.Equal(past), "%s の updated_at が動いた: %v", id, got.UpdatedAt)
	}

	require.Equal(t, "dc-older", read("mat-sync-deleted").DeckCodeId)
	require.Equal(t, "dc-zzz", read("mat-sync-other").DeckCodeId)

	// デッキを外した記録では、対戦のデッキも外れる
	record.DeckId = ""
	record.DeckCodeId = ""
	require.NoError(t, repo.Save(ctx, record))
	require.Equal(t, "", read("mat-sync-stale").DeckId)
	require.Equal(t, "", read("mat-sync-stale").DeckCodeId)
}

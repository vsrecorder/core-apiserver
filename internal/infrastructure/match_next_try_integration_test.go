package infrastructure

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

// 「次に試すこと：」の行の取り出しを実DBで確かめる。持ち主・削除・開催日・デッキ・除く記録の絞り込みと、
// 並び順(開催日の新しい順)、行の中身が空のものを数えないことは、モックでは分からない。
func TestIntegrationMatchFindNextTriesByUserId(t *testing.T) {
	db := setupIntegrationDB(t, "match_pokemon_sprites", "matches", "records", "pokemon_sprites")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	const other = "otherUserIdxxxxxxxxxxxxxxxxxxx"

	now := time.Now().Local().Truncate(time.Microsecond)
	day := func(s string) time.Time {
		t.Helper()
		d, err := time.ParseInLocation("2006-01-02", s, time.Local)
		require.NoError(t, err)
		return d
	}

	createRecord := func(id, userId, deckId, eventDate string, deleted bool) {
		t.Helper()
		record := &model.Record{ID: id, CreatedAt: now, UpdatedAt: now, UserId: userId, DeckId: deckId, EventDate: day(eventDate)}
		require.NoError(t, db.Create(record).Error)
		if deleted {
			require.NoError(t, db.Model(record).Update("deleted_at", gorm.DeletedAt{Time: now, Valid: true}).Error)
		}
	}
	createMatch := func(id, recordId, userId, memo string, createdAt time.Time, deleted bool) {
		t.Helper()
		match := &model.Match{ID: id, CreatedAt: createdAt, UpdatedAt: createdAt, RecordId: recordId, UserId: userId, Memo: memo, OpponentsDeckInfo: "サーナイトex"}
		require.NoError(t, db.Create(match).Error)
		if deleted {
			require.NoError(t, db.Model(match).Update("deleted_at", gorm.DeletedAt{Time: now, Valid: true}).Error)
		}
	}

	createRecord("rec-new", uid, "deck-a", "2026-12-20", false)
	createRecord("rec-old", uid, "deck-a", "2026-12-13", false)
	createRecord("rec-deck-b", uid, "deck-b", "2026-12-18", false)
	createRecord("rec-too-old", uid, "deck-a", "2026-11-01", false)
	createRecord("rec-deleted", uid, "deck-a", "2026-12-21", true)
	createRecord("rec-other", other, "deck-a", "2026-12-21", false)

	createMatch("m-new-1", "rec-new", uid, "事故\n次に試すこと：ボス温存", now, false)
	createMatch("m-new-2", "rec-new", uid, "次に試すこと：ネストボールを先に", now.Add(time.Minute), false)
	createMatch("m-new-empty", "rec-new", uid, "次に試すこと：", now.Add(2*time.Minute), false)
	createMatch("m-new-midline", "rec-new", uid, "前回の次に試すこと：は無し", now.Add(3*time.Minute), false)
	createMatch("m-new-deleted", "rec-new", uid, "次に試すこと：消した対戦", now.Add(4*time.Minute), true)
	createMatch("m-old", "rec-old", uid, "次に試すこと:古い課題", now, false)
	createMatch("m-deck-b", "rec-deck-b", uid, "次に試すこと：別のデッキ", now, false)
	createMatch("m-too-old", "rec-too-old", uid, "次に試すこと：30日より前", now, false)
	createMatch("m-rec-deleted", "rec-deleted", uid, "次に試すこと：消した記録", now, false)
	createMatch("m-other", "rec-other", other, "次に試すこと：他人", now, false)

	// 相手のデッキのスプライト。m-new-2 は 1体目・2体目、m-new-1 は 2体目だけ、ほかは無し
	for _, sprite := range []model.PokemonSprite{{ID: "0282", Name: "サーナイト"}, {ID: "0475", Name: "エルレイド"}} {
		require.NoError(t, db.Create(&sprite).Error)
	}
	for _, s := range []model.MatchPokemonSprite{
		{MatchId: "m-new-2", Position: 1, PokemonSpriteId: "0282"},
		{MatchId: "m-new-2", Position: 2, PokemonSpriteId: "0475"},
		{MatchId: "m-new-1", Position: 2, PokemonSpriteId: "0475"},
	} {
		require.NoError(t, db.Create(&s).Error)
	}

	repository := NewMatch(db)
	since := day("2026-11-22")

	texts := func(t *testing.T, deckId, excludeRecordId string, limit int) []string {
		t.Helper()
		got, err := repository.FindNextTriesByUserId(context.Background(), uid, deckId, excludeRecordId, since, limit)
		require.NoError(t, err)
		ret := make([]string, 0, len(got))
		for _, g := range got {
			ret = append(ret, g.Text)
		}
		return ret
	}

	t.Run("正常系_自分の対戦だけを開催日の新しい順に返し、削除・古いもの・中身の空は含めない", func(t *testing.T) {
		require.Equal(t, []string{"ネストボールを先に", "ボス温存", "別のデッキ", "古い課題"}, texts(t, "", "", 10))
	})

	t.Run("正常系_デッキで絞る", func(t *testing.T) {
		require.Equal(t, []string{"ネストボールを先に", "ボス温存", "古い課題"}, texts(t, "deck-a", "", 10))
	})

	t.Run("正常系_除く記録を外す", func(t *testing.T) {
		require.Equal(t, []string{"古い課題"}, texts(t, "deck-a", "rec-new", 10))
	})

	t.Run("正常系_件数で切る", func(t *testing.T) {
		require.Equal(t, []string{"ネストボールを先に"}, texts(t, "", "", 1))
	})

	t.Run("正常系_開催日と対戦の情報を返す", func(t *testing.T) {
		got, err := repository.FindNextTriesByUserId(context.Background(), uid, "", "", since, 1)
		require.NoError(t, err)
		require.Len(t, got, 1)
		require.Equal(t, "m-new-2", got[0].MatchId)
		require.Equal(t, "rec-new", got[0].RecordId)
		require.Equal(t, "deck-a", got[0].DeckId)
		require.Equal(t, "2026-12-20", got[0].EventDate.Format("2006-01-02"))
		require.Equal(t, "サーナイトex", got[0].OpponentsDeckInfo)
		require.Len(t, got[0].PokemonSprites, 2)
		require.Equal(t, "0282", got[0].PokemonSprites[0].ID)
		require.Equal(t, uint(1), got[0].PokemonSprites[0].Position)
		require.Equal(t, "0475", got[0].PokemonSprites[1].ID)
		require.Equal(t, uint(2), got[0].PokemonSprites[1].Position)
	})

	t.Run("正常系_スプライトは付いている枠だけ返し、無ければ空", func(t *testing.T) {
		got, err := repository.FindNextTriesByUserId(context.Background(), uid, "deck-a", "", since, 3)
		require.NoError(t, err)
		require.Len(t, got, 3)
		// m-new-2・m-new-1・m-old の順
		require.Len(t, got[1].PokemonSprites, 1)
		require.Equal(t, "0475", got[1].PokemonSprites[0].ID)
		require.Equal(t, uint(2), got[1].PokemonSprites[0].Position)
		require.Empty(t, got[2].PokemonSprites)
		require.NotNil(t, got[2].PokemonSprites)
	})
}

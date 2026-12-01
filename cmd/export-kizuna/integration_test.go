package main

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/vsrecorder/core-apiserver/internal/infrastructure"
	"github.com/vsrecorder/core-apiserver/internal/kizunatool"
)

// findDecks の SQL は単体テストでは確かめられないため、実スキーマに流して
// 「退会したユーザー・削除したデッキを除き、ユーザー順・登録順で返す」ことを確かめる。
// あわせて、実際の集計（infrastructure.Kizuna）と組み合わせて書き出せることも確かめる。
func TestIntegrationExportKizuna(t *testing.T) {
	dsn := os.Getenv("VSRECORDER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("VSRECORDER_TEST_DATABASE_URL が未設定のためスキップ(make integration-test で実行できます)")
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)

	for _, table := range []string{"deck_pokemon_sprites", "games", "matches", "records", "deck_codes", "decks", "users"} {
		require.NoError(t, db.Exec("TRUNCATE TABLE "+table+" CASCADE").Error)
	}

	base := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	for _, u := range []struct {
		id      string
		deleted bool
	}{
		{"user-b", false},
		{"user-a", false},
		{"user-withdrawn", true},
	} {
		var deletedAt any
		if u.deleted {
			deletedAt = base
		}
		require.NoError(t, db.Exec(
			"INSERT INTO users (id, created_at, updated_at, deleted_at) VALUES (?, ?, ?, ?)",
			u.id, base, base, deletedAt).Error)
	}

	for _, d := range []struct {
		id, userId string
		offset     time.Duration
		deleted    bool
		archived   bool
	}{
		{"deck-a2", "user-a", 2 * time.Hour, false, true},
		{"deck-a1", "user-a", time.Hour, false, false},
		{"deck-a-deleted", "user-a", 3 * time.Hour, true, false},
		{"deck-b1", "user-b", time.Hour, false, false},
		{"deck-withdrawn", "user-withdrawn", time.Hour, false, false},
	} {
		var deletedAt, archivedAt any
		if d.deleted {
			deletedAt = base
		}
		if d.archived {
			archivedAt = base
		}
		require.NoError(t, db.Exec(
			"INSERT INTO decks (id, created_at, updated_at, deleted_at, archived_at, user_id, name, private_flg) VALUES (?, ?, ?, ?, ?, ?, ?, true)",
			d.id, base.Add(d.offset), base, deletedAt, archivedAt, d.userId, "テストデッキ").Error)
	}

	// pokemon_sprites は他の統合テストと共用の参照データなので、無ければ足すだけにする
	for _, id := range []string{"0006", "0025"} {
		require.NoError(t, db.Exec(
			"INSERT INTO pokemon_sprites (id, name) VALUES (?, ?) ON CONFLICT (id) DO NOTHING", id, "テスト"+id).Error)
	}
	for _, s := range []struct {
		deckId   string
		position int
		spriteId string
	}{
		{"deck-a1", 2, "0025"},
		{"deck-a1", 1, "0006"},
		{"deck-withdrawn", 1, "0006"},
		{"deck-a-deleted", 1, "0025"},
	} {
		require.NoError(t, db.Exec(
			"INSERT INTO deck_pokemon_sprites (deck_id, position, pokemon_sprite_id) VALUES (?, ?, ?)",
			s.deckId, s.position, s.spriteId).Error)
	}

	ctx := context.Background()

	t.Run("正常系_退会者と削除済みのデッキを除いてユーザー順・登録順で返す", func(t *testing.T) {
		rows, err := findDecks(ctx, db, "")
		require.NoError(t, err)

		ids := make([]string, 0, len(rows))
		for _, r := range rows {
			ids = append(ids, r.Id)
		}
		require.Equal(t, []string{"deck-a1", "deck-a2", "deck-b1"}, ids)
		require.True(t, rows[1].ArchivedAt.Valid)
		require.False(t, rows[0].ArchivedAt.Valid)
	})

	t.Run("正常系_ユーザーを指定できる", func(t *testing.T) {
		rows, err := findDecks(ctx, db, "user-b")
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.Equal(t, "deck-b1", rows[0].Id)
	})

	t.Run("正常系_退会者と削除済みのデッキのスプライトは引かない", func(t *testing.T) {
		// attachSprites は findDecks の結果に無いデッキを捨てるので、SQL の条件はここで直接確かめる
		rows, err := findDeckSprites(ctx, db, "")
		require.NoError(t, err)

		got := make([]string, 0, len(rows))
		for _, r := range rows {
			got = append(got, fmt.Sprintf("%s/%d/%s", r.DeckId, r.Position, r.PokemonSpriteId))
		}
		require.Equal(t, []string{"deck-a1/1/0006", "deck-a1/2/0025"}, got)

		one, err := findDeckSprites(ctx, db, "user-b")
		require.NoError(t, err)
		require.Empty(t, one)
	})

	t.Run("正常系_スプライトを枠の順に付ける", func(t *testing.T) {
		rows, err := findDecks(ctx, db, "")
		require.NoError(t, err)
		require.NoError(t, attachSprites(ctx, db, rows, ""))

		require.Equal(t, "deck-a1", rows[0].Id)
		require.Equal(t, []kizunatool.Sprite{{Id: "0006", Position: 1}, {Id: "0025", Position: 2}}, rows[0].Sprites)
		require.Empty(t, rows[1].Sprites)

		one, err := findDecks(ctx, db, "user-b")
		require.NoError(t, err)
		require.NoError(t, attachSprites(ctx, db, one, "user-b"))
		require.Empty(t, one[0].Sprites)
	})

	t.Run("正常系_実際の集計と組み合わせて書き出せる", func(t *testing.T) {
		rows, err := findDecks(ctx, db, "")
		require.NoError(t, err)
		require.NoError(t, attachSprites(ctx, db, rows, ""))

		export := buildExport(ctx, infrastructure.NewKizuna(db), rows, testPseudonymizer(t), 0)
		require.Equal(t, 0, export.FailedUsers)
		require.Len(t, export.Users, 2)
		require.Equal(t, 3, export.DeckCount())
		require.True(t, export.Users[0].Decks[1].Archived)
		require.Len(t, export.Users[0].Decks[0].Sprites, 2)
	})
}

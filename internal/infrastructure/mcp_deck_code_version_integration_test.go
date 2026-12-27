package infrastructure

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

// get_deck_cards が受け付けるのは、本人が自分のデッキに登録したデッキコードだけ。
// 受け付けたコードは公式サイトまで取りに行くので、ここが緩むと任意のコードの中継になる。
func TestIntegrationMcpDeckFindVersionByDeckCodeAndUserId(t *testing.T) {
	db := setupIntegrationDB(t, "deck_codes", "decks", "users")

	const (
		uid   = "cardsOwner00000000000000000001"
		other = "cardsOther00000000000000000002"
	)
	require.NoError(t, db.Exec(`INSERT INTO users (id, created_at, updated_at, name) VALUES (?, now(), now(), '本人'), (?, now(), now(), 'ほかの人')`, uid, other).Error)

	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	day := func(d int) time.Time { return base.AddDate(0, 0, d) }
	deleted := gorm.DeletedAt{Time: day(30), Valid: true}

	decks := []*model.Deck{
		{ID: "deck-a", CreatedAt: day(0), UpdatedAt: day(0), UserId: uid, Name: "リザードン"},
		{ID: "deck-b", CreatedAt: day(0), UpdatedAt: day(0), UserId: uid, Name: "ドラパルト"},
		{ID: "deck-gone", CreatedAt: day(0), UpdatedAt: day(0), UserId: uid, Name: "消したデッキ", DeletedAt: deleted},
		{ID: "deck-other", CreatedAt: day(0), UpdatedAt: day(0), UserId: other, Name: "ほかの人のデッキ"},
	}
	for _, deck := range decks {
		require.NoError(t, db.Create(deck).Error)
	}

	codes := []*model.DeckCode{
		// deck-a: 古い順に v1・v2・v3(v3 が最新)
		{ID: "dc-a1", CreatedAt: day(1), UpdatedAt: day(1), UserId: uid, DeckId: "deck-a", Code: "aaaaaa-111111-aaaaaa"},
		{ID: "dc-a2", CreatedAt: day(2), UpdatedAt: day(2), UserId: uid, DeckId: "deck-a", Code: "aaaaaa-222222-aaaaaa"},
		{ID: "dc-a3", CreatedAt: day(3), UpdatedAt: day(3), UserId: uid, DeckId: "deck-a", Code: "aaaaaa-333333-aaaaaa"},
		// 削除したバージョンは最新の判定にも数えない(削除した v4 があっても v3 が最新)
		{ID: "dc-a4", CreatedAt: day(4), UpdatedAt: day(4), UserId: uid, DeckId: "deck-a", Code: "aaaaaa-444444-aaaaaa", DeletedAt: deleted},
		// 同じコードを別のデッキにも登録した(deck-b のほうが新しい)
		{ID: "dc-b1", CreatedAt: day(5), UpdatedAt: day(5), UserId: uid, DeckId: "deck-b", Code: "aaaaaa-222222-aaaaaa"},
		{ID: "dc-b2", CreatedAt: day(6), UpdatedAt: day(6), UserId: uid, DeckId: "deck-b", Code: "bbbbbb-111111-bbbbbb"},
		// 削除したデッキのバージョン
		{ID: "dc-gone", CreatedAt: day(1), UpdatedAt: day(1), UserId: uid, DeckId: "deck-gone", Code: "gggggg-111111-gggggg"},
		// ほかの人が自分のデッキに登録したコード
		{ID: "dc-other", CreatedAt: day(1), UpdatedAt: day(1), UserId: other, DeckId: "deck-other", Code: "oooooo-111111-oooooo"},
		// 以前の不具合で、ほかの人のデッキに本人のバージョンが足されたもの(本人のデッキではない)
		{ID: "dc-stray", CreatedAt: day(1), UpdatedAt: day(1), UserId: uid, DeckId: "deck-other", Code: "ssssss-111111-ssssss"},
		// 本人のデッキに、ほかの人が足したバージョン(本人が登録したコードではない)
		{ID: "dc-intruder", CreatedAt: day(7), UpdatedAt: day(7), UserId: other, DeckId: "deck-a", Code: "iiiiii-111111-iiiiii"},
	}
	for _, code := range codes {
		require.NoError(t, db.Create(code).Error)
	}

	repo := NewMcpDeck(db)
	ctx := context.Background()

	t.Run("正常系_本人のデッキのバージョンと、そのデッキの最新かどうかを返す", func(t *testing.T) {
		tests := []struct {
			code string
			want *entity.McpDeckCodeVersion
		}{
			{"aaaaaa-111111-aaaaaa", &entity.McpDeckCodeVersion{DeckId: "deck-a", DeckName: "リザードン", CreatedOn: "2026-12-02", Latest: false}},
			// 削除した v4 と、ほかの人が足したバージョンは数えないので、v3 が最新
			{"aaaaaa-333333-aaaaaa", &entity.McpDeckCodeVersion{DeckId: "deck-a", DeckName: "リザードン", CreatedOn: "2026-12-04", Latest: true}},
			// 同じコードを2つのデッキに登録していれば、新しく登録したほう(deck-b の古いバージョン)
			{"aaaaaa-222222-aaaaaa", &entity.McpDeckCodeVersion{DeckId: "deck-b", DeckName: "ドラパルト", CreatedOn: "2026-12-06", Latest: false}},
			{"bbbbbb-111111-bbbbbb", &entity.McpDeckCodeVersion{DeckId: "deck-b", DeckName: "ドラパルト", CreatedOn: "2026-12-07", Latest: true}},
		}
		for _, tt := range tests {
			got, err := repo.FindVersionByDeckCodeAndUserId(ctx, tt.code, uid)
			require.NoError(t, err, tt.code)
			require.Equal(t, tt.want, got, tt.code)
		}
	})

	t.Run("異常系_本人のデッキに登録していないコードは、区別せず見つからない", func(t *testing.T) {
		for _, code := range []string{
			"aaaaaa-444444-aaaaaa", // 削除したバージョン
			"gggggg-111111-gggggg", // 削除したデッキのバージョン
			"oooooo-111111-oooooo", // ほかの人だけが登録したコード
			"ssssss-111111-ssssss", // ほかの人のデッキに付いた本人のバージョン
			"iiiiii-111111-iiiiii", // 本人のデッキに、ほかの人が足したバージョン
			"zzzzzz-999999-zzzzzz", // どこにも無いコード
			"AAAAAA-111111-AAAAAA", // 大文字小文字は区別する(公式サイトのコードは区別する)
		} {
			_, err := repo.FindVersionByDeckCodeAndUserId(ctx, code, uid)
			require.ErrorIs(t, err, apperror.ErrRecordNotFound, code)
		}
	})

	// 断ったコードの種類(ログにだけ残す)。上で「区別せず見つからない」としたコードを、ここでは区別する。
	t.Run("正常系_断ったコードの種類を返す", func(t *testing.T) {
		tests := []struct {
			code string
			user string
			want entity.McpRejectedDeckCodeKind
		}{
			{"aaaaaa-444444-aaaaaa", uid, entity.McpRejectedDeckCodeDeletedVersion},
			{"gggggg-111111-gggggg", uid, entity.McpRejectedDeckCodeDeletedDeck},
			{"ssssss-111111-ssssss", uid, entity.McpRejectedDeckCodeStrayVersion},
			{"oooooo-111111-oooooo", uid, entity.McpRejectedDeckCodeOtherUser},
			// 本人のデッキに付いていても、ほかの人が登録したバージョンは他人のコード
			{"iiiiii-111111-iiiiii", uid, entity.McpRejectedDeckCodeOtherUser},
			{"zzzzzz-999999-zzzzzz", uid, entity.McpRejectedDeckCodeUnregistered},
			// 大文字小文字は区別する(引くときと同じ)
			{"AAAAAA-111111-AAAAAA", uid, entity.McpRejectedDeckCodeUnregistered},
			// ほかの人から見ると、本人のコードは他人のコード、自分が本人のデッキに足したものは迷子のバージョン
			{"aaaaaa-333333-aaaaaa", other, entity.McpRejectedDeckCodeOtherUser},
			{"iiiiii-111111-iiiiii", other, entity.McpRejectedDeckCodeStrayVersion},
		}
		for _, tt := range tests {
			got, err := repo.ClassifyUnownedDeckCode(ctx, tt.code, tt.user)
			require.NoError(t, err, tt.code)
			require.Equal(t, tt.want, got, tt.code)
		}
	})

	t.Run("正常系_ほかの人は、自分が登録したコードだけを引ける", func(t *testing.T) {
		got, err := repo.FindVersionByDeckCodeAndUserId(ctx, "oooooo-111111-oooooo", other)
		require.NoError(t, err)
		require.Equal(t, "deck-other", got.DeckId)
		require.True(t, got.Latest)

		_, err = repo.FindVersionByDeckCodeAndUserId(ctx, "aaaaaa-333333-aaaaaa", other)
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})
}

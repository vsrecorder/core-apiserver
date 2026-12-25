package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// activeCondition が、一覧と書き込みで同じ「取り下げていない投稿」の条件を組むことを検証する。
func TestActiveCondition(t *testing.T) {
	t.Run("正常系_投稿者の指定が無ければ取り下げていない投稿すべてを対象にする", func(t *testing.T) {
		condition, args := activeCondition("", "")

		require.Equal(t, "unpublished_at IS NULL", condition)
		require.Empty(t, args)
	})

	t.Run("正常系_投稿者を指定するとその人の投稿に絞り列名に別名が付く", func(t *testing.T) {
		condition, args := activeCondition("p.", "user-1")

		require.Equal(t, "p.unpublished_at IS NULL AND p.user_id = ?", condition)
		require.Equal(t, []any{"user-1"}, args)
	})
}

// summarize が投稿者を重複なく数え、いいねを合計することを検証する。
func TestSummarize(t *testing.T) {
	t.Run("正常系_同じ投稿者の投稿は1人として数えいいねは合計する", func(t *testing.T) {
		users, likes := summarize([]target{
			{ID: "p1", UserId: "u1", LikeCount: 2},
			{ID: "p2", UserId: "u1", LikeCount: 0},
			{ID: "p3", UserId: "u2", LikeCount: 3},
		})

		require.Equal(t, 2, users)
		require.Equal(t, int64(5), likes)
	})

	t.Run("正常系_対象が無ければどちらも0", func(t *testing.T) {
		users, likes := summarize([]target{})

		require.Equal(t, 0, users)
		require.Equal(t, int64(0), likes)
	})
}

// describe が、運営が非表示にした投稿をそれと分かる形で出すことを検証する。
func TestDescribe(t *testing.T) {
	publishedAt := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	hiddenAt := time.Date(2026, 12, 2, 11, 0, 0, 0, time.Local)

	t.Run("正常系_表示中の投稿", func(t *testing.T) {
		got := describe(target{ID: "p1", UserId: "u1", DeckName: "デッキ", Code: "code", PublishedAt: publishedAt})

		require.Equal(t, "p1 user=u1 deck=デッキ code=code published="+publishedAt.Format(time.RFC3339)+" (visible)", got)
	})

	t.Run("正常系_運営が非表示にした投稿", func(t *testing.T) {
		got := describe(target{ID: "p1", UserId: "u1", DeckName: "デッキ", Code: "code", PublishedAt: publishedAt, HiddenAt: &hiddenAt})

		require.Contains(t, got, "(hidden since "+hiddenAt.Format(time.RFC3339)+")")
	})
}

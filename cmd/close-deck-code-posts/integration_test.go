package main

import (
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

// 実DBで、取り下げていない投稿(運営が非表示にしたものを含む)だけが取り下がり、そのいいねが消え、
// 取り下げ済みの投稿と取り込みの記録は変わらず、2回目は何も変わらないことを検証する。
// VSRECORDER_TEST_DATABASE_URL 未設定時はスキップ(make integration-test で実行される)。
func TestIntegrationCloseDeckCodePosts(t *testing.T) {
	dsn := os.Getenv("VSRECORDER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("VSRECORDER_TEST_DATABASE_URL が未設定のためスキップ(make integration-test で実行できます)")
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)

	for _, table := range []string{"deck_code_post_imports", "deck_code_post_likes", "deck_code_posts", "deck_codes", "decks", "users"} {
		require.NoError(t, db.Exec("TRUNCATE TABLE "+table+" CASCADE").Error)
	}

	now := time.Now().Local().Truncate(time.Microsecond)
	authorA := "author-uid-0000000000000close1"
	authorB := "author-uid-0000000000000close2"
	liker := "liker-uid-00000000000000close3"
	deckA := "01HD7Y3K8D6FDHMHTZ2GT41CD1"
	deckB := "01HD7Y3K8D6FDHMHTZ2GT41CD2"
	codeA1 := "01HD7Y3K8D6FDHMHTZ2GT41CC1"
	codeA2 := "01HD7Y3K8D6FDHMHTZ2GT41CC2"
	codeB1 := "01HD7Y3K8D6FDHMHTZ2GT41CC3"
	activeA := "01HD7Y3K8D6FDHMHTZ2GT41CP1"
	hiddenA := "01HD7Y3K8D6FDHMHTZ2GT41CP2"
	withdrawnA := "01HD7Y3K8D6FDHMHTZ2GT41CP3"
	activeB := "01HD7Y3K8D6FDHMHTZ2GT41CP4"

	for _, u := range []struct{ id, name string }{{authorA, "投稿者A"}, {authorB, "投稿者B"}, {liker, "いいねした人"}} {
		require.NoError(t, db.Create(model.NewUser(u.id, now, u.name, "")).Error)
	}
	require.NoError(t, db.Create(model.NewDeck(deckA, now, sql.NullTime{}, authorA, "デッキA", true)).Error)
	require.NoError(t, db.Create(model.NewDeck(deckB, now, sql.NullTime{}, authorB, "デッキB", true)).Error)
	require.NoError(t, db.Create(model.NewDeckCode(codeA1, now, authorA, deckA, "kVkFF5-pQ2sZa-VFVfkV", true, "")).Error)
	require.NoError(t, db.Create(model.NewDeckCode(codeA2, now, authorA, deckA, "kVkFF5-pQ2sZa-VFVfkW", true, "")).Error)
	require.NoError(t, db.Create(model.NewDeckCode(codeB1, now, authorB, deckB, "kVkFF5-pQ2sZa-VFVfkX", true, "")).Error)

	withdrawnAt := now.Add(-time.Hour)
	hiddenAt := now.Add(-30 * time.Minute)
	// 投稿者A: 公開中・運営が非表示にしたまま取り下げていないもの・取り下げ済み(公開中と同じコードの過去の公開)
	require.NoError(t, db.Create(model.NewDeckCodePost(withdrawnA, now, withdrawnAt, authorA, deckA, codeA1, now.Add(-3*time.Hour), &withdrawnAt, nil, "", "", "")).Error)
	require.NoError(t, db.Create(model.NewDeckCodePost(activeA, now, now, authorA, deckA, codeA1, now.Add(-2*time.Hour), nil, nil, "", "", "")).Error)
	require.NoError(t, db.Create(model.NewDeckCodePost(hiddenA, now, now, authorA, deckA, codeA2, now.Add(-time.Hour), nil, &hiddenAt, "", "", "")).Error)
	// 投稿者B: 公開中
	require.NoError(t, db.Create(model.NewDeckCodePost(activeB, now, now, authorB, deckB, codeB1, now, nil, nil, "", "", "")).Error)

	for _, like := range []model.DeckCodePostLike{
		{PostId: activeA, UserId: liker, CreatedAt: now},
		{PostId: activeA, UserId: authorB, CreatedAt: now},
		{PostId: activeB, UserId: liker, CreatedAt: now},
	} {
		require.NoError(t, db.Create(&like).Error)
	}
	require.NoError(t, db.Create(&model.DeckCodePostImport{PostId: activeA, UserId: liker, CreatedAt: now}).Error)

	countRows := func(t *testing.T, query string, args ...any) int64 {
		t.Helper()
		var count int64
		require.NoError(t, db.Raw(query, args...).Scan(&count).Error)

		return count
	}

	t.Run("正常系_対象は取り下げていない投稿で運営が非表示にしたものも含む", func(t *testing.T) {
		targets, err := fetchTargets(db, "")
		require.NoError(t, err)
		require.Len(t, targets, 3)
		// 公開日時の新しい順
		require.Equal(t, []string{activeB, hiddenA, activeA}, []string{targets[0].ID, targets[1].ID, targets[2].ID})
		require.Equal(t, "デッキB", targets[0].DeckName)
		require.Equal(t, "kVkFF5-pQ2sZa-VFVfkX", targets[0].Code)
		require.Equal(t, int64(1), targets[0].LikeCount)
		require.NotNil(t, targets[1].HiddenAt)
		require.Equal(t, int64(2), targets[2].LikeCount)

		targets, err = fetchTargets(db, authorB)
		require.NoError(t, err)
		require.Len(t, targets, 1)
		require.Equal(t, activeB, targets[0].ID)
	})

	t.Run("正常系_投稿者を指定するとその人の投稿だけを取り下げる", func(t *testing.T) {
		closedAt := now.Add(time.Minute)
		posts, likes, err := closeAll(db, authorB, closedAt)
		require.NoError(t, err)
		require.Equal(t, int64(1), posts)
		require.Equal(t, int64(1), likes)

		require.Equal(t, int64(2), countRows(t, "SELECT COUNT(*) FROM deck_code_posts WHERE unpublished_at IS NULL"), "投稿者Aの2件は公開中のまま")
		require.Equal(t, int64(2), countRows(t, "SELECT COUNT(*) FROM deck_code_post_likes"), "投稿者Aの投稿へのいいねは残る")
	})

	t.Run("正常系_すべて取り下げるといいねが消え取り下げ済みと取り込みの記録は変わらない", func(t *testing.T) {
		closedAt := now.Add(2 * time.Minute)
		posts, likes, err := closeAll(db, "", closedAt)
		require.NoError(t, err)
		require.Equal(t, int64(2), posts, "公開中と、運営が非表示にしたまま取り下げていないもの")
		require.Equal(t, int64(2), likes)

		require.Equal(t, int64(0), countRows(t, "SELECT COUNT(*) FROM deck_code_posts WHERE unpublished_at IS NULL"))
		require.Equal(t, int64(0), countRows(t, "SELECT COUNT(*) FROM deck_code_post_likes"))
		require.Equal(t, int64(1), countRows(t, "SELECT COUNT(*) FROM deck_code_post_imports"), "取り込みの記録は残す")
		require.Equal(t, int64(4), countRows(t, "SELECT COUNT(*) FROM deck_code_posts"), "行は消さない")

		var closed model.DeckCodePost
		require.NoError(t, db.First(&closed, "id = ?", activeA).Error)
		require.NotNil(t, closed.UnpublishedAt)
		require.True(t, closed.UnpublishedAt.Equal(closedAt))
		require.True(t, closed.UpdatedAt.Equal(closedAt))

		// 運営の非表示の印は消さない(取り下げただけ)
		var hidden model.DeckCodePost
		require.NoError(t, db.First(&hidden, "id = ?", hiddenA).Error)
		require.NotNil(t, hidden.UnpublishedAt)
		require.NotNil(t, hidden.HiddenAt)

		// 前から取り下げ済みだった投稿の日時は書き換えない
		var withdrawn model.DeckCodePost
		require.NoError(t, db.First(&withdrawn, "id = ?", withdrawnA).Error)
		require.True(t, withdrawn.UnpublishedAt.Equal(withdrawnAt))
		require.True(t, withdrawn.UpdatedAt.Equal(withdrawnAt))
	})

	t.Run("正常系_2回目は対象が無く何も変わらない", func(t *testing.T) {
		targets, err := fetchTargets(db, "")
		require.NoError(t, err)
		require.Empty(t, targets)

		posts, likes, err := closeAll(db, "", now.Add(3*time.Minute))
		require.NoError(t, err)
		require.Equal(t, int64(0), posts)
		require.Equal(t, int64(0), likes)
	})
}

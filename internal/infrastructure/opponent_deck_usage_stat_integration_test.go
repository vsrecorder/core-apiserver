package infrastructure

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

// 相手デッキ別の集計が、読む対戦の数に上限を付けたあとも、これまでと同じ対戦を同じ順番で集計し、
// 上限を超えたときは新しいほうから上限の数だけを集計することを、実DBで確かめる。
//
// 対戦は新しい順に読んでから古い順へ戻している。sqlmock では、WITH ... AS MATERIALIZED の文が
// PostgreSQL で通るか、新しい順の並びをひっくり返したものが元の古い順と一致するか(並べ替えの列が
// 4つあり、同じ日の記録・同じ記録の中の対戦・全部が同じ対戦がある)は分からない。
func TestIntegrationOpponentDeckUsageStatLimit(t *testing.T) {
	db := setupIntegrationDB(t, "match_pokemon_sprites", "matches", "records", "pokemon_sprites")

	const (
		userA = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		userB = "KBp7roRDZobZg1t0OPzFR1kvLeO2"
	)

	now := time.Now().Local().Truncate(time.Microsecond)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

	require.NoError(t, db.Create(&model.PokemonSprite{ID: "0887", Name: "ドラパルト"}).Error)

	createRecord := func(id string, uid string, eventDate time.Time, createdAt time.Time, ignoreStats bool) {
		t.Helper()

		require.NoError(t, db.Create(&model.Record{
			ID: id, CreatedAt: createdAt, UpdatedAt: createdAt, UserId: uid, EventDate: eventDate, IgnoreStatsFlg: ignoreStats,
		}).Error)
	}

	// 相手デッキの表記は対戦ごとに変える("相手-<対戦のID>")。行が対戦1件ずつに分かれるので、
	// MatchResults の Seq から「何番目がどの対戦か」を読み戻せる。
	createMatch := func(id string, recordId string, uid string, position int, createdAt time.Time, victory bool) {
		t.Helper()

		require.NoError(t, db.Create(&model.Match{
			ID: id, CreatedAt: createdAt, UpdatedAt: createdAt, RecordId: recordId, UserId: uid,
			Position: position, VictoryFlg: victory, OpponentsDeckInfo: "相手-" + id,
		}).Error)
	}

	// 開催日 → 記録の作成日時 → 記録の中の並び(position) → 対戦の作成日時 → 対戦のID の順に決まる。
	createRecord("rec-old", userA, day(1), now.Add(-3*time.Hour), false)
	createMatch("m1", "rec-old", userA, 1, now, true)
	createMatch("m2", "rec-old", userA, 2, now, false)

	// 開催日が同じ記録が2つ(作成の早いほうが先)
	createRecord("rec-same-day-a", userA, day(5), now.Add(-2*time.Hour), false)
	createMatch("m3", "rec-same-day-a", userA, 1, now, true)
	createMatch("m4", "rec-same-day-a", userA, 2, now, true)

	createRecord("rec-same-day-b", userA, day(5), now.Add(-1*time.Hour), false)
	// 並びが同じ対戦は作成の早いほうが先
	createMatch("m6", "rec-same-day-b", userA, 1, now.Add(time.Second), false)
	createMatch("m5", "rec-same-day-b", userA, 1, now, true)
	// 並びも作成日時も同じ対戦は ID の順
	createMatch("m8", "rec-same-day-b", userA, 2, now, false)
	createMatch("m7", "rec-same-day-b", userA, 2, now, true)

	createRecord("rec-new", userA, day(10), now.Add(-4*time.Hour), false)
	createMatch("m9", "rec-new", userA, 1, now, true)
	require.NoError(t, db.Create(&model.MatchPokemonSprite{MatchId: "m9", Position: 1, PokemonSpriteId: "0887"}).Error)

	// 集計に入らないもの: 相手デッキの無い対戦、削除した対戦、集計から外した記録の対戦、他人の対戦
	require.NoError(t, db.Create(&model.Match{
		ID: "m-empty", CreatedAt: now, UpdatedAt: now, RecordId: "rec-new", UserId: userA, Position: 2,
	}).Error)
	createMatch("m-deleted", "rec-new", userA, 3, now, true)
	require.NoError(t, db.Model(&model.Match{}).Where("id = ?", "m-deleted").
		Update("deleted_at", gorm.DeletedAt{Time: now, Valid: true}).Error)
	createRecord("rec-ignored", userA, day(11), now, true)
	createMatch("m-ignored", "rec-ignored", userA, 1, now, true)
	createRecord("rec-other", userB, day(12), now, false)
	createMatch("m-other", "rec-other", userB, 1, now, true)

	chronological := []string{"m1", "m2", "m3", "m4", "m5", "m6", "m7", "m8", "m9"}

	ctx := context.Background()

	withLimit := func(maxMatches int) *OpponentDeckUsageStat {
		return &OpponentDeckUsageStat{db: db, maxMatches: maxMatches}
	}

	// matchOrder は、集計に入った対戦の ID を Seq の順(古い順)に並べて返す。
	matchOrder := func(t *testing.T, stat *entity.OpponentDeckUsageStat) []string {
		t.Helper()

		type seqMatch struct {
			seq int
			id  string
		}

		matches := []seqMatch{}
		for _, deck := range stat.Decks {
			for _, result := range deck.MatchResults {
				matches = append(matches, seqMatch{seq: result.Seq, id: deck.DeckInfo[len("相手-"):]})
			}
		}

		sort.Slice(matches, func(a, b int) bool { return matches[a].seq < matches[b].seq })

		ids := make([]string, 0, len(matches))
		for i, m := range matches {
			// 通し番号は 0 から抜けなく並ぶ
			require.Equal(t, i, m.seq)
			ids = append(ids, m.id)
		}

		return ids
	}

	t.Run("正常系_上限に届かなければ全件を古い順に集計する", func(t *testing.T) {
		stat, err := NewOpponentDeckUsageStat(db).FindOpponentDeckUsageStat(ctx, userA, repository.StatPeriod{}, "", 0, false)

		require.NoError(t, err)
		require.False(t, stat.Truncated)
		require.Equal(t, 9, stat.TotalMatches)
		require.Equal(t, chronological, matchOrder(t, stat))
	})

	t.Run("正常系_上限を付ける前の問い合わせと同じ対戦が同じ順番で並ぶ", func(t *testing.T) {
		// 上限を付ける前の問い合わせ(古い順に全件)。最後の matches.id だけ、全部が同じ対戦の順番を
		// 決めるために足してある。
		var before []string
		require.NoError(t, db.Table("matches").
			Joins("JOIN records ON matches.record_id = records.id").
			Where(
				"records.user_id = ? AND records.deleted_at IS NULL AND records.ignore_stats_flg = false AND matches.deleted_at IS NULL AND matches.opponents_deck_info != ''",
				userA,
			).
			Order("records.event_date ASC, records.created_at ASC, matches.position ASC, matches.created_at ASC, matches.id ASC").
			Pluck("matches.id", &before).Error)

		stat, err := NewOpponentDeckUsageStat(db).FindOpponentDeckUsageStat(ctx, userA, repository.StatPeriod{}, "", 0, false)

		require.NoError(t, err)
		require.Equal(t, before, matchOrder(t, stat))
	})

	t.Run("正常系_ちょうど上限の数なら打ち切りにならない", func(t *testing.T) {
		stat, err := withLimit(9).FindOpponentDeckUsageStat(ctx, userA, repository.StatPeriod{}, "", 0, false)

		require.NoError(t, err)
		require.False(t, stat.Truncated)
		require.Equal(t, chronological, matchOrder(t, stat))
	})

	t.Run("正常系_上限を超えたら新しいほうから上限の数だけを集計する", func(t *testing.T) {
		stat, err := withLimit(4).FindOpponentDeckUsageStat(ctx, userA, repository.StatPeriod{}, "", 0, false)

		require.NoError(t, err)
		require.True(t, stat.Truncated)
		require.Equal(t, 4, stat.TotalMatches)
		// 古い m1〜m5 は入らない。通し番号は残った対戦の中で振り直す
		require.Equal(t, []string{"m6", "m7", "m8", "m9"}, matchOrder(t, stat))

		// 残った対戦のスプライトと勝敗は、そのまま付いてくる
		for _, deck := range stat.Decks {
			if deck.DeckInfo != "相手-m9" {
				continue
			}

			require.Equal(t, 1, deck.Wins)
			require.InDelta(t, 0.25, deck.UsageRate, 1e-9)
			require.Len(t, deck.PokemonSprites, 1)
			require.Equal(t, "0887", deck.PokemonSprites[0].ID)
		}
	})

	t.Run("正常系_上限は期間で絞ったあとの対戦に掛かる", func(t *testing.T) {
		// 12/5 の対戦は m3〜m8 の6件。上限 3 なら、その中の新しい3件。
		period := repository.StatPeriod{From: day(5), To: day(6), BaseFrom: day(5), BaseTo: day(6)}

		stat, err := withLimit(3).FindOpponentDeckUsageStat(ctx, userA, period, "", 0, false)

		require.NoError(t, err)
		require.True(t, stat.Truncated)
		require.Equal(t, []string{"m6", "m7", "m8"}, matchOrder(t, stat))

		// 上限に届かなければ、期間の中の全件
		stat, err = withLimit(6).FindOpponentDeckUsageStat(ctx, userA, period, "", 0, false)

		require.NoError(t, err)
		require.False(t, stat.Truncated)
		require.Equal(t, []string{"m3", "m4", "m5", "m6", "m7", "m8"}, matchOrder(t, stat))
	})
}

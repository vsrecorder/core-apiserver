package infrastructure

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// 記録の一覧の絞り込み(FindByUserIdWithFilter)を、実DBで確かめる。
//
// sqlmock では分からないこと: キーワードがイベント名・会場・対戦・ゲームのメモまで届くか。
// translate() でひらがなとカタカナの違いが本当に消えるか。ILIKE のエスケープが PostgreSQL で効くか。
// 期間の両端が暦日のまま含まれるか。削除済みの対戦や他人の記録が混ざらないか。
// 絞り込んだままカーソルで続きを辿れるか。
func TestIntegrationRecordListFilter(t *testing.T) {
	db := setupIntegrationDB(
		t, "games", "record_tags", "matches", "records", "tags",
		"decks", "unofficial_events", "tonamel_events", "official_events",
	)

	const (
		uid   = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		other = "KBp7roRDZobZg1t0OPzFR1kvLeO2"
	)

	exec := func(sql string, args ...any) {
		t.Helper()
		require.NoError(t, db.Exec(sql, args...).Error)
	}

	// 大型大会(店舗名が無く会場だけある)と、店舗のジムバトル
	exec(`INSERT INTO official_events (id, title, address, venue, date, type_id, type_name, shop_name) VALUES
		(9501, 'チャンピオンズリーグ2027 千葉', '千葉県', '幕張メッセ　展示ホール4・5・6', '2026-11-22', 1, '大型大会', NULL),
		(9502, 'ジムバトル', '東京都', NULL, '2026-10-10', 4, 'ジムイベント', 'カードショップ テスト')`)
	exec(`INSERT INTO tonamel_events (id, title, created_at, updated_at) VALUES ('tnf00001', 'ハロウィン杯', now(), now())`)
	exec(`INSERT INTO unofficial_events (id, created_at, updated_at, user_id, title, date) VALUES
		('ue-f1', now(), now(), ?, '身内の大会', '2026-12-06')`, uid)

	exec(`INSERT INTO tags (id, created_at, updated_at, user_id, name) VALUES ('tag-f1', now(), now(), ?, '優勝')`, uid)

	// created_at はずらしておき、同じ日の並び(作成日時の新しい順)を決まったものにする
	exec(`INSERT INTO records (id, created_at, updated_at, deleted_at, user_id, event_date, official_event_id, tonamel_event_id, unofficial_event_id, deck_id) VALUES
		('rec-f1',    '2026-10-10 20:00', now(), NULL,  ?, '2026-10-10', 9502, '',         '',      'deck-a'),
		('rec-f2',    '2026-11-22 20:00', now(), NULL,  ?, '2026-11-22', 9501, '',         '',      'deck-b'),
		('rec-f3',    '2026-11-30 20:00', now(), NULL,  ?, '2026-11-30', 0,    'tnf00001', '',      'deck-b'),
		('rec-f4',    '2026-12-06 20:00', now(), NULL,  ?, '2026-12-06', 0,    '',         'ue-f1', NULL),
		('rec-f5',    '2026-12-07 20:00', now(), NULL,  ?, NULL,         0,    '',         '',      'deck-a'),
		('rec-f-del', '2026-11-23 20:00', now(), now(), ?, '2026-11-23', 9501, '',         '',      'deck-a'),
		('rec-f-oth', '2026-11-22 21:00', now(), NULL,  ?, '2026-11-22', 9501, '',         '',      'deck-a')`,
		uid, uid, uid, uid, uid, uid, other)

	exec(`INSERT INTO record_tags (record_id, tag_id, position) VALUES ('rec-f1', 'tag-f1', 1)`)

	exec(`INSERT INTO matches (id, created_at, updated_at, deleted_at, record_id, user_id, bo3_flg, qualifying_round_flg, final_tournament_flg,
	                           victory_flg, opponents_deck_info, memo) VALUES
		('mat-f1',    now(), now(), NULL,  'rec-f1',    ?, false, false, false, true,  'サーナイトex', ''),
		('mat-f3',    now(), now(), NULL,  'rec-f3',    ?, false, false, false, false, 'ドラパルトex', '先攻でワンキルされた'),
		('mat-f4del', now(), now(), now(), 'rec-f4',    ?, false, false, false, true,  'ピカチュウex', ''),
		('mat-f-oth', now(), now(), NULL,  'rec-f-oth', ?, false, false, false, true,  'サーナイトex', 'ワンキル')`,
		uid, uid, uid, other)
	exec(`INSERT INTO games (id, created_at, updated_at, match_id, user_id, memo) VALUES
		('gm-f3', now(), now(), 'mat-f3', ?, 'リザードン対策を入れる')`, uid)

	r := NewRecord(db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()

	ids := func(filter *entity.RecordListFilter) []string {
		t.Helper()
		records, err := r.FindByUserIdWithFilter(ctx, uid, filter, 100, 0, time.Time{}, time.Time{})
		require.NoError(t, err)

		ret := []string{}
		for _, record := range records {
			ret = append(ret, record.ID)
		}
		return ret
	}

	t.Run("正常系_絞り込みなしなら本人の削除されていない記録を対戦した日の新しい順に返す", func(t *testing.T) {
		require.Equal(t, []string{"rec-f4", "rec-f3", "rec-f2", "rec-f1", "rec-f5"}, ids(&entity.RecordListFilter{}))
	})

	t.Run("正常系_期間は両端の日を含み日付の無い記録は外れる", func(t *testing.T) {
		require.Equal(t, []string{"rec-f3", "rec-f2"}, ids(&entity.RecordListFilter{From: "2026-11-22", To: "2026-11-30"}))
		require.Equal(t, []string{"rec-f2", "rec-f1"}, ids(&entity.RecordListFilter{To: "2026-11-29"}))
		require.Equal(t, []string{"rec-f4"}, ids(&entity.RecordListFilter{From: "2026-12-01"}))
	})

	t.Run("正常系_使用デッキ_種類_タグ_公式イベントの種別で絞る", func(t *testing.T) {
		require.Equal(t, []string{"rec-f1", "rec-f5"}, ids(&entity.RecordListFilter{DeckId: "deck-a"}))
		require.Equal(t, []string{"rec-f4"}, ids(&entity.RecordListFilter{EventType: "unofficial"}))
		require.Equal(t, []string{"rec-f2", "rec-f1"}, ids(&entity.RecordListFilter{EventType: "official"}))
		require.Equal(t, []string{"rec-f1"}, ids(&entity.RecordListFilter{TagId: "tag-f1"}))
		require.Equal(t, []string{"rec-f2"}, ids(&entity.RecordListFilter{OfficialEventTypeId: 1}))
		require.Equal(t, []string{"rec-f1"}, ids(&entity.RecordListFilter{OfficialEventTypeId: 4}))
	})

	t.Run("正常系_キーワードはイベント名_店舗名_会場_対戦とゲームのメモ_相手デッキに当たる", func(t *testing.T) {
		for keyword, want := range map[string][]string{
			"ジムバトル":   {"rec-f1"}, // 公式イベントの名前
			"テスト":     {"rec-f1"}, // 店舗名
			"幕張メッセ":   {"rec-f2"}, // 会場(大型大会は店舗名が無い)
			"ハロウィン":   {"rec-f3"}, // Tonamel の大会名
			"身内":      {"rec-f4"}, // 自由形式の大会名
			"ワンキル":    {"rec-f3"}, // 対戦のメモ(他人の記録の同じ語には当たらない)
			"リザードン":   {"rec-f3"}, // ゲームのメモ
			"ドラパルト":   {"rec-f3"}, // 相手デッキ
			"ピカチュウ":   {},         // 削除済みの対戦には当たらない
			"さーないと":   {"rec-f1"}, // ひらがなでもカタカナに当たる
			"サーナイトEX": {"rec-f1"}, // 大文字小文字は区別しない
			"%":       {},         // ワイルドカードとしては効かない
		} {
			require.Equal(t, want, ids(&entity.RecordListFilter{Keywords: []string{keyword}}), keyword)
		}
	})

	t.Run("正常系_キーワードの語はすべてを含む記録に当たる", func(t *testing.T) {
		require.Equal(t, []string{"rec-f1"}, ids(&entity.RecordListFilter{Keywords: []string{"ジムバトル", "サーナイト"}}))
		require.Equal(t, []string{}, ids(&entity.RecordListFilter{Keywords: []string{"ジムバトル", "ハロウィン"}}))
	})

	t.Run("正常系_ほかの条件とキーワードはANDで効く", func(t *testing.T) {
		require.Equal(t, []string{"rec-f3"}, ids(&entity.RecordListFilter{DeckId: "deck-b", Keywords: []string{"ワンキル"}}))
		require.Equal(t, []string{}, ids(&entity.RecordListFilter{DeckId: "deck-a", Keywords: []string{"ワンキル"}}))
	})

	t.Run("正常系_他人のデッキやイベントを指定しても他人の記録は返らない", func(t *testing.T) {
		// rec-f-oth は他人の記録。同じ公式イベント・同じデッキID・当たる語を持つ
		require.Equal(t, []string{"rec-f2"}, ids(&entity.RecordListFilter{OfficialEventTypeId: 1, Keywords: []string{"幕張"}}))
		require.Equal(t, []string{"rec-f1", "rec-f5"}, ids(&entity.RecordListFilter{DeckId: "deck-a"}))
	})

	t.Run("正常系_絞り込んだままカーソルで続きを辿れる", func(t *testing.T) {
		filter := &entity.RecordListFilter{DeckId: "deck-a"}

		first, err := r.FindByUserIdWithFilter(ctx, uid, filter, 1, 0, time.Time{}, time.Time{})
		require.NoError(t, err)
		require.Len(t, first, 1)
		require.Equal(t, "rec-f1", first[0].ID)

		// 日付のある記録の続き → 日付の無い記録
		second, err := r.FindByUserIdWithFilter(ctx, uid, filter, 1, 0, first[0].EventDate, first[0].CreatedAt)
		require.NoError(t, err)
		require.Len(t, second, 1)
		require.Equal(t, "rec-f5", second[0].ID)

		third, err := r.FindByUserIdWithFilter(ctx, uid, filter, 1, 0, second[0].EventDate, second[0].CreatedAt)
		require.NoError(t, err)
		require.Empty(t, third)
	})
}

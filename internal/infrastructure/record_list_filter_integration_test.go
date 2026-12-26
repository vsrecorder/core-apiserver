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
// sqlmock では分からないこと: キーワードがイベント名・会場・対戦・ゲームのメモ・相手のデッキのポケモン名まで届くか。
// 語から作った正規表現が PostgreSQL でそのとおりに効くか(表記のゆれの吸収、記号の扱い)。
// translate() でひらがなとカタカナの違いが本当に消えるか。ILIKE のエスケープが PostgreSQL で効くか。
// 期間の両端が暦日のまま含まれるか。削除済みの対戦や他人の記録が混ざらないか。
// 絞り込んだままカーソルで続きを辿れるか。
func TestIntegrationRecordListFilter(t *testing.T) {
	db := setupIntegrationDB(
		t, "games", "record_tags", "match_pokemon_sprites", "matches", "records", "tags",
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

	// deck-a は利用中、deck-b はアーカイブ済み。他人の rec-f-oth も deck-a を指すが、他人の記録なので出ない
	exec(`INSERT INTO decks (id, created_at, updated_at, deleted_at, archived_at, user_id, name) VALUES
		('deck-a', now(), now(), NULL, NULL,  ?, '利用中のデッキ'),
		('deck-b', now(), now(), NULL, now(), ?, 'アーカイブ済みのデッキ')`, uid, uid)

	exec(`INSERT INTO tags (id, created_at, updated_at, user_id, name) VALUES ('tag-f1', now(), now(), ?, '優勝')`, uid)
	// 大会順位のプリセット(全員共通、user_id は空)と、自分のタグ
	exec(`INSERT INTO tags (id, created_at, updated_at, user_id, name, preset_flg, preset_category) VALUES
		('tag-p-win',  now(), now(), '', '優勝',   true, 'placement'),
		('tag-p-2nd',  now(), now(), '', '準優勝', true, 'placement'),
		('tag-p-top4', now(), now(), '', 'ベスト4', true, 'placement'),
		('tag-u-bomb', now(), now(), ?,  'ボムあり', false, ''),
		('tag-u-mega', now(), now(), ?,  'メガユキメノコ型', false, '')`, uid, uid)

	// created_at はずらしておき、同じ日の並び(作成日時の新しい順)を決まったものにする
	exec(`INSERT INTO records (id, created_at, updated_at, deleted_at, user_id, event_date, official_event_id, tonamel_event_id, unofficial_event_id, deck_id) VALUES
		('rec-f1',    '2026-10-10 20:00', now(), NULL,  ?, '2026-10-10', 9502, '',         '',      'deck-a'),
		('rec-f2',    '2026-11-22 20:00', now(), NULL,  ?, '2026-11-22', 9501, '',         '',      'deck-b'),
		('rec-f3',    '2026-11-30 20:00', now(), NULL,  ?, '2026-11-30', NULL, 'tnf00001', '',      'deck-b'),
		('rec-f4',    '2026-12-06 20:00', now(), NULL,  ?, '2026-12-06', NULL, '',         'ue-f1', NULL),
		('rec-f5',    '2026-12-07 20:00', now(), NULL,  ?, NULL,         NULL, '',         '',      'deck-a'),
		('rec-f-del', '2026-11-23 20:00', now(), now(), ?, '2026-11-23', 9501, '',         '',      'deck-a'),
		('rec-f-oth', '2026-11-22 21:00', now(), NULL,  ?, '2026-11-22', 9501, '',         '',      'deck-a')`,
		uid, uid, uid, uid, uid, uid, other)

	// レギュレーション: rec-f3 はエクストラ、rec-f4 は殿堂、他人の rec-f-oth もエクストラ(ほかはスタンダード)
	exec(`UPDATE records SET regulation_id = 2 WHERE id IN ('rec-f3', 'rec-f-oth')`)
	exec(`UPDATE records SET regulation_id = 3 WHERE id = 'rec-f4'`)

	// 集計対象外: rec-f3 は記録ごと外す。他人の rec-f-oth も外す(混ざらないことを見る)。
	// rec-f1 は対戦だけ外す(記録としては集計に入る)
	exec(`UPDATE records SET ignore_stats_flg = true WHERE id IN ('rec-f3', 'rec-f-oth')`)

	exec(`INSERT INTO record_tags (record_id, tag_id, position) VALUES ('rec-f1', 'tag-f1', 1)`)
	// rec-f2: 優勝・ボムあり・メガユキメノコ型、rec-f3: 準優勝・ボムあり、rec-f4: メガユキメノコ型だけ。
	// 他人の記録にも同じタグを付け、混ざらないことを見る
	exec(`INSERT INTO record_tags (record_id, tag_id, position) VALUES
		('rec-f2', 'tag-p-win', 1), ('rec-f2', 'tag-u-bomb', 2), ('rec-f2', 'tag-u-mega', 3),
		('rec-f3', 'tag-p-2nd', 1), ('rec-f3', 'tag-u-bomb', 2),
		('rec-f4', 'tag-u-mega', 1),
		('rec-f-oth', 'tag-p-win', 1), ('rec-f-oth', 'tag-u-bomb', 2)`)

	exec(`INSERT INTO matches (id, created_at, updated_at, deleted_at, record_id, user_id, bo3_flg, qualifying_round_flg, final_tournament_flg,
	                           victory_flg, opponents_deck_info, memo) VALUES
		('mat-f1',    now(), now(), NULL,  'rec-f1',    ?, false, false, false, true,  'サーナイトex', 'CLに向けた調整'),
		('mat-f3',    now(), now(), NULL,  'rec-f3',    ?, false, false, false, false, 'ドラパルトex', '先攻でワンキルされた'),
		('mat-f4del', now(), now(), now(), 'rec-f4',    ?, false, false, false, true,  'ピカチュウex', ''),
		('mat-f-oth', now(), now(), NULL,  'rec-f-oth', ?, false, false, false, true,  'サーナイトex', 'ワンキル')`,
		uid, uid, uid, other)
	exec(`UPDATE matches SET ignore_stats_flg = true WHERE id = 'mat-f1'`)
	// 相手のデッキのアイコン。mat-f1(表記は「サーナイトex」)にガブリアス、削除済みの対戦にミュウツー、
	// 他人の記録の対戦にカイリュー
	exec(`INSERT INTO pokemon_sprites (id, name) VALUES
		('rlf-it-0445', 'ガブリアス'), ('rlf-it-0150', 'ミュウツー'), ('rlf-it-0149', 'カイリュー'), ('rlf-it-0143', 'カビゴン')
		ON CONFLICT (id) DO NOTHING`)
	exec(`INSERT INTO match_pokemon_sprites (match_id, position, pokemon_sprite_id) VALUES
		('mat-f1', 1, 'rlf-it-0445'), ('mat-f4del', 1, 'rlf-it-0150'), ('mat-f-oth', 1, 'rlf-it-0149')`)
	exec(`INSERT INTO games (id, created_at, updated_at, match_id, user_id, memo) VALUES
		('gm-f3', now(), now(), 'mat-f3', ?, 'リザードン対策を入れる')`, uid)

	r := NewRecord(db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()

	ids := func(filter *entity.RecordListFilter) []string {
		t.Helper()
		records, err := r.FindByUserIdWithFilter(ctx, uid, filter, 100, 0, time.Time{}, time.Time{})
		require.NoError(t, err)

		// 件数(CountByUserIdWithFilter)は、同じ絞り込みで一覧に出る記録の数と一致する。
		// このテストのどの絞り込みでも確かめる(一覧と件数で条件が食い違わないこと)
		count, err := r.CountByUserIdWithFilter(ctx, uid, filter)
		require.NoError(t, err)
		require.Equal(t, len(records), count, "件数が一覧と一致しない")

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
		require.Equal(t, []string{"rec-f1"}, ids(&entity.RecordListFilter{TagIds: []string{"tag-f1"}}))
		require.Equal(t, []string{"rec-f2"}, ids(&entity.RecordListFilter{OfficialEventTypeId: 1}))
		require.Equal(t, []string{"rec-f1"}, ids(&entity.RecordListFilter{OfficialEventTypeId: 4}))
	})

	t.Run("正常系_使用デッキの状態で絞る", func(t *testing.T) {
		require.Equal(t, []string{"rec-f1", "rec-f5"}, ids(&entity.RecordListFilter{DeckStatus: entity.RecordListDeckStatusInUse}))
		// デッキを使っていない rec-f4 はどちらにも当たらない
		require.Equal(t, []string{"rec-f3", "rec-f2"}, ids(&entity.RecordListFilter{DeckStatus: entity.RecordListDeckStatusArchived}))
		require.Equal(t, []string{"rec-f3"}, ids(&entity.RecordListFilter{DeckStatus: entity.RecordListDeckStatusArchived, Keywords: []string{"ワンキル"}}))
	})

	t.Run("正常系_戦績の集計に含めるかどうかで絞る", func(t *testing.T) {
		require.Equal(t, []string{"rec-f3"}, ids(&entity.RecordListFilter{StatsStatus: entity.RecordListStatsStatusExcluded}))
		// 対戦だけ外した rec-f1 は、記録としては集計に入る側
		require.Equal(t, []string{"rec-f4", "rec-f2", "rec-f1", "rec-f5"}, ids(&entity.RecordListFilter{StatsStatus: entity.RecordListStatsStatusIncluded}))
		require.Equal(t, []string{}, ids(&entity.RecordListFilter{StatsStatus: entity.RecordListStatsStatusExcluded, EventType: "official"}))
	})

	t.Run("正常系_削除済みのデッキはアーカイブ済みの側に入る", func(t *testing.T) {
		exec(`UPDATE decks SET deleted_at = now() WHERE id = 'deck-a'`)
		t.Cleanup(func() { exec(`UPDATE decks SET deleted_at = NULL WHERE id = 'deck-a'`) })

		require.Equal(t, []string{}, ids(&entity.RecordListFilter{DeckStatus: entity.RecordListDeckStatusInUse}))
		require.Equal(t, []string{"rec-f3", "rec-f2", "rec-f1", "rec-f5"}, ids(&entity.RecordListFilter{DeckStatus: entity.RecordListDeckStatusArchived}))
	})

	t.Run("正常系_レギュレーションで絞る", func(t *testing.T) {
		require.Equal(t, []string{"rec-f2", "rec-f1", "rec-f5"}, ids(&entity.RecordListFilter{RegulationId: entity.RegulationIdStandard}))
		require.Equal(t, []string{"rec-f3"}, ids(&entity.RecordListFilter{RegulationId: entity.RegulationIdExtra}))
		require.Equal(t, []string{"rec-f4"}, ids(&entity.RecordListFilter{RegulationId: entity.RegulationIdHallOfFame}))
		require.Equal(t, []string{}, ids(&entity.RecordListFilter{RegulationId: entity.RegulationIdOther}))
		// ほかの条件と同時なら両方を満たす記録
		require.Equal(t, []string{"rec-f2"}, ids(&entity.RecordListFilter{RegulationId: entity.RegulationIdStandard, DeckId: "deck-b"}))
	})

	t.Run("正常系_複数のタグは順位どうしはいずれか_それ以外はすべてに当たる", func(t *testing.T) {
		for _, tt := range []struct {
			tags []string
			want []string
		}{
			// 順位どうしは「いずれか」
			{[]string{"tag-p-win", "tag-p-2nd"}, []string{"rec-f3", "rec-f2"}},
			{[]string{"tag-p-win", "tag-p-top4"}, []string{"rec-f2"}},
			// 順位以外は「すべて」
			{[]string{"tag-u-bomb", "tag-u-mega"}, []string{"rec-f2"}},
			{[]string{"tag-u-mega"}, []string{"rec-f4", "rec-f2"}},
			// 両方を混ぜると「順位のいずれか」かつ「ほかのすべて」
			{[]string{"tag-p-win", "tag-p-2nd", "tag-u-bomb"}, []string{"rec-f3", "rec-f2"}},
			{[]string{"tag-p-win", "tag-p-2nd", "tag-u-mega"}, []string{"rec-f2"}},
			// 表に無い ID は「すべて」の側に入り、条件が消えて全件にはならない
			{[]string{"tag-p-win", "tag-unknown"}, []string{}},
			{[]string{"tag-u-bomb", "tag-unknown"}, []string{}},
		} {
			require.Equal(t, tt.want, ids(&entity.RecordListFilter{TagIds: tt.tags}), tt.tags)
		}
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

	t.Run("正常系_キーワードは相手のデッキのアイコンのポケモン名にも当たる", func(t *testing.T) {
		for keyword, want := range map[string][]string{
			"ガブリアス":   {"rec-f1"}, // 表記は「サーナイトex」だけ
			"がぶりあす":   {"rec-f1"},
			"ミュウツー":   {}, // 削除済みの対戦のアイコン
			"カイリュー":   {}, // 他人の記録の対戦のアイコン
			"カビゴン":    {}, // どの対戦にも付いていないポケモン
			"exガブリアス": {}, // 表記とポケモン名をまたいでは当たらない
			"ガブリアスCL": {}, // ポケモン名とメモをまたいでも当たらない
		} {
			require.Equal(t, want, ids(&entity.RecordListFilter{Keywords: []string{keyword}}), keyword)
		}
		// 語ごとに別の項目(ポケモン名と表記、ポケモン名と大会名)に当たってもよい
		require.Equal(t, []string{"rec-f1"}, ids(&entity.RecordListFilter{Keywords: []string{"ガブリアス", "サーナイト"}}))
		require.Equal(t, []string{"rec-f1"}, ids(&entity.RecordListFilter{Keywords: []string{"ガブリアス", "ジムバトル"}}))
		require.Equal(t, []string{}, ids(&entity.RecordListFilter{Keywords: []string{"ガブリアス", "ドラパルト"}}))
	})

	t.Run("正常系_キーワードは全角と半角_半角カタカナの違いを区別しない", func(t *testing.T) {
		for keyword, want := range map[string][]string{
			"サーナイトｅｘ":  {"rec-f1"}, // 全角の英字で、半角の表記に当たる
			"サーナイトＥＸ":  {"rec-f1"},
			"ｻｰﾅｲﾄex":  {"rec-f1"}, // 半角カタカナで、全角の表記に当たる
			"ｶﾞﾌﾞﾘｱｽ":  {"rec-f1"}, // 濁点つきの半角カタカナ(ポケモン名)
			"ﾄﾞﾗﾊﾟﾙﾄ":  {"rec-f3"}, // 半濁点つき
			"ﾜﾝｷﾙ":     {"rec-f3"}, // 対戦のメモ
			"ホール４":     {"rec-f2"}, // 全角の数字で、半角の数字(会場「…展示ホール4・5・6」)に当たる
			"4･5･6":    {"rec-f2"}, // 半角の中黒で、全角の中黒に当たる
			"２０２７":     {"rec-f2"}, // 大会名「チャンピオンズリーグ2027 千葉」
			"ｾﾞｯﾀｲﾆﾅｲ": {},
			"９９９":      {},
			"．":        {}, // 全角の記号も、正規表現としては効かない
			"％":        {},
			"＊":        {},
		} {
			require.Equal(t, want, ids(&entity.RecordListFilter{Keywords: []string{keyword}}), keyword)
		}
	})

	t.Run("正常系_CLとチャンピオンズリーグは同じものとして当たる", func(t *testing.T) {
		// rec-f2 は大会名「チャンピオンズリーグ2027 千葉」、rec-f1 は対戦のメモに「CL」
		for _, keyword := range []string{"CL", "cl", "ＣＬ", "チャンピオンズリーグ", "ちゃんぴおんずりーぐ"} {
			require.Equal(t, []string{"rec-f2", "rec-f1"}, ids(&entity.RecordListFilter{Keywords: []string{keyword}}), keyword)
		}
		// ほかの語と一緒なら、すべてを含む記録(正規表現の側でも大文字小文字・ひらがなを区別しない)
		require.Equal(t, []string{"rec-f2"}, ids(&entity.RecordListFilter{Keywords: []string{"CL", "幕張"}}))
		require.Equal(t, []string{"rec-f1"}, ids(&entity.RecordListFilter{Keywords: []string{"cl", "さーないとEX"}}))
		// 記号は正規表現として効かない
		require.Equal(t, []string{}, ids(&entity.RecordListFilter{Keywords: []string{"CL", "."}}))
		require.Equal(t, []string{}, ids(&entity.RecordListFilter{Keywords: []string{"CL", "%"}}))
		// 語全体が一致したときだけ言い換える(「チャンピオンズ」は部分一致のまま)
		require.Equal(t, []string{"rec-f2"}, ids(&entity.RecordListFilter{Keywords: []string{"チャンピオンズ"}}))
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

	t.Run("正常系_対戦環境の範囲は終わりを含まず_例外の公式イベントを足し引きする", func(t *testing.T) {
		envFilter := func(period entity.RecordListEnvironmentPeriod) *entity.RecordListFilter {
			return &entity.RecordListFilter{EnvironmentId: "env", EnvironmentPeriod: &period}
		}

		// 11/22〜11/30(12/01 は含まない)
		require.Equal(t, []string{"rec-f3", "rec-f2"}, ids(envFilter(entity.RecordListEnvironmentPeriod{From: "2026-11-22", To: "2026-12-01"})))
		require.Equal(t, []string{"rec-f3", "rec-f2"}, ids(envFilter(entity.RecordListEnvironmentPeriod{From: "2026-11-22", To: "2026-12-06"})))
		// 範囲内でも別の環境とする大会(9501)を外し、範囲外でもこの環境とする大会(9502、10/10)を足す。
		// 公式イベントに紐づかない記録(rec-f3 は Tonamel)は除外の対象にならない
		require.Equal(t, []string{"rec-f3", "rec-f1"}, ids(envFilter(entity.RecordListEnvironmentPeriod{
			From: "2026-11-22", To: "2026-12-01", IncludeOfficialEventIds: []uint{9502}, ExcludeOfficialEventIds: []uint{9501},
		})))
		// いまの環境は終わりで区切らない
		require.Equal(t, []string{"rec-f4", "rec-f3", "rec-f2"}, ids(envFilter(entity.RecordListEnvironmentPeriod{From: "2026-11-22"})))
		// 例外で足す大会(9501)には他人の記録(rec-f-oth)も付いているが、返るのは本人の記録だけ
		require.Equal(t, []string{"rec-f4", "rec-f2"}, ids(envFilter(entity.RecordListEnvironmentPeriod{
			From: "2026-12-01", IncludeOfficialEventIds: []uint{9501},
		})))
		// ほかの条件とは AND で効く
		require.Equal(t, []string{"rec-f1"}, ids(&entity.RecordListFilter{
			EnvironmentId:     "env",
			EnvironmentPeriod: &entity.RecordListEnvironmentPeriod{From: "2026-11-22", IncludeOfficialEventIds: []uint{9502}},
			DeckId:            "deck-a",
		}))
	})

	t.Run("異常系_対戦環境の範囲が解決されていなければエラーを返す", func(t *testing.T) {
		// 範囲を落として全期間を返すと、絞り込んだつもりの利用者が気づけない
		_, err := r.FindByUserIdWithFilter(ctx, uid, &entity.RecordListFilter{EnvironmentId: "env"}, 100, 0, time.Time{}, time.Time{})
		require.Error(t, err)
	})

	// ここから先は行を足すので、ほかのサブテストより後に置く
	t.Run("正常系_自分の記録に付いた他人の対戦_ゲームや他人_削除済みの自由形式イベントには当たらない", func(t *testing.T) {
		// 自分の記録が他人の自由形式イベント・削除済みの自由形式イベントを指している
		exec(`INSERT INTO unofficial_events (id, created_at, updated_at, deleted_at, user_id, title, date) VALUES
			('ue-f-oth', now(), now(), NULL,  ?, 'ヨソの大会', '2026-12-08'),
			('ue-f-del', now(), now(), now(), ?, 'ケシタ大会', '2026-12-09')`, other, uid)
		exec(`INSERT INTO records (id, created_at, updated_at, user_id, event_date, official_event_id, tonamel_event_id, unofficial_event_id, deck_id) VALUES
			('rec-f6', '2026-12-08 20:00', now(), ?, '2026-12-08', NULL, '', 'ue-f-oth', NULL),
			('rec-f7', '2026-12-09 20:00', now(), ?, '2026-12-09', NULL, '', 'ue-f-del', NULL)`, uid, uid)
		// 自分の記録(rec-f2)に付いた他人の対戦、自分の対戦(mat-f1)に付いた他人のゲームと削除済みのゲーム
		exec(`INSERT INTO matches (id, created_at, updated_at, record_id, user_id, bo3_flg, qualifying_round_flg, final_tournament_flg,
		                           victory_flg, opponents_deck_info, memo) VALUES
			('mat-f2-oth', now(), now(), 'rec-f2', ?, false, false, false, true, 'ヨソデッキ', 'ヨソモノ'),
			('mat-f6',     now(), now(), 'rec-f6', ?, false, false, false, true, '', 'ひらがなのめも'),
			('mat-f7',     now(), now(), 'rec-f7', ?, false, false, false, true, 'ﾊﾟｵｼﾞｱﾝｅｘ', '勝率５０％（仮）')`, other, uid, uid)
		// 自分の記録に付いた他人の対戦のアイコン
		exec(`INSERT INTO match_pokemon_sprites (match_id, position, pokemon_sprite_id) VALUES ('mat-f2-oth', 1, 'rlf-it-0143')`)
		exec(`INSERT INTO games (id, created_at, updated_at, deleted_at, match_id, user_id, memo) VALUES
			('gm-f1-oth', now(), now(), NULL,  'mat-f1', ?, 'ヨソゲーム'),
			('gm-f1-del', now(), now(), now(), 'mat-f1', ?, 'ケシタゲーム')`, other, uid)

		for keyword, want := range map[string][]string{
			"ヨソモノ":   {},         // 他人の対戦のメモ
			"ヨソデッキ":  {},         // 他人の対戦の相手デッキ
			"ヨソゲーム":  {},         // 他人のゲームのメモ
			"ケシタゲーム": {},         // 削除済みのゲームのメモ
			"ヨソの大会":  {},         // 他人の自由形式イベント
			"ケシタ大会":  {},         // 削除済みの自由形式イベント
			"カビゴン":   {},         // 他人の対戦のアイコン
			"メモ":     {"rec-f6"}, // 列がひらがなでも、カタカナの語で当たる
			// 列が半角カタカナ・全角の英数字や記号でも、ふつうの書き方の語で当たる
			"パオジアンex": {"rec-f7"},
			"ぱおじあんEX": {"rec-f7"},
			"ﾊﾟｵｼﾞｱﾝ": {"rec-f7"},
			"50%":     {"rec-f7"},
			"(仮)":     {"rec-f7"},
			"_":       {}, // 1文字のワイルドカードとしては効かない
			`\`:       {}, // エスケープ文字そのものも文字どおりに扱う
		} {
			require.Equal(t, want, ids(&entity.RecordListFilter{Keywords: []string{keyword}}), keyword)
		}
	})
}

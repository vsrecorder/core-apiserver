package infrastructure

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// デッキの一覧の絞り込み(FindByUserIdWithFilter)を、実DBで確かめる。
//
// sqlmock では分からないこと: キーワードがポケモンの名前・バージョンのメモ・デッキコードまで届くか。
// translate() でひらがなとカタカナの違いが本当に消えるか。ILIKE のエスケープが PostgreSQL で効くか。
// ACE SPEC のタグが「いずれか」、ほかのタグが「すべて」になるか。「使った期間」が記録の一覧と同じ範囲か。
// 削除済みの記録・他人の記録・他人のデッキが混ざらないか。絞り込んだままカーソルで続きを辿れるか。
func TestIntegrationDeckListFilter(t *testing.T) {
	db := setupIntegrationDB(
		t, "deck_tags", "deck_code_tags", "deck_code_pokemon_sprites", "deck_pokemon_sprites", "user_favorite_decks",
		"record_tags", "matches", "records", "deck_codes", "tags", "decks", "official_events",
	)

	const (
		uid   = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		other = "KBp7roRDZobZg1t0OPzFR1kvLeO2"
	)

	exec := func(sql string, args ...any) {
		t.Helper()
		require.NoError(t, db.Exec(sql, args...).Error)
	}

	exec(`INSERT INTO pokemon_sprites (id, name) VALUES
		('dlf-it-0282', 'サーナイト'), ('dlf-it-0887', 'ドラパルト'), ('dlf-it-0006', 'リザードン')
		ON CONFLICT (id) DO NOTHING`)

	// 登録日時をずらし、並び(新しい順)を決まったものにする。
	//   dk-1 利用中: サーナイト。メモ・デッキコードあり
	//   dk-2 利用中: ドラパルト。お気に入り
	//   dk-3 利用中: 記録で使っていない
	//   dk-4 利用中: 名前に % を含む
	//   dk-a アーカイブ済み: リザードン
	//   dk-del 削除済み / dk-oth 他人のデッキ(名前・タグ・記録が同じでも出ない)
	exec(`INSERT INTO decks (id, created_at, updated_at, deleted_at, archived_at, user_id, name) VALUES
		('dk-1',   '2026-10-01 10:00', now(), NULL,  NULL,  ?, 'サーナイトex'),
		('dk-2',   '2026-10-02 10:00', now(), NULL,  NULL,  ?, 'ドラパ'),
		('dk-3',   '2026-10-03 10:00', now(), NULL,  NULL,  ?, '調整中のデッキ'),
		('dk-4',   '2026-10-04 10:00', now(), NULL,  NULL,  ?, '勝率100%デッキ'),
		('dk-a',   '2026-10-05 10:00', now(), NULL,  now(), ?, '昔のデッキ'),
		('dk-del', '2026-10-06 10:00', now(), now(), NULL,  ?, 'サーナイトex 削除済み'),
		('dk-oth', '2026-10-07 10:00', now(), NULL,  NULL,  ?, 'サーナイトex')`,
		uid, uid, uid, uid, uid, uid, other)

	exec(`INSERT INTO user_favorite_decks (user_id, deck_id, created_at) VALUES (?, 'dk-2', now())`, uid)

	exec(`INSERT INTO deck_pokemon_sprites (deck_id, position, pokemon_sprite_id) VALUES
		('dk-1', 1, 'dlf-it-0282'), ('dk-2', 1, 'dlf-it-0887'), ('dk-a', 1, 'dlf-it-0006'),
		('dk-oth', 1, 'dlf-it-0887')`)

	// バージョン。dk-1 は古いバージョンのメモにだけ「ミュウツー」がある。dk-3 の削除済みのバージョンは探さない。
	// dc-oth は他人が dk-2 に付けたバージョン(持ち主が違うので探さない)
	exec(`INSERT INTO deck_codes (id, created_at, updated_at, deleted_at, user_id, deck_id, code, private_code_flg, memo) VALUES
		('dc-1-old', '2026-10-01 10:00', now(), NULL,  ?, 'dk-1', 'aaaaaa-bbbbbb-cccccc', false, 'ミュウツーを試した'),
		('dc-1-new', '2026-10-08 10:00', now(), NULL,  ?, 'dk-1', 'xYcc8Y-abcdef-ccx8cx', false, 'シティリーグ用'),
		('dc-3-del', '2026-10-03 10:00', now(), now(), ?, 'dk-3', 'dddddd-eeeeee-ffffff', false, '消したメモ'),
		('dc-oth',   '2026-10-02 10:00', now(), NULL,  ?, 'dk-2', 'gggggg-hhhhhh-iiiiii', false, '他人のメモ')`,
		uid, uid, uid, other)

	// ACE SPEC のプリセット(全員共通、user_id は空)と、自分のタグ
	exec(`INSERT INTO tags (id, created_at, updated_at, user_id, name, preset_flg, preset_category) VALUES
		('tag-ace-pc',   now(), now(), '', 'プライムキャッチャー', true, 'acespec'),
		('tag-ace-uc',   now(), now(), '', 'アンフェアスタンプ',   true, 'acespec'),
		('tag-own-cl',   now(), now(), ?,  '大会用',               false, ''),
		('tag-own-test', now(), now(), ?,  '調整中',               false, '')`, uid, uid)
	// dk-1: プライムキャッチャー・大会用、dk-2: アンフェアスタンプ・大会用・調整中、dk-3: 調整中、dk-a: プライムキャッチャー
	exec(`INSERT INTO deck_tags (deck_id, tag_id, position) VALUES
		('dk-1', 'tag-ace-pc', 1), ('dk-1', 'tag-own-cl', 2),
		('dk-2', 'tag-ace-uc', 1), ('dk-2', 'tag-own-cl', 2), ('dk-2', 'tag-own-test', 3),
		('dk-3', 'tag-own-test', 1),
		('dk-a', 'tag-ace-pc', 1),
		('dk-oth', 'tag-ace-pc', 1), ('dk-oth', 'tag-own-cl', 2)`)

	// 9601 は開催日が 11 月だが、対戦環境の例外として 10 月の環境に入れる公式イベント(下の環境のテストで使う)
	exec(`INSERT INTO official_events (id, title, address, date, type_id, type_name) VALUES
		(9601, 'シティリーグ', '東京都', '2026-11-03', 2, 'シティリーグ')`)

	// 記録。dk-1 は 10 月と 12 月、dk-2 は 11 月(公式イベント 9601)、dk-a は 10 月。
	// dk-3 は削除済みの記録と、対戦した日の無い記録だけ。dk-4 は他人の記録でしか使われていない
	exec(`INSERT INTO records (id, created_at, updated_at, deleted_at, user_id, event_date, official_event_id, tonamel_event_id, unofficial_event_id, deck_id) VALUES
		('rc-1a',   now(), now(), NULL,  ?, '2026-10-10', NULL, '', '', 'dk-1'),
		('rc-1b',   now(), now(), NULL,  ?, '2026-12-05', NULL, '', '', 'dk-1'),
		('rc-2',    now(), now(), NULL,  ?, '2026-11-03', 9601, '', '', 'dk-2'),
		('rc-a',    now(), now(), NULL,  ?, '2026-10-31', NULL, '', '', 'dk-a'),
		('rc-3del', now(), now(), now(), ?, '2026-10-15', NULL, '', '', 'dk-3'),
		('rc-3nil', now(), now(), NULL,  ?, NULL,         NULL, '', '', 'dk-3'),
		('rc-4oth', now(), now(), NULL,  ?, '2026-10-20', NULL, '', '', 'dk-4'),
		('rc-none', now(), now(), NULL,  ?, '2026-10-20', NULL, '', '', NULL)`,
		uid, uid, uid, uid, uid, uid, other, uid)

	r := NewDeck(db)
	ctx := context.Background()

	ids := func(archived bool, filter *entity.DeckListFilter) []string {
		t.Helper()
		decks, err := r.FindByUserIdWithFilter(ctx, uid, archived, filter, 100, 0, time.Time{})
		require.NoError(t, err)

		// 件数(CountByUserIdWithFilter)は、同じ絞り込みで一覧に出るデッキの数と一致する。
		// このテストのどの絞り込みでも確かめる(一覧と件数で条件が食い違わないこと)
		count, err := r.CountByUserIdWithFilter(ctx, uid, archived, filter)
		require.NoError(t, err)
		require.Equal(t, len(decks), count, "件数が一覧と一致しない")

		ret := []string{}
		for _, deck := range decks {
			ret = append(ret, deck.ID)
		}
		return ret
	}
	inUse := func(filter *entity.DeckListFilter) []string { return ids(false, filter) }

	t.Run("正常系_絞り込みなしなら本人の利用中のデッキをお気に入りを先頭に新しい順で返す", func(t *testing.T) {
		require.Equal(t, []string{"dk-2", "dk-4", "dk-3", "dk-1"}, inUse(nil))
		require.Equal(t, []string{"dk-2", "dk-4", "dk-3", "dk-1"}, inUse(&entity.DeckListFilter{}))
		require.Equal(t, []string{"dk-a"}, ids(true, nil))
	})

	t.Run("正常系_キーワードはデッキ名_ポケモンの名前_バージョンのメモ_デッキコードを探す", func(t *testing.T) {
		// デッキ名
		require.Equal(t, []string{"dk-3"}, inUse(&entity.DeckListFilter{Keywords: []string{"調整中"}}))
		// ポケモンの名前(デッキ名は「ドラパ」だけ)
		require.Equal(t, []string{"dk-2"}, inUse(&entity.DeckListFilter{Keywords: []string{"ドラパルト"}}))
		// バージョンのメモ(最新でないバージョンのメモにも届く)
		require.Equal(t, []string{"dk-1"}, inUse(&entity.DeckListFilter{Keywords: []string{"ミュウツー"}}))
		require.Equal(t, []string{"dk-1"}, inUse(&entity.DeckListFilter{Keywords: []string{"シティリーグ用"}}))
		// デッキコード(大文字小文字は区別しない)
		require.Equal(t, []string{"dk-1"}, inUse(&entity.DeckListFilter{Keywords: []string{"xycc8y-abcdef"}}))
		// アーカイブ済みの側でも同じ
		require.Equal(t, []string{"dk-a"}, ids(true, &entity.DeckListFilter{Keywords: []string{"リザードン"}}))
		require.Empty(t, ids(true, &entity.DeckListFilter{Keywords: []string{"サーナイト"}}))
	})

	t.Run("正常系_キーワードはひらがなとカタカナ_大文字小文字を区別せず_すべての語を含むデッキに当たる", func(t *testing.T) {
		require.Equal(t, []string{"dk-1"}, inUse(&entity.DeckListFilter{Keywords: []string{"さーないと"}}))
		require.Equal(t, []string{"dk-1"}, inUse(&entity.DeckListFilter{Keywords: []string{"サーナイトEX"}}))
		// 語ごとに別の項目に当たってもよい(デッキ名とメモ)
		require.Equal(t, []string{"dk-1"}, inUse(&entity.DeckListFilter{Keywords: []string{"サーナイト", "みゅうつー"}}))
		// 片方の語しか含まないデッキは外れる
		require.Empty(t, inUse(&entity.DeckListFilter{Keywords: []string{"サーナイト", "ドラパルト"}}))
		// 項目をまたいでは当たらない(デッキ名の末尾 "ex" とポケモンの名前の先頭 "サ" をつないだ語)
		require.Empty(t, inUse(&entity.DeckListFilter{Keywords: []string{"exサーナイト"}}))
	})

	t.Run("正常系_キーワードは全角と半角_半角カタカナの違いを区別しない", func(t *testing.T) {
		// 全角の英字で半角の名前に、半角カタカナで全角の名前・ポケモンの名前に当たる
		require.Equal(t, []string{"dk-1"}, inUse(&entity.DeckListFilter{Keywords: []string{"サーナイトｅｘ"}}))
		require.Equal(t, []string{"dk-1"}, inUse(&entity.DeckListFilter{Keywords: []string{"ｻｰﾅｲﾄＥＸ"}}))
		require.Equal(t, []string{"dk-2"}, inUse(&entity.DeckListFilter{Keywords: []string{"ﾄﾞﾗﾊﾟﾙﾄ"}}))
		// 全角の数字・記号で、半角の名前(「勝率100%デッキ」)に当たる
		require.Equal(t, []string{"dk-4"}, inUse(&entity.DeckListFilter{Keywords: []string{"１００％"}}))
		// 全角のデッキコード
		require.Equal(t, []string{"dk-1"}, inUse(&entity.DeckListFilter{Keywords: []string{"ＸＹＣＣ８Ｙ"}}))
		require.Empty(t, inUse(&entity.DeckListFilter{Keywords: []string{"ｾﾞｯﾀｲﾆﾅｲ"}}))
	})

	t.Run("正常系_キーワードの記号はそのままの文字として探す", func(t *testing.T) {
		require.Equal(t, []string{"dk-4"}, inUse(&entity.DeckListFilter{Keywords: []string{"100%"}}))
		// % が「何にでも当たる」になっていれば全件が返る
		require.Empty(t, inUse(&entity.DeckListFilter{Keywords: []string{"%_%"}}))
		require.Empty(t, inUse(&entity.DeckListFilter{Keywords: []string{`\`}}))
		// 正規表現の記号も、そのままの文字として探す(「何にでも当たる」になっていれば全件が返る)
		for _, keyword := range []string{".", ".*", "[ア-ン]", "(", ")", "|", "^", "$", "+", "?", "{1}", "＊", "．"} {
			require.Empty(t, inUse(&entity.DeckListFilter{Keywords: []string{keyword}}), keyword)
		}
	})

	t.Run("正常系_キーワードは削除済みのバージョンと他人のバージョンを探さない", func(t *testing.T) {
		require.Empty(t, inUse(&entity.DeckListFilter{Keywords: []string{"消したメモ"}}))
		require.Empty(t, inUse(&entity.DeckListFilter{Keywords: []string{"他人のメモ"}}))
		require.Empty(t, inUse(&entity.DeckListFilter{Keywords: []string{"gggggg"}}))
	})

	t.Run("正常系_タグはACE_SPECどうしはいずれか_ほかはすべてが付いたデッキに当たる", func(t *testing.T) {
		require.Equal(t, []string{"dk-1"}, inUse(&entity.DeckListFilter{TagIds: []string{"tag-ace-pc"}}))
		require.Equal(t, []string{"dk-2", "dk-1"}, inUse(&entity.DeckListFilter{TagIds: []string{"tag-own-cl"}}))
		// ACE SPEC を2つ選ぶと、どちらかが付いたデッキ
		require.Equal(t, []string{"dk-2", "dk-1"}, inUse(&entity.DeckListFilter{TagIds: []string{"tag-ace-pc", "tag-ace-uc"}}))
		// 自分のタグを2つ選ぶと、両方が付いたデッキ
		require.Equal(t, []string{"dk-2"}, inUse(&entity.DeckListFilter{TagIds: []string{"tag-own-cl", "tag-own-test"}}))
		// ACE SPEC(いずれか)かつ自分のタグ(すべて)
		require.Equal(t, []string{"dk-2"}, inUse(&entity.DeckListFilter{TagIds: []string{"tag-ace-pc", "tag-ace-uc", "tag-own-test"}}))
		// 知らないタグは条件が消えて全件になるのではなく、0件になる
		require.Empty(t, inUse(&entity.DeckListFilter{TagIds: []string{"tag-unknown"}}))
		require.Empty(t, inUse(&entity.DeckListFilter{TagIds: []string{"tag-own-cl", "tag-unknown"}}))
		// アーカイブ済みの側
		require.Equal(t, []string{"dk-a"}, ids(true, &entity.DeckListFilter{TagIds: []string{"tag-ace-pc"}}))
	})

	t.Run("正常系_記録で使ったかどうかで絞る", func(t *testing.T) {
		// dk-3 は対戦した日の無い記録で使っている。削除済みの記録・他人の記録は数えない(dk-4)
		require.Equal(t, []string{"dk-2", "dk-3", "dk-1"}, inUse(&entity.DeckListFilter{UsageStatus: entity.DeckListUsageStatusUsed}))
		require.Equal(t, []string{"dk-4"}, inUse(&entity.DeckListFilter{UsageStatus: entity.DeckListUsageStatusUnused}))
		require.Equal(t, []string{"dk-a"}, ids(true, &entity.DeckListFilter{UsageStatus: entity.DeckListUsageStatusUsed}))
		require.Empty(t, ids(true, &entity.DeckListFilter{UsageStatus: entity.DeckListUsageStatusUnused}))
	})

	t.Run("正常系_使った期間はその期間の記録で使ったデッキに当たり_両端の日を含む", func(t *testing.T) {
		october := &entity.RecordListFilter{From: "2026-10-01", To: "2026-10-31"}
		// 削除済みの記録(dk-3 の 10/15)・他人の記録(dk-4 の 10/20)は数えない
		require.Equal(t, []string{"dk-1"}, inUse(&entity.DeckListFilter{UsedPeriod: october}))
		require.Equal(t, []string{"dk-a"}, ids(true, &entity.DeckListFilter{UsedPeriod: october}))
		// used を付けても同じ
		require.Equal(t, []string{"dk-1"}, inUse(&entity.DeckListFilter{UsedPeriod: october, UsageStatus: entity.DeckListUsageStatusUsed}))
		// 両端の日を含む
		require.Equal(t, []string{"dk-2"}, inUse(&entity.DeckListFilter{UsedPeriod: &entity.RecordListFilter{From: "2026-11-03", To: "2026-11-03"}}))
		require.Equal(t, []string{"dk-2", "dk-1"}, inUse(&entity.DeckListFilter{UsedPeriod: &entity.RecordListFilter{From: "2026-11-03"}}))
		// 交差が空の期間(From > To)は0件
		require.Empty(t, inUse(&entity.DeckListFilter{UsedPeriod: &entity.RecordListFilter{From: "2026-12-01", To: "2026-11-01"}}))
	})

	t.Run("正常系_使っていないデッキと期間を合わせるとその期間に使っていないデッキに当たる", func(t *testing.T) {
		november := &entity.RecordListFilter{From: "2026-11-01", To: "2026-11-30"}
		require.Equal(t, []string{"dk-4", "dk-3", "dk-1"}, inUse(&entity.DeckListFilter{UsedPeriod: november, UsageStatus: entity.DeckListUsageStatusUnused}))
		require.Equal(t, []string{"dk-a"}, ids(true, &entity.DeckListFilter{UsedPeriod: november, UsageStatus: entity.DeckListUsageStatusUnused}))
	})

	t.Run("正常系_対戦環境は例外の公式イベントを効かせた範囲で判定する", func(t *testing.T) {
		// 10/1〜10/31 の環境。9601(11/3 開催)はこの環境の記録として数える
		withException := &entity.RecordListFilter{
			EnvironmentId: "env-oct",
			EnvironmentPeriod: &entity.RecordListEnvironmentPeriod{
				From: "2026-10-01", To: "2026-11-01", IncludeOfficialEventIds: []uint{9601},
			},
		}
		require.Equal(t, []string{"dk-2", "dk-1"}, inUse(&entity.DeckListFilter{UsedPeriod: withException}))

		// 11/1 からのいまの環境(終わりで区切らない)。9601 は別の環境の記録として外す
		current := &entity.RecordListFilter{
			EnvironmentId: "env-nov",
			EnvironmentPeriod: &entity.RecordListEnvironmentPeriod{
				From: "2026-11-01", ExcludeOfficialEventIds: []uint{9601},
			},
		}
		require.Equal(t, []string{"dk-1"}, inUse(&entity.DeckListFilter{UsedPeriod: current}))
		require.Equal(t, []string{"dk-2", "dk-4", "dk-3"}, inUse(&entity.DeckListFilter{UsedPeriod: current, UsageStatus: entity.DeckListUsageStatusUnused}))
	})

	t.Run("正常系_条件を組み合わせるとすべてを満たすデッキに当たる", func(t *testing.T) {
		require.Equal(t, []string{"dk-1"}, inUse(&entity.DeckListFilter{
			Keywords:    []string{"サーナイト"},
			TagIds:      []string{"tag-own-cl"},
			UsageStatus: entity.DeckListUsageStatusUsed,
			UsedPeriod:  &entity.RecordListFilter{From: "2026-12-01", To: "2026-12-31"},
		}))
		require.Empty(t, inUse(&entity.DeckListFilter{
			Keywords: []string{"サーナイト"},
			TagIds:   []string{"tag-own-test"},
		}))
	})

	t.Run("正常系_絞り込んだままカーソルで続きを辿れる", func(t *testing.T) {
		filter := &entity.DeckListFilter{UsageStatus: entity.DeckListUsageStatusUsed}

		first, err := r.FindByUserIdWithFilter(ctx, uid, false, filter, 2, 0, time.Time{})
		require.NoError(t, err)
		require.Len(t, first, 2)
		// 先頭のページはお気に入り(dk-2)が先頭
		require.Equal(t, "dk-2", first[0].ID)
		require.Equal(t, "dk-3", first[1].ID)

		// 続きは登録日時がカーソルより前のデッキ。お気に入りを繰り上げない並びなので dk-2 が再び返る
		// (画面の側が取得済みのデッキを足さない)。条件に合わない dk-4 は続きにも出ない
		rest, err := r.FindByUserIdWithFilter(ctx, uid, false, filter, 10, 0, first[1].CreatedAt)
		require.NoError(t, err)
		restIds := []string{}
		for _, deck := range rest {
			restIds = append(restIds, deck.ID)
		}
		require.Equal(t, []string{"dk-2", "dk-1"}, restIds)
	})

	t.Run("正常系_絞り込んでもスプライト_タグ_最新のバージョンが付いて返る", func(t *testing.T) {
		decks, err := r.FindByUserIdWithFilter(ctx, uid, false, &entity.DeckListFilter{Keywords: []string{"ミュウツー"}}, 10, 0, time.Time{})
		require.NoError(t, err)
		require.Len(t, decks, 1)
		require.Equal(t, "dc-1-new", decks[0].LatestDeckCode.ID)
		require.Len(t, decks[0].PokemonSprites, 1)
		require.Len(t, decks[0].Tags, 2)
	})

	t.Run("正常系_絞り込みで選べるタグは本人のデッキに付いているタグだけを返す", func(t *testing.T) {
		tags, err := NewTag(db).FindAttachedToDecksByUserId(ctx, uid)
		require.NoError(t, err)

		names := []string{}
		for _, tag := range tags {
			names = append(names, tag.ID)
		}
		// プリセット(ACE SPEC)を先に id 昇順、そのあとに自分のタグ
		require.Equal(t, []string{"tag-ace-pc", "tag-ace-uc"}, names[:2])
		require.ElementsMatch(t, []string{"tag-own-cl", "tag-own-test"}, names[2:])

		// デッキの無い人は空
		tags, err = NewTag(db).FindAttachedToDecksByUserId(ctx, "nobody")
		require.NoError(t, err)
		require.Empty(t, tags)
	})
}

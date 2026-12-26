package infrastructure

import "strings"

/*
 * 記録の一覧のキーワード検索(RecordListFilter.Keywords)の条件。
 *
 * 1語につき、次のどれかに含まれていれば当たる。
 *   - 記録が紐づくイベントの名前(公式・Tonamel・自由形式)、公式イベントの店舗名・会場
 *   - 記録のメモ
 *   - その記録の対戦の相手デッキ(表記と、アイコンのポケモン名)・対戦のメモ・ゲームのメモ
 *
 * メモは記録より対戦の側に書かれている(2026-12-12 の本番で、記録のメモは 0 件、対戦のメモは約 3,000 件)。
 *
 * 自由形式イベント・対戦・ゲームは「その記録の持ち主のもの」に限ってたどる(user_id の一致)。
 * 削除済みのものはたどらない。
 *
 * 表記のゆれ(ひらがな・カタカナ、全角・半角、半角カタカナ、英字の大文字・小文字)は、語の側を正規表現に
 * 直して吸収する(keyword_pattern.go)。探す先は変換しない。
 *
 * 作りは「記録1件ぶんの探す先を1本の文字列にまとめ、語ごとの正規表現をまとめて照合する」。
 * 最初は語ごと・列ごとに EXISTS で探していて、記録 1,500 件・対戦 7,500 件の利用者(本番の最多の約10倍)で
 * 1語 370ms・5語 1,100ms かかった。対戦を `m.user_id = records.user_id` で引くと、記録1件ごとに利用者の
 * 全対戦の索引を読む計画(BitmapAnd)にもなっていた。いまの形は語の数によらず探す先を記録1件につき1回だけ作り、
 * 持ち主の確認は FILTER に置いて索引の選択に使わせない(対戦は record_id の索引だけで引く)。
 *
 * 項目の区切りは改行。語は空白で区切られたものなので改行を含まず、項目をまたいで当たることは無い。
 */

// foldKana は、ひらがなをカタカナに寄せる(言い換えの表と語を比べるのに使う)。
func foldKana(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'ぁ' && r <= 'ゖ' {
			return r + ('ァ' - 'ぁ')
		}
		return r
	}, s)
}

/*
 * recordKeywordHaystackSQL は、記録1件ぶんの探す先(イベント名・店舗名・会場・記録のメモ・
 * 対戦の相手デッキとそのポケモン名・対戦のメモ・ゲームのメモ)を改行でつないだ文字列を作る式。
 *
 * イベントはスカラー副問い合わせで主キーから引く(EXISTS にすると、プランナが表全体を読む
 * hashed SubPlan を選ぶことがあった)。NULL の項目は concat_ws が飛ばす。
 *
 * 相手のデッキのポケモン名(対戦に付けたアイコン)は、対戦ごとに引く。記録ごとにまとめて引く形
 * (matches を record_id と user_id で絞って結合)は、上の BitmapAnd の計画になって遅かった
 * (2026-12-26 に計測。対戦ごと 258ms、記録ごと 362ms)。
 */
var recordKeywordHaystackSQL = "concat_ws(chr(10), records.memo," +
	" (SELECT concat_ws(chr(10), oe.title, oe.shop_name, oe.venue) FROM official_events oe WHERE oe.id = records.official_event_id)," +
	" (SELECT te.title FROM tonamel_events te WHERE te.id = records.tonamel_event_id)," +
	" (SELECT ue.title FROM unofficial_events ue WHERE ue.id = records.unofficial_event_id" +
	" AND ue.user_id = records.user_id AND ue.deleted_at IS NULL)," +
	" (SELECT string_agg(concat_ws(chr(10), m.opponents_deck_info, m.memo," +
	" (SELECT string_agg(ps.name, chr(10)) FROM match_pokemon_sprites mps" +
	" JOIN pokemon_sprites ps ON ps.id = mps.pokemon_sprite_id WHERE mps.match_id = m.id)," +
	" (SELECT string_agg(g.memo, chr(10)) FILTER (WHERE g.user_id = records.user_id AND g.deleted_at IS NULL)" +
	" FROM games g WHERE g.match_id = m.id)), chr(10))" +
	" FILTER (WHERE m.user_id = records.user_id AND m.deleted_at IS NULL)" +
	" FROM matches m WHERE m.record_id = records.id))"

/*
 * recordKeywordAliases は、同じものを指す言い方の組。語が組のどれかと一致すれば(大文字小文字・全角半角・
 * ひらがなカタカナを区別しない。部分一致ではなく語全体で比べる)、組のどれかを含む記録に当たる。
 * 「CL」で、名前に略称を含まない公式イベント「チャンピオンズリーグ2027 千葉」の記録を探せるようにする。
 * 逆向きも効く(「チャンピオンズリーグ」で、メモに「CL」とだけ書いた記録にも当たる)。
 */
var recordKeywordAliases = [][]string{
	{"CL", "チャンピオンズリーグ"},
}

// normalizeKeywordAliasKey は、言い換えの表と語を比べるための形にする
// (全角の英数記号を半角、半角カタカナを全角、ひらがなをカタカナに寄せ、小文字にする)。
func normalizeKeywordAliasKey(s string) string {
	return strings.ToLower(foldKana(normalizeKeywordWidth(s)))
}

// recordKeywordAlternatives は、語と同じものを指す言い方の組を返す。言い換えの表に無い語なら nil。
// 語そのものは返さない(組のどれかと書き方が違うだけなので、正規表現にすると同じものになる)。
func recordKeywordAlternatives(keyword string) []string {
	key := normalizeKeywordAliasKey(keyword)
	for _, group := range recordKeywordAliases {
		for _, alias := range group {
			if normalizeKeywordAliasKey(alias) == key {
				return group
			}
		}
	}

	return nil
}

// recordKeywordQuery は、すべての語を含む記録に当たる条件と、その引数を返す。
// 言い換えの表に当たる語は、同じものを指す言い方のどれかを含む記録に当たる。
func recordKeywordQuery(keywords []string) (string, []any) {
	return keywordQuery(recordKeywordHaystackSQL, keywords, recordKeywordAlternatives)
}

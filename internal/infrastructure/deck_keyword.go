package infrastructure

/*
 * デッキの一覧のキーワード検索(DeckListFilter.Keywords)の条件。
 *
 * 1語につき、次のどれかに含まれていれば当たる。
 *   - デッキの名前
 *   - デッキのポケモン(スプライト)の名前
 *   - そのデッキのバージョン(デッキコード)のメモ・デッキコード
 *
 * バージョンは「そのデッキの持ち主のもの」に限ってたどる(user_id の一致。一覧に出す最新バージョンと同じ)。
 * 削除済みのバージョンはたどらない。
 *
 * 表記のゆれ(ひらがな・カタカナ、全角・半角、半角カタカナ、英字の大文字・小文字)は、語の側を正規表現に
 * 直して吸収する(keyword_pattern.go。記録の一覧と同じ)。探す先は変換しない。
 *
 * 項目の区切りは改行。語は空白で区切られたものなので改行を含まず、項目をまたいで当たることは無い。
 */

// deckKeywordHaystackSQL は、デッキ1件ぶんの探す先(名前・ポケモンの名前・バージョンのデッキコードとメモ)を
// 改行でつないだ文字列を作る式。NULL の項目は concat_ws が飛ばす。
var deckKeywordHaystackSQL = "concat_ws(chr(10), decks.name," +
	" (SELECT string_agg(ps.name, chr(10)) FROM deck_pokemon_sprites dps" +
	" JOIN pokemon_sprites ps ON ps.id = dps.pokemon_sprite_id WHERE dps.deck_id = decks.id)," +
	" (SELECT string_agg(concat_ws(chr(10), dc.code, dc.memo), chr(10)) FROM deck_codes dc" +
	" WHERE dc.deck_id = decks.id AND dc.user_id = decks.user_id AND dc.deleted_at IS NULL))"

// deckKeywordQuery は、すべての語を含むデッキに当たる条件と、その引数を返す。
// 探す先の式は、語の数によらずデッキ1件につき1回だけ計算する。
func deckKeywordQuery(keywords []string) (string, []any) {
	return keywordQuery(deckKeywordHaystackSQL, keywords, nil)
}

package infrastructure

import "strings"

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
 * 大文字小文字は ILIKE で、ひらがな・カタカナの違いは両辺をカタカナに寄せて吸収する
 * (「さーないと」で「サーナイト」に当たる)。作りは記録の一覧(record_keyword.go)と同じで、
 * デッキ1件ぶんの探す先を改行でつないだ1本の文字列にし、カタカナに寄せるのは1回だけにする
 * (重いのは照合ではなく translate() のため)。
 *
 * 項目の区切りは改行。語は空白で区切られたものなので改行を含まず、項目をまたいで当たることは無い。
 */

/*
 * deckKeywordHaystackSQL は、デッキ1件ぶんの探す先(名前・ポケモンの名前・バージョンのデッキコードとメモ)を
 * 改行でつなぎ、ひらがなをカタカナに寄せた文字列を作る式。NULL の項目は concat_ws が飛ばす。
 * 変換表は定数なので、引数にせず SQL に書き込む。
 */
var deckKeywordHaystackSQL = "translate(concat_ws(chr(10), decks.name," +
	" (SELECT string_agg(ps.name, chr(10)) FROM deck_pokemon_sprites dps" +
	" JOIN pokemon_sprites ps ON ps.id = dps.pokemon_sprite_id WHERE dps.deck_id = decks.id)," +
	" (SELECT string_agg(concat_ws(chr(10), dc.code, dc.memo), chr(10)) FROM deck_codes dc" +
	" WHERE dc.deck_id = decks.id AND dc.user_id = decks.user_id AND dc.deleted_at IS NULL))," +
	" '" + hiraganaChars + "', '" + katakanaChars + "')"

/*
 * deckKeywordQuery は、すべての語を含むデッキに当たる条件と、その引数を返す。
 *
 * 語ごとの部分一致のパターンを ILIKE ALL で照合する。ESCAPE は付けられない書き方(ILIKE ALL)だが、
 * LIKE の既定のエスケープ文字は \ なので、escapeLikePattern のエスケープはそのまま効く。
 * 探す先の式は、語の数によらずデッキ1件につき1回だけ計算する。
 */
func deckKeywordQuery(keywords []string) (string, []any) {
	placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(keywords)), ", ")
	args := make([]any, len(keywords))
	for i, keyword := range keywords {
		args[i] = "%" + escapeLikePattern(foldKana(keyword)) + "%"
	}

	return deckKeywordHaystackSQL + " ILIKE ALL (CAST(ARRAY[" + placeholders + "] AS text[]))", args
}

package infrastructure

import (
	"slices"
	"strings"
)

/*
 * 記録の一覧のキーワード検索(RecordListFilter.Keywords)の条件。
 *
 * 1語につき、次のどれかに含まれていれば当たる。
 *   - 記録が紐づくイベントの名前(公式・Tonamel・自由形式)、公式イベントの店舗名・会場
 *   - 記録のメモ
 *   - その記録の対戦の相手デッキ・対戦のメモ・ゲームのメモ
 *
 * メモは記録より対戦の側に書かれている(2026-12-12 の本番で、記録のメモは 0 件、対戦のメモは約 3,000 件)。
 *
 * 自由形式イベント・対戦・ゲームは「その記録の持ち主のもの」に限ってたどる(user_id の一致)。
 * 削除済みのものはたどらない。
 *
 * 大文字小文字は ILIKE で、ひらがな・カタカナの違いは両辺をカタカナに寄せて吸収する
 * (「さーないと」で「サーナイト」に当たる。webapp の相手デッキ候補の toKatakana と同じ考え方)。
 *
 * 作りは「記録1件ぶんの探す先を1本の文字列にまとめ、カタカナに寄せるのは1回だけ」にしている。
 * 重いのは照合ではなく translate() で、素の ILIKE の約15倍かかる(22.7 万行の対戦のメモで
 * 1,000ms 対 66ms。2026-12-12 に計測)。最初は語ごと・列ごとに EXISTS で translate() していて、
 * 記録 1,500 件・対戦 7,500 件の利用者(本番の最多の約10倍)で 1語 370ms・5語 1,100ms かかった。
 * 対戦を `m.user_id = records.user_id` で引くと、記録1件ごとに利用者の全対戦の索引を読む計画
 * (BitmapAnd)にもなっていた。いまの形は語の数によらず translate() が記録1件につき1回で、
 * 持ち主の確認は FILTER に置いて索引の選択に使わせない(対戦は record_id の索引だけで引く)。
 *
 * 項目の区切りは改行。語は空白で区切られたものなので改行を含まず、項目をまたいで当たることは無い。
 */

// hiraganaChars / katakanaChars は、ひらがな(ぁ〜ゖ)と、それぞれに対応するカタカナ(ァ〜ヶ)。
// translate() にそのまま渡す。どちらも Unicode で同じ並び・同じ数(86 文字)。
var hiraganaChars, katakanaChars = func() (string, string) {
	var h, k strings.Builder
	for r := 'ぁ'; r <= 'ゖ'; r++ {
		h.WriteRune(r)
		k.WriteRune(r + ('ァ' - 'ぁ'))
	}

	return h.String(), k.String()
}()

// foldKana は、利用者が入力した語のひらがなをカタカナに寄せる(SQL 側の recordKeywordHaystackSQL と対)。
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
 * 対戦の相手デッキとメモ・ゲームのメモ)を改行でつなぎ、ひらがなをカタカナに寄せた文字列を作る式。
 *
 * イベントはスカラー副問い合わせで主キーから引く(EXISTS にすると、プランナが表全体を
 * translate() しながら読む hashed SubPlan を選ぶことがあった)。NULL の項目は concat_ws が飛ばす。
 * 変換表は定数なので、引数にせず SQL に書き込む。
 */
var recordKeywordHaystackSQL = "translate(concat_ws(chr(10), records.memo," +
	" (SELECT concat_ws(chr(10), oe.title, oe.shop_name, oe.venue) FROM official_events oe WHERE oe.id = records.official_event_id)," +
	" (SELECT te.title FROM tonamel_events te WHERE te.id = records.tonamel_event_id)," +
	" (SELECT ue.title FROM unofficial_events ue WHERE ue.id = records.unofficial_event_id" +
	" AND ue.user_id = records.user_id AND ue.deleted_at IS NULL)," +
	" (SELECT string_agg(concat_ws(chr(10), m.opponents_deck_info, m.memo," +
	" (SELECT string_agg(g.memo, chr(10)) FILTER (WHERE g.user_id = records.user_id AND g.deleted_at IS NULL)" +
	" FROM games g WHERE g.match_id = m.id)), chr(10))" +
	" FILTER (WHERE m.user_id = records.user_id AND m.deleted_at IS NULL)" +
	" FROM matches m WHERE m.record_id = records.id))," +
	" '" + hiraganaChars + "', '" + katakanaChars + "')"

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
// (ひらがなをカタカナ、全角の英数記号を半角に寄せ、小文字にする)。
func normalizeKeywordAliasKey(s string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if r >= '！' && r <= '～' {
			return r - ('！' - '!')
		}
		return r
	}, foldKana(s)))
}

// recordKeywordAlternatives は、語と同じものを指す言い方(語そのものを先頭に、重複なし)を返す。
// 言い換えの表に無い語なら nil。
func recordKeywordAlternatives(keyword string) []string {
	key := normalizeKeywordAliasKey(keyword)
	for _, group := range recordKeywordAliases {
		for _, alias := range group {
			if normalizeKeywordAliasKey(alias) != key {
				continue
			}
			alternatives := []string{keyword}
			for _, other := range group {
				if !slices.Contains(alternatives, other) {
					alternatives = append(alternatives, other)
				}
			}
			return alternatives
		}
	}

	return nil
}

// escapeKeywordRegexp は、語を正規表現(PostgreSQL の ARE)の中でそのままの文字として扱うよう、
// ASCII の英数字以外の記号を \ でエスケープする。ASCII 以外の文字(日本語など)はそのまま
// (ARE では「\ + 英数字」がエスケープ列になり、日本語が英数字と見なされると誤りになるため付けない)。
func escapeKeywordRegexp(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x80 && !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}

	return b.String()
}

/*
 * recordKeywordQuery は、すべての語を含む記録に当たる条件と、その引数を返す。
 *
 * ふだんは語ごとの部分一致のパターンを ILIKE ALL で照合する。ESCAPE は付けられない書き方(ILIKE ALL)だが、
 * LIKE の既定のエスケープ文字は \ なので、escapeLikePattern のエスケープはそのまま効く。
 *
 * 言い換えの表に当たる語があるときだけ、語ごとの正規表現(言い換えは (?:a|b))を大文字小文字を区別しない
 * ~* ALL で照合する。LIKE には「どれか」が書けず、語ごとに ILIKE を分けると探す先の式(translate())を
 * 語の数だけ計算することになるため。どちらも探す先の式は記録1件につき1回だけ計算する。
 */
func recordKeywordQuery(keywords []string) (string, []any) {
	placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(keywords)), ", ")
	args := make([]any, len(keywords))

	hasAlias := false
	for _, keyword := range keywords {
		if recordKeywordAlternatives(keyword) != nil {
			hasAlias = true
			break
		}
	}

	if !hasAlias {
		for i, keyword := range keywords {
			args[i] = "%" + escapeLikePattern(foldKana(keyword)) + "%"
		}
		return recordKeywordHaystackSQL + " ILIKE ALL (CAST(ARRAY[" + placeholders + "] AS text[]))", args
	}

	for i, keyword := range keywords {
		alternatives := recordKeywordAlternatives(keyword)
		if alternatives == nil {
			args[i] = escapeKeywordRegexp(foldKana(keyword))
			continue
		}
		escaped := make([]string, len(alternatives))
		for j, alternative := range alternatives {
			escaped[j] = escapeKeywordRegexp(foldKana(alternative))
		}
		args[i] = "(?:" + strings.Join(escaped, "|") + ")"
	}
	return recordKeywordHaystackSQL + " ~* ALL (CAST(ARRAY[" + placeholders + "] AS text[]))", args
}

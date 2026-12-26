package infrastructure

import (
	"slices"
	"strings"

	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
	"golang.org/x/text/width"
)

/*
 * 一覧のキーワード検索(記録の一覧・デッキの一覧)で、表記のゆれを吸収するための、語から正規表現への変換。
 *
 * 語を1文字ずつ「その文字の書き方のどれか」に当たる正規表現(PostgreSQL の ARE)に直し、探す先(haystack)は
 * 何も変換せずにそのまま照合する。吸収する違いは次のとおり。
 *   - ひらがな・カタカナ(「さーないと」で「サーナイト」)
 *   - 全角・半角の英数字と記号(「ex」で「ｅｘ」、「２」で「2」)
 *   - 半角カタカナ(「ｶﾞﾌﾞﾘｱｽ」で「ガブリアス」。逆も当たる)
 *   - 英字の大文字・小文字(照合を ~* で行う。全角の英字は両方の書き方を並べる)
 *
 * 2026-12-25 までは、探す先を translate() でカタカナに寄せてから ILIKE で照合していた。重いのは照合ではなく
 * translate() で(素の ILIKE の約15倍)、変換表に全角の英数字を足すとさらに重くなる。語の側を正規表現にすると
 * 探す先の変換が要らない。2026-12-26 に PostgreSQL 16 で測ると、記録 1,500 件・対戦 7,500 件の利用者
 * (本番の最多の約10倍)で、どの記録にも当たらない語が 124ms → 30ms になった(語の数を5つにしても変わらない)。
 * この差で、対戦ごとに相手のデッキのポケモン名を引く分(約 100ms)をまかなっている。
 *
 * 正規表現には量指定子も「.」も使わない(文字と、文字の集まりだけ)。語は空白で区切られたものなので改行を含まず、
 * 探す先の項目の区切り(改行)をまたいで当たることは無い。
 */

// 半角カタカナと、その記号(｡｢｣､･ｰ と濁点・半濁点)の範囲
const (
	halfwidthKanaFirst = '｡'
	halfwidthKanaLast  = 'ﾟ'
)

// 全角の英数字・記号(！〜～)と、対応する半角(!〜~)の差
const fullwidthASCIIOffset = '！' - '!'

/*
 * normalizeKeywordWidth は、語を「全角のカタカナ・半角の英数字と記号」の書き方に寄せる。
 * 変換するのは全角の英数字・記号と半角カタカナだけで、ほかの文字には触れない。
 * 半角カタカナの濁点・半濁点は別の文字なので、全角に直したあと前の文字と合成する(「ｶﾞ」→「ガ」)。
 */
func normalizeKeywordWidth(s string) string {
	hasHalfwidthKana := false
	s = strings.Map(func(r rune) rune {
		if r >= '！' && r <= '～' {
			return r - fullwidthASCIIOffset
		}
		if r >= halfwidthKanaFirst && r <= halfwidthKanaLast {
			hasHalfwidthKana = true
		}
		return r
	}, s)

	if !hasHalfwidthKana {
		return s
	}

	// 全角の英数字は上で半角にしてあるので、ここで変わるのは半角カタカナだけ
	folded, _, err := transform.String(transform.Chain(width.Fold, norm.NFC), s)
	if err != nil {
		// 変換に失敗するのは不正なバイト列だけ(語は正しい UTF-8 だと確かめてある)。元の語のまま探す
		return s
	}

	return folded
}

// halfwidthKana は、全角のカタカナ・記号 r を半角カタカナで書いた形を返す(「ガ」→「ｶﾞ」、「ー」→「ｰ」)。
// 半角の書き方が無ければ空文字。
func halfwidthKana(r rune) string {
	narrow := width.Narrow.String(norm.NFD.String(string(r)))
	for _, n := range narrow {
		if n < halfwidthKanaFirst || n > halfwidthKanaLast {
			return ""
		}
	}

	return narrow
}

// keywordRuneForms は、文字 r の書き方(r そのものを先頭に、重複なし)を返す。
// r は normalizeKeywordWidth を通し、半角の英字を小文字にしたあとの文字。半角の英字の大文字・小文字は
// 照合(~*)に任せるが、全角の英字は、データベースのロケールによっては大文字・小文字が同じと見なされないので、
// 両方を並べる。
func keywordRuneForms(r rune) []string {
	forms := []string{string(r)}
	add := func(form string) {
		if form != "" && !slices.Contains(forms, form) {
			forms = append(forms, form)
		}
	}

	switch {
	case r >= 'ぁ' && r <= 'ゖ':
		katakana := r + ('ァ' - 'ぁ')
		add(string(katakana))
		add(halfwidthKana(katakana))
	case r >= 'ァ' && r <= 'ヶ':
		add(string(r - ('ァ' - 'ぁ')))
		add(halfwidthKana(r))
	case r >= 'a' && r <= 'z':
		add(string(r + fullwidthASCIIOffset))
		add(string(r - 'a' + 'A' + fullwidthASCIIOffset))
	case r >= '!' && r <= '~':
		add(string(r + fullwidthASCIIOffset))
	default:
		// 長音・中黒・句読点・かぎ括弧(「ー」と「ｰ」など)
		add(halfwidthKana(r))
	}

	return forms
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
 * keywordPattern は、語を含む文字列に当たる正規表現を返す。1文字ごとに、その文字の書き方のどれかに当たる
 * (?:a|b) を並べる(書き方が1つだけの文字はそのまま)。例: 「さナEx」→ (?:さ|サ|ｻ)(?:ナ|な|ﾅ)(?:e|ｅ|Ｅ)(?:x|ｘ|Ｘ)
 *
 * 文字の集まり([…])ではなく (?:…|…) にしているのは、半角カタカナの濁音が2文字(「ｶﾞ」)で、[…] に入らないため。
 */
func keywordPattern(keyword string) string {
	var b strings.Builder
	for _, r := range normalizeKeywordWidth(keyword) {
		// 半角の英字は小文字にそろえる(大文字・小文字は照合が区別しないので、同じ語は同じ正規表現にする)
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}

		forms := keywordRuneForms(r)
		if len(forms) == 1 {
			b.WriteString(escapeKeywordRegexp(forms[0]))
			continue
		}

		b.WriteString("(?:")
		for i, form := range forms {
			if i > 0 {
				b.WriteByte('|')
			}
			b.WriteString(escapeKeywordRegexp(form))
		}
		b.WriteByte(')')
	}

	return b.String()
}

/*
 * keywordQuery は、探す先の式 haystackSQL が keywords のすべての語を含む、という条件と、その引数を返す。
 * 語ごとの正規表現を、大文字小文字を区別しない ~* ALL でまとめて照合する(探す先の式は1件につき1回だけ計算する)。
 *
 * alternatives は、語と同じものを指す言い方を返す関数(無ければ nil を返す。関数そのものが nil でもよい)。
 * 言い方があれば、そのどれかを含むものに当たる。
 */
func keywordQuery(haystackSQL string, keywords []string, alternatives func(string) []string) (string, []any) {
	placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(keywords)), ", ")
	args := make([]any, len(keywords))

	for i, keyword := range keywords {
		var others []string
		if alternatives != nil {
			others = alternatives(keyword)
		}
		if others == nil {
			args[i] = keywordPattern(keyword)
			continue
		}

		// 書き方が違うだけの言い方(「cl」と「CL」)は同じ正規表現になるので、1つにまとめる
		var patterns []string
		for _, other := range others {
			if pattern := keywordPattern(other); !slices.Contains(patterns, pattern) {
				patterns = append(patterns, pattern)
			}
		}
		args[i] = "(?:" + strings.Join(patterns, "|") + ")"
	}

	return haystackSQL + " ~* ALL (CAST(ARRAY[" + placeholders + "] AS text[]))", args
}

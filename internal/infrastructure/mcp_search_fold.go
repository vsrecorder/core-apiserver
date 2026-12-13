package infrastructure

import "strings"

/*
 * MCP の対戦の検索(list_matches の opponent_deck・memo_query)で、表記のゆれを吸収するための変換。
 *
 * 探す語は AI エージェントか利用者が書いたもので、保存されている表記と、空白の有無・全角半角・
 * ひらがなカタカナが食い違うことがある(「ドラパルト ex」と「ドラパルトex」、「ｅｘ」と「ex」、
 * 「さーないと」と「サーナイト」)。バトラボの MCP では、こうした食い違いが「見つかりません」のエラーの
 * 大半だった。こちらは当たらないとエラーではなく 0 件が返り、AI は「その対戦は無い」と読んでしまう。
 *
 * 探す語(Go の foldMcpSearchText)と探す先(SQL の mcpFoldedSQL)の両方を、同じ形に寄せてから比べる。
 *   - ひらがな(ぁ〜ゖ)はカタカナ(ァ〜ヶ)に
 *   - 全角の英数字と記号(！〜～)は半角(!〜~)に
 *   - 空白(半角の空白と全角の空白)は取り除く
 * 大文字と小文字は、これまでどおり ILIKE が区別しない。半角カタカナは寄せない(濁点が別の文字で、
 * 1文字ずつの置き換えでは直せない)。
 *
 * PostgreSQL の normalize(…, NFKC) は使わない。全角半角も半角カタカナも一度に寄せられるが、
 * 2026-12-13 に測ると、メモ 1,300 文字 × 500 件(本番でいちばん多い利用者に近い量)で 1.7 秒かかった
 * (translate() は 0.45 秒、素の ILIKE は 6ms)。translate() も素の ILIKE よりは重いので、
 * 探す先は持ち主の対戦に絞ったあとで変換する(問い合わせの形は McpMatch.FindByUserId を参照)。
 */

// mcpFoldFrom / mcpFoldTo は translate() に渡す変換表。mcpFoldFrom のうち mcpFoldTo に相手のいない
// 末尾の文字(空白)は、translate() が取り除く。記号(' や \ や %)を含むので、SQL には書き込まず引数で渡す。
var mcpFoldFrom, mcpFoldTo = func() (string, string) {
	var from, to strings.Builder

	for r := 'ぁ'; r <= 'ゖ'; r++ {
		from.WriteRune(r)
		to.WriteRune(r + ('ァ' - 'ぁ'))
	}

	for r := '！'; r <= '～'; r++ {
		from.WriteRune(r)
		to.WriteRune(r - ('！' - '!'))
	}

	// 取り除く文字(相手を書かない)。
	from.WriteRune(' ')
	from.WriteRune('　')

	return from.String(), to.String()
}()

// mcpFoldedSQL は、列 column の値を比べる形に寄せる式を返す(引数は mcpFoldFrom・mcpFoldTo の順に2つ)。
func mcpFoldedSQL(column string) string {
	return "translate(" + column + ", ?, ?)"
}

// foldMcpSearchText は、探す語を比べる形に寄せる(SQL 側の mcpFoldedSQL と同じ変換)。
func foldMcpSearchText(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'ぁ' && r <= 'ゖ':
			return r + ('ァ' - 'ぁ')
		case r >= '！' && r <= '～':
			return r - ('！' - '!')
		case r == ' ' || r == '　':
			return -1
		}

		return r
	}, s)
}

package infrastructure

import (
	"fmt"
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
 * 1人の記録は多くて百数十件・対戦は数百件なので、索引の効かない部分一致でも重くない
 * (2026-12-12 の本番で、最多の利用者が記録 143 件・対戦 465 件)。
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

// foldKana は、利用者が入力した語のひらがなをカタカナに寄せる(SQL 側の kanaFoldSQL と対)。
func foldKana(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'ぁ' && r <= 'ゖ' {
			return r + ('ァ' - 'ぁ')
		}
		return r
	}, s)
}

// kanaFoldSQL は、列の値のひらがなをカタカナに寄せて ILIKE で比べる SQL 片を返す。
// NULL の列は空文字として扱う(当たらない)。変換表は定数なので、引数にせず SQL に書き込む。
func kanaFoldSQL(column string) string {
	return fmt.Sprintf(
		`translate(COALESCE(%s, ''), '%s', '%s') ILIKE ? ESCAPE '\'`,
		column, hiraganaChars, katakanaChars,
	)
}

// recordKeywordCondition は1語ぶんの条件。プレースホルダは recordKeywordArgs が同じ数だけ埋める。
var recordKeywordCondition = "(" + strings.Join([]string{
	kanaFoldSQL("records.memo"),
	"EXISTS (SELECT 1 FROM official_events oe WHERE oe.id = records.official_event_id AND (" +
		kanaFoldSQL("oe.title") + " OR " + kanaFoldSQL("oe.shop_name") + " OR " + kanaFoldSQL("oe.venue") + "))",
	"EXISTS (SELECT 1 FROM tonamel_events te WHERE te.id = records.tonamel_event_id AND " + kanaFoldSQL("te.title") + ")",
	"EXISTS (SELECT 1 FROM unofficial_events ue WHERE ue.id = records.unofficial_event_id" +
		" AND ue.user_id = records.user_id AND ue.deleted_at IS NULL AND " + kanaFoldSQL("ue.title") + ")",
	"EXISTS (SELECT 1 FROM matches m WHERE m.record_id = records.id" +
		" AND m.user_id = records.user_id AND m.deleted_at IS NULL AND (" +
		kanaFoldSQL("m.opponents_deck_info") + " OR " + kanaFoldSQL("m.memo") +
		" OR EXISTS (SELECT 1 FROM games g WHERE g.match_id = m.id" +
		" AND g.user_id = records.user_id AND g.deleted_at IS NULL AND " + kanaFoldSQL("g.memo") + ")))",
}, " OR ") + ")"

// recordKeywordPlaceholders は recordKeywordCondition の ? の数。
var recordKeywordPlaceholders = strings.Count(recordKeywordCondition, "?")

// recordKeywordArgs は1語ぶんの条件の引数。どのプレースホルダも同じパターンで埋める。
func recordKeywordArgs(keyword string) []any {
	pattern := "%" + escapeLikePattern(foldKana(keyword)) + "%"

	args := make([]any, recordKeywordPlaceholders)
	for i := range args {
		args[i] = pattern
	}

	return args
}

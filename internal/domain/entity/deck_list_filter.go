package entity

import "time"

/*
 * デッキの一覧(GET /decks)の絞り込み。ゼロ値の項目は絞り込まない。
 *
 * 一覧は本人のデッキだけを返す。どの条件を指定しても、利用者(uid)での絞り込みは外れない
 * (リポジトリの FindByUserIdWithFilter が必ず付ける)。利用中・アーカイブ済みの別は絞り込みではなく、
 * 一覧の種類として別の引数(archivedFlg)で渡す。
 */

// 記録で使ったかどうか(DeckListFilter.UsageStatus)
const (
	DeckListUsageStatusUsed   = "used"
	DeckListUsageStatusUnused = "unused"
)

// DeckListTagMaxCount は一覧の絞り込みで指定できるタグの数の上限(記録の一覧と同じ)。
const DeckListTagMaxCount = RecordListTagMaxCount

/*
 * 一覧の並び(DeckListFilter.Sort)。空文字は登録の新しい順(既定)。
 *
 *   - recent:  最近使った順。本人の記録(削除済みを除く)で最後に使った日の新しい順。
 *              日は対戦した日(event_date)、無い記録は作成日。使っていないデッキは最後。
 *   - matches: 対戦数の多い順。数え方はデッキの一覧のカードに出す対戦数と同じ
 *              (全期間。集計対象外の記録・対戦と、不戦勝・不戦敗は数えない)。
 *
 * どちらも、同じ値のデッキどうしは登録の新しい順。
 */
const (
	DeckListSortRecent  = "recent"
	DeckListSortMatches = "matches"
)

/*
 * 使用デッキの選択肢(GET /decks/all)の並び。空文字なら登録の新しい順(これまでどおり)。
 *
 *   - DeckAllSortActivity: 最近使った順。ただし「最後に使った日」と「登録した日」の新しいほうで比べる。
 *     登録したばかりでまだ使っていないデッキを、いちばん下ではなく上に出すため(登録してすぐ記録を付ける流れ)。
 *     一覧の DeckListSortRecent(使っていないデッキは最後)とは、ここが違う。
 *
 * どちらも、お気に入りのデッキが先頭。同じ日のデッキどうしは登録の新しい順。
 */
const DeckAllSortActivity = "activity"

// IsValidDeckAllSort は sort が選択肢の並びとして知っている値か(空文字 = 既定を含む)を返す。
func IsValidDeckAllSort(sort string) bool {
	return sort == "" || sort == DeckAllSortActivity
}

// IsValidDeckListSort は sort が一覧の並びとして知っている値か(空文字 = 既定を含む)を返す。
func IsValidDeckListSort(sort string) bool {
	return sort == "" || sort == DeckListSortRecent || sort == DeckListSortMatches
}

/*
 * DeckListSortCursor は、並び(Sort)を指定した一覧の続きを取るためのカーソル。直前のページの最後のデッキを指す。
 *
 * Value はそのデッキの並べ替えの値(Deck.ListSortValue と同じ形)。
 *   - recent:  最後に使った日("2006-01-02")。使っていないデッキは空文字
 *   - matches: 対戦数(10進の整数)
 * CreatedAt はそのデッキの登録日時(同じ値のデッキどうしの順を決める)。
 */
type DeckListSortCursor struct {
	Value     string
	CreatedAt time.Time
}

type DeckListFilter struct {
	// Keywords はキーワード。すべての語を含むデッキに当たる(AND)。
	// 探す先はデッキ名・デッキのポケモン(スプライト)の名前・バージョンのメモ・デッキコード。
	// 英字の大文字小文字、ひらがな・カタカナ、全角・半角(半角カタカナを含む)の違いは区別しない。語の区切りと上限は記録の一覧と同じ
	// (ParseRecordListKeywords)。
	Keywords []string
	// TagIds はデッキに付いているタグ(最大 DeckListTagMaxCount 個)。
	// ACE SPEC のプリセット(TagPresetCategoryAceSpec)どうしは「いずれか」、それ以外のタグは
	// 「すべて」が付いたデッキに当たる。ACE SPEC は1つのデッキに1枚しか入らないので、「すべて」にすると
	// 2つ選んだだけでほぼ必ず0件になるため(記録の一覧の大会順位と同じ考え方)。
	TagIds []string
	// UsageStatus は記録で使ったかどうか("used" / "unused")。
	// used は本人の記録(削除済みを除く)で使ったデッキ、unused は使っていないデッキ。
	// UsedPeriod があれば、その期間の記録だけで判定する(unused は「その期間に使っていないデッキ」)。
	UsageStatus string
	// UsedPeriod は使った期間。その期間の記録で使ったデッキに当たる(UsageStatus が unused なら逆)。
	// 記録の一覧の期間と同じ意味で、期間の項目(From / To / Season / StandardRegulationId /
	// EnvironmentId / EnvironmentPeriod)だけを使う。ほかの項目は見ない。
	// nil か、期間の項目がどれも空なら期間では絞らない。
	UsedPeriod *RecordListFilter
	// Sort は一覧の並び(DeckListSort*)。空文字は登録の新しい順。絞り込みではない(IsEmpty は見ない)。
	Sort string
	// SortCursor は Sort を指定した一覧の続きを取るカーソル。nil なら先頭から。Sort が空のときは使わない
	// (登録の新しい順の続きは、リポジトリの引数 cursor で取る)。
	SortCursor *DeckListSortCursor
}

// HasPeriod は期間の項目(日付・シーズン・スタンダードレギュレーション・対戦環境)がどれか指定されているかを返す。
func (f *RecordListFilter) HasPeriod() bool {
	if f == nil {
		return false
	}

	return f.From != "" || f.To != "" || f.Season != "" || f.StandardRegulationId != "" || f.EnvironmentId != ""
}

// IsEmpty は絞り込みが何も指定されていないかを返す。
func (f *DeckListFilter) IsEmpty() bool {
	if f == nil {
		return true
	}

	return len(f.Keywords) == 0 && len(f.TagIds) == 0 && f.UsageStatus == "" && !f.UsedPeriod.HasPeriod()
}

package entity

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

type DeckListFilter struct {
	// Keywords はキーワード。すべての語を含むデッキに当たる(AND)。
	// 探す先はデッキ名・デッキのポケモン(スプライト)の名前・バージョンのメモ・デッキコード。
	// 大文字小文字と、ひらがな・カタカナの違いは区別しない。語の区切りと上限は記録の一覧と同じ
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

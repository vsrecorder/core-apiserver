package entity

// DeckCardList はデッキコード1つぶんのカードリスト(deckcard-api が公式サイトのデッキページから読んだもの)。
type DeckCardList struct {
	// TotalCards はデッキ全体の枚数(ふつうは 60)。
	TotalCards int
	// AceSpec は ACE SPEC のカード名。入っていなければ空文字。
	// ACE SPEC のカードは、Sections のどれかにも入っている(二重には数えない)。
	AceSpec string
	// Sections はカテゴリごとのカード。公式サイトの並び(ポケモン・グッズ・ポケモンのどうぐ・
	// テクニカルマシン・サポート・スタジアム・エネルギー)で、カードの無いカテゴリは含まない。
	Sections []*DeckCardSection
}

// DeckCardSection はカードリストのカテゴリ1つ。
type DeckCardSection struct {
	// Category はカテゴリの名前(「ポケモン」「グッズ」など)。
	Category string
	// Count はこのカテゴリの枚数の合計。
	Count int
	// Cards はデッキページの並び順。絵柄違いは別の行のまま(公式サイトと同じ)。
	Cards []*DeckCardEntry
}

// DeckCardEntry はカード1種類。
type DeckCardEntry struct {
	Name  string
	Count int
	// Ability と Attacks はポケモンだけが持つ(特性の名前とワザの名前)。無ければ空。
	Ability string
	Attacks []string
}

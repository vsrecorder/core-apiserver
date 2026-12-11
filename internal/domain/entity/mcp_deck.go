package entity

/*
 * 外部の AI エージェントへ MCP で返す、デッキと成績の読み取り用の姿
 * (adr/personal-access-token-and-mcp.md の D4・D5)。
 *
 * Deck / DeckCode をそのまま返さず専用の型にしている理由は McpRecord と同じ
 * (返す項目をここで明示する。ID ではなく名前で返す)。
 */

// McpDeck はデッキ1件。
type McpDeck struct {
	ID string
	// CreatedOn は作成日(YYYY-MM-DD、日本時間)。
	CreatedOn string
	// Archived が true のデッキは、本人がアーカイブしている(使い終えたものとして一覧から外している)。
	Archived bool
	Name     string
	// LatestDeckCode は最新バージョンのデッキコード。バージョンが無い・コードが未登録なら空文字。
	LatestDeckCode string
	// Tags は付いているタグの名前。
	Tags []string
	// PokemonSpriteIds はデッキに設定したスプライトの ID(並び順)。
	PokemonSpriteIds []string
	// PokemonNames は PokemonSpriteIds を名前に直したもの。リポジトリは詰めず、usecase が詰める。
	PokemonNames []string
}

// McpDeckFilter はデッキの一覧の絞り込み。
type McpDeckFilter struct {
	// IncludeArchived が false なら、アーカイブ済みのデッキを含めない。
	IncludeArchived bool
	Limit           int
	// Cursor は続きの位置(直前のページの最後のデッキの ID)。先頭からなら空文字。
	Cursor string
}

// McpDeckVersion はデッキの1バージョン(デッキコード)。
type McpDeckVersion struct {
	// ID はデッキコードの ID。成績(Usage)との突き合わせにだけ使い、外へは出さない。
	ID string
	// CreatedOn は作成日(YYYY-MM-DD、日本時間)。
	CreatedOn string
	// DeckCode は公式サイトのデッキコード。未登録なら空文字。
	DeckCode string
	Memo     string
	// Tags は付いているタグの名前。
	Tags []string
	// PokemonSpriteIds はこのバージョンに設定したスプライトの ID(並び順)。未設定なら空。
	PokemonSpriteIds []string
	// PokemonNames と Usage はリポジトリは詰めず、usecase が詰める。
	PokemonNames []string
	// Usage はこのバージョンで戦った対戦の成績。対戦が無ければ nil。
	Usage *DeckCodeUsage
}

// McpDeckDetail はデッキ1件と、その全バージョン。
type McpDeckDetail struct {
	Deck *McpDeck
	// Versions は新しい順。
	Versions []*McpDeckVersion
	// UnassignedMatchCount はバージョンを指定せずに記録した対戦の数(どのバージョンの成績にも入らない)。
	UnassignedMatchCount int
}

// McpStatFilter は成績の集計の条件。期間の項目がすべて空なら全期間を集計する。
type McpStatFilter struct {
	// Week は週(月曜始まり)の中の任意の日(YYYY-MM-DD)。
	Week string
	// YearMonth は年月(YYYY-MM)。
	YearMonth string
	// Season はシーズンの識別子(例: 2026)。McpPeriodOption.ID の値。
	Season string
	// EnvironmentId は環境の ID。ほかの期間と同時に指定すると、両方に当てはまる範囲になる。
	EnvironmentId string
	// ExcludeDefaultMatches が true なら、不戦勝・不戦敗を対戦の集計から外す。
	ExcludeDefaultMatches bool
}

// McpDeckStats は使用デッキ別の成績。
type McpDeckStats struct {
	// TotalMatches は集計した対戦の数(デッキを設定していない記録の対戦は含まない)。
	TotalMatches int
	// Decks は対戦数の多い順。Name は本人のデッキの名前に付け直してある(削除済みは空文字)。
	Decks []*DeckUsage
	// PokemonSpriteNames は Decks に現れるスプライト ID → ポケモンの名前。
	PokemonSpriteNames map[string]string
}

// McpOpponentDeckStats は相手デッキ別の成績。
type McpOpponentDeckStats struct {
	// TotalMatches は集計した対戦の数(相手のデッキを入力していない対戦は含まない)。
	TotalMatches int
	// MatchesTruncated は、対戦が多すぎて新しいほうから OpponentDeckUsageStatMaxMatches 件だけで
	// 集計したことを表す。
	MatchesTruncated bool
	// TotalDecks は相手デッキの種類の数(Decks を件数で切る前)。
	TotalDecks int
	// Decks は対戦数の多い順。件数の上限で切ってある。
	Decks []*OpponentDeckUsage
	// PokemonSpriteNames は Decks に現れるスプライト ID → ポケモンの名前。
	PokemonSpriteNames map[string]string
}

// McpPeriodOption は成績の期間に指定できる環境またはシーズン。
type McpPeriodOption struct {
	// ID は成績の条件(McpStatFilter の EnvironmentId / Season)に渡す値。
	ID   string
	Name string
	// From / To は期間(YYYY-MM-DD、両端を含む)。
	From string
	To   string
	// Current が true なら、今日が属している。
	Current bool
}

// McpPeriods は成績の期間に指定できる環境とシーズンの一覧。どちらも新しい順。
type McpPeriods struct {
	Environments []*McpPeriodOption
	Seasons      []*McpPeriodOption
}

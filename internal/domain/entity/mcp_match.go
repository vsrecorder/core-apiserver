package entity

/*
 * 外部の AI エージェントへ MCP で返す、対戦の検索(list_matches)の読み取り用の姿
 * (adr/personal-access-token-and-mcp.md の D4)。
 *
 * 記録をまたいで対戦を探すためのもの。記録の一覧(McpRecord)は対戦の中身を持たないので、
 * これが無いと「ある相手との対戦を振り返る」のに、記録を1件ずつ開くことになる。
 */

// 対戦の検索で絞り込める、大会の中の段階。
const (
	McpMatchStageQualifying = "qualifying"
	McpMatchStageFinal      = "final"
)

// IsValidMcpMatchStage は value が対戦の絞り込みに使える段階かを返す。
func IsValidMcpMatchStage(value string) bool {
	switch value {
	case McpMatchStageQualifying, McpMatchStageFinal:
		return true
	}

	return false
}

// IsValidMcpMatchResult は value が対戦の絞り込みに使える結果(win・lose・draw)かを返す。
func IsValidMcpMatchResult(value string) bool {
	switch MatchResult(value) {
	case MatchResultWin, MatchResultLose, MatchResultDraw:
		return true
	}

	return false
}

// McpMatchMemoQueryMaxLength は、メモの検索に渡せる文字列の長さ(文字数)の上限。
// 探す語は短い単語で足りる。長い文字列を何度も照合させないための上限。
const McpMatchMemoQueryMaxLength = 100

// McpMatchCursor は対戦の検索の「続き」の位置。直前のページの最後の対戦を指す。
// 並び順(対戦した日の新しい順、同じ日は記録の ID の新しい順、記録の中では並び順)と対になっている。
type McpMatchCursor struct {
	// EventDate は最後の対戦が属する記録の、対戦した日(YYYY-MM-DD)。未設定の記録なら空文字。
	EventDate string
	RecordID  string
	// Order は記録の中での並び順(1始まり)。
	Order int
}

// McpMatchFilter は対戦の検索の絞り込み。ゼロ値の項目は絞り込まない。
type McpMatchFilter struct {
	// RecordId は記録。この記録の対戦だけに絞る。get_record が記録の全対戦を引くのに使い、
	// list_matches の引数には出さない。
	RecordId string
	// OpponentDeck は相手のデッキの表記に含まれる文字列(大文字小文字を区別しない部分一致)。
	OpponentDeck string
	// Result は利用者から見た結果(MatchResultWin などの値)。
	Result string
	// DeckId は使用デッキ。対戦ではなく記録の使用デッキで絞る(成績の集計と同じ)。
	DeckId string
	// From / To は対戦した日の範囲(YYYY-MM-DD、両端を含む)。
	// どちらかを指定すると、対戦した日が未設定の記録の対戦は含まれなくなる。
	From string
	To   string
	// EventType は McpEventTypeOfficial などの種類。
	EventType string
	// EventCategory は公式イベントの種別(McpOfficialEventCategories の値)。
	EventCategory string
	// Stage は McpMatchStageQualifying などの段階。
	Stage string
	// HasMemo が true なら、メモのある対戦だけ。
	HasMemo bool
	// MemoQuery はメモに含まれる文字列(大文字小文字を区別しない部分一致)。
	// 対戦のメモと、その対戦のゲームごとのメモのどちらかに含まれていれば当たる。
	MemoQuery string
	// Limit は返す件数の上限。0 なら上限なし(続きの位置も返らない)。
	Limit int
	// Cursor は続きの位置。先頭からなら nil。
	Cursor *McpMatchCursor
}

// McpMatchHit は検索に当たった対戦1件と、それが属する記録。
type McpMatchHit struct {
	// Record は対戦が属する記録。Tags・Summary は詰めない(対戦の検索では使わない)。
	Record *McpRecord
	// Order は記録の中での並び順(1始まり)。get_record もこの値を「何戦目か」として返す。
	Order int
	Match *Match
}

// McpMatchList は対戦の検索の結果。
type McpMatchList struct {
	Hits []*McpMatchHit
	// PokemonSpriteNames は Hits に現れるスプライト ID → ポケモンの名前。
	// マスタに無い ID は含まれない。
	PokemonSpriteNames map[string]string
}

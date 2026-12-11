package entity

import (
	"time"
)

/*
 * 外部の AI エージェントへ MCP で返す、記録の読み取り用の姿
 * (adr/personal-access-token-and-mcp.md の D4・D5)。
 *
 * Record をそのまま返さず専用の型にしているのは次の2点のため。
 *   - 返す項目をここで明示する。Record に項目が増えても、ここへ足さない限り外へ出ない。
 *     他人を指す識別子(FriendId)と外部サイトの URL(TCGMeisterURL)は持たせていない。
 *   - ID ではなく名前で返す。AI が名前に直すために何本も呼ばずに済むようにする。
 */

// 記録が紐づくイベントの種類。既存の一覧 API の event_type と同じ値。
const (
	McpEventTypeOfficial   = "official"
	McpEventTypeTonamel    = "tonamel"
	McpEventTypeUnofficial = "unofficial"
)

// IsValidMcpEventType は value が記録の絞り込みに使えるイベントの種類かを返す。
func IsValidMcpEventType(value string) bool {
	switch value {
	case McpEventTypeOfficial, McpEventTypeTonamel, McpEventTypeUnofficial:
		return true
	}

	return false
}

// McpRecordEvent は記録が紐づくイベント。
type McpRecordEvent struct {
	// Type は McpEventTypeOfficial などの種類。
	Type string
	// Title はイベント名。参照先が見つからない(取り込まれていない・削除された)ときは空文字。
	Title string
	// 以下は公式イベントだけが持つ。ほかの種類では空文字。
	Category string // 種別(ジムバトル・シティリーグなど)
	League   string // リーグ(オープン・ジュニアなど)
	Place    string // 店舗名。無ければ会場名
}

// McpRecord は記録1件。
type McpRecord struct {
	ID        string
	CreatedAt time.Time
	// EventDate は対戦した日(YYYY-MM-DD)。未設定は空文字。
	// 時刻を持たない暦日なので、タイムゾーンで日付がずれないよう文字列で持つ。
	EventDate string
	// Event は紐づくイベント。どのイベントにも紐づかない記録では nil。
	Event *McpRecordEvent
	// 使用デッキ。未設定・削除済みは空文字。
	DeckId     string
	DeckName   string
	DeckCodeId string
	DeckCode   string
	// Regulation はレギュレーションの名前(スタンダードなど)。
	Regulation string
	// IgnoreStatsFlg が true の記録は、本人が成績の集計から外している。
	IgnoreStatsFlg bool
	Memo           string
	// Tags は付いているタグの名前。
	Tags []string
	// Summary は対戦の勝敗の集計。リポジトリは詰めず、usecase が詰める。
	Summary *MatchSummary
}

// McpRecordCursor は記録の一覧の「続き」の位置。直前のページの最後の記録を指す。
// 並び順(対戦した日の新しい順、同じ日は ID の新しい順)と対になっている。
type McpRecordCursor struct {
	// EventDate は最後の記録の対戦した日(YYYY-MM-DD)。未設定の記録なら空文字。
	EventDate string
	ID        string
}

// McpRecordFilter は記録の一覧の絞り込み。ゼロ値の項目は絞り込まない。
type McpRecordFilter struct {
	// From / To は対戦した日の範囲(YYYY-MM-DD、両端を含む)。
	// どちらかを指定すると、対戦した日が未設定の記録は含まれなくなる。
	From string
	To   string
	// DeckId は使用デッキ。
	DeckId string
	// EventType は McpEventTypeOfficial などの種類。
	EventType string
	Limit     int
	// Cursor は続きの位置。先頭からなら nil。
	Cursor *McpRecordCursor
}

// McpRecordDetail は記録1件と、その全対戦。
type McpRecordDetail struct {
	Record  *McpRecord
	Matches []*Match
	// MatchesTruncated が true なら、対戦が McpRecordMatchesMaxCount 件を超えていて、
	// Matches は1戦目からその件数までになっている。
	MatchesTruncated bool
	// PokemonSpriteNames は Matches に現れるスプライト ID → ポケモンの名前。
	// マスタに無い ID は含まれない。
	PokemonSpriteNames map[string]string
}

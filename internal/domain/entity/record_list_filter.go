package entity

import (
	"slices"
	"strings"
	"unicode/utf8"
)

/*
 * 記録の一覧(GET /records)の絞り込み。ゼロ値の項目は絞り込まない。
 *
 * 一覧は本人の記録だけを返す。どの条件を指定しても、利用者(uid)での絞り込みは外れない
 * (リポジトリの FindByUserIdWithFilter が必ず付ける)。
 */
type RecordListFilter struct {
	// EventType は記録が紐づくイベントの種類("official" / "tonamel" / "unofficial")。
	EventType string
	// DeckId は使用デッキ。
	DeckId string
	// From / To は対戦した日の範囲(YYYY-MM-DD、両端を含む)。
	// どちらかを指定すると、対戦した日が未設定の記録は含まれなくなる。
	From string
	To   string
	// Keywords はキーワード。すべての語を含む記録に当たる(AND)。
	// 探す先はイベント名・店舗名・会場・記録のメモ・その記録の対戦のメモ・ゲームのメモ・相手デッキ。
	// 大文字小文字と、ひらがな・カタカナの違いは区別しない。
	Keywords []string
	// TagId は記録に付いているタグ。
	TagId string
	// OfficialEventTypeId は公式イベントの種別(official_events.type_id)。
	// 指定すると公式イベントの記録だけになる。
	OfficialEventTypeId uint
}

// RecordListKeywordMaxLength は、キーワード(q)全体の長さ(文字数)の上限。
const RecordListKeywordMaxLength = 100

// RecordListKeywordMaxWords は、キーワードを空白で区切ったときの語数の上限。
// 1語ごとに、イベント・対戦・ゲームをたどる条件が1組ずつ増えるため、際限なく増やさない。
const RecordListKeywordMaxWords = 5

// ParseRecordListKeywords は、キーワードの入力を空白(全角の空白を含む)で語に分ける。
// 空の語と重複は除く。語数か長さが上限を超えていれば ok=false を返す。
func ParseRecordListKeywords(q string) (keywords []string, ok bool) {
	if utf8.RuneCountInString(q) > RecordListKeywordMaxLength {
		return nil, false
	}

	for _, word := range strings.Fields(q) {
		if !slices.Contains(keywords, word) {
			keywords = append(keywords, word)
		}
	}

	if len(keywords) > RecordListKeywordMaxWords {
		return nil, false
	}

	return keywords, true
}

// IsValidOfficialEventTypeId は id が絞り込みに使える公式イベントの種別かを返す。
// 種別の表は MCP の絞り込みと共通(mcpOfficialEventTypeIds)。
func IsValidOfficialEventTypeId(id uint) bool {
	for _, value := range mcpOfficialEventTypeIds {
		if value == id {
			return true
		}
	}

	return false
}

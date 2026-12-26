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
// 使用デッキの状態(RecordListFilter.DeckStatus)
const (
	RecordListDeckStatusInUse    = "inuse"
	RecordListDeckStatusArchived = "archived"
)

// 戦績の集計に含めるかどうか(RecordListFilter.StatsStatus)
const (
	RecordListStatsStatusIncluded = "included"
	RecordListStatsStatusExcluded = "excluded"
)

// RecordListTagMaxCount は一覧の絞り込みで指定できるタグの数の上限。
const RecordListTagMaxCount = 10

type RecordListFilter struct {
	// EventType は記録が紐づくイベントの種類("official" / "tonamel" / "unofficial")。
	EventType string
	// DeckId は使用デッキ。
	DeckId string
	// DeckStatus は使用デッキの状態("inuse" / "archived")。
	// inuse は利用中のデッキ(本人の、アーカイブも削除もされていないデッキ。GET /decks/all と同じ)を使った記録、
	// archived はデッキを使った記録のうち、そのデッキが利用中でないもの(アーカイブ済み・削除済み)。
	// デッキを使っていない記録はどちらにも当たらない。
	DeckStatus string
	// StatsStatus は戦績の集計に含めるかどうか("included" / "excluded")。
	// excluded は記録ごと集計から外した記録(records.ignore_stats_flg。記録カードの「集計対象外」と同じ)、
	// included はそれ以外の記録。対戦単位で外した対戦(matches.ignore_stats_flg)は見ない
	// (一部の対戦だけ外した記録は、記録としては集計に入るので included 側に入る)。
	StatsStatus string
	// From / To は対戦した日の範囲(YYYY-MM-DD、両端を含む)。
	// どちらかを指定すると、対戦した日が未設定の記録は含まれなくなる。
	From string
	To   string
	// Season はシーズン(championship_series.id から "series_" を除いた識別子。例 "2026")。
	// StandardRegulationId はスタンダードレギュレーション(standard_regulations.id。例 "HIJ")。
	// どちらも usecase がその期間に解決し、From / To を狭める(ほかの期間と同時に指定すると交差になる)。
	// リポジトリはこの2つを見ない。
	Season               string
	StandardRegulationId string
	// Keywords はキーワード。すべての語を含む記録に当たる(AND)。
	// 探す先はイベント名・店舗名・会場・記録のメモ・その記録の対戦のメモ・ゲームのメモ・相手デッキ
	// (表記と、アイコンのポケモン名)。
	// 英字の大文字小文字、ひらがな・カタカナ、全角・半角(半角カタカナを含む)の違いは区別しない。
	Keywords []string
	// TagIds は記録に付いているタグ(最大 RecordListTagMaxCount 個)。
	// 大会順位のプリセット(TagPresetCategoryPlacement)どうしは「いずれか」、それ以外のタグは
	// 「すべて」が付いた記録に当たる。順位は1つの記録に1つしか付けないので、「すべて」にすると
	// 2つ選んだだけで必ず0件になる(「優勝か準優勝」を探せない)ため。
	TagIds []string
	// RegulationId は記録のレギュレーション(records.regulation_id。スタンダード・エクストラ・殿堂・その他)。
	RegulationId uint
	// OfficialEventTypeId は公式イベントの種別(official_events.type_id)。
	// 指定すると公式イベントの記録だけになる。
	OfficialEventTypeId uint
	// EnvironmentId は対戦環境(environments.id)。環境別の成績と同じ範囲の記録になる
	// (いまの環境は終了日で区切らない・開催日と環境がずれる公式イベントの例外を効かせる)。
	// From / To と同時に指定すると両方を満たす記録になる。
	EnvironmentId string
	// EnvironmentPeriod は EnvironmentId を解決した範囲。usecase が詰める
	// (リポジトリは環境の表を引かない)。EnvironmentId があるのにこれが nil なら、リポジトリはエラーを返す。
	EnvironmentPeriod *RecordListEnvironmentPeriod
}

// RecordListEnvironmentPeriod は、対戦環境で絞るときの記録の範囲(repository.StatPeriod と同じ考え方)。
//
//	(From <= event_date < To かつ Exclude の公式イベントでない) または Include の公式イベント
type RecordListEnvironmentPeriod struct {
	// From は範囲の始まり(YYYY-MM-DD、含む)。
	From string
	// To は範囲の終わり(YYYY-MM-DD、含まない)。空なら終わりで区切らない(いまの環境)。
	To string
	// IncludeOfficialEventIds は開催日が範囲の外でも、この環境の記録とする公式イベント。
	IncludeOfficialEventIds []uint
	// ExcludeOfficialEventIds は開催日が範囲の中でも、別の環境の記録とする公式イベント。
	ExcludeOfficialEventIds []uint
}

// RecordListKeywordMaxLength は、キーワード(keyword)全体の長さ(文字数)の上限。
const RecordListKeywordMaxLength = 100

// RecordListKeywordMaxWords は、キーワードを空白で区切ったときの語数の上限。
// 1語ごとに、イベント・対戦・ゲームをたどる条件が1組ずつ増えるため、際限なく増やさない。
const RecordListKeywordMaxWords = 5

// ParseRecordListKeywords は、キーワードの入力を空白(全角の空白を含む)で語に分ける。
// 空の語と重複は除く。語数か長さが上限を超えていれば ok=false を返す。
// 不正な UTF-8 と NUL を含む入力も ok=false にする(NUL は PostgreSQL が受け付けず、500 になるため)。
func ParseRecordListKeywords(q string) (keywords []string, ok bool) {
	if !IsSafeQueryText(q) || utf8.RuneCountInString(q) > RecordListKeywordMaxLength {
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

// IsSafeQueryText は s が DB へそのまま渡せる文字列か(正しい UTF-8 で、NUL を含まない)を返す。
func IsSafeQueryText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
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

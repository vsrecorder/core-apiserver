package entity

import (
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
)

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
	// EventType は McpEventTypeOfficial などの種類。空なら絞り込まない。
	EventType string
	// EventCategory は公式イベントの種別(McpOfficialEventCategories の値)。空なら絞り込まない。
	EventCategory string
}

// 成績の推移(get_stats_trend)の区切り。
const (
	McpStatsTrendUnitMonth = "month"
	McpStatsTrendUnitWeek  = "week"
)

// IsValidMcpStatsTrendUnit は value が成績の推移の区切りに使えるかを返す。
func IsValidMcpStatsTrendUnit(value string) bool {
	switch value {
	case McpStatsTrendUnitMonth, McpStatsTrendUnitWeek:
		return true
	}

	return false
}

const (
	// McpStatsTrendDefaultBuckets は、成績の推移で期間を指定しなかったときの区切りの数
	// (今の月・週を含めて、月なら 12 か月、週なら 12 週)。
	McpStatsTrendDefaultBuckets = 12
	// McpStatsTrendMaxBuckets は、成績の推移で1回に返す区切りの数の上限(月なら 10 年、週なら 2 年強)。
	// 区切りは対戦が無くても1行ずつ返すので、期間が長いほど応答が大きくなる。
	McpStatsTrendMaxBuckets = 120
)

// McpStatsTrendBucketStart は、day を含む区切りの初日(月なら1日、週なら月曜)を、day と同じ
// タイムゾーンの 0 時で返す。週が月曜始まりなのは、画面の週の集計(usecase.weekRange)と同じ。
func McpStatsTrendBucketStart(unit string, day time.Time) time.Time {
	if unit == McpStatsTrendUnitWeek {
		// time.Weekday は日曜=0 … 土曜=6 なので、月曜からの経過日数に直す。
		offset := (int(day.Weekday()) + 6) % 7

		return time.Date(day.Year(), day.Month(), day.Day()-offset, 0, 0, 0, 0, day.Location())
	}

	return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, day.Location())
}

// McpStatsTrendNextBucket は、区切りの初日 start の、次の区切りの初日を返す。
func McpStatsTrendNextBucket(unit string, start time.Time) time.Time {
	if unit == McpStatsTrendUnitWeek {
		return start.AddDate(0, 0, 7)
	}

	return start.AddDate(0, 1, 0)
}

// McpStatsTrendFilter は成績の推移の条件。
type McpStatsTrendFilter struct {
	// Unit は区切り(McpStatsTrendUnitMonth / McpStatsTrendUnitWeek)。
	Unit string
	// From は最初の区切りの初日、To は最後の区切りの翌日(どちらも日本時間の 0 時。From <= 対戦した日 < To)。
	// 呼び出し側が、区切りの境目(月の初日・月曜)に揃えて渡す。
	From time.Time
	To   time.Time
	// DeckId は使用デッキ。空ならすべてのデッキ。
	DeckId string
	// ExcludeDefaultMatches が true なら、不戦勝・不戦敗を対戦の集計から外す。
	ExcludeDefaultMatches bool
	// EventType / EventCategory はイベントでの絞り込み(McpStatFilter と同じ)。
	EventType     string
	EventCategory string
}

// StatTrendBucket は、成績の推移の1区切り(1か月または1週間)の対戦の成績。
type StatTrendBucket struct {
	// Start は区切りの初日(月なら1日、週なら月曜)。日本時間の 0 時。
	Start        time.Time
	TotalMatches int
	Wins         int
	Losses       int
	// WinRate は勝ち ÷ (勝ち + 負け)。引き分けは分母に入れない。
	WinRate float64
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

// McpDeckCodeVersion は、利用者のデッキに登録されたデッキコード1つと、それを持つデッキ。
type McpDeckCodeVersion struct {
	DeckId   string
	DeckName string
	// CreatedOn はそのバージョンを作った日(YYYY-MM-DD、日本時間)。
	CreatedOn string
	// Latest が true なら、そのデッキの最新のバージョン。
	Latest bool
}

// McpRejectedDeckCodeKind は、get_deck_cards が「本人のデッキに登録されていない」と断ったコードの種類。
// 運営者が出どころを追うためにログへ残すだけで、AI エージェントへの応答には出さない
// (他人が登録したコードかどうかを、応答で明かさない)。
type McpRejectedDeckCodeKind string

const (
	// McpRejectedDeckCodeDeletedVersion は、本人が削除したバージョンのコード(デッキは残っている)。
	McpRejectedDeckCodeDeletedVersion McpRejectedDeckCodeKind = "deleted_version"
	// McpRejectedDeckCodeDeletedDeck は、本人が削除したデッキに登録していたコード。
	McpRejectedDeckCodeDeletedDeck McpRejectedDeckCodeKind = "deleted_deck"
	// McpRejectedDeckCodeStrayVersion は、本人が登録したバージョンだが、他人のデッキに付いているもの
	// (以前の不具合の名残。本人のデッキではないので受け付けない)。
	McpRejectedDeckCodeStrayVersion McpRejectedDeckCodeKind = "stray_version"
	// McpRejectedDeckCodeOtherUser は、他人だけが登録したコード。
	McpRejectedDeckCodeOtherUser McpRejectedDeckCodeKind = "other_user"
	// McpRejectedDeckCodeUnregistered は、だれも登録していないコード。
	McpRejectedDeckCodeUnregistered McpRejectedDeckCodeKind = "unregistered"
	// McpRejectedDeckCodeLookupFailed は、種類を調べる問い合わせが失敗したとき。
	McpRejectedDeckCodeLookupFailed McpRejectedDeckCodeKind = "lookup_failed"
)

// McpUnownedDeckCodeError は、本人のデッキに登録されていないコードを断ったときのエラー。
// errors.Is(err, apperror.ErrRecordNotFound) は true のまま(断る理由の扱いは変えない)で、
// 断ったコードの種類 Kind を運ぶ。
type McpUnownedDeckCodeError struct {
	Kind McpRejectedDeckCodeKind
}

func (e *McpUnownedDeckCodeError) Error() string {
	return apperror.ErrRecordNotFound.Error() + " (" + string(e.Kind) + ")"
}

func (e *McpUnownedDeckCodeError) Unwrap() error {
	return apperror.ErrRecordNotFound
}

// McpDeckCards はデッキコード1つのカードリストと、そのコードを登録したデッキ。
type McpDeckCards struct {
	DeckCode string
	Version  *McpDeckCodeVersion
	List     *DeckCardList
}

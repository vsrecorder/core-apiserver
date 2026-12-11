package entity

// 対戦1件の勝敗(OpponentDeckMatchResult.Result)
const (
	OpponentDeckMatchResultWin  = "win"
	OpponentDeckMatchResultLoss = "loss"
	OpponentDeckMatchResultDraw = "draw"
)

// OpponentDeckMatchResult はその相手デッキとの対戦1件の勝敗を表す。
//
// Seq は集計対象の対戦を古い順(開催日→記録の作成日時→記録内の並び)に並べたときの通し番号(0始まり)。
// 同じ集計結果の中なら行をまたいで比べられるので、表記ゆれやスプライトの並びで割れた行を
// 利用側でまとめても、対戦の順番(連勝の数え上げなど)を復元できる。
type OpponentDeckMatchResult struct {
	Seq    int
	Result string
}

// OpponentDeckUsage は単一の対戦相手デッキの対戦状況を表す
type OpponentDeckUsage struct {
	DeckInfo       string
	Count          int
	UsageRate      float64
	Wins           int
	Losses         int
	WinRate        float64
	PokemonSprites []*PokemonSprite
	// その相手デッキとの対戦の勝敗を古い順に並べたもの
	MatchResults []*OpponentDeckMatchResult
	// Turns は、その相手デッキとの対戦のゲームを先攻・後攻で分けた成績。
	// 頼まれたとき(FindOpponentDeckUsageStatWithTurns)だけ集計し、それ以外は nil。
	Turns *OpponentDeckTurns
}

// OpponentDeckTurns は、ゲームを先攻・後攻で分けた数。数え方は使用デッキ別の集計(DeckUsage)と同じで、
// BO3 の対戦は1対戦で複数のゲームを数え、先攻でないゲームは後攻に数える。
type OpponentDeckTurns struct {
	GoFirstCount  int
	GoFirstWins   int
	GoSecondCount int
	GoSecondWins  int
}

func NewOpponentDeckUsage(
	deckInfo string,
	count int,
	usageRate float64,
	wins int,
	losses int,
	winRate float64,
	pokemonSprites []*PokemonSprite,
) *OpponentDeckUsage {
	return &OpponentDeckUsage{
		DeckInfo:       deckInfo,
		Count:          count,
		UsageRate:      usageRate,
		Wins:           wins,
		Losses:         losses,
		WinRate:        winRate,
		PokemonSprites: pokemonSprites,
	}
}

// OpponentDeckUsageStatMaxMatches は、相手デッキ別の集計が一度に読む対戦の上限。
//
// 対戦の数は作る側で縛っていないので、読む側で止める(止めないと、対戦を大量に作り込んだ
// 利用者の集計1回が、対戦の数だけメモリを使う)。本番で最も多い利用者は 461 対戦
// (2026-12-11)なので、実際の利用者の結果は変わらない。
const OpponentDeckUsageStatMaxMatches = 10000

// OpponentDeckUsageStat はユーザーの対戦相手デッキ分布の集計結果を表す
type OpponentDeckUsageStat struct {
	UserId       string
	TotalMatches int
	Decks        []*OpponentDeckUsage
	// Truncated は、条件に合う対戦が OpponentDeckUsageStatMaxMatches を超えていて、
	// 新しいほうから上限の数だけで集計したことを表す(TotalMatches も上限の数になる)。
	Truncated bool
}

func NewOpponentDeckUsageStat(
	userId string,
	totalMatches int,
	decks []*OpponentDeckUsage,
) *OpponentDeckUsageStat {
	return &OpponentDeckUsageStat{
		UserId:       userId,
		TotalMatches: totalMatches,
		Decks:        decks,
	}
}

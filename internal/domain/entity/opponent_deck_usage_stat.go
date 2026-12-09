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

// OpponentDeckUsageStat はユーザーの対戦相手デッキ分布の集計結果を表す
type OpponentDeckUsageStat struct {
	UserId       string
	TotalMatches int
	Decks        []*OpponentDeckUsage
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

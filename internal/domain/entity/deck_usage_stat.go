package entity

// DeckUsage は単一デッキの使用状況を表す
type DeckUsage struct {
	DeckId    string
	Name      string
	Count     int
	UsageRate float64
	Wins      int
	Losses    int
	WinRate   float64
	// GameCount は先攻/後攻が記録されたゲーム数（BO3の場合は1対戦で複数ゲーム）
	GameCount       int
	GoFirstCount    int
	GoSecondCount   int
	GoFirstRate     float64
	GoFirstWins     int
	GoFirstWinRate  float64
	GoSecondWins    int
	GoSecondWinRate float64
	// IgnoredCount は集計対象外(ignore_stats_flg=true)の記録件数。
	// 勝率などの集計には含めず、デッキ一覧に「集計対象外の記録がある」旨を
	// 表示するためだけに用いる。コンストラクタ外でフィールドに直接設定する。
	IgnoredCount int
	// DefaultMatchCount は不戦勝/不戦敗として集計から外した対戦数。
	// excludeDefaultMatches を指定したときだけ数える(指定が無ければ Count に含まれる)。
	// 不戦しか記録が無いデッキは Count が 0 になり、そのままでは「対戦記録が無いデッキ」と
	// 見分けがつかないため、外した件数を返して画面側で理由を示せるようにする。
	// IgnoredCount と同じくコンストラクタ外でフィールドに直接設定する。
	DefaultMatchCount int
	// IgnoredMatchCount は対戦単位で集計対象外(matches.ignore_stats_flg=true)にした対戦数。
	// 記録ごと外したぶん(IgnoredCount が記録の件数で数える)は含まない。
	// 外した対戦しか無いデッキは Count が 0 になるため、DefaultMatchCount と同じ理由で件数を返す。
	// コンストラクタ外でフィールドに直接設定する。
	IgnoredMatchCount int
	// PokemonSprites はこの行の成績に対応するスプライト。期間中の対戦で使ったバージョンのもの
	// (1デッキ1行の集計ではいちばん多く使った組み合わせ、行を分ける集計ではその行の組み合わせ)。
	PokemonSprites []*PokemonSprite
	// DeckPokemonSprites はデッキ自体のいまのスプライト(＝最新バージョンのスプライト)。
	// 期間によって変わらない。「どのデッキか」を示す用途(デッキの選択肢のアイコンなど)に使う。
	// コンストラクタ外でフィールドに直接設定する。
	DeckPokemonSprites []*PokemonSprite
}

func NewDeckUsage(
	deckId string,
	name string,
	count int,
	usageRate float64,
	wins int,
	losses int,
	winRate float64,
	gameCount int,
	goFirstCount int,
	goSecondCount int,
	goFirstRate float64,
	goFirstWins int,
	goFirstWinRate float64,
	goSecondWins int,
	goSecondWinRate float64,
	pokemonSprites []*PokemonSprite,
) *DeckUsage {
	return &DeckUsage{
		DeckId:          deckId,
		Name:            name,
		Count:           count,
		UsageRate:       usageRate,
		Wins:            wins,
		Losses:          losses,
		WinRate:         winRate,
		GameCount:       gameCount,
		GoFirstCount:    goFirstCount,
		GoSecondCount:   goSecondCount,
		GoFirstRate:     goFirstRate,
		GoFirstWins:     goFirstWins,
		GoFirstWinRate:  goFirstWinRate,
		GoSecondWins:    goSecondWins,
		GoSecondWinRate: goSecondWinRate,
		PokemonSprites:  pokemonSprites,
	}
}

// DeckUsageStat はユーザーのデッキ使用率分析の結果を表す
type DeckUsageStat struct {
	UserId       string
	TotalRecords int
	Decks        []*DeckUsage
}

func NewDeckUsageStat(
	userId string,
	totalRecords int,
	decks []*DeckUsage,
) *DeckUsageStat {
	return &DeckUsageStat{
		UserId:       userId,
		TotalRecords: totalRecords,
		Decks:        decks,
	}
}

// DeckCodeUsage はデッキの1バージョン(デッキコード)で戦った対戦の成績を表す。
// デッキ詳細の「あゆみ」で、どのバージョンが一番勝てていたかを示すために使う。
type DeckCodeUsage struct {
	DeckCodeId string
	Count      int
	Wins       int
	Losses     int
	Draws      int
	// WinRate は勝ち/(勝ち+負け)。引き分けは分母に含めない(DeckUsage と同じ定義)。
	WinRate float64
}

func NewDeckCodeUsage(
	deckCodeId string,
	count int,
	wins int,
	draws int,
) *DeckCodeUsage {
	// 引き分けは負けに数えない。勝率も分母から除外する(DeckUsage と同じ)。
	losses := count - wins - draws
	var winRate float64
	if decided := wins + losses; decided > 0 {
		winRate = float64(wins) / float64(decided)
	}

	return &DeckCodeUsage{
		DeckCodeId: deckCodeId,
		Count:      count,
		Wins:       wins,
		Losses:     losses,
		Draws:      draws,
		WinRate:    winRate,
	}
}

// DeckCodeUsageStat は1つのデッキの対戦成績をバージョン(デッキコード)ごとに分けたもの。
type DeckCodeUsageStat struct {
	UserId    string
	DeckId    string
	DeckCodes []*DeckCodeUsage
	// UnassignedCount はバージョンを指定せずに記録した対戦の数。
	// どのバージョンの成績にも入らないため、画面で「内訳に含まれない対戦がある」ことを示すのに使う。
	UnassignedCount int
}

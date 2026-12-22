package entity

import (
	"regexp"
	"strings"
	"time"
)

// MatchNextTryLabel は、対戦メモで「次の対戦に持っていくこと」を書く行の頭(コロンを除く)。
// webapp の対戦メモのボタン(utils/matchMemoTemplate.ts の NEXT_LINE_PREFIX)が入れる語と揃える。
const MatchNextTryLabel = "次に試すこと"

// 全角・半角のどちらのコロンでも、行の頭の空白があっても拾う
var matchNextTryLine = regexp.MustCompile(`^\s*` + MatchNextTryLabel + `[：:]\s*(.*?)\s*$`)

// MatchNextTry は、対戦メモの「次に試すこと：」の行と、それを書いた対戦の情報。
// 記録を始めるとき・大会の合間に、前に書いた課題を見せるために使う。
type MatchNextTry struct {
	MatchId           string
	RecordId          string
	DeckId            string
	EventDate         time.Time
	OpponentsDeckInfo string
	VictoryFlg        bool
	DrawFlg           bool
	// PokemonSprites は相手のデッキのスプライト(1体目・2体目、Position 付き)。付けていなければ空
	PokemonSprites []*PokemonSprite
	// Text は行の頭(「次に試すこと：」)を除いた中身
	Text string
}

// ExtractMatchNextTry は、メモの「次に試すこと：」の行の中身を返す。
// 行が無い・中身が空なら "" を返す。行が複数あれば、中身のある最初の行を使う。
func ExtractMatchNextTry(memo string) string {
	for _, line := range strings.Split(memo, "\n") {
		m := matchNextTryLine.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil {
			continue
		}
		if text := strings.TrimSpace(m[1]); text != "" {
			return text
		}
	}

	return ""
}

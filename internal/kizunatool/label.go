package kizunatool

import (
	"strings"

	"golang.org/x/text/width"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// Tier はきずなLv.の段階。
type Tier struct {
	Min  int
	Name string
}

// Tiers は段階の一覧（低い順）。webapp の utils/kizuna.ts の KIZUNA_TIERS と同じ区切り・名前にすること。
var Tiers = []Tier{
	{0, "出会ったばかり"},
	{50, "打ち解けてきた"},
	{100, "心を許している"},
	{150, "深く信頼している"},
	{200, "かけがえのない"},
	{255, "最高の相棒"},
}

// TierIndex は level が属する段階の添字（Tiers の添字）。
func TierIndex(level int) int {
	idx := 0
	for i, t := range Tiers {
		if level >= t.Min {
			idx = i
		}
	}
	return idx
}

// TierName は level が属する段階の名前。
func TierName(level int) string {
	return Tiers[TierIndex(level)].Name
}

// FindTier は名前から段階の添字を引く。無ければ -1。
func FindTier(name string) int {
	for i, t := range Tiers {
		if t.Name == name {
			return i
		}
	}
	return -1
}

// 指標の表示名。webapp の表示名と揃える。Short は表の列見出し用。
var metricLabels = map[entity.KizunaMetricKey]struct{ Name, Short string }{
	entity.KizunaMetricLoyalty:   {"逆境ロイヤルティ", "逆境"},
	entity.KizunaMetricDevotion:  {"一途度", "一途"},
	entity.KizunaMetricCare:      {"手入れ度", "手入"},
	entity.KizunaMetricDays:      {"同行日数", "同行"},
	entity.KizunaMetricTrust:     {"託し度", "託し"},
	entity.KizunaMetricNarrative: {"語り度", "語り"},
}

func MetricName(key entity.KizunaMetricKey) string {
	if l, ok := metricLabels[key]; ok {
		return l.Name
	}
	return string(key)
}

func MetricShortName(key entity.KizunaMetricKey) string {
	if l, ok := metricLabels[key]; ok {
		return l.Short
	}
	return string(key)
}

// 舞台の分類の表示名
var stageLabels = map[entity.KizunaStageKind]string{
	entity.KizunaStageFreeform:           "フリー",
	entity.KizunaStageOfficialLarge:      "大型大会",
	entity.KizunaStageCityLeague:         "シティ",
	entity.KizunaStageTrainersLeague:     "トレリ",
	entity.KizunaStageGymBattle:          "ジム",
	entity.KizunaStageOfficialSelfHosted: "公認自主",
	entity.KizunaStageClassroom:          "教室",
	entity.KizunaStageOfficialUnknown:    "公式(不明)",
	entity.KizunaStageTonamel:            "Tonamel",
	entity.KizunaStageUnofficial:         "自主大会",
}

func StageName(kind entity.KizunaStageKind) string {
	if name, ok := stageLabels[kind]; ok {
		return name
	}
	return kind.String()
}

// DisplayWidth は端末での表示幅。全角文字を2、それ以外を1と数える。
// fmt の %-10s は文字数で揃えるため、日本語を含む列がずれる。
func DisplayWidth(s string) int {
	w := 0
	for _, r := range s {
		switch width.LookupRune(r).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth:
			w += 2
		default:
			w++
		}
	}
	return w
}

// PadRight は表示幅が n になるよう右に空白を足す（左寄せ）。
func PadRight(s string, n int) string {
	if pad := n - DisplayWidth(s); pad > 0 {
		return s + strings.Repeat(" ", pad)
	}
	return s
}

// PadLeft は表示幅が n になるよう左に空白を足す（右寄せ）。
func PadLeft(s string, n int) string {
	if pad := n - DisplayWidth(s); pad > 0 {
		return strings.Repeat(" ", pad) + s
	}
	return s
}

// Bar は 0〜1 の値を長さ n の棒にする。
func Bar(ratio float64, n int) string {
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(ratio*float64(n) + 0.5)
	return strings.Repeat("█", filled) + strings.Repeat("·", n-filled)
}

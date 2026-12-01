package entity

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
)

/*
 * きずなLv.（0〜255）。デッキとどう歩んできたかを数値化したもの。
 *
 * 設計の要は「勝率を加点しない」こと。強いデッキを持っている人ほど愛情が深い、
 * という設計は破綻しているため。最大の重みを置いた逆境ロイヤルティに至っては、
 * 勝率が低いほど値が上がる。
 *
 * 上限が255なのはポケモン本編の「なつき度」へのオマージュ。
 *
 * 算出アルゴリズムは暫定である。指標の追加・削除、重みの調整、正規化カーブの
 * 見直しが入りうる（vsrecorder/KIZUNA_PLAN.md §4）。同じ対戦記録でも数値が
 * 変わることがあるため、UI には必ずその旨を明記すること。
 */

// KizunaStageKind は「どの格の舞台に連れて行ったか」の分類。
// 分類そのものはデータの事実なので SQL 側で判定し、点数付け（格の重み）は
// 方針なのでこちら側に置く。SQL に点数を書くと、調整のたびにクエリを触ることになる。
type KizunaStageKind int

const (
	// KizunaStageFreeform はイベントに紐づかない対戦（フリー対戦・対戦相手のみ指定）
	KizunaStageFreeform KizunaStageKind = 0
	// 以下は official_events.type_id に対応する。
	// 対応は webapp の RecordCreate.tsx のアイコン出し分けと同じ。
	KizunaStageOfficialLarge      KizunaStageKind = 1 // チャンピオンズリーグ / JCS などの大型大会
	KizunaStageCityLeague         KizunaStageKind = 2
	KizunaStageTrainersLeague     KizunaStageKind = 3
	KizunaStageGymBattle          KizunaStageKind = 4
	KizunaStageOfficialSelfHosted KizunaStageKind = 6 // 公認自主イベント
	KizunaStageClassroom          KizunaStageKind = 7 // ポケモンカード教室などの体験系
	// KizunaStageOfficialUnknown は official_event_id はあるが type_id を引けなかったもの
	KizunaStageOfficialUnknown KizunaStageKind = 90
	KizunaStageTonamel         KizunaStageKind = 91
	KizunaStageUnofficial      KizunaStageKind = 92
)

/*
 * 舞台の格。0.15〜1.0。
 *
 * 「公式イベントかどうか」の二値にしてはいけない。ジムバトルは毎週どこかの店で
 * やっている公式イベントであり、それを最上位に置くと「ジムバトルにしか出ない人」が
 * 満点になる。「ジムバトル100回より、シティリーグの3回のほうが託した」を
 * 成立させるために段を分ける。
 */
var kizunaStageScores = map[KizunaStageKind]float64{
	KizunaStageOfficialLarge:      1.0,
	KizunaStageCityLeague:         0.85,
	KizunaStageTrainersLeague:     0.55,
	KizunaStageOfficialSelfHosted: 0.4,
	KizunaStageGymBattle:          0.3,
	KizunaStageClassroom:          0.2,
	// 種別を引けなかった公式イベントは、最も数の多いジムバトル相当として控えめに見る
	KizunaStageOfficialUnknown: 0.3,
	KizunaStageTonamel:         0.4,
	KizunaStageUnofficial:      0.35,
	KizunaStageFreeform:        0.15,
}

// KizunaStageScore は既定の調整値での舞台の格の点数を返す。未知の分類は自由形式と同じ扱いにする。
func KizunaStageScore(kind KizunaStageKind) float64 {
	return kizunaStageScoreOf(kizunaStageScores, kind)
}

func kizunaStageScoreOf(scores map[KizunaStageKind]float64, kind KizunaStageKind) float64 {
	if score, ok := scores[kind]; ok {
		return score
	}
	return scores[KizunaStageFreeform]
}

/*
 * 舞台の分類の名前。調整値の JSON（KizunaParams.StageScores のキー）と、
 * 調整用ツール（cmd/export-kizuna など）の出力に使う。数値のままだと
 * 「2 がシティリーグ」を毎回引き直すことになるため、名前で読み書きできるようにする。
 */
var kizunaStageKindNames = map[KizunaStageKind]string{
	KizunaStageFreeform:           "freeform",
	KizunaStageOfficialLarge:      "official_large",
	KizunaStageCityLeague:         "city_league",
	KizunaStageTrainersLeague:     "trainers_league",
	KizunaStageGymBattle:          "gym_battle",
	KizunaStageOfficialSelfHosted: "official_self_hosted",
	KizunaStageClassroom:          "classroom",
	KizunaStageOfficialUnknown:    "official_unknown",
	KizunaStageTonamel:            "tonamel",
	KizunaStageUnofficial:         "unofficial",
}

// String は分類の名前を返す。名前の無い分類は数値をそのまま返す。
func (k KizunaStageKind) String() string {
	if name, ok := kizunaStageKindNames[k]; ok {
		return name
	}
	return strconv.Itoa(int(k))
}

// MarshalText は JSON のマップのキーを名前にするためのもの。
func (k KizunaStageKind) MarshalText() ([]byte, error) {
	return []byte(k.String()), nil
}

// UnmarshalText は名前と数値の両方を受け付ける。どちらでもなければエラーにする
// （調整値の JSON の打ち間違いを、黙って無視しないため）。
func (k *KizunaStageKind) UnmarshalText(text []byte) error {
	s := string(text)
	for kind, name := range kizunaStageKindNames {
		if name == s {
			*k = kind
			return nil
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return fmt.Errorf("unknown kizuna stage kind: %q", s)
	}
	*k = KizunaStageKind(n)
	return nil
}

const (
	// 託し度の積み上げは、この段（ジムバトル）を超えた分だけを数える。
	// 日常のジムバトルは「託した」とは言わない（回数そのものは同行日数と
	// 逆境ロイヤルティが見ている）。
	kizunaTrustBaselineStage = 0.3
	// 超えた分の合計がこれに達すると積み上げの項は満点（シティリーグ7回ぶん相当）
	kizunaTrustSeriousSaturation = 4.0
	// 託し度のうち最高到達点が占める割合（残りが積み上げ）
	kizunaTrustTopStageRatio = 0.6

	kizunaDaysSaturation        = 30.0  // 同行日数
	kizunaMemoLengthSaturation  = 120.0 // 語り度：メモの平均文字数
	kizunaRebuildSaturation     = 8.0   // 手入れ度：組み直し回数
	kizunaPersistenceSaturation = 40.0  // 逆境ロイヤルティ：継続した対戦数

	// 逆境の判定幅。基準勝率をこれだけ下回ると deficit が最大になる。
	kizunaDeficitRange = 0.2
	// 逆境ロイヤルティのうち、逆境（deficit）で増減する割合
	kizunaLoyaltyDeficitRatio = 0.5
	// 手入れ度のうち、大会前の調整の割合で増減する割合
	kizunaCareEveRatio = 0.4
	// デッキが1つしかない人には比較対象がない。0にするのは酷だが、満点にもしない。
	kizunaSoloDeckDevotion = 0.5

	// きずなLv.の上限（なつき度と同じ）
	KizunaMaxLevel = 255

	// 「出会ったばかり」を抜け出すのに必要な最低対戦数。
	// これ未満のデッキは、同行日数・手入れ度など対戦数に依らない指標だけで
	// 高く出ても、出会ったばかりに留める（ほとんど握っていないのに深い、を防ぐ）。
	kizunaMinMatchesToEscape = 9
	// 「出会ったばかり」の上限。webapp の KIZUNA_TIERS（50 から次段）に対応する。
	kizunaMeetingLevelMax = 49

	// 「出会ったばかり」を抜け出す2つ目の道：対戦のある日が2日以上、かつ対戦が3戦以上。
	// 対戦数の境目（9戦）を下げるだけだと、1日だけ持って行ったデッキ（大会1回ぶん）が
	// 上がってしまう。2日以上連れて行ったデッキだけを、9戦を待たずに抜け出させる。
	// 2026-12-01 の本番の書き出し（1466デッキ）で比べて決めた。下がるデッキは無く、
	// 「出会ったばかり」が 1085 → 999、上がる 86 デッキはすべて対戦のある日が2日以上の
	// デッキ（core-apiserver #80）。
	kizunaEscapeMinDays            = 2
	kizunaEscapeMinMatchesWithDays = 3
)

// KizunaMetricKey は指標の識別子。表示名は webapp 側が持つ（UIの文言はUIの責務）。
type KizunaMetricKey string

const (
	KizunaMetricLoyalty   KizunaMetricKey = "loyalty"   // 逆境ロイヤルティ
	KizunaMetricDevotion  KizunaMetricKey = "devotion"  // 一途度
	KizunaMetricCare      KizunaMetricKey = "care"      // 手入れ度
	KizunaMetricDays      KizunaMetricKey = "days"      // 同行日数
	KizunaMetricTrust     KizunaMetricKey = "trust"     // 託し度
	KizunaMetricNarrative KizunaMetricKey = "narrative" // 語り度
)

// KizunaMetricKeys は指標の並び順。API の応答・内訳の表示はこの順になる。
var KizunaMetricKeys = []KizunaMetricKey{
	KizunaMetricLoyalty,
	KizunaMetricDevotion,
	KizunaMetricCare,
	KizunaMetricDays,
	KizunaMetricTrust,
	KizunaMetricNarrative,
}

// 重みは企画書の配分をそのまま使う。合計82%を255点に配り直す。
var kizunaMetricWeights = map[KizunaMetricKey]int{
	KizunaMetricLoyalty:   20,
	KizunaMetricDevotion:  15,
	KizunaMetricCare:      15,
	KizunaMetricDays:      12,
	KizunaMetricTrust:     10,
	KizunaMetricNarrative: 10,
}

/*
 * KizunaParams は、きずなLv.の算出に使う調整値の一式。
 *
 * 本番の算出は常に DefaultKizunaParams を使う（CalculateKizuna）。値を差し替えて
 * 計算できるようにしてあるのは、算出アルゴリズムの調整を本番のデータで試すため
 * （cmd/compare-kizuna・cmd/list-kizuna）。ここを変えても本番の数値は変わらない。
 * 本番の数値を変えるときは既定値の側（上の定数・表）を直し、webapp の
 * utils/kizuna.ts も同時に直すこと。
 *
 * JSON で一部の項目だけを上書きできる（ParseKizunaParams）。
 */
type KizunaParams struct {
	// 指標ごとの重み。満点は重みの比で255点を配った値になる
	Weights map[KizunaMetricKey]int `json:"weights"`
	// 舞台の格（0〜1）。キーは分類の名前（"city_league" など）
	StageScores map[KizunaStageKind]float64 `json:"stage_scores"`

	// 託し度：最高到達点の比率（残りが積み上げ）、積み上げに数える段、積み上げの飽和値
	TrustTopStageRatio     float64 `json:"trust_top_stage_ratio"`
	TrustBaselineStage     float64 `json:"trust_baseline_stage"`
	TrustSeriousSaturation float64 `json:"trust_serious_saturation"`

	// 同行日数の飽和値
	DaysSaturation float64 `json:"days_saturation"`
	// 語り度：メモの平均文字数の飽和値
	MemoLengthSaturation float64 `json:"memo_length_saturation"`

	// 手入れ度：組み直し回数の飽和値と、大会前の調整の比率に掛ける割合
	// （達成度 = 組み直し × ((1 - CareEveRatio) + CareEveRatio × 大会前の割合)）
	RebuildSaturation float64 `json:"rebuild_saturation"`
	CareEveRatio      float64 `json:"care_eve_ratio"`

	// 逆境ロイヤルティ：継続した対戦数の飽和値、逆境の判定幅、逆境に掛ける割合
	// （達成度 = 継続 × ((1 - LoyaltyDeficitRatio) + LoyaltyDeficitRatio × 逆境)）
	PersistenceSaturation float64 `json:"persistence_saturation"`
	DeficitRange          float64 `json:"deficit_range"`
	LoyaltyDeficitRatio   float64 `json:"loyalty_deficit_ratio"`

	// 一途度：デッキが1つしかない人の達成度
	SoloDeckDevotion float64 `json:"solo_deck_devotion"`

	// 「出会ったばかり」を抜け出すのに必要な最低対戦数と、その間の上限
	MinMatchesToEscape int `json:"min_matches_to_escape"`
	MeetingLevelMax    int `json:"meeting_level_max"`

	// 「出会ったばかり」を抜け出す2つ目の道：対戦のある日が EscapeMinDays 日以上、かつ
	// 対戦が EscapeMinMatchesWithDays 戦以上（どちらかの道を満たせば抜け出せる）。
	// EscapeMinDays が 0 なら使わない。本番の既定は2日以上かつ3戦以上。
	// 日数は「対戦のある日」で数える（KizunaDeckAggregate.MatchDayCount）。
	//
	// 対戦数の境目を下げるだけだと、1日だけ持って行ったデッキ（大会1回ぶん）が上がって
	// しまう。日数も見ることで「何日も連れて行ったデッキ」だけを早く抜け出させる案を試す。
	// 対戦数の条件も持たせるのは、記録（日数）はあっても対戦を1つも付けていないデッキを
	// 抜け出させないため（EscapeMinDays を使うときは1以上が必須）。
	EscapeMinDays            int `json:"escape_min_days"`
	EscapeMinMatchesWithDays int `json:"escape_min_matches_with_days"`
}

// DefaultKizunaParams は本番で使っている調整値を返す。呼ぶたびに新しいマップを作る。
func DefaultKizunaParams() *KizunaParams {
	weights := make(map[KizunaMetricKey]int, len(kizunaMetricWeights))
	for k, v := range kizunaMetricWeights {
		weights[k] = v
	}
	stages := make(map[KizunaStageKind]float64, len(kizunaStageScores))
	for k, v := range kizunaStageScores {
		stages[k] = v
	}

	return &KizunaParams{
		Weights:                  weights,
		StageScores:              stages,
		TrustTopStageRatio:       kizunaTrustTopStageRatio,
		TrustBaselineStage:       kizunaTrustBaselineStage,
		TrustSeriousSaturation:   kizunaTrustSeriousSaturation,
		DaysSaturation:           kizunaDaysSaturation,
		MemoLengthSaturation:     kizunaMemoLengthSaturation,
		RebuildSaturation:        kizunaRebuildSaturation,
		CareEveRatio:             kizunaCareEveRatio,
		PersistenceSaturation:    kizunaPersistenceSaturation,
		DeficitRange:             kizunaDeficitRange,
		LoyaltyDeficitRatio:      kizunaLoyaltyDeficitRatio,
		SoloDeckDevotion:         kizunaSoloDeckDevotion,
		MinMatchesToEscape:       kizunaMinMatchesToEscape,
		MeetingLevelMax:          kizunaMeetingLevelMax,
		EscapeMinDays:            kizunaEscapeMinDays,
		EscapeMinMatchesWithDays: kizunaEscapeMinMatchesWithDays,
	}
}

// Validate は調整値が計算できる範囲にあるかを確かめる。
// 飽和値が0以下だと対数の正規化が0除算になり、NaN がそのまま点数に流れ込む。
func (p *KizunaParams) Validate() error {
	totalWeight := 0
	for k, w := range p.Weights {
		if !isKizunaMetricKey(k) {
			return fmt.Errorf("weights: unknown metric %q", k)
		}
		if w < 0 {
			return fmt.Errorf("weights.%s must be >= 0: %d", k, w)
		}
		totalWeight += w
	}
	for _, k := range KizunaMetricKeys {
		if _, ok := p.Weights[k]; !ok {
			return fmt.Errorf("weights.%s is missing", k)
		}
	}
	if totalWeight <= 0 {
		return fmt.Errorf("weights must sum to > 0")
	}

	if _, ok := p.StageScores[KizunaStageFreeform]; !ok {
		return fmt.Errorf("stage_scores.%s is missing (used for unknown stages)", KizunaStageFreeform)
	}
	for k, v := range p.StageScores {
		// 数値のキー（"5" など）は UnmarshalText が受け付けるが、SQL が返さない分類に
		// 格を付けても何も変わらない。打ち間違いとして弾く
		if _, known := kizunaStageKindNames[k]; !known {
			return fmt.Errorf("stage_scores: unknown stage kind %q", k)
		}
		if v < 0 || v > 1 {
			return fmt.Errorf("stage_scores.%s must be in [0, 1]: %v", k, v)
		}
	}

	positives := map[string]float64{
		"trust_serious_saturation": p.TrustSeriousSaturation,
		"days_saturation":          p.DaysSaturation,
		"memo_length_saturation":   p.MemoLengthSaturation,
		"rebuild_saturation":       p.RebuildSaturation,
		"persistence_saturation":   p.PersistenceSaturation,
		"deficit_range":            p.DeficitRange,
	}
	for name, v := range positives {
		if !(v > 0) {
			return fmt.Errorf("%s must be > 0: %v", name, v)
		}
	}

	ratios := map[string]float64{
		"trust_top_stage_ratio": p.TrustTopStageRatio,
		"trust_baseline_stage":  p.TrustBaselineStage,
		"care_eve_ratio":        p.CareEveRatio,
		"loyalty_deficit_ratio": p.LoyaltyDeficitRatio,
		"solo_deck_devotion":    p.SoloDeckDevotion,
	}
	for name, v := range ratios {
		if v < 0 || v > 1 {
			return fmt.Errorf("%s must be in [0, 1]: %v", name, v)
		}
	}

	if p.MinMatchesToEscape < 0 {
		return fmt.Errorf("min_matches_to_escape must be >= 0: %d", p.MinMatchesToEscape)
	}
	if p.EscapeMinDays < 0 {
		return fmt.Errorf("escape_min_days must be >= 0: %d", p.EscapeMinDays)
	}
	if p.EscapeMinMatchesWithDays < 0 {
		return fmt.Errorf("escape_min_matches_with_days must be >= 0: %d", p.EscapeMinMatchesWithDays)
	}
	// 日数の道を使うのに対戦数の条件が0だと、対戦が1つも無いデッキまで抜け出せてしまう
	if p.EscapeMinDays > 0 && p.EscapeMinMatchesWithDays < 1 {
		return fmt.Errorf("escape_min_matches_with_days must be >= 1 when escape_min_days is set: %d", p.EscapeMinMatchesWithDays)
	}
	if p.MeetingLevelMax < 0 || p.MeetingLevelMax > KizunaMaxLevel {
		return fmt.Errorf("meeting_level_max must be in [0, %d]: %d", KizunaMaxLevel, p.MeetingLevelMax)
	}

	return nil
}

/*
 * ParseKizunaParams は JSON の調整値を既定値に上書きして返す。
 *
 * 書いた項目だけが変わる（weights・stage_scores もキー単位で上書きされ、書かなかった
 * キーは既定値のまま残る）。知らない項目はエラーにする。打ち間違えた項目が黙って
 * 無視されると、既定値のまま「変えたのに何も変わらない」比較をすることになるため。
 */
func ParseKizunaParams(data []byte) (*KizunaParams, error) {
	p := DefaultKizunaParams()

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(p); err != nil {
		return nil, fmt.Errorf("parse kizuna params: %w", err)
	}
	// 2つ目の JSON や余計な文字が続いていたら、黙って捨てずにエラーにする
	// （2つ貼り付けたのに1つ目しか効いていない、を防ぐ）
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse kizuna params: unexpected data after the JSON object")
	}

	if err := p.Validate(); err != nil {
		return nil, fmt.Errorf("invalid kizuna params: %w", err)
	}

	return p, nil
}

func isKizunaMetricKey(k KizunaMetricKey) bool {
	for _, key := range KizunaMetricKeys {
		if key == k {
			return true
		}
	}
	return false
}

// StageScore はこの調整値での舞台の格。未知の分類は自由形式と同じ扱いにする。
func (p *KizunaParams) StageScore(kind KizunaStageKind) float64 {
	return kizunaStageScoreOf(p.StageScores, kind)
}

// MaxPointsTotal は指標ごとの満点の合計。重みの比によっては丸めで255からずれる
// （ずれると「最高の相棒」に届かない、または255を超える）。
func (p *KizunaParams) MaxPointsTotal() int {
	sum := 0
	for _, max := range p.maxPoints() {
		sum += max
	}
	return sum
}

// maxPoints は重みを255点に配った、指標ごとの満点。
func (p *KizunaParams) maxPoints() map[KizunaMetricKey]int {
	totalWeight := 0
	for _, k := range KizunaMetricKeys {
		totalWeight += p.Weights[k]
	}

	ret := make(map[KizunaMetricKey]int, len(KizunaMetricKeys))
	for _, k := range KizunaMetricKeys {
		ret[k] = int(math.Round(float64(p.Weights[k]) / float64(totalWeight) * KizunaMaxLevel))
	}
	return ret
}

/*
 * KizunaDeckAggregate は、きずなLv.の算出に必要な「デッキ1つぶんの集計済みの素の値」。
 * infrastructure が SQL で集計して詰める。表示用に整形した値は入れない。
 */
type KizunaDeckAggregate struct {
	DeckId string

	// 同行日数：記録のある日付の種類数（棚に置いていた期間は数えない）
	EventDayCount int
	// 対戦のある日付の種類数。「出会ったばかり」を日数で抜け出す道（EscapeMinDays）に使う。
	// EventDayCount には対戦を1つも付けていない記録の日も入るため、そのまま使うと
	// 「ある日に3戦＋別の日に対戦なしの記録」で、大会1回ぶんなのに抜け出せてしまう。
	MatchDayCount int

	// 託し度：舞台の分類ごとの記録件数
	StageCounts map[KizunaStageKind]int

	// 語り度：対戦（matches）のメモ。記録（records）のメモは準備段階のメモなので使わない。
	// MatchMemoCount = メモのある対戦数、MatchMemoLength = 対戦メモの総文字数。
	// 記入率の分母は MatchCount（対戦数）。
	MatchMemoCount  int
	MatchMemoLength int

	// 手入れ度
	DeckCodeCount int // デッキコードの総数（登録時の1件を含む）
	EveCodeCount  int // 大会直前（3日前〜当日昼）に作られたデッキコードの数

	// 逆境ロイヤルティ・一途度・語り度の分母
	MatchCount int
	Wins       int
}

// KizunaMetric は指標1つぶんの結果。points の合計がそのままきずなLv.になる。
type KizunaMetric struct {
	Key    KizunaMetricKey
	Weight int
	// Value は 0〜1 に正規化した達成度
	Value float64
	// Points はこの指標で獲得した点、MaxPoints はその満点
	Points    int
	MaxPoints int
}

// KizunaDeck はデッキ1つぶんのきずなLv.
type KizunaDeck struct {
	DeckId  string
	Level   int
	Metrics []*KizunaMetric
}

// Kizuna はユーザーの全デッキぶんのきずなLv.
type Kizuna struct {
	UserId string
	Decks  []*KizunaDeck
}

func NewKizuna(userId string, decks []*KizunaDeck) *Kizuna {
	return &Kizuna{UserId: userId, Decks: decks}
}

func kizunaClamp01(v float64) float64 {
	return math.Min(1, math.Max(0, v))
}

// kizunaLogScale は対数で伸びを鈍らせた 0〜1 の値。saturation に達すると 1 になる。
func kizunaLogScale(value float64, saturation float64) float64 {
	return kizunaClamp01(math.Log(1+math.Max(0, value)) / math.Log(1+saturation))
}

func (a *KizunaDeckAggregate) winRate() float64 {
	if a.MatchCount == 0 {
		return 0
	}
	return float64(a.Wins) / float64(a.MatchCount)
}

/*
 * CalculateKizuna は、ユーザーの全デッキの集計値から各デッキのきずなLv.を求める。
 *
 * 全デッキをまとめて受け取るのは、一途度と逆境ロイヤルティが「ほかのデッキ」を
 * 必要とするため。デッキ単位で呼べる形にすると、指標ごとに他デッキを引き直すことになる。
 */
// kizunaTotals は全デッキの合計。デッキごとの計算で「自分以外」を求めるのに使う。
type kizunaTotals struct {
	usedDeckCount int
	matches       int
	wins          int
}

func CalculateKizuna(aggregates []*KizunaDeckAggregate) []*KizunaDeck {
	return CalculateKizunaWithParams(aggregates, DefaultKizunaParams())
}

// CalculateKizunaWithParams は調整値を指定して計算する。params は Validate 済みであること。
// 本番の算出には使わない（KizunaParams のコメントを参照）。
func CalculateKizunaWithParams(aggregates []*KizunaDeckAggregate, params *KizunaParams) []*KizunaDeck {
	// 一途度・逆境ロイヤルティの基準になる、使用されたデッキ全体の状況。
	// 先に合計を1度だけ取っておく。デッキごとに他デッキを走査すると O(デッキ数^2) になる。
	totals := kizunaTotals{}
	for _, a := range aggregates {
		if a.MatchCount > 0 {
			totals.usedDeckCount++
			totals.matches += a.MatchCount
			totals.wins += a.Wins
		}
	}

	decks := make([]*KizunaDeck, 0, len(aggregates))
	for _, a := range aggregates {
		decks = append(decks, calculateKizunaDeck(a, totals, params))
	}

	return decks
}

func calculateKizunaDeck(
	a *KizunaDeckAggregate,
	totals kizunaTotals,
	p *KizunaParams,
) *KizunaDeck {
	// ── 同行日数：実際に会場へ連れて行った日数
	daysValue := kizunaLogScale(float64(a.EventDayCount), p.DaysSaturation)

	// ── 託し度：どの格の舞台に連れて行ったか
	//
	// 「いちばん大きな舞台に持ち込んだか」（最高到達点）を主に、
	// 「大きな舞台に何度立ったか」（積み上げ）を従に見る。
	//
	// 従を「平均」にしてはいけない。平均は記録が増えるほど下がるため、
	// ジムバトルの記録を足すたびに託し度が下がる、シティ1回だけの人が
	// シティ3回＋ジム27回の人を上回る、といった倒錯が起きる。
	//
	// 分類の番号順に足す。map をそのまま回すと足す順番が毎回変わり、浮動小数点の
	// 丸めで達成度の最下位桁が実行のたびに揺れる（点に丸めたあとまで響くことは
	// まずないが、調整用ツールの比較で「何も変えていないのに差が出る」原因になる）。
	kinds := make([]KizunaStageKind, 0, len(a.StageCounts))
	for kind := range a.StageCounts {
		kinds = append(kinds, kind)
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i] < kinds[j] })

	topStageScore := 0.0
	seriousSum := 0.0
	for _, kind := range kinds {
		count := a.StageCounts[kind]
		if count <= 0 {
			continue
		}
		score := kizunaStageScoreOf(p.StageScores, kind)
		if score > topStageScore {
			topStageScore = score
		}
		seriousSum += math.Max(0, score-p.TrustBaselineStage) * float64(count)
	}
	trustValue := kizunaClamp01(
		p.TrustTopStageRatio*topStageScore +
			(1-p.TrustTopStageRatio)*kizunaLogScale(seriousSum, p.TrustSeriousSaturation),
	)

	// ── 語り度：対戦のメモを書き残したか（記入率 × 熱量）
	// 記入率は「メモのある対戦 ÷ 対戦数」、熱量はメモの平均文字数。
	narrativeValue := 0.0
	if a.MatchCount > 0 && a.MatchMemoCount > 0 {
		memoRate := float64(a.MatchMemoCount) / float64(a.MatchCount)
		memoAvgLength := float64(a.MatchMemoLength) / float64(a.MatchMemoCount)
		narrativeValue = memoRate * kizunaLogScale(memoAvgLength, p.MemoLengthSaturation)
	}

	// ── 手入れ度：組み直した回数と、その時刻（大会前の調整を重く見る）
	//
	// デッキコードは登録時に必ず1件できる。それを「組み直し」に数えると、
	// 一度も触っていないデッキにも点が入ってしまうため1を引く。
	rebuildCount := a.DeckCodeCount - 1
	if rebuildCount < 0 {
		rebuildCount = 0
	}
	eveRate := 0.0
	if a.DeckCodeCount > 0 {
		eveRate = float64(a.EveCodeCount) / float64(a.DeckCodeCount)
	}
	careValue := kizunaClamp01(
		kizunaLogScale(float64(rebuildCount), p.RebuildSaturation) * ((1 - p.CareEveRatio) + p.CareEveRatio*eveRate),
	)

	// ── 一途度：他に選べたのに、それでも選んだか
	//
	// 見るべきは「均等に使ったらこうなるはず」（= 1 / 使ったデッキ数）からの寄せ方。
	// 同じ占有率でも、選択肢が多いほど価値が上がる
	// （1個持ちの100%より、10個持ちの70%のほうが深い）。
	devotionValue := 0.0
	share := 0.0
	if a.MatchCount > 0 && totals.matches > 0 {
		share = float64(a.MatchCount) / float64(totals.matches)
	}
	switch {
	case a.MatchCount == 0:
		devotionValue = 0
	case totals.usedDeckCount <= 1:
		devotionValue = p.SoloDeckDevotion
	default:
		evenShare := 1 / float64(totals.usedDeckCount)
		devotionValue = kizunaClamp01((share - evenShare) / (1 - evenShare))
	}

	// ── 逆境ロイヤルティ：勝てなくても使い続けたか
	// この指標だけは勝率が低いほど上がる。
	persistence := kizunaLogScale(float64(a.MatchCount), p.PersistenceSaturation)

	// 逆境の基準は「ほかのデッキでの勝率」。本人の全体勝率を基準にすると、
	// そのデッキを主に使っている人ほど基準が自分自身に引きずられ、
	// 1デッキしか使っていない人は勝率が何%でも deficit が 0 になってしまう
	// （いちばん一途な人ほど逆境を検知できない、という本末転倒になる）。
	//
	// 「自分以外」は合計から自分を引いて求める。デッキIDは一意なので、
	// 他デッキを走査して足し合わせるのと結果は同じで、走査のぶんだけ速い。
	otherMatches := totals.matches - a.MatchCount
	otherWins := totals.wins - a.Wins
	// ほかに使ったデッキがなければ、五分（50%）を基準にする
	baselineWinRate := 0.5
	if otherMatches > 0 {
		baselineWinRate = float64(otherWins) / float64(otherMatches)
	}
	deficit := kizunaClamp01((baselineWinRate - a.winRate()) / p.DeficitRange)
	loyaltyValue := persistence * ((1 - p.LoyaltyDeficitRatio) + p.LoyaltyDeficitRatio*deficit)

	values := map[KizunaMetricKey]float64{
		KizunaMetricLoyalty:   loyaltyValue,
		KizunaMetricDevotion:  devotionValue,
		KizunaMetricCare:      careValue,
		KizunaMetricDays:      daysValue,
		KizunaMetricTrust:     trustValue,
		KizunaMetricNarrative: narrativeValue,
	}

	/*
	 * 重みを255点に配り、指標ごとの満点にする（20:15:15:12:10:10 → 62:47:47:37:31:31）。
	 * 獲得点は満点 × 達成度で、きずなLv.はその合計そのもの。
	 * 「重み付き和を最後に255倍する」と結果は同じだが、内訳の足し算が合わなくなる
	 * （表示のために丸めるため）。合計＝きずなLv.であることを式の側で保証する。
	 */
	maxPoints := p.maxPoints()

	metrics := make([]*KizunaMetric, 0, len(KizunaMetricKeys))
	level := 0
	for _, key := range KizunaMetricKeys {
		points := int(math.Round(values[key] * float64(maxPoints[key])))
		level += points
		metrics = append(metrics, &KizunaMetric{
			Key:       key,
			Weight:    p.Weights[key],
			Value:     values[key],
			Points:    points,
			MaxPoints: maxPoints[key],
		})
	}

	// 9戦に満たず、2日以上かつ3戦以上でもないデッキは「出会ったばかり」に留める。
	// 内訳の「合計＝きずなLv.」を保つため、各指標の点も 49 に按分し直す。
	if !p.escapesMeeting(a) && level > p.MeetingLevelMax {
		level = apportionKizunaPoints(metrics, p.MeetingLevelMax)
	}

	return &KizunaDeck{DeckId: a.DeckId, Level: level, Metrics: metrics}
}

// escapesMeeting は、デッキが「出会ったばかり」の上限から抜け出せるか。
// 対戦数の道（MinMatchesToEscape）か、日数の道（EscapeMinDays・EscapeMinMatchesWithDays）の
// どちらかを満たせばよい。日数の道は EscapeMinDays が 0 なら使わない。
// 日数は対戦のある日で数える（記録だけで対戦の無い日は、連れて行って戦った日ではない）。
func (p *KizunaParams) escapesMeeting(a *KizunaDeckAggregate) bool {
	if a.MatchCount >= p.MinMatchesToEscape {
		return true
	}
	return p.EscapeMinDays > 0 &&
		a.MatchDayCount >= p.EscapeMinDays &&
		a.MatchCount >= p.EscapeMinMatchesWithDays
}

// apportionKizunaPoints は各指標の Points を、合計が target になるよう按分し直す。
// floor で配ったうえで、余りを小数部の大きい順（同点はキー昇順）に1点ずつ配る
// 最大剰余法。合計はちょうど target になり、TS 実装（webapp/utils/kizuna.ts の
// 同名関数）とビット単位で一致する。Value も Points/MaxPoints に合わせ、内訳の
// バー（Value）と数値（Points）がずれないようにする。
func apportionKizunaPoints(metrics []*KizunaMetric, target int) int {
	total := 0
	for _, m := range metrics {
		total += m.Points
	}
	if total <= target {
		return total
	}

	type frac struct {
		idx  int
		frac float64
	}
	fracs := make([]frac, len(metrics))
	assigned := 0
	for i, m := range metrics {
		exact := float64(m.Points) * float64(target) / float64(total)
		floor := math.Floor(exact)
		metrics[i].Points = int(floor)
		assigned += int(floor)
		fracs[i] = frac{idx: i, frac: exact - floor}
	}

	sort.SliceStable(fracs, func(a, b int) bool {
		if fracs[a].frac != fracs[b].frac {
			return fracs[a].frac > fracs[b].frac
		}
		return fracs[a].idx < fracs[b].idx
	})
	for k := 0; k < target-assigned; k++ {
		metrics[fracs[k].idx].Points++
	}

	for _, m := range metrics {
		if m.MaxPoints > 0 {
			m.Value = float64(m.Points) / float64(m.MaxPoints)
		}
	}

	return target
}

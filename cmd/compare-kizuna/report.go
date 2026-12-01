package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/kizunatool"
)

// pair は1デッキぶんの、基準と候補の結果。
type pair struct {
	base      *kizunatool.Result
	candidate *kizunatool.Result
}

func (p pair) delta() int {
	return p.candidate.Kizuna.Level - p.base.Kizuna.Level
}

type comparison struct {
	export     *kizunatool.Export
	base       *entity.KizunaParams
	candidate  *entity.KizunaParams
	minMatches int

	// 集計の対象（-min-matches を満たすデッキ）
	pairs []pair

	// 書き出し時の値との照合（対象の絞り込みに関わらず全デッキで見る）
	storedMismatches int

	inPath         string
	baseLabel      string
	candidateLabel string
}

func newComparison(export *kizunatool.Export, base, candidate *entity.KizunaParams, minMatches int) *comparison {
	baseResults := export.Calculate(base)
	candidateResults := export.Calculate(candidate)

	c := &comparison{export: export, base: base, candidate: candidate, minMatches: minMatches}

	defaults := export.Calculate(entity.DefaultKizunaParams())
	for _, r := range defaults {
		if !sameAsStored(r) {
			c.storedMismatches++
		}
	}

	for i := range baseResults {
		if baseResults[i].Deck.Aggregate.MatchCount < minMatches {
			continue
		}
		c.pairs = append(c.pairs, pair{base: baseResults[i], candidate: candidateResults[i]})
	}

	return c
}

// sameAsStored は計算し直した結果が書き出し時の値と同じか（Lv.と各指標の点で見る）。
func sameAsStored(r *kizunatool.Result) bool {
	if r.Kizuna.Level != r.Deck.Level {
		return false
	}
	for _, m := range r.Kizuna.Metrics {
		stored, ok := r.Deck.Metrics[m.Key]
		if !ok || stored.Points != m.Points || stored.MaxPoints != m.MaxPoints {
			return false
		}
	}
	return true
}

func (c *comparison) writeReport(w io.Writer, top int) {
	c.writeInput(w)
	c.writeParamsDiff(w)
	if len(c.pairs) == 0 {
		fmt.Fprintln(w, "\n対象のデッキがありません。")
		return
	}
	c.writeTierDistribution(w)
	c.writeTierTransition(w)
	c.writeHistogram(w)
	c.writeDeltaStats(w)
	c.writeMetricStats(w)
	c.writeMovers(w, top)
}

func section(w io.Writer, title string) {
	fmt.Fprintf(w, "\n== %s ==\n", title)
}

func (c *comparison) writeInput(w io.Writer) {
	section(w, "入力")
	fmt.Fprintf(w, "ファイル       %s\n", c.inPath)
	fmt.Fprintf(w, "書き出し日時   %s\n", c.export.ExportedAt.Format("2006-01-02 15:04:05"))
	fmt.Fprintf(w, "書き出し時の版 %s\n", orDash(c.export.Revision))
	fmt.Fprintf(w, "ユーザー数     %d\n", len(c.export.Users))
	fmt.Fprintf(w, "デッキ数       %d（集計の対象 %d：対戦 %d 戦以上）\n", c.export.DeckCount(), len(c.pairs), c.minMatches)
	if c.export.FailedUsers > 0 {
		fmt.Fprintf(w, "注意: 書き出し時に %d 人の集計に失敗しています（その人のデッキは入っていません）\n", c.export.FailedUsers)
	}
	fmt.Fprintf(w, "基準           %s\n", c.baseLabel)
	fmt.Fprintf(w, "候補           %s\n", c.candidateLabel)

	if c.storedMismatches == 0 {
		fmt.Fprintf(w, "書き出し時の値との照合: 全 %d デッキが一致（手元の既定値は本番と同じ算出）\n", c.export.DeckCount())
	} else {
		fmt.Fprintf(w, "警告: 手元の既定値で計算し直すと、%d / %d デッキが書き出し時（本番）の値と一致しません。\n", c.storedMismatches, c.export.DeckCount())
		fmt.Fprintln(w, "      本番と手元で算出のコードが違います。書き出し時の版と手元のコミットを確かめてください。")
	}
}

func (c *comparison) writeParamsDiff(w io.Writer) {
	section(w, "調整値の差分（基準 → 候補）")
	diffs := paramsDiff(c.base, c.candidate)
	if len(diffs) == 0 {
		fmt.Fprintln(w, "差分なし")
	}
	for _, d := range diffs {
		fmt.Fprintln(w, d)
	}

	baseTotal, candTotal := c.base.MaxPointsTotal(), c.candidate.MaxPointsTotal()
	fmt.Fprintf(w, "満点の合計: %d → %d", baseTotal, candTotal)
	if candTotal != entity.KizunaMaxLevel {
		fmt.Fprintf(w, "  ※ 候補は %d にならないため、「最高の相棒」(255) に届かないか、超えます", entity.KizunaMaxLevel)
	}
	fmt.Fprintln(w)
}

// paramsDiff は2つの調整値の違う項目を「項目: 基準 → 候補」の形で返す。
// JSON にしてから比べるので、項目を足してもここを直さなくてよい。
func paramsDiff(a, b *entity.KizunaParams) []string {
	flatA, flatB := flattenParams(a), flattenParams(b)

	keys := make([]string, 0, len(flatA))
	for k := range flatA {
		keys = append(keys, k)
	}
	for k := range flatB {
		if _, ok := flatA[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	var ret []string
	for _, k := range keys {
		va, oka := flatA[k]
		vb, okb := flatB[k]
		if oka && okb && va == vb {
			continue
		}
		if !oka {
			va = "(なし)"
		}
		if !okb {
			vb = "(なし)"
		}
		ret = append(ret, fmt.Sprintf("  %s: %s → %s", k, va, vb))
	}
	return ret
}

func flattenParams(p *entity.KizunaParams) map[string]string {
	data, _ := json.Marshal(p)
	var m map[string]any
	_ = json.Unmarshal(data, &m)

	ret := map[string]string{}
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch t := v.(type) {
		case map[string]any:
			for k, child := range t {
				key := k
				if prefix != "" {
					key = prefix + "." + k
				}
				walk(key, child)
			}
		default:
			b, _ := json.Marshal(t)
			ret[prefix] = string(b)
		}
	}
	walk("", m)
	return ret
}

func (c *comparison) writeTierDistribution(w io.Writer) {
	section(w, "段階ごとのデッキ数")
	n := len(c.pairs)
	baseCounts := make([]int, len(kizunatool.Tiers))
	candCounts := make([]int, len(kizunatool.Tiers))
	for _, p := range c.pairs {
		baseCounts[kizunatool.TierIndex(p.base.Kizuna.Level)]++
		candCounts[kizunatool.TierIndex(p.candidate.Kizuna.Level)]++
	}

	fmt.Fprintf(w, "%s %s %s %s\n",
		kizunatool.PadRight("段階", 26), kizunatool.PadLeft("基準", 16), kizunatool.PadLeft("候補", 16), kizunatool.PadLeft("差", 8))
	for i := len(kizunatool.Tiers) - 1; i >= 0; i-- {
		t := kizunatool.Tiers[i]
		fmt.Fprintf(w, "%s %s %s %s\n",
			kizunatool.PadRight(fmt.Sprintf("%s (%d〜)", t.Name, t.Min), 26),
			kizunatool.PadLeft(countPct(baseCounts[i], n), 16),
			kizunatool.PadLeft(countPct(candCounts[i], n), 16),
			kizunatool.PadLeft(signed(candCounts[i]-baseCounts[i]), 8))
	}
}

func (c *comparison) writeTierTransition(w io.Writer) {
	section(w, "段階の移り変わり（行 = 基準の段階、列 = 候補の段階）")
	tiers := kizunatool.Tiers
	matrix := make([][]int, len(tiers))
	for i := range matrix {
		matrix[i] = make([]int, len(tiers))
	}
	for _, p := range c.pairs {
		matrix[kizunatool.TierIndex(p.base.Kizuna.Level)][kizunatool.TierIndex(p.candidate.Kizuna.Level)]++
	}

	const labelWidth, cellWidth = 18, 9
	header := kizunatool.PadRight("", labelWidth)
	for _, t := range tiers {
		header += kizunatool.PadLeft(shortTier(t.Name), cellWidth)
	}
	fmt.Fprintln(w, header)
	for i, t := range tiers {
		line := kizunatool.PadRight(t.Name, labelWidth)
		for j := range tiers {
			cell := "."
			if matrix[i][j] > 0 {
				cell = strconv.Itoa(matrix[i][j])
			}
			line += kizunatool.PadLeft(cell, cellWidth)
		}
		fmt.Fprintln(w, line)
	}
	up, down := 0, 0
	for i := range tiers {
		for j := range tiers {
			if j > i {
				up += matrix[i][j]
			} else if j < i {
				down += matrix[i][j]
			}
		}
	}
	fmt.Fprintf(w, "段階が上がったデッキ %d、下がったデッキ %d\n", up, down)
}

// shortTier は移り変わりの表の列見出し用に、段階名を先頭4文字に縮める。
func shortTier(name string) string {
	r := []rune(name)
	if len(r) > 4 {
		return string(r[:4])
	}
	return name
}

const histogramStep = 25

func (c *comparison) writeHistogram(w io.Writer) {
	section(w, fmt.Sprintf("きずなLv.の分布（%d刻み。■ = 基準、□ = 候補）", histogramStep))
	buckets := entity.KizunaMaxLevel/histogramStep + 1
	baseCounts := make([]int, buckets)
	candCounts := make([]int, buckets)
	for _, p := range c.pairs {
		baseCounts[p.base.Kizuna.Level/histogramStep]++
		candCounts[p.candidate.Kizuna.Level/histogramStep]++
	}
	maxCount := 1
	for i := range baseCounts {
		maxCount = max(maxCount, baseCounts[i], candCounts[i])
	}

	const barWidth = 40
	for i := 0; i < buckets; i++ {
		from := i * histogramStep
		to := min(from+histogramStep-1, entity.KizunaMaxLevel)
		label := fmt.Sprintf("%3d〜%3d", from, to)
		fmt.Fprintf(w, "%s ■ %-*s %6d\n", label, barWidth, strings.Repeat("■", baseCounts[i]*barWidth/maxCount), baseCounts[i])
		fmt.Fprintf(w, "%s □ %-*s %6d\n", strings.Repeat(" ", len(label)), barWidth, strings.Repeat("□", candCounts[i]*barWidth/maxCount), candCounts[i])
	}
}

func (c *comparison) writeDeltaStats(w io.Writer) {
	section(w, "Lv.の変化（候補 − 基準）")
	deltas := make([]int, 0, len(c.pairs))
	up, down, same := 0, 0, 0
	sum := 0
	for _, p := range c.pairs {
		d := p.delta()
		deltas = append(deltas, d)
		sum += d
		switch {
		case d > 0:
			up++
		case d < 0:
			down++
		default:
			same++
		}
	}
	sort.Ints(deltas)
	n := len(deltas)

	fmt.Fprintf(w, "上がった %s / 下がった %s / 変わらない %s\n", countPct(up, n), countPct(down, n), countPct(same, n))
	fmt.Fprintf(w, "平均 %+.1f  中央値 %+d  10%%点 %+d  90%%点 %+d  最小 %+d  最大 %+d\n",
		float64(sum)/float64(n), percentile(deltas, 0.5), percentile(deltas, 0.1), percentile(deltas, 0.9), deltas[0], deltas[n-1])

	baseMax, candMax := 0, 0
	for _, p := range c.pairs {
		if p.base.Kizuna.Level >= entity.KizunaMaxLevel {
			baseMax++
		}
		if p.candidate.Kizuna.Level >= entity.KizunaMaxLevel {
			candMax++
		}
	}
	fmt.Fprintf(w, "最高の相棒（255）: %d → %d\n", baseMax, candMax)
}

// percentile は昇順に並んだ値の分位点（最も近い順位の値）。
func percentile(sorted []int, q float64) int {
	idx := int(math.Round(q * float64(len(sorted)-1)))
	return sorted[idx]
}

type metricStat struct {
	maxPoints  int
	meanPoints float64
	zeroRate   float64
	fullRate   float64
}

func metricStats(results []*kizunatool.Result, key entity.KizunaMetricKey) metricStat {
	var s metricStat
	if len(results) == 0 {
		return s
	}
	zero, full, sum := 0, 0, 0
	for _, r := range results {
		m := r.Metric(key)
		if m == nil {
			continue
		}
		s.maxPoints = m.MaxPoints
		sum += m.Points
		if m.Points == 0 {
			zero++
		}
		if m.MaxPoints > 0 && m.Points >= m.MaxPoints {
			full++
		}
	}
	n := float64(len(results))
	s.meanPoints = float64(sum) / n
	s.zeroRate = float64(zero) / n
	s.fullRate = float64(full) / n
	return s
}

func (c *comparison) writeMetricStats(w io.Writer) {
	section(w, "指標ごと（基準 → 候補）")
	baseResults := make([]*kizunatool.Result, 0, len(c.pairs))
	candResults := make([]*kizunatool.Result, 0, len(c.pairs))
	for _, p := range c.pairs {
		baseResults = append(baseResults, p.base)
		candResults = append(candResults, p.candidate)
	}

	fmt.Fprintf(w, "%s %s %s %s %s\n",
		kizunatool.PadRight("指標", 18),
		kizunatool.PadLeft("満点", 10),
		kizunatool.PadLeft("平均点", 16),
		kizunatool.PadLeft("0点の割合", 18),
		kizunatool.PadLeft("満点の割合", 18))
	for _, key := range entity.KizunaMetricKeys {
		b := metricStats(baseResults, key)
		cand := metricStats(candResults, key)
		fmt.Fprintf(w, "%s %s %s %s %s\n",
			kizunatool.PadRight(kizunatool.MetricName(key), 18),
			kizunatool.PadLeft(fmt.Sprintf("%d→%d", b.maxPoints, cand.maxPoints), 10),
			kizunatool.PadLeft(fmt.Sprintf("%.1f→%.1f", b.meanPoints, cand.meanPoints), 16),
			kizunatool.PadLeft(fmt.Sprintf("%.1f%%→%.1f%%", b.zeroRate*100, cand.zeroRate*100), 18),
			kizunatool.PadLeft(fmt.Sprintf("%.1f%%→%.1f%%", b.fullRate*100, cand.fullRate*100), 18))
	}
}

func (c *comparison) writeMovers(w io.Writer, top int) {
	if top <= 0 {
		return
	}
	sorted := make([]pair, len(c.pairs))
	copy(sorted, c.pairs)
	// 同じ変化量どうしは基準のLv.・IDで並べ、実行のたびに順番が変わらないようにする
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].delta() != sorted[j].delta() {
			return sorted[i].delta() > sorted[j].delta()
		}
		if sorted[i].base.Kizuna.Level != sorted[j].base.Kizuna.Level {
			return sorted[i].base.Kizuna.Level > sorted[j].base.Kizuna.Level
		}
		return sorted[i].base.Deck.Id < sorted[j].base.Deck.Id
	})

	var ups, downs []pair
	for _, p := range sorted {
		if p.delta() > 0 && len(ups) < top {
			ups = append(ups, p)
		}
	}
	for i := len(sorted) - 1; i >= 0; i-- {
		if sorted[i].delta() < 0 && len(downs) < top {
			downs = append(downs, sorted[i])
		}
	}

	section(w, fmt.Sprintf("大きく上がったデッキ（上位 %d）", top))
	writeMoverTable(w, ups)
	section(w, fmt.Sprintf("大きく下がったデッキ（上位 %d）", top))
	writeMoverTable(w, downs)
}

func writeMoverTable(w io.Writer, pairs []pair) {
	if len(pairs) == 0 {
		fmt.Fprintln(w, "なし")
		return
	}

	// 列の幅は表示幅（全角=2）。fmt の %-16s は文字数で揃えるため日本語の見出しがずれる
	type col struct {
		title string
		width int
		right bool
	}
	cols := []col{
		{"ユーザー", 14, false}, {"デッキ", 14, false}, {"Lv.", 15, true}, {"対戦", 5, true},
		{"勝率", 5, true}, {"日数", 4, true}, {"コード(前)", 10, true}, {"メモ率", 6, true}, {"最高の舞台", 10, false},
	}
	line := func(values []string) string {
		parts := make([]string, len(cols))
		for i, c := range cols {
			if c.right {
				parts[i] = kizunatool.PadLeft(values[i], c.width)
			} else {
				parts[i] = kizunatool.PadRight(values[i], c.width)
			}
		}
		return strings.TrimRight(strings.Join(parts, " "), " ")
	}

	titles := make([]string, len(cols))
	for i, c := range cols {
		titles[i] = c.title
	}
	fmt.Fprintln(w, line(titles))

	for _, p := range pairs {
		a := p.base.Deck.Aggregate
		fmt.Fprintln(w, line([]string{
			p.base.User.Id,
			p.base.Deck.Id,
			fmt.Sprintf("%d→%d (%+d)", p.base.Kizuna.Level, p.candidate.Kizuna.Level, p.delta()),
			strconv.Itoa(a.MatchCount),
			fmt.Sprintf("%.0f%%", a.WinRate()*100),
			strconv.Itoa(a.EventDayCount),
			fmt.Sprintf("%d(%d)", a.DeckCodeCount, a.EveCodeCount),
			fmt.Sprintf("%.0f%%", a.MemoRate()*100),
			topStageChange(p),
		}))
	}
}

// topStageChange は最高の舞台を出す。舞台の格を変えた候補で選ばれる舞台が
// 変わったときは「基準→候補」にする（託し度の最高到達点はそれぞれの格で決まるため）。
func topStageChange(p pair) string {
	name := func(r *kizunatool.Result) string {
		if kind, ok := r.TopStage(); ok {
			return kizunatool.StageName(kind)
		}
		return "-"
	}
	base, candidate := name(p.base), name(p.candidate)
	if base == candidate {
		return base
	}
	return base + "→" + candidate
}

func (c *comparison) writeCSVFile(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := c.writeCSV(f); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// writeCSV はデッキごとに素の値・基準・候補の値を1行で出す。
func (c *comparison) writeCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	header := []string{"user_id", "deck_id", "created_at", "archived",
		"match_count", "wins", "event_day_count", "deck_code_count", "eve_code_count",
		"match_memo_count", "match_memo_length", "base_level", "candidate_level", "delta"}
	for _, key := range entity.KizunaMetricKeys {
		header = append(header, "base_"+string(key), "candidate_"+string(key))
	}
	if err := cw.Write(header); err != nil {
		return err
	}

	for _, p := range c.pairs {
		d := p.base.Deck
		a := d.Aggregate
		row := []string{p.base.User.Id, d.Id, d.CreatedAt.Format("2006-01-02"), strconv.FormatBool(d.Archived),
			strconv.Itoa(a.MatchCount), strconv.Itoa(a.Wins), strconv.Itoa(a.EventDayCount),
			strconv.Itoa(a.DeckCodeCount), strconv.Itoa(a.EveCodeCount),
			strconv.Itoa(a.MatchMemoCount), strconv.Itoa(a.MatchMemoLength),
			strconv.Itoa(p.base.Kizuna.Level), strconv.Itoa(p.candidate.Kizuna.Level), strconv.Itoa(p.delta())}
		for _, key := range entity.KizunaMetricKeys {
			row = append(row, strconv.Itoa(p.base.Metric(key).Points), strconv.Itoa(p.candidate.Metric(key).Points))
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func writeParamsJSON(w io.Writer, p *entity.KizunaParams) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(p)
}

func countPct(count, total int) string {
	if total == 0 {
		return fmt.Sprintf("%d", count)
	}
	return fmt.Sprintf("%d (%.1f%%)", count, float64(count)/float64(total)*100)
}

func signed(n int) string {
	return fmt.Sprintf("%+d", n)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

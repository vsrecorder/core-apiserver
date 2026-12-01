package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/kizunatool"
)

type filter struct {
	// tier は kizunatool.Tiers の添字。-1 なら絞らない
	tier     int
	minLevel int
	// maxLevel が負なら上限なし
	maxLevel        int
	minMatches      int
	includeArchived bool
	user            string
}

func (f filter) apply(results []*kizunatool.Result) []*kizunatool.Result {
	ret := make([]*kizunatool.Result, 0, len(results))
	for _, r := range results {
		level := r.Kizuna.Level
		switch {
		case f.tier >= 0 && kizunatool.TierIndex(level) != f.tier:
		case level < f.minLevel || (f.maxLevel >= 0 && level > f.maxLevel):
		case r.Deck.Aggregate.MatchCount < f.minMatches:
		case !f.includeArchived && r.Deck.Archived:
		case f.user != "" && r.User.Id != f.user:
		default:
			ret = append(ret, r)
		}
	}
	return ret
}

// lessFunc は a が b より小さいか（並べ替えの基準の値で）。
type lessFunc func(a, b *kizunatool.Result) bool

func byInt(value func(r *kizunatool.Result) int) lessFunc {
	return func(a, b *kizunatool.Result) bool { return value(a) < value(b) }
}

func byFloat(value func(r *kizunatool.Result) float64) lessFunc {
	return func(a, b *kizunatool.Result) bool { return value(a) < value(b) }
}

func sortFunc(key string) (lessFunc, error) {
	switch key {
	case "level":
		return byInt(func(r *kizunatool.Result) int { return r.Kizuna.Level }), nil
	case "matches":
		return byInt(func(r *kizunatool.Result) int { return r.Deck.Aggregate.MatchCount }), nil
	case "winrate":
		return byFloat(func(r *kizunatool.Result) float64 { return r.Deck.Aggregate.WinRate() }), nil
	case "days":
		return byInt(func(r *kizunatool.Result) int { return r.Deck.Aggregate.EventDayCount }), nil
	case "codes":
		return byInt(func(r *kizunatool.Result) int { return r.Deck.Aggregate.DeckCodeCount }), nil
	case "memo":
		return byFloat(func(r *kizunatool.Result) float64 { return r.Deck.Aggregate.MemoRate() }), nil
	case "created":
		return func(a, b *kizunatool.Result) bool { return a.Deck.CreatedAt.Before(b.Deck.CreatedAt) }, nil
	}

	// 指標のキー。同行日数の指標のキー "days" は素の値の days と重なるため "days_metric" で受ける
	metricKey := entity.KizunaMetricKey(key)
	if key == "days_metric" {
		metricKey = entity.KizunaMetricDays
	}
	for _, k := range entity.KizunaMetricKeys {
		if k == metricKey && key != "days" {
			return byInt(func(r *kizunatool.Result) int {
				if m := r.Metric(k); m != nil {
					return m.Points
				}
				return 0
			}), nil
		}
	}

	return nil, fmt.Errorf("並び替えのキー %q はありません", key)
}

// sortResults は less で並べ、同じ値どうしはユーザー・デッキのID順にする。
func sortResults(results []*kizunatool.Result, less lessFunc, asc bool) {
	sort.SliceStable(results, func(i, j int) bool {
		a, b := results[i], results[j]
		if less(a, b) {
			return asc
		}
		if less(b, a) {
			return !asc
		}
		if a.User.Id != b.User.Id {
			return a.User.Id < b.User.Id
		}
		return a.Deck.Id < b.Deck.Id
	})
}

func writeSummary(w io.Writer, export *kizunatool.Export, results []*kizunatool.Result, source string) {
	fmt.Fprintf(w, "書き出し日時 %s / 表示している値: %s\n", export.ExportedAt.Format("2006-01-02 15:04"), source)
	if export.FailedUsers > 0 {
		fmt.Fprintf(w, "注意: 書き出し時に %d 人の集計に失敗しています（その人のデッキは入っていません）\n", export.FailedUsers)
	}

	users := map[string]bool{}
	counts := make([]int, len(kizunatool.Tiers))
	for _, r := range results {
		users[r.User.Id] = true
		counts[kizunatool.TierIndex(r.Kizuna.Level)]++
	}
	fmt.Fprintf(w, "該当 %d デッキ（%d 人）／全 %d デッキ（%d 人）\n", len(results), len(users), export.DeckCount(), len(export.Users))

	for i := len(kizunatool.Tiers) - 1; i >= 0; i-- {
		ratio := 0.0
		if len(results) > 0 {
			ratio = float64(counts[i]) / float64(len(results))
		}
		fmt.Fprintf(w, "  %s %s %7d (%5.1f%%)\n",
			kizunatool.PadRight(kizunatool.Tiers[i].Name, 18), kizunatool.Bar(ratio, 30), counts[i], ratio*100)
	}
	fmt.Fprintln(w)
}

// 表の列。幅は表示幅（全角=2）。
type column struct {
	title string
	width int
	right bool
	value func(r *kizunatool.Result) string
}

func columns() []column {
	cols := []column{
		{"ユーザー", 14, false, func(r *kizunatool.Result) string { return r.User.Id }},
		{"デッキ", 14, false, func(r *kizunatool.Result) string { return r.Deck.Id }},
		{"Lv.", 4, true, func(r *kizunatool.Result) string { return strconv.Itoa(r.Kizuna.Level) }},
		{"段階", 16, false, func(r *kizunatool.Result) string { return kizunatool.TierName(r.Kizuna.Level) }},
		{"対戦", 5, true, func(r *kizunatool.Result) string { return strconv.Itoa(r.Deck.Aggregate.MatchCount) }},
		{"勝率", 5, true, func(r *kizunatool.Result) string { return pct(r.Deck.Aggregate.WinRate(), r.Deck.Aggregate.MatchCount) }},
		{"日数", 4, true, func(r *kizunatool.Result) string { return strconv.Itoa(r.Deck.Aggregate.EventDayCount) }},
		{"コード(前)", 10, true, func(r *kizunatool.Result) string {
			return fmt.Sprintf("%d(%d)", r.Deck.Aggregate.DeckCodeCount, r.Deck.Aggregate.EveCodeCount)
		}},
		{"メモ率", 6, true, func(r *kizunatool.Result) string {
			return pct(r.Deck.Aggregate.MemoRate(), r.Deck.Aggregate.MatchCount)
		}},
		{"最高の舞台", 10, false, func(r *kizunatool.Result) string {
			if kind, ok := r.TopStage(); ok {
				return kizunatool.StageName(kind)
			}
			return "-"
		}},
	}
	for _, key := range entity.KizunaMetricKeys {
		cols = append(cols, column{kizunatool.MetricShortName(key), 4, true, func(r *kizunatool.Result) string {
			if m := r.Metric(key); m != nil {
				return strconv.Itoa(m.Points)
			}
			return "-"
		}})
	}
	cols = append(cols, column{"", 2, false, func(r *kizunatool.Result) string {
		if r.Deck.Archived {
			return "(アーカイブ)"
		}
		return ""
	}})
	return cols
}

func pct(ratio float64, denominator int) string {
	if denominator == 0 {
		return "-"
	}
	return fmt.Sprintf("%.0f%%", ratio*100)
}

func pad(c column, s string) string {
	if c.right {
		return kizunatool.PadLeft(s, c.width)
	}
	return kizunatool.PadRight(s, c.width)
}

func writeTable(w io.Writer, results []*kizunatool.Result, limit int) {
	cols := columns()
	header := ""
	for i, c := range cols {
		if i > 0 {
			header += " "
		}
		header += pad(c, c.title)
	}
	fmt.Fprintln(w, strings.TrimRight(header, " "))

	n := len(results)
	if limit > 0 && limit < n {
		n = limit
	}
	for _, r := range results[:n] {
		line := ""
		for i, c := range cols {
			if i > 0 {
				line += " "
			}
			line += pad(c, c.value(r))
		}
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
	if n < len(results) {
		fmt.Fprintf(w, "… ほか %d デッキ（-limit 0 で全件）\n", len(results)-n)
	}
	if len(results) == 0 {
		fmt.Fprintln(w, "該当するデッキはありません。")
	}
}

func writeCSV(w io.Writer, results []*kizunatool.Result, limit int) error {
	cw := csv.NewWriter(w)
	header := []string{"user_id", "deck_id", "created_at", "archived", "level", "tier",
		"match_count", "wins", "event_day_count", "deck_code_count", "eve_code_count",
		"match_memo_count", "match_memo_length"}
	for _, kind := range stageKinds() {
		header = append(header, "stage_"+kind.String())
	}
	for _, key := range entity.KizunaMetricKeys {
		header = append(header, string(key)+"_points", string(key)+"_value")
	}
	if err := cw.Write(header); err != nil {
		return err
	}

	n := len(results)
	if limit > 0 && limit < n {
		n = limit
	}
	for _, r := range results[:n] {
		d, a := r.Deck, r.Deck.Aggregate
		row := []string{r.User.Id, d.Id, d.CreatedAt.Format("2006-01-02"), strconv.FormatBool(d.Archived),
			strconv.Itoa(r.Kizuna.Level), kizunatool.TierName(r.Kizuna.Level),
			strconv.Itoa(a.MatchCount), strconv.Itoa(a.Wins), strconv.Itoa(a.EventDayCount),
			strconv.Itoa(a.DeckCodeCount), strconv.Itoa(a.EveCodeCount),
			strconv.Itoa(a.MatchMemoCount), strconv.Itoa(a.MatchMemoLength)}
		for _, kind := range stageKinds() {
			row = append(row, strconv.Itoa(a.StageCounts[kind]))
		}
		for _, key := range entity.KizunaMetricKeys {
			m := r.Metric(key)
			row = append(row, strconv.Itoa(m.Points), strconv.FormatFloat(m.Value, 'f', 4, 64))
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// stageKinds は CSV の列にする舞台の分類（番号順）。
func stageKinds() []entity.KizunaStageKind {
	params := entity.DefaultKizunaParams()
	kinds := make([]entity.KizunaStageKind, 0, len(params.StageScores))
	for k := range params.StageScores {
		kinds = append(kinds, k)
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i] < kinds[j] })
	return kinds
}

// writeDeckDetail はデッキ1つの詳細を出す。見つからなければ false。
func writeDeckDetail(w io.Writer, results []*kizunatool.Result, deckId string, source string) bool {
	var target *kizunatool.Result
	for _, r := range results {
		if r.Deck.Id == deckId {
			target = r
			break
		}
	}
	if target == nil {
		return false
	}

	d, a := target.Deck, target.Deck.Aggregate
	fmt.Fprintf(w, "デッキ %s（ユーザー %s）  表示している値: %s\n", d.Id, target.User.Id, source)
	archived := ""
	if d.Archived {
		archived = "（アーカイブ済み）"
	}
	fmt.Fprintf(w, "登録日 %s%s\n\n", d.CreatedAt.Format("2006-01-02"), archived)
	fmt.Fprintf(w, "きずなLv. %d  %s\n\n", target.Kizuna.Level, kizunatool.TierName(target.Kizuna.Level))

	fmt.Fprintln(w, "素の値")
	fmt.Fprintf(w, "  対戦 %d 戦（%d 勝、勝率 %s）\n", a.MatchCount, a.Wins, pct(a.WinRate(), a.MatchCount))
	fmt.Fprintf(w, "  記録のある日 %d 日\n", a.EventDayCount)
	fmt.Fprintf(w, "  デッキコード %d 件（うち大会前 %d 件）\n", a.DeckCodeCount, a.EveCodeCount)
	fmt.Fprintf(w, "  対戦メモ %d 件（記入率 %s、計 %d 文字）\n", a.MatchMemoCount, pct(a.MemoRate(), a.MatchCount), a.MatchMemoLength)
	fmt.Fprint(w, "  舞台ごとの記録")
	if len(a.StageCounts) == 0 {
		fmt.Fprint(w, " なし")
	}
	for _, kind := range stageKinds() {
		if n := a.StageCounts[kind]; n > 0 {
			fmt.Fprintf(w, "  %s %d", kizunatool.StageName(kind), n)
		}
	}
	// 名前の無い分類（SQL に後から足した type_id など）も番号順に出す
	known := entity.DefaultKizunaParams().StageScores
	var unknown []entity.KizunaStageKind
	for kind, n := range a.StageCounts {
		if _, ok := known[kind]; !ok && n > 0 {
			unknown = append(unknown, kind)
		}
	}
	sort.Slice(unknown, func(i, j int) bool { return unknown[i] < unknown[j] })
	for _, kind := range unknown {
		fmt.Fprintf(w, "  %s %d", kizunatool.StageName(kind), a.StageCounts[kind])
	}
	fmt.Fprint(w, "\n\n")

	fmt.Fprintln(w, "内訳")
	for _, m := range target.Kizuna.Metrics {
		fmt.Fprintf(w, "  %s %s %5.1f%%  %3d / %3d 点\n",
			kizunatool.PadRight(kizunatool.MetricName(m.Key), 18), kizunatool.Bar(m.Value, 20), m.Value*100, m.Points, m.MaxPoints)
	}

	fmt.Fprintln(w, "\n同じユーザーのデッキ（一途度・逆境ロイヤルティはこれらとの比較で決まる）")
	var siblings []*kizunatool.Result
	for _, r := range results {
		if r.User == target.User {
			siblings = append(siblings, r)
		}
	}
	writeTable(w, siblings, 0)

	return true
}

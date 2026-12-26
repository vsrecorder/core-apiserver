package main

import (
	"fmt"
	"sort"
)

// level は見つけた差の重さ。
type level int

const (
	// levelMissing は db/schema.sql にあって DB に無いもの。アプリがそれを使うと失敗する
	// (2026-12-26 に、開発 DB に user_acquisitions が無くて退会が 500 になった)。
	levelMissing level = iota
	// levelDifferent は両方にあるテーブルの中身が違うもの(列の型・既定値・NOT NULL、制約、索引など)。
	levelDifferent
	// levelExtra は DB にだけある単独のもの(テーブル・型など)。アプリは使わないので動作には
	// 影響しない(開発中の機能のテーブル、消し忘れのテーブル)。既定では知らせるだけ。
	levelExtra
	// levelNameOnly は名前や並び順だけの違い(制約の名前、列の並び)。動作には影響しない。
	// -strict のときだけ表示して失敗にする。
	levelNameOnly
)

// finding は見つけた差1件。
type finding struct {
	Level level
	// Title は1行で言う差の内容(例: "テーブル user_acquisitions")。
	Title string
	// Detail は続けて出す行(両方の定義など)。
	Detail []string
}

// topLevelKinds は単独で存在する部品。この順に報告する。
var topLevelKinds = []string{kindExtension, kindType, kindTable, kindView, kindSequence, kindFunction}

var kindLabels = map[string]string{
	kindTable:      "テーブル",
	kindView:       "ビュー",
	kindSequence:   "シーケンス",
	kindType:       "型",
	kindFunction:   "関数",
	kindExtension:  "拡張",
	kindColumn:     "列",
	kindConstraint: "制約",
	kindIndex:      "索引",
	kindTrigger:    "トリガー",
}

// indexed は catalog を比べやすい形に並べ直したもの。
type indexed struct {
	// top は単独の部品。種類 → 名前 → 定義。
	top map[string]map[string]string
	// parts はテーブルに属する部品。種類 → テーブル名 → 部品(列は並び順)。
	parts map[string]map[string][]object
}

func indexCatalog(cat *catalog) *indexed {
	idx := &indexed{
		top:   map[string]map[string]string{},
		parts: map[string]map[string][]object{},
	}

	for _, kind := range topLevelKinds {
		idx.top[kind] = map[string]string{}
	}
	for _, kind := range []string{kindColumn, kindConstraint, kindIndex, kindTrigger} {
		idx.parts[kind] = map[string][]object{}
	}

	for _, o := range cat.Objects {
		if m, ok := idx.top[o.Kind]; ok {
			m[o.Name] = o.Def
			continue
		}
		if m, ok := idx.parts[o.Kind]; ok {
			m[o.Owner] = append(m[o.Owner], o)
		}
	}

	for _, columns := range idx.parts[kindColumn] {
		sort.SliceStable(columns, func(i, j int) bool { return columns[i].Pos < columns[j].Pos })
	}

	return idx
}

/*
 * compare は、db/schema.sql から作った構造(want)と、比べる相手の DB の構造(got)の差を返す。
 *
 * 返す順は、不足 → 相違 → 余分 → 名前だけの違い。それぞれの中は種類とテーブル名の順。
 * 失敗にするかどうかは呼ぶ側が決める(isFailure)。
 *
 * どちらかにしか無いテーブルは、テーブルの1件だけを報告し、その列・制約・索引は報告しない
 * (テーブルが無ければ中身が無いのは当たり前で、数十行の報告に本題が埋もれるため)。
 */
func compare(want, got *catalog) []finding {
	w, g := indexCatalog(want), indexCatalog(got)

	var findings []finding

	for _, kind := range topLevelKinds {
		label := kindLabels[kind]

		for _, name := range sortedKeys(w.top[kind]) {
			gotDef, ok := g.top[kind][name]
			if !ok {
				findings = append(findings, finding{Level: levelMissing, Title: fmt.Sprintf("%s %s", label, name)})
				continue
			}
			if wantDef := w.top[kind][name]; wantDef != gotDef {
				findings = append(findings, finding{
					Level:  levelDifferent,
					Title:  fmt.Sprintf("%s %s", label, name),
					Detail: bothDefs(wantDef, gotDef),
				})
			}
		}

		for _, name := range sortedKeys(g.top[kind]) {
			if _, ok := w.top[kind][name]; !ok {
				findings = append(findings, finding{Level: levelExtra, Title: fmt.Sprintf("%s %s", label, name)})
			}
		}
	}

	for _, table := range sortedKeys(w.top[kindTable]) {
		if _, ok := g.top[kindTable][table]; !ok {
			continue
		}

		findings = append(findings, compareColumns(table, w.parts[kindColumn][table], g.parts[kindColumn][table])...)
		findings = append(findings, compareConstraints(table, w.parts[kindConstraint][table], g.parts[kindConstraint][table])...)
		findings = append(findings, compareNamed(kindIndex, table, w.parts[kindIndex][table], g.parts[kindIndex][table])...)
		findings = append(findings, compareNamed(kindTrigger, table, w.parts[kindTrigger][table], g.parts[kindTrigger][table])...)
	}

	sort.SliceStable(findings, func(i, j int) bool { return findings[i].Level < findings[j].Level })

	return findings
}

// compareColumns は1つのテーブルの列を比べる。
func compareColumns(table string, want, got []object) []finding {
	var findings []finding

	gotDefs := map[string]string{}
	for _, o := range got {
		gotDefs[o.Name] = o.Def
	}
	wantDefs := map[string]string{}
	for _, o := range want {
		wantDefs[o.Name] = o.Def
	}

	sameNames := len(want) == len(got)

	for _, o := range want {
		gotDef, ok := gotDefs[o.Name]
		if !ok {
			sameNames = false
			findings = append(findings, finding{
				Level:  levelMissing,
				Title:  fmt.Sprintf("列 %s.%s", table, o.Name),
				Detail: []string{"schema.sql: " + o.Def},
			})
			continue
		}
		if o.Def != gotDef {
			findings = append(findings, finding{
				Level:  levelDifferent,
				Title:  fmt.Sprintf("列 %s.%s", table, o.Name),
				Detail: bothDefs(o.Def, gotDef),
			})
		}
	}

	for _, o := range got {
		if _, ok := wantDefs[o.Name]; !ok {
			sameNames = false
			findings = append(findings, finding{
				Level:  levelDifferent,
				Title:  fmt.Sprintf("列 %s.%s が DB にだけある", table, o.Name),
				Detail: []string{"DB:         " + o.Def},
			})
		}
	}

	// 並び順は、列の顔ぶれが同じときだけ比べる(列の過不足があれば並びがずれるのは当たり前のため)。
	// ALTER TABLE ADD COLUMN は末尾に足すので、あとから足した列は schema.sql と並びが違うのが普通。
	if sameNames {
		for i := range want {
			if want[i].Name != got[i].Name {
				findings = append(findings, finding{
					Level:  levelNameOnly,
					Title:  fmt.Sprintf("列の並び %s", table),
					Detail: bothDefs(joinNames(want), joinNames(got)),
				})
				break
			}
		}
	}

	return findings
}

/*
 * compareConstraints は1つのテーブルの制約を比べる。
 *
 * 突き合わせは名前ではなく定義で行う。名前を付けずに作った制約の名前は PostgreSQL が決めるので、
 * テーブルを作り替えた DB では名前だけが違うことがある(開発 DB の new_matches_record_id_fkey)。
 * 定義が同じなら働きは同じなので、名前の違いは levelNameOnly にとどめる。
 */
func compareConstraints(table string, want, got []object) []finding {
	var findings []finding

	wantNames, gotNames := namesByDef(want), namesByDef(got)

	for _, def := range sortedKeys(wantNames) {
		w, g := wantNames[def], gotNames[def]

		for i, name := range w {
			if i >= len(g) {
				findings = append(findings, finding{
					Level:  levelMissing,
					Title:  fmt.Sprintf("制約 %s: %s", table, def),
					Detail: []string{"schema.sql での名前: " + name},
				})
				continue
			}
			if name != g[i] {
				findings = append(findings, finding{
					Level:  levelNameOnly,
					Title:  fmt.Sprintf("制約の名前 %s: %s", table, def),
					Detail: bothDefs(name, g[i]),
				})
			}
		}
	}

	for _, def := range sortedKeys(gotNames) {
		g := gotNames[def]

		for i := len(wantNames[def]); i < len(g); i++ {
			findings = append(findings, finding{
				Level:  levelDifferent,
				Title:  fmt.Sprintf("制約 %s: %s が DB にだけある", table, def),
				Detail: []string{"DB での名前: " + g[i]},
			})
		}
	}

	return findings
}

// compareNamed は1つのテーブルの索引・トリガーを、名前で突き合わせて比べる。
// 索引は名前を付けて作る(CREATE INDEX idx_…)ので、名前が違えば別の索引として扱う。
func compareNamed(kind, table string, want, got []object) []finding {
	var findings []finding

	label := kindLabels[kind]

	wantDefs, gotDefs := map[string]string{}, map[string]string{}
	for _, o := range want {
		wantDefs[o.Name] = o.Def
	}
	for _, o := range got {
		gotDefs[o.Name] = o.Def
	}

	for _, name := range sortedKeys(wantDefs) {
		gotDef, ok := gotDefs[name]
		if !ok {
			findings = append(findings, finding{
				Level:  levelMissing,
				Title:  fmt.Sprintf("%s %s.%s", label, table, name),
				Detail: []string{"schema.sql: " + wantDefs[name]},
			})
			continue
		}
		if wantDefs[name] != gotDef {
			findings = append(findings, finding{
				Level:  levelDifferent,
				Title:  fmt.Sprintf("%s %s.%s", label, table, name),
				Detail: bothDefs(wantDefs[name], gotDef),
			})
		}
	}

	for _, name := range sortedKeys(gotDefs) {
		if _, ok := wantDefs[name]; !ok {
			findings = append(findings, finding{
				Level:  levelDifferent,
				Title:  fmt.Sprintf("%s %s.%s が DB にだけある", label, table, name),
				Detail: []string{"DB:         " + gotDefs[name]},
			})
		}
	}

	return findings
}

// isFailure は、その差を失敗(終了コード1)にするかを返す。
// 不足と相違はいつも失敗。余分と名前だけの違いは -strict のときだけ失敗にする。
func isFailure(f finding, strict bool) bool {
	switch f.Level {
	case levelMissing, levelDifferent:
		return true
	default:
		return strict
	}
}

// countByLevel は差を重さごとに数える。
func countByLevel(findings []finding) map[level]int {
	counts := map[level]int{}
	for _, f := range findings {
		counts[f.Level]++
	}

	return counts
}

// namesByDef は制約を定義ごとにまとめ、名前を並べて返す(同じ定義の制約が2つあっても数が合うように)。
func namesByDef(constraints []object) map[string][]string {
	names := map[string][]string{}
	for _, o := range constraints {
		names[o.Def] = append(names[o.Def], o.Name)
	}
	for _, n := range names {
		sort.Strings(n)
	}

	return names
}

func bothDefs(want, got string) []string {
	return []string{"schema.sql: " + want, "DB:         " + got}
}

func joinNames(objects []object) string {
	s := ""
	for i, o := range objects {
		if i > 0 {
			s += ", "
		}
		s += o.Name
	}

	return s
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	return keys
}

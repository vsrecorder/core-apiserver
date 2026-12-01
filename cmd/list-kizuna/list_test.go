package main

import (
	"bytes"
	"encoding/csv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/kizunatool"
)

func testExport() *kizunatool.Export {
	users := [][]*entity.KizunaDeckAggregate{
		{
			{
				DeckId:          "d_main",
				EventDayCount:   18,
				StageCounts:     map[entity.KizunaStageKind]int{entity.KizunaStageGymBattle: 20, entity.KizunaStageCityLeague: 4},
				MatchMemoCount:  14,
				MatchMemoLength: 560,
				DeckCodeCount:   13,
				EveCodeCount:    4,
				MatchCount:      24,
				Wins:            8,
			},
			{DeckId: "d_sub", EventDayCount: 3, StageCounts: map[entity.KizunaStageKind]int{entity.KizunaStageFreeform: 3}, DeckCodeCount: 1, MatchCount: 5, Wins: 4},
		},
		{
			{DeckId: "d_empty", StageCounts: map[entity.KizunaStageKind]int{}},
		},
	}

	e := &kizunatool.Export{
		FormatVersion: kizunatool.FormatVersion,
		ExportedAt:    time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC),
		Params:        entity.DefaultKizunaParams(),
	}
	for i, aggregates := range users {
		results := entity.CalculateKizuna(aggregates)
		u := &kizunatool.User{Id: []string{"u_a", "u_b"}[i]}
		for j, a := range aggregates {
			u.Decks = append(u.Decks, &kizunatool.Deck{
				Id:        a.DeckId,
				CreatedAt: time.Date(2026, 9, j+1, 0, 0, 0, 0, time.UTC),
				Archived:  a.DeckId == "d_sub",
				Aggregate: kizunatool.NewAggregate(a),
				Level:     results[j].Level,
				Metrics:   kizunatool.NewMetrics(results[j].Metrics),
			})
		}
		e.Users = append(e.Users, u)
	}
	return e
}

func ids(results []*kizunatool.Result) []string {
	ret := make([]string, 0, len(results))
	for _, r := range results {
		ret = append(ret, r.Deck.Id)
	}
	return ret
}

func noFilter() filter {
	return filter{tier: -1, maxLevel: -1, includeArchived: true}
}

func TestFilter(t *testing.T) {
	results := testExport().Stored()

	tests := map[string]struct {
		modify func(f *filter)
		want   []string
	}{
		"正常系_絞り込まない":   {func(f *filter) {}, []string{"d_main", "d_sub", "d_empty"}},
		"正常系_対戦数":      {func(f *filter) { f.minMatches = 9 }, []string{"d_main"}},
		"正常系_Lv.の範囲":   {func(f *filter) { f.minLevel = 1; f.maxLevel = 100 }, []string{"d_sub"}},
		"正常系_段階":       {func(f *filter) { f.tier = kizunatool.FindTier("深く信頼している") }, []string{"d_main"}},
		"正常系_アーカイブを除く": {func(f *filter) { f.includeArchived = false }, []string{"d_main", "d_empty"}},
		"正常系_ユーザー":     {func(f *filter) { f.user = "u_b" }, []string{"d_empty"}},
		"正常系_該当なし":     {func(f *filter) { f.user = "u_none" }, []string{}},
		"正常系_Lv.の上限":   {func(f *filter) { f.maxLevel = 0 }, []string{"d_empty"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := noFilter()
			tt.modify(&f)
			require.Equal(t, tt.want, ids(f.apply(results)))
		})
	}
}

// 満点の合計が 255 を超える調整値では Lv.が 255 を超えうる。既定ではそれも一覧に出す。
func TestFilterOver255(t *testing.T) {
	results := testExport().Stored()
	results[0].Kizuna.Level = 258

	require.Equal(t, []string{"d_main", "d_sub", "d_empty"}, ids(noFilter().apply(results)))

	f := noFilter()
	f.tier = kizunatool.FindTier("最高の相棒")
	require.Equal(t, []string{"d_main"}, ids(f.apply(results)))
}

func TestSort(t *testing.T) {
	results := testExport().Stored()

	tests := map[string]struct {
		key  string
		asc  bool
		want []string
	}{
		"正常系_Lv.の高い順":       {"level", false, []string{"d_main", "d_sub", "d_empty"}},
		"正常系_Lv.の低い順":       {"level", true, []string{"d_empty", "d_sub", "d_main"}},
		"正常系_勝率の高い順":        {"winrate", false, []string{"d_sub", "d_main", "d_empty"}},
		"正常系_指標の点で並べる":      {"narrative", false, []string{"d_main", "d_sub", "d_empty"}},
		"正常系_同行日数の指標":       {"days_metric", false, []string{"d_main", "d_sub", "d_empty"}},
		"正常系_登録の新しい順":       {"created", false, []string{"d_sub", "d_main", "d_empty"}},
		"正常系_同じ値はユーザー・デッキ順": {"memo", true, []string{"d_sub", "d_empty", "d_main"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			less, err := sortFunc(tt.key)
			require.NoError(t, err)
			sorted := append([]*kizunatool.Result{}, results...)
			sortResults(sorted, less, tt.asc)
			require.Equal(t, tt.want, ids(sorted))
		})
	}

	t.Run("異常系_知らないキー", func(t *testing.T) {
		_, err := sortFunc("love")
		require.Error(t, err)
	})
}

func TestWriteTable(t *testing.T) {
	e := testExport()
	results := e.Stored()

	var buf bytes.Buffer
	writeSummary(&buf, e, results, "書き出し時（本番）の値")
	writeTable(&buf, results, 2)
	out := buf.String()

	require.Contains(t, out, "該当 3 デッキ（2 人）／全 3 デッキ（2 人）")
	require.Contains(t, out, "d_main")
	require.Contains(t, out, "… ほか 1 デッキ")
	require.Contains(t, out, "(アーカイブ)")
	require.Contains(t, out, "シティ", "最高の舞台")
	require.Contains(t, out, "語り", "指標の列見出し")

	buf.Reset()
	writeTable(&buf, nil, 0)
	require.Contains(t, buf.String(), "該当するデッキはありません")
}

func TestWriteCSV(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, writeCSV(&buf, testExport().Stored(), 0))

	records, err := csv.NewReader(&buf).ReadAll()
	require.NoError(t, err)
	require.Len(t, records, 4)
	require.Contains(t, records[0], "stage_city_league")
	require.Contains(t, records[0], "narrative_points")
	for _, r := range records[1:] {
		require.Equal(t, len(records[0]), len(r))
	}
}

func TestWriteDeckDetail(t *testing.T) {
	results := testExport().Stored()

	var buf bytes.Buffer
	require.True(t, writeDeckDetail(&buf, results, "d_main", "書き出し時（本番）の値"))
	out := buf.String()
	require.Contains(t, out, "デッキ d_main（ユーザー u_a）")
	require.Contains(t, out, "対戦 24 戦（8 勝、勝率 33%）")
	require.Contains(t, out, "シティ 4")
	require.Contains(t, out, "逆境ロイヤルティ")
	require.Contains(t, out, "d_sub", "同じユーザーの他のデッキも出す")
	require.NotContains(t, out, "d_empty", "他のユーザーのデッキは出さない")

	require.False(t, writeDeckDetail(&buf, results, "d_none", ""))
}

package main

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/kizunatool"
)

// testExport は本番と同じ手順（CalculateKizuna）で書き出し時の値を入れたファイルの中身を作る。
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
			// 8戦・1日だけなので「出会ったばかり」に留められている
			{
				DeckId:        "d_gated",
				EventDayCount: 1,
				StageCounts:   map[entity.KizunaStageKind]int{entity.KizunaStageCityLeague: 6, entity.KizunaStageGymBattle: 20},
				DeckCodeCount: 13,
				EveCodeCount:  4,
				MatchCount:    8,
				Wins:          4,
			},
		},
		{
			{DeckId: "d_empty", StageCounts: map[entity.KizunaStageKind]int{}},
		},
	}

	e := &kizunatool.Export{
		FormatVersion: kizunatool.FormatVersion,
		ExportedAt:    time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC),
		Revision:      "abc123",
		Params:        entity.DefaultKizunaParams(),
	}
	for i, aggregates := range users {
		results := entity.CalculateKizuna(aggregates)
		u := &kizunatool.User{Id: []string{"u_a", "u_b"}[i]}
		for j, a := range aggregates {
			u.Decks = append(u.Decks, &kizunatool.Deck{
				Id:        a.DeckId,
				CreatedAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
				Aggregate: kizunatool.NewAggregate(a),
				Level:     results[j].Level,
				Metrics:   kizunatool.NewMetrics(results[j].Metrics),
			})
		}
		e.Users = append(e.Users, u)
	}
	return e
}

func TestComparison(t *testing.T) {
	t.Run("正常系_同じ調整値なら何も変わらない", func(t *testing.T) {
		c := newComparison(testExport(), entity.DefaultKizunaParams(), entity.DefaultKizunaParams(), 0)
		require.Equal(t, 0, c.storedMismatches)
		require.Len(t, c.pairs, 3)
		for _, p := range c.pairs {
			require.Equal(t, 0, p.delta())
		}

		var buf bytes.Buffer
		c.writeReport(&buf, 5)
		out := buf.String()
		require.Contains(t, out, "全 3 デッキが一致")
		require.Contains(t, out, "差分なし")
		require.Contains(t, out, "満点の合計: 255 → 255\n")
		require.Contains(t, out, "変わらない 3 (100.0%)")
	})

	t.Run("正常系_最低対戦数を下げると留められていたデッキが上がる", func(t *testing.T) {
		candidate := entity.DefaultKizunaParams()
		candidate.MinMatchesToEscape = 5

		c := newComparison(testExport(), entity.DefaultKizunaParams(), candidate, 0)

		var gated pair
		for _, p := range c.pairs {
			if p.base.Deck.Id == "d_gated" {
				gated = p
			}
		}
		require.Equal(t, 49, gated.base.Kizuna.Level)
		require.Greater(t, gated.delta(), 0)

		var buf bytes.Buffer
		c.writeReport(&buf, 5)
		out := buf.String()
		require.Contains(t, out, "min_matches_to_escape: 9 → 5")
		require.Contains(t, out, "== 大きく上がったデッキ（上位 5） ==")
		require.Contains(t, out, "d_gated")
	})

	t.Run("正常系_対戦数で絞り込める", func(t *testing.T) {
		c := newComparison(testExport(), entity.DefaultKizunaParams(), entity.DefaultKizunaParams(), 9)
		require.Len(t, c.pairs, 1)
		require.Equal(t, "d_main", c.pairs[0].base.Deck.Id)
	})

	t.Run("正常系_対象が無くても落ちない", func(t *testing.T) {
		c := newComparison(testExport(), entity.DefaultKizunaParams(), entity.DefaultKizunaParams(), 1000)
		var buf bytes.Buffer
		c.writeReport(&buf, 5)
		require.Contains(t, buf.String(), "対象のデッキがありません")
	})

	t.Run("正常系_書き出し時の値と食い違えば警告する", func(t *testing.T) {
		e := testExport()
		// 本番が別の算出だった、という状況を作る
		e.Users[0].Decks[0].Level++

		c := newComparison(e, entity.DefaultKizunaParams(), entity.DefaultKizunaParams(), 0)
		require.Equal(t, 1, c.storedMismatches)

		var buf bytes.Buffer
		c.writeReport(&buf, 5)
		require.Contains(t, buf.String(), "警告: 手元の既定値で計算し直すと、1 / 3 デッキ")
	})

	t.Run("正常系_満点の合計が255からずれたら知らせる", func(t *testing.T) {
		candidate := entity.DefaultKizunaParams()
		candidate.Weights[entity.KizunaMetricLoyalty] = 25
		candidate.Weights[entity.KizunaMetricNarrative] = 5

		c := newComparison(testExport(), entity.DefaultKizunaParams(), candidate, 0)
		var buf bytes.Buffer
		c.writeReport(&buf, 5)
		require.Contains(t, buf.String(), "満点の合計: 255 → 256  ※")
	})
}

func TestTopStageChange(t *testing.T) {
	// d_main はジムバトルとシティリーグ。シティの格をジムより下げると、最高の舞台が入れ替わる
	candidate := entity.DefaultKizunaParams()
	candidate.StageScores[entity.KizunaStageCityLeague] = 0.1

	c := newComparison(testExport(), entity.DefaultKizunaParams(), candidate, 0)
	require.Equal(t, "シティ→ジム", topStageChange(c.pairs[0]))

	same := newComparison(testExport(), entity.DefaultKizunaParams(), entity.DefaultKizunaParams(), 0)
	require.Equal(t, "シティ", topStageChange(same.pairs[0]))
	require.Equal(t, "-", topStageChange(same.pairs[2]), "記録が無いデッキ")
}

func TestParamsDiff(t *testing.T) {
	a := entity.DefaultKizunaParams()
	b := entity.DefaultKizunaParams()
	require.Empty(t, paramsDiff(a, b))

	b.Weights[entity.KizunaMetricCare] = 20
	b.StageScores[entity.KizunaStageGymBattle] = 0.35
	b.DaysSaturation = 45
	delete(b.StageScores, entity.KizunaStageClassroom)

	require.Equal(t, []string{
		"  days_saturation: 30 → 45",
		"  stage_scores.classroom: 0.2 → (なし)",
		"  stage_scores.gym_battle: 0.3 → 0.35",
		"  weights.care: 15 → 20",
	}, paramsDiff(a, b))
}

func TestWriteCSV(t *testing.T) {
	candidate := entity.DefaultKizunaParams()
	candidate.MinMatchesToEscape = 5
	c := newComparison(testExport(), entity.DefaultKizunaParams(), candidate, 0)

	var buf bytes.Buffer
	require.NoError(t, c.writeCSV(&buf))

	records, err := csv.NewReader(&buf).ReadAll()
	require.NoError(t, err)
	require.Len(t, records, 4, "見出し + 3デッキ")
	require.Equal(t, "user_id", records[0][0])
	require.Contains(t, records[0], "candidate_narrative")
	require.Equal(t, len(records[0]), len(records[1]))
	require.Equal(t, "d_gated", records[2][1])
	require.Equal(t, "49", records[2][11])
}

func TestWriteParamsJSON(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, writeParamsJSON(&buf, entity.DefaultKizunaParams()))

	// 雛形として出した JSON をそのまま読み直せること
	params, err := entity.ParseKizunaParams(buf.Bytes())
	require.NoError(t, err)
	require.Equal(t, entity.DefaultKizunaParams(), params)
	require.True(t, strings.Contains(buf.String(), "\n  \"weights\""), "人が編集するので字下げする")
}

func TestPercentile(t *testing.T) {
	values := []int{-5, 0, 1, 2, 10}
	require.Equal(t, -5, percentile(values, 0))
	require.Equal(t, 1, percentile(values, 0.5))
	require.Equal(t, 10, percentile(values, 1))
	require.Equal(t, 7, percentile([]int{7}, 0.9))
}

package entity

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

/*
 * きずなLv.の算出は webapp/src/app/utils/kizuna.ts のリファレンス実装からの移植である。
 * 期待値は、同じ入力をリファレンス実装に通して得た出力をそのまま置いている。
 * 式を変更するときは、必ず両方を同時に更新して値が一致することを確かめること
 * （webapp 側は /kizuna の試算シミュレーターが使っている）。
 */

func TestCalculateKizuna(t *testing.T) {
	tests := map[string]struct {
		aggregates []*KizunaDeckAggregate
		// deckId → 期待するきずなLv.
		wantLevels map[string]int
		// deckId → 指標ごとの獲得点
		wantPoints map[string]map[KizunaMetricKey]int
	}{
		// 6戦・1日だけ（大会1回ぶん）なので、他指標が積み上がっても「出会ったばかり」(49)に留まる
		// （9戦に満たず、2日以上かつ3戦以上でもない）。
		// 内訳は 49 に按分し直される（合計＝きずなLv.）。ガードが無ければ 53 だった。
		"ジムバトルだけの初心者_9戦未満で1日だけなら出会ったばかりに留まる": {
			aggregates: []*KizunaDeckAggregate{
				{
					DeckId:        "d1",
					EventDayCount: 1,
					MatchDayCount: 1,
					StageCounts:   map[KizunaStageKind]int{KizunaStageGymBattle: 6},
					DeckCodeCount: 1,
					MatchCount:    6,
					Wins:          3,
				},
			},
			wantLevels: map[string]int{"d1": 49},
			wantPoints: map[string]map[KizunaMetricKey]int{
				"d1": {
					KizunaMetricLoyalty:   15,
					KizunaMetricDevotion:  22,
					KizunaMetricCare:      0,
					KizunaMetricDays:      6,
					KizunaMetricTrust:     6,
					KizunaMetricNarrative: 0,
				},
			},
		},
		// 6戦でも6日に分けて連れて行っているので、日数の道（2日以上かつ3戦以上）で
		// 「出会ったばかり」を抜け出す。2026-12-01 までの算出では 49 に留められていた。
		"ジムバトルだけの初心者_9戦未満でも2日以上かつ3戦以上なら抜け出す": {
			aggregates: []*KizunaDeckAggregate{
				{
					DeckId:        "d1",
					EventDayCount: 6,
					MatchDayCount: 6,
					StageCounts:   map[KizunaStageKind]int{KizunaStageGymBattle: 6},
					DeckCodeCount: 1,
					MatchCount:    6,
					Wins:          3,
				},
			},
			wantLevels: map[string]int{"d1": 67},
			wantPoints: map[string]map[KizunaMetricKey]int{
				"d1": {
					KizunaMetricLoyalty:   16,
					KizunaMetricDevotion:  24,
					KizunaMetricCare:      0,
					KizunaMetricDays:      21,
					KizunaMetricTrust:     6,
					KizunaMetricNarrative: 0,
				},
			},
		},
		"勝てないのに握り続けた1デッキ": {
			aggregates: []*KizunaDeckAggregate{
				{
					DeckId:        "d1",
					EventDayCount: 18,
					StageCounts: map[KizunaStageKind]int{
						KizunaStageGymBattle:  20,
						KizunaStageCityLeague: 4,
					},
					MatchMemoCount:  14,
					MatchMemoLength: 14 * 40,
					DeckCodeCount:   13,
					EveCodeCount:    4,
					MatchCount:      24,
					Wins:            8,
				},
			},
			wantLevels: map[string]int{"d1": 178},
			wantPoints: map[string]map[KizunaMetricKey]int{
				"d1": {
					KizunaMetricLoyalty:   49,
					KizunaMetricDevotion:  24,
					KizunaMetricCare:      34,
					KizunaMetricDays:      32,
					KizunaMetricTrust:     25,
					KizunaMetricNarrative: 14,
				},
			},
		},
		"主力とサブの2デッキ": {
			aggregates: []*KizunaDeckAggregate{
				{
					DeckId:        "d1",
					EventDayCount: 18,
					StageCounts: map[KizunaStageKind]int{
						KizunaStageGymBattle:  20,
						KizunaStageCityLeague: 4,
					},
					MatchMemoCount:  14,
					MatchMemoLength: 14 * 40,
					DeckCodeCount:   13,
					EveCodeCount:    4,
					MatchCount:      24,
					Wins:            8,
				},
				{
					DeckId:        "d2",
					EventDayCount: 5,
					StageCounts:   map[KizunaStageKind]int{KizunaStageGymBattle: 5},
					DeckCodeCount: 1,
					MatchCount:    10,
					Wins:          7,
				},
			},
			// サブを持つと一途度が下がる（24→19）一方、
			// 勝率の高いサブが基準になるため逆境ロイヤルティは上がる（49→54）
			wantLevels: map[string]int{"d1": 178, "d2": 45},
			wantPoints: map[string]map[KizunaMetricKey]int{
				"d1": {
					KizunaMetricLoyalty:   54,
					KizunaMetricDevotion:  19,
					KizunaMetricCare:      34,
					KizunaMetricDays:      32,
					KizunaMetricTrust:     25,
					KizunaMetricNarrative: 14,
				},
				"d2": {
					KizunaMetricLoyalty:   20,
					KizunaMetricDevotion:  0,
					KizunaMetricCare:      0,
					KizunaMetricDays:      19,
					KizunaMetricTrust:     6,
					KizunaMetricNarrative: 0,
				},
			},
		},
		"登録しただけで記録が無いデッキ": {
			aggregates: []*KizunaDeckAggregate{
				{DeckId: "d1", DeckCodeCount: 1},
			},
			wantLevels: map[string]int{"d1": 0},
			wantPoints: map[string]map[KizunaMetricKey]int{
				"d1": {
					KizunaMetricLoyalty:   0,
					KizunaMetricDevotion:  0,
					KizunaMetricCare:      0,
					KizunaMetricDays:      0,
					KizunaMetricTrust:     0,
					KizunaMetricNarrative: 0,
				},
			},
		},
		"大型大会まで連れて行った主力": {
			aggregates: []*KizunaDeckAggregate{
				{
					DeckId:        "d1",
					EventDayCount: 30,
					StageCounts: map[KizunaStageKind]int{
						KizunaStageOfficialLarge: 2,
						KizunaStageCityLeague:    6,
						KizunaStageGymBattle:     30,
					},
					MatchMemoCount:  38,
					MatchMemoLength: 38 * 150,
					DeckCodeCount:   20,
					EveCodeCount:    15,
					MatchCount:      60,
					Wins:            20,
				},
				{
					DeckId:        "d2",
					EventDayCount: 8,
					StageCounts:   map[KizunaStageKind]int{KizunaStageGymBattle: 8},
					DeckCodeCount: 2,
					MatchCount:    20,
					Wins:          14,
				},
			},
			// 語り度は対戦メモ基準。38対戦にメモ、対戦は60なので記入率63%（記録38件基準の
			// 100%ではない）。narrative 31→20、レベル 227→216 になる。
			wantLevels: map[string]int{"d1": 216, "d2": 64},
			wantPoints: map[string]map[KizunaMetricKey]int{
				"d1": {
					KizunaMetricLoyalty:   62,
					KizunaMetricDevotion:  24,
					KizunaMetricCare:      42,
					KizunaMetricDays:      37,
					KizunaMetricTrust:     31,
					KizunaMetricNarrative: 20,
				},
				"d2": {
					KizunaMetricLoyalty:   25,
					KizunaMetricDevotion:  0,
					KizunaMetricCare:      9,
					KizunaMetricDays:      24,
					KizunaMetricTrust:     6,
					KizunaMetricNarrative: 0,
				},
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			decks := CalculateKizuna(tt.aggregates)
			require.Len(t, decks, len(tt.aggregates))

			for _, deck := range decks {
				require.Equal(t, tt.wantLevels[deck.DeckId], deck.Level, "deckId=%s のきずなLv.", deck.DeckId)

				sum := 0
				for _, m := range deck.Metrics {
					require.Equal(t, tt.wantPoints[deck.DeckId][m.Key], m.Points, "deckId=%s の指標=%s", deck.DeckId, m.Key)
					sum += m.Points
				}
				// 内訳の合計が、そのままきずなLv.になっていること
				require.Equal(t, deck.Level, sum, "deckId=%s の内訳合計", deck.DeckId)
			}
		})
	}
}

// 満点の配分が255ちょうどになること。ここが崩れると最高段階「最高の相棒」に到達できなくなる。
func TestCalculateKizunaMaxPointsSumsTo255(t *testing.T) {
	decks := CalculateKizuna([]*KizunaDeckAggregate{{DeckId: "d1"}})
	require.Len(t, decks, 1)

	sum := 0
	for _, m := range decks[0].Metrics {
		sum += m.MaxPoints
	}
	require.Equal(t, KizunaMaxLevel, sum)
}

// 対戦のある日が1日だけで9戦に満たないデッキは、他指標が高くても「出会ったばかり」(49以下)に留まる。
// 9戦に達すると（対戦数の道で）ガードが外れ、49を超えられる。
// 2日以上かつ3戦以上で抜け出す日数の道は TestCalculateKizunaEscapeByDays で確かめる。
func TestCalculateKizunaMinMatchesGate(t *testing.T) {
	// 対戦数に依らない指標（手入れ度・託し度）を高く積んだデッキ。
	// これだけで 49 を大きく超えるので、対戦数の閾値だけを検証できる。
	// 記録のある日は1日にして、日数の道（2日以上かつ3戦以上）を通らないようにする。
	build := func(matches int) []*KizunaDeckAggregate {
		return []*KizunaDeckAggregate{
			{
				DeckId:        "d1",
				EventDayCount: 1,
				StageCounts: map[KizunaStageKind]int{
					KizunaStageCityLeague: 6,
					KizunaStageGymBattle:  20,
				},
				DeckCodeCount: 13,
				EveCodeCount:  4,
				MatchCount:    matches,
				Wins:          matches / 2,
			},
		}
	}

	// 8戦：ガードが効き、ちょうど 49 に抑えられる。内訳の合計も 49 のまま。
	gated := CalculateKizuna(build(8))
	require.Equal(t, kizunaMeetingLevelMax, gated[0].Level)
	sum := 0
	for _, m := range gated[0].Metrics {
		sum += m.Points
	}
	require.Equal(t, gated[0].Level, sum, "ガード後も内訳の合計＝きずなLv.")

	// 9戦：ガードが外れ、49 を超える。
	escaped := CalculateKizuna(build(9))
	require.Greater(t, escaped[0].Level, kizunaMeetingLevelMax)
}

// 勝率はきずなLv.に加点されない。それどころか、負けているほど逆境ロイヤルティは上がる。
func TestCalculateKizunaRewardsLosing(t *testing.T) {
	base := func(wins int) []*KizunaDeckAggregate {
		return []*KizunaDeckAggregate{
			{
				DeckId:        "d1",
				EventDayCount: 20,
				StageCounts:   map[KizunaStageKind]int{KizunaStageGymBattle: 40},
				DeckCodeCount: 5,
				MatchCount:    40,
				Wins:          wins,
			},
			// 基準になる「ほかのデッキの勝率」を五分に固定する
			{
				DeckId:        "d2",
				EventDayCount: 5,
				StageCounts:   map[KizunaStageKind]int{KizunaStageGymBattle: 10},
				DeckCodeCount: 1,
				MatchCount:    10,
				Wins:          5,
			},
		}
	}

	loser := CalculateKizuna(base(10))  // 勝率25%
	winner := CalculateKizuna(base(30)) // 勝率75%

	require.Greater(t, loser[0].Level, winner[0].Level, "勝てないほうがきずなLv.は高くなる")
}

// 調整値を差し替えられるようにしても、既定値での結果は CalculateKizuna と同じであること。
// 本番の算出（CalculateKizuna）と調整用ツール（CalculateKizunaWithParams）の結果がずれると、
// ツールで試した結果が本番に出したときの結果と一致しなくなる。
func TestCalculateKizunaWithDefaultParams(t *testing.T) {
	aggregates := []*KizunaDeckAggregate{
		{
			DeckId:          "d1",
			EventDayCount:   18,
			StageCounts:     map[KizunaStageKind]int{KizunaStageGymBattle: 20, KizunaStageCityLeague: 4},
			MatchMemoCount:  14,
			MatchMemoLength: 560,
			DeckCodeCount:   13,
			EveCodeCount:    4,
			MatchCount:      24,
			Wins:            8,
		},
		{DeckId: "d2", EventDayCount: 3, StageCounts: map[KizunaStageKind]int{KizunaStageFreeform: 3}, DeckCodeCount: 1, MatchCount: 5, Wins: 4},
		{DeckId: "d3"},
	}

	params := DefaultKizunaParams()
	require.NoError(t, params.Validate())
	require.Equal(t, KizunaMaxLevel, params.MaxPointsTotal())
	require.Equal(t, CalculateKizuna(aggregates), CalculateKizunaWithParams(aggregates, params))
}

// 調整値を変えると結果が変わること（差し替えが実際に効いていること）。
func TestCalculateKizunaWithParams(t *testing.T) {
	// 8戦・1日だけ：既定では「出会ったばかり」に留められる
	aggregates := []*KizunaDeckAggregate{
		{
			DeckId:        "d1",
			EventDayCount: 1,
			StageCounts:   map[KizunaStageKind]int{KizunaStageCityLeague: 6, KizunaStageGymBattle: 20},
			DeckCodeCount: 13,
			EveCodeCount:  4,
			MatchCount:    8,
			Wins:          4,
		},
	}

	t.Run("正常系_最低対戦数を0にすると出会ったばかりの上限が外れる", func(t *testing.T) {
		params := DefaultKizunaParams()
		params.MinMatchesToEscape = 0

		require.Equal(t, kizunaMeetingLevelMax, CalculateKizuna(aggregates)[0].Level)
		require.Greater(t, CalculateKizunaWithParams(aggregates, params)[0].Level, kizunaMeetingLevelMax)
	})

	t.Run("正常系_舞台の格を下げると託し度が下がる", func(t *testing.T) {
		params := DefaultKizunaParams()
		params.MinMatchesToEscape = 0
		params.StageScores[KizunaStageCityLeague] = 0.3

		base := DefaultKizunaParams()
		base.MinMatchesToEscape = 0

		trustOf := func(deck *KizunaDeck) float64 {
			for _, m := range deck.Metrics {
				if m.Key == KizunaMetricTrust {
					return m.Value
				}
			}
			return -1
		}
		require.Less(t,
			trustOf(CalculateKizunaWithParams(aggregates, params)[0]),
			trustOf(CalculateKizunaWithParams(aggregates, base)[0]))
	})

	t.Run("正常系_DefaultKizunaParamsは呼ぶたびに別のマップを返す", func(t *testing.T) {
		params := DefaultKizunaParams()
		params.Weights[KizunaMetricLoyalty] = 99
		params.StageScores[KizunaStageCityLeague] = 0

		require.Equal(t, 20, DefaultKizunaParams().Weights[KizunaMetricLoyalty])
		require.Equal(t, 0.85, KizunaStageScore(KizunaStageCityLeague))
	})
}

// 日数の道：記録のある日と対戦数の両方を満たせば、9戦未満でも「出会ったばかり」を抜け出せる。
func TestCalculateKizunaEscapeByDays(t *testing.T) {
	// 対戦数に依らない指標を高く積んだ、6戦のデッキ（既定では 49 に留められる）
	build := func(days, matches int) []*KizunaDeckAggregate {
		return []*KizunaDeckAggregate{
			{
				DeckId:        "d1",
				EventDayCount: days,
				MatchDayCount: days,
				StageCounts:   map[KizunaStageKind]int{KizunaStageCityLeague: 1, KizunaStageGymBattle: days},
				DeckCodeCount: 6,
				EveCodeCount:  2,
				MatchCount:    matches,
				Wins:          matches / 2,
			},
		}
	}

	daysRoute := DefaultKizunaParams()
	daysRoute.EscapeMinDays = 2
	daysRoute.EscapeMinMatchesWithDays = 5

	noDaysRoute := DefaultKizunaParams()
	noDaysRoute.EscapeMinDays = 0

	tests := map[string]struct {
		days, matches int
		params        *KizunaParams
		wantGated     bool
	}{
		"正常系_既定は2日以上かつ3戦以上で抜け出す":      {days: 2, matches: 3, params: DefaultKizunaParams(), wantGated: false},
		"正常系_既定でも1日だけなら8戦まで留まる":       {days: 1, matches: 8, params: DefaultKizunaParams(), wantGated: true},
		"正常系_既定でも2日あって2戦なら留まる":        {days: 2, matches: 2, params: DefaultKizunaParams(), wantGated: true},
		"正常系_日数の道を使わない設定なら日数があっても留まる": {days: 5, matches: 6, params: noDaysRoute, wantGated: true},
		"正常系_2日以上かつ5戦以上なら抜け出す":        {days: 2, matches: 5, params: daysRoute, wantGated: false},
		"正常系_1日だけなら対戦が多くても日数の道は使えない":  {days: 1, matches: 8, params: daysRoute, wantGated: true},
		"正常系_日数が足りても対戦が足りなければ留まる":     {days: 4, matches: 4, params: daysRoute, wantGated: true},
		"正常系_対戦数の道は日数の道と関係なく効く":       {days: 1, matches: 9, params: daysRoute, wantGated: false},
	}
	t.Run("正常系_記録が2日あっても対戦のある日が1日なら日数の道は使えない", func(t *testing.T) {
		aggregates := build(2, 3)
		aggregates[0].MatchDayCount = 1
		require.Equal(t, kizunaMeetingLevelMax, CalculateKizuna(aggregates)[0].Level)

		aggregates[0].MatchDayCount = 2
		require.Greater(t, CalculateKizuna(aggregates)[0].Level, kizunaMeetingLevelMax)
	})

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			level := CalculateKizunaWithParams(build(tt.days, tt.matches), tt.params)[0].Level
			if tt.wantGated {
				require.Equal(t, kizunaMeetingLevelMax, level)
			} else {
				require.Greater(t, level, kizunaMeetingLevelMax)
			}
		})
	}
}

func TestParseKizunaParams(t *testing.T) {
	t.Run("正常系_書いた項目だけが上書きされる", func(t *testing.T) {
		params, err := ParseKizunaParams([]byte(`{
			"weights": {"loyalty": 25},
			"stage_scores": {"city_league": 0.9, "2": 0.8},
			"days_saturation": 45,
			"min_matches_to_escape": 5
		}`))
		require.NoError(t, err)

		want := DefaultKizunaParams()
		want.Weights[KizunaMetricLoyalty] = 25
		// 名前と数値は同じ分類を指す。後に書いたほうが残る
		want.StageScores[KizunaStageCityLeague] = 0.8
		want.DaysSaturation = 45
		want.MinMatchesToEscape = 5
		require.Equal(t, want, params)
	})

	t.Run("正常系_後ろの空白・改行は許す", func(t *testing.T) {
		params, err := ParseKizunaParams([]byte("{\"days_saturation\": 45}\n\n  "))
		require.NoError(t, err)
		require.Equal(t, 45.0, params.DaysSaturation)
	})

	t.Run("正常系_空のJSONは既定値", func(t *testing.T) {
		params, err := ParseKizunaParams([]byte(`{}`))
		require.NoError(t, err)
		require.Equal(t, DefaultKizunaParams(), params)
	})

	t.Run("正常系_既定値をJSONにして読み直すと元に戻る", func(t *testing.T) {
		data, err := json.Marshal(DefaultKizunaParams())
		require.NoError(t, err)
		require.Contains(t, string(data), `"city_league":0.85`)

		params, err := ParseKizunaParams(data)
		require.NoError(t, err)
		require.Equal(t, DefaultKizunaParams(), params)
	})

	errorCases := map[string]string{
		"異常系_知らない項目":            `{"days_saturaton": 45}`,
		"異常系_知らない指標":            `{"weights": {"love": 10}}`,
		"異常系_知らない舞台":            `{"stage_scores": {"world_championship": 1}}`,
		"異常系_飽和値が0":             `{"days_saturation": 0}`,
		"異常系_割合が1を超える":          `{"care_eve_ratio": 1.5}`,
		"異常系_重みが負":              `{"weights": {"loyalty": -1}}`,
		"異常系_重みの合計が0":           `{"weights": {"loyalty": 0, "devotion": 0, "care": 0, "days": 0, "trust": 0, "narrative": 0}}`,
		"異常系_舞台の格が範囲外":          `{"stage_scores": {"gym_battle": 1.2}}`,
		"異常系_出会ったばかりの上限が範囲外":    `{"meeting_level_max": 300}`,
		"異常系_日数の境目が負":           `{"escape_min_days": -1}`,
		"異常系_日数の道の対戦数が負":        `{"escape_min_matches_with_days": -1}`,
		"異常系_日数の道を使うのに対戦数の条件が0": `{"escape_min_matches_with_days": 0}`,
		"異常系_JSONではない":          `weights=1`,
		"異常系_SQLが返さない分類の番号":     `{"stage_scores": {"5": 0.5}}`,
		"異常系_JSONが2つ続く":         `{"days_saturation": 45}` + "\n" + `{"min_matches_to_escape": 5}`,
		"異常系_後ろに余計な文字":          `{"days_saturation": 45} x`,
	}
	for name, input := range errorCases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseKizunaParams([]byte(input))
			require.Error(t, err)
		})
	}
}

func TestKizunaStageKindText(t *testing.T) {
	require.Equal(t, "city_league", KizunaStageCityLeague.String())
	require.Equal(t, "5", KizunaStageKind(5).String())

	var k KizunaStageKind
	require.NoError(t, k.UnmarshalText([]byte("tonamel")))
	require.Equal(t, KizunaStageTonamel, k)
	require.NoError(t, k.UnmarshalText([]byte("5")))
	require.Equal(t, KizunaStageKind(5), k)
	require.Error(t, k.UnmarshalText([]byte("worlds")))
}

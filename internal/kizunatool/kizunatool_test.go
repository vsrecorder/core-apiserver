package kizunatool

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// testExport は2人ぶんの書き出しファイルの中身を、本番と同じ手順（CalculateKizuna）で作る。
func testExport(t *testing.T) *Export {
	t.Helper()

	users := map[string][]*entity.KizunaDeckAggregate{
		"u_1": {
			{
				DeckId:          "d_1",
				EventDayCount:   18,
				StageCounts:     map[entity.KizunaStageKind]int{entity.KizunaStageGymBattle: 20, entity.KizunaStageCityLeague: 4},
				MatchMemoCount:  14,
				MatchMemoLength: 560,
				DeckCodeCount:   13,
				EveCodeCount:    4,
				MatchCount:      24,
				Wins:            8,
			},
			{DeckId: "d_2", EventDayCount: 2, StageCounts: map[entity.KizunaStageKind]int{entity.KizunaStageFreeform: 3}, DeckCodeCount: 1, MatchCount: 5, Wins: 4},
		},
		"u_2": {
			{DeckId: "d_3", StageCounts: map[entity.KizunaStageKind]int{}},
		},
	}

	e := &Export{
		FormatVersion: FormatVersion,
		ExportedAt:    time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC),
		Params:        entity.DefaultKizunaParams(),
	}
	for _, userId := range []string{"u_1", "u_2"} {
		aggregates := users[userId]
		results := entity.CalculateKizuna(aggregates)
		u := &User{Id: userId}
		for i, a := range aggregates {
			u.Decks = append(u.Decks, &Deck{
				Id:        a.DeckId,
				CreatedAt: time.Date(2026, 9, i+1, 0, 0, 0, 0, time.UTC),
				Sprites:   []Sprite{{Id: "0006", Position: 1}},
				Aggregate: NewAggregate(a),
				Level:     results[i].Level,
				Metrics:   NewMetrics(results[i].Metrics),
			})
		}
		e.Users = append(e.Users, u)
	}
	return e
}

func TestWriteReadFile(t *testing.T) {
	for _, name := range []string{"kizuna.json", "kizuna.json.gz"} {
		t.Run("正常系_"+name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), name)
			want := testExport(t)

			require.NoError(t, WriteFile(path, want))

			// 本番のデータから作るファイルなので、持ち主だけが読めること
			info, err := os.Stat(path)
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0o600), info.Mode().Perm())

			got, err := ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, want, got)

			// 一時ファイルが残っていないこと
			entries, err := os.ReadDir(filepath.Dir(path))
			require.NoError(t, err)
			require.Len(t, entries, 1)
		})
	}

	t.Run("正常系_gzは圧縮されている", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, WriteFile(filepath.Join(dir, "a.json.gz"), testExport(t)))
		data, err := os.ReadFile(filepath.Join(dir, "a.json.gz"))
		require.NoError(t, err)
		require.Equal(t, []byte{0x1f, 0x8b}, data[:2])
	})

	t.Run("異常系_形式の版が違う", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "kizuna.json")
		e := testExport(t)
		e.FormatVersion = FormatVersion + 1
		require.NoError(t, WriteFile(path, e))

		_, err := ReadFile(path)
		require.ErrorContains(t, err, "format_version")
	})

	t.Run("異常系_書き出し先のディレクトリが無い", func(t *testing.T) {
		require.Error(t, WriteFile(filepath.Join(t.TempDir(), "no", "kizuna.json"), testExport(t)))
	})
}

// 既定の調整値で計算し直した結果が、書き出し時の値（Stored）と一致すること。
// compare-kizuna の「書き出し時の値との照合」はこれを前提にしている。
func TestCalculateMatchesStored(t *testing.T) {
	e := testExport(t)
	calculated := e.Calculate(entity.DefaultKizunaParams())
	stored := e.Stored()

	require.Len(t, calculated, 3)
	require.Equal(t, stored, calculated)

	// 書き出し時の調整値が入っていない場合は既定値を使う
	e.Params = nil
	require.Equal(t, entity.DefaultKizunaParams(), e.Stored()[0].Params)

	// 並びはファイルの並びのまま
	require.Equal(t, "d_1", calculated[0].Deck.Id)
	require.Equal(t, "d_3", calculated[2].Deck.Id)
	require.Equal(t, "u_2", calculated[2].User.Id)
}

// 一途度は同じユーザーの他のデッキとの比較で決まるため、計算し直すときも
// ユーザー単位でまとめて渡していること（デッキ1つずつ渡すと一途度が変わる）。
func TestCalculateGroupsByUser(t *testing.T) {
	e := testExport(t)
	results := e.Calculate(entity.DefaultKizunaParams())

	solo := entity.CalculateKizuna([]*entity.KizunaDeckAggregate{e.Users[0].Decks[0].Aggregate.Entity("d_1")})
	require.NotEqual(t, solo[0].Level, results[0].Kizuna.Level)
}

func TestTruncateToDate(t *testing.T) {
	// UTC の 16:30 は JST の翌日 1:30。利用者の暦日（JST）で丸める
	got := TruncateToDate(time.Date(2026, 9, 1, 16, 30, 15, 123, time.UTC))
	require.Equal(t, "2026-09-02T00:00:00+09:00", got.Format(time.RFC3339Nano))

	require.True(t, TruncateToDate(time.Time{}).IsZero(), "ゼロ値はゼロ値のまま")
}

func TestAggregate(t *testing.T) {
	a := &entity.KizunaDeckAggregate{
		DeckId:      "deck",
		StageCounts: map[entity.KizunaStageKind]int{entity.KizunaStageGymBattle: 3, entity.KizunaStageCityLeague: 0},
		MatchCount:  4,
		Wins:        1,
	}

	agg := NewAggregate(a)
	// 0件の分類は書き出さない
	require.Equal(t, map[entity.KizunaStageKind]int{entity.KizunaStageGymBattle: 3}, agg.StageCounts)
	require.Equal(t, 0.25, agg.WinRate())
	require.Equal(t, 0.0, agg.MemoRate())
	require.Equal(t, "d_x", agg.Entity("d_x").DeckId)

	require.Equal(t, 0.0, Aggregate{}.WinRate(), "対戦が無ければ0")
}

func TestTopStage(t *testing.T) {
	defaults := entity.DefaultKizunaParams()

	_, ok := Aggregate{}.TopStage(defaults)
	require.False(t, ok)

	a := Aggregate{StageCounts: map[entity.KizunaStageKind]int{
		entity.KizunaStageGymBattle:  10,
		entity.KizunaStageCityLeague: 1,
		entity.KizunaStageTonamel:    3,
	}}
	kind, ok := a.TopStage(defaults)
	require.True(t, ok)
	require.Equal(t, entity.KizunaStageCityLeague, kind)

	// 格を変えた調整値では、その格で選ぶ（託し度の最高到達点と揃える）
	swapped := entity.DefaultKizunaParams()
	swapped.StageScores[entity.KizunaStageTonamel] = 0.9
	kind, _ = a.TopStage(swapped)
	require.Equal(t, entity.KizunaStageTonamel, kind)

	// 同じ格（ジムバトルと種別不明の公式イベントはどちらも0.3）は番号の小さいほう
	for i := 0; i < 20; i++ {
		kind, _ = Aggregate{StageCounts: map[entity.KizunaStageKind]int{
			entity.KizunaStageOfficialUnknown: 1,
			entity.KizunaStageGymBattle:       1,
		}}.TopStage(defaults)
		require.Equal(t, entity.KizunaStageGymBattle, kind)
	}
}

func TestPseudonymizer(t *testing.T) {
	p1, err := NewPseudonymizer([]byte("0123456789abcdef"))
	require.NoError(t, err)
	p2, err := NewPseudonymizer([]byte("fedcba9876543210"))
	require.NoError(t, err)

	t.Run("正常系_同じ鍵なら同じIDになる", func(t *testing.T) {
		again, _ := NewPseudonymizer([]byte("0123456789abcdef"))
		require.Equal(t, p1.User("uid"), again.User("uid"))
		require.Equal(t, p1.Deck("deck"), again.Deck("deck"))
	})

	t.Run("正常系_鍵が違えば別のIDになる", func(t *testing.T) {
		require.NotEqual(t, p1.User("uid"), p2.User("uid"))
	})

	t.Run("正常系_元のIDを含まない形になる", func(t *testing.T) {
		u := p1.User("zor5SLfEfwfZ90yRVXzlxBEFARy2")
		require.Regexp(t, `^u_[0-9a-f]{12}$`, u)
		require.Regexp(t, `^d_[0-9a-f]{12}$`, p1.Deck("01JABCDEF"))
	})

	t.Run("正常系_ユーザーとデッキで同じ値でも別のIDになる", func(t *testing.T) {
		require.NotEqual(t, p1.User("same")[2:], p1.Deck("same")[2:])
	})

	t.Run("正常系_その場限りの鍵は毎回違う", func(t *testing.T) {
		r1, err := NewRandomPseudonymizer()
		require.NoError(t, err)
		r2, err := NewRandomPseudonymizer()
		require.NoError(t, err)
		require.NotEqual(t, r1.User("uid"), r2.User("uid"))
	})

	t.Run("正常系_鍵をファイルから読む", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "key")
		require.NoError(t, os.WriteFile(path, []byte("0123456789abcdef"), 0o600))
		p, err := NewPseudonymizerFromFile(path)
		require.NoError(t, err)
		require.Equal(t, p1.User("uid"), p.User("uid"))
	})

	t.Run("異常系_鍵が短い", func(t *testing.T) {
		_, err := NewPseudonymizer([]byte("short"))
		require.Error(t, err)
	})
}

func TestTier(t *testing.T) {
	tests := map[int]string{
		0:   "出会ったばかり",
		49:  "出会ったばかり",
		50:  "打ち解けてきた",
		149: "心を許している",
		150: "深く信頼している",
		254: "かけがえのない",
		255: "最高の相棒",
	}
	for level, want := range tests {
		require.Equal(t, want, TierName(level), "level=%d", level)
	}
	require.Equal(t, 3, FindTier("深く信頼している"))
	require.Equal(t, -1, FindTier("親友"))
}

func TestLabels(t *testing.T) {
	for _, key := range entity.KizunaMetricKeys {
		require.NotEqual(t, string(key), MetricName(key), "指標 %s に表示名が無い", key)
		require.NotEqual(t, string(key), MetricShortName(key), "指標 %s に短い表示名が無い", key)
	}
	for kind := range entity.DefaultKizunaParams().StageScores {
		require.NotEqual(t, kind.String(), StageName(kind), "舞台 %s に表示名が無い", kind)
	}
	require.Equal(t, "5", StageName(entity.KizunaStageKind(5)))
}

func TestDisplayWidth(t *testing.T) {
	require.Equal(t, 4, DisplayWidth("Lv.1"))
	require.Equal(t, 14, DisplayWidth("出会ったばかり"))
	require.Equal(t, 10, DisplayWidth("コード(前)"))

	require.Equal(t, "段階  ", PadRight("段階", 6))
	require.Equal(t, "  段階", PadLeft("段階", 6))
	require.Equal(t, "出会ったばかり", PadRight("出会ったばかり", 4), "幅を超える場合はそのまま")

	require.Equal(t, "██··", Bar(0.5, 4))
	require.Equal(t, "····", Bar(-1, 4))
	require.Equal(t, "████", Bar(2, 4))
}

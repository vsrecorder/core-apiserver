/*
 * Package kizunatool は、きずなLv.の算出アルゴリズムを調整するためのツール
 * （cmd/export-kizuna・cmd/compare-kizuna・cmd/list-kizuna）が共有する部品。
 *
 * 流れは次のとおり。
 *
 *  1. 本番機で export-kizuna を実行し、全デッキの「素の値」（entity.KizunaDeckAggregate）と
 *     その時点のきずなLv.をファイルに書き出す。
 *  2. ファイルを作業機へ持ってきて、compare-kizuna（調整値を変えたときの比較）や
 *     list-kizuna（デッキごとの一覧・詳細）で見る。
 *
 * 素の値を書き出しておけば、調整値を何度変えても本番には一切触れずに計算し直せる。
 * 本番に管理者用の画面や API を設けないための作り。
 *
 * 書き出すファイルには、ユーザーID・デッキIDを鍵付きハッシュで置き換えた値だけを入れ、
 * デッキ名・メモの本文は入れない（メモは件数と文字数だけ）。デッキのスプライト
 * （ポケモンの種類）は一覧で見分けるために入れる。
 *
 * ただし、スプライトの組み合わせと登録日は公開デッキの画面でも見えるため、照らし合わせれば
 * 元のデッキと持ち主を推定できる余地は残る（IDの置き換えは、それだけで匿名になるものではない）。
 * 手がかりを減らすため登録日は日付に丸めて書き出すが、ファイルは作業機の外へ出さないこと。
 */
package kizunatool

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// FormatVersion は書き出すファイルの形式の版。互換の無い変更をしたら上げる。
const FormatVersion = 1

// Export は export-kizuna が書き出すファイルの中身。
type Export struct {
	FormatVersion int       `json:"format_version"`
	ExportedAt    time.Time `json:"exported_at"`
	// Revision は export-kizuna をビルドしたコミット。本番と手元で算出が食い違ったときの手がかり
	Revision string `json:"revision"`
	// Params は書き出し時のきずなLv.の算出に使った調整値（本番の既定値）
	Params *entity.KizunaParams `json:"params"`
	// FailedUsers は集計に失敗して書き出せなかったユーザーの数。0 でなければファイルは欠けている
	FailedUsers int     `json:"failed_users"`
	Users       []*User `json:"users"`
}

// User はユーザー1人ぶん。一途度・逆境ロイヤルティは同じユーザーの他のデッキと
// 比べて決まるため、デッキはユーザー単位でまとめておく。
type User struct {
	// Id は鍵付きハッシュで置き換えたユーザーID（"u_" で始まる）
	Id    string  `json:"id"`
	Decks []*Deck `json:"decks"`
}

// Deck はデッキ1つぶん。
type Deck struct {
	// Id は鍵付きハッシュで置き換えたデッキID（"d_" で始まる）
	Id string `json:"id"`
	// CreatedAt は登録日（その日の0時、Asia/Tokyo）。時刻まで書くと公開デッキと突き合わせる
	// 手がかりになるため、日付に丸めている
	CreatedAt time.Time `json:"created_at"`
	Archived  bool      `json:"archived"`
	// Sprites はデッキに設定したスプライト（ポケモンの種類）。未設定なら空。
	// 形式の版 1 の途中で足した項目なので、古いファイルには無い（空として読む）
	Sprites []Sprite `json:"sprites,omitempty"`

	Aggregate Aggregate `json:"aggregate"`

	// 書き出し時のきずなLv.と内訳（本番で利用者が見ている値）
	Level   int                               `json:"level"`
	Metrics map[entity.KizunaMetricKey]Metric `json:"metrics"`
}

// Sprite はデッキのスプライト1枠ぶん。webapp の DeckPokemonSpriteType と同じ形。
type Sprite struct {
	// Id は pokemon_sprites.id（"0006" や "0006_mega_x" など）
	Id string `json:"id"`
	// Position は表示枠（1 or 2）
	Position int `json:"position"`
}

// Aggregate は entity.KizunaDeckAggregate から DeckId を除いたもの。
type Aggregate struct {
	EventDayCount int `json:"event_day_count"`
	// MatchDayCount は対戦のある日付の種類数。形式の版 1 の途中で足した項目なので、
	// 古いファイルには無い（0 として読むため、日数の道では抜け出さない計算になる）
	MatchDayCount   int                            `json:"match_day_count"`
	StageCounts     map[entity.KizunaStageKind]int `json:"stage_counts"`
	MatchMemoCount  int                            `json:"match_memo_count"`
	MatchMemoLength int                            `json:"match_memo_length"`
	DeckCodeCount   int                            `json:"deck_code_count"`
	EveCodeCount    int                            `json:"eve_code_count"`
	MatchCount      int                            `json:"match_count"`
	Wins            int                            `json:"wins"`
}

// Metric は指標1つぶんの結果。
type Metric struct {
	Value     float64 `json:"value"`
	Points    int     `json:"points"`
	MaxPoints int     `json:"max_points"`
}

// jst は登録日を丸めるときのタイムゾーン（利用者の暦日）
var jst = time.FixedZone("Asia/Tokyo", 9*60*60)

// TruncateToDate は登録日時を、その日（Asia/Tokyo）の0時に丸める。ゼロ値はゼロ値のまま返す。
func TruncateToDate(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	local := t.In(jst)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, jst)
}

// NewAggregate は entity の集計値を書き出し用に詰め替える。
func NewAggregate(a *entity.KizunaDeckAggregate) Aggregate {
	stages := make(map[entity.KizunaStageKind]int, len(a.StageCounts))
	for k, v := range a.StageCounts {
		if v > 0 {
			stages[k] = v
		}
	}

	return Aggregate{
		EventDayCount:   a.EventDayCount,
		MatchDayCount:   a.MatchDayCount,
		StageCounts:     stages,
		MatchMemoCount:  a.MatchMemoCount,
		MatchMemoLength: a.MatchMemoLength,
		DeckCodeCount:   a.DeckCodeCount,
		EveCodeCount:    a.EveCodeCount,
		MatchCount:      a.MatchCount,
		Wins:            a.Wins,
	}
}

// Entity は entity の集計値に戻す。deckId には書き出し用のIDを入れる。
func (a Aggregate) Entity(deckId string) *entity.KizunaDeckAggregate {
	stages := make(map[entity.KizunaStageKind]int, len(a.StageCounts))
	for k, v := range a.StageCounts {
		stages[k] = v
	}

	return &entity.KizunaDeckAggregate{
		DeckId:          deckId,
		EventDayCount:   a.EventDayCount,
		MatchDayCount:   a.MatchDayCount,
		StageCounts:     stages,
		MatchMemoCount:  a.MatchMemoCount,
		MatchMemoLength: a.MatchMemoLength,
		DeckCodeCount:   a.DeckCodeCount,
		EveCodeCount:    a.EveCodeCount,
		MatchCount:      a.MatchCount,
		Wins:            a.Wins,
	}
}

// WinRate は勝率（0〜1）。対戦が無ければ 0。
func (a Aggregate) WinRate() float64 {
	if a.MatchCount == 0 {
		return 0
	}
	return float64(a.Wins) / float64(a.MatchCount)
}

// MemoRate は対戦メモの記入率（0〜1）。対戦が無ければ 0。
func (a Aggregate) MemoRate() float64 {
	if a.MatchCount == 0 {
		return 0
	}
	return float64(a.MatchMemoCount) / float64(a.MatchCount)
}

// TopStage は調整値 params でいちばん格の高い舞台。記録が無ければ ok=false。
// 託し度の最高到達点と同じ格で選ぶ（格を変えた案では、選ばれる舞台も変わりうる）。
func (a Aggregate) TopStage(params *entity.KizunaParams) (kind entity.KizunaStageKind, ok bool) {
	best := -1.0
	for k, v := range a.StageCounts {
		if v <= 0 {
			continue
		}
		score := params.StageScore(k)
		// 同じ格どうしは番号の小さいほうに揃える（map の順番で表示が揺れないように）
		if score > best || (score == best && k < kind) {
			best = score
			kind = k
			ok = true
		}
	}
	return kind, ok
}

// NewMetrics は entity の内訳を書き出し用に詰め替える。
func NewMetrics(metrics []*entity.KizunaMetric) map[entity.KizunaMetricKey]Metric {
	ret := make(map[entity.KizunaMetricKey]Metric, len(metrics))
	for _, m := range metrics {
		ret[m.Key] = Metric{Value: m.Value, Points: m.Points, MaxPoints: m.MaxPoints}
	}
	return ret
}

// DeckCount はファイルに入っているデッキの総数。
func (e *Export) DeckCount() int {
	n := 0
	for _, u := range e.Users {
		n += len(u.Decks)
	}
	return n
}

// WriteFile はファイルへ書き出す。拡張子が .gz なら gzip で圧縮する。
// 書きかけのファイルが残らないよう、同じディレクトリの一時ファイルに書いてから置き換える。
// 本番のデータから作ったファイルなので、持ち主だけが読める権限（0600）で作る。
func WriteFile(path string, e *Export) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		return err
	}

	var w io.Writer = tmp
	var gz *gzip.Writer
	if strings.HasSuffix(path, ".gz") {
		gz = gzip.NewWriter(tmp)
		w = gz
	}

	if err := json.NewEncoder(w).Encode(e); err != nil {
		return err
	}
	if gz != nil {
		if err := gz.Close(); err != nil {
			return err
		}
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	return os.Rename(tmpName, path)
}

// ReadFile はファイルを読む。拡張子が .gz なら gzip を解く。
func ReadFile(path string) (*Export, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var r io.Reader = f
	if strings.HasSuffix(path, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		r = gz
	}

	var e Export
	if err := json.NewDecoder(r).Decode(&e); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	if e.FormatVersion != FormatVersion {
		return nil, fmt.Errorf("%s: unsupported format_version %d (want %d)", path, e.FormatVersion, FormatVersion)
	}

	return &e, nil
}

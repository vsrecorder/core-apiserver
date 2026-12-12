package usecase

import (
	"context"
	"errors"
	"log/slog"
	"time"

	ulid "github.com/oklog/ulid/v2"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/logging"
)

// entropy はULID生成用の乱数源。DefaultEntropyはプロセス全体で単調増加する
// (=生成順に文字列としても昇順になる)スレッドセーフな実装のため、同一ミリ秒内で
// generateId()が連続で呼ばれても(例: 称号獲得→ランクアップ通知を同時刻で連続作成する
// notifyRankUp等)IDの前後関係が生成順と一致し、created_at が同値の通知が並ぶ際の
// ソートの安定した第2キーとして使える(notification.goのOrder("created_at DESC, id DESC")
// 参照。idも新しい順にすることで、後発のランクアップ通知が称号獲得通知より上に表示される)。
var entropy = ulid.DefaultEntropy()

// timeNow は現在時刻の取得関数。「現在時刻によって結果が変わる」ロジック
// (当月・当シーズン・当週の判定やロック期限の比較)はこれを経由することで、
// テストから固定時刻に差し替えて月末・シーズン境界でも決定的に検証できる。
var timeNow = time.Now

type PokemonSpriteParam struct {
	ID string
	// 表示枠の位置(1 or 2)。省略時(0)は保存側で配列インデックスから採番する。
	Position uint
}

func NewPokemonSpriteParam(
	id string,
) *PokemonSpriteParam {
	return &PokemonSpriteParam{
		ID: id,
	}
}

// NewPokemonSpriteParamWithPosition は表示枠の位置(position)付きで生成する。
func NewPokemonSpriteParamWithPosition(
	id string,
	position uint,
) *PokemonSpriteParam {
	return &PokemonSpriteParam{
		ID:       id,
		Position: position,
	}
}

func generateId() (string, error) {
	ms := ulid.Timestamp(time.Now())
	id, err := ulid.New(ms, entropy)

	return id.String(), err
}

// logError はユースケース層で処理を中断させたエラーをログへ出力する。
//
// 呼び出し元のユースケース名とソース位置は runtime から解決するため、呼び出し側は
// logError(ctx, err) と書くだけでよい。下位層でも同じエラーがログに出るが、
// 「どのユースケースの処理が落ちたか」はこの層にしか無い情報のため重複して残す。
//
// 対象が存在しないことは想定内の結果であるため Debug へ落とす。
func logError(ctx context.Context, err error) {
	if err == nil {
		return
	}

	level := slog.LevelError
	if errors.Is(err, apperror.ErrRecordNotFound) {
		level = slog.LevelDebug
	}

	// 件数の上限超えは呼び出し側の指定(広すぎる期間など)が原因で、サーバの異常ではない。
	// 応答を返すコントローラ層が Warn で記録するので、ここでは Error にしない。
	if errors.Is(err, apperror.ErrTooManyResults) {
		level = slog.LevelDebug
	}

	// 成績・記録の一覧の期間に、存在しない環境・シーズン・レギュレーションの ID を渡された場合。
	// AI エージェントが ID を取り違えただけで、ErrRecordNotFound と同じくサーバの異常ではない。
	if errors.Is(err, apperror.ErrEnvironmentNotFound) || errors.Is(err, apperror.ErrSeasonNotFound) ||
		errors.Is(err, apperror.ErrStandardRegulationNotFound) {
		level = slog.LevelDebug
	}

	logging.LogAt(
		ctx,
		logging.Layered(logging.LayerUsecase),
		level,
		1,
		"usecase failed",
		logging.Operation(logging.CallerOperation(1)),
		logging.Err(err),
	)
}

// logWarn は処理を継続できるエラー(バッジ評価の失敗など、本処理の結果を
// 左右しないもの)をログへ出力する。Error にすると本質的な障害が埋もれるため
// レベルを分けている。
func logWarn(ctx context.Context, err error) {
	if err == nil {
		return
	}

	logging.LogAt(
		ctx,
		logging.Layered(logging.LayerUsecase),
		slog.LevelWarn,
		1,
		"usecase continued after error",
		logging.Operation(logging.CallerOperation(1)),
		logging.Err(err),
	)
}

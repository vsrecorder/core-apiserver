// compare-kizuna は、export-kizuna が書き出した本番の全デッキの素の値を使って、
// きずなLv.の調整値を変えたときに結果がどう変わるかを比べるツール。作業機で使う（DB には繋がない）。
//
// 比べるのは「基準（-base。既定は今の本番の調整値）」と「候補（-candidate）」の2つ。
// 調整値は JSON で、変えたい項目だけを書けばよい（書かなかった項目は今の本番の値のまま）。
// 項目の一覧と今の値は -print-default-params で出せる。知らない項目を書くとエラーになる。
//
// 書かなかった項目は「手元のコードの既定値」になる。手元の既定値を変えたあと（マージしたが
// 本番へまだ出していない間など）は、既定値が本番と違う。そのとき古い書き出しで比べると
// 「書き出し時の値との照合」で食い違いの警告が出て、基準も本番の値ではなくなる。
// 変更前の算出と比べたいときは、変えた項目を -base の JSON に変更前の値で書く
// （例: 日数の道を足す前と比べるなら {"escape_min_days": 0}）。本番へ出したあとは書き出し直す。
// 古い書き出しには後から足した項目（match_day_count など）が無く、0 として計算される点にも注意。
//
//	{
//	  "weights": {"loyalty": 25, "narrative": 5},
//	  "stage_scores": {"gym_battle": 0.35},
//	  "days_saturation": 45,
//	  "min_matches_to_escape": 5
//	}
//
// 出力（標準出力）:
//
//   - 書き出し時の値との照合: 今の手元のコードで基準を計算し直した結果が、書き出し時（本番）の
//     値と一致するか。ずれていれば、本番と手元で算出のコードが違う（基準そのものが本番ではない）。
//   - 調整値の差分、満点の合計（255 からずれると「最高の相棒」に届かない、または超える）
//   - 段階ごとのデッキ数と、段階の移り変わり（基準の段階 × 候補の段階）
//   - きずなLv.の分布（25 刻み）
//   - Lv.の変化の大きさ（平均・中央値・分位点）
//   - 指標ごとの平均点・0点の割合・満点の割合
//   - 大きく上がった／下がったデッキ（素の値つき）
//
// 使い方:
//
//	# 調整値の雛形（今の本番の値）を出す
//	go run ./cmd/compare-kizuna -print-default-params > /tmp/kizuna-params.json
//
//	# 候補を今の本番と比べる
//	go run ./cmd/compare-kizuna -in kizuna-20261201.json.gz -candidate candidate.json
//
//	# 対戦が9戦以上のデッキだけで比べ、上下それぞれ30件を出す
//	go run ./cmd/compare-kizuna -in kizuna-20261201.json.gz -candidate candidate.json -min-matches 9 -top 30
//
//	# 候補どうしを比べる
//	go run ./cmd/compare-kizuna -in kizuna-20261201.json.gz -base a.json -candidate b.json
//
//	# デッキごとの基準・候補の値を CSV にも書き出す（表計算ソフトで見る用）
//	go run ./cmd/compare-kizuna -in kizuna-20261201.json.gz -candidate candidate.json -csv /tmp/diff.csv
//
//	# 本番と手元の算出が食い違っていたら終了コード 1（スクリプトから確かめる用）
//	go run ./cmd/compare-kizuna -in kizuna-20261201.json.gz -candidate candidate.json -exit-code
//
// 終了コード: 0 = 正常終了、1 = エラー（-exit-code 指定時は、書き出し時の値との食い違いありも含む）
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/kizunatool"
)

const (
	ExitCodeOK = iota
	ExitCodeNG
)

func main() {
	in := flag.String("in", "", "export-kizuna が書き出したファイル")
	basePath := flag.String("base", "", "基準の調整値（JSON）。未指定なら今の本番の値")
	candidatePath := flag.String("candidate", "", "候補の調整値（JSON）")
	minMatches := flag.Int("min-matches", 0, "対戦数がこれ以上のデッキだけを集計する")
	top := flag.Int("top", 15, "大きく上がった／下がったデッキを何件ずつ出すか")
	csvPath := flag.String("csv", "", "指定した場合、デッキごとの基準・候補の値を CSV に書き出す")
	printDefault := flag.Bool("print-default-params", false, "今の本番の調整値を JSON で出して終わる")
	exitCode := flag.Bool("exit-code", false, "書き出し時の値と手元の算出が食い違うデッキがあれば終了コード 1 を返す")
	flag.Parse()

	if *printDefault {
		if err := writeParamsJSON(os.Stdout, entity.DefaultKizunaParams()); err != nil {
			fail(err)
		}
		os.Exit(ExitCodeOK)
	}

	if *in == "" || *candidatePath == "" {
		fmt.Fprintln(os.Stderr, "-in と -candidate を指定してください")
		flag.Usage()
		os.Exit(ExitCodeNG)
	}

	export, err := kizunatool.ReadFile(*in)
	if err != nil {
		fail(err)
	}

	base := entity.DefaultKizunaParams()
	baseLabel := "今の本番の値"
	if *basePath != "" {
		if base, err = readParams(*basePath); err != nil {
			fail(err)
		}
		baseLabel = *basePath
	}
	candidate, err := readParams(*candidatePath)
	if err != nil {
		fail(err)
	}

	cmp := newComparison(export, base, candidate, *minMatches)
	cmp.inPath = *in
	cmp.baseLabel = baseLabel
	cmp.candidateLabel = *candidatePath
	cmp.writeReport(os.Stdout, *top)

	if *csvPath != "" {
		if err := cmp.writeCSVFile(*csvPath); err != nil {
			fail(err)
		}
		fmt.Printf("\nCSV を書き出しました: %s\n", *csvPath)
	}

	if *exitCode && cmp.storedMismatches > 0 {
		os.Exit(ExitCodeNG)
	}
	os.Exit(ExitCodeOK)
}

func readParams(path string) (*entity.KizunaParams, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	params, err := entity.ParseKizunaParams(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return params, nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "エラー:", err)
	os.Exit(ExitCodeNG)
}

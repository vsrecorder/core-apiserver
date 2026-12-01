// list-kizuna は、export-kizuna が書き出した本番の全デッキのきずなLv.を、一覧や詳細で見るツール。
// 作業機で使う（DB には繋がない）。
//
// 既定では書き出し時（本番で利用者が見ている）の値を表示する。-params を付けると、
// その調整値で計算し直した値を表示する（調整値の書き方は cmd/compare-kizuna を参照）。
//
// 一覧（既定）: 絞り込み・並び替えたデッキを表で出す。先頭に、絞り込んだデッキの段階ごとの
// 内訳を出す。各指標の列は獲得点。
//
// 詳細（-deck）: デッキ1つの素の値・指標ごとの達成度と点、同じユーザーの他のデッキを出す。
// 一途度・逆境ロイヤルティは同じユーザーの他のデッキと比べて決まるため、他のデッキも並べる。
//
// 使い方:
//
//	# きずなLv.の高い順に50件
//	go run ./cmd/list-kizuna -in kizuna-20261201.json.gz
//
//	# 「深く信頼している」のデッキを、対戦数の多い順に全件
//	go run ./cmd/list-kizuna -in kizuna-20261201.json.gz -tier 深く信頼している -sort matches -limit 0
//
//	# 9戦以上なのに Lv.49 以下のデッキを、Lv.の低い順に
//	go run ./cmd/list-kizuna -in kizuna-20261201.json.gz -min-matches 9 -max-level 49 -sort level -asc
//
//	# 語り度の点が高い順（指標のキーで並べられる）
//	go run ./cmd/list-kizuna -in kizuna-20261201.json.gz -sort narrative
//
//	# 1人のデッキを全部
//	go run ./cmd/list-kizuna -in kizuna-20261201.json.gz -user u_0123456789ab
//
//	# デッキ1つの詳細
//	go run ./cmd/list-kizuna -in kizuna-20261201.json.gz -deck d_0123456789ab
//
//	# 調整値を変えて計算し直した値で見る
//	go run ./cmd/list-kizuna -in kizuna-20261201.json.gz -params candidate.json
//
//	# 絞り込んだ結果を CSV で（表計算ソフトで見る用）
//	go run ./cmd/list-kizuna -in kizuna-20261201.json.gz -limit 0 -format csv > /tmp/kizuna.csv
//
// 並び替えのキー（-sort）: level（既定）, matches, winrate, days, codes, memo, created,
// および指標のキー（loyalty, devotion, care, days_metric, trust, narrative）。
// 同じ値どうしはユーザー・デッキのID順に並ぶ。
//
// 終了コード: 0 = 正常終了、1 = エラー（指定したデッキが無い場合も含む）
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/kizunatool"
)

const (
	ExitCodeOK = iota
	ExitCodeNG
)

func main() {
	in := flag.String("in", "", "export-kizuna が書き出したファイル")
	paramsPath := flag.String("params", "", "指定した場合、この調整値（JSON）で計算し直した値を表示する")
	sortKey := flag.String("sort", "level", "並び替えのキー（level, matches, winrate, days, codes, memo, created, 指標のキー）")
	asc := flag.Bool("asc", false, "小さい順に並べる（既定は大きい順）")
	tier := flag.String("tier", "", "この段階のデッキだけ（例: 深く信頼している）")
	minLevel := flag.Int("min-level", 0, "きずなLv.がこれ以上のデッキだけ")
	// 既定は上限なし。255 にすると、満点の合計が 255 を超える調整値（-params）で
	// 256〜258 になったデッキが黙って一覧から消える
	maxLevel := flag.Int("max-level", -1, "きずなLv.がこれ以下のデッキだけ（-1 で上限なし）")
	minMatches := flag.Int("min-matches", 0, "対戦数がこれ以上のデッキだけ")
	includeArchived := flag.Bool("include-archived", true, "アーカイブ済みのデッキも含める")
	user := flag.String("user", "", "このユーザー（u_ で始まるID）のデッキだけ")
	deck := flag.String("deck", "", "このデッキ（d_ で始まるID）の詳細を表示する")
	limit := flag.Int("limit", 50, "表示する件数（0 で全件）")
	format := flag.String("format", "table", "出力形式（table または csv）")
	flag.Parse()

	if *in == "" {
		fmt.Fprintln(os.Stderr, "-in を指定してください")
		flag.Usage()
		os.Exit(ExitCodeNG)
	}

	export, err := kizunatool.ReadFile(*in)
	if err != nil {
		fail(err)
	}

	results := export.Stored()
	source := "書き出し時（本番）の値"
	if *paramsPath != "" {
		data, err := os.ReadFile(*paramsPath)
		if err != nil {
			fail(err)
		}
		params, err := entity.ParseKizunaParams(data)
		if err != nil {
			fail(fmt.Errorf("%s: %w", *paramsPath, err))
		}
		results = export.Calculate(params)
		source = *paramsPath + " で計算し直した値"
	}

	if *deck != "" {
		if !writeDeckDetail(os.Stdout, results, *deck, source) {
			fail(fmt.Errorf("デッキ %s が見つかりません", *deck))
		}
		os.Exit(ExitCodeOK)
	}

	f := filter{
		tier:            -1,
		minLevel:        *minLevel,
		maxLevel:        *maxLevel,
		minMatches:      *minMatches,
		includeArchived: *includeArchived,
		user:            *user,
	}
	if *tier != "" {
		if f.tier = kizunatool.FindTier(*tier); f.tier < 0 {
			names := make([]string, 0, len(kizunatool.Tiers))
			for _, t := range kizunatool.Tiers {
				names = append(names, t.Name)
			}
			fail(fmt.Errorf("段階 %q はありません（%s）", *tier, strings.Join(names, " / ")))
		}
	}

	less, err := sortFunc(*sortKey)
	if err != nil {
		fail(err)
	}

	filtered := f.apply(results)
	sortResults(filtered, less, *asc)

	switch *format {
	case "table":
		writeSummary(os.Stdout, export, filtered, source)
		writeTable(os.Stdout, filtered, *limit)
	case "csv":
		if err := writeCSV(os.Stdout, filtered, *limit); err != nil {
			fail(err)
		}
	default:
		fail(fmt.Errorf("-format は table か csv です: %q", *format))
	}

	os.Exit(ExitCodeOK)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "エラー:", err)
	os.Exit(ExitCodeNG)
}

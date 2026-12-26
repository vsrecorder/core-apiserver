// check-schema は、DB の構造が db/schema.sql と同じかを確かめるツール。
//
// このリポジトリはマイグレーションツールを使わず、スキーマの変更を手で各 DB へ流している
// (AGENTS.md)。そのため流し忘れがあっても、その表や制約に触る操作をするまで気づけない。
// 2026-12-26 には、開発 DB に user_acquisitions が無くて退会が 500 になり、ほかにも
// CHECK 制約の付け忘れと、廃止したテーブルの消し忘れが見つかった。
//
// やること:
//
//  1. 比べる相手の DB(.env の DB_*)の構造を、読み取り専用のトランザクションで読む
//  2. 相手と同じメジャーバージョンの PostgreSQL を使い捨てのコンテナで起動し、db/schema.sql を流す
//     (make integration-test と同じ流し方。終わればコンテナはボリュームごと消す)
//  3. 2つの構造(テーブル・列・制約・索引・トリガー・型・ビュー・シーケンス・関数・拡張)を比べる
//
// 見つけた差は4つに分けて表示する:
//
//   - 不足   … schema.sql にあって DB に無い。アプリがそれを使うと失敗する
//   - 相違   … 両方にあるテーブルの中身が違う(列の型・既定値・NOT NULL、制約、索引など)
//   - 余分   … DB にだけあるテーブル・型など。動作には影響しない(開発中の機能、消し忘れ)。
//     既定では知らせるだけで、失敗にはしない
//   - 名前・並び順だけの違い … 制約の名前、列の並び。動作には影響しない。既定では件数だけ出す
//
// 見ないもの: 権限(GRANT)、コメント、行のデータ(schema.sql の INSERT で入るマスタの行を含む)。
//
// 比べる相手の DB には何も書き込まない。Docker が要る(-dump だけは不要)。
//
// 使い方:
//
//	# .env の指す DB を db/schema.sql と比べる(make check-schema でも同じ)
//	go run ./cmd/check-schema
//
//	# 余分なテーブルや、名前・並び順だけの違いも失敗にする
//	go run ./cmd/check-schema -strict
//
//	# 本番を比べる。本番機ではコンテナを起動せず、構造の一覧だけを書き出す
//	# (入るのは名前と定義だけで、行のデータも接続先の情報も入らない)
//	bin/check-schema -dump > catalog.json                 # 本番機で
//	go run ./cmd/check-schema -catalog catalog.json       # 作業機で
//
// 終了コード: 0 = 差なし(失敗にしない差だけ)、1 = 差あり、2 = 実行できなかった
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/infrastructure/postgres"
	"github.com/vsrecorder/core-apiserver/internal/logging"
)

const appName = "check-schema"

const (
	ExitCodeOK = iota
	ExitCodeDiff
	ExitCodeError
)

// 使い捨てのコンテナの中の DB。127.0.0.1 の空きポートにだけ公開し、終われば消すので、値は固定でよい。
const (
	referenceUser     = "vsrecorder"
	referencePassword = "vsrecorder"
	referenceDBName   = "vsrecorder_schema"
)

// referenceStartTimeout は、コンテナの PostgreSQL が接続を受け付けるまで待つ上限。
const referenceStartTimeout = 60 * time.Second

func main() {
	os.Exit(run())
}

func run() int {
	// ログは cmd/core-apiserver と同じJSON形式に揃える。
	slog.SetDefault(logging.InitLogger(logging.Config{
		Level:   "info",
		AppName: appName,
	}))

	schemaPath := flag.String("schema", "db/schema.sql", "正とするスキーマ定義のファイル")
	strict := flag.Bool("strict", false, "DB にだけあるテーブル・型と、名前・並び順だけの違いも失敗にする")
	dump := flag.Bool("dump", false, "比べずに、.env の指す DB の構造の一覧を JSON で標準出力へ出す(Docker は使わない)")
	catalogPath := flag.String("catalog", "", "DB へつながず、-dump で書き出したファイルを比べる相手にする")
	image := flag.String("image", "", "schema.sql を流す PostgreSQL のイメージ(未指定なら相手と同じメジャーバージョンの postgres:N-alpine)")
	flag.Parse()

	if *dump && *catalogPath != "" {
		slog.Error("-dump と -catalog は同時に指定できません")
		return ExitCodeError
	}

	// Ctrl+C で止めたときも、起動したコンテナを消してから終わる。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	target, targetName, err := loadTarget(*catalogPath)
	if err != nil {
		slog.Error("failed to load the target catalog", logging.Err(err))
		return ExitCodeError
	}

	if *dump {
		if err := writeCatalog(os.Stdout, target); err != nil {
			slog.Error("failed to write the catalog", logging.Err(err))
			return ExitCodeError
		}
		return ExitCodeOK
	}

	if *image == "" {
		*image = fmt.Sprintf("postgres:%d-alpine", target.major())
	}

	want, err := loadReference(ctx, *image, *schemaPath)
	if err != nil {
		slog.Error("failed to build the reference database from the schema file", logging.Err(err))
		return ExitCodeError
	}

	if want.major() != target.major() {
		// 版が違うと、同じ定義でも文字列の出方が変わることがある。比べはするが、差が出たら版の違いを疑えるようにする。
		fmt.Printf("注意: PostgreSQL のメジャーバージョンが違います(schema.sql を流した側 %d / 比べる相手 %d)。定義の書き方の違いが差として出ることがあります\n",
			want.major(), target.major())
	}

	findings := compare(want, target)
	fmt.Printf("%s を、%s(PostgreSQL %d)と比べました\n", *schemaPath, targetName, target.major())

	if report(os.Stdout, findings, *strict) {
		return ExitCodeDiff
	}

	return ExitCodeOK
}

// loadTarget は比べる相手の構造を読む。catalogPath があればそのファイルから、無ければ .env の指す DB から。
// 2つめの戻り値は、表示に使う相手の呼び名。
func loadTarget(catalogPath string) (*catalog, string, error) {
	if catalogPath != "" {
		f, err := os.Open(catalogPath)
		if err != nil {
			return nil, "", err
		}
		defer f.Close()

		cat, err := readCatalog(f)
		if err != nil {
			return nil, "", err
		}

		return cat, catalogPath, nil
	}

	// .env が無くても環境変数から設定できるため、読み込み失敗は起動を止めない。
	if err := godotenv.Load(); err != nil {
		slog.Warn("failed to load .env file", logging.Err(err))
	}

	db, err := postgres.NewDB(
		os.Getenv("DB_HOSTNAME"),
		os.Getenv("DB_PORT"),
		os.Getenv("DB_USER_NAME"),
		os.Getenv("DB_USER_PASSWORD"),
		os.Getenv("DB_NAME"),
	)
	if err != nil {
		return nil, "", fmt.Errorf("比べる相手の DB へ接続できない: %w", err)
	}
	defer closeDB(db)

	cat, err := loadCatalogReadOnly(db)
	if err != nil {
		return nil, "", err
	}

	name := fmt.Sprintf("DB %s(%s:%s)", os.Getenv("DB_NAME"), os.Getenv("DB_HOSTNAME"), os.Getenv("DB_PORT"))

	return cat, name, nil
}

/*
 * loadReference は、使い捨てのコンテナに schemaPath を流し、その構造を読む。
 *
 * 流し方は make integration-test と同じ: GRANT ... TO grafana が通るよう先に grafana ロールを作り、
 * ON_ERROR_STOP=1 で流す(1文でも失敗したら比べずに終わる)。
 *
 * コンテナは名前にプロセス ID を入れ、ポートは 127.0.0.1 の空きを Docker に選ばせる。
 * make integration-test のコンテナ(vsrecorder-test-db・15432 番)や、別の端末で同時に走らせた
 * check-schema とぶつからないようにするため。
 */
func loadReference(ctx context.Context, image, schemaPath string) (*catalog, error) {
	schema, err := os.Open(schemaPath)
	if err != nil {
		return nil, err
	}
	defer schema.Close()

	name := fmt.Sprintf("vsrecorder-schema-check-%d", os.Getpid())

	// postgres のイメージはデータ置き場をボリュームとして宣言しているので、-v を付けて消さないと
	// 実行のたびに匿名ボリュームが残る(Makefile の integration-test の注記を参照)。
	// ctx が取り消されたあと(Ctrl+C)でも消せるよう、後始末は別の context で行う。
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = exec.CommandContext(cleanupCtx, "docker", "rm", "-f", "-v", name).Run()
	}()

	if _, err := docker(ctx, nil, "run", "-d", "--name", name,
		"-e", "POSTGRES_USER="+referenceUser,
		"-e", "POSTGRES_PASSWORD="+referencePassword,
		"-e", "POSTGRES_DB="+referenceDBName,
		"-p", "127.0.0.1::5432",
		image,
	); err != nil {
		return nil, fmt.Errorf("コンテナを起動できない(Docker は動いていますか): %w", err)
	}

	port, err := publishedPort(ctx, name)
	if err != nil {
		return nil, err
	}

	db, err := waitForReference(ctx, port)
	if err != nil {
		return nil, err
	}
	defer closeDB(db)

	psql := []string{"exec", "-i", name, "psql", "-q", "-v", "ON_ERROR_STOP=1", "-U", referenceUser, "-d", referenceDBName}

	if _, err := docker(ctx, nil, append(psql, "-c", "CREATE ROLE grafana")...); err != nil {
		return nil, fmt.Errorf("grafana ロールを作れない: %w", err)
	}

	if _, err := docker(ctx, schema, psql...); err != nil {
		return nil, fmt.Errorf("%s を流せない: %w", schemaPath, err)
	}

	return loadCatalogReadOnly(db)
}

// publishedPort は、コンテナの 5432 番が公開された先のポート番号を返す。
func publishedPort(ctx context.Context, name string) (string, error) {
	out, err := docker(ctx, nil, "port", name, "5432/tcp")
	if err != nil {
		return "", fmt.Errorf("公開されたポートを調べられない: %w", err)
	}

	return parsePublishedPort(out)
}

// parsePublishedPort は docker port の出力("127.0.0.1:49153" の形。複数行のこともある)からポート番号を取り出す。
func parsePublishedPort(out string) (string, error) {
	line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0])
	i := strings.LastIndex(line, ":")
	if i < 0 || i == len(line)-1 {
		return "", fmt.Errorf("公開されたポートを読み取れない: %q", line)
	}

	return line[i+1:], nil
}

/*
 * waitForReference は、コンテナの PostgreSQL が接続を受け付けるまで待って、接続を返す。
 *
 * 待つのは TCP での接続にする。postgres のイメージは初期化のあいだ、ソケットだけを聞く仮のサーバを
 * 動かしてから本番のサーバへ入れ替わる。コンテナの中の pg_isready はこの仮のサーバにも応えるので、
 * それを合図にすると、入れ替わりの最中に流した SQL が切られることがある。TCP は本番のサーバしか聞かない。
 */
func waitForReference(ctx context.Context, port string) (*gorm.DB, error) {
	deadline := time.Now().Add(referenceStartTimeout)

	for {
		db, err := postgres.NewDB("127.0.0.1", port, referenceUser, referencePassword, referenceDBName)
		if err == nil {
			return db, nil
		}

		if time.Now().After(deadline) {
			return nil, fmt.Errorf("コンテナの PostgreSQL が %s 以内に起動しない: %w", referenceStartTimeout, err)
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// docker は docker コマンドを実行し、標準出力を返す。失敗したら標準エラーの内容をエラーに含める。
func docker(ctx context.Context, stdin io.Reader, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = stdin

	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", errors.New(msg)
		}
		return "", err
	}

	return stdout.String(), nil
}

func closeDB(db *gorm.DB) {
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
}

/*
 * report は見つけた差を表示し、失敗にする差があったかを返す。
 *
 * 余分と、名前・並び順だけの違いは、-strict でなければ失敗にしない。名前・並び順だけの違いは
 * 件数だけを出す(テーブルを作り替えた DB では必ず出るうえ、直す必要も無いので、毎回並ぶと
 * 本当に直すべき差が埋もれる)。
 */
func report(w io.Writer, findings []finding, strict bool) bool {
	labels := map[level]string{
		levelMissing:   "不足",
		levelDifferent: "相違",
		levelExtra:     "余分",
		levelNameOnly:  "名前",
	}

	failed := false

	for _, f := range findings {
		if isFailure(f, strict) {
			failed = true
		}

		if f.Level == levelNameOnly && !strict {
			continue
		}

		fmt.Fprintf(w, "[%s] %s\n", labels[f.Level], f.Title)
		for _, line := range f.Detail {
			fmt.Fprintf(w, "         %s\n", line)
		}
	}

	counts := countByLevel(findings)

	if len(findings) == 0 {
		fmt.Fprintln(w, "OK: 差はありません")
		return false
	}

	fmt.Fprintf(w, "不足 %d 件 / 相違 %d 件 / 余分 %d 件 / 名前・並び順だけの違い %d 件\n",
		counts[levelMissing], counts[levelDifferent], counts[levelExtra], counts[levelNameOnly])

	if counts[levelMissing]+counts[levelDifferent] > 0 {
		fmt.Fprintln(w, "NG: schema.sql と違うところがあります。不足は、schema.sql の該当の文を DB へ流してそろえます")
		return true
	}

	if failed {
		fmt.Fprintln(w, "NG: -strict のため、余分と、名前・並び順だけの違いも失敗にしました")
		return true
	}

	fmt.Fprintln(w, "OK: 直す必要のある差はありません(余分と、名前・並び順だけの違いは -strict を付けたときだけ失敗にします)")

	return false
}

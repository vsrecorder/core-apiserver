// sync-pokemon-avatars は公式サイト(プレイヤーズクラブ)のアバター一覧API
// (https://players.pokemon-card.com/avatar_search) からavatarListを取得し、
// pokemon_avatars テーブルへ保存するバッチ。
//
// 新規アバターの追加やタイトル・画像URLの変更を追随できるよう、既存行は
// avatar_id(=pokemon_avatars.id)を基準に上書き(upsert)する。定期実行を想定しており、
// backfill-user-badges 等の一回限りの初期投入バッチとは異なる。
//
// 冪等性: 何度実行しても、公式サイトの最新の一覧と同じ状態に揃うだけで行は増えない。
// 公式サイトから消えたアバターの行は消さずに残す(過去に選ばれた avatar_id を引けるように)。
// 利用者ごとのデータではないため -user-id は持たない。
//
// 2026-11 時点で players.pokemon-card.com は当方サーバからの通信を遮断している
// (adr/players-club-id-linking.md の 7章)ため、実行しても取得で失敗する。
// pokemon_avatars はプレイヤーズクラブID連携からは参照されなくなっている。
//
// 使い方:
//
//	# 取得した件数と、新規・既存の内訳を確認するだけ(デフォルト。書き込みはしない)
//	go run ./cmd/sync-pokemon-avatars
//
//	# 実際に pokemon_avatars へ反映する
//	go run ./cmd/sync-pokemon-avatars -dry-run=false
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/joho/godotenv"
	"gorm.io/gorm/clause"

	"github.com/vsrecorder/core-apiserver/internal/httpclient"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/postgres"
	"github.com/vsrecorder/core-apiserver/internal/logging"
)

const appName = "sync-pokemon-avatars"

const (
	ExitCodeOK = iota
	ExitCodeNG
)

// avatarSearchURL は取得先。テストで httptest のサーバへ差し替えられるよう、定数ではなく
// パッケージ変数にしてある(AGENTS.md の「外部通信」)。
var avatarSearchURL = "https://players.pokemon-card.com/avatar_search"

// avatarSearchMaxBodyBytes は応答本文の読み込み上限。一覧は数百件・数百KiB程度なので、
// 桁違いに大きい応答は異常として打ち切る(上限が無いと、相手次第でメモリを使い切りうる)。
const avatarSearchMaxBodyBytes = 8 << 20

type avatarSearchResponse struct {
	Code       int           `json:"code"`
	AvatarList []avatarEntry `json:"avatarList"`
}

type avatarEntry struct {
	AvatarId     int    `json:"avatar_id"`
	Title        string `json:"title"`
	AvatarImage  string `json:"avatarImage"`
	AvatarDetail string `json:"avatarDetail"`
}

func main() {
	dryRun := flag.Bool("dry-run", true, "true の場合、書き込みは行わず取得結果の確認のみ行う")

	// ログは cmd/core-apiserver と同じJSON形式に揃える。これを呼ばないと slog の
	// 既定ハンドラ(テキスト)のままになり、usecase 層のログから layer やソース位置が落ちる。
	slog.SetDefault(logging.InitLogger(logging.Config{
		Level:   "info",
		AppName: appName,
	}))

	flag.Parse()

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
		slog.Error("failed to connect database", logging.Err(err))
		os.Exit(ExitCodeNG)
	}

	avatars, err := fetchAvatarList()
	if err != nil {
		slog.Error("failed to fetch avatar list", logging.Err(err))
		os.Exit(ExitCodeNG)
	}

	slog.Info("fetched avatars", slog.Int("count", len(avatars)), slog.Bool("dry_run", *dryRun))

	if *dryRun {
		ids := make([]int, 0, len(avatars))
		for _, a := range avatars {
			ids = append(ids, a.AvatarId)
		}
		var existing int64
		if err := db.Model(&model.PokemonAvatar{}).Where("id IN ?", ids).Count(&existing).Error; err != nil {
			slog.Error("failed to count existing avatars", logging.Err(err))
			os.Exit(ExitCodeNG)
		}
		slog.Info(
			"avatars to save",
			slog.Int("count", len(avatars)),
			slog.Int64("new", int64(len(avatars))-existing),
			slog.Int64("existing", existing),
			slog.Bool("dry_run", true),
		)
		os.Exit(ExitCodeOK)
	}

	now := time.Now().Local()
	models := make([]*model.PokemonAvatar, 0, len(avatars))
	for _, a := range avatars {
		models = append(models, model.NewPokemonAvatar(
			a.AvatarId,
			a.Title,
			a.AvatarImage,
			a.AvatarDetail,
			now,
			now,
		))
	}

	const batchSize = 200
	tx := db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns(
			[]string{"title", "image_url", "detail", "updated_at"},
		),
	}).CreateInBatches(models, batchSize)
	if tx.Error != nil {
		slog.Error("failed to save avatars", logging.Err(tx.Error))
		os.Exit(ExitCodeNG)
	}

	slog.Info("saved avatars", slog.Int64("count", tx.RowsAffected))
	os.Exit(ExitCodeOK)
}

// fetchAvatarList は avatar_search API から全アバターを取得する。
func fetchAvatarList() ([]avatarEntry, error) {
	// http.Get(http.DefaultClient)はタイムアウトが無く、相手が応答しないとバッチが終わらない。
	resp, err := httpclient.Get(avatarSearchURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	// ブロックされているときは 403 と HTML が返る。JSON の解釈エラーより先に、
	// 原因が分かる形で止める。
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, avatarSearchMaxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > avatarSearchMaxBodyBytes {
		return nil, fmt.Errorf("response body exceeds %d bytes", avatarSearchMaxBodyBytes)
	}

	var res avatarSearchResponse
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, err
	}

	if res.Code != http.StatusOK {
		return nil, fmt.Errorf("unexpected response code: %d", res.Code)
	}

	return res.AvatarList, nil
}

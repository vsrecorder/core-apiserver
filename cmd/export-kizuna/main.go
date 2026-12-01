// export-kizuna は、本番に存在する全デッキのきずなLv.の「素の値」と、その時点のきずなLv.を
// ファイルに書き出すツール。きずなLv.の算出アルゴリズムを調整するために使う。
//
// きずなLv.はDBに保存しておらず、API（GET /users/:id/kizuna）が呼ばれるたびに計算している。
// そのため全デッキの状態を見るには、全ユーザーぶんを計算し直すしかない。本番に管理者用の
// 画面や API を設けずに済ませるため、本番機ではこのツールで書き出すだけにして、分析は
// 作業機で行う（cmd/compare-kizuna・cmd/list-kizuna）。
//
// 集計は API と同じ infrastructure.Kizuna.FindKizunaDeckAggregates と entity.CalculateKizuna を
// そのまま呼ぶ。SQL を書き直さないので、書き出した値は利用者が画面で見ている値と一致する。
//
// 対象: 退会していないユーザーの、削除されていない全デッキ（アーカイブ済みも含む）。
// デッキを1つも持たないユーザーは含めない。
//
// DB には読み取りしかしない。ユーザー1人につき集計のクエリを6本、順番に流す。
// 同時には流さないので、負荷はAPIを1人ずつ順に叩くのと同程度。気になる場合は -interval で
// ユーザーの間に待ちを入れる。
//
// 書き出すファイルについて:
//
//   - ユーザーID・デッキIDは鍵付きハッシュ（HMAC-SHA256 の先頭48ビット）で置き換える。
//     既定ではその場限りの鍵を使い、鍵はどこにも残さない（IDはファイルの中でしか意味を持たない）。
//     別の日に書き出したファイル同士でデッキを突き合わせたいときは、-key-file で鍵を固定する。
//   - デッキ名・メモの本文は含めない（メモは件数と文字数だけ）。デッキのスプライト
//     （ポケモンの種類）は一覧で見分けるために含める。スプライトの組み合わせと登録日は
//     公開デッキの画面でも見えるので、照らし合わせれば元のデッキを推定できる余地は残る。
//     登録日は日付に丸めて手がかりを減らしているが、ファイルは作業機の外へ出さないこと。
//   - 持ち主だけが読める権限（0600）で作る。拡張子を .gz にすると gzip で圧縮する。
//   - 形式は internal/kizunatool の Export。
//
// 使い方（本番機。.env を読むため core-apiserver のディレクトリで実行する）:
//
//	cd /home/ubuntu/vsrecorder/core-apiserver && make build
//
//	# 全デッキを書き出す
//	./bin/export-kizuna -out /tmp/kizuna-$(date +%Y%m%d).json.gz
//
//	# 鍵を固定して書き出す（鍵は32バイトの乱数。作業機には持ち出さない）
//	head -c 32 /dev/urandom > ~/.kizuna-export-key && chmod 600 ~/.kizuna-export-key
//	./bin/export-kizuna -out /tmp/kizuna.json.gz -key-file ~/.kizuna-export-key
//
//	# 1人だけ書き出す（動作確認用）
//	./bin/export-kizuna -out /tmp/kizuna-one.json -user-id <user_id>
//
// 書き出したら作業機へ持ってきて、本番機のファイルは消す:
//
//	scp vsrecorder.mobi:/tmp/kizuna-20261201.json.gz . && ssh vsrecorder.mobi rm /tmp/kizuna-20261201.json.gz
//
// 集計に失敗したユーザーがいても止めずに続け、ファイルは書き出す（失敗した人数は
// ファイルの failed_users とログに出す）。
//
// 終了コード: 0 = 全ユーザーを書き出した、1 = エラー（または集計に失敗したユーザーがいる）
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"time"

	"github.com/joho/godotenv"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/postgres"
	"github.com/vsrecorder/core-apiserver/internal/kizunatool"
	"github.com/vsrecorder/core-apiserver/internal/logging"
)

const appName = "export-kizuna"

const (
	ExitCodeOK = iota
	ExitCodeNG
)

// 進捗をログに出す間隔（ユーザー数）
const progressInterval = 1000

func main() {
	out := flag.String("out", "", "書き出し先のファイル（必須）。拡張子が .gz なら gzip で圧縮する")
	targetUserId := flag.String("user-id", "", "指定した場合、そのユーザーのみを書き出す")
	keyFile := flag.String("key-file", "", "IDの置き換えに使う鍵のファイル（16バイト以上）。未指定ならその場限りの鍵")
	interval := flag.Duration("interval", 0, "ユーザーごとに入れる待ち時間（例: 10ms）")

	// ログは cmd/core-apiserver と同じJSON形式に揃える。
	slog.SetDefault(logging.InitLogger(logging.Config{
		Level:   "info",
		AppName: appName,
	}))

	flag.Parse()

	if *out == "" {
		fmt.Fprintln(os.Stderr, "-out を指定してください")
		flag.Usage()
		os.Exit(ExitCodeNG)
	}

	var pseudo *kizunatool.Pseudonymizer
	var err error
	if *keyFile != "" {
		pseudo, err = kizunatool.NewPseudonymizerFromFile(*keyFile)
	} else {
		pseudo, err = kizunatool.NewRandomPseudonymizer()
	}
	if err != nil {
		slog.Error("failed to prepare pseudonym key", logging.Err(err))
		os.Exit(ExitCodeNG)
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
		slog.Error("failed to connect database", logging.Err(err))
		os.Exit(ExitCodeNG)
	}

	ctx := context.Background()

	decks, err := findDecks(ctx, db, *targetUserId)
	if err != nil {
		slog.Error("failed to list decks", logging.Err(err))
		os.Exit(ExitCodeNG)
	}
	if err := attachSprites(ctx, db, decks, *targetUserId); err != nil {
		slog.Error("failed to list deck sprites", logging.Err(err))
		os.Exit(ExitCodeNG)
	}

	slog.Info("exporting kizuna", slog.Int("target_decks", len(decks)), slog.String("out", *out))

	export := buildExport(ctx, infrastructure.NewKizuna(db), decks, pseudo, *interval)
	export.Revision = revision()

	if err := kizunatool.WriteFile(*out, export); err != nil {
		slog.Error("failed to write file", logging.Err(err))
		os.Exit(ExitCodeNG)
	}

	attrs := []any{
		slog.Int("users", len(export.Users)),
		slog.Int("decks", export.DeckCount()),
		slog.Int("failed_users", export.FailedUsers),
		slog.String("out", *out),
	}
	if export.FailedUsers > 0 {
		slog.Error("completed with failures", attrs...)
		os.Exit(ExitCodeNG)
	}
	slog.Info("completed", attrs...)

	os.Exit(ExitCodeOK)
}

// deckRow は書き出し対象のデッキ1つぶん（集計に含まれない付随情報）。
type deckRow struct {
	Id         string
	UserId     string
	CreatedAt  time.Time
	ArchivedAt sql.NullTime
	Sprites    []kizunatool.Sprite `gorm:"-"`
}

// findDecks は書き出し対象の全デッキを、ユーザーID順・登録順で返す。
// 1本のクエリで済ませ、ユーザーごとにデッキ一覧を引き直さない。
func findDecks(ctx context.Context, db *gorm.DB, userId string) ([]deckRow, error) {
	q := db.WithContext(ctx).
		Table("decks").
		Select("decks.id, decks.user_id, decks.created_at, decks.archived_at").
		Joins("JOIN users ON users.id = decks.user_id").
		Where("decks.deleted_at IS NULL AND users.deleted_at IS NULL")
	if userId != "" {
		q = q.Where("decks.user_id = ?", userId)
	}

	var rows []deckRow
	if err := q.Order("decks.user_id, decks.created_at, decks.id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

type deckSpriteRow struct {
	DeckId          string
	Position        int
	PokemonSpriteId string
}

// attachSprites は書き出し対象のデッキにスプライトを付ける。
func attachSprites(ctx context.Context, db *gorm.DB, decks []deckRow, userId string) error {
	rows, err := findDeckSprites(ctx, db, userId)
	if err != nil {
		return err
	}

	index := make(map[string]int, len(decks))
	for i, d := range decks {
		index[d.Id] = i
	}
	for _, r := range rows {
		if i, ok := index[r.DeckId]; ok {
			decks[i].Sprites = append(decks[i].Sprites, kizunatool.Sprite{Id: r.PokemonSpriteId, Position: r.Position})
		}
	}
	return nil
}

// findDeckSprites は書き出し対象のデッキのスプライトを、デッキ・枠の順に返す。
// findDecks と同じ条件（退会者・削除済みのデッキを除く）で、1本のクエリにまとめて引く
// （デッキごとに引き直さない）。
func findDeckSprites(ctx context.Context, db *gorm.DB, userId string) ([]deckSpriteRow, error) {
	q := db.WithContext(ctx).
		Table("deck_pokemon_sprites").
		Select("deck_pokemon_sprites.deck_id, deck_pokemon_sprites.position, deck_pokemon_sprites.pokemon_sprite_id").
		Joins("JOIN decks ON decks.id = deck_pokemon_sprites.deck_id").
		Joins("JOIN users ON users.id = decks.user_id").
		Where("decks.deleted_at IS NULL AND users.deleted_at IS NULL")
	if userId != "" {
		q = q.Where("decks.user_id = ?", userId)
	}

	var rows []deckSpriteRow
	if err := q.Order("deck_pokemon_sprites.deck_id, deck_pokemon_sprites.position").Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// buildExport は、ユーザーごとに API と同じ集計・算出を行って書き出す中身を作る。
// decks はユーザーID順に並んでいること（findDecks の並び）。
func buildExport(
	ctx context.Context,
	repo repository.KizunaInterface,
	decks []deckRow,
	pseudo *kizunatool.Pseudonymizer,
	interval time.Duration,
) *kizunatool.Export {
	export := &kizunatool.Export{
		FormatVersion: kizunatool.FormatVersion,
		ExportedAt:    time.Now(),
		Params:        entity.DefaultKizunaParams(),
		Users:         []*kizunatool.User{},
	}

	// ユーザーごとに区切る
	type userDecks struct {
		userId string
		decks  map[string]deckRow
	}
	var users []userDecks
	for _, d := range decks {
		if len(users) == 0 || users[len(users)-1].userId != d.UserId {
			users = append(users, userDecks{userId: d.UserId, decks: map[string]deckRow{}})
		}
		users[len(users)-1].decks[d.Id] = d
	}

	for i, u := range users {
		if i > 0 && interval > 0 {
			time.Sleep(interval)
		}
		if i > 0 && i%progressInterval == 0 {
			slog.Info("progress", slog.Int("done_users", i), slog.Int("total_users", len(users)))
		}

		// 集計はデッキ一覧も自分で引く（API と同じ結果にするため）。デッキ一覧を引いたあとに
		// 作られた・消されたデッキは、こちらの集計の側に合わせる。
		aggregates, err := repo.FindKizunaDeckAggregates(ctx, u.userId)
		if err != nil {
			// ユーザーIDはログにだけ出す（ファイルには置き換えたIDしか入れない）
			slog.Error("failed to aggregate", slog.String("user_id", u.userId), logging.Err(err))
			export.FailedUsers++
			continue
		}
		if len(aggregates) == 0 {
			continue
		}

		results := entity.CalculateKizuna(aggregates)

		user := &kizunatool.User{Id: pseudo.User(u.userId), Decks: make([]*kizunatool.Deck, 0, len(aggregates))}
		for j, a := range aggregates {
			deck := &kizunatool.Deck{
				Id:        pseudo.Deck(a.DeckId),
				Aggregate: kizunatool.NewAggregate(a),
				Level:     results[j].Level,
				Metrics:   kizunatool.NewMetrics(results[j].Metrics),
			}
			if row, ok := u.decks[a.DeckId]; ok {
				deck.CreatedAt = kizunatool.TruncateToDate(row.CreatedAt)
				deck.Archived = row.ArchivedAt.Valid
				deck.Sprites = row.Sprites
			}
			user.Decks = append(user.Decks, deck)
		}
		export.Users = append(export.Users, user)
	}

	return export
}

// revision はこのバイナリをビルドしたコミット（go build が埋め込む vcs.revision）。
func revision() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	rev, dirty := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if dirty && rev != "" {
		rev += "-dirty"
	}
	return rev
}

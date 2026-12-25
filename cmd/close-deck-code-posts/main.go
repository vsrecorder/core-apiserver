// close-deck-code-posts は、みんなの公開デッキの提供の終了(2026-12-25)にともない、取り下げていない
// 投稿(deck_code_posts)をまとめて取り下げる運用コマンド。API(/deck_code_posts)は提供の終了と
// 同時に外したので、公開中のまま残った投稿を閉じる口はこのコマンドだけになる。
//
// 判定基準:
//
//   - 対象は「取り下げていない投稿」(unpublished_at IS NULL)。運営が非表示にした投稿(hidden_at)も
//     枠を占有したままなので対象に含める。
//   - 取り下げは、投稿者が自分で取り下げたとき(infrastructure.DeckCodePost の unpublishWhere)と
//     同じ形にそろえる。その投稿のいいね(deck_code_post_likes)を消し、unpublished_at と updated_at に
//     実行時刻を入れる。「取り下げた投稿にいいねは残らない」というこれまでの状態を保つため。
//     取り込みの記録(deck_code_post_imports)は、ふだんの取り下げと同じく残す。
//   - デッキ・デッキコード・対戦記録には触らない(投稿はそれらへの参照で、本体は別のテーブル)。
//   - -user-id を付けると、その投稿者の投稿だけを対象にする(先に 1 人ぶんだけ流して確かめるとき)。
//
// 冪等性: 取り下げ済みの投稿は対象にならないので、何度実行しても 2 回目以降は 0 件で終わる。
// いいねの削除と取り下げは 1 つのトランザクションで行い、途中で失敗したら何も変わらない。
//
// いいねは消すと戻せない。実行の前に、3 つのテーブル(deck_code_posts / deck_code_post_likes /
// deck_code_post_imports)を pg_dump --data-only で控えておくこと。
//
// 使い方:
//
//	# 対象の投稿を確認する(既定は dry-run。書き込みなし)
//	go run ./cmd/close-deck-code-posts
//
//	# 1 人ぶんだけ取り下げる
//	go run ./cmd/close-deck-code-posts -user-id <user_id> -dry-run=false
//
//	# すべて取り下げる
//	go run ./cmd/close-deck-code-posts -dry-run=false
package main

import (
	"flag"
	"log/slog"
	"os"
	"time"

	"github.com/joho/godotenv"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/infrastructure/postgres"
	"github.com/vsrecorder/core-apiserver/internal/logging"
)

const appName = "close-deck-code-posts"

const (
	ExitCodeOK = iota
	ExitCodeNG
)

// target は取り下げる投稿。ログに残して、あとから「何を閉じたか」を追えるだけの列を持つ。
type target struct {
	ID          string
	UserId      string
	DeckName    string
	Code        string
	PublishedAt time.Time
	HiddenAt    *time.Time
	LikeCount   int64
}

// activeCondition は「取り下げていない投稿」の WHERE 句と、その引数を返す。userId が空でなければ
// その投稿者に絞る。column は列名の前に付ける表の別名("p." など。付けないなら空文字)。
// 一覧(fetchTargets)と書き込み(closeAll)で同じ条件を使い、見せた対象と閉じる対象がずれないようにする。
func activeCondition(column string, userId string) (string, []any) {
	condition := column + "unpublished_at IS NULL"
	args := []any{}
	if userId != "" {
		condition += " AND " + column + "user_id = ?"
		args = append(args, userId)
	}

	return condition, args
}

// fetchTargets は取り下げていない投稿を、公開日時の新しい順に返す。
// デッキ・デッキコードは外部結合にする(万一どちらかが欠けた投稿があっても、一覧から落とさない)。
func fetchTargets(db *gorm.DB, userId string) ([]target, error) {
	condition, args := activeCondition("p.", userId)

	var targets []target
	tx := db.Raw(
		"SELECT p.id AS id, p.user_id AS user_id, COALESCE(d.name, '') AS deck_name, COALESCE(c.code, '') AS code, "+
			"p.published_at AS published_at, p.hidden_at AS hidden_at, "+
			"(SELECT COUNT(*) FROM deck_code_post_likes l WHERE l.post_id = p.id) AS like_count "+
			"FROM deck_code_posts p "+
			"LEFT JOIN decks d ON d.id = p.deck_id "+
			"LEFT JOIN deck_codes c ON c.id = p.deck_code_id "+
			"WHERE "+condition+" "+
			"ORDER BY p.published_at DESC, p.id DESC",
		args...,
	).Scan(&targets)
	if tx.Error != nil {
		return nil, tx.Error
	}
	if targets == nil {
		targets = []target{}
	}

	return targets, nil
}

// closeAll は取り下げていない投稿をすべて取り下げ、そのいいねを消す。
// 取り下げた投稿の数と、消したいいねの数を返す。
func closeAll(db *gorm.DB, userId string, at time.Time) (posts int64, likes int64, err error) {
	condition, args := activeCondition("", userId)

	err = db.Transaction(func(tx *gorm.DB) error {
		// いいねは投稿を取り下げる前に消す(取り下げ後は unpublished_at IS NULL の条件で拾えなくなる)
		deleted := tx.Exec(
			"DELETE FROM deck_code_post_likes WHERE post_id IN (SELECT id FROM deck_code_posts WHERE "+condition+")",
			args...,
		)
		if deleted.Error != nil {
			return deleted.Error
		}
		likes = deleted.RowsAffected

		updated := tx.Exec(
			"UPDATE deck_code_posts SET unpublished_at = ?, updated_at = ? WHERE "+condition,
			append([]any{at, at}, args...)...,
		)
		if updated.Error != nil {
			return updated.Error
		}
		posts = updated.RowsAffected

		return nil
	})
	if err != nil {
		return 0, 0, err
	}

	return posts, likes, nil
}

func describe(t target) string {
	state := "visible"
	if t.HiddenAt != nil {
		state = "hidden since " + t.HiddenAt.Format(time.RFC3339)
	}

	return t.ID + " user=" + t.UserId + " deck=" + t.DeckName + " code=" + t.Code +
		" published=" + t.PublishedAt.Format(time.RFC3339) + " (" + state + ")"
}

// summarize は対象の投稿から、投稿者の人数といいねの合計を数える。
func summarize(targets []target) (users int, likes int64) {
	seen := map[string]struct{}{}
	for _, t := range targets {
		seen[t.UserId] = struct{}{}
		likes += t.LikeCount
	}

	return len(seen), likes
}

func main() {
	// ログは cmd/core-apiserver と同じJSON形式に揃える。これを呼ばないと slog の
	// 既定ハンドラ(テキスト)のままになり、ほかのバッチと読み方が変わる。
	slog.SetDefault(logging.InitLogger(logging.Config{
		Level:   "info",
		AppName: appName,
	}))

	dryRun := flag.Bool("dry-run", true, "true の場合、書き込みは行わず対象の確認のみ行う")
	userId := flag.String("user-id", "", "指定した場合、その投稿者の投稿だけを対象にする")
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

	targets, err := fetchTargets(db, *userId)
	if err != nil {
		slog.Error("failed to query deck code posts", logging.Err(err))
		os.Exit(ExitCodeNG)
	}

	for _, t := range targets {
		slog.Info("closing post",
			slog.String("post", describe(t)), slog.Int64("likes", t.LikeCount), slog.Bool("dry_run", *dryRun))
	}

	users, likes := summarize(targets)
	// dry-run と対象は属性で出す(メッセージを分岐させると grep の条件が増える)
	batchAttrs := []any{
		slog.String("target_user_id", *userId),
		slog.Int("planned_posts", len(targets)),
		slog.Int("planned_users", users),
		slog.Int64("planned_likes", likes),
		slog.Bool("dry_run", *dryRun),
	}

	if *dryRun {
		slog.Info("completed: no changes were made", batchAttrs...)
		os.Exit(ExitCodeOK)
	}

	closedPosts, deletedLikes, err := closeAll(db, *userId, time.Now().Local())
	if err != nil {
		slog.Error("failed to close deck code posts", append(batchAttrs, logging.Err(err))...)
		os.Exit(ExitCodeNG)
	}

	slog.Info("completed", append(batchAttrs,
		slog.Int64("closed_posts", closedPosts), slog.Int64("deleted_likes", deletedLikes))...)
	os.Exit(ExitCodeOK)
}

package infrastructure

// 実Postgresに対するリポジトリ層のスモークテスト。
//
// sqlmockのテストは「GORMが生成するSQL文字列」しか検証できず、db/schema.sql との
// 整合(テーブル名・カラム名・型)は保証されない。ここでは実DBへ読み書きして
// スキーマとの整合を最低限確認する。
//
// 実行には VSRECORDER_TEST_DATABASE_URL(gormのpostgres DSN)が必要で、
// 未設定の場合はスキップされる。`make integration-test` で使い捨てのPostgresを
// 起動してスキーマ適用〜実行〜破棄まで行える。
import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

func setupIntegrationDB(t *testing.T, truncateTables ...string) *gorm.DB {
	t.Helper()

	dsn := os.Getenv("VSRECORDER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("VSRECORDER_TEST_DATABASE_URL が未設定のためスキップ(make integration-test で実行できます)")
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)

	for _, table := range truncateTables {
		require.NoError(t, db.Exec("TRUNCATE TABLE "+table+" CASCADE").Error)
	}

	return db
}

// insertOfficialEvents は記録から参照させる公式イベントを入れる。
// records.official_event_id は official_events への外部キーなので、記録より先に行が要る。
// 中身を見ないテスト用で、既にある行はそのまま残す。
func insertOfficialEvents(t *testing.T, db *gorm.DB, ids ...uint) {
	t.Helper()

	for _, id := range ids {
		require.NoError(t, db.Exec(
			`INSERT INTO official_events (id, title, address, date) VALUES (?, 'テスト大会', '東京都', '2026-08-14') ON CONFLICT (id) DO NOTHING`, id,
		).Error)
	}
}

func TestIntegrationUserRepository(t *testing.T) {
	db := setupIntegrationDB(t, "users")
	r := NewUser(db)

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	createdAt := time.Now().Local().Truncate(time.Microsecond)

	t.Run("正常系_保存したユーザを取得できる", func(t *testing.T) {
		user := entity.NewUser(uid, createdAt, "テストユーザ", "https://example.com/image.png")

		require.NoError(t, r.Save(context.Background(), user))

		ret, err := r.FindById(context.Background(), uid)

		require.NoError(t, err)
		require.Equal(t, uid, ret.ID)
		require.Equal(t, "テストユーザ", ret.Name)
		require.Equal(t, "https://example.com/image.png", ret.ImageURL)
	})

	t.Run("正常系_削除したユーザはErrRecordNotFoundになる", func(t *testing.T) {
		require.NoError(t, r.Delete(context.Background(), uid))

		_, err := r.FindById(context.Background(), uid)

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})
}

func TestIntegrationNotificationRepository(t *testing.T) {
	db := setupIntegrationDB(t, "notifications")
	r := NewNotification(db)

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	createdAt := time.Now().Local().Truncate(time.Microsecond)

	t.Run("正常系_保存と取得と既読化が一連で動作する", func(t *testing.T) {
		id1 := "01HD7Y3K8D6FDHMHTZ2GT41TN1"
		id2 := "01HD7Y3K8D6FDHMHTZ2GT41TN2"

		n1 := entity.NewNotification(id1, createdAt, uid, "badge", "タイトル1", "本文1", "/badges")
		n2 := entity.NewNotification(id2, createdAt, uid, "designation", "タイトル2", "本文2", "")

		require.NoError(t, r.Save(context.Background(), n1))
		require.NoError(t, r.Save(context.Background(), n2))

		// created_atが同一のときはid降順で安定して返る
		ret, err := r.FindByUserId(context.Background(), uid, 10)
		require.NoError(t, err)
		require.Len(t, ret, 2)
		require.Equal(t, id2, ret[0].ID)
		require.Equal(t, id1, ret[1].ID)

		count, err := r.CountUnreadByUserId(context.Background(), uid)
		require.NoError(t, err)
		require.Equal(t, 2, count)

		require.NoError(t, r.MarkAsRead(context.Background(), id1, uid))

		count, err = r.CountUnreadByUserId(context.Background(), uid)
		require.NoError(t, err)
		require.Equal(t, 1, count)

		require.NoError(t, r.MarkAllAsReadByUserId(context.Background(), uid))

		count, err = r.CountUnreadByUserId(context.Background(), uid)
		require.NoError(t, err)
		require.Zero(t, count)
	})

	t.Run("異常系_他人の通知の既読化はErrRecordNotFoundになる", func(t *testing.T) {
		err := r.MarkAsRead(context.Background(), "01HD7Y3K8D6FDHMHTZ2GT41TN1", "KBp7roRDZobZg1t0OPzFR1kvLeO2")

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})

	// 既読の印と既読の時刻は必ずそろう(2026-12-18 に、時刻の無い既読の通知が 128 件見つかった)
	t.Run("正常系_既読の印と既読の時刻がいつもそろう", func(t *testing.T) {
		readAtOf := func(id string) (bool, *time.Time) {
			var row struct {
				IsRead bool
				ReadAt *time.Time
			}
			require.NoError(t, db.Raw(`SELECT is_read, read_at FROM notifications WHERE id = ?`, id).Scan(&row).Error)
			return row.IsRead, row.ReadAt
		}

		// 既読として作り、時刻を渡さない → 作成日時が既読の時刻になる
		id := "01HD7Y3K8D6FDHMHTZ2GT41TN3"
		n := entity.NewNotification(id, createdAt, uid, "badge", "タイトル3", "本文3", "/badges")
		n.IsRead = true
		require.NoError(t, r.Save(context.Background(), n))
		isRead, readAt := readAtOf(id)
		require.True(t, isRead)
		require.NotNil(t, readAt)
		require.True(t, readAt.Equal(createdAt))

		// 内容の上書きで未読に戻す → 時刻も消える
		require.NoError(t, r.UpdateContent(context.Background(), id, createdAt, "タイトル3", "本文3", false))
		isRead, readAt = readAtOf(id)
		require.False(t, isRead)
		require.Nil(t, readAt)

		// 内容の上書きで既読にする → 作成日時(上書き後)が既読の時刻になる
		newCreatedAt := createdAt.Add(-time.Hour)
		require.NoError(t, r.UpdateContent(context.Background(), id, newCreatedAt, "タイトル3", "本文3", true))
		isRead, readAt = readAtOf(id)
		require.True(t, isRead)
		require.NotNil(t, readAt)
		require.True(t, readAt.Equal(newCreatedAt))

		// すでに既読の時刻があれば、上書きしても変えない
		require.NoError(t, r.UpdateContent(context.Background(), id, createdAt, "タイトル3", "本文3", true))
		_, readAt = readAtOf(id)
		require.True(t, readAt.Equal(newCreatedAt))
	})

}

// 記録本体・タグ・バッジ・通知の書き込みが、ctx のトランザクションに実際に参加して
// いることを実DBで確かめる。参加していないと、usecase 側でトランザクションに包んでも
// 片方だけコミットされ、「記録は保存されたのにエラーが返る(=作り直しで二重登録)」や
// 「バッジは付与されたのに通知が無い(=通知が二度と作られない)」が起きる。
func TestIntegrationWriteJoinsTransaction(t *testing.T) {
	db := setupIntegrationDB(t, "user_badges", "notifications", "match_tags", "matches", "record_tags", "records", "deck_code_tags", "deck_codes", "decks")
	tm := NewTransactionManager(db)
	records := NewRecord(db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	userBadges := NewUserBadge(db)
	notifications := NewNotification(db)

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	now := time.Now().Local().Truncate(time.Microsecond)
	errIntentional := errors.New("intentional")

	// 記録が指す公式イベント
	insertOfficialEvents(t, db, 1)

	t.Run("正常系_記録の保存はロールバックの対象になる", func(t *testing.T) {
		record := entity.NewRecord("rec-tx-1", now, 1, "", "", "", uid, "", "", now, false, false, entity.RegulationIdStandard, "", "")

		err := tm.Do(context.Background(), func(ctx context.Context) error {
			if err := records.Save(ctx, record); err != nil {
				return err
			}
			// 後続(タグの付与など)が失敗した状況を作る
			return errIntentional
		})
		require.ErrorIs(t, err, errIntentional)

		_, err = records.FindById(context.Background(), "rec-tx-1")
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})

	t.Run("正常系_バッジ付与と獲得通知はまとめてロールバックされる", func(t *testing.T) {
		// badge_definitions は schema.sql の初期データを使う
		var definitionId string
		require.NoError(t, db.Table("badge_definitions").Limit(1).Pluck("id", &definitionId).Error)
		require.NotEmpty(t, definitionId)

		err := tm.Do(context.Background(), func(ctx context.Context) error {
			if err := userBadges.Save(ctx, entity.NewUserBadge("ub-tx-1", now, uid, definitionId, "", now)); err != nil {
				return err
			}
			// 通知の保存が失敗した状況を作る
			return errIntentional
		})
		require.ErrorIs(t, err, errIntentional)

		badges, err := userBadges.FindByUserId(context.Background(), uid)
		require.NoError(t, err)
		require.Empty(t, badges)
	})

	t.Run("正常系_対戦結果の保存はロールバックの対象になる", func(t *testing.T) {
		matches := NewMatch(db)

		record := entity.NewRecord("rec-tx-2", now, 1, "", "", "", uid, "", "", now, false, false, entity.RegulationIdStandard, "", "")
		require.NoError(t, records.Save(context.Background(), record))

		match := entity.NewMatch("mat-tx-1", now, "rec-tx-2", "", "", uid, "", false, false, false, false, false, false, true, false, false, "", "", nil, nil)

		err := tm.Do(context.Background(), func(ctx context.Context) error {
			if err := matches.Create(ctx, match); err != nil {
				return err
			}
			return errIntentional
		})
		require.ErrorIs(t, err, errIntentional)

		_, err = matches.FindById(context.Background(), "mat-tx-1")
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})

	t.Run("正常系_デッキの保存はロールバックの対象になる", func(t *testing.T) {
		decks := NewDeck(db)

		deck := entity.NewDeck("deck-tx-1", now, time.Time{}, time.Time{}, uid, "テストデッキ", false, nil, nil)

		err := tm.Do(context.Background(), func(ctx context.Context) error {
			if err := decks.Save(ctx, deck); err != nil {
				return err
			}
			return errIntentional
		})
		require.ErrorIs(t, err, errIntentional)

		_, err = decks.FindById(context.Background(), "deck-tx-1")
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})

	t.Run("正常系_デッキコードの保存はロールバックの対象になる", func(t *testing.T) {
		decks := NewDeck(db)
		deckCodes := NewDeckCode(db)

		deck := entity.NewDeck("deck-tx-2", now, time.Time{}, time.Time{}, uid, "テストデッキ", false, nil, nil)
		require.NoError(t, decks.Save(context.Background(), deck))

		deckCode := entity.NewDeckCode("dc-tx-1", now, uid, "deck-tx-2", "abcd", false, "")

		err := tm.Do(context.Background(), func(ctx context.Context) error {
			if err := deckCodes.Save(ctx, deckCode); err != nil {
				return err
			}
			return errIntentional
		})
		require.ErrorIs(t, err, errIntentional)

		_, err = deckCodes.FindById(context.Background(), "dc-tx-1")
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})

	t.Run("正常系_通知の保存もロールバックの対象になる", func(t *testing.T) {
		err := tm.Do(context.Background(), func(ctx context.Context) error {
			n := entity.NewNotification("ntf-tx-1", now, uid, "badge", "タイトル", "本文", "/users")
			if err := notifications.Save(ctx, n); err != nil {
				return err
			}
			return errIntentional
		})
		require.ErrorIs(t, err, errIntentional)

		ret, err := notifications.FindByUserId(context.Background(), uid, 10)
		require.NoError(t, err)
		require.Empty(t, ret)
	})
}

func TestIntegrationBadgeStatsRepository(t *testing.T) {
	db := setupIntegrationDB(t, "matches", "records")
	r := NewBadgeStats(db)

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	// 2026シーズン(9月始まり)の範囲と、その中に入る日時
	fromDate := time.Date(2025, 9, 1, 0, 0, 0, 0, time.Local)
	toDate := time.Date(2026, 9, 1, 0, 0, 0, 0, time.Local)
	inSeason := time.Date(2026, 6, 15, 12, 0, 0, 0, time.Local).Truncate(time.Microsecond)

	// 対戦日を入力した記録
	require.NoError(t, db.Create(&model.Record{
		ID: "rec-bs1", CreatedAt: inSeason, UpdatedAt: inSeason, UserId: uid, EventDate: inSeason,
	}).Error)
	// 対戦日がNULLの記録(GORMモデルが非ポインタのtime.Timeなので生SQLで入れる)
	require.NoError(t, db.Exec(
		`INSERT INTO records (id, created_at, updated_at, user_id, event_date) VALUES (?, ?, ?, ?, NULL)`,
		"rec-bs2", inSeason, inSeason, uid,
	).Error)
	// 対戦日がゼロ値(0001-01-01)で保存された記録。GORM経由でEventDateを省略するとこうなる
	require.NoError(t, db.Create(&model.Record{
		ID: "rec-bs3", CreatedAt: inSeason, UpdatedAt: inSeason, UserId: uid,
	}).Error)

	for _, recordId := range []string{"rec-bs1", "rec-bs2", "rec-bs3"} {
		require.NoError(t, db.Create(&model.Match{
			ID: "mat-" + recordId, CreatedAt: inSeason, UpdatedAt: inSeason, RecordId: recordId, UserId: uid,
		}).Error)
	}

	// 対戦日が未入力(NULL・ゼロ値)の記録も created_at を基準日としてシーズンに含める。
	// event_date だけで絞ると、週次ストリーク(日付一覧)には入るのに件数からは落ちてしまう。
	t.Run("正常系_対戦日が未入力の記録もcreated_at基準でシーズンに含まれる", func(t *testing.T) {
		count, err := r.CountRecordsByUserId(context.Background(), uid, fromDate, toDate)
		require.NoError(t, err)
		require.Equal(t, 3, count)

		dates, err := r.FindRecordDatesByUserId(context.Background(), uid, fromDate, toDate)
		require.NoError(t, err)
		require.Len(t, dates, 3)

		matchCount, err := r.CountMatchesByUserId(context.Background(), uid, fromDate, toDate)
		require.NoError(t, err)
		require.Equal(t, 3, matchCount)

		matchDates, err := r.FindMatchDatesByUserId(context.Background(), uid, fromDate, toDate)
		require.NoError(t, err)
		require.Len(t, matchDates, 3)
	})

	t.Run("正常系_シーズン範囲外の記録は含めない", func(t *testing.T) {
		outOfSeason := time.Date(2025, 6, 15, 12, 0, 0, 0, time.Local)
		require.NoError(t, db.Exec(
			`INSERT INTO records (id, created_at, updated_at, user_id, event_date) VALUES (?, ?, ?, ?, NULL)`,
			"rec-bs4", outOfSeason, outOfSeason, uid,
		).Error)

		count, err := r.CountRecordsByUserId(context.Background(), uid, fromDate, toDate)
		require.NoError(t, err)
		require.Equal(t, 3, count)

		// 期間を指定しなければ全期間が対象になる
		allCount, err := r.CountRecordsByUserId(context.Background(), uid, time.Time{}, time.Time{})
		require.NoError(t, err)
		require.Equal(t, 4, allCount)
	})
}

func TestIntegrationUnofficialEventRepository(t *testing.T) {
	db := setupIntegrationDB(t, "unofficial_events")
	r := NewUnofficialEvent(db)

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	id := "01HD7Y3K8D6FDHMHTZ2GT41TU1"

	t.Run("正常系_保存したイベントを取得できる", func(t *testing.T) {
		date := time.Date(2026, 7, 18, 0, 0, 0, 0, time.Local)
		event := entity.NewUnofficialEvent(id, uid, "自主大会", date)

		require.NoError(t, r.Save(context.Background(), event))

		ret, err := r.FindById(context.Background(), id)

		require.NoError(t, err)
		require.Equal(t, id, ret.ID)
		require.Equal(t, "自主大会", ret.Title)
		// dateカラム(時刻なし)として保存されるため日付のみ一致を確認する
		require.Equal(t, date.Format(time.DateOnly), ret.Date.Format(time.DateOnly))
	})

	t.Run("正常系_更新してもcreated_atは変わらない", func(t *testing.T) {
		before, err := r.FindById(context.Background(), id)
		require.NoError(t, err)
		require.False(t, before.CreatedAt.IsZero())

		// 取得した内容をそのまま引き継いで更新する(自由形式イベントの編集と同じ流れ)。
		// created_atを渡さずSaveするとGORMが全カラムを書き戻して更新時刻で潰れるため、
		// 実DBでも保持されることを確認する。
		date := time.Date(2026, 8, 1, 0, 0, 0, 0, time.Local)
		updated := entity.NewUnofficialEvent(id, uid, "身内対戦会", date)
		updated.CreatedAt = before.CreatedAt

		require.NoError(t, r.Save(context.Background(), updated))

		ret, err := r.FindById(context.Background(), id)

		require.NoError(t, err)
		require.Equal(t, "身内対戦会", ret.Title)
		require.Equal(t, date.Format(time.DateOnly), ret.Date.Format(time.DateOnly))
		require.WithinDuration(t, before.CreatedAt, ret.CreatedAt, time.Second)
	})

	t.Run("正常系_削除したイベントは取得できない", func(t *testing.T) {
		deletedId := "01HD7Y3K8D6FDHMHTZ2GT41TU2"
		event := entity.NewUnofficialEvent(deletedId, uid, "削除する自主大会", time.Now().Local())
		require.NoError(t, r.Save(context.Background(), event))

		require.NoError(t, r.Delete(context.Background(), deletedId))

		_, err := r.FindById(context.Background(), deletedId)

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})

	t.Run("異常系_存在しないIDはErrRecordNotFoundになる", func(t *testing.T) {
		_, err := r.FindById(context.Background(), "01HD7Y3K8D6FDHMHTZ2GT41TU9")

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})
}

// 記録を消すと、紐づく自由形式イベントも一緒に消す。ただし消すのは記録の持ち主のイベントだけ。
// 他人のイベントを指している記録を消しても相手のイベントが残ることを、実DBで確認する
// (usecase は他人のイベントを紐づけさせないが、それより前に作られた記録にも効かせるため)。
func TestIntegrationRecordDeleteUnofficialEvent(t *testing.T) {
	db := setupIntegrationDB(t, "games", "matches", "records", "unofficial_events")

	const (
		owner = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		other = "CeQ0Oa6ISjaUVbmKpxFeZJ3SZFr2"
	)

	ctx := context.Background()
	records := NewRecord(db, slog.Default())
	events := NewUnofficialEvent(db)
	now := time.Now().Local().Truncate(time.Microsecond)

	saveRecord := func(t *testing.T, id string, userId string, unofficialEventId string) {
		t.Helper()

		require.NoError(t, records.Save(ctx, entity.NewRecord(
			id, now, 0, "", "", unofficialEventId, userId, "", "", now, false, false,
			entity.RegulationIdStandard, "", "",
		)))
	}

	t.Run("正常系_記録を消すと本人の自由形式イベントも消える", func(t *testing.T) {
		require.NoError(t, events.Save(ctx, entity.NewUnofficialEvent("ue-own-1", owner, "自主大会", now)))
		saveRecord(t, "rec-ue-own-1", owner, "ue-own-1")

		require.NoError(t, records.Delete(ctx, "rec-ue-own-1"))

		_, err := events.FindById(ctx, "ue-own-1")
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})

	t.Run("正常系_他人の自由形式イベントを指す記録を消しても相手のイベントは残る", func(t *testing.T) {
		require.NoError(t, events.Save(ctx, entity.NewUnofficialEvent("ue-other-1", other, "相手の自主大会", now)))
		saveRecord(t, "rec-ue-other-1", owner, "ue-other-1")

		require.NoError(t, records.Delete(ctx, "rec-ue-other-1"))

		// 記録そのものは消える
		_, err := records.FindById(ctx, "rec-ue-other-1")
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)

		// 相手のイベントは残る
		ret, err := events.FindById(ctx, "ue-other-1")
		require.NoError(t, err)
		require.Equal(t, other, ret.UserId)
		require.Equal(t, "相手の自主大会", ret.Title)
	})
}

// Tonamel大会情報のキャッシュ(tonamel_events)への保存・バッチ参照を実DBで確認する。
// sqlmockではSQL文字列しか見られず、schema.sqlとの整合(TEXT型・upsert)は保証されない。
func TestIntegrationTonamelEventStore(t *testing.T) {
	db := setupIntegrationDB(t, "tonamel_events")
	r := NewTonamelEventStore(db)
	ctx := context.Background()

	t.Run("正常系_保存した大会をFindByIdsでまとめて取得できる", func(t *testing.T) {
		require.NoError(t, r.Save(ctx, entity.NewTonamelEvent("61ozP", "大会A", "説明A", "https://example.com/a.png")))
		require.NoError(t, r.Save(ctx, entity.NewTonamelEvent("OakZc", "大会B", "", "")))

		// 存在しないIDを混ぜても、あるものだけ返る(無いものはエラーにしない)
		ret, err := r.FindByIds(ctx, []string{"61ozP", "OakZc", "nothere"})

		require.NoError(t, err)
		require.Len(t, ret, 2)

		byId := map[string]*entity.TonamelEvent{}
		for _, e := range ret {
			byId[e.ID] = e
		}
		require.Equal(t, "大会A", byId["61ozP"].Title)
		require.Equal(t, "説明A", byId["61ozP"].Description)
		require.Equal(t, "https://example.com/a.png", byId["61ozP"].Image)
		require.Equal(t, "大会B", byId["OakZc"].Title)
	})

	t.Run("正常系_同じIDのSaveは上書きになる", func(t *testing.T) {
		require.NoError(t, r.Save(ctx, entity.NewTonamelEvent("61ozP", "大会A改", "説明A改", "https://example.com/a2.png")))

		ret, err := r.FindByIds(ctx, []string{"61ozP"})

		require.NoError(t, err)
		require.Len(t, ret, 1)
		require.Equal(t, "大会A改", ret[0].Title)
		require.Equal(t, "説明A改", ret[0].Description)
	})

	t.Run("正常系_空スライスは空を返す", func(t *testing.T) {
		ret, err := r.FindByIds(ctx, []string{})

		require.NoError(t, err)
		require.Empty(t, ret)
	})
}

// 「見る」利用の日次シグナル(user_daily_activities)のupsertを実DBで確認する。
// (user_id, date, category)のPKで1日1行に収れんすること、カテゴリが違えば別行になること、
// 再訪でsignal_countが積まれることは、閲覧WAU・記録経験者の4層分解
// (USER_DAILY_ACTIVITIES_PLAN.md §7)の前提になる。
// sqlmockではSQL文字列しか見られないため、実際に行がどう残るかをここで検証する。
func TestIntegrationUserDailyActivityRepository(t *testing.T) {
	db := setupIntegrationDB(t, "user_daily_activities")
	r := NewUserDailyActivity(db)
	ctx := context.Background()

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	morning := time.Date(2026, 8, 4, 10, 0, 0, 0, time.Local)
	night := time.Date(2026, 8, 4, 21, 30, 0, 0, time.Local)

	// サブテスト間で干渉しないよう、ケースごとに別の日付を使う
	day1 := time.Date(2026, 8, 4, 0, 0, 0, 0, time.Local)
	day2 := time.Date(2026, 8, 5, 0, 0, 0, 0, time.Local)
	day3 := time.Date(2026, 8, 6, 0, 0, 0, 0, time.Local)

	countOf := func(t *testing.T, date time.Time) int64 {
		t.Helper()

		var count int64
		require.NoError(t, db.Model(&model.UserDailyActivity{}).
			Where("user_id = ? AND date = ?", uid, date).Count(&count).Error)

		return count
	}

	findOne := func(t *testing.T, date time.Time, category string) model.UserDailyActivity {
		t.Helper()

		var m model.UserDailyActivity
		require.NoError(t, db.Where("user_id = ? AND date = ? AND category = ?", uid, date, category).
			First(&m).Error)

		return m
	}

	t.Run("正常系_同日同カテゴリの再訪は1行のままsignal_countが積まれる", func(t *testing.T) {
		require.NoError(t, r.Touch(ctx, []*entity.UserDailyActivity{
			entity.NewUserDailyActivity(uid, day1, entity.UserDailyActivityCategoryVisit, morning),
		}))
		require.NoError(t, r.Touch(ctx, []*entity.UserDailyActivity{
			entity.NewUserDailyActivity(uid, day1, entity.UserDailyActivityCategoryVisit, night),
		}))

		require.Equal(t, int64(1), countOf(t, day1))

		m := findOne(t, day1, entity.UserDailyActivityCategoryVisit)
		require.Equal(t, 2, m.SignalCount)
		// updated_atは最後のシグナル時刻へ更新する(通知→来訪の遅延測定に使うため)
		require.Equal(t, night, m.UpdatedAt.Local())
	})

	t.Run("正常系_同日でもカテゴリが違えば別行になる", func(t *testing.T) {
		require.NoError(t, r.Touch(ctx, []*entity.UserDailyActivity{
			entity.NewUserDailyActivity(uid, day2, entity.UserDailyActivityCategoryVisit, morning),
			entity.NewUserDailyActivity(uid, day2, entity.UserDailyActivityCategoryReview, morning),
		}))

		require.Equal(t, int64(2), countOf(t, day2))
		require.Equal(t, 1, findOne(t, day2, entity.UserDailyActivityCategoryVisit).SignalCount)
		require.Equal(t, 1, findOne(t, day2, entity.UserDailyActivityCategoryReview).SignalCount)
	})

	t.Run("正常系_reviewだけが届いても行は作られる", func(t *testing.T) {
		// 「その日開いたか」は行の存在で判定するため(visit行の有無では判定しない)、
		// visitのビーコンが落ちてreviewだけ届いた場合も訪問として数えられる必要がある。
		require.NoError(t, r.Touch(ctx, []*entity.UserDailyActivity{
			entity.NewUserDailyActivity(uid, day3, entity.UserDailyActivityCategoryReview, morning),
		}))

		require.Equal(t, int64(1), countOf(t, day3))
		require.Equal(t, 1, findOne(t, day3, entity.UserDailyActivityCategoryReview).SignalCount)
	})
}

// 退会時の一括削除(DeleteByUserId)が、退会者の関連データを漏れなく消し、かつ
// 他ユーザのデータを巻き込まないことを実DBで確認する。
// 一括削除はサブクエリで対象を絞るため、条件を1つ間違えると他人のデータまで
// 消えうる。sqlmockではSQL文字列しか見られないので、ここで実際の結果を検証する。
func TestIntegrationDeleteByUserId(t *testing.T) {
	db := setupIntegrationDB(t,
		"match_pokemon_sprites", "deck_pokemon_sprites", "deck_code_pokemon_sprites",
		"match_tags", "record_tags", "deck_code_tags", "deck_tags", "tags",
		"user_favorite_decks", "user_streaks", "user_daily_activities",
		"user_badges", "user_environment_badges", "notifications", "users_players",
		"user_acquisitions", "user_gyms", "api_tokens",
		"games", "matches", "records", "deck_codes", "decks", "unofficial_events",
		"pokemon_sprites",
	)

	const (
		withdrawUid = "zor5SLfEfwfZ90yRVXzlxBEFARy2" // 退会するユーザ
		otherUid    = "CeQ0Oa9g9uRThL11lj4l45VAg8p1" // 無関係なユーザ
	)

	now := time.Now().Local().Truncate(time.Microsecond)

	// --- 退会者のデータ
	// デッキ2つ(うち1つはアーカイブ済み)と、それぞれに紐づくデッキコード
	require.NoError(t, db.Create(&model.Deck{ID: "deck-w1", CreatedAt: now, UpdatedAt: now, UserId: withdrawUid, Name: "デッキ1"}).Error)
	require.NoError(t, db.Create(&model.Deck{ID: "deck-w2", CreatedAt: now, UpdatedAt: now, UserId: withdrawUid, Name: "デッキ2", ArchivedAt: sql.NullTime{Time: now, Valid: true}}).Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-w1", CreatedAt: now, UpdatedAt: now, UserId: withdrawUid, DeckId: "deck-w1", Code: "aaaa"}).Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-w2", CreatedAt: now, UpdatedAt: now, UserId: withdrawUid, DeckId: "deck-w2", Code: "bbbb"}).Error)

	// 自由形式イベントを参照する記録と、通常の記録
	require.NoError(t, db.Create(&model.UnofficialEvent{ID: "ue-w1", CreatedAt: now, UpdatedAt: now, UserId: withdrawUid, Title: "自主大会", Date: now}).Error)
	require.NoError(t, db.Create(&model.Record{ID: "rec-w1", CreatedAt: now, UpdatedAt: now, UserId: withdrawUid, DeckId: "deck-w1", EventDate: now, UnofficialEventId: "ue-w1"}).Error)
	require.NoError(t, db.Create(&model.Record{ID: "rec-w2", CreatedAt: now, UpdatedAt: now, UserId: withdrawUid, DeckId: "deck-w1", EventDate: now}).Error)

	require.NoError(t, db.Create(&model.Match{ID: "mat-w1", CreatedAt: now, UpdatedAt: now, RecordId: "rec-w1", UserId: withdrawUid}).Error)
	require.NoError(t, db.Create(&model.Match{ID: "mat-w2", CreatedAt: now, UpdatedAt: now, RecordId: "rec-w2", UserId: withdrawUid}).Error)
	require.NoError(t, db.Create(&model.Game{ID: "gam-w1", CreatedAt: now, UpdatedAt: now, MatchId: "mat-w1", UserId: withdrawUid}).Error)
	require.NoError(t, db.Create(&model.Game{ID: "gam-w2", CreatedAt: now, UpdatedAt: now, MatchId: "mat-w2", UserId: withdrawUid}).Error)

	// 他人のデッキに対して退会者が作ったデッキコード(deck経由では消えない)
	require.NoError(t, db.Create(&model.Deck{ID: "deck-o1", CreatedAt: now, UpdatedAt: now, UserId: otherUid, Name: "他人のデッキ"}).Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-w3", CreatedAt: now, UpdatedAt: now, UserId: withdrawUid, DeckId: "deck-o1", Code: "cccc"}).Error)

	// 退会者のデッキに対して他人が作ったデッキコード(デッキが消える以上、残さない)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-o1", CreatedAt: now, UpdatedAt: now, UserId: otherUid, DeckId: "deck-w1", Code: "dddd"}).Error)

	// どの記録からも参照されていない、作りかけの自由形式イベント(user_id からしか辿れない)
	require.NoError(t, db.Create(&model.UnofficialEvent{ID: "ue-w2", CreatedAt: now, UpdatedAt: now, UserId: withdrawUid, Title: "使わなかった自主大会", Date: now}).Error)

	// タグ(退会者・他人・全ユーザー共通のプリセット)と、その付与
	require.NoError(t, db.Create(&model.Tag{ID: "tag-w1", CreatedAt: now, UpdatedAt: now, UserId: withdrawUid, Name: "退会者のタグ"}).Error)
	require.NoError(t, db.Create(&model.Tag{ID: "tag-o1", CreatedAt: now, UpdatedAt: now, UserId: otherUid, Name: "他人のタグ"}).Error)
	require.NoError(t, db.Create(&model.Tag{ID: "tag-p1", CreatedAt: now, UpdatedAt: now, UserId: "", Name: "🥇 優勝", Color: "#FFB900", PresetFlg: true, PresetCategory: entity.TagPresetCategoryPlacement, TextColor: "#461901"}).Error)

	// スプライト(中間テーブルのFK先)
	require.NoError(t, db.Exec(`INSERT INTO pokemon_sprites (id, name) VALUES ('0025', 'ピカチュウ')`).Error)

	// --- 巻き込まれてはいけない他人のデータ
	require.NoError(t, db.Create(&model.UnofficialEvent{ID: "ue-o1", CreatedAt: now, UpdatedAt: now, UserId: otherUid, Title: "他人の自主大会", Date: now}).Error)
	require.NoError(t, db.Create(&model.Record{ID: "rec-o1", CreatedAt: now, UpdatedAt: now, UserId: otherUid, DeckId: "deck-o1", EventDate: now, UnofficialEventId: "ue-o1"}).Error)
	require.NoError(t, db.Create(&model.Match{ID: "mat-o1", CreatedAt: now, UpdatedAt: now, RecordId: "rec-o1", UserId: otherUid}).Error)
	require.NoError(t, db.Create(&model.Game{ID: "gam-o1", CreatedAt: now, UpdatedAt: now, MatchId: "mat-o1", UserId: otherUid}).Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-o2", CreatedAt: now, UpdatedAt: now, UserId: otherUid, DeckId: "deck-o1", Code: "eeee"}).Error)

	// 中間テーブル(退会者ぶんと他人ぶんを対にして入れる)
	require.NoError(t, db.Create(&model.DeckTag{DeckId: "deck-w1", TagId: "tag-w1"}).Error)
	require.NoError(t, db.Create(&model.DeckTag{DeckId: "deck-o1", TagId: "tag-o1"}).Error)
	require.NoError(t, db.Create(&model.DeckCodeTag{DeckCodeId: "dc-w1", TagId: "tag-w1"}).Error)
	require.NoError(t, db.Create(&model.DeckCodeTag{DeckCodeId: "dc-o2", TagId: "tag-o1"}).Error)
	require.NoError(t, db.Create(&model.RecordTag{RecordId: "rec-w1", TagId: "tag-w1"}).Error)
	require.NoError(t, db.Create(&model.RecordTag{RecordId: "rec-o1", TagId: "tag-o1"}).Error)
	require.NoError(t, db.Create(&model.MatchTag{MatchId: "mat-w1", TagId: "tag-w1"}).Error)
	require.NoError(t, db.Create(&model.MatchTag{MatchId: "mat-o1", TagId: "tag-o1"}).Error)
	require.NoError(t, db.Create(&model.DeckPokemonSprite{DeckId: "deck-w1", Position: 1, PokemonSpriteId: "0025"}).Error)
	require.NoError(t, db.Create(&model.DeckPokemonSprite{DeckId: "deck-o1", Position: 1, PokemonSpriteId: "0025"}).Error)
	require.NoError(t, db.Create(&model.MatchPokemonSprite{MatchId: "mat-w1", Position: 1, PokemonSpriteId: "0025"}).Error)
	require.NoError(t, db.Create(&model.MatchPokemonSprite{MatchId: "mat-o1", Position: 1, PokemonSpriteId: "0025"}).Error)

	// お気に入り: 退会者が他人のデッキに付けたもの / 他人が退会者のデッキに付けたもの /
	// 他人が他人のデッキに付けたもの(これだけ残る)
	require.NoError(t, db.Create(&model.UserFavoriteDeck{UserId: withdrawUid, DeckId: "deck-o1", CreatedAt: now}).Error)
	require.NoError(t, db.Create(&model.UserFavoriteDeck{UserId: otherUid, DeckId: "deck-w1", CreatedAt: now}).Error)
	require.NoError(t, db.Create(&model.UserFavoriteDeck{UserId: otherUid, DeckId: "deck-o1", CreatedAt: now}).Error)

	// Myジムの参照先。マスタなので退会では消えない(消えるのは user_gyms の行だけ)。
	insertTestShop(t, db, 90101, "テストカードショップ", 13, "町田市原町田1-1")

	// --- 退会より前に、利用者が1件ずつ消していたデータ
	// 個別の削除は親を論理削除するだけで、スプライトとタグの行は残る。退会時に
	// 論理削除済みの親から辿れないと、これらが消し残る(2026-11-29 に修正)。
	// タグはプリセット(tag-p1)にする。本人のタグなら Tag.DeleteByUserId がタグ側から消すため、
	// 親から辿れなくても消えてしまい、消し残りを検出できない。
	require.NoError(t, db.Create(&model.Deck{ID: "deck-w3", CreatedAt: now, UpdatedAt: now, UserId: withdrawUid, Name: "消したデッキ"}).Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-w4", CreatedAt: now, UpdatedAt: now, UserId: withdrawUid, DeckId: "deck-w3", Code: "ffff"}).Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-w5", CreatedAt: now, UpdatedAt: now, UserId: withdrawUid, DeckId: "deck-w1", Code: "gggg"}).Error)
	require.NoError(t, db.Create(&model.Record{ID: "rec-w3", CreatedAt: now, UpdatedAt: now, UserId: withdrawUid, DeckId: "deck-w1", EventDate: now}).Error)
	require.NoError(t, db.Create(&model.Match{ID: "mat-w3", CreatedAt: now, UpdatedAt: now, RecordId: "rec-w3", UserId: withdrawUid}).Error)
	require.NoError(t, db.Create(&model.Match{ID: "mat-w4", CreatedAt: now, UpdatedAt: now, RecordId: "rec-w2", UserId: withdrawUid}).Error)

	require.NoError(t, db.Create(&model.DeckTag{DeckId: "deck-w3", TagId: "tag-p1"}).Error)
	require.NoError(t, db.Create(&model.DeckCodeTag{DeckCodeId: "dc-w4", TagId: "tag-p1"}).Error)
	require.NoError(t, db.Create(&model.DeckCodeTag{DeckCodeId: "dc-w5", TagId: "tag-p1"}).Error)
	require.NoError(t, db.Create(&model.RecordTag{RecordId: "rec-w3", TagId: "tag-p1"}).Error)
	require.NoError(t, db.Create(&model.MatchTag{MatchId: "mat-w3", TagId: "tag-p1"}).Error)
	require.NoError(t, db.Create(&model.MatchTag{MatchId: "mat-w4", TagId: "tag-p1"}).Error)
	require.NoError(t, db.Create(&model.DeckPokemonSprite{DeckId: "deck-w3", Position: 1, PokemonSpriteId: "0025"}).Error)
	require.NoError(t, db.Create(&model.DeckCodePokemonSprite{DeckCodeId: "dc-w4", Position: 1, PokemonSpriteId: "0025"}).Error)
	require.NoError(t, db.Create(&model.DeckCodePokemonSprite{DeckCodeId: "dc-w5", Position: 1, PokemonSpriteId: "0025"}).Error)
	require.NoError(t, db.Create(&model.MatchPokemonSprite{MatchId: "mat-w3", Position: 1, PokemonSpriteId: "0025"}).Error)
	require.NoError(t, db.Create(&model.MatchPokemonSprite{MatchId: "mat-w4", Position: 1, PokemonSpriteId: "0025"}).Error)

	// 各リポジトリの個別の削除で消す(API の DELETE と同じ経路)。
	ctxBefore := context.Background()
	require.NoError(t, NewRecord(db, slog.Default()).Delete(ctxBefore, "rec-w3"))
	require.NoError(t, NewMatch(db).Delete(ctxBefore, "mat-w4"))
	require.NoError(t, NewDeck(db).Delete(ctxBefore, "deck-w3"))
	require.NoError(t, NewDeckCode(db).Delete(ctxBefore, "dc-w5"))

	// ユーザ単位の付随データ(いずれも論理削除を持たない)
	source := "x"
	for _, uid := range []string{withdrawUid, otherUid} {
		require.NoError(t, db.Create(&model.UserStreak{UserId: uid, LastRecordedWeek: now, UpdatedAt: now}).Error)
		require.NoError(t, db.Create(&model.UserDailyActivity{UserId: uid, Date: now, Category: "visit", SignalCount: 1, UpdatedAt: now}).Error)
		require.NoError(t, db.Create(&model.UserBadge{ID: "ub-" + uid[:4], CreatedAt: now, UserId: uid, BadgeDefinitionId: "onboarding-00", AchievedAt: now}).Error)
		require.NoError(t, db.Create(&model.UserEnvironmentBadge{UserId: uid, EnvironmentId: "m6a", AchievedAt: now, CreatedAt: now}).Error)
		require.NoError(t, db.Create(&model.Notification{ID: "ntf-" + uid[:4], CreatedAt: now, UserId: uid, Category: "badge", Title: "t", Body: "b"}).Error)
		require.NoError(t, db.Create(&model.UserPlayer{ID: "up-" + uid[:4], CreatedAt: now, UpdatedAt: now, UserId: uid, PlayerId: "1234567890123456"}).Error)
		require.NoError(t, db.Create(&model.UserAcquisition{UserId: uid, Source: &source, CreatedAt: now, UpdatedAt: now}).Error)
		require.NoError(t, db.Create(&model.UserGym{UserId: uid, ShopId: 90101, CreatedAt: now}).Error)
		require.NoError(t, db.Create(&model.ApiToken{
			ID: "tok-" + uid[:4], CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "Muse",
			TokenHash: entity.HashApiToken("vsr_pat_" + uid), TokenHint: "abcd", ExpiresAt: now.Add(24 * time.Hour),
		}).Error)
	}

	// 退会処理(usecase.User.Delete)が呼ぶのと同じ順序・同じリポジトリで消す。
	// 「どのリポジトリを呼ぶか」は usecase のユニットテストが担保する。
	ctx := context.Background()
	require.NoError(t, NewRecord(db, slog.Default()).DeleteByUserId(ctx, withdrawUid))
	require.NoError(t, NewDeck(db).DeleteByUserId(ctx, withdrawUid))
	require.NoError(t, NewDeckCode(db).DeleteByUserId(ctx, withdrawUid))
	require.NoError(t, NewTag(db).DeleteByUserId(ctx, withdrawUid))
	require.NoError(t, NewUserFavoriteDeck(db).DeleteByUserId(ctx, withdrawUid))
	require.NoError(t, NewUserStreak(db).DeleteByUserId(ctx, withdrawUid))
	require.NoError(t, NewUserDailyActivity(db).DeleteByUserId(ctx, withdrawUid))
	require.NoError(t, NewUserBadge(db).DeleteByUserId(ctx, withdrawUid))
	require.NoError(t, NewUserEnvironmentBadge(db).DeleteByUserId(ctx, withdrawUid))
	require.NoError(t, NewNotification(db).DeleteByUserId(ctx, withdrawUid))
	require.NoError(t, NewUserPlayer(db).DeleteByUserId(ctx, withdrawUid))
	require.NoError(t, NewUserAcquisition(db).DeleteByUserId(ctx, withdrawUid))
	require.NoError(t, NewUserGym(db).DeleteByUserId(ctx, withdrawUid))
	require.NoError(t, NewApiToken(db).DeleteByUserId(ctx, withdrawUid))

	// alive は論理削除されずに残っている行のIDを返す
	alive := func(table string) []string {
		var ids []string
		require.NoError(t, db.Table(table).Where("deleted_at IS NULL").Order("id ASC").Pluck("id", &ids).Error)
		return ids
	}

	// remaining は table に残っている行数を返す(where で対象を絞る)
	remaining := func(table string, where string, args ...any) int64 {
		var n int64
		require.NoError(t, db.Table(table).Where(where, args...).Count(&n).Error)
		return n
	}

	t.Run("正常系_退会者の記録と対戦結果と対局が削除される", func(t *testing.T) {
		require.Equal(t, []string{"rec-o1"}, alive("records"))
		require.Equal(t, []string{"mat-o1"}, alive("matches"))
		require.Equal(t, []string{"gam-o1"}, alive("games"))
	})

	t.Run("正常系_記録が参照していた自由形式イベントも削除される", func(t *testing.T) {
		require.Equal(t, []string{"ue-o1"}, alive("unofficial_events"))
	})

	t.Run("正常系_アーカイブ済みも含め退会者のデッキが削除される", func(t *testing.T) {
		require.Equal(t, []string{"deck-o1"}, alive("decks"))
	})

	t.Run("正常系_退会者が作成したものと退会者のデッキに紐づくものが削除される", func(t *testing.T) {
		// dc-w1/w2: 本人のデッキかつ本人作成、dc-w3: 他人のデッキだが本人作成、
		// dc-o1: 他人が作成したが本人のデッキに紐づく。いずれも残らない。
		// dc-o2 は他人のデッキに他人が作ったものなので残る。
		require.Equal(t, []string{"dc-o2"}, alive("deck_codes"))
	})

	t.Run("正常系_どの記録からも参照されていない自由形式イベントも削除される", func(t *testing.T) {
		// ue-w2 は作りっぱなしで record から参照されていない。user_id からしか辿れない。
		require.Equal(t, []string{"ue-o1"}, alive("unofficial_events"))
	})

	t.Run("正常系_退会者のタグが削除されプリセットは残る", func(t *testing.T) {
		// プリセット(user_id='')は全ユーザー共通なので、退会で消してはいけない。
		require.Equal(t, []string{"tag-o1", "tag-p1"}, alive("tags"))
	})

	t.Run("正常系_中間テーブルの行も残らない", func(t *testing.T) {
		// 中間テーブルは論理削除を持たないため、消し残すと参照先の無い行になる。
		require.Zero(t, remaining("deck_tags", "tag_id = ? OR deck_id IN ?", "tag-w1", []string{"deck-w1", "deck-w2"}))
		require.Zero(t, remaining("deck_code_tags", "tag_id = ? OR deck_code_id IN ?", "tag-w1", []string{"dc-w1", "dc-w2", "dc-w3", "dc-o1"}))
		require.Zero(t, remaining("record_tags", "tag_id = ? OR record_id IN ?", "tag-w1", []string{"rec-w1", "rec-w2"}))
		require.Zero(t, remaining("match_tags", "tag_id = ? OR match_id IN ?", "tag-w1", []string{"mat-w1", "mat-w2"}))
		require.Zero(t, remaining("deck_pokemon_sprites", "deck_id IN ?", []string{"deck-w1", "deck-w2"}))
		require.Zero(t, remaining("match_pokemon_sprites", "match_id IN ?", []string{"mat-w1", "mat-w2"}))
	})

	t.Run("正常系_退会前に1件ずつ消したデータのスプライトとタグも残らない", func(t *testing.T) {
		require.Zero(t, remaining("deck_tags", "deck_id = ?", "deck-w3"))
		require.Zero(t, remaining("deck_code_tags", "deck_code_id IN ?", []string{"dc-w4", "dc-w5"}))
		require.Zero(t, remaining("record_tags", "record_id = ?", "rec-w3"))
		require.Zero(t, remaining("match_tags", "match_id IN ?", []string{"mat-w3", "mat-w4"}))
		require.Zero(t, remaining("deck_pokemon_sprites", "deck_id = ?", "deck-w3"))
		require.Zero(t, remaining("deck_code_pokemon_sprites", "deck_code_id IN ?", []string{"dc-w4", "dc-w5"}))
		require.Zero(t, remaining("match_pokemon_sprites", "match_id IN ?", []string{"mat-w3", "mat-w4"}))
	})

	t.Run("正常系_他人の中間テーブルは巻き込まれない", func(t *testing.T) {

		// 他人のぶんは1行ずつ残っている
		require.Equal(t, int64(1), remaining("deck_tags", "1 = 1"))
		require.Equal(t, int64(1), remaining("deck_code_tags", "1 = 1"))
		require.Equal(t, int64(1), remaining("record_tags", "1 = 1"))
		require.Equal(t, int64(1), remaining("match_tags", "1 = 1"))
		require.Equal(t, int64(1), remaining("deck_pokemon_sprites", "1 = 1"))
		require.Equal(t, int64(1), remaining("match_pokemon_sprites", "1 = 1"))
	})

	t.Run("正常系_お気に入りは退会者が付けたものも退会者のデッキに付いたものも消える", func(t *testing.T) {
		// 残るのは「他人が他人のデッキに付けたもの」だけ。
		require.Zero(t, remaining("user_favorite_decks", "user_id = ?", withdrawUid))
		require.Equal(t, int64(1), remaining("user_favorite_decks", "1 = 1"))
	})

	t.Run("正常系_ユーザ単位の付随データが残らない", func(t *testing.T) {
		for _, table := range []string{
			"user_streaks", "user_daily_activities", "user_badges",
			"user_environment_badges", "notifications", "user_acquisitions", "user_gyms",
			"api_tokens",
		} {
			require.Zero(t, remaining(table, "user_id = ?", withdrawUid), "%s に退会者の行が残っている", table)
			require.Equal(t, int64(1), remaining(table, "user_id = ?", otherUid), "%s の他人の行が巻き込まれている", table)
		}

		require.Zero(t, remaining("users_players", "user_id = ? AND deleted_at IS NULL", withdrawUid))
		require.Equal(t, int64(1), remaining("users_players", "user_id = ? AND deleted_at IS NULL", otherUid))

		// Myジムの参照先はマスタなので、退会で店舗そのものを消してはいけない。
		require.Equal(t, int64(1), remaining("shops", "id = ?", 90101))
	})
}

// 個人用アクセストークンは、列の幅(token_hash は CHAR(64))・token_hash の一意制約・
// 部分インデックスの条件(revoked_at IS NULL)がスキーマと噛み合っていることを実DBで確認する。
func TestIntegrationApiTokenRepository(t *testing.T) {
	db := setupIntegrationDB(t, "api_tokens")

	const (
		uid      = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		otherUid = "CeQ0Oa9g9uRThL11lj4l45VAg8p1"
	)

	ctx := context.Background()
	r := NewApiToken(db)

	now := time.Now().Local().Truncate(time.Microsecond)

	newToken := func(id string, userId string, name string, createdAt time.Time) *entity.ApiToken {
		plaintext, err := entity.GenerateApiToken()
		require.NoError(t, err)

		return entity.NewApiToken(
			id, createdAt, userId, name,
			entity.HashApiToken(plaintext), entity.ApiTokenHint(plaintext), createdAt.Add(90*24*time.Hour),
		)
	}

	first := newToken("01HD7Y3K8D6FDHMHTZ2GT41TN1", uid, "Muse", now.Add(-time.Hour))
	second := newToken("01HD7Y3K8D6FDHMHTZ2GT41TN2", uid, "ｱｲｳｴｵｱｲｳｴｵｱｲｳｴｵｱｲｳｴｵｱｲｳｴｵｱｲｳｴｵｱｲ", now) // 32文字ちょうど
	others := newToken("01HD7Y3K8D6FDHMHTZ2GT41TN3", otherUid, "Muse", now)

	t.Run("正常系_保存したトークンを作成順に取得できる", func(t *testing.T) {
		require.NoError(t, r.Create(ctx, first))
		require.NoError(t, r.Create(ctx, second))
		require.NoError(t, r.Create(ctx, others))

		got, err := r.FindByUserId(ctx, uid)

		require.NoError(t, err)
		require.Len(t, got, 2)
		require.Equal(t, first.ID, got[0].ID)
		require.Equal(t, second.ID, got[1].ID)
		// CHAR(64) は足りないぶんを空白で埋めるが、SHA-256 の16進はちょうど64文字なので変わらない
		require.Equal(t, first.TokenHash, got[0].TokenHash)
		require.Equal(t, first.TokenHint, got[0].TokenHint)
		require.True(t, first.ExpiresAt.Equal(got[0].ExpiresAt))
		require.True(t, got[0].RevokedAt.IsZero())
		require.True(t, got[0].LastUsedAt.IsZero())
	})

	t.Run("異常系_同じハッシュのトークンは保存できない", func(t *testing.T) {
		dup := entity.NewApiToken(
			"01HD7Y3K8D6FDHMHTZ2GT41TN4", now, otherUid, "dup",
			first.TokenHash, first.TokenHint, now.Add(time.Hour),
		)

		require.Error(t, r.Create(ctx, dup))
	})

	t.Run("正常系_ハッシュからトークンを引ける", func(t *testing.T) {
		got, err := r.FindByTokenHash(ctx, first.TokenHash)

		require.NoError(t, err)
		require.Equal(t, first.ID, got.ID)
		require.Equal(t, uid, got.UserId)
		require.True(t, got.IsUsable(now))

		// 1文字でも違えば引けない(前方一致や大文字小文字の無視になっていないこと)
		_, err = r.FindByTokenHash(ctx, first.TokenHash[:63])
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		_, err = r.FindByTokenHash(ctx, strings.ToUpper(first.TokenHash))
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})

	t.Run("正常系_最終利用日時は古いときだけ書き更新日時は動かさない", func(t *testing.T) {
		read := func() model.ApiToken {
			var m model.ApiToken
			require.NoError(t, db.First(&m, "id = ?", first.ID).Error)
			return m
		}

		before := read()
		require.Nil(t, before.LastUsedAt)

		// 一度も使われていなければ書く
		usedAt := now.Add(time.Minute)
		require.NoError(t, r.TouchLastUsedAt(ctx, first.ID, usedAt, usedAt.Add(-time.Hour)))
		got := read()
		require.NotNil(t, got.LastUsedAt)
		require.True(t, usedAt.Equal(*got.LastUsedAt))
		require.True(t, before.UpdatedAt.Equal(got.UpdatedAt))

		// 直近(1時間以内)に書いてあれば書かない
		again := usedAt.Add(30 * time.Minute)
		require.NoError(t, r.TouchLastUsedAt(ctx, first.ID, again, again.Add(-time.Hour)))
		require.True(t, usedAt.Equal(*read().LastUsedAt))

		// 1時間を超えていれば書き直す
		later := usedAt.Add(61 * time.Minute)
		require.NoError(t, r.TouchLastUsedAt(ctx, first.ID, later, later.Add(-time.Hour)))
		require.True(t, later.Equal(*read().LastUsedAt))

		// 他のトークンには触れない
		var other model.ApiToken
		require.NoError(t, db.First(&other, "id = ?", others.ID).Error)
		require.Nil(t, other.LastUsedAt)

		// 一覧にも載る
		tokens, err := r.FindByUserId(ctx, uid)
		require.NoError(t, err)
		require.True(t, later.Equal(tokens[0].LastUsedAt))
	})

	t.Run("正常系_他人のトークンのIDを指定しても失効しない", func(t *testing.T) {
		require.NoError(t, r.RevokeByUserIdAndId(ctx, uid, others.ID, now))

		got, err := r.FindByUserId(ctx, otherUid)

		require.NoError(t, err)
		require.Len(t, got, 1)
	})

	t.Run("正常系_失効させたトークンは一覧から外れ再度の失効もエラーにならない", func(t *testing.T) {
		require.NoError(t, r.RevokeByUserIdAndId(ctx, uid, first.ID, now))
		require.NoError(t, r.RevokeByUserIdAndId(ctx, uid, first.ID, now.Add(time.Minute)))

		got, err := r.FindByUserId(ctx, uid)

		require.NoError(t, err)
		require.Len(t, got, 1)
		require.Equal(t, second.ID, got[0].ID)

		// 2回目の失効で revoked_at を上書きしていないこと(いつ止めたかの記録を保つ)
		var m model.ApiToken
		require.NoError(t, db.First(&m, "id = ?", first.ID).Error)
		require.NotNil(t, m.RevokedAt)
		require.True(t, now.Equal(*m.RevokedAt))

		// 失効させたトークンもハッシュからは引ける。使えないと判断するのは呼び出し側
		revoked, err := r.FindByTokenHash(ctx, first.TokenHash)
		require.NoError(t, err)
		require.True(t, revoked.IsRevoked())
		require.False(t, revoked.IsUsable(now.Add(time.Second)))
	})

	t.Run("正常系_同時に発行しても数えて足すあいだにロックが効き上限を超えない", func(t *testing.T) {
		const (
			lockUid    = "LockTestUser0000000000000001"
			limit      = 5
			concurrent = 12
		)

		tm := NewTransactionManager(db)

		// usecase.ApiToken.Create と同じ手順(ロック → 数える → 上限未満なら足す)を同時に走らせる。
		// ロックが無いと、全員が「0 本」と数えて全員が足してしまう。
		var wg sync.WaitGroup
		errs := make(chan error, concurrent)
		for i := 0; i < concurrent; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()

				errs <- tm.Do(ctx, func(ctx context.Context) error {
					if err := r.LockByUserId(ctx, lockUid); err != nil {
						return err
					}

					existing, err := r.FindByUserId(ctx, lockUid)
					if err != nil {
						return err
					}
					if len(existing) >= limit {
						return nil
					}

					return r.Create(ctx, newToken(fmt.Sprintf("01HD7Y3K8D6FDHMHTZ2GTLCK%02d", i), lockUid, "同時", now))
				})
			}(i)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			require.NoError(t, err)
		}

		got, err := r.FindByUserId(ctx, lockUid)
		require.NoError(t, err)
		require.Len(t, got, limit)

		// 別のユーザのロックとは待ち合わない(片方のトランザクションの中から、もう片方が取れる)
		require.NoError(t, tm.Do(ctx, func(ctx context.Context) error {
			if err := r.LockByUserId(ctx, lockUid); err != nil {
				return err
			}

			done := make(chan error, 1)
			go func() {
				done <- NewTransactionManager(db).Do(context.Background(), func(ctx context.Context) error {
					return r.LockByUserId(ctx, otherUid)
				})
			}()

			select {
			case err := <-done:
				return err
			case <-time.After(5 * time.Second):
				return errors.New("別のユーザのロックを待ってしまった")
			}
		}))
	})

	t.Run("正常系_退会時の削除は本人の行だけを失効済みも含めて消す", func(t *testing.T) {
		require.NoError(t, r.DeleteByUserId(ctx, uid))

		var n int64
		require.NoError(t, db.Model(&model.ApiToken{}).Where("user_id = ?", uid).Count(&n).Error)
		require.Zero(t, n)
		require.NoError(t, db.Model(&model.ApiToken{}).Where("user_id = ?", otherUid).Count(&n).Error)
		require.Equal(t, int64(1), n)
	})
}

// AI エージェント向け(MCP)の対戦の検索。持ち主の絞り込み・記録の中での並び順・絞り込みの条件・
// 続きの位置は SQL の振る舞いなので、実 DB で確かめる。
func TestIntegrationMcpMatchRepository(t *testing.T) {
	db := setupIntegrationDB(
		t, "match_tags", "match_pokemon_sprites", "games", "record_tags", "matches", "records", "tags", "deck_codes", "decks",
		"unofficial_events", "tonamel_events", "official_events",
	)

	const (
		uid      = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		otherUid = "CeQ0Oa9g9uRThL11lj4l45VAg8p1"
	)

	ctx := context.Background()
	r := NewMcpMatch(db)

	now := time.Now().Local().Truncate(time.Microsecond)
	day := func(month time.Month, d int) time.Time {
		return time.Date(2026, month, d, 0, 0, 0, 0, time.Local)
	}
	deleted := gorm.DeletedAt{Time: now, Valid: true}

	require.NoError(t, db.Exec(
		`INSERT INTO official_events (id, title, address, venue, date, type_name, league_title, shop_name) VALUES
			(9101, 'シティリーグ シーズン2', '東京都', '会場A', '2026-12-05', 'シティリーグ', 'マスター', NULL)`,
	).Error)
	require.NoError(t, db.Create(&model.TonamelEvent{ID: "tnx01", Title: "オンライン大会", CreatedAt: now, UpdatedAt: now}).Error)

	require.NoError(t, db.Create(&model.Deck{ID: "deck-x1", CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "リザードン"}).Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-x1", CreatedAt: now, UpdatedAt: now, UserId: uid, DeckId: "deck-x1", Code: "aaaaaa-bbbbbb-cccccc"}).Error)

	require.NoError(t, db.Create(&model.Tag{ID: "xtag-1", CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "反省あり"}).Error)
	require.NoError(t, db.Create(&model.Tag{ID: "xtag-other", CreatedAt: now, UpdatedAt: now, UserId: otherUid, Name: "他人のタグ"}).Error)
	require.NoError(t, db.Create(&model.Tag{ID: "xtag-preset", CreatedAt: now, UpdatedAt: now, Name: "🥇 優勝", PresetFlg: true, PresetCategory: entity.TagPresetCategoryPlacement}).Error)

	require.NoError(t, db.Exec(`INSERT INTO pokemon_sprites (id, name) VALUES ('mcp-it-0887', 'ドラパルト') ON CONFLICT (id) DO NOTHING`).Error)

	record := func(id string, userId string, eventDate time.Time) *model.Record {
		return &model.Record{ID: id, CreatedAt: now, UpdatedAt: now, UserId: userId, EventDate: eventDate, RegulationId: entity.RegulationIdStandard}
	}
	create := func(m *model.Record) {
		t.Helper()
		require.NoError(t, db.Create(m).Error)
	}

	// 本人の記録。並びは「対戦した日の新しい順、同じ日は記録の ID の新しい順、日付の無いものは最後」なので
	// 記録の順は x2, x1, x3, x7, x8, x6, x4。
	x1 := record("rec-x1", uid, day(12, 5))
	x1.OfficialEventId, x1.DeckId, x1.DeckCodeId = model.NullableOfficialEventId(9101), "deck-x1", "dc-x1"
	create(x1)
	x2 := record("rec-x2", uid, day(12, 5)) // x1 と同じ日。成績の集計から外している
	x2.IgnoreStatsFlg = true
	create(x2)
	x3 := record("rec-x3", uid, day(11, 20))
	x3.TonamelEventId, x3.DeckId = "tnx01", "deck-x1"
	create(x3)
	create(record("rec-x4", uid, now))       // 下で対戦した日を NULL にする
	x5 := record("rec-x5", uid, day(11, 10)) // 消した記録
	x5.DeletedAt = deleted
	create(x5)
	create(record("rec-x6", uid, now)) // 下で対戦した日を NULL にする
	create(record("rec-x7", uid, day(11, 15)))
	create(record("rec-x8", uid, day(11, 12)))
	require.NoError(t, db.Exec("UPDATE records SET event_date = NULL WHERE id IN ?", []string{"rec-x4", "rec-x6"}).Error)

	// 他人の記録。本人の記録より新しい日付にして、紛れ込めば先頭に出るようにする
	create(record("rec-o1", otherUid, day(12, 6)))

	// 対戦。列: id, record_id, user_id, bo3, 予選, 決勝, 不戦勝, 勝ち, 引き分け, 相手, メモ, 並び, 削除
	require.NoError(t, db.Exec(
		`INSERT INTO matches (id, created_at, updated_at, record_id, user_id, bo3_flg, qualifying_round_flg, final_tournament_flg,
		                      default_victory_flg, victory_flg, draw_flg, opponents_deck_info, memo, position, deleted_at) VALUES
			-- rec-x1: 並びは position の順。他人が足した対戦と消した対戦は数えないので、x1e は 3 戦目
			('mat-x1a', now(), now(), 'rec-x1', ?, true,  true,  false, false, true,  false, 'ドラパルトex', '後攻でも勝てた', 1, NULL),
			('mat-x1b', now(), now(), 'rec-x1', ?, false, false, true,  false, false, false, 'サーナイトex', '', 2, NULL),
			('mat-x1c', now(), now(), 'rec-x1', ?, false, false, false, false, true,  false, 'ドラパルトex', '他人が書いたメモ', 3, NULL),
			('mat-x1d', now(), now(), 'rec-x1', ?, false, false, false, false, true,  false, 'ドラパルトex', '消した対戦', 4, now()),
			('mat-x1e', now(), now(), 'rec-x1', ?, false, false, false, false, false, false, 'ドラパルトex(ネイティオ)', 'ベンチを狙われた', 5, NULL),
			-- rec-x2: position がどちらも 0(並び順を持たない頃の対戦)。ID の順に数える。相手の表記が NULL の不戦勝と、% と _ を含む表記
			('mat-x2a', now(), now(), 'rec-x2', ?, false, false, false, true,  true,  false, NULL, NULL, 0, NULL),
			('mat-x2b', now(), now(), 'rec-x2', ?, true,  false, false, false, false, true,  '勝率100%_の人', '', 0, NULL),
			-- rec-x3: 表記が英字
			('mat-x3a', now(), now(), 'rec-x3', ?, false, false, false, false, false, false, 'Dragapult ex', '', 1, NULL),
			-- 対戦した日の無い記録
			('mat-x4a', now(), now(), 'rec-x4', ?, false, false, false, false, true,  false, 'サーナイトex', '', 1, NULL),
			('mat-x4b', now(), now(), 'rec-x4', ?, false, false, false, false, false, false, 'サーナイトex', '', 2, NULL),
			('mat-x6a', now(), now(), 'rec-x6', ?, false, false, false, false, true,  false, 'タケルライコex', '', 1, NULL),
			-- rec-x7: 並び順(position)が ID の順と逆。x7b が 1 戦目、x7a が 2 戦目。
			-- x7a は引き分け(勝ちと引き分けの両方を立てた行は matches_result_chk で保存できない)。
			-- x7b は予選と決勝の両方が立っている(決勝として扱う)
			('mat-x7a', now(), now(), 'rec-x7', ?, true,  false, false, false, false, true,  'テラパゴスex', '', 2, NULL),
			('mat-x7b', now(), now(), 'rec-x7', ?, false, true,  true,  false, false, false, 'テラパゴスex', '', 1, NULL),
			-- rec-x8: position がどれも 0 で、最初のゲームを作った順が ID の順と違う。get_record と同じく
			-- 「最初のゲームを作った順、ゲームの無い対戦(x8b、不戦勝)は最後」に数えるので、x8c → x8a → x8b
			('mat-x8a', now(), now(), 'rec-x8', ?, false, false, false, false, false, false, 'オーガポンex', '', 0, NULL),
			('mat-x8b', now(), now(), 'rec-x8', ?, false, false, false, true,  true,  false, NULL, NULL, 0, NULL),
			('mat-x8c', now(), now(), 'rec-x8', ?, false, false, false, false, true,  false, 'オーガポンex', '', 0, NULL),
			-- 消した記録の対戦
			('mat-x5a', now(), now(), 'rec-x5', ?, false, false, false, false, true,  false, 'ドラパルトex', '消した記録', 1, NULL),
			-- 他人の記録の対戦と、本人が他人の記録へ足した対戦(どちらも保存時の検証が入る前を想定)
			('mat-o1a', now(), now(), 'rec-o1', ?, false, false, false, false, true,  false, 'ドラパルトex', '他人のメモ', 1, NULL),
			('mat-o1b', now(), now(), 'rec-o1', ?, false, false, false, false, true,  false, 'ドラパルトex', '他人の記録に足した', 2, NULL)`,
		uid, uid, otherUid, uid, uid, uid, uid, uid, uid, uid, uid, uid, uid, uid, uid, uid, uid, otherUid, uid,
	).Error)

	// ゲーム。作った順に返る。消したゲームと他人が足したゲームは返らない。先攻後攻などが NULL のゲームも読める
	require.NoError(t, db.Exec(
		`INSERT INTO games (id, created_at, updated_at, deleted_at, match_id, user_id, go_first, winning_flg, your_prize_cards, opponents_prize_cards, memo) VALUES
			('gam-x1a2', '2026-12-05 10:20:00', now(), NULL,  'mat-x1a', ?, false, false, 3, 6, '事故'),
			('gam-x1a1', '2026-12-05 10:00:00', now(), NULL,  'mat-x1a', ?, true,  true,  6, 2, NULL),
			('gam-x1a3', '2026-12-05 10:40:00', now(), now(), 'mat-x1a', ?, true,  true,  6, 4, '消したゲーム'),
			('gam-x1a4', '2026-12-05 10:50:00', now(), NULL,  'mat-x1a', ?, true,  true,  6, 0, '他人が足したゲーム'),
			('gam-x1b1', '2026-12-05 11:00:00', now(), NULL,  'mat-x1b', ?, NULL,  NULL,  NULL, NULL, NULL),
			-- rec-x8: x8c のゲームのほうが先。x8a には、もっと前に作って消したゲームがある(並び順には数えない)
			('gam-x8a1', '2026-11-12 12:00:00', now(), NULL,  'mat-x8a', ?, true,  false, 2, 6, NULL),
			('gam-x8a0', '2026-11-12 09:00:00', now(), now(), 'mat-x8a', ?, true,  false, 0, 6, NULL),
			('gam-x8c1', '2026-11-12 11:00:00', now(), NULL,  'mat-x8c', ?, false, true,  6, 3, NULL)`,
		uid, uid, uid, otherUid, uid, uid, uid, uid,
	).Error)

	require.NoError(t, db.Exec(`INSERT INTO match_pokemon_sprites (match_id, position, pokemon_sprite_id) VALUES ('mat-x1a', 1, 'mcp-it-0887')`).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO match_tags (match_id, tag_id, position) VALUES ('mat-x1a', 'xtag-1', 1), ('mat-x1a', 'xtag-other', 2), ('mat-x1a', 'xtag-preset', 3)`,
	).Error)

	find := func(filter entity.McpMatchFilter) []*entity.McpMatchHit {
		t.Helper()

		if filter.Limit == 0 {
			filter.Limit = 100
		}

		got, _, err := r.FindByUserId(ctx, uid, &filter)
		require.NoError(t, err)

		return got
	}
	ids := func(hits []*entity.McpMatchHit) []string {
		ret := []string{}
		for _, hit := range hits {
			ret = append(ret, hit.Match.ID)
		}

		return ret
	}

	all := []string{
		"mat-x2a", "mat-x2b", "mat-x1a", "mat-x1b", "mat-x1e", "mat-x3a", "mat-x7b", "mat-x7a",
		"mat-x8c", "mat-x8a", "mat-x8b", "mat-x6a", "mat-x4a", "mat-x4b",
	}

	t.Run("FindByUserId_正常系_本人の記録の本人の対戦だけを決まった順で返し記録の中の並び順を付ける", func(t *testing.T) {
		got := find(entity.McpMatchFilter{})

		// 他人が足した対戦(x1c)・消した対戦(x1d)・消した記録の対戦(x5a)・他人の記録の対戦(o1a・o1b)は出ない
		require.Equal(t, all, ids(got))

		orders := []int{}
		for _, hit := range got {
			orders = append(orders, hit.Order)
		}
		// 並び順は記録ごとに 1 から。出さない対戦を飛ばして数える(x1e は 3 戦目)。position が同じなら ID の順(x2a → x2b)。
		// position が違えば ID の順ではなく position の順(x7b → x7a)。
		// position が同じでゲームがあれば、最初のゲームを作った順(x8c → x8a)で、ゲームの無い対戦は最後(x8b)
		require.Equal(t, []int{1, 2, 1, 2, 3, 1, 1, 2, 1, 2, 3, 1, 1, 2}, orders)
	})

	t.Run("FindByUserId_正常系_記録の中の並び順は画面が対戦を並べる順と同じ", func(t *testing.T) {
		// 画面の記録の詳細は Match.FindByRecordId の順に対戦を並べる。AI に返す「何戦目か」が、利用者が
		// 画面で見ている順(本人の対戦だけを 1 から数えたもの)と同じであることを、同じ DB で引き比べる。
		got := find(entity.McpMatchFilter{})

		orderById := map[string]int{}
		for _, hit := range got {
			orderById[hit.Match.ID] = hit.Order
		}

		matchRepository := NewMatch(db)

		// rec-x2 は比べない。position が同じでゲームも無い対戦どうしの順は、画面の側では決まっていない
		for _, recordId := range []string{"rec-x1", "rec-x3", "rec-x7", "rec-x8", "rec-x6", "rec-x4"} {
			matches, err := matchRepository.FindByRecordId(ctx, recordId)
			require.NoError(t, err, recordId)

			order := 0
			for _, match := range matches {
				if match.UserId != uid {
					continue
				}

				order++
				require.Equal(t, order, orderById[match.ID], "%s の %s", recordId, match.ID)
			}
			require.Positive(t, order, recordId)
		}
	})

	t.Run("FindByUserId_正常系_対戦に記録の情報とゲームとスプライトとタグを付けて返す", func(t *testing.T) {
		got := find(entity.McpMatchFilter{OpponentDeck: "ドラパルトex", Result: string(entity.MatchResultWin)})
		require.Equal(t, []string{"mat-x1a"}, ids(got))

		hit := got[0]
		require.Equal(t, "rec-x1", hit.Record.ID)
		require.Equal(t, "2026-12-05", hit.Record.EventDate)
		require.Equal(t, "シティリーグ シーズン2", hit.Record.Event.Title)
		require.Equal(t, "リザードン", hit.Record.DeckName)
		require.Equal(t, "aaaaaa-bbbbbb-cccccc", hit.Record.DeckCode)
		require.False(t, hit.Record.IgnoreStatsFlg)

		match := hit.Match
		require.Equal(t, "ドラパルトex", match.OpponentsDeckInfo)
		require.Equal(t, "後攻でも勝てた", match.Memo)
		require.True(t, match.BO3Flg)
		require.True(t, match.QualifyingRoundFlg)
		require.Equal(t, entity.MatchResultWin, match.Result())
		// 対戦相手を指す識別子と、対戦の側のデッキは引かない
		require.Empty(t, match.OpponentsUserId)
		require.Empty(t, match.DeckId)

		// ゲームは作った順。消したゲームと他人が足したゲームは出ない
		require.Len(t, match.Games, 2)
		require.Equal(t, "gam-x1a1", match.Games[0].ID)
		require.True(t, match.Games[0].GoFirst)
		require.Equal(t, uint(6), match.Games[0].YourPrizeCards)
		require.Equal(t, "", match.Games[0].Memo)
		require.Equal(t, "gam-x1a2", match.Games[1].ID)
		require.Equal(t, "事故", match.Games[1].Memo)

		require.Len(t, match.PokemonSprites, 1)
		require.Equal(t, "mcp-it-0887", match.PokemonSprites[0].ID)

		// タグは本人のものとプリセットだけ
		tagNames := []string{}
		for _, tag := range match.Tags {
			tagNames = append(tagNames, tag.Name)
		}
		require.Equal(t, []string{"反省あり", "🥇 優勝"}, tagNames)
	})

	t.Run("FindByUserId_正常系_値がNULLの列を持つ対戦とゲームも読める", func(t *testing.T) {
		got := find(entity.McpMatchFilter{})

		x2a := got[0]
		require.Equal(t, "mat-x2a", x2a.Match.ID)
		require.Equal(t, "", x2a.Match.OpponentsDeckInfo)
		require.Equal(t, "", x2a.Match.Memo)
		require.True(t, x2a.Match.DefaultVictoryFlg)
		require.Empty(t, x2a.Match.Games)
		require.Empty(t, x2a.Match.Tags)
		require.True(t, x2a.Record.IgnoreStatsFlg)
		require.Nil(t, x2a.Record.Event)
		require.Empty(t, x2a.Record.DeckId)

		x1b := got[3]
		require.Equal(t, "mat-x1b", x1b.Match.ID)
		require.Len(t, x1b.Match.Games, 1)
		require.False(t, x1b.Match.Games[0].GoFirst)
		require.Equal(t, uint(0), x1b.Match.Games[0].YourPrizeCards)

		// 対戦した日の無い記録
		require.Equal(t, "mat-x6a", got[11].Match.ID)
		require.Equal(t, "", got[11].Record.EventDate)
	})

	t.Run("FindByUserId_正常系_条件で絞り込める", func(t *testing.T) {
		tests := []struct {
			name   string
			filter entity.McpMatchFilter
			want   []string
		}{
			{"相手のデッキは部分一致", entity.McpMatchFilter{OpponentDeck: "ドラパルト"}, []string{"mat-x1a", "mat-x1e"}},
			{"相手のデッキは大文字と小文字を区別しない", entity.McpMatchFilter{OpponentDeck: "dragapult"}, []string{"mat-x3a"}},
			{"相手のデッキの % は文字として探す", entity.McpMatchFilter{OpponentDeck: "%"}, []string{"mat-x2b"}},
			{"相手のデッキの _ は文字として探す", entity.McpMatchFilter{OpponentDeck: "_"}, []string{"mat-x2b"}},
			{"相手のデッキの \\ は文字として探す", entity.McpMatchFilter{OpponentDeck: `\`}, []string{}},
			{"どれにも当たらない", entity.McpMatchFilter{OpponentDeck: "ミライドン"}, []string{}},
			{"勝ち(不戦勝を含む)", entity.McpMatchFilter{Result: string(entity.MatchResultWin)}, []string{"mat-x2a", "mat-x1a", "mat-x8c", "mat-x8b", "mat-x6a", "mat-x4a"}},
			{"負け", entity.McpMatchFilter{Result: string(entity.MatchResultLose)}, []string{"mat-x1b", "mat-x1e", "mat-x3a", "mat-x7b", "mat-x8a", "mat-x4b"}},
			{"引き分け", entity.McpMatchFilter{Result: string(entity.MatchResultDraw)}, []string{"mat-x2b", "mat-x7a"}},
			{"使用デッキ(記録のデッキで絞る)", entity.McpMatchFilter{DeckId: "deck-x1"}, []string{"mat-x1a", "mat-x1b", "mat-x1e", "mat-x3a"}},
			{"他人のデッキの ID では何も出ない", entity.McpMatchFilter{DeckId: "deck-none"}, []string{}},
			{"始まりの日(日付の無い記録は出ない)", entity.McpMatchFilter{From: "2026-12-05"}, []string{"mat-x2a", "mat-x2b", "mat-x1a", "mat-x1b", "mat-x1e"}},
			{"終わりの日(日付の無い記録は出ない)", entity.McpMatchFilter{To: "2026-12-04"}, []string{"mat-x3a", "mat-x7b", "mat-x7a", "mat-x8c", "mat-x8a", "mat-x8b"}},
			{"同じ日を始まりと終わりに", entity.McpMatchFilter{From: "2026-11-20", To: "2026-11-20"}, []string{"mat-x3a"}},
			{"公式イベント", entity.McpMatchFilter{EventType: entity.McpEventTypeOfficial}, []string{"mat-x1a", "mat-x1b", "mat-x1e"}},
			{"Tonamel", entity.McpMatchFilter{EventType: entity.McpEventTypeTonamel}, []string{"mat-x3a"}},
			{"自由形式イベント", entity.McpMatchFilter{EventType: entity.McpEventTypeUnofficial}, []string{}},
			// 予選と決勝の両方が立っている対戦(x7b)は決勝トーナメント。予選には出ない
			{"決勝トーナメント", entity.McpMatchFilter{Stage: entity.McpMatchStageFinal}, []string{"mat-x1b", "mat-x7b"}},
			{"予選", entity.McpMatchFilter{Stage: entity.McpMatchStageQualifying}, []string{"mat-x1a"}},
			{"メモのある対戦(メモが NULL・空のものは出ない)", entity.McpMatchFilter{HasMemo: true}, []string{"mat-x1a", "mat-x1e"}},
			{"条件の組み合わせ", entity.McpMatchFilter{OpponentDeck: "ドラパルト", Result: string(entity.MatchResultLose), HasMemo: true}, []string{"mat-x1e"}},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				require.Equal(t, tt.want, ids(find(tt.filter)))
			})
		}
	})

	t.Run("FindByUserId_正常系_絞り込んでも記録の中の並び順は変わらない", func(t *testing.T) {
		got := find(entity.McpMatchFilter{Result: string(entity.MatchResultLose)})

		require.Equal(t, []string{"mat-x1b", "mat-x1e", "mat-x3a", "mat-x7b", "mat-x8a", "mat-x4b"}, ids(got))
		// 当たった対戦だけで番号を振り直さない(get_record の並び順と同じ番号のまま)
		require.Equal(t, 2, got[0].Order)
		require.Equal(t, 3, got[1].Order)
		require.Equal(t, 1, got[3].Order)
		require.Equal(t, 2, got[4].Order)
		require.Equal(t, 2, got[5].Order)

		// 記録の 2 戦目だけが当たっても、2 戦目のまま
		got = find(entity.McpMatchFilter{Result: string(entity.MatchResultDraw)})
		require.Equal(t, []string{"mat-x2b", "mat-x7a"}, ids(got))
		require.Equal(t, 2, got[0].Order)
		require.Equal(t, 2, got[1].Order)
	})

	t.Run("FindByUserId_正常系_続きの位置を辿ると全件が重複も欠けもなく揃う", func(t *testing.T) {
		// 全件は 14 件。件数がちょうど割り切れる場合(7・14)と、全件より多い場合(15)も見る
		for _, limit := range []int{1, 2, 3, 4, 7, 13, 14, 15} {
			collected := []string{}
			var cursor *entity.McpMatchCursor
			pages := 0

			for {
				got, next, err := r.FindByUserId(ctx, uid, &entity.McpMatchFilter{Limit: limit, Cursor: cursor})
				require.NoError(t, err)
				require.LessOrEqual(t, len(got), limit, "limit=%d", limit)

				collected = append(collected, ids(got)...)
				pages++

				if next == nil {
					break
				}

				// 続きの位置は、返した最後の対戦を指す
				last := got[len(got)-1]
				require.Equal(t, &entity.McpMatchCursor{EventDate: last.Record.EventDate, RecordID: last.Record.ID, Order: last.Order}, next)

				cursor = next
				require.Less(t, pages, 20, "limit=%d", limit)
			}

			require.Equal(t, all, collected, "limit=%d", limit)
			// 最後のページで「続きあり」と答えて、空のページをもう1回引かせることは無い
			require.Equal(t, (len(all)+limit-1)/limit, pages, "limit=%d", limit)
		}
	})

	t.Run("FindByUserId_正常系_記録を指定するとその記録の本人の対戦を1戦目から全件返す", func(t *testing.T) {
		// get_record が使う。件数を指定しなければ切らず、続きの位置も返らない
		got, next, err := r.FindByUserId(ctx, uid, &entity.McpMatchFilter{RecordId: "rec-x1"})

		require.NoError(t, err)
		require.Nil(t, next)
		// 他人が足した対戦(x1c)と消した対戦(x1d)は出ない
		require.Equal(t, []string{"mat-x1a", "mat-x1b", "mat-x1e"}, ids(got))
		require.Equal(t, []int{1, 2, 3}, []int{got[0].Order, got[1].Order, got[2].Order})
		// 他人が足したゲームと消したゲームは出ない。他人のタグも出ない
		require.Len(t, got[0].Match.Games, 2)
		require.Len(t, got[0].Match.Tags, 2)

		// 番号は、記録をまたいで引いたときと同じ
		orderById := map[string]int{}
		for _, hit := range find(entity.McpMatchFilter{}) {
			orderById[hit.Match.ID] = hit.Order
		}
		for _, recordId := range []string{"rec-x1", "rec-x2", "rec-x3", "rec-x7", "rec-x8", "rec-x6", "rec-x4"} {
			hits, _, err := r.FindByUserId(ctx, uid, &entity.McpMatchFilter{RecordId: recordId})
			require.NoError(t, err)
			require.NotEmpty(t, hits, recordId)

			for index, hit := range hits {
				require.Equal(t, recordId, hit.Record.ID)
				// 1戦目から順に並んで返る
				require.Equal(t, index+1, hit.Order, "%s の %s", recordId, hit.Match.ID)
				require.Equal(t, orderById[hit.Match.ID], hit.Order, "%s の %s", recordId, hit.Match.ID)
			}
		}

		// 他人の記録・消した記録・無い記録を指定しても、何も返らない
		for _, recordId := range []string{"rec-o1", "rec-x5", "rec-none"} {
			hits, next, err := r.FindByUserId(ctx, uid, &entity.McpMatchFilter{RecordId: recordId})
			require.NoError(t, err)
			require.Empty(t, hits, recordId)
			require.Nil(t, next)
		}
	})

	t.Run("FindByUserId_正常系_絞り込みと続きの位置を併せて使える", func(t *testing.T) {
		first := find(entity.McpMatchFilter{Result: string(entity.MatchResultLose), Limit: 2})
		require.Equal(t, []string{"mat-x1b", "mat-x1e"}, ids(first))

		last := first[len(first)-1]
		rest := find(entity.McpMatchFilter{
			Result: string(entity.MatchResultLose), Limit: 2,
			Cursor: &entity.McpMatchCursor{EventDate: last.Record.EventDate, RecordID: last.Record.ID, Order: last.Order},
		})
		require.Equal(t, []string{"mat-x3a", "mat-x7b"}, ids(rest))

		// 絞り込んだ結果がちょうど件数ぶんなら、続きは無い(負けは 6 件)
		_, next, err := r.FindByUserId(ctx, uid, &entity.McpMatchFilter{Result: string(entity.MatchResultLose), Limit: 6})
		require.NoError(t, err)
		require.Nil(t, next)
		_, next, err = r.FindByUserId(ctx, uid, &entity.McpMatchFilter{Result: string(entity.MatchResultLose), Limit: 5})
		require.NoError(t, err)
		require.Equal(t, &entity.McpMatchCursor{EventDate: "2026-11-12", RecordID: "rec-x8", Order: 2}, next)
	})

	t.Run("FindByUserId_正常系_ほかの利用者にはその人の記録のその人の対戦だけを返す", func(t *testing.T) {
		got, _, err := r.FindByUserId(ctx, otherUid, &entity.McpMatchFilter{Limit: 100})

		require.NoError(t, err)
		// 本人(uid)が他人の記録へ足した対戦(o1b)も、他人が本人の記録へ足した対戦(x1c)も出ない
		require.Equal(t, []string{"mat-o1a"}, ids(got))
		require.Equal(t, 1, got[0].Order)
	})

	t.Run("FindByUserId_正常系_対戦の無い利用者には空のスライスを返す", func(t *testing.T) {
		got, next, err := r.FindByUserId(ctx, "nobody", &entity.McpMatchFilter{Limit: 100})

		require.NoError(t, err)
		require.NotNil(t, got)
		require.Empty(t, got)
		require.Nil(t, next)
	})

	// データを書き換えるので、最後に置く
	t.Run("FindByUserId_正常系_長いメモは上限より1文字多いところまでしか読まず記録のメモは読まない", func(t *testing.T) {
		// メモは1件1万字まで書ける。全文を読んでから切ると、作り込んだ記録1件でメモリを使い切れる。
		// 上限より1文字多く読むのは、切ったかどうかを呼び出し側が判定するため。バイトではなく文字で数える
		long := strings.Repeat("あ", 10000)
		require.NoError(t, db.Exec("UPDATE matches SET memo = ? WHERE id = 'mat-x1a'", long).Error)
		require.NoError(t, db.Exec("UPDATE games SET memo = ? WHERE id = 'gam-x1a2'", long).Error)
		require.NoError(t, db.Exec("UPDATE records SET memo = ? WHERE id = 'rec-x1'", long).Error)
		// 上限ちょうどのメモは欠けない
		exact := strings.Repeat("い", entity.McpMatchMemoMaxLength)
		require.NoError(t, db.Exec("UPDATE matches SET memo = ? WHERE id = 'mat-x1b'", exact).Error)

		got := find(entity.McpMatchFilter{RecordId: "rec-x1"})

		require.Equal(t, []string{"mat-x1a", "mat-x1b", "mat-x1e"}, ids(got))
		require.Equal(t, strings.Repeat("あ", entity.McpMatchMemoMaxLength+1), got[0].Match.Memo)
		// ゲームは作った順(x1a1 → x1a2)
		require.Equal(t, strings.Repeat("あ", entity.McpMatchMemoMaxLength+1), got[0].Match.Games[1].Memo)
		require.Equal(t, exact, got[1].Match.Memo)
		require.Equal(t, "ベンチを狙われた", got[2].Match.Memo)
		// 記録のメモは対戦の検索では返さないので、読まない
		require.Empty(t, got[0].Record.Memo)

		// メモの有無の絞り込みは、切る前の列で判定する
		require.Contains(t, ids(find(entity.McpMatchFilter{HasMemo: true})), "mat-x1a")
	})
}

// AI エージェント向け(MCP)の記録読み取り。JOIN の条件(本人のものだけ繋ぐ・消したものは繋がない)と
// 並び・続きの位置は SQL の振る舞いなので、実 DB で確かめる。
func TestIntegrationMcpRecordRepository(t *testing.T) {
	db := setupIntegrationDB(
		t, "record_tags", "matches", "records", "tags", "deck_codes", "decks",
		"unofficial_events", "tonamel_events", "official_events",
	)

	const (
		uid      = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		otherUid = "CeQ0Oa9g9uRThL11lj4l45VAg8p1"
	)

	ctx := context.Background()
	r := NewMcpRecord(db)

	now := time.Now().Local().Truncate(time.Microsecond)
	day := func(month time.Month, d int) time.Time {
		return time.Date(2026, month, d, 0, 0, 0, 0, time.Local)
	}
	deleted := gorm.DeletedAt{Time: now, Valid: true}

	// 公式イベント。店舗名の無いもの(シティリーグ)と、あるもの(ジムバトル)
	require.NoError(t, db.Exec(
		`INSERT INTO official_events (id, title, address, venue, date, type_name, league_title, shop_name) VALUES
			(9001, 'シティリーグ シーズン1', '東京都', '会場A', '2026-12-05', 'シティリーグ', 'マスター', NULL),
			(9002, 'ジムバトル', '大阪府', '会場B', '2026-12-05', 'ジムバトル', NULL, 'ショップB')`,
	).Error)
	require.NoError(t, db.Create(&model.TonamelEvent{ID: "tnm01", Title: "オンライン大会", CreatedAt: now, UpdatedAt: now}).Error)

	// 自由形式イベント: 本人のもの・本人が消したもの・他人のもの
	require.NoError(t, db.Create(&model.UnofficialEvent{ID: "ue-m1", CreatedAt: now, UpdatedAt: now, UserId: uid, Title: "自主大会", Date: day(12, 1)}).Error)
	require.NoError(t, db.Create(&model.UnofficialEvent{ID: "ue-m-del", CreatedAt: now, UpdatedAt: now, DeletedAt: deleted, UserId: uid, Title: "消した自主大会", Date: day(10, 25)}).Error)
	require.NoError(t, db.Create(&model.UnofficialEvent{ID: "ue-m-other", CreatedAt: now, UpdatedAt: now, UserId: otherUid, Title: "他人の自主大会", Date: day(11, 10)}).Error)

	// デッキ: 本人のもの・本人が消したもの・他人のもの
	require.NoError(t, db.Create(&model.Deck{ID: "deck-m1", CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "リザードン"}).Error)
	require.NoError(t, db.Create(&model.Deck{ID: "deck-m-del", CreatedAt: now, UpdatedAt: now, DeletedAt: deleted, UserId: uid, Name: "消したデッキ"}).Error)
	require.NoError(t, db.Create(&model.Deck{ID: "deck-m-other", CreatedAt: now, UpdatedAt: now, UserId: otherUid, Name: "他人のデッキ"}).Error)

	// デッキコード: 本人のデッキのもの・消したもの・他人のデッキのもの
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-m1", CreatedAt: now, UpdatedAt: now, UserId: uid, DeckId: "deck-m1", Code: "aaaaaa-bbbbbb-cccccc"}).Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-m-del", CreatedAt: now, UpdatedAt: now, DeletedAt: deleted, UserId: uid, DeckId: "deck-m1", Code: "dddddd-eeeeee-ffffff"}).Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-m-other", CreatedAt: now, UpdatedAt: now, UserId: otherUid, DeckId: "deck-m-other", Code: "xxxxxx-yyyyyy-zzzzzz"}).Error)

	// タグ: 本人のもの2つと、本人が消したもの
	require.NoError(t, db.Create(&model.Tag{ID: "mtag-1", CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "調整中"}).Error)
	require.NoError(t, db.Create(&model.Tag{ID: "mtag-2", CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "本番"}).Error)
	require.NoError(t, db.Create(&model.Tag{ID: "mtag-del", CreatedAt: now, UpdatedAt: now, DeletedAt: deleted, UserId: uid, Name: "消したタグ"}).Error)
	// 他人が作ったタグと、運営が用意したプリセットのタグ
	require.NoError(t, db.Create(&model.Tag{ID: "mtag-other", CreatedAt: now, UpdatedAt: now, UserId: otherUid, Name: "他人のタグ"}).Error)
	require.NoError(t, db.Create(&model.Tag{ID: "mtag-preset", CreatedAt: now, UpdatedAt: now, Name: "🥇 優勝", PresetFlg: true, PresetCategory: entity.TagPresetCategoryPlacement}).Error)

	record := func(id string, userId string, eventDate time.Time) *model.Record {
		return &model.Record{ID: id, CreatedAt: now, UpdatedAt: now, UserId: userId, EventDate: eventDate, RegulationId: entity.RegulationIdStandard}
	}
	create := func(m *model.Record) {
		t.Helper()
		require.NoError(t, db.Create(m).Error)
	}

	// 本人の記録。並びは「対戦した日の新しい順、同じ日は ID の新しい順、日付の無いものは最後」なので
	// 期待する順は m02, m01, m03, m04, m05, m06, m10, m11, m12, m08, m07。
	m01 := record("rec-m01", uid, day(12, 5))
	m01.OfficialEventId, m01.DeckId, m01.DeckCodeId, m01.Memo = model.NullableOfficialEventId(9001), "deck-m1", "dc-m1", "先攻を取れた"
	create(m01)
	m02 := record("rec-m02", uid, day(12, 5)) // m01 と同じ日
	m02.OfficialEventId = model.NullableOfficialEventId(9002)
	create(m02)
	m03 := record("rec-m03", uid, day(12, 3))
	m03.TonamelEventId = "tnm01"
	create(m03)
	m04 := record("rec-m04", uid, day(12, 1))
	m04.UnofficialEventId, m04.RegulationId, m04.IgnoreStatsFlg = "ue-m1", entity.RegulationIdHallOfFame, true
	create(m04)
	m05 := record("rec-m05", uid, day(11, 20)) // 消したデッキを指す
	m05.DeckId = "deck-m-del"
	create(m05)
	m06 := record("rec-m06", uid, day(11, 10)) // 他人の自由形式イベント・デッキ・デッキコードを指す
	m06.UnofficialEventId, m06.DeckId, m06.DeckCodeId = "ue-m-other", "deck-m-other", "dc-m-other"
	create(m06)
	create(record("rec-m07", uid, now))       // 下で対戦した日を NULL にする
	create(record("rec-m08", uid, now))       // 同上
	m09 := record("rec-m09", uid, day(11, 5)) // 消した記録
	m09.DeletedAt = deleted
	create(m09)
	m10 := record("rec-m10", uid, day(11, 1)) // 消したデッキコードを指す
	m10.DeckId, m10.DeckCodeId = "deck-m1", "dc-m-del"
	create(m10)
	m11 := record("rec-m11", uid, day(10, 30)) // デッキは本人のものだが、デッキコードは他人のデッキのもの
	m11.DeckId, m11.DeckCodeId = "deck-m1", "dc-m-other"
	create(m11)
	m12 := record("rec-m12", uid, day(10, 25)) // 消した自由形式イベントを指す
	m12.UnofficialEventId = "ue-m-del"
	create(m12)
	require.NoError(t, db.Exec("UPDATE records SET event_date = NULL WHERE id IN ?", []string{"rec-m07", "rec-m08"}).Error)

	// 他人の記録。本人の記録より新しい日付にして、紛れ込めば先頭に出るようにする
	o01 := record("rec-o01", otherUid, day(12, 6))
	o01.DeckId, o01.DeckCodeId, o01.Memo = "deck-m-other", "dc-m-other", "他人のメモ"
	create(o01)

	// 付与した順は mtag-2, mtag-1。消したタグは返らない。
	// 他人のタグ(保存時の検証が入る前に付けられたものを想定)は返さず、プリセットは返す
	require.NoError(t, db.Exec(
		`INSERT INTO record_tags (record_id, tag_id, position) VALUES
			('rec-m01', 'mtag-2', 1), ('rec-m01', 'mtag-1', 2), ('rec-m01', 'mtag-del', 3),
			('rec-m01', 'mtag-other', 4), ('rec-m01', 'mtag-preset', 5), ('rec-o01', 'mtag-1', 1)`,
	).Error)

	wantOrder := []string{
		"rec-m02", "rec-m01", "rec-m03", "rec-m04", "rec-m05", "rec-m06",
		"rec-m10", "rec-m11", "rec-m12", "rec-m08", "rec-m07",
	}

	ids := func(records []*entity.McpRecord) []string {
		ret := make([]string, 0, len(records))
		for _, record := range records {
			ret = append(ret, record.ID)
		}
		return ret
	}
	find := func(filter entity.McpRecordFilter) []*entity.McpRecord {
		t.Helper()
		if filter.Limit == 0 {
			filter.Limit = 50
		}
		got, err := r.FindByUserId(ctx, uid, &filter)
		require.NoError(t, err)
		return got
	}
	byId := func(records []*entity.McpRecord, id string) *entity.McpRecord {
		t.Helper()
		for _, record := range records {
			if record.ID == id {
				return record
			}
		}
		require.Failf(t, "記録が見つからない", "id=%s", id)
		return nil
	}

	t.Run("正常系_本人の消していない記録だけを決まった順で返す", func(t *testing.T) {
		got := find(entity.McpRecordFilter{})

		// 他人の記録(rec-o01)と消した記録(rec-m09)は含まれない
		require.Equal(t, wantOrder, ids(got))
	})

	t.Run("正常系_公式イベントとデッキとタグの名前が載り日付はずれない", func(t *testing.T) {
		got := byId(find(entity.McpRecordFilter{}), "rec-m01")

		// 接続のタイムゾーンは Asia/Tokyo。DATE を時刻つきで扱うと前日(12/04)になる
		require.Equal(t, "2026-12-05", got.EventDate)
		require.True(t, now.Equal(got.CreatedAt))
		// 店舗名が無いので開催場所は会場
		require.Equal(t, &entity.McpRecordEvent{
			Type: entity.McpEventTypeOfficial, Title: "シティリーグ シーズン1", Category: "シティリーグ", League: "マスター", Place: "会場A",
		}, got.Event)
		require.Equal(t, "deck-m1", got.DeckId)
		require.Equal(t, "リザードン", got.DeckName)
		require.Equal(t, "dc-m1", got.DeckCodeId)
		require.Equal(t, "aaaaaa-bbbbbb-cccccc", got.DeckCode)
		require.Equal(t, "スタンダード", got.Regulation)
		require.Equal(t, "先攻を取れた", got.Memo)
		require.False(t, got.IgnoreStatsFlg)
		// 付与した順。消したタグと他人のタグは出ず、プリセットは出る
		require.Equal(t, []string{"本番", "調整中", "🥇 優勝"}, got.Tags)
	})

	t.Run("正常系_イベントの種類ごとに名前が載る", func(t *testing.T) {
		got := find(entity.McpRecordFilter{})

		// 店舗名があれば開催場所は店舗名
		require.Equal(t, &entity.McpRecordEvent{
			Type: entity.McpEventTypeOfficial, Title: "ジムバトル", Category: "ジムバトル", Place: "ショップB",
		}, byId(got, "rec-m02").Event)
		require.Equal(t, &entity.McpRecordEvent{Type: entity.McpEventTypeTonamel, Title: "オンライン大会"}, byId(got, "rec-m03").Event)

		m04 := byId(got, "rec-m04")
		require.Equal(t, &entity.McpRecordEvent{Type: entity.McpEventTypeUnofficial, Title: "自主大会"}, m04.Event)
		require.Equal(t, "殿堂", m04.Regulation)
		require.True(t, m04.IgnoreStatsFlg)

		// イベントに紐づかない記録
		require.Nil(t, byId(got, "rec-m05").Event)
		// 対戦した日の無い記録
		require.Empty(t, byId(got, "rec-m07").EventDate)
	})

	t.Run("正常系_他人のものや消したものの名前は載せない", func(t *testing.T) {
		got := find(entity.McpRecordFilter{})

		// 消したデッキ
		m05 := byId(got, "rec-m05")
		require.Empty(t, m05.DeckId)
		require.Empty(t, m05.DeckName)

		// 他人の自由形式イベント・デッキ・デッキコード。種類だけは記録自身の列から分かる
		m06 := byId(got, "rec-m06")
		require.Equal(t, &entity.McpRecordEvent{Type: entity.McpEventTypeUnofficial}, m06.Event)
		require.Empty(t, m06.DeckId)
		require.Empty(t, m06.DeckName)
		require.Empty(t, m06.DeckCodeId)
		require.Empty(t, m06.DeckCode)

		// 消したデッキコード。デッキの名前は載る
		m10 := byId(got, "rec-m10")
		require.Equal(t, "リザードン", m10.DeckName)
		require.Empty(t, m10.DeckCodeId)
		require.Empty(t, m10.DeckCode)

		// 本人のデッキに、他人のデッキのデッキコードが付いている記録
		m11 := byId(got, "rec-m11")
		require.Equal(t, "リザードン", m11.DeckName)
		require.Empty(t, m11.DeckCodeId)
		require.Empty(t, m11.DeckCode)

		// 消した自由形式イベント
		require.Equal(t, &entity.McpRecordEvent{Type: entity.McpEventTypeUnofficial}, byId(got, "rec-m12").Event)
	})

	t.Run("正常系_期間は両端を含み日付の無い記録は外れる", func(t *testing.T) {
		require.Equal(t, []string{"rec-m03", "rec-m04"}, ids(find(entity.McpRecordFilter{From: "2026-12-01", To: "2026-12-03"})))
		require.Equal(t, []string{"rec-m02", "rec-m01"}, ids(find(entity.McpRecordFilter{From: "2026-12-05"})))
		require.Equal(t, []string{"rec-m11", "rec-m12"}, ids(find(entity.McpRecordFilter{To: "2026-10-30"})))
		require.Empty(t, find(entity.McpRecordFilter{From: "2027-01-01"}))
	})

	t.Run("正常系_デッキとイベントの種類で絞れる", func(t *testing.T) {
		require.Equal(t, []string{"rec-m01", "rec-m10", "rec-m11"}, ids(find(entity.McpRecordFilter{DeckId: "deck-m1"})))
		require.Equal(t, []string{"rec-m02", "rec-m01"}, ids(find(entity.McpRecordFilter{EventType: entity.McpEventTypeOfficial})))
		require.Equal(t, []string{"rec-m03"}, ids(find(entity.McpRecordFilter{EventType: entity.McpEventTypeTonamel})))
		require.Equal(t, []string{"rec-m04", "rec-m06", "rec-m12"}, ids(find(entity.McpRecordFilter{EventType: entity.McpEventTypeUnofficial})))
		require.Equal(t, []string{"rec-m01"}, ids(find(entity.McpRecordFilter{
			DeckId: "deck-m1", EventType: entity.McpEventTypeOfficial, From: "2026-12-01", To: "2026-12-31",
		})))

		// 他人のデッキの ID で絞っても、返るのは本人の記録だけ(他人の rec-o01 は出ない)
		require.Equal(t, []string{"rec-m06"}, ids(find(entity.McpRecordFilter{DeckId: "deck-m-other"})))
	})

	t.Run("正常系_続きの位置で1件も飛ばさず重ならずに最後まで辿れる", func(t *testing.T) {
		// 1件ずつだと「同じ日の途中」と「日付のある記録から無い記録への境目」を必ず踏む
		for _, limit := range []int{1, 2, 3, 4, 50} {
			var walked []string
			var cursor *entity.McpRecordCursor

			for page := 0; page < 20; page++ {
				got := find(entity.McpRecordFilter{Limit: limit, Cursor: cursor})
				if len(got) == 0 {
					break
				}
				require.LessOrEqual(t, len(got), limit)

				walked = append(walked, ids(got)...)
				last := got[len(got)-1]
				cursor = &entity.McpRecordCursor{EventDate: last.EventDate, ID: last.ID}
			}

			require.Equal(t, wantOrder, walked, "limit=%d", limit)
		}
	})

	t.Run("正常系_続きの位置は絞り込みと組み合わせても本人の記録だけを返す", func(t *testing.T) {
		got := find(entity.McpRecordFilter{
			EventType: entity.McpEventTypeUnofficial,
			Cursor:    &entity.McpRecordCursor{EventDate: "2026-12-01", ID: "rec-m04"},
		})
		require.Equal(t, []string{"rec-m06", "rec-m12"}, ids(got))

		// 他人の記録より新しい位置から辿っても、他人の記録は出ない
		got = find(entity.McpRecordFilter{Cursor: &entity.McpRecordCursor{EventDate: "2026-12-31", ID: "zzz"}})
		require.Equal(t, wantOrder, ids(got))
	})

	t.Run("正常系_他人として引けばその人の記録だけが返る", func(t *testing.T) {
		got, err := r.FindByUserId(ctx, otherUid, &entity.McpRecordFilter{Limit: 50})

		require.NoError(t, err)
		require.Equal(t, []string{"rec-o01"}, ids(got))
		require.Equal(t, "他人のデッキ", got[0].DeckName)
		require.Equal(t, "xxxxxx-yyyyyy-zzzzzz", got[0].DeckCode)
		// その人から見れば、uid のタグ(mtag-1)は他人のタグなので出ない
		require.Empty(t, got[0].Tags)
	})

	t.Run("FindByIdAndUserId_正常系_本人のデッキに他人が足したバージョンのデッキコードは返さない", func(t *testing.T) {
		// バージョンを足せるのはデッキの持ち主だけ(保存時に検証している)が、それ以前のデータへの備え。
		// デッキの一覧・詳細(McpDeck)も同じく、持ち主が作ったバージョンだけを返す。
		foreign := &model.DeckCode{ID: "dc-m-foreign", CreatedAt: now, UpdatedAt: now, UserId: otherUid, DeckId: "deck-m1", Code: "111111-222222-333333"}
		require.NoError(t, db.Create(foreign).Error)
		rec := record("rec-m99", uid, day(9, 1))
		rec.DeckId, rec.DeckCodeId = "deck-m1", "dc-m-foreign"
		create(rec)
		// 他のテストと、このテストのデータの上に足す確認用のデータに影響しないよう、ここで消す
		t.Cleanup(func() {
			require.NoError(t, db.Unscoped().Delete(&model.Record{}, "id = ?", "rec-m99").Error)
			require.NoError(t, db.Unscoped().Delete(&model.DeckCode{}, "id = ?", "dc-m-foreign").Error)
		})

		got, err := r.FindByIdAndUserId(ctx, "rec-m99", uid)

		require.NoError(t, err)
		require.Equal(t, "リザードン", got.DeckName)
		require.Empty(t, got.DeckCodeId)
		require.Empty(t, got.DeckCode)
	})

	t.Run("FindByIdAndUserId_正常系_本人の記録を名前つきで返す", func(t *testing.T) {
		got, err := r.FindByIdAndUserId(ctx, "rec-m01", uid)

		require.NoError(t, err)
		require.Equal(t, "rec-m01", got.ID)
		require.Equal(t, "2026-12-05", got.EventDate)
		require.Equal(t, "シティリーグ シーズン1", got.Event.Title)
		require.Equal(t, "リザードン", got.DeckName)
		require.Equal(t, []string{"本番", "調整中", "🥇 優勝"}, got.Tags)
	})

	t.Run("FindByIdAndUserId_異常系_他人の記録と消した記録と無い記録は区別なく見つからない", func(t *testing.T) {
		for _, id := range []string{"rec-o01", "rec-m09", "rec-none"} {
			got, err := r.FindByIdAndUserId(ctx, id, uid)

			require.ErrorIs(t, err, apperror.ErrRecordNotFound, id)
			require.Nil(t, got, id)
		}
	})

	// データを書き換えるので、最後に置く
	t.Run("正常系_長いメモは一覧でも1件でも上限より1文字多いところまでしか読まない", func(t *testing.T) {
		long := strings.Repeat("あ", 10000)
		require.NoError(t, db.Exec("UPDATE records SET memo = ? WHERE id = 'rec-m01'", long).Error)

		// 一覧は先頭だけ(全文は get_record に任せる)
		listed := byId(find(entity.McpRecordFilter{}), "rec-m01")
		require.Equal(t, strings.Repeat("あ", entity.McpRecordListMemoMaxLength+1), listed.Memo)

		got, err := r.FindByIdAndUserId(ctx, "rec-m01", uid)
		require.NoError(t, err)
		require.Equal(t, strings.Repeat("あ", entity.McpRecordMemoMaxLength+1), got.Memo)
	})
}

// お気に入りは decks の列ではなく user_favorite_decks で管理している。
// JOIN の当たり方・並び順・削除の連鎖は sqlmock では確かめられないため、実DBで見る。
func TestIntegrationUserFavoriteDeckRepository(t *testing.T) {
	db := setupIntegrationDB(t, "user_favorite_decks", "deck_codes", "decks")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	now := time.Now().Local().Truncate(time.Microsecond)
	// 「古いデッキをお気に入りにすると、新しいデッキより前に出る」ことを見たいので、
	// お気に入りにするデッキ(deck-old)の作成日時を最も古くしておく。
	require.NoError(t, db.Create(&model.Deck{ID: "deck-old", CreatedAt: now.Add(-2 * time.Hour), UpdatedAt: now, UserId: uid, Name: "古いデッキ"}).Error)
	require.NoError(t, db.Create(&model.Deck{ID: "deck-new", CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "新しいデッキ"}).Error)

	ctx := context.Background()
	r := NewUserFavoriteDeck(db)
	deckRepository := NewDeck(db)

	favoritedAt := now.Add(-time.Minute)

	t.Run("正常系_お気に入りを追加して取得できる", func(t *testing.T) {
		require.NoError(t, r.Create(ctx, entity.NewUserFavoriteDeck(uid, "deck-old", favoritedAt)))

		favorites, err := r.FindByUserId(ctx, uid)

		require.NoError(t, err)
		require.Len(t, favorites, 1)
		require.Equal(t, "deck-old", favorites[0].DeckId)
		// DBから戻る時刻は Location が接続のTZ(Asia/Tokyo)になるため、
		// 表現ではなく指している瞬間で比べる。
		require.True(t, favoritedAt.Equal(favorites[0].CreatedAt))
	})

	t.Run("正常系_お気に入りのデッキが作成日時によらず一覧の先頭に来る", func(t *testing.T) {
		decks, err := deckRepository.FindAll(ctx, uid)

		require.NoError(t, err)
		require.Len(t, decks, 2)
		require.Equal(t, "deck-old", decks[0].ID)
		require.True(t, favoritedAt.Equal(decks[0].FavoritedAt))
		// お気に入りでないデッキは FavoritedAt がゼロ値のまま
		require.Equal(t, "deck-new", decks[1].ID)
		require.True(t, decks[1].FavoritedAt.IsZero())
	})

	t.Run("正常系_デッキを削除するとお気に入りも消える", func(t *testing.T) {
		require.NoError(t, deckRepository.Delete(ctx, "deck-old"))

		favorites, err := r.FindByUserId(ctx, uid)

		require.NoError(t, err)
		require.Empty(t, favorites)
	})

	t.Run("正常系_解除したお気に入りは一覧に残らない", func(t *testing.T) {
		require.NoError(t, r.Create(ctx, entity.NewUserFavoriteDeck(uid, "deck-new", favoritedAt)))
		require.NoError(t, r.Delete(ctx, uid, "deck-new"))

		favorites, err := r.FindByUserId(ctx, uid)

		require.NoError(t, err)
		require.Empty(t, favorites)
	})
}

// タグは tags マスタと deck_tags / deck_code_tags 中間テーブルにまたがる。
// 生SQLの INSERT/DELETE(replaceTags)と JOIN 読み出し(findTagsBy*)、削除時の連鎖は
// sqlmock では確かめられないため、実DBで一連の往復を見る。
func TestIntegrationTagRepository(t *testing.T) {
	db := setupIntegrationDB(t, "deck_code_tags", "deck_tags", "tags", "deck_codes", "decks")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	const otherUid = "KBp7roRDZobZg1t0OPzFR1kvLeO2"

	now := time.Now().Local().Truncate(time.Microsecond)

	// 付与先(FK制約があるため先に用意する)
	require.NoError(t, db.Create(&model.Deck{ID: "deck-t1", CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "デッキ"}).Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-t1", CreatedAt: now, UpdatedAt: now, UserId: uid, DeckId: "deck-t1", Code: "aaaa"}).Error)

	ctx := context.Background()
	r := NewTag(db)
	deckRepository := NewDeck(db)
	deckCodeRepository := NewDeckCode(db)

	t.Run("正常系_タグを保存して一覧と名前引きで取得できる", func(t *testing.T) {
		require.NoError(t, r.Save(ctx, entity.NewTag("tag-1", now, now, uid, "アグロ", "#ff0000", false, "", "")))
		require.NoError(t, r.Save(ctx, entity.NewTag("tag-2", now.Add(time.Second), now, uid, "コントロール", "", false, "", "")))
		// 他人のタグは混ざってはいけない
		require.NoError(t, r.Save(ctx, entity.NewTag("tag-x", now, now, otherUid, "アグロ", "", false, "", "")))

		tags, err := r.FindByUserId(ctx, uid)
		require.NoError(t, err)
		require.Len(t, tags, 2)
		// created_at の降順
		require.Equal(t, "tag-2", tags[0].ID)
		require.Equal(t, "tag-1", tags[1].ID)
		require.Equal(t, "#ff0000", tags[1].Color)

		got, err := r.FindByUserIdAndName(ctx, uid, "アグロ")
		require.NoError(t, err)
		require.Equal(t, "tag-1", got.ID)

		_, err = r.FindByUserIdAndName(ctx, uid, "存在しない")
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})

	t.Run("正常系_FindAttachableByIdsは付与できるタグだけ返す", func(t *testing.T) {
		// 自分のタグ + 存在しないID + 他人のタグ を混ぜても、自分のものだけ返る
		tags, err := r.FindAttachableByIds(ctx, []string{"tag-1", "tag-2", "not-exist", "tag-x"}, uid)
		require.NoError(t, err)
		require.Len(t, tags, 2)

		// 他人のIDだけを自分のuidで引いても空
		tags, err = r.FindAttachableByIds(ctx, []string{"tag-x"}, uid)
		require.NoError(t, err)
		require.Empty(t, tags)
	})

	t.Run("正常系_ReplaceDeckTagsで付与を差分更新しデッキ読み出しに載る", func(t *testing.T) {
		require.NoError(t, r.ReplaceDeckTags(ctx, "deck-t1", []string{"tag-1", "tag-2", "tag-1"})) // 重複は無視される

		deck, err := deckRepository.FindById(ctx, "deck-t1")
		require.NoError(t, err)
		require.Len(t, deck.Tags, 2)
		// 付与した順(tag-1, tag-2)で並ぶ。tag-1 の created_at は tag-2 より前なので、
		// これは created_at 降順とは逆であり、付与順(position)で並んでいることを保証する。
		require.Equal(t, "tag-1", deck.Tags[0].ID)
		require.Equal(t, "tag-2", deck.Tags[1].ID)

		// DBに保存される position は1始まり(0始まりではない)であることを実値で確認する。
		var positions []int
		require.NoError(t, db.Raw(
			"SELECT position FROM deck_tags WHERE deck_id = ? ORDER BY position", "deck-t1",
		).Scan(&positions).Error)
		require.Equal(t, []int{1, 2}, positions)

		// 付与し直すと順序も入れ替わる(tag-2 を先に付ける)
		require.NoError(t, r.ReplaceDeckTags(ctx, "deck-t1", []string{"tag-2", "tag-1"}))
		deck, err = deckRepository.FindById(ctx, "deck-t1")
		require.NoError(t, err)
		require.Len(t, deck.Tags, 2)
		require.Equal(t, "tag-2", deck.Tags[0].ID)
		require.Equal(t, "tag-1", deck.Tags[1].ID)

		// 集合を tag-2 だけに絞る
		require.NoError(t, r.ReplaceDeckTags(ctx, "deck-t1", []string{"tag-2"}))
		deck, err = deckRepository.FindById(ctx, "deck-t1")
		require.NoError(t, err)
		require.Len(t, deck.Tags, 1)
		require.Equal(t, "tag-2", deck.Tags[0].ID)

		// 空にすると付与が消える
		require.NoError(t, r.ReplaceDeckTags(ctx, "deck-t1", []string{}))
		deck, err = deckRepository.FindById(ctx, "deck-t1")
		require.NoError(t, err)
		require.Empty(t, deck.Tags)
	})

	t.Run("正常系_ReplaceDeckCodeTagsで付与しデッキコード読み出しに載る", func(t *testing.T) {
		require.NoError(t, r.ReplaceDeckCodeTags(ctx, "dc-t1", []string{"tag-1"}))

		deckcode, err := deckCodeRepository.FindById(ctx, "dc-t1")
		require.NoError(t, err)
		require.Len(t, deckcode.Tags, 1)
		require.Equal(t, "tag-1", deckcode.Tags[0].ID)

		// デッキ読み出しでも、最新バージョン(latest_deck_code)のタグが載る
		// (新バージョン作成時のタグ継承で使う。dc-t1 は deck-t1 唯一=最新のデッキコード)。
		deck, err := deckRepository.FindById(ctx, "deck-t1")
		require.NoError(t, err)
		require.NotNil(t, deck.LatestDeckCode)
		require.Equal(t, "dc-t1", deck.LatestDeckCode.ID)
		require.Len(t, deck.LatestDeckCode.Tags, 1)
		require.Equal(t, "tag-1", deck.LatestDeckCode.Tags[0].ID)
	})

	t.Run("正常系_タグ削除で本体は論理削除され中間テーブルの付与も消える", func(t *testing.T) {
		// deck-t1 に tag-1 を付け直してから tag-1 を消す
		require.NoError(t, r.ReplaceDeckTags(ctx, "deck-t1", []string{"tag-1"}))

		require.NoError(t, r.Delete(ctx, "tag-1"))

		// 論理削除されて名前引き・ID引きの対象から外れる
		_, err := r.FindByUserIdAndName(ctx, uid, "アグロ")
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		_, err = r.FindById(ctx, "tag-1")
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)

		// 付与(deck_tags / deck_code_tags)も消えている
		deck, err := deckRepository.FindById(ctx, "deck-t1")
		require.NoError(t, err)
		require.Empty(t, deck.Tags)

		deckcode, err := deckCodeRepository.FindById(ctx, "dc-t1")
		require.NoError(t, err)
		require.Empty(t, deckcode.Tags)

		// 一覧には残った tag-2 だけが返る
		tags, err := r.FindByUserId(ctx, uid)
		require.NoError(t, err)
		require.Len(t, tags, 1)
		require.Equal(t, "tag-2", tags[0].ID)
	})

	t.Run("正常系_プリセットタグは一覧と別枠で扱われ誰でも付与できる", func(t *testing.T) {
		// プリセット(全ユーザー共通): user_id='' / preset_flg=true
		require.NoError(t, r.Save(ctx, entity.NewTag("preset-1", now, now, "", "マスターボール", "#FF007F", true, entity.TagPresetCategoryAceSpec, "")))

		// ユーザーの一覧(FindByUserId)にはプリセットは出ない
		userTags, err := r.FindByUserId(ctx, uid)
		require.NoError(t, err)
		require.Len(t, userTags, 1)
		require.Equal(t, "tag-2", userTags[0].ID)

		// プリセット一覧には出る
		presets, err := r.FindPresets(ctx, entity.TagPresetCategoryAceSpec)
		require.NoError(t, err)
		require.Len(t, presets, 1)
		require.Equal(t, "preset-1", presets[0].ID)
		require.True(t, presets[0].PresetFlg)

		// 付与可否: 自分のタグ + プリセットは付与できるが、他人のタグは付与できない
		attachable, err := r.FindAttachableByIds(ctx, []string{"tag-2", "preset-1", "tag-x"}, uid)
		require.NoError(t, err)
		require.Len(t, attachable, 2)

		// ユーザーが自分のデッキにプリセットを付与でき、読み出しに載る(preset_flgも復元される)
		require.NoError(t, r.ReplaceDeckTags(ctx, "deck-t1", []string{"preset-1"}))
		deck, err := deckRepository.FindById(ctx, "deck-t1")
		require.NoError(t, err)
		require.Len(t, deck.Tags, 1)
		require.Equal(t, "preset-1", deck.Tags[0].ID)
		require.True(t, deck.Tags[0].PresetFlg)
	})
}

// FindPresets はプリセットを id 昇順(=作成順=ACE SPEC の card id 昇順)で返す。
// name 昇順ではないことを、id の昇順と name の昇順が逆になるデータで確認する。
func TestIntegrationTagPresetOrder(t *testing.T) {
	db := setupIntegrationDB(t, "tags")
	ctx := context.Background()
	r := NewTag(db)

	now := time.Now().Local().Truncate(time.Microsecond)

	// id "aaa..."(小) の name は "ゼ..."(後方)、id "zzz..."(大) の name は "ア..."(前方)。
	// FindPresets が id 昇順なら [小id, 大id]、name 昇順なら [大id, 小id] になる。
	smallID := "aaaaaaaaaaaaaaaaaaaaaaaaaa"
	largeID := "zzzzzzzzzzzzzzzzzzzzzzzzzz"
	require.NoError(t, r.Save(ctx, entity.NewTag(smallID, now, now, "", "ゼットプリセット", "#FF007F", true, entity.TagPresetCategoryAceSpec, "")))
	require.NoError(t, r.Save(ctx, entity.NewTag(largeID, now, now, "", "アループリセット", "#FF007F", true, entity.TagPresetCategoryAceSpec, "")))

	presets, err := r.FindPresets(ctx, entity.TagPresetCategoryAceSpec)
	require.NoError(t, err)
	require.Len(t, presets, 2)
	// id 昇順(name 昇順の逆)で返ることを確認する。
	require.Equal(t, smallID, presets[0].ID)
	require.Equal(t, largeID, presets[1].ID)
}

// 記録(record)へのタグ付与。record_tags の生SQL(replaceTags)・JOIN読み出し
// (findTagsByRecordIds)・タグ削除時の連鎖を実DBで確認する。
func TestIntegrationRecordTagRepository(t *testing.T) {
	db := setupIntegrationDB(t, "record_tags", "records", "tags")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	now := time.Now().Local().Truncate(time.Microsecond)

	// 付与先(FK制約: record_tags.record_id -> records.id)
	require.NoError(t, db.Create(&model.Record{ID: "rec-t1", CreatedAt: now, UpdatedAt: now, UserId: uid, EventDate: now, RegulationId: entity.RegulationIdStandard}).Error)

	ctx := context.Background()
	r := NewTag(db)
	recordRepository := NewRecord(db, slog.Default())

	require.NoError(t, r.Save(ctx, entity.NewTag("rtag-1", now, now, uid, "調整中", "", false, "", "")))
	require.NoError(t, r.Save(ctx, entity.NewTag("rtag-2", now.Add(time.Second), now, uid, "本番", "", false, "", "")))
	// 記録向けのプリセット(大会順位)。誰でも付与できる。名前の絵文字まで含めて schema.sql と揃える。
	require.NoError(t, r.Save(ctx, entity.NewTag("rtag-p1", now, now, "", "🥇 優勝", "#FFB900", true, entity.TagPresetCategoryPlacement, "#461901")))

	t.Run("正常系_ReplaceRecordTagsで付与を差分更新し記録の読み出しに載る", func(t *testing.T) {
		require.NoError(t, r.ReplaceRecordTags(ctx, "rec-t1", []string{"rtag-1", "rtag-2"}))

		record, err := recordRepository.FindById(ctx, "rec-t1")
		require.NoError(t, err)
		require.Len(t, record.Tags, 2)
		// 付与した順(rtag-1, rtag-2)で並ぶ
		require.Equal(t, "rtag-1", record.Tags[0].ID)
		require.Equal(t, "rtag-2", record.Tags[1].ID)

		// 集合を rtag-2 だけに絞る
		require.NoError(t, r.ReplaceRecordTags(ctx, "rec-t1", []string{"rtag-2"}))
		record, err = recordRepository.FindById(ctx, "rec-t1")
		require.NoError(t, err)
		require.Len(t, record.Tags, 1)
		require.Equal(t, "rtag-2", record.Tags[0].ID)
	})

	t.Run("正常系_一覧取得でも付与タグがまとめて載る", func(t *testing.T) {
		require.NoError(t, r.ReplaceRecordTags(ctx, "rec-t1", []string{"rtag-p1", "rtag-2"}))

		records, err := recordRepository.FindByUserIdWithFilter(ctx, uid, &entity.RecordListFilter{}, 10, 0, time.Time{}, time.Time{})
		require.NoError(t, err)
		require.Len(t, records, 1)
		require.Len(t, records[0].Tags, 2)
		require.Equal(t, "rtag-p1", records[0].Tags[0].ID)
		require.True(t, records[0].Tags[0].PresetFlg)
		require.Equal(t, entity.TagPresetCategoryPlacement, records[0].Tags[0].PresetCategory)
		// 配色(背景色+文字色)もJOINの読み出しで復元される
		require.Equal(t, "#FFB900", records[0].Tags[0].Color)
		require.Equal(t, "#461901", records[0].Tags[0].TextColor)
	})

	t.Run("正常系_タグ削除で記録への付与も外れる", func(t *testing.T) {
		require.NoError(t, r.ReplaceRecordTags(ctx, "rec-t1", []string{"rtag-1", "rtag-2"}))

		require.NoError(t, r.Delete(ctx, "rtag-1"))

		record, err := recordRepository.FindById(ctx, "rec-t1")
		require.NoError(t, err)
		require.Len(t, record.Tags, 1)
		require.Equal(t, "rtag-2", record.Tags[0].ID)
	})
}

// プリセットは群(preset_category)で絞って取得できる。記録の付与UIに ACE SPEC を
// 出さず、大会順位だけを出すための絞り込み。
func TestIntegrationTagPresetCategory(t *testing.T) {
	db := setupIntegrationDB(t, "tags")
	ctx := context.Background()
	r := NewTag(db)

	now := time.Now().Local().Truncate(time.Microsecond)

	require.NoError(t, r.Save(ctx, entity.NewTag("pc-ace", now, now, "", "マスターボール", "#FF007F", true, entity.TagPresetCategoryAceSpec, "")))
	require.NoError(t, r.Save(ctx, entity.NewTag("pc-place", now, now, "", "🥇 優勝", "#FFB900", true, entity.TagPresetCategoryPlacement, "#461901")))

	aceSpecs, err := r.FindPresets(ctx, entity.TagPresetCategoryAceSpec)
	require.NoError(t, err)
	require.Len(t, aceSpecs, 1)
	require.Equal(t, "pc-ace", aceSpecs[0].ID)

	placements, err := r.FindPresets(ctx, entity.TagPresetCategoryPlacement)
	require.NoError(t, err)
	require.Len(t, placements, 1)
	require.Equal(t, "pc-place", placements[0].ID)

	// 群を指定しなければ全プリセットが返る(既存クライアント互換)
	all, err := r.FindPresets(ctx, "")
	require.NoError(t, err)
	require.Len(t, all, 2)
}

// 対戦結果(match)へのタグ付与。match_tags の生SQL(replaceTags)・JOIN読み出し
// (findTagsByMatchIds)・タグ削除時の連鎖を実DBで確認する。
func TestIntegrationMatchTagRepository(t *testing.T) {
	db := setupIntegrationDB(t, "match_tags", "matches", "records", "tags")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	now := time.Now().Local().Truncate(time.Microsecond)

	// 付与先(FK制約: match_tags.match_id -> matches.id -> records.id)
	require.NoError(t, db.Create(&model.Record{ID: "rec-m1", CreatedAt: now, UpdatedAt: now, UserId: uid, EventDate: now}).Error)
	require.NoError(t, db.Create(&model.Match{ID: "mat-m1", CreatedAt: now, UpdatedAt: now, RecordId: "rec-m1", UserId: uid}).Error)

	ctx := context.Background()
	r := NewTag(db)
	matchRepository := NewMatch(db)

	require.NoError(t, r.Save(ctx, entity.NewTag("mtag-1", now, now, uid, "接戦", "", false, "", "")))
	require.NoError(t, r.Save(ctx, entity.NewTag("mtag-2", now.Add(time.Second), now, uid, "反省", "", false, "", "")))

	t.Run("正常系_ReplaceMatchTagsで付与を差分更新し対戦結果の読み出しに載る", func(t *testing.T) {
		require.NoError(t, r.ReplaceMatchTags(ctx, "mat-m1", []string{"mtag-1", "mtag-2"}))

		match, err := matchRepository.FindById(ctx, "mat-m1")
		require.NoError(t, err)
		require.Len(t, match.Tags, 2)
		// 付与した順(mtag-1, mtag-2)で並ぶ
		require.Equal(t, "mtag-1", match.Tags[0].ID)
		require.Equal(t, "mtag-2", match.Tags[1].ID)

		// 集合を mtag-2 だけに絞る
		require.NoError(t, r.ReplaceMatchTags(ctx, "mat-m1", []string{"mtag-2"}))
		match, err = matchRepository.FindById(ctx, "mat-m1")
		require.NoError(t, err)
		require.Len(t, match.Tags, 1)
		require.Equal(t, "mtag-2", match.Tags[0].ID)
	})

	t.Run("正常系_タグ削除で対戦結果への付与も外れる", func(t *testing.T) {
		require.NoError(t, r.ReplaceMatchTags(ctx, "mat-m1", []string{"mtag-1", "mtag-2"}))

		require.NoError(t, r.Delete(ctx, "mtag-1"))

		match, err := matchRepository.FindById(ctx, "mat-m1")
		require.NoError(t, err)
		require.Len(t, match.Tags, 1)
		require.Equal(t, "mtag-2", match.Tags[0].ID)
	})
}

// 連携済みプレイヤーIDの入賞取得。official_events・shops・prefectures を結合する生SQLと
// db/schema.sql の整合(カラム名・予約語 rank のエスケープ有無)を実DBで確認する。
func TestIntegrationCityleagueResultFindByPlayerId(t *testing.T) {
	db := setupIntegrationDB(t, "cityleague_results", "official_events")

	const playerId = "1234567890"

	// FK制約: cityleague_results -> cityleague_schedules / official_events -> shops -> prefectures。
	// prefectures と cityleague_schedules は db/schema.sql が初期データを持つのでそのまま使う。
	require.NoError(t, db.Exec(
		`INSERT INTO shops (id, name, term, prefecture_id) VALUES (?, ?, ?, ?) ON CONFLICT (id) DO NOTHING`,
		9001, "ポケモンカードステーション・テスト", 1, 13,
	).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO official_events (id, title, address, date, shop_id, shop_name) VALUES (?, ?, ?, ?, ?, ?)`,
		952749, "シティリーグ2026 シーズン4", "東京都", time.Date(2026, 4, 5, 0, 0, 0, 0, time.Local), 9001, "ポケモンカードステーション・テスト",
	).Error)
	// official_events に対応する行が無い入賞も落とさない(LEFT JOIN)ことを確認するための1件
	require.NoError(t, db.Exec(
		`INSERT INTO official_events (id, title, address, date) VALUES (?, ?, ?, ?)`,
		952750, "シティリーグ2026 シーズン4", "北海道", time.Date(2026, 4, 12, 0, 0, 0, 0, time.Local),
	).Error)

	insertResult := func(officialEventId uint, eventDate time.Time, rank uint, point uint, deckCode string, targetPlayerId string) {
		t.Helper()
		require.NoError(t, db.Create(&model.CityleagueResult{
			CityleagueScheduleId: "2026s4",
			OfficialEventId:      officialEventId,
			LeagueType:           1,
			EventDate:            eventDate,
			PlayerId:             targetPlayerId,
			Rank:                 rank,
			Point:                point,
			DeckCode:             deckCode,
		}).Error)
	}

	insertResult(952749, time.Date(2026, 4, 5, 0, 0, 0, 0, time.Local), 1, 15, "gnnHHn-Vg3aWc-LHNnHH", playerId)
	insertResult(952750, time.Date(2026, 4, 12, 0, 0, 0, 0, time.Local), 3, 12, "xxxYYY-ZZZzzz-AAAbbb", playerId)
	// 他人の入賞(返してはならない)
	insertResult(952749, time.Date(2026, 4, 5, 0, 0, 0, 0, time.Local), 2, 13, "other-deck-code-0000", "9999999999")

	ctx := context.Background()
	r := NewCityleagueResult(db)

	t.Run("正常系_自分の入賞だけを開催イベント情報込みで新しい順に返す", func(t *testing.T) {
		ret, err := r.FindByPlayerId(ctx, playerId, time.Time{}, time.Time{})

		require.NoError(t, err)
		require.Len(t, ret, 2)

		// event_date の降順
		require.Equal(t, uint(952750), ret[0].OfficialEventId)
		require.Equal(t, uint(3), ret[0].Rank)

		require.Equal(t, uint(952749), ret[1].OfficialEventId)
		require.Equal(t, uint(1), ret[1].Rank)
		require.Equal(t, uint(15), ret[1].Point)
		require.Equal(t, "gnnHHn-Vg3aWc-LHNnHH", ret[1].DeckCode)
		require.Equal(t, "シティリーグ2026 シーズン4", ret[1].EventTitle)
		require.Equal(t, "ポケモンカードステーション・テスト", ret[1].ShopName)
		require.Equal(t, "東京都", ret[1].PrefectureName)
		// 開催日(2026-04-05)が属する対戦環境が db/schema.sql の初期データから引けること
		require.NotEmpty(t, ret[1].EnvironmentTitle)
	})

	t.Run("正常系_店舗が紐付かない入賞も落とさない", func(t *testing.T) {
		ret, err := r.FindByPlayerId(ctx, playerId, time.Time{}, time.Time{})

		require.NoError(t, err)
		require.Equal(t, uint(952750), ret[0].OfficialEventId)
		require.Empty(t, ret[0].ShopName)
		require.Empty(t, ret[0].PrefectureName)
	})

	t.Run("正常系_シーズン期間の半開区間で絞り込む", func(t *testing.T) {
		// toDate は exclusive のため、4/12 の入賞は範囲外になる
		ret, err := r.FindByPlayerId(ctx, playerId,
			time.Date(2026, 4, 1, 0, 0, 0, 0, time.Local),
			time.Date(2026, 4, 12, 0, 0, 0, 0, time.Local),
		)

		require.NoError(t, err)
		require.Len(t, ret, 1)
		require.Equal(t, uint(952749), ret[0].OfficialEventId)
	})

	t.Run("正常系_該当が無ければ空のスライスを返す", func(t *testing.T) {
		ret, err := r.FindByPlayerId(ctx, "0000000000", time.Time{}, time.Time{})

		require.NoError(t, err)
		require.NotNil(t, ret)
		require.Empty(t, ret)
	})
}

// 結果のあるイベントの一覧は、同じ日・同じリーグの中を結果の一覧(FindByTerm)と同じ並びで返す。
func TestIntegrationCityleagueResultFindEvents(t *testing.T) {
	db := setupIntegrationDB(t, "cityleague_results", "official_events", "players")

	date := time.Date(2026, 4, 12, 0, 0, 0, 0, time.Local)
	base := time.Date(2026, 4, 13, 3, 0, 0, 0, time.Local)

	require.NoError(t, db.Exec(
		`INSERT INTO shops (id, name, term, prefecture_id) VALUES (?, ?, ?, ?) ON CONFLICT (id) DO NOTHING`,
		9001, "ポケモンカードステーション・テスト", 1, 13,
	).Error)

	for _, e := range []struct {
		id         uint
		leagueType uint
		shopId     any
		shopName   any
		addedAt    time.Time
	}{
		{952749, 1, nil, "先に追加", base},
		{952750, 1, 9001, "後から追加", base.Add(time.Hour)},
		{952751, 1, 9001, "同時に追加", base},
		{952752, 3, nil, nil, base.Add(2 * time.Hour)},
	} {
		require.NoError(t, db.Exec(
			`INSERT INTO official_events (id, title, address, date, shop_id, shop_name) VALUES (?, ?, ?, ?, ?, ?)`,
			e.id, "シティリーグ2026", "東京都", date, e.shopId, e.shopName,
		).Error)
		// 同じイベントの入賞者は、取り込みの間隔ぶん少しずつ遅れて入る
		for n, playerId := range []string{"1000000001", "1000000002"} {
			require.NoError(t, db.Create(&model.CityleagueResult{
				CityleagueScheduleId: "2026s4",
				OfficialEventId:      e.id,
				LeagueType:           e.leagueType,
				EventDate:            date,
				PlayerId:             playerId,
				Rank:                 uint(n + 1),
			}).Error)
			require.NoError(t, db.Exec(
				`UPDATE cityleague_results SET created_at = ? WHERE official_event_id = ? AND player_id = ?`,
				e.addedAt.Add(time.Duration(n)*time.Second), e.id, playerId,
			).Error)
		}
	}

	r := NewCityleagueResult(db)

	events, err := r.FindEvents(context.Background(), 0, time.Time{}, time.Time{})
	require.NoError(t, err)

	ids := []uint{}
	shopNames := []string{}
	prefectureNames := []string{}
	for _, event := range events {
		ids = append(ids, event.OfficialEventId)
		shopNames = append(shopNames, event.ShopName)
		prefectureNames = append(prefectureNames, event.PrefectureName)
	}
	require.Equal(t, []uint{952750, 952749, 952751, 952752}, ids)
	// 会場は、同じ日・同じリーグの先頭2件にだけ付く
	require.Equal(t, []string{"後から追加", "先に追加", "", ""}, shopNames)
	require.Equal(t, []string{"東京都", "", "", ""}, prefectureNames)

	// リーグで絞った結果の一覧と、イベントの並びが同じ
	results, err := r.FindByTerm(context.Background(), 1, date, date)
	require.NoError(t, err)

	resultIds := []uint{}
	for _, result := range results {
		resultIds = append(resultIds, result.OfficialEventId)
	}
	require.Equal(t, ids[:3], resultIds)
}

// シティリーグのシーズン(cityleague_schedule_id)で絞り込む FindByCityleagueScheduleId。
// 以前は存在しない列(cityleague_id)を条件にしていて必ず SQL エラーになっていた。
// sqlmock は生成された SQL の文字列しか見ないため、列の有無は実DBで確かめる。
func TestIntegrationCityleagueResultFindByCityleagueScheduleId(t *testing.T) {
	db := setupIntegrationDB(t, "cityleague_results", "official_events", "players")

	// cityleague_schedules は db/schema.sql が初期データを持つ(2026s3・2026s4)のでそのまま使う
	s3Date := time.Date(2026, 2, 1, 0, 0, 0, 0, time.Local)
	s4Day1 := time.Date(2026, 4, 5, 0, 0, 0, 0, time.Local)
	s4Day2 := time.Date(2026, 4, 12, 0, 0, 0, 0, time.Local)

	for _, e := range []struct {
		id   uint
		date time.Time
	}{{952740, s3Date}, {952749, s4Day1}, {952750, s4Day2}, {952751, s4Day2}} {
		require.NoError(t, db.Exec(
			`INSERT INTO official_events (id, title, address, date) VALUES (?, ?, ?, ?)`,
			e.id, "シティリーグ2026", "東京都", e.date,
		).Error)
	}

	insertResult := func(scheduleId string, officialEventId uint, leagueType uint, eventDate time.Time, playerId string, point uint) {
		t.Helper()
		require.NoError(t, db.Create(&model.CityleagueResult{
			CityleagueScheduleId: scheduleId,
			OfficialEventId:      officialEventId,
			LeagueType:           leagueType,
			EventDate:            eventDate,
			PlayerId:             playerId,
			Rank:                 1,
			Point:                point,
			DeckCode:             "gnnHHn-Vg3aWc-LHNnHH",
		}).Error)
	}

	// 別シーズン(返してはならない)
	insertResult("2026s3", 952740, 1, s3Date, "0000000001", 15)
	// 対象シーズン
	insertResult("2026s4", 952749, 1, s4Day1, "0000000002", 15)
	insertResult("2026s4", 952750, 1, s4Day2, "0000000003", 12)
	insertResult("2026s4", 952750, 1, s4Day2, "0000000004", 15)
	// 対象シーズンの別リーグ(返してはならない)
	insertResult("2026s4", 952751, 2, s4Day2, "0000000005", 15)

	// プレイヤー名は players から引く
	require.NoError(t, db.Create(&model.Player{Id: "0000000004", Name: "テスト四郎", LatestEventDate: s4Day2}).Error)

	ctx := context.Background()
	r := NewCityleagueResult(db)

	t.Run("正常系_シーズンとリーグで絞り込み_イベント単位にまとめて開催日の新しい順に返す", func(t *testing.T) {
		ret, err := r.FindByCityleagueScheduleId(ctx, 1, "2026s4")

		require.NoError(t, err)
		require.Len(t, ret, 2)

		require.Equal(t, uint(952750), ret[0].OfficialEventId)
		require.Equal(t, "2026s4", ret[0].CityleagueScheduleId)
		require.Len(t, ret[0].EventResults, 2)
		// 大会の中は point の高い順
		require.Equal(t, "0000000004", ret[0].EventResults[0].PlayerId)
		require.Equal(t, "テスト四郎", ret[0].EventResults[0].PlayerName)
		require.Equal(t, "0000000003", ret[0].EventResults[1].PlayerId)

		require.Equal(t, uint(952749), ret[1].OfficialEventId)
		require.Len(t, ret[1].EventResults, 1)
	})

	t.Run("正常系_該当が無ければ空を返す", func(t *testing.T) {
		ret, err := r.FindByCityleagueScheduleId(ctx, 1, "2025s1")

		require.NoError(t, err)
		require.Empty(t, ret)
	})
}

// 大会結果一覧(FindByTerm / FindByDate)の並び。同じ開催日の中は結果が追加された新しい順で、
// 窓関数(MIN(created_at) OVER ...)の効き方は sqlmock では確認できないため実DBで確かめる。
func TestIntegrationCityleagueResultOrderByAdded(t *testing.T) {
	db := setupIntegrationDB(t, "cityleague_results", "official_events", "players")

	day1 := time.Date(2026, 4, 5, 0, 0, 0, 0, time.Local)
	day2 := time.Date(2026, 4, 12, 0, 0, 0, 0, time.Local)

	for _, e := range []struct {
		id   uint
		date time.Time
	}{{952749, day1}, {952750, day1}, {952751, day1}, {952752, day2}} {
		require.NoError(t, db.Exec(
			`INSERT INTO official_events (id, title, address, date) VALUES (?, ?, ?, ?)`,
			e.id, "シティリーグ2026 シーズン4", "東京都", e.date,
		).Error)
	}

	base := time.Date(2026, 4, 13, 10, 0, 0, 0, time.Local)
	insertResult := func(officialEventId uint, eventDate time.Time, playerId string, point uint, addedAt time.Time) {
		t.Helper()
		require.NoError(t, db.Create(&model.CityleagueResult{
			CityleagueScheduleId: "2026s4",
			OfficialEventId:      officialEventId,
			LeagueType:           1,
			EventDate:            eventDate,
			PlayerId:             playerId,
			Rank:                 1,
			Point:                point,
			DeckCode:             "gnnHHn-Vg3aWc-LHNnHH",
		}).Error)
		// モデルは created_at を持たないので、取り込み時刻は後から書き換えて作る
		require.NoError(t, db.Exec(
			`UPDATE cityleague_results SET created_at = ? WHERE official_event_id = ? AND player_id = ?`,
			addedAt, officialEventId, playerId,
		).Error)
	}

	// 4/5 開催: 952749 → 952750 → 952751 の順に取り込まれた(official_event_id の順とは逆に並ぶべき)。
	// 952751 は入賞者ごとに取り込み時刻がずれ、point の低い方が先に入っている
	insertResult(952749, day1, "0000000001", 15, base)
	insertResult(952750, day1, "0000000002", 15, base.Add(1*time.Minute))
	insertResult(952751, day1, "0000000003", 12, base.Add(2*time.Minute))
	insertResult(952751, day1, "0000000004", 15, base.Add(5*time.Minute))
	// 4/12 開催: 取り込みは最も古いが、開催日が新しいので先頭に来る
	insertResult(952752, day2, "0000000005", 15, base.Add(-1*time.Hour))

	// プレイヤー名は players から引く。players にも created_at があるので、並びに使う
	// created_at が曖昧(ambiguous)にならないことも合わせて確かめる。
	// 0000000004 は名前が未取り込み(players に行が無い)
	for _, p := range []*model.Player{
		{Id: "0000000001", Name: "テスト一郎", LatestEventDate: day1},
		{Id: "0000000002", Name: "テスト二郎", LatestEventDate: day1},
		{Id: "0000000003", Name: "テスト三郎", LatestEventDate: day1},
		{Id: "0000000005", Name: "テスト五郎", LatestEventDate: day2},
	} {
		require.NoError(t, db.Create(p).Error)
	}
	// players の作成時刻を大会の取り込み時刻と逆順にしておき、並びが players 側の created_at に
	// 引きずられていないことを確かめられるようにする
	require.NoError(t, db.Exec(
		`UPDATE players SET created_at = ? WHERE id = ?`, base.Add(10*time.Hour), "0000000001",
	).Error)

	ctx := context.Background()
	r := NewCityleagueResult(db)

	eventIds := func(results []*entity.CityleagueResult) []uint {
		ids := []uint{}
		for _, result := range results {
			ids = append(ids, result.OfficialEventId)
		}
		return ids
	}

	t.Run("正常系_FindByTermは開催日の新しい順_同じ日の中は追加の新しい順", func(t *testing.T) {
		ret, err := r.FindByTerm(ctx, 1, day1, day2)

		require.NoError(t, err)
		require.Equal(t, []uint{952752, 952751, 952750, 952749}, eventIds(ret))

		// 取り込み時刻が入賞者ごとにずれても、大会の中は point の高い順のまま
		require.Len(t, ret[1].EventResults, 2)
		require.Equal(t, uint(15), ret[1].EventResults[0].Point)
		require.Equal(t, uint(12), ret[1].EventResults[1].Point)
	})

	t.Run("正常系_FindByDateは追加の新しい順", func(t *testing.T) {
		ret, err := r.FindByDate(ctx, 1, day1)

		require.NoError(t, err)
		require.Equal(t, []uint{952751, 952750, 952749}, eventIds(ret))
	})

	t.Run("正常系_プレイヤー名をplayersから引き_無ければ空文字で入賞は落とさない", func(t *testing.T) {
		ret, err := r.FindByDate(ctx, 1, day1)

		require.NoError(t, err)
		require.Equal(t, uint(952751), ret[0].OfficialEventId)
		require.Len(t, ret[0].EventResults, 2)
		// point の高い順: 0000000004(15点・名前未取り込み) → 0000000003(12点)
		require.Equal(t, "0000000004", ret[0].EventResults[0].PlayerId)
		require.Empty(t, ret[0].EventResults[0].PlayerName)
		require.Equal(t, "0000000003", ret[0].EventResults[1].PlayerId)
		require.Equal(t, "テスト三郎", ret[0].EventResults[1].PlayerName)

		byId, err := r.FindByOfficialEventId(ctx, 952749)
		require.NoError(t, err)
		require.Len(t, byId.EventResults, 1)
		require.Equal(t, "テスト一郎", byId.EventResults[0].PlayerName)
	})

	t.Run("正常系_取り込み時刻が同じならofficial_event_idの順", func(t *testing.T) {
		require.NoError(t, db.Exec(
			`UPDATE cityleague_results SET created_at = ? WHERE event_date = ?`, base, day1,
		).Error)

		ret, err := r.FindByDate(ctx, 1, day1)

		require.NoError(t, err)
		require.Equal(t, []uint{952749, 952750, 952751}, eventIds(ret))
	})
}

// 記録のレギュレーション(records.regulation_id)。FK制約とDEFAULTの効き方は
// sqlmockでは確認できないため、実DBで往復させる。
func TestIntegrationRecordRegulation(t *testing.T) {
	db := setupIntegrationDB(t, "matches", "records")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	ctx := context.Background()
	r := NewRecord(db, slog.Default())
	now := time.Now().Local().Truncate(time.Microsecond)

	t.Run("正常系_指定したレギュレーションを保存して読み戻せる", func(t *testing.T) {
		record := entity.NewRecord(
			"rec-reg-1", now, 0, "", "", "", uid, "", "", now, false, false,
			entity.RegulationIdHallOfFame, "", "",
		)

		require.NoError(t, r.Save(ctx, record))

		ret, err := r.FindById(ctx, "rec-reg-1")
		require.NoError(t, err)
		require.Equal(t, entity.RegulationIdHallOfFame, ret.RegulationId)
	})

	// 旧クライアントからの記録や、レギュレーションを埋めない書き込み経路が
	// FK違反にならず、DB側のDEFAULTと同じスタンダードで保存されること。
	t.Run("正常系_レギュレーション未設定はスタンダードとして保存される", func(t *testing.T) {
		record := entity.NewRecord(
			"rec-reg-2", now, 0, "", "", "", uid, "", "", now, false, false,
			0, "", "",
		)

		require.NoError(t, r.Save(ctx, record))

		ret, err := r.FindById(ctx, "rec-reg-2")
		require.NoError(t, err)
		require.Equal(t, entity.RegulationIdStandard, ret.RegulationId)
	})

	t.Run("異常系_存在しないレギュレーションはFK制約で弾かれる", func(t *testing.T) {
		record := entity.NewRecord(
			"rec-reg-3", now, 0, "", "", "", uid, "", "", now, false, false,
			999, "", "",
		)

		require.Error(t, r.Save(ctx, record))
	})
}

// 対戦環境分析(週次デッキ使用率)がスタンダードの記録だけを集計すること。
// レギュレーションでの絞り込みはSQLの条件のため、実DBで効いていることを確認する。
func TestIntegrationWeeklyDeckUsageStatRegulation(t *testing.T) {
	db := setupIntegrationDB(t, "match_pokemon_sprites", "matches", "records", "pokemon_sprites")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	// 週の半開区間 [月, 翌月) に収まる開催日で記録を作る
	fromDate := time.Date(2026, 7, 13, 0, 0, 0, 0, time.Local)
	toDate := fromDate.AddDate(0, 0, 7)
	eventDate := fromDate.AddDate(0, 0, 1)
	now := time.Now().Local().Truncate(time.Microsecond)

	require.NoError(t, db.Create(&model.PokemonSprite{ID: "0025", Name: "ピカチュウ"}).Error)

	// 相手デッキのスプライトから票が立つよう、記録・対戦・スプライトを組で作る
	createMatchWithSprite := func(recordId string, matchId string, regulationId uint) {
		t.Helper()

		require.NoError(t, db.Create(&model.Record{
			ID: recordId, CreatedAt: now, UpdatedAt: now, UserId: uid,
			EventDate: eventDate, RegulationId: regulationId,
		}).Error)
		require.NoError(t, db.Create(&model.Match{
			ID: matchId, CreatedAt: now, UpdatedAt: now, RecordId: recordId, UserId: uid,
		}).Error)
		require.NoError(t, db.Create(&model.MatchPokemonSprite{
			MatchId: matchId, Position: 1, PokemonSpriteId: "0025",
		}).Error)
	}

	createMatchWithSprite("rec-wk-std", "mat-wk-std", entity.RegulationIdStandard)
	createMatchWithSprite("rec-wk-ext", "mat-wk-ext", entity.RegulationIdExtra)
	createMatchWithSprite("rec-wk-hof", "mat-wk-hof", entity.RegulationIdHallOfFame)

	r := NewWeeklyDeckUsageStat(db)

	stat, err := r.FindWeeklyDeckUsageStat(context.Background(), fromDate, toDate, entity.DeckUsageGroupingExact)
	require.NoError(t, err)

	// スタンダードの1マッチぶん(相手側の1票)だけが集計される。
	// エクストラ・殿堂も混ざるなら3票になる。
	require.Equal(t, 1, stat.TotalVotes)
	require.Equal(t, 1, stat.ContributorCount)
}

// 個人の戦績分析(勝率・月次推移・デッキ使用率・相手デッキ分布)を
// レギュレーションで絞り込めること。5つの集計すべてで同じ条件が効くかを実DBで確認する。
func TestIntegrationStatsRegulationFilter(t *testing.T) {
	db := setupIntegrationDB(t, "games", "matches", "records", "decks")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	const deckId = "deck-reg-filter"

	now := time.Now().Local().Truncate(time.Microsecond)
	eventDate := time.Date(2026, 7, 15, 0, 0, 0, 0, time.Local)
	fromDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)
	toDate := fromDate.AddDate(0, 1, 0)

	require.NoError(t, db.Create(&model.Deck{
		ID: deckId, CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "テストデッキ",
	}).Error)

	createRecord := func(recordId string, regulationId uint) {
		t.Helper()

		require.NoError(t, db.Create(&model.Record{
			ID: recordId, CreatedAt: now, UpdatedAt: now, UserId: uid, DeckId: deckId,
			EventDate: eventDate, RegulationId: regulationId,
		}).Error)
	}
	createMatch := func(matchId string, recordId string, victory bool, opponentsDeckInfo string) {
		t.Helper()

		require.NoError(t, db.Create(&model.Match{
			ID: matchId, CreatedAt: now, UpdatedAt: now, RecordId: recordId, UserId: uid,
			DeckId: deckId, VictoryFlg: victory, OpponentsDeckInfo: opponentsDeckInfo,
		}).Error)
	}

	// スタンダード: 1勝1敗。エクストラ: 1勝(絞り込みで落ちるべき分)。
	createRecord("rec-std", entity.RegulationIdStandard)
	createMatch("mat-std-1", "rec-std", true, "リザードンex")
	createMatch("mat-std-2", "rec-std", false, "リザードンex")

	createRecord("rec-ext", entity.RegulationIdExtra)
	createMatch("mat-ext-1", "rec-ext", true, "ミュウツーGX")

	ctx := context.Background()
	standard := entity.RegulationIdStandard

	t.Run("正常系_戦績はスタンダードの対戦だけを数える", func(t *testing.T) {
		stat, err := NewUserStat(db).FindUserStat(ctx, uid, repository.StatPeriod{From: fromDate, To: toDate, BaseFrom: fromDate, BaseTo: toDate}, standard, false)

		require.NoError(t, err)
		require.Equal(t, 1, stat.TotalRecords)
		require.Equal(t, 2, stat.TotalMatches)
		require.Equal(t, 1, stat.Wins)
		require.Equal(t, 1, stat.Losses)
	})

	t.Run("正常系_月毎の勝率推移はスタンダードの対戦だけを数える", func(t *testing.T) {
		history, err := NewUserStatHistory(db).FindUserStatHistory(ctx, uid, fromDate, toDate, "", standard, false)

		require.NoError(t, err)
		require.Len(t, history, 1)
		require.Equal(t, 2, history[0].TotalMatches)
		require.Equal(t, 1, history[0].Wins)
	})

	t.Run("正常系_デッキ使用率はスタンダードの対戦だけを数える", func(t *testing.T) {
		stat, err := NewDeckUsageStat(db).FindDeckUsageStat(ctx, uid, repository.StatPeriod{From: fromDate, To: toDate, BaseFrom: fromDate, BaseTo: toDate}, standard, false)

		require.NoError(t, err)
		require.Len(t, stat.Decks, 1)
		require.Equal(t, deckId, stat.Decks[0].DeckId)
		require.Equal(t, 2, stat.Decks[0].Count)
	})

	t.Run("正常系_相手デッキ分布はスタンダードの対戦だけを数える", func(t *testing.T) {
		stat, err := NewOpponentDeckUsageStat(db).FindOpponentDeckUsageStat(ctx, uid, repository.StatPeriod{From: fromDate, To: toDate, BaseFrom: fromDate, BaseTo: toDate}, "", standard, false)

		require.NoError(t, err)
		require.Equal(t, 2, stat.TotalMatches)
		// エクストラの対戦相手(ミュウツーGX)は含まれない
		for _, deck := range stat.Decks {
			require.NotEqual(t, "ミュウツーGX", deck.DeckInfo)
		}
	})

	t.Run("正常系_未指定なら全レギュレーションを数える", func(t *testing.T) {
		stat, err := NewUserStat(db).FindUserStat(ctx, uid, repository.StatPeriod{From: fromDate, To: toDate, BaseFrom: fromDate, BaseTo: toDate}, 0, false)

		require.NoError(t, err)
		require.Equal(t, 2, stat.TotalRecords)
		require.Equal(t, 3, stat.TotalMatches)
	})
}

// 公式イベントの種類別の内訳が、実DBのスキーマ(official_events.type_id は NULL 可)と噛み合い、
// 戦績の official_event_count と同じ数え方(同じイベントの記録は1回・期間外と集計除外は数えない)
// になっていることを確かめる。
func TestIntegrationOfficialEventTypeCounts(t *testing.T) {
	db := setupIntegrationDB(t, "games", "matches", "records", "decks", "official_events")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	const deckId = "deck-event-types"

	now := time.Now().Local().Truncate(time.Microsecond)
	inPeriod := time.Date(2026, 7, 15, 0, 0, 0, 0, time.Local)
	outOfPeriod := time.Date(2026, 8, 15, 0, 0, 0, 0, time.Local)
	fromDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)
	toDate := fromDate.AddDate(0, 1, 0)

	createEvent := func(id uint, title string, typeId any, date time.Time) {
		t.Helper()

		require.NoError(t, db.Exec(
			`INSERT INTO official_events (id, title, address, date, type_id) VALUES (?, ?, ?, ?, ?)`,
			id, title, "東京都", date, typeId,
		).Error)
	}
	createEvent(101, "ジムバトル", 4, inPeriod)
	createEvent(102, "ジムバトル", 4, inPeriod)
	createEvent(103, "シティリーグ シーズン1", 2, inPeriod)
	createEvent(104, "種別の無いイベント", nil, inPeriod)
	createEvent(105, "ジムバトル", 4, outOfPeriod)
	createEvent(106, "トレーナーズリーグ", 3, inPeriod)

	require.NoError(t, db.Create(&model.Deck{
		ID: deckId, CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "テストデッキ",
	}).Error)

	createRecord := func(recordId string, officialEventId uint, eventDate time.Time, ignoreStats bool) {
		t.Helper()

		require.NoError(t, db.Create(&model.Record{
			ID: recordId, CreatedAt: now, UpdatedAt: now, UserId: uid, DeckId: deckId,
			OfficialEventId: model.NullableOfficialEventId(officialEventId), EventDate: eventDate, IgnoreStatsFlg: ignoreStats,
			RegulationId: entity.RegulationIdStandard,
		}).Error)
	}
	// 101 は同じイベントに2件記録している(1回と数える)
	createRecord("rec-gym-1a", 101, inPeriod, false)
	createRecord("rec-gym-1b", 101, inPeriod, false)
	createRecord("rec-gym-2", 102, inPeriod, false)
	createRecord("rec-city", 103, inPeriod, false)
	createRecord("rec-no-type", 104, inPeriod, false)
	// 期間外・集計除外・公式イベントなしは数えない
	createRecord("rec-gym-out", 105, outOfPeriod, false)
	createRecord("rec-trainers-ignored", 106, inPeriod, true)
	createRecord("rec-no-event", 0, inPeriod, false)

	ctx := context.Background()
	period := repository.StatPeriod{From: fromDate, To: toDate, BaseFrom: fromDate, BaseTo: toDate}

	counts, err := NewUserStat(db).FindOfficialEventTypeCounts(ctx, uid, period, 0)
	require.NoError(t, err)

	got := make([]entity.OfficialEventTypeCount, 0, len(counts))
	for _, c := range counts {
		got = append(got, *c)
	}
	// 件数の多い順、同数なら種別の順(NULL は 0 に寄せる)
	require.Equal(t, []entity.OfficialEventTypeCount{
		{TypeId: 4, Title: "ジムバトル", Count: 2},
		{TypeId: 0, Title: "種別の無いイベント", Count: 1},
		{TypeId: 2, Title: "シティリーグ シーズン1", Count: 1},
	}, got)

	// 合計は戦績の official_event_count と一致する
	stat, err := NewUserStat(db).FindUserStat(ctx, uid, period, 0, false)
	require.NoError(t, err)
	require.Equal(t, 4, stat.OfficialEventCount)
}

// 流入元は登録の瞬間に1度だけ書かれ、以後は上書きされない(初回タッチ)。
// ON CONFLICT DO NOTHING が実スキーマの主キーに対して意図どおり効くかは
// sqlmock では確かめられないため、実DBで見る。
// 不戦勝/不戦敗(default_victory_flg / default_defeat_flg)の除外が、実DBのスキーマと
// 噛み合っていることを確かめる。sqlmock は SQL 文字列しか見ないため、列名の取り違えや
// 条件の掛かる先(matches か records か)の誤りはここでしか捕まらない。
func TestIntegrationExcludeDefaultMatches(t *testing.T) {
	db := setupIntegrationDB(t, "games", "matches", "records", "decks")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	const deckId = "deck-default-match"

	now := time.Now().Local().Truncate(time.Microsecond)
	eventDate := time.Date(2026, 7, 15, 0, 0, 0, 0, time.Local)
	fromDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)
	toDate := fromDate.AddDate(0, 1, 0)

	require.NoError(t, db.Create(&model.Deck{
		ID: deckId, CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "テストデッキ",
	}).Error)
	require.NoError(t, db.Create(&model.Record{
		ID: "rec-default-match", CreatedAt: now, UpdatedAt: now, UserId: uid, DeckId: deckId,
		EventDate: eventDate, RegulationId: entity.RegulationIdStandard,
	}).Error)

	createMatch := func(matchId string, victory bool, defaultVictory bool, defaultDefeat bool) {
		t.Helper()

		require.NoError(t, db.Create(&model.Match{
			ID: matchId, CreatedAt: now, UpdatedAt: now, RecordId: "rec-default-match", UserId: uid,
			DeckId: deckId, VictoryFlg: victory,
			DefaultVictoryFlg: defaultVictory, DefaultDefeatFlg: defaultDefeat,
		}).Error)
	}

	// 通常の対戦2勝1敗に、不戦勝1・不戦敗1を混ぜる。
	// 不戦勝は victory_flg も true、不戦敗は false になっている(実データと同じ形)。
	createMatch("mat-win-1", true, false, false)
	createMatch("mat-win-2", true, false, false)
	createMatch("mat-loss-1", false, false, false)
	createMatch("mat-default-win", true, true, false)
	createMatch("mat-default-loss", false, false, true)

	ctx := context.Background()
	period := repository.StatPeriod{From: fromDate, To: toDate, BaseFrom: fromDate, BaseTo: toDate}

	t.Run("正常系_既定では不戦勝と不戦敗も数える", func(t *testing.T) {
		stat, err := NewUserStat(db).FindUserStat(ctx, uid, period, 0, false)

		require.NoError(t, err)
		require.Equal(t, 5, stat.TotalMatches)
		require.Equal(t, 3, stat.Wins)
		require.Equal(t, 2, stat.Losses)
		require.InDelta(t, 0.6, stat.WinRate, 1e-9)
	})

	t.Run("正常系_除外すると試合数も勝敗も不戦のぶんだけ減る", func(t *testing.T) {
		stat, err := NewUserStat(db).FindUserStat(ctx, uid, period, 0, true)

		require.NoError(t, err)
		require.Equal(t, 3, stat.TotalMatches)
		require.Equal(t, 2, stat.Wins)
		require.Equal(t, 1, stat.Losses)
		require.InDelta(t, 2.0/3.0, stat.WinRate, 1e-9)

		// 記録数は「記録した回数」なので、不戦を除外しても変わらない
		require.Equal(t, 1, stat.TotalRecords)
	})

	t.Run("正常系_月毎の勝率推移も既定では不戦勝と不戦敗を数える", func(t *testing.T) {
		history, err := NewUserStatHistory(db).FindUserStatHistory(ctx, uid, fromDate, toDate, "", 0, false)

		require.NoError(t, err)
		require.Len(t, history, 1)
		require.Equal(t, "2026-07", history[0].YearMonth)
		require.Equal(t, 5, history[0].TotalMatches)
		require.Equal(t, 3, history[0].Wins)
		require.Equal(t, 2, history[0].Losses)
		require.InDelta(t, 0.6, history[0].WinRate, 1e-9)
	})

	t.Run("正常系_月毎の勝率推移も除外すると不戦のぶんだけ減る", func(t *testing.T) {
		history, err := NewUserStatHistory(db).FindUserStatHistory(ctx, uid, fromDate, toDate, "", 0, true)

		require.NoError(t, err)
		require.Len(t, history, 1)
		require.Equal(t, "2026-07", history[0].YearMonth)
		require.Equal(t, 3, history[0].TotalMatches)
		require.Equal(t, 2, history[0].Wins)
		require.Equal(t, 1, history[0].Losses)
		require.InDelta(t, 2.0/3.0, history[0].WinRate, 1e-9)
	})

	t.Run("正常系_デッキの戦績も既定では不戦勝と不戦敗を数える", func(t *testing.T) {
		stat, err := NewDeckUsageStat(db).FindDeckUsageStat(ctx, uid, period, 0, false)

		require.NoError(t, err)
		require.Equal(t, 5, stat.TotalRecords)
		require.Len(t, stat.Decks, 1)
		require.Equal(t, 5, stat.Decks[0].Count)
		require.Equal(t, 3, stat.Decks[0].Wins)
		require.Equal(t, 2, stat.Decks[0].Losses)
		// 除外していないので、外した件数は数えない
		require.Equal(t, 0, stat.Decks[0].DefaultMatchCount)
	})

	t.Run("正常系_デッキの戦績を除外すると外した件数を返す", func(t *testing.T) {
		stat, err := NewDeckUsageStat(db).FindDeckUsageStat(ctx, uid, period, 0, true)

		require.NoError(t, err)
		require.Equal(t, 3, stat.TotalRecords)
		require.Len(t, stat.Decks, 1)

		deck := stat.Decks[0]
		require.Equal(t, 3, deck.Count)
		require.Equal(t, 2, deck.Wins)
		require.Equal(t, 1, deck.Losses)
		require.InDelta(t, 2.0/3.0, deck.WinRate, 1e-9)
		// 不戦勝1・不戦敗1を外したことが画面から分かるように件数を返す
		require.Equal(t, 2, deck.DefaultMatchCount)
	})

	t.Run("正常系_相手デッキの分析も除外すると不戦のぶんだけ減る", func(t *testing.T) {
		// 相手デッキ名は不戦にも入れられる(入力画面は消すが、APIの検証では禁じていない)。
		// 全ての対戦に同じ相手デッキ名を入れて、除外の有無で件数が変わることを見る。
		require.NoError(t, db.Model(&model.Match{}).
			Where("record_id = ?", "rec-default-match").
			Update("opponents_deck_info", "リザードンex").Error)

		included, err := NewOpponentDeckUsageStat(db).FindOpponentDeckUsageStat(ctx, uid, period, "", 0, false)
		require.NoError(t, err)
		require.Equal(t, 5, included.TotalMatches)

		excluded, err := NewOpponentDeckUsageStat(db).FindOpponentDeckUsageStat(ctx, uid, period, "", 0, true)
		require.NoError(t, err)
		require.Equal(t, 3, excluded.TotalMatches)
		require.Len(t, excluded.Decks, 1)
		require.Equal(t, 3, excluded.Decks[0].Count)
		require.Equal(t, 2, excluded.Decks[0].Wins)
	})
}

// 不戦勝・不戦敗しか記録が無いデッキが、除外しても一覧から消えないことを確かめる。
// 消えると画面に「まだ対戦記録がありません」と出て、記録した事実と食い違う。
func TestIntegrationDeckUsageStatDefaultOnlyDeck(t *testing.T) {
	db := setupIntegrationDB(t, "games", "matches", "records", "decks")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	const deckId = "deck-default-only"

	now := time.Now().Local().Truncate(time.Microsecond)
	eventDate := time.Date(2026, 7, 15, 0, 0, 0, 0, time.Local)

	require.NoError(t, db.Create(&model.Deck{
		ID: deckId, CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "不戦だけのデッキ",
	}).Error)
	require.NoError(t, db.Create(&model.Record{
		ID: "rec-default-only", CreatedAt: now, UpdatedAt: now, UserId: uid, DeckId: deckId,
		EventDate: eventDate, RegulationId: entity.RegulationIdStandard,
	}).Error)
	require.NoError(t, db.Create(&model.Match{
		ID: "mat-default-only", CreatedAt: now, UpdatedAt: now, RecordId: "rec-default-only",
		UserId: uid, DeckId: deckId, VictoryFlg: true, DefaultVictoryFlg: true,
	}).Error)

	ctx := context.Background()

	// 全期間集計(デッキ一覧カード・デッキ詳細が使う条件)
	stat, err := NewDeckUsageStat(db).FindDeckUsageStat(ctx, uid, repository.StatPeriod{}, 0, true)

	require.NoError(t, err)
	// 集計対象の対戦は0件なので、使用率の分母には数えない
	require.Equal(t, 0, stat.TotalRecords)
	require.Len(t, stat.Decks, 1)

	deck := stat.Decks[0]
	require.Equal(t, deckId, deck.DeckId)
	require.Equal(t, "不戦だけのデッキ", deck.Name)
	require.Equal(t, 0, deck.Count)
	require.Equal(t, 1, deck.DefaultMatchCount)
}

func TestIntegrationUserAcquisitionRepository(t *testing.T) {
	db := setupIntegrationDB(t, "user_acquisitions")
	r := NewUserAcquisition(db)

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	now := time.Now().Local().Truncate(time.Microsecond)
	ctx := context.Background()

	t.Run("正常系_保存した流入元を読み戻せる", func(t *testing.T) {
		a := entity.NewUserAcquisition(uid, now)
		a.Source = "x"
		a.Medium = "social"
		a.Campaign = entity.AcquisitionCampaignHowtoCta
		a.Content = "20260831a"
		a.Referrer = "t.co"
		a.LandingPath = "/records/quick"
		a.LandingAt = now.Add(-24 * time.Hour)

		require.NoError(t, r.Create(ctx, a))

		var m model.UserAcquisition
		require.NoError(t, db.First(&m, "user_id = ?", uid).Error)
		require.Equal(t, "x", *m.Source)
		require.Equal(t, "social", *m.Medium)
		require.Equal(t, entity.AcquisitionCampaignHowtoCta, *m.Campaign)
		require.Equal(t, "20260831a", *m.Content)
		require.Equal(t, "t.co", *m.Referrer)
		require.Equal(t, "/records/quick", *m.LandingPath)
		require.False(t, m.SourceInferredFlg)
		// アンケートの回答が届く前は NULL(流入元の保存では触らない)
		require.Nil(t, m.SurveyAnswer)
	})

	t.Run("正常系_二重に届いても初回の値が残る", func(t *testing.T) {
		second := entity.NewUserAcquisition(uid, now)
		second.Source = "note"
		second.Campaign = entity.AcquisitionCampaignMeta

		require.NoError(t, r.Create(ctx, second))

		var m model.UserAcquisition
		require.NoError(t, db.First(&m, "user_id = ?", uid).Error)
		require.Equal(t, "x", *m.Source)
		require.Equal(t, entity.AcquisitionCampaignHowtoCta, *m.Campaign)

		var n int64
		require.NoError(t, db.Model(&model.UserAcquisition{}).Where("user_id = ?", uid).Count(&n).Error)
		require.Equal(t, int64(1), n)
	})

	t.Run("正常系_判明しなかった項目はNULLで保存される", func(t *testing.T) {
		other := "CeQ0Oa9g9uRThL11lj4l45VAg8p1"
		a := entity.NewUserAcquisition(other, now)
		a.Referrer = "t.co"

		require.NoError(t, r.Create(ctx, a))

		var m model.UserAcquisition
		require.NoError(t, db.First(&m, "user_id = ?", other).Error)
		require.Nil(t, m.Source)
		require.Nil(t, m.Campaign)
		require.Nil(t, m.LandingAt)
	})

	t.Run("正常系_流入元のある行へアンケート回答を追記する", func(t *testing.T) {
		answeredAt := now.Add(time.Hour)

		require.NoError(t, r.SaveSurveyAnswer(ctx, uid, entity.AcquisitionSurveyAnswerFriend, answeredAt))

		var m model.UserAcquisition
		require.NoError(t, db.First(&m, "user_id = ?", uid).Error)
		// 流入元は消えず、回答だけが埋まる
		require.Equal(t, "x", *m.Source)
		require.Equal(t, entity.AcquisitionSurveyAnswerFriend, *m.SurveyAnswer)
		// 回答が入ったので updated_at は回答時刻へ進む
		require.True(t, m.UpdatedAt.Equal(answeredAt))
	})

	t.Run("正常系_二重に回答が届いても初回の回答が残る", func(t *testing.T) {
		firstAnsweredAt := now.Add(time.Hour)

		require.NoError(t, r.SaveSurveyAnswer(ctx, uid, entity.AcquisitionSurveyAnswerSearch, now.Add(2*time.Hour)))

		var m model.UserAcquisition
		require.NoError(t, db.First(&m, "user_id = ?", uid).Error)
		require.Equal(t, entity.AcquisitionSurveyAnswerFriend, *m.SurveyAnswer)
		// 値が変わっていないのに更新時刻だけ動くと「いつ回答されたか」が消える
		require.True(t, m.UpdatedAt.Equal(firstAnsweredAt))
	})

	t.Run("正常系_行が無ければ回答だけの行を作る", func(t *testing.T) {
		surveyOnly := "8OKlXBZv3ycLQdBmuTf1e9elXHy2"

		require.NoError(t, r.SaveSurveyAnswer(ctx, surveyOnly, entity.AcquisitionSurveyAnswerOther, now))

		var m model.UserAcquisition
		require.NoError(t, db.First(&m, "user_id = ?", surveyOnly).Error)
		require.Nil(t, m.Source)
		require.Equal(t, entity.AcquisitionSurveyAnswerOther, *m.SurveyAnswer)

		// 回答だけの行が先にあると、後から届いた流入元は DO NOTHING で捨てられる。
		// これは許容している挙動: 流入元は登録の瞬間に1回だけ送られるので、
		// この順序になるのは流入元の送信自体が失敗した場合に限られ、そのとき流入元は
		// もともと失われている(repository.SaveSurveyAnswer のコメント参照)。
		// この前提を変える(Create をマージにする)ときは意識的に判断すること。
		late := entity.NewUserAcquisition(surveyOnly, now)
		late.Source = "x"
		require.NoError(t, r.Create(ctx, late))
		require.NoError(t, db.First(&m, "user_id = ?", surveyOnly).Error)
		require.Nil(t, m.Source)
	})
}

// insertTestShop は shops へテスト用の店舗を1件入れる。
//
// model.Shop は prefectures を結合して受けるための読み出し専用の形(shops に無い
// prefecture_name を含む)なので、書き込みには使えず生SQLで入れる。
// shops は全テストで共有するマスタのため TRUNCATE しない。
// go test はパッケージを並列に走らせるので、ここで TRUNCATE すると
// 他パッケージが同じ行に触っているトランザクションとロックが交差し、
// デッドロック(SQLSTATE 40P01)になる。テスト用の行は固有IDで入れ、消さずに残す。
func insertTestShop(t *testing.T, db *gorm.DB, id uint, name string, prefectureId uint, address string) {
	t.Helper()

	require.NoError(t, db.Exec(
		`INSERT INTO shops (id, name, term, prefecture_id, address) VALUES (?, ?, 1, ?, ?)
		 ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, address = EXCLUDED.address`,
		id, name, prefectureId, address,
	).Error)
}

// Myジムは user_gyms と shops(+prefectures)の結合で組み立てる。JOINの当たり方・
// 並び順・店舗が消えたときの落ち方は sqlmock では確かめられないため、実DBで見る。
func TestIntegrationUserGymRepository(t *testing.T) {
	db := setupIntegrationDB(t, "user_gyms")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	// 東京(13)の2店舗と北海道(1)の1店舗。並び順の検証に使う。
	insertTestShop(t, db, 90001, "統合テスト用カードショップA", 13, "架空県テスト市1-1")
	insertTestShop(t, db, 90002, "統合テスト用カードショップB", 13, "架空県テスト市2-2")
	insertTestShop(t, db, 90003, "統合テスト用カードショップC", 1, "架空道テスト市3-3")

	ctx := context.Background()
	r := NewUserGym(db)
	shopRepository := NewShop(db)

	now := time.Now().Local().Truncate(time.Microsecond)

	t.Run("正常系_登録したMyジムを店舗情報つきで取得できる", func(t *testing.T) {
		require.NoError(t, r.Create(ctx, entity.NewUserGym(uid, 90001, now.Add(-time.Hour))))
		require.NoError(t, r.Create(ctx, entity.NewUserGym(uid, 90003, now)))

		views, err := r.FindByUserId(ctx, uid)

		require.NoError(t, err)
		require.Len(t, views, 2)

		// 登録した順(古い順)に並ぶ
		require.Equal(t, uint(90001), views[0].Shop.ID)
		require.Equal(t, "統合テスト用カードショップA", views[0].Shop.Name)
		// prefectures を結合して都道府県名まで埋まっている
		require.Equal(t, "東京都", views[0].Shop.PrefectureName)
		require.Equal(t, uint(90003), views[1].Shop.ID)
		require.Equal(t, "北海道", views[1].Shop.PrefectureName)
	})

	t.Run("正常系_解除したMyジムは一覧に残らない", func(t *testing.T) {
		require.NoError(t, r.Delete(ctx, uid, 90003))

		views, err := r.FindByUserId(ctx, uid)

		require.NoError(t, err)
		require.Len(t, views, 1)
		require.Equal(t, uint(90001), views[0].Shop.ID)
	})

	// 解除は行の削除で表すため、同じ店舗を登録し直せる
	t.Run("正常系_解除した店舗をもう一度登録できる", func(t *testing.T) {
		require.NoError(t, r.Create(ctx, entity.NewUserGym(uid, 90003, now)))
		require.NoError(t, r.Delete(ctx, uid, 90003))

		views, err := r.FindByUserId(ctx, uid)

		require.NoError(t, err)
		require.Len(t, views, 1)
	})

	// 参照先を欠いた登録が残らないことは、FindByUserId の内部結合ではなく
	// shops へのFKが担保している。FKが外れると「店舗名の無いMyジム」が作れてしまう。
	t.Run("正常系_存在しない店舗は登録できない", func(t *testing.T) {
		err := r.Create(ctx, entity.NewUserGym(uid, 90999, now))

		require.Error(t, err)

		views, err := r.FindByUserId(ctx, uid)

		require.NoError(t, err)
		require.Len(t, views, 1)
		require.Equal(t, uint(90001), views[0].Shop.ID)
	})

	// 登録がある店舗はマスタから消せない(消すなら user_gyms を先に消す必要がある)。
	// 取り込みバッチは店舗を Save するだけで消さないため、運用上ここは衝突しない。
	t.Run("正常系_登録がある店舗はFKに守られてマスタから消せない", func(t *testing.T) {
		err := db.Exec(`DELETE FROM shops WHERE id = ?`, 90001).Error

		require.Error(t, err)
	})

	// 上限チェックの直列化に使うロック。行が1件も無い状態でも取得できる必要がある
	// (行ロックでは対象が無くロックできないため、アドバイザリロックにしている)。
	t.Run("正常系_登録が無くてもユーザ単位のロックを取得できる", func(t *testing.T) {
		require.NoError(t, NewTransactionManager(db).Do(ctx, func(ctx context.Context) error {
			return r.LockByUserId(ctx, "no-such-user")
		}))
	})

	t.Run("正常系_Myジムをまとめて削除できる", func(t *testing.T) {
		require.NoError(t, r.DeleteByUserId(ctx, uid))

		views, err := r.FindByUserId(ctx, uid)

		require.NoError(t, err)
		require.Empty(t, views)
	})

	// shops は他テストと共有するマスタで、実データも入りうる。キーワードは
	// このテストが入れた行だけに当たる固有の文字列を使う。
	t.Run("正常系_店舗をキーワードで検索できる", func(t *testing.T) {
		// 店舗名の部分一致
		shops, err := shopRepository.Find(ctx, "カードショップC", 50)
		require.NoError(t, err)
		require.Len(t, shops, 1)
		require.Equal(t, uint(90003), shops[0].ID)

		// 住所の部分一致でも当たる
		shops, err = shopRepository.Find(ctx, "架空県テスト市1-1", 50)
		require.NoError(t, err)
		require.Len(t, shops, 1)
		require.Equal(t, uint(90001), shops[0].ID)

		// 共通部分で引くと都道府県順→店舗名順で返る
		// (北海道(1)のCが、東京(13)のA・Bより先に来る)
		shops, err = shopRepository.Find(ctx, "統合テスト用カードショップ", 50)
		require.NoError(t, err)
		require.Len(t, shops, 3)
		require.Equal(t, uint(90003), shops[0].ID) // 北海道 C
		require.Equal(t, uint(90001), shops[1].ID) // 東京 A
		require.Equal(t, uint(90002), shops[2].ID) // 東京 B

		// キーワードの "%" はパターンとして効かない
		shops, err = shopRepository.Find(ctx, "%", 50)
		require.NoError(t, err)
		require.Empty(t, shops)

		// limit で打ち切られる
		shops, err = shopRepository.Find(ctx, "統合テスト用カードショップ", 1)
		require.NoError(t, err)
		require.Len(t, shops, 1)
	})

	t.Run("正常系_存在しない店舗はErrRecordNotFoundになる", func(t *testing.T) {
		_, err := shopRepository.FindById(ctx, 90999)

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})
}

// Myジムのイベント一覧は official_events を shop_id の集合と期間で引く。
// 実スキーマとの整合(カラム名・DATE型の突き合わせ)を実DBで確認する。
func TestIntegrationOfficialEventFindByShopIds(t *testing.T) {
	db := setupIntegrationDB(t, "user_gyms")

	insertTestShop(t, db, 90001, "統合テスト用カードショップA", 13, "架空県テスト市1-1")
	insertTestShop(t, db, 90002, "統合テスト用カードショップB", 13, "架空県テスト市2-2")

	// official_events も共有マスタなので、このテストが使うID範囲だけを消して作り直す
	require.NoError(t, db.Exec(`DELETE FROM official_events WHERE id BETWEEN 900000 AND 900999`).Error)

	today := time.Now().Local().Truncate(24 * time.Hour)

	insertTestOfficialEvent := func(id uint, shopId uint, date time.Time, startedAt time.Time) {
		t.Helper()

		require.NoError(t, db.Exec(
			`INSERT INTO official_events (id, title, address, venue, date, started_at, ended_at, type_id, type_name, shop_id, shop_name)
			 VALUES (?, 'ジムイベント', '東京都', '会場', ?, ?, ?, 4, 'ジムイベント', ?, 'テスト店')`,
			id, date, startedAt, startedAt.Add(2*time.Hour), shopId,
		).Error)
	}

	// 同じ日の別時刻・別の日・範囲外・登録していない店舗
	insertTestOfficialEvent(900002, 90001, today, today.Add(14*time.Hour))
	insertTestOfficialEvent(900001, 90001, today, today.Add(10*time.Hour))
	insertTestOfficialEvent(900003, 90002, today.AddDate(0, 0, 3), today.AddDate(0, 0, 3).Add(10*time.Hour))
	insertTestOfficialEvent(900004, 90001, today.AddDate(0, 0, 30), today.AddDate(0, 0, 30).Add(10*time.Hour))

	r := NewOfficialEvent(db)
	ctx := context.Background()

	t.Run("正常系_指定店舗の期間内イベントを開催日時順で返す", func(t *testing.T) {
		events, err := r.FindByShopIds(ctx, []uint{90001, 90002}, today, today.AddDate(0, 0, 14))

		require.NoError(t, err)
		require.Len(t, events, 3)

		// 同じ日は開始時刻の昇順。日付をまたぐと日付順。
		require.Equal(t, uint(900001), events[0].ID)
		require.Equal(t, uint(900002), events[1].ID)
		require.Equal(t, uint(900003), events[2].ID)
		require.Equal(t, uint(90001), events[0].ShopId)
	})

	t.Run("正常系_登録していない店舗のイベントは含まれない", func(t *testing.T) {
		events, err := r.FindByShopIds(ctx, []uint{90001}, today, today.AddDate(0, 0, 14))

		require.NoError(t, err)
		require.Len(t, events, 2)
		for _, event := range events {
			require.Equal(t, uint(90001), event.ShopId)
		}
	})

	t.Run("正常系_店舗IDが空ならクエリを投げずに空スライスを返す", func(t *testing.T) {
		events, err := r.FindByShopIds(ctx, []uint{}, today, today.AddDate(0, 0, 14))

		require.NoError(t, err)
		require.Empty(t, events)
	})
}

// 大型大会の結果取得。ORDER BY に予約語 rank を素で書いているため、
// GORMが生成するSQLが実Postgresで通ることと、db/schema.sql との整合を確認する。
func TestIntegrationChampionsleagueResult(t *testing.T) {
	db := setupIntegrationDB(t, "championsleague_results", "official_events", "players")

	// FK制約: championsleague_results -> championsleague_schedules / official_events。
	// championsleague_schedules は db/schema.sql が初期データを持つのでそのまま使う。
	require.NoError(t, db.Exec(
		`INSERT INTO official_events (id, title, address, date) VALUES (?, ?, ?, ?)`,
		1032135, "ポケモンジャパンチャンピオンシップス2026 マスターリーグ Day2", "東京都", time.Date(2026, 6, 7, 0, 0, 0, 0, time.Local),
	).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO official_events (id, title, address, date) VALUES (?, ?, ?, ?)`,
		1032136, "ポケモンジャパンチャンピオンシップス2026 シニアリーグ Day2", "東京都", time.Date(2026, 6, 7, 0, 0, 0, 0, time.Local),
	).Error)

	eventDate := time.Date(2026, 6, 7, 0, 0, 0, 0, time.Local)

	insertResult := func(officialEventId uint, leagueType uint, playerId string, rank uint, deckCode string) {
		t.Helper()
		require.NoError(t, db.Create(&model.ChampionsleagueResult{
			ChampionsleagueScheduleId: "pjcs2026",
			OfficialEventId:           officialEventId,
			LeagueType:                leagueType,
			EventDate:                 eventDate,
			PlayerId:                  playerId,
			Rank:                      rank,
			DeckCode:                  deckCode,
		}).Error)
	}

	// 挿入順を順位の昇順と変えておき、ORDER BY rank が効いていることを確かめられるようにする
	insertResult(1032135, 4, "0000000002", 2, "bbbbbb-bbbbbb-bbbbbb")
	insertResult(1032135, 4, "0000000001", 1, "aaaaaa-aaaaaa-aaaaaa")
	insertResult(1032136, 3, "0000000003", 1, "cccccc-cccccc-cccccc")

	// プレイヤー名は players から引く。0000000003 は名前が未取り込み(players に行が無い)
	require.NoError(t, db.Create(&model.Player{Id: "0000000001", Name: "テスト太郎", LatestEventDate: eventDate}).Error)
	require.NoError(t, db.Create(&model.Player{Id: "0000000002", Name: "テスト次郎", LatestEventDate: eventDate}).Error)

	ctx := context.Background()
	r := NewChampionsleagueResult(db)

	t.Run("正常系_大会IDでイベント単位にまとめて返す", func(t *testing.T) {
		ret, err := r.FindByChampionsleagueScheduleId(ctx, 0, "pjcs2026")

		require.NoError(t, err)
		require.Len(t, ret, 2)

		// league_type の降順(マスターが先頭)
		require.Equal(t, uint(1032135), ret[0].OfficialEventId)
		require.Equal(t, uint(4), ret[0].LeagueType)
		require.Len(t, ret[0].EventResults, 2)
		// rank の昇順
		require.Equal(t, uint(1), ret[0].EventResults[0].Rank)
		require.Equal(t, "aaaaaa-aaaaaa-aaaaaa", ret[0].EventResults[0].DeckCode)
		require.Equal(t, "テスト太郎", ret[0].EventResults[0].PlayerName)
		require.Equal(t, uint(2), ret[0].EventResults[1].Rank)
		require.Equal(t, "テスト次郎", ret[0].EventResults[1].PlayerName)

		require.Equal(t, uint(1032136), ret[1].OfficialEventId)
		require.Len(t, ret[1].EventResults, 1)
		// players に行が無くても入賞は落とさない(名前は空文字)
		require.Equal(t, "0000000003", ret[1].EventResults[0].PlayerId)
		require.Empty(t, ret[1].EventResults[0].PlayerName)
	})

	t.Run("異常系_結果が無い大会IDはErrRecordNotFoundを返す", func(t *testing.T) {
		ret, err := r.FindByChampionsleagueScheduleId(ctx, 0, "cl2027_yokohama")

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})

	t.Run("正常系_リーグ区分で絞り込める", func(t *testing.T) {
		ret, err := r.FindByChampionsleagueScheduleId(ctx, 3, "pjcs2026")

		require.NoError(t, err)
		require.Len(t, ret, 1)
		require.Equal(t, uint(1032136), ret[0].OfficialEventId)
		require.Equal(t, uint(3), ret[0].LeagueType)
	})

	t.Run("異常系_結果が無いリーグ区分はErrRecordNotFoundを返す", func(t *testing.T) {
		ret, err := r.FindByChampionsleagueScheduleId(ctx, 1, "pjcs2026")

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})

	t.Run("正常系_FindEventsは入賞者を畳んでイベント単位で返す", func(t *testing.T) {
		ret, err := r.FindEvents(ctx)

		require.NoError(t, err)
		require.Len(t, ret, 2)
		require.Equal(t, "pjcs2026", ret[0].ChampionsleagueScheduleId)
		require.Equal(t, uint(1032135), ret[0].OfficialEventId)
		require.Equal(t, uint(4), ret[0].LeagueType)
		require.Equal(t, uint(1032136), ret[1].OfficialEventId)
	})
}

// 大会一覧の取得。db/schema.sql の初期データ(championsleague_schedules)を読めることを確認する。
func TestIntegrationChampionsleagueSchedule(t *testing.T) {
	db := setupIntegrationDB(t)
	r := NewChampionsleagueSchedule(db)

	ctx := context.Background()

	t.Run("正常系_開始日の降順で全大会を返す", func(t *testing.T) {
		ret, err := r.Find(ctx)

		require.NoError(t, err)
		require.NotEmpty(t, ret)

		for i := 1; i < len(ret); i++ {
			require.False(t, ret[i-1].FromDate.Before(ret[i].FromDate))
		}
	})

	t.Run("正常系_指定IDの大会を返す", func(t *testing.T) {
		ret, err := r.FindById(ctx, "pjcs2026")

		require.NoError(t, err)
		require.Equal(t, "pjcs2026", ret.ID)
		require.Equal(t, "ポケモンジャパンチャンピオンシップス2026", ret.Title)
	})

	t.Run("異常系_存在しないIDはErrRecordNotFoundを返す", func(t *testing.T) {
		_, err := r.FindById(ctx, "unknown")

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})
}

// みんなの公開デッキ(deck_code_posts / deck_code_post_likes)の実DBスモークテスト。
// 投稿者・デッキ・コード・スプライト・いいねした人を JOIN と窓関数で1クエリに寄せているため、
// sqlmock では確かめられない SQL の正しさをここで見る。
func TestIntegrationDeckCodePostRepository(t *testing.T) {
	db := setupIntegrationDB(t,
		"deck_code_post_imports", "deck_code_post_likes", "deck_code_posts",
		"deck_pokemon_sprites", "pokemon_sprites", "deck_codes", "decks", "users",
	)
	r := NewDeckCodePost(db)
	ctx := context.Background()

	now := time.Now().Local().Truncate(time.Microsecond)
	author := "author-uid-000000000000000001"
	viewer := "viewer-uid-000000000000000001"
	other := "other-uid-0000000000000000001"
	deckId := "01HD7Y3K8D6FDHMHTZ2GT41TD1"
	deckCodeId := "01HD7Y3K8D6FDHMHTZ2GT41TC1"
	postId := "01HD7Y3K8D6FDHMHTZ2GT41TP1"

	// 投稿者・閲覧者・第三者と、投稿するデッキ(スプライト2体)・コードを用意する
	require.NoError(t, db.Create(model.NewUser(author, now, "投稿者", "https://pbs.twimg.com/a_normal.jpg")).Error)
	require.NoError(t, db.Create(model.NewUser(viewer, now, "閲覧者", "")).Error)
	require.NoError(t, db.Create(model.NewUser(other, now, "第三者", "")).Error)
	require.NoError(t, db.Create(model.NewDeck(deckId, now, sql.NullTime{}, author, "ドラパルト ヨノワール型", true)).Error)
	require.NoError(t, db.Create(model.NewDeckCode(deckCodeId, now, author, deckId, "kVkFF5-pQ2sZa-VFVfkV", true, "")).Error)
	require.NoError(t, db.Create(&model.PokemonSprite{ID: "0887", Name: "ドラパルト"}).Error)
	require.NoError(t, db.Create(&model.PokemonSprite{ID: "0477", Name: "ヨノワール"}).Error)
	require.NoError(t, db.Create(model.NewDeckPokemonSprite(deckId, 1, "0887")).Error)
	require.NoError(t, db.Create(model.NewDeckPokemonSprite(deckId, 2, "0477")).Error)

	t.Run("正常系_保存した投稿を投稿者・デッキ名・スプライト・コード付きで取得できる", func(t *testing.T) {
		post := entity.NewDeckCodePost(postId, now, now, author, deckId, deckCodeId, now, time.Time{}, time.Time{}, "46232", "プライムキャッチャー", 0)
		post.AceSpecImageURL = "https://example.com/46232.jpg"
		require.NoError(t, r.Save(ctx, post))

		ret, err := r.FindById(ctx, postId, viewer)

		require.NoError(t, err)
		require.Equal(t, postId, ret.ID)
		require.Equal(t, "投稿者", ret.User.Name)
		require.Equal(t, "https://pbs.twimg.com/a.jpg", ret.User.ImageURL, "アイコンは大きいサイズのURLに直す")
		require.Equal(t, "ドラパルト ヨノワール型", ret.DeckName)
		require.Equal(t, "kVkFF5-pQ2sZa-VFVfkV", ret.Code)
		require.Len(t, ret.PokemonSprites, 2)
		require.Equal(t, "0887", ret.PokemonSprites[0].ID)
		require.Equal(t, uint(1), ret.PokemonSprites[0].Position)
		require.Equal(t, "46232", ret.AceSpecCardId)
		require.Equal(t, "https://example.com/46232.jpg", ret.AceSpecImageURL)
		require.False(t, ret.LikedByMe)
		require.True(t, ret.IsActive())
		require.Empty(t, ret.RecentLikers)

		lite, err := r.FindLiteById(ctx, postId)
		require.NoError(t, err)
		require.Equal(t, author, lite.UserId)
		require.True(t, lite.IsActive())

		_, err = r.FindLiteById(ctx, "01HD7Y3K8D6FDHMHTZ2GT41TXX")
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})

	t.Run("正常系_一覧は環境の期間とACE SPECで絞り込める", func(t *testing.T) {
		filter := &repository.DeckCodePostFilter{
			From:            now.Add(-time.Hour),
			To:              now.Add(time.Hour),
			AceSpecCardName: "プライムキャッチャー",
			PopularSince:    now.Add(-7 * 24 * time.Hour),
		}
		posts, err := r.Find(ctx, filter, 10, 0)
		require.NoError(t, err)
		require.Len(t, posts, 1)

		// 期間外
		filter.From = now.Add(time.Minute)
		posts, err = r.Find(ctx, filter, 10, 0)
		require.NoError(t, err)
		require.Empty(t, posts)

		// 終了日を区切らない(現在の環境)
		filter.From = now.Add(-time.Hour)
		filter.To = time.Time{}
		posts, err = r.Find(ctx, filter, 10, 0)
		require.NoError(t, err)
		require.Len(t, posts, 1)

		// ACE SPEC はカード名で絞る(収録セット違いをまとめて拾うため)
		filter.AceSpecCardName = "プライムキャッチャー"
		posts, err = r.Find(ctx, filter, 10, 0)
		require.NoError(t, err)
		require.Len(t, posts, 1)

		// ACE SPEC 不一致
		filter.AceSpecCardName = "存在しないカード"
		posts, err = r.Find(ctx, filter, 10, 0)
		require.NoError(t, err)
		require.Empty(t, posts)
	})

	t.Run("正常系_スプライトで絞り込め2体指定なら両方を持つデッキだけになる", func(t *testing.T) {
		filter := &repository.DeckCodePostFilter{PokemonSpriteIds: []string{"0477"}, PopularSince: now.Add(-time.Hour)}
		posts, err := r.Find(ctx, filter, 10, 0)
		require.NoError(t, err)
		require.Len(t, posts, 1, "2体目のスプライトでも対象になる")

		filter.PokemonSpriteIds = []string{"0887", "0477"}
		posts, err = r.Find(ctx, filter, 10, 0)
		require.NoError(t, err)
		require.Len(t, posts, 1, "両方を持つデッキは対象")

		filter.PokemonSpriteIds = []string{"0887", "9999"}
		posts, err = r.Find(ctx, filter, 10, 0)
		require.NoError(t, err)
		require.Empty(t, posts, "片方しか持たないデッキは対象外")

		filter.PokemonSpriteIds = []string{"9999"}
		posts, err = r.Find(ctx, filter, 10, 0)
		require.NoError(t, err)
		require.Empty(t, posts)
	})

	t.Run("正常系_ACE SPECの候補は投稿数付きで返り判定できていない投稿は数えない", func(t *testing.T) {
		counts, err := r.FindAceSpecCounts(ctx, &repository.DeckCodePostFilter{From: now.Add(-time.Hour), To: now.Add(time.Hour)})
		require.NoError(t, err)
		require.Len(t, counts, 1)
		require.Equal(t, "プライムキャッチャー", counts[0].CardName)
		require.Equal(t, "https://example.com/46232.jpg", counts[0].ImageURL)
		require.Equal(t, 1, counts[0].Count)

		// ACE SPEC が空の投稿は候補に出さない
		require.NoError(t, db.Exec("UPDATE deck_code_posts SET ace_spec_card_name = '' WHERE id = ?", postId).Error)
		counts, err = r.FindAceSpecCounts(ctx, &repository.DeckCodePostFilter{From: now.Add(-time.Hour), To: now.Add(time.Hour)})
		require.NoError(t, err)
		require.Empty(t, counts)
		require.NoError(t, db.Exec("UPDATE deck_code_posts SET ace_spec_card_name = 'プライムキャッチャー' WHERE id = ?", postId).Error)
	})

	t.Run("正常系_いいねは1人1回で件数と直近のいいねした人が付く", func(t *testing.T) {
		require.NoError(t, r.Like(ctx, postId, viewer, now))
		require.NoError(t, r.Like(ctx, postId, viewer, now.Add(time.Second)), "二重押しは何もしない")
		require.NoError(t, r.Like(ctx, postId, other, now.Add(2*time.Second)))

		ret, err := r.FindById(ctx, postId, viewer)
		require.NoError(t, err)
		require.Equal(t, 2, ret.LikeCount, "いいね数は行を数えて出す")
		require.True(t, ret.LikedByMe)
		require.Len(t, ret.RecentLikers, 2)
		require.Equal(t, "第三者", ret.RecentLikers[0].Name, "新しい順")

		likers, err := r.FindLikers(ctx, postId, 10, 0)
		require.NoError(t, err)
		require.Len(t, likers, 2)
		require.Equal(t, other, likers[0].User.ID)

		summary, err := r.SummarizeByUserId(ctx, author)
		require.NoError(t, err)
		require.Equal(t, 1, summary.PostCount)
		require.Equal(t, 2, summary.LikeCountTotal)

		// 人気順は直近のいいね数で並ぶ(1件しか無いので落ちないことの確認)
		posts, err := r.Find(ctx, &repository.DeckCodePostFilter{Sort: repository.DeckCodePostSortPopular, PopularSince: now.Add(-time.Hour)}, 10, 0)
		require.NoError(t, err)
		require.Len(t, posts, 1)
	})

	t.Run("正常系_いいねの取り消しで件数が戻る", func(t *testing.T) {
		require.NoError(t, r.Unlike(ctx, postId, viewer))
		require.NoError(t, r.Unlike(ctx, postId, viewer), "押していなければ何もしない")

		ret, err := r.FindById(ctx, postId, viewer)
		require.NoError(t, err)
		require.Equal(t, 1, ret.LikeCount)
		require.False(t, ret.LikedByMe)
	})

	t.Run("正常系_同じ時刻のいいねはユーザIDの順でページ送りしても重複も抜けもない", func(t *testing.T) {
		// other は now+2秒にいいね済み。viewer も同じ時刻でいいねする
		require.NoError(t, r.Like(ctx, postId, viewer, now.Add(2*time.Second)))
		t.Cleanup(func() { require.NoError(t, r.Unlike(ctx, postId, viewer)) })

		first, second := viewer, other
		if second < first {
			first, second = second, first
		}

		page1, err := r.FindLikers(ctx, postId, 1, 0)
		require.NoError(t, err)
		require.Len(t, page1, 1)
		page2, err := r.FindLikers(ctx, postId, 1, 1)
		require.NoError(t, err)
		require.Len(t, page2, 1)
		require.Equal(t, []string{first, second}, []string{page1[0].User.ID, page2[0].User.ID})

		ret, err := r.FindById(ctx, postId, "")
		require.NoError(t, err)
		require.Len(t, ret.RecentLikers, 2)
		require.Equal(t, []string{first, second}, []string{ret.RecentLikers[0].ID, ret.RecentLikers[1].ID}, "直近のいいねした人と同じ並び")
	})

	t.Run("正常系_取り込みは同じ人なら1回として記録する", func(t *testing.T) {
		require.NoError(t, r.RecordImport(ctx, postId, viewer, now))
		require.NoError(t, r.RecordImport(ctx, postId, viewer, now.Add(time.Second)), "2回目は何もしない")
		require.NoError(t, r.RecordImport(ctx, postId, other, now))

		var count int64
		require.NoError(t, db.Model(&model.DeckCodePostImport{}).Where("post_id = ?", postId).Count(&count).Error)
		require.Equal(t, int64(2), count)

		ret, err := r.FindById(ctx, postId, viewer)
		require.NoError(t, err)
		require.Equal(t, 2, ret.ImportCount, "登録された数は行を数えて出す(同じ人の2回目は増えない)")

		posts, err := r.Find(ctx, &repository.DeckCodePostFilter{PopularSince: now.Add(-time.Hour)}, 10, 0)
		require.NoError(t, err)
		require.Len(t, posts, 1)
		require.Equal(t, 2, posts[0].ImportCount, "一覧でも同じ数が付く")
	})

	t.Run("正常系_運営の非表示は一覧から外れるが枠は占有したままになる", func(t *testing.T) {
		require.NoError(t, db.Exec("UPDATE deck_code_posts SET hidden_at = ? WHERE id = ?", now, postId).Error)

		posts, err := r.Find(ctx, &repository.DeckCodePostFilter{PopularSince: now.Add(-time.Hour)}, 10, 0)
		require.NoError(t, err)
		require.Empty(t, posts, "閲覧者向けの一覧には出ない")

		// 投稿者から見れば「公開中」のまま(取り下げはできる)。同じコードの公開し直しは部分一意索引に当たる。
		active, err := r.FindActiveByDeckCodeId(ctx, deckCodeId)
		require.NoError(t, err)
		require.Equal(t, postId, active.ID)

		dup := entity.NewDeckCodePost("01HD7Y3K8D6FDHMHTZ2GT41TP0", now, now, author, deckId, deckCodeId, now.Add(time.Minute), time.Time{}, time.Time{}, "", "", 0)
		require.ErrorIs(t, r.Save(ctx, dup), apperror.ErrAlreadyExists)

		require.NoError(t, db.Exec("UPDATE deck_code_posts SET hidden_at = NULL WHERE id = ?", postId).Error)
	})

	t.Run("正常系_デッキ単位の取り下げでいいねごと消え公開中の投稿から外れる", func(t *testing.T) {
		active, err := r.FindActiveByDeckId(ctx, deckId)
		require.NoError(t, err)
		require.Len(t, active, 1)

		unpublishedAt := now.Add(time.Minute)
		require.NoError(t, r.UnpublishByDeckId(ctx, deckId, unpublishedAt))

		_, err = r.FindActiveByDeckCodeId(ctx, deckCodeId)
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)

		latest, err := r.FindLatestByDeckCodeId(ctx, deckCodeId)
		require.NoError(t, err)
		require.Equal(t, postId, latest.ID)
		require.False(t, latest.UnpublishedAt.IsZero())

		likers, err := r.FindLikers(ctx, postId, 10, 0)
		require.NoError(t, err)
		require.Empty(t, likers)

		// 取り下げ済みでも FindById では引ける(個別ページの 410 判定用)。いいねは消えている。
		ret, err := r.FindById(ctx, postId, "")
		require.NoError(t, err)
		require.False(t, ret.IsActive())
		require.Equal(t, 0, ret.LikeCount)
	})

	t.Run("正常系_公開し直しは別の投稿として作られ二重の公開は一意制約で弾く", func(t *testing.T) {
		post := entity.NewDeckCodePost("01HD7Y3K8D6FDHMHTZ2GT41TP2", now, now, author, deckId, deckCodeId, now.Add(2*time.Minute), time.Time{}, time.Time{}, "", "", 0)
		require.NoError(t, r.Save(ctx, post))

		ret, err := r.FindActiveByDeckCodeId(ctx, deckCodeId)
		require.NoError(t, err)
		require.Equal(t, post.ID, ret.ID)

		// 公開中がある状態で同じコードをもう1件公開すると部分一意索引で弾かれる
		dup := entity.NewDeckCodePost("01HD7Y3K8D6FDHMHTZ2GT41TP3", now, now, author, deckId, deckCodeId, now.Add(3*time.Minute), time.Time{}, time.Time{}, "", "", 0)
		require.ErrorIs(t, r.Save(ctx, dup), apperror.ErrAlreadyExists)
	})

	t.Run("正常系_退会時の削除で投稿と押したいいねが消える", func(t *testing.T) {
		activeId := "01HD7Y3K8D6FDHMHTZ2GT41TP2"
		require.NoError(t, r.Like(ctx, activeId, viewer, now))

		// 閲覧者の退会: 押したいいねが消え、投稿の件数が戻る
		require.NoError(t, r.DeleteByUserId(ctx, viewer))
		ret, err := r.FindById(ctx, activeId, "")
		require.NoError(t, err)
		require.Equal(t, 0, ret.LikeCount)

		// 第三者が投稿者のデッキに作ったコードの投稿も、投稿者(デッキの持ち主)の退会で消える
		otherCodeId := "01HD7Y3K8D6FDHMHTZ2GT41TC9"
		otherPostId := "01HD7Y3K8D6FDHMHTZ2GT41TP4"
		require.NoError(t, db.Create(model.NewDeckCode(otherCodeId, now, other, deckId, "gLnLnn-BGH9q3-9LnQLg", true, "")).Error)
		require.NoError(t, r.Save(ctx, entity.NewDeckCodePost(otherPostId, now, now, other, deckId, otherCodeId, now, time.Time{}, time.Time{}, "", "", 0)))
		require.NoError(t, r.Like(ctx, otherPostId, author, now))

		// 投稿者の退会: 本人の投稿と、本人のデッキに紐づく投稿がいいねごと消える
		require.NoError(t, r.DeleteByUserId(ctx, author))
		_, err = r.FindById(ctx, activeId, "")
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		_, err = r.FindLiteById(ctx, otherPostId)
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)

		var count int64
		require.NoError(t, db.Model(&model.DeckCodePost{}).Where("deck_id = ?", deckId).Count(&count).Error)
		require.Equal(t, int64(0), count)
		require.NoError(t, db.Model(&model.DeckCodePostLike{}).Count(&count).Error)
		require.Equal(t, int64(0), count)
		require.NoError(t, db.Model(&model.DeckCodePostImport{}).Count(&count).Error)
		require.Equal(t, int64(0), count, "取り込み記録も投稿ごと消える")
	})
}

// いいねの日次まとめ(FindLikeDigests)の集計。投稿者自身のいいねを除き、
// 期間内で最後にいいねした人の名前が付くことを見る。
func TestIntegrationDeckCodePostLikeDigests(t *testing.T) {
	db := setupIntegrationDB(t,
		"deck_code_post_likes", "deck_code_posts",
		"deck_pokemon_sprites", "pokemon_sprites", "deck_codes", "decks", "users",
	)
	r := NewDeckCodePost(db)
	ctx := context.Background()

	now := time.Now().Local().Truncate(time.Microsecond)
	author := "author-uid-000000000000000002"
	likerA := "liker-a-uid-00000000000000002"
	likerB := "liker-b-uid-00000000000000002"
	deckId := "01HD7Y3K8D6FDHMHTZ2GT41TD2"
	deckCodeId := "01HD7Y3K8D6FDHMHTZ2GT41TC2"
	postId := "01HD7Y3K8D6FDHMHTZ2GT41TP9"

	require.NoError(t, db.Create(model.NewUser(author, now, "投稿者", "")).Error)
	require.NoError(t, db.Create(model.NewUser(likerA, now, "さくら", "")).Error)
	require.NoError(t, db.Create(model.NewUser(likerB, now, "タイチ", "")).Error)
	require.NoError(t, db.Create(model.NewDeck(deckId, now, sql.NullTime{}, author, "メガサーナイト", true)).Error)
	require.NoError(t, db.Create(model.NewDeckCode(deckCodeId, now, author, deckId, "gLnLnn-BGH9q3-9LnQLg", true, "")).Error)
	require.NoError(t, r.Save(ctx, entity.NewDeckCodePost(postId, now, now, author, deckId, deckCodeId, now, time.Time{}, time.Time{}, "", "", 0)))

	from := now.Add(-time.Hour)
	to := now.Add(time.Hour)

	t.Run("正常系_期間内のいいねを投稿ごとにまとめ最後に押した人の名前が付く", func(t *testing.T) {
		require.NoError(t, r.Like(ctx, postId, likerA, now.Add(-30*time.Minute)))
		require.NoError(t, r.Like(ctx, postId, likerB, now.Add(-10*time.Minute)))
		// 投稿者自身のいいねは数えない
		require.NoError(t, r.Like(ctx, postId, author, now.Add(-5*time.Minute)))

		digests, err := r.FindLikeDigests(ctx, from, to, "")

		require.NoError(t, err)
		require.Len(t, digests, 1)
		require.Equal(t, postId, digests[0].PostId)
		require.Equal(t, author, digests[0].OwnerUserId)
		require.Equal(t, "メガサーナイト", digests[0].DeckName)
		require.Equal(t, 2, digests[0].LikeCount)
		require.Equal(t, "タイチ", digests[0].LatestLikerName)
	})

	t.Run("正常系_期間外のいいねは数えない", func(t *testing.T) {
		digests, err := r.FindLikeDigests(ctx, now.Add(time.Minute), to, "")

		require.NoError(t, err)
		require.Empty(t, digests)
	})

	t.Run("正常系_公式アカウントのいいねは数えない", func(t *testing.T) {
		// 公式アカウント(cmd/auto-like-deck-code-posts)は全投稿へ自動でいいねを付けるため、
		// まとめ通知の集計からは外す。最後に押したのが公式でも、名前には人を出す。
		official := "official-uid-00000000000000002"
		require.NoError(t, db.Create(model.NewUser(official, now, "バトレコ公式", "")).Error)
		require.NoError(t, r.Like(ctx, postId, official, now.Add(-time.Minute)))

		digests, err := r.FindLikeDigests(ctx, from, to, official)

		require.NoError(t, err)
		require.Len(t, digests, 1)
		require.Equal(t, 2, digests[0].LikeCount)
		require.Equal(t, "タイチ", digests[0].LatestLikerName)

		// 除外を指定しなければ公式のいいねも数に入る(除外が効いていることの裏取り)
		digests, err = r.FindLikeDigests(ctx, from, to, "")

		require.NoError(t, err)
		require.Len(t, digests, 1)
		require.Equal(t, 3, digests[0].LikeCount)
		require.Equal(t, "バトレコ公式", digests[0].LatestLikerName)
	})

	t.Run("正常系_取り下げた投稿は対象にしない", func(t *testing.T) {
		require.NoError(t, r.Unpublish(ctx, postId, now))

		digests, err := r.FindLikeDigests(ctx, from, to, "")

		require.NoError(t, err)
		require.Empty(t, digests)
	})
}

// 自動いいね(cmd/auto-like-deck-code-posts)が対象を引くクエリ。「公開中・公式が未いいね・
// 公式自身の投稿ではない」の3条件を NOT EXISTS と部分索引の条件で表しているため、
// sqlmock では schema.sql との整合も絞り込みの結果も確かめられない。実DBで見る。
func TestIntegrationDeckCodePostFindActiveNotLikedBy(t *testing.T) {
	db := setupIntegrationDB(t,
		"deck_code_post_likes", "deck_code_posts",
		"deck_pokemon_sprites", "pokemon_sprites", "deck_codes", "decks", "users",
	)
	r := NewDeckCodePost(db)
	ctx := context.Background()

	now := time.Now().Local().Truncate(time.Microsecond)
	official := "official-uid-00000000000000003"
	author := "author-uid-000000000000000003"
	authorDeckId := "01HD7Y3K8D6FDHMHTZ2GT41TD3"
	officialDeckId := "01HD7Y3K8D6FDHMHTZ2GT41TD4"

	require.NoError(t, db.Create(model.NewUser(official, now, "バトレコ公式", "")).Error)
	require.NoError(t, db.Create(model.NewUser(author, now, "投稿者", "")).Error)
	require.NoError(t, db.Create(model.NewDeck(authorDeckId, now, sql.NullTime{}, author, "メガサーナイト", true)).Error)
	require.NoError(t, db.Create(model.NewDeck(officialDeckId, now, sql.NullTime{}, official, "公式のデッキ", true)).Error)

	// 投稿は1コードにつき1件しか公開できないため、投稿ごとにコードを分ける。
	savePost := func(t *testing.T, postId string, codeId string, userId string, deckId string, publishedAt time.Time, unpublishedAt time.Time, hiddenAt time.Time) {
		t.Helper()

		require.NoError(t, db.Create(model.NewDeckCode(codeId, now, userId, deckId, "gLnLnn-BGH9q3-9LnQLg", true, "")).Error)
		require.NoError(t, r.Save(ctx, entity.NewDeckCodePost(
			postId, now, now, userId, deckId, codeId, publishedAt, unpublishedAt, hiddenAt, "", "", 0,
		)))
	}

	const (
		postNew         = "01HD7Y3K8D6FDHMHTZ2GT41TA1"
		postOld         = "01HD7Y3K8D6FDHMHTZ2GT41TA2"
		postLiked       = "01HD7Y3K8D6FDHMHTZ2GT41TA3"
		postOwn         = "01HD7Y3K8D6FDHMHTZ2GT41TA4"
		postHidden      = "01HD7Y3K8D6FDHMHTZ2GT41TA5"
		postUnpublished = "01HD7Y3K8D6FDHMHTZ2GT41TA6"
	)

	savePost(t, postNew, "01HD7Y3K8D6FDHMHTZ2GT41TB1", author, authorDeckId, now.Add(-10*time.Minute), time.Time{}, time.Time{})
	savePost(t, postOld, "01HD7Y3K8D6FDHMHTZ2GT41TB2", author, authorDeckId, now.Add(-3*time.Hour), time.Time{}, time.Time{})
	savePost(t, postLiked, "01HD7Y3K8D6FDHMHTZ2GT41TB3", author, authorDeckId, now.Add(-90*time.Minute), time.Time{}, time.Time{})
	savePost(t, postOwn, "01HD7Y3K8D6FDHMHTZ2GT41TB4", official, officialDeckId, now.Add(-30*time.Minute), time.Time{}, time.Time{})
	savePost(t, postHidden, "01HD7Y3K8D6FDHMHTZ2GT41TB5", author, authorDeckId, now.Add(-20*time.Minute), time.Time{}, now)
	savePost(t, postUnpublished, "01HD7Y3K8D6FDHMHTZ2GT41TB6", author, authorDeckId, now.Add(-40*time.Minute), now, time.Time{})

	require.NoError(t, r.Like(ctx, postLiked, official, now.Add(-time.Hour)))

	ids := func(posts []*entity.DeckCodePost) []string {
		ret := make([]string, 0, len(posts))
		for _, p := range posts {
			ret = append(ret, p.ID)
		}

		return ret
	}

	t.Run("正常系_公式が未いいねの公開中の投稿だけを新しい順で返す", func(t *testing.T) {
		posts, err := r.FindActiveNotLikedBy(ctx, official, "", time.Time{}, 10)

		require.NoError(t, err)
		require.Equal(t, []string{postNew, postOld}, ids(posts),
			"いいね済み・公式自身の投稿・非表示・取り下げ済みは対象にしない")
	})

	t.Run("正常系_公開日の下限で絞る", func(t *testing.T) {
		posts, err := r.FindActiveNotLikedBy(ctx, official, "", now.Add(-time.Hour), 10)

		require.NoError(t, err)
		require.Equal(t, []string{postNew}, ids(posts))
	})

	t.Run("正常系_投稿者で絞る", func(t *testing.T) {
		posts, err := r.FindActiveNotLikedBy(ctx, official, author, time.Time{}, 10)

		require.NoError(t, err)
		require.Equal(t, []string{postNew, postOld}, ids(posts))

		posts, err = r.FindActiveNotLikedBy(ctx, official, "other-uid-0000000000000000003", time.Time{}, 10)

		require.NoError(t, err)
		require.Empty(t, posts)
	})

	t.Run("正常系_limitで1回に押す件数を抑える", func(t *testing.T) {
		posts, err := r.FindActiveNotLikedBy(ctx, official, "", time.Time{}, 1)

		require.NoError(t, err)
		require.Equal(t, []string{postNew}, ids(posts))
	})

	t.Run("正常系_いいねを付けた投稿は次から対象にならない", func(t *testing.T) {
		require.NoError(t, r.Like(ctx, postNew, official, now))

		posts, err := r.FindActiveNotLikedBy(ctx, official, "", time.Time{}, 10)

		require.NoError(t, err)
		require.Equal(t, []string{postOld}, ids(posts))
	})
}

// 記録ごとの対戦集計(GET /matches/summary)。手書きの集約SQLのため、
// sqlmockでは db/schema.sql との整合(カラム名・COUNT(CASE WHEN ...)の解釈)も
// 「他人の記録を除外できているか」も確かめられない。実DBで確認する。
func TestIntegrationMatchSummaries(t *testing.T) {
	db := setupIntegrationDB(t, "games", "matches", "records")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	const othersUid = "CeQ0Oa9g9uRThL11lj4l45VAg8p1"

	now := time.Now().Local().Truncate(time.Microsecond)

	createRecord := func(recordId string, userId string) {
		t.Helper()

		require.NoError(t, db.Create(&model.Record{
			ID: recordId, CreatedAt: now, UpdatedAt: now, UserId: userId, EventDate: now,
		}).Error)
	}
	createMatch := func(matchId string, recordId string, userId string, m model.Match) {
		t.Helper()

		m.ID = matchId
		m.CreatedAt = now
		m.UpdatedAt = now
		m.RecordId = recordId
		m.UserId = userId

		require.NoError(t, db.Create(&m).Error)
	}

	// 自分の記録1: BO3で3勝1敗1分け(計5戦)。チーム戦は無し。
	createRecord("rec-sum-1", uid)
	createMatch("mat-sum-1", "rec-sum-1", uid, model.Match{BO3Flg: true, VictoryFlg: true})
	createMatch("mat-sum-2", "rec-sum-1", uid, model.Match{BO3Flg: true, VictoryFlg: true})
	createMatch("mat-sum-3", "rec-sum-1", uid, model.Match{BO3Flg: true, VictoryFlg: true})
	createMatch("mat-sum-4", "rec-sum-1", uid, model.Match{BO3Flg: true, VictoryFlg: false})
	createMatch("mat-sum-5", "rec-sum-1", uid, model.Match{BO3Flg: true, DrawFlg: true})

	// 自分の記録2: チーム戦を1件含む1勝1敗。論理削除済みの対戦は数えない。
	createRecord("rec-sum-2", uid)
	createMatch("mat-sum-6", "rec-sum-2", uid, model.Match{GroupMatchFlg: true, VictoryFlg: true})
	createMatch("mat-sum-7", "rec-sum-2", uid, model.Match{VictoryFlg: false})
	createMatch("mat-sum-8", "rec-sum-2", uid, model.Match{VictoryFlg: true})
	require.NoError(t, db.Delete(&model.Match{}, "id = ?", "mat-sum-8").Error)

	// 自分の記録3: 対戦が1件も紐づいていない
	createRecord("rec-sum-3", uid)

	// 他人の記録
	createRecord("rec-sum-others", othersUid)
	createMatch("mat-sum-9", "rec-sum-others", othersUid, model.Match{VictoryFlg: true})

	// 論理削除済みの自分の記録
	createRecord("rec-sum-deleted", uid)
	createMatch("mat-sum-10", "rec-sum-deleted", uid, model.Match{VictoryFlg: true})
	require.NoError(t, db.Delete(&model.Record{}, "id = ?", "rec-sum-deleted").Error)

	ctx := context.Background()
	r := NewMatch(db)

	t.Run("正常系_勝敗数とチーム戦BO3の有無を記録ごとに集計する", func(t *testing.T) {
		summaries, err := r.FindSummariesByRecordIds(ctx, uid, []string{"rec-sum-1", "rec-sum-2", "rec-sum-3"})

		require.NoError(t, err)
		require.Len(t, summaries, 3)

		// 要求した順に並ぶ
		require.Equal(t, "rec-sum-1", summaries[0].RecordId)
		require.Equal(t, 5, summaries[0].Total)
		require.Equal(t, 3, summaries[0].Wins)
		require.Equal(t, 1, summaries[0].Losses)
		require.Equal(t, 1, summaries[0].Draws)
		require.False(t, summaries[0].HasGroupMatch)
		require.True(t, summaries[0].HasBo3)

		// 論理削除した mat-sum-8 は数に入らない
		require.Equal(t, "rec-sum-2", summaries[1].RecordId)
		require.Equal(t, 2, summaries[1].Total)
		require.Equal(t, 1, summaries[1].Wins)
		require.Equal(t, 1, summaries[1].Losses)
		require.Equal(t, 0, summaries[1].Draws)
		require.True(t, summaries[1].HasGroupMatch)
		require.False(t, summaries[1].HasBo3)

		// 対戦が無い記録も total=0 として返る(webappのフォールバックを起こさないため)
		require.Equal(t, "rec-sum-3", summaries[2].RecordId)
		require.Equal(t, 0, summaries[2].Total)
		require.Equal(t, 0, summaries[2].Losses)
	})

	t.Run("正常系_他人の記録は結果から除外される", func(t *testing.T) {
		summaries, err := r.FindSummariesByRecordIds(ctx, uid, []string{"rec-sum-1", "rec-sum-others"})

		require.NoError(t, err)
		require.Len(t, summaries, 1)
		require.Equal(t, "rec-sum-1", summaries[0].RecordId)
	})

	t.Run("正常系_存在しない記録と論理削除済みの記録は結果から除外される", func(t *testing.T) {
		summaries, err := r.FindSummariesByRecordIds(ctx, uid, []string{"rec-sum-notfound", "rec-sum-deleted"})

		require.NoError(t, err)
		require.Empty(t, summaries)
	})

	t.Run("正常系_記録IDが空なら空を返す", func(t *testing.T) {
		summaries, err := r.FindSummariesByRecordIds(ctx, uid, nil)

		require.NoError(t, err)
		require.Empty(t, summaries)
	})
}

// 公式イベントの環境の例外(official_event_environments)。
//
// 大型大会(チャンピオンズリーグ・PJCS)は開催日時点の最新弾がカードプールに入らないことが
// あり、開催日から引いた環境と実際の対戦環境がズレる。イベント表示のJOIN(相関サブクエリ+
// COALESCE)も、統計の絞り込み(NOT IN / OR)も、生成SQLが実Postgresで意図どおり動くかは
// sqlmock では確かめられないため実DBで見る。
//
// environments は db/schema.sql に入っている共有マスタなので TRUNCATE せず、
// 実データの m6(ストームエメラルダ: 〜2026-09-15)と m6a(30th CELEBRATION: 2026-09-16〜)を使う。
func TestIntegrationOfficialEventEnvironment(t *testing.T) {
	db := setupIntegrationDB(t, "official_event_environments", "games", "matches", "records")

	// official_events も共有マスタなので、このテストが使うID範囲だけを消して作り直す
	require.NoError(t, db.Exec(`DELETE FROM official_events WHERE id BETWEEN 910000 AND 910999`).Error)

	// チャンピオンズリーグ相当(例外あり)と、同じ日のジムバトル相当(例外なし)。
	// 開催日はどちらも m6a の期間内(2026-09-20)。
	eventDate := time.Date(2026, 9, 20, 0, 0, 0, 0, time.Local)
	const (
		championsLeagueEventId = uint(910001)
		gymEventId             = uint(910002)
	)

	for _, id := range []uint{championsLeagueEventId, gymEventId} {
		require.NoError(t, db.Exec(
			`INSERT INTO official_events (id, title, address, date, type_id, type_name) VALUES (?, 'テスト大会', '神奈川県', ?, 1, '大型大会')`,
			id, eventDate,
		).Error)
	}

	require.NoError(t, db.Create(model.NewOfficialEventEnvironment(championsLeagueEventId, "m6")).Error)

	ctx := context.Background()

	t.Run("正常系_例外テーブルを引ける", func(t *testing.T) {
		r := NewOfficialEventEnvironment(db)

		environmentId, err := r.FindEnvironmentIdByOfficialEventId(ctx, championsLeagueEventId)
		require.NoError(t, err)
		require.Equal(t, "m6", environmentId)

		_, err = r.FindEnvironmentIdByOfficialEventId(ctx, gymEventId)
		require.ErrorIs(t, err, apperror.ErrRecordNotFound)

		overrides, err := r.FindAll(ctx)
		require.NoError(t, err)
		require.Equal(t, map[uint]string{championsLeagueEventId: "m6"}, overrides)
	})

	t.Run("正常系_例外登録があるイベントは開催日ではなく登録された環境を返す", func(t *testing.T) {
		event, err := NewOfficialEvent(db).FindById(ctx, championsLeagueEventId)

		require.NoError(t, err)
		require.Equal(t, "m6", event.EnvironmentId)
		require.Equal(t, "ストームエメラルダ", event.EnvironmentTitle)
	})

	t.Run("正常系_例外登録が無いイベントは開催日が属する環境を返す", func(t *testing.T) {
		event, err := NewOfficialEvent(db).FindById(ctx, gymEventId)

		require.NoError(t, err)
		require.Equal(t, "m6a", event.EnvironmentId)
		require.Equal(t, "30th CELEBRATION", event.EnvironmentTitle)
	})

	// 統計の絞り込み。同じ日(m6aの期間内)の2記録が、環境の指定によって別々に振り分けられる。
	t.Run("正常系_統計は例外イベントを登録された環境に振り分ける", func(t *testing.T) {
		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		now := time.Now().Local().Truncate(time.Microsecond)

		createRecordWithMatch := func(recordId string, matchId string, officialEventId uint) {
			t.Helper()

			require.NoError(t, db.Create(&model.Record{
				ID: recordId, CreatedAt: now, UpdatedAt: now, UserId: uid,
				OfficialEventId: model.NullableOfficialEventId(officialEventId), EventDate: eventDate,
				RegulationId: entity.RegulationIdStandard,
			}).Error)
			require.NoError(t, db.Create(&model.Match{
				ID: matchId, CreatedAt: now, UpdatedAt: now, RecordId: recordId, UserId: uid,
				VictoryFlg: true, OpponentsDeckInfo: "リザードンex",
			}).Error)
		}

		createRecordWithMatch("rec-cl", "mat-cl", championsLeagueEventId)
		createRecordWithMatch("rec-gym", "mat-gym", gymEventId)

		m6From := time.Date(2026, 7, 31, 0, 0, 0, 0, time.Local)
		m6To := time.Date(2026, 9, 16, 0, 0, 0, 0, time.Local)
		m6aFrom := time.Date(2026, 9, 16, 0, 0, 0, 0, time.Local)
		m6aTo := time.Date(2026, 11, 27, 0, 0, 0, 0, time.Local)

		// m6: 期間(〜9/15)の外だが、例外登録があるCLの記録だけを拾う。
		// 環境以外の条件を指定していないので BaseFrom/BaseTo はゼロ値(拾い直す範囲は無制限)。
		stat, err := NewUserStat(db).FindUserStat(ctx, uid, repository.StatPeriod{
			From: m6From, To: m6To,
			IncludeOfficialEventIds: []uint{championsLeagueEventId},
		}, entity.RegulationIdStandard, false)

		require.NoError(t, err)
		require.Equal(t, 1, stat.TotalMatches)
		require.Equal(t, 1, stat.OfficialEventCount)

		// m6a: 期間内だが、m6として登録されたCLの記録は落とす
		stat, err = NewUserStat(db).FindUserStat(ctx, uid, repository.StatPeriod{
			From: m6aFrom, To: m6aTo,
			ExcludeOfficialEventIds: []uint{championsLeagueEventId},
		}, entity.RegulationIdStandard, false)

		require.NoError(t, err)
		require.Equal(t, 1, stat.TotalMatches)

		// 例外を渡さなければ、開催日だけの判定に戻って両方 m6a に入る
		stat, err = NewUserStat(db).FindUserStat(ctx, uid, repository.StatPeriod{
			From: m6aFrom, To: m6aTo,
		}, entity.RegulationIdStandard, false)

		require.NoError(t, err)
		require.Equal(t, 2, stat.TotalMatches)
	})
}

// push の配達状況の集計を実DBで確かめる。
//
// FILTER 句と MODE() WITHIN GROUP は PostgreSQL 固有の構文で、sqlmock ではSQL文字列の
// 一致しか見られず、実際に評価できるかは分からない。集計を間違えると
// 「iOS だけ全滅している」を見逃すことになるため、実DBで確かめる。
func TestIntegrationPushDeliveryHealth(t *testing.T) {
	db := setupIntegrationDB(t, "push_deliveries", "push_subscriptions")
	r := NewPushDelivery(db)
	subscriptionRepository := NewPushSubscription(db)

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	now := time.Now().Local().Truncate(time.Microsecond)

	// platform ごとに購読を作る。ios は全滅、android は一部失敗という状況を作る
	newSubscription := func(t *testing.T, id string, endpoint string, platform string) {
		t.Helper()

		require.NoError(t, subscriptionRepository.Upsert(
			context.Background(),
			entity.NewPushSubscription(id, now, uid, endpoint, "p256dh", "auth", platform),
		))
	}

	newDelivery := func(t *testing.T, id string, subscriptionId string, status string, statusCode int, createdAt time.Time) {
		t.Helper()

		require.NoError(t, r.Save(
			context.Background(),
			entity.NewPushDelivery(id, createdAt, uid, subscriptionId, "notification-1", "weekly_report", status, statusCode),
		))
	}

	newSubscription(t, "01HD7Y3K8D6FDHMHTZ2GT41S01", "https://web.push.apple.com/ios-1", entity.PushPlatformIOSPWA)
	newSubscription(t, "01HD7Y3K8D6FDHMHTZ2GT41S02", "https://fcm.googleapis.com/fcm/send/android-1", entity.PushPlatformAndroid)

	// ios: 3件すべて 403 で失敗
	newDelivery(t, "01HD7Y3K8D6FDHMHTZ2GT41D01", "01HD7Y3K8D6FDHMHTZ2GT41S01", entity.PushDeliveryStatusFailed, 403, now)
	newDelivery(t, "01HD7Y3K8D6FDHMHTZ2GT41D02", "01HD7Y3K8D6FDHMHTZ2GT41S01", entity.PushDeliveryStatusFailed, 403, now)
	newDelivery(t, "01HD7Y3K8D6FDHMHTZ2GT41D03", "01HD7Y3K8D6FDHMHTZ2GT41S01", entity.PushDeliveryStatusExpired, 410, now)
	// android: 3件中2件成功
	newDelivery(t, "01HD7Y3K8D6FDHMHTZ2GT41D04", "01HD7Y3K8D6FDHMHTZ2GT41S02", entity.PushDeliveryStatusSent, 201, now)
	newDelivery(t, "01HD7Y3K8D6FDHMHTZ2GT41D05", "01HD7Y3K8D6FDHMHTZ2GT41S02", entity.PushDeliveryStatusSent, 201, now)
	newDelivery(t, "01HD7Y3K8D6FDHMHTZ2GT41D06", "01HD7Y3K8D6FDHMHTZ2GT41S02", entity.PushDeliveryStatusFailed, 410, now)
	// 期間外。集計に混ざってはいけない
	newDelivery(t, "01HD7Y3K8D6FDHMHTZ2GT41D07", "01HD7Y3K8D6FDHMHTZ2GT41S02", entity.PushDeliveryStatusSent, 201, now.AddDate(0, 0, -30))
	// ホールドアウト(実験のためにあえて送らなかった)。配達を試みていないので集計に混ざってはいけない
	newDelivery(t, "01HD7Y3K8D6FDHMHTZ2GT41D08", "01HD7Y3K8D6FDHMHTZ2GT41S02", entity.PushDeliveryStatusHoldout, 0, now)
	newDelivery(t, "01HD7Y3K8D6FDHMHTZ2GT41D09", "01HD7Y3K8D6FDHMHTZ2GT41S02", entity.PushDeliveryStatusHoldout, 0, now)
	// desktop: ホールドアウトしか無い。配達を試みていない platform は結果に出ない
	newSubscription(t, "01HD7Y3K8D6FDHMHTZ2GT41S03", "https://updates.push.services.mozilla.com/desktop-1", entity.PushPlatformDesktop)
	newDelivery(t, "01HD7Y3K8D6FDHMHTZ2GT41D10", "01HD7Y3K8D6FDHMHTZ2GT41S03", entity.PushDeliveryStatusHoldout, 0, now)

	t.Run("正常系_platform別に成功数と最多の失敗コードを集計する", func(t *testing.T) {
		stats, err := r.AggregateHealthByPlatformSince(context.Background(), now.AddDate(0, 0, -7))
		require.NoError(t, err)

		byPlatform := map[string]*entity.PushHealthStat{}
		for _, stat := range stats {
			byPlatform[stat.Platform] = stat
		}

		ios := byPlatform[entity.PushPlatformIOSPWA]
		require.NotNil(t, ios)
		require.Equal(t, 3, ios.Total)
		require.Equal(t, 0, ios.Sent)
		require.Equal(t, 403, ios.TopFailureStatusCode) // 403 が2件で最多
		require.Zero(t, ios.SuccessRate())

		// 期間内に成功が無ければ最後の成功はゼロ値。直した直後に「まだ配信が走っていない」
		// ことを見分けるため、最後の配達は成功失敗によらず入る
		require.False(t, ios.LastAttemptAt.IsZero())
		require.True(t, ios.LastSentAt.IsZero())

		android := byPlatform[entity.PushPlatformAndroid]
		require.NotNil(t, android)
		require.Equal(t, 3, android.Total) // 30日前の1件とホールドアウト2件は入らない
		require.Equal(t, 2, android.Sent)
		require.Equal(t, 410, android.TopFailureStatusCode)
		require.False(t, android.LastSentAt.IsZero())

		require.NotContains(t, byPlatform, entity.PushPlatformDesktop)
	})

	t.Run("正常系_期間内に配達が無ければ空で返る", func(t *testing.T) {
		stats, err := r.AggregateHealthByPlatformSince(context.Background(), now.AddDate(0, 0, 1))

		require.NoError(t, err)
		require.Empty(t, stats)
	})
}

// デッキの戦績をバージョン(デッキコード)ごとに分けて集計できること。
// 他人の記録・集計対象外の記録・除外した不戦が混ざらず、バージョン未指定の対戦は
// 件数だけに回ることを実DBのスキーマで確認する。
func TestIntegrationDeckCodeUsageStat(t *testing.T) {
	db := setupIntegrationDB(t, "games", "matches", "records", "decks")

	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	const otherUid = "KBp7roRDZobZg1t0OPzFR1kvLeO2"
	const deckId = "deck-version-stat"

	now := time.Now().Local().Truncate(time.Microsecond)
	eventDate := time.Date(2026, 9, 15, 0, 0, 0, 0, time.Local)

	require.NoError(t, db.Create(&model.Deck{
		ID: deckId, CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "テストデッキ",
	}).Error)

	createRecord := func(recordId string, userId string, deckCodeId string, ignoreStats bool) {
		t.Helper()

		require.NoError(t, db.Create(&model.Record{
			ID: recordId, CreatedAt: now, UpdatedAt: now, UserId: userId, DeckId: deckId,
			DeckCodeId: deckCodeId, EventDate: eventDate, RegulationId: entity.RegulationIdStandard,
			IgnoreStatsFlg: ignoreStats,
		}).Error)
	}
	createMatch := func(matchId string, recordId string, userId string, victory bool, draw bool, defaultVictory bool) {
		t.Helper()

		require.NoError(t, db.Create(&model.Match{
			ID: matchId, CreatedAt: now, UpdatedAt: now, RecordId: recordId, UserId: userId,
			DeckId: deckId, VictoryFlg: victory, DrawFlg: draw, DefaultVictoryFlg: defaultVictory,
			// 引き分けは BO3 にしか無い(matches_draw_bo3_chk)
			BO3Flg: draw,
		}).Error)
	}

	// v1: 1勝1敗、v2: 1勝1分 + 不戦勝1
	createRecord("rec-v1", uid, "deckcode-v1", false)
	createMatch("mat-v1-1", "rec-v1", uid, true, false, false)
	createMatch("mat-v1-2", "rec-v1", uid, false, false, false)
	createRecord("rec-v2", uid, "deckcode-v2", false)
	createMatch("mat-v2-1", "rec-v2", uid, true, false, false)
	createMatch("mat-v2-2", "rec-v2", uid, false, true, false)
	createMatch("mat-v2-3", "rec-v2", uid, true, false, true)
	// バージョン未指定の記録
	createRecord("rec-none", uid, "", false)
	createMatch("mat-none-1", "rec-none", uid, true, false, false)
	// 集計対象外の記録・他人の記録(同じデッキIDを名乗っていても数えない)
	createRecord("rec-ignored", uid, "deckcode-v1", true)
	createMatch("mat-ignored-1", "rec-ignored", uid, true, false, false)
	createRecord("rec-other", otherUid, "deckcode-v1", false)
	createMatch("mat-other-1", "rec-other", otherUid, true, false, false)

	stat, err := NewDeckUsageStat(db).FindDeckCodeUsageStat(context.Background(), uid, deckId, true)
	require.NoError(t, err)

	require.Equal(t, 1, stat.UnassignedCount)

	byId := map[string]*entity.DeckCodeUsage{}
	for _, dc := range stat.DeckCodes {
		byId[dc.DeckCodeId] = dc
	}
	require.Len(t, byId, 2)

	require.Equal(t, 2, byId["deckcode-v1"].Count)
	require.Equal(t, 1, byId["deckcode-v1"].Wins)
	require.Equal(t, 1, byId["deckcode-v1"].Losses)

	// 不戦勝は外れ、引き分けは負けに数えない
	require.Equal(t, 2, byId["deckcode-v2"].Count)
	require.Equal(t, 1, byId["deckcode-v2"].Wins)
	require.Equal(t, 0, byId["deckcode-v2"].Losses)
	require.Equal(t, 1, byId["deckcode-v2"].Draws)
	require.InDelta(t, 1.0, byId["deckcode-v2"].WinRate, 1e-9)
}

// 環境バッジのリアルタイムの付与は「無ければ入れる」。2回目は何も変えずに false を返し、
// 先に入った行(とその通知の参照)を上書きしない。
func TestIntegrationUserEnvironmentBadgeCreateIfAbsent(t *testing.T) {
	db := setupIntegrationDB(t, "user_environment_badges")
	r := NewUserEnvironmentBadge(db)
	ctx := context.Background()

	first := time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC)
	second := time.Date(2026, 9, 21, 0, 0, 0, 0, time.UTC)

	created, err := r.CreateIfAbsent(ctx, entity.NewUserEnvironmentBadge("uid-ceb", "m6a", "rec-1", "ntf-1", first, first))
	require.NoError(t, err)
	require.True(t, created)

	created, err = r.CreateIfAbsent(ctx, entity.NewUserEnvironmentBadge("uid-ceb", "m6a", "rec-2", "ntf-2", second, second))
	require.NoError(t, err)
	require.False(t, created)

	var row model.UserEnvironmentBadge
	require.NoError(t, db.Where("user_id = ? AND environment_id = ?", "uid-ceb", "m6a").First(&row).Error)
	require.Equal(t, "ntf-1", row.NotificationId, "先に入った行の通知の参照が残る")
	require.Equal(t, "rec-1", row.RecordId)
}

// 自由形式イベントを持ち主以外に見せてよいのは、論理削除されていない公開記録から参照されて
// いるときだけ。非公開の記録・消した記録からの参照は数えない。
func TestIntegrationUnofficialEventIsReferencedByPublicRecord(t *testing.T) {
	db := setupIntegrationDB(t, "records", "unofficial_events")
	r := NewUnofficialEvent(db)
	ctx := context.Background()

	now := time.Now().Local().Truncate(time.Microsecond)
	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	for _, id := range []string{"ue-public", "ue-private", "ue-deleted", "ue-unused"} {
		require.NoError(t, db.Create(&model.UnofficialEvent{ID: id, CreatedAt: now, UpdatedAt: now, UserId: uid, Title: id, Date: now}).Error)
	}
	require.NoError(t, db.Create(&model.Record{ID: "rec-public", CreatedAt: now, UpdatedAt: now, UserId: uid, EventDate: now, UnofficialEventId: "ue-public", PrivateFlg: false}).Error)
	require.NoError(t, db.Create(&model.Record{ID: "rec-private", CreatedAt: now, UpdatedAt: now, UserId: uid, EventDate: now, UnofficialEventId: "ue-private", PrivateFlg: true}).Error)
	require.NoError(t, db.Create(&model.Record{ID: "rec-deleted", CreatedAt: now, UpdatedAt: now, UserId: uid, EventDate: now, UnofficialEventId: "ue-deleted", PrivateFlg: false}).Error)
	require.NoError(t, db.Where("id = ?", "rec-deleted").Delete(&model.Record{}).Error)

	for id, want := range map[string]bool{
		"ue-public":  true,
		"ue-private": false,
		"ue-deleted": false,
		"ue-unused":  false,
	} {
		got, err := r.IsReferencedByPublicRecord(ctx, id)
		require.NoError(t, err)
		require.Equal(t, want, got, id)
	}
}

func TestIntegrationMcpDeckRepository(t *testing.T) {
	db := setupIntegrationDB(
		t, "deck_code_pokemon_sprites", "deck_pokemon_sprites", "deck_code_tags", "deck_tags",
		"record_tags", "matches", "records", "tags", "deck_codes", "decks",
	)

	const (
		uid      = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		otherUid = "CeQ0Oa9g9uRThL11lj4l45VAg8p1"
	)

	ctx := context.Background()
	r := NewMcpDeck(db)

	now := time.Now().Local().Truncate(time.Microsecond)
	at := func(month time.Month, day int, hour int, minute int) time.Time {
		return time.Date(2026, month, day, hour, minute, 0, 0, time.Local)
	}
	deleted := gorm.DeletedAt{Time: now, Valid: true}
	archived := sql.NullTime{Time: now, Valid: true}

	require.NoError(t, db.Exec(
		`INSERT INTO pokemon_sprites (id, name) VALUES ('0006', 'リザードン'), ('0025', 'ピカチュウ'), ('0150', 'ミュウツー')
		 ON CONFLICT (id) DO NOTHING`,
	).Error)

	// 本人のデッキ。並びは ID の降順なので、期待する順は d5, d4, d2(アーカイブ済み), d1。
	// d1 は日本時間の 0 時台に作ったもの(UTC へ直すと前日になる)
	require.NoError(t, db.Create(&model.Deck{ID: "deck-d1", CreatedAt: at(10, 2, 0, 30), UpdatedAt: now, UserId: uid, Name: "リザードン"}).Error)
	require.NoError(t, db.Create(&model.Deck{ID: "deck-d2", CreatedAt: at(10, 10, 12, 0), UpdatedAt: now, ArchivedAt: archived, UserId: uid, Name: "前の環境のデッキ"}).Error)
	require.NoError(t, db.Create(&model.Deck{ID: "deck-d3", CreatedAt: at(10, 20, 12, 0), UpdatedAt: now, DeletedAt: deleted, UserId: uid, Name: "消したデッキ"}).Error)
	require.NoError(t, db.Create(&model.Deck{ID: "deck-d4", CreatedAt: at(11, 1, 23, 30), UpdatedAt: now, UserId: uid, Name: "コードの無いデッキ"}).Error)
	require.NoError(t, db.Create(&model.Deck{ID: "deck-d5", CreatedAt: at(12, 1, 12, 0), UpdatedAt: now, UserId: uid, Name: "何も付いていないデッキ"}).Error)
	// 他人のデッキ。本人のどのデッキより新しい ID にして、紛れ込めば先頭に出るようにする
	require.NoError(t, db.Create(&model.Deck{ID: "deck-d9", CreatedAt: at(12, 5, 12, 0), UpdatedAt: now, UserId: otherUid, Name: "他人のデッキ"}).Error)

	// d1 のバージョン: 古いもの・新しいもの・消したもの・他人が足したもの(保存時の検証が入る前を想定)。
	// 消したものと他人のものは、本人の最新(dc-d1b)より新しい日時にしてある
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-d1a", CreatedAt: at(10, 2, 0, 30), UpdatedAt: now, UserId: uid, DeckId: "deck-d1", Code: "aaaaaa-aaaaaa-aaaaaa", Memo: "最初の形"}).Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-d1b", CreatedAt: at(11, 15, 0, 10), UpdatedAt: now, UserId: uid, DeckId: "deck-d1", Code: "bbbbbb-bbbbbb-bbbbbb", Memo: "ボスの指令を3枚に"}).Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-d1c", CreatedAt: at(11, 20, 12, 0), UpdatedAt: now, DeletedAt: deleted, UserId: uid, DeckId: "deck-d1", Code: "cccccc-cccccc-cccccc", Memo: "消したバージョン"}).Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-d1x", CreatedAt: at(11, 25, 12, 0), UpdatedAt: now, UserId: otherUid, DeckId: "deck-d1", Code: "xxxxxx-xxxxxx-xxxxxx", Memo: "他人が書いたメモ"}).Error)
	// d4 のバージョンはコードもメモも NULL
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-d4a", CreatedAt: at(11, 1, 23, 30), UpdatedAt: now, UserId: uid, DeckId: "deck-d4"}).Error)
	require.NoError(t, db.Exec("UPDATE deck_codes SET code = NULL, memo = NULL WHERE id = 'dc-d4a'").Error)
	require.NoError(t, db.Create(&model.DeckCode{ID: "dc-d9a", CreatedAt: at(12, 5, 12, 0), UpdatedAt: now, UserId: otherUid, DeckId: "deck-d9", Code: "yyyyyy-yyyyyy-yyyyyy"}).Error)

	require.NoError(t, db.Create(&model.Tag{ID: "dtag-1", CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "大会用"}).Error)
	require.NoError(t, db.Create(&model.Tag{ID: "dtag-2", CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "調整中"}).Error)
	require.NoError(t, db.Create(&model.Tag{ID: "dtag-del", CreatedAt: now, UpdatedAt: now, DeletedAt: deleted, UserId: uid, Name: "消したタグ"}).Error)
	require.NoError(t, db.Create(&model.Tag{ID: "dtag-other", CreatedAt: now, UpdatedAt: now, UserId: otherUid, Name: "他人のタグ"}).Error)
	require.NoError(t, db.Create(&model.Tag{ID: "dtag-preset", CreatedAt: now, UpdatedAt: now, Name: "ACE SPEC", PresetFlg: true, PresetCategory: entity.TagPresetCategoryAceSpec}).Error)

	// 付与した順は dtag-2, dtag-1。消したタグと他人のタグは返さず、プリセットは返す
	require.NoError(t, db.Exec(
		`INSERT INTO deck_tags (deck_id, tag_id, position) VALUES
			('deck-d1', 'dtag-2', 1), ('deck-d1', 'dtag-1', 2), ('deck-d1', 'dtag-del', 3),
			('deck-d1', 'dtag-other', 4), ('deck-d1', 'dtag-preset', 5), ('deck-d9', 'dtag-1', 1)`,
	).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO deck_code_tags (deck_code_id, tag_id, position) VALUES
			('dc-d1b', 'dtag-1', 1), ('dc-d1b', 'dtag-other', 2), ('dc-d1a', 'dtag-preset', 1), ('dc-d1x', 'dtag-2', 1)`,
	).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO deck_pokemon_sprites (deck_id, position, pokemon_sprite_id) VALUES
			('deck-d1', 2, '0025'), ('deck-d1', 1, '0006'), ('deck-d2', 1, '0150'), ('deck-d9', 1, '0150')`,
	).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO deck_code_pokemon_sprites (deck_code_id, position, pokemon_sprite_id) VALUES
			('dc-d1b', 1, '0006'), ('dc-d1b', 2, '0150'), ('dc-d1x', 1, '0025')`,
	).Error)

	ids := func(decks []*entity.McpDeck) []string {
		ret := make([]string, 0, len(decks))
		for _, deck := range decks {
			ret = append(ret, deck.ID)
		}
		return ret
	}
	find := func(userId string, filter entity.McpDeckFilter) []*entity.McpDeck {
		t.Helper()
		decks, err := r.FindByUserId(ctx, userId, &filter)
		require.NoError(t, err)
		return decks
	}

	t.Run("正常系_本人のデッキだけを新しい順に返しアーカイブ済みは指定したときだけ含める", func(t *testing.T) {
		// 消したデッキ(d3)と他人のデッキ(d9)は、どちらの指定でも出ない
		require.Equal(t, []string{"deck-d5", "deck-d4", "deck-d1"}, ids(find(uid, entity.McpDeckFilter{Limit: 50})))
		require.Equal(t, []string{"deck-d5", "deck-d4", "deck-d2", "deck-d1"}, ids(find(uid, entity.McpDeckFilter{IncludeArchived: true, Limit: 50})))
		require.Equal(t, []string{"deck-d9"}, ids(find(otherUid, entity.McpDeckFilter{IncludeArchived: true, Limit: 50})))
		require.Empty(t, find("nobody", entity.McpDeckFilter{IncludeArchived: true, Limit: 50}))
	})

	t.Run("正常系_作成日は日本時間の暦日で最新のコードとタグとスプライトが付く", func(t *testing.T) {
		decks := find(uid, entity.McpDeckFilter{IncludeArchived: true, Limit: 50})

		d5, d4, d2, d1 := decks[0], decks[1], decks[2], decks[3]

		require.Equal(t, &entity.McpDeck{
			ID: "deck-d1", Name: "リザードン",
			// 日本時間の 10/2 0:30 に作ったデッキ。UTC へ直して 10/1 にならないこと
			CreatedOn: "2026-10-02",
			// 本人が作った・消していないバージョンの中でいちばん新しいもの。消したもの(dc-d1c)と
			// 他人が足したもの(dc-d1x)のほうが新しいが、選ばない
			LatestDeckCode:   "bbbbbb-bbbbbb-bbbbbb",
			Tags:             []string{"調整中", "大会用", "ACE SPEC"},
			PokemonSpriteIds: []string{"0006", "0025"},
			PokemonNames:     []string{},
		}, d1)

		require.True(t, d2.Archived)
		require.Equal(t, []string{"0150"}, d2.PokemonSpriteIds)

		// 23:30 に作ったデッキは翌日にならない。コードが NULL のバージョンしか無ければ空文字
		require.Equal(t, "2026-11-01", d4.CreatedOn)
		require.Empty(t, d4.LatestDeckCode)

		require.False(t, d5.Archived)
		require.Empty(t, d5.LatestDeckCode)
		require.Equal(t, []string{}, d5.Tags)
		require.Equal(t, []string{}, d5.PokemonSpriteIds)
	})

	t.Run("正常系_続きの位置を辿ると全件が重複も欠けもなく同じ順で揃う", func(t *testing.T) {
		want := []string{"deck-d5", "deck-d4", "deck-d2", "deck-d1"}

		for limit := 1; limit <= 5; limit++ {
			got := []string{}
			cursor := ""

			for page := 0; page < 10; page++ {
				decks := find(uid, entity.McpDeckFilter{IncludeArchived: true, Limit: limit, Cursor: cursor})
				if len(decks) == 0 {
					break
				}

				got = append(got, ids(decks)...)
				cursor = decks[len(decks)-1].ID
			}

			require.Equal(t, want, got, "limit=%d", limit)
		}
	})

	t.Run("正常系_FindByIdAndUserIdは本人の消していないデッキだけを返す", func(t *testing.T) {
		got, err := r.FindByIdAndUserId(ctx, "deck-d1", uid)
		require.NoError(t, err)
		require.Equal(t, "リザードン", got.Name)
		require.Equal(t, "bbbbbb-bbbbbb-bbbbbb", got.LatestDeckCode)
		require.Equal(t, []string{"調整中", "大会用", "ACE SPEC"}, got.Tags)

		// アーカイブ済みは返す
		got, err = r.FindByIdAndUserId(ctx, "deck-d2", uid)
		require.NoError(t, err)
		require.True(t, got.Archived)

		for name, args := range map[string][2]string{
			"他人のデッキ":       {"deck-d9", uid},
			"他人から見た本人のデッキ": {"deck-d1", otherUid},
			"消したデッキ":       {"deck-d3", uid},
			"存在しないデッキ":     {"deck-none", uid},
		} {
			_, err := r.FindByIdAndUserId(ctx, args[0], args[1])
			require.ErrorIs(t, err, apperror.ErrRecordNotFound, name)
		}
	})

	t.Run("正常系_バージョンは本人が作った消していないものだけを新しい順に返す", func(t *testing.T) {
		got, err := r.FindVersionsByDeckIdAndUserId(ctx, "deck-d1", uid)

		require.NoError(t, err)
		require.Equal(t, []*entity.McpDeckVersion{
			{
				// 日本時間の 11/15 0:10 に作ったバージョン
				ID: "dc-d1b", CreatedOn: "2026-11-15", DeckCode: "bbbbbb-bbbbbb-bbbbbb", Memo: "ボスの指令を3枚に",
				Tags: []string{"大会用"}, PokemonSpriteIds: []string{"0006", "0150"}, PokemonNames: []string{},
			},
			{
				ID: "dc-d1a", CreatedOn: "2026-10-02", DeckCode: "aaaaaa-aaaaaa-aaaaaa", Memo: "最初の形",
				Tags: []string{"ACE SPEC"}, PokemonSpriteIds: []string{}, PokemonNames: []string{},
			},
		}, got)

		// コードもメモも NULL のバージョンは空文字
		got, err = r.FindVersionsByDeckIdAndUserId(ctx, "deck-d4", uid)
		require.NoError(t, err)
		require.Len(t, got, 1)
		require.Empty(t, got[0].DeckCode)
		require.Empty(t, got[0].Memo)

		// バージョンの無いデッキ、他人のデッキは空
		got, err = r.FindVersionsByDeckIdAndUserId(ctx, "deck-d5", uid)
		require.NoError(t, err)
		require.Empty(t, got)
		got, err = r.FindVersionsByDeckIdAndUserId(ctx, "deck-d9", uid)
		require.NoError(t, err)
		require.Empty(t, got)
	})

	t.Run("正常系_デッキ名は本人の消していないデッキのぶんだけ返す", func(t *testing.T) {
		got, err := r.FindNamesByIdsAndUserId(ctx, []string{"deck-d1", "deck-d2", "deck-d3", "deck-d9", "deck-none"}, uid)

		require.NoError(t, err)
		require.Equal(t, map[string]string{"deck-d1": "リザードン", "deck-d2": "前の環境のデッキ"}, got)
	})

	// データを足すので、最後に置く
	t.Run("正常系_バージョンは新しい順に上限の数までを返しメモは上限より1文字多いところまでしか読まない", func(t *testing.T) {
		// 1つのデッキに作れるバージョンの数に上限は無い
		require.NoError(t, db.Create(&model.Deck{ID: "deck-many", CreatedAt: now, UpdatedAt: now, UserId: uid, Name: "作り込んだデッキ"}).Error)
		require.NoError(t, db.Exec(
			`INSERT INTO deck_codes (id, created_at, updated_at, user_id, deck_id, memo)
			 SELECT 'dc-many-' || lpad(i::text, 3, '0'), timestamp '2026-01-01 12:00:00' + i * interval '1 day', now(), ?, 'deck-many', ?
			 FROM generate_series(1, ?) AS i`,
			uid, strings.Repeat("あ", 10000), entity.McpDeckVersionsMaxCount+2,
		).Error)

		got, err := r.FindVersionsByDeckIdAndUserId(ctx, "deck-many", uid)

		require.NoError(t, err)
		require.Len(t, got, entity.McpDeckVersionsMaxCount)
		// 新しい順。古い 2 つ(001・002)が外れる
		require.Equal(t, fmt.Sprintf("dc-many-%03d", entity.McpDeckVersionsMaxCount+2), got[0].ID)
		require.Equal(t, "dc-many-003", got[len(got)-1].ID)
		for _, version := range got {
			require.Equal(t, strings.Repeat("あ", entity.McpDeckVersionMemoMaxLength+1), version.Memo, version.ID)
		}
	})
}

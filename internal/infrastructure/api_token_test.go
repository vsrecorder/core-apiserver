package infrastructure

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

var apiTokenColumns = []string{
	"id", "created_at", "updated_at", "revoked_at", "user_id", "name", "token_hash", "token_hint", "expires_at", "last_used_at",
}

func TestApiTokenInfrastructure(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	id := "01HD7Y3K8D6FDHMHTZ2GT41TN2"
	hash := entity.HashApiToken("vsr_pat_test")
	createdAt := time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local)
	expiresAt := createdAt.Add(90 * 24 * time.Hour)

	t.Run("Create", func(t *testing.T) {
		t.Run("正常系_ハッシュと末尾だけを保存し失効と最終利用は空で作る", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			mock.ExpectBegin()
			mock.ExpectExec(`INSERT INTO "api_tokens"`).
				WithArgs(id, createdAt, AnyTime{}, nil, uid, "Muse", hash, "test", expiresAt, nil).
				WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()

			token := entity.NewApiToken(id, createdAt, uid, "Muse", hash, "test", expiresAt)

			require.NoError(t, r.Create(context.Background(), token))
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_保存エラーをそのまま返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			mock.ExpectBegin()
			mock.ExpectExec(`INSERT INTO "api_tokens"`).WillReturnError(sql.ErrConnDone)
			mock.ExpectRollback()

			token := entity.NewApiToken(id, createdAt, uid, "Muse", hash, "test", expiresAt)

			require.ErrorIs(t, r.Create(context.Background(), token), sql.ErrConnDone)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	})

	t.Run("LockByUserId", func(t *testing.T) {
		t.Run("正常系_機能ごとに分けたキーでトランザクション単位のロックを取る", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			// キーに接頭辞を付け、同じ uid を使う他の機能のロックと待ち合わないようにする
			mock.ExpectExec(`SELECT pg_advisory_xact_lock\(hashtext\(\$1\)\)`).
				WithArgs("api_tokens:" + uid).
				WillReturnResult(sqlmock.NewResult(0, 0))

			require.NoError(t, r.LockByUserId(context.Background(), uid))
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_ロックの取得エラーをそのまま返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			mock.ExpectExec(`SELECT pg_advisory_xact_lock`).WillReturnError(sql.ErrConnDone)

			require.ErrorIs(t, r.LockByUserId(context.Background(), uid), sql.ErrConnDone)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	})

	t.Run("FindByUserId", func(t *testing.T) {
		t.Run("正常系_失効していないトークンを作成順に返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			lastUsedAt := createdAt.Add(time.Hour)
			rows := sqlmock.NewRows(apiTokenColumns).
				AddRow(id, createdAt, createdAt, nil, uid, "Muse", hash, "test", expiresAt, lastUsedAt).
				AddRow("01HD7Y3K8D6FDHMHTZ2GT41TN3", createdAt, createdAt, nil, uid, "未使用", hash, "abcd", expiresAt, nil)

			mock.ExpectQuery(`SELECT \* FROM "api_tokens" WHERE user_id = \$1 AND revoked_at IS NULL ORDER BY created_at ASC`).
				WithArgs(uid).
				WillReturnRows(rows)

			got, err := r.FindByUserId(context.Background(), uid)

			require.NoError(t, err)
			require.Len(t, got, 2)
			require.Equal(t, id, got[0].ID)
			require.Equal(t, uid, got[0].UserId)
			require.Equal(t, "Muse", got[0].Name)
			require.Equal(t, hash, got[0].TokenHash)
			require.Equal(t, "test", got[0].TokenHint)
			require.Equal(t, expiresAt, got[0].ExpiresAt)
			require.False(t, got[0].IsRevoked())
			require.Equal(t, lastUsedAt, got[0].LastUsedAt)
			// 一度も使われていないものはゼロ値のまま
			require.True(t, got[1].LastUsedAt.IsZero())
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("正常系_1本も無ければ空のスライスを返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			mock.ExpectQuery(`SELECT \* FROM "api_tokens"`).
				WithArgs(uid).
				WillReturnRows(sqlmock.NewRows(apiTokenColumns))

			got, err := r.FindByUserId(context.Background(), uid)

			require.NoError(t, err)
			require.NotNil(t, got)
			require.Empty(t, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_取得エラーをそのまま返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			mock.ExpectQuery(`SELECT \* FROM "api_tokens"`).WillReturnError(sql.ErrConnDone)

			_, err := r.FindByUserId(context.Background(), uid)

			require.ErrorIs(t, err, sql.ErrConnDone)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	})

	t.Run("FindByTokenHash", func(t *testing.T) {
		t.Run("正常系_ハッシュの一致する行を失効済みも含めて返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			revokedAt := createdAt.Add(time.Hour)
			rows := sqlmock.NewRows(apiTokenColumns).
				AddRow(id, createdAt, createdAt, revokedAt, uid, "Muse", hash, "test", expiresAt, nil)

			// 条件はハッシュだけ(revoked_at を条件に入れない)。使えるかどうかは呼び出し側が判断する
			mock.ExpectQuery(`SELECT \* FROM "api_tokens" WHERE token_hash = \$1 ORDER BY "api_tokens"."id" LIMIT \$2`).
				WithArgs(hash, 1).
				WillReturnRows(rows)

			got, err := r.FindByTokenHash(context.Background(), hash)

			require.NoError(t, err)
			require.Equal(t, id, got.ID)
			require.Equal(t, uid, got.UserId)
			require.True(t, got.IsRevoked())
			require.Equal(t, revokedAt, got.RevokedAt)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_該当行が無ければ見つからないを返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			mock.ExpectQuery(`SELECT \* FROM "api_tokens"`).
				WithArgs(hash, 1).
				WillReturnRows(sqlmock.NewRows(apiTokenColumns))

			_, err := r.FindByTokenHash(context.Background(), hash)

			require.ErrorIs(t, err, apperror.ErrRecordNotFound)
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_取得エラーは見つからないに化けさせずそのまま返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			mock.ExpectQuery(`SELECT \* FROM "api_tokens"`).WillReturnError(sql.ErrConnDone)

			_, err := r.FindByTokenHash(context.Background(), hash)

			require.ErrorIs(t, err, sql.ErrConnDone)
			require.NotErrorIs(t, err, apperror.ErrRecordNotFound)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	})

	t.Run("TouchLastUsedAt", func(t *testing.T) {
		usedAt := createdAt.Add(2 * time.Hour)
		staleBefore := usedAt.Add(-time.Hour)

		t.Run("正常系_最終利用日時だけを書き更新日時は動かさない", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			// SET が last_used_at だけであること(updated_at を含めない)。
			// 条件に staleBefore を入れるのは、同時に来た要求のうち1つだけが書けば足りるため。
			mock.ExpectBegin()
			mock.ExpectExec(`UPDATE "api_tokens" SET "last_used_at"=\$1 WHERE id = \$2 AND \(last_used_at IS NULL OR last_used_at < \$3\)`).
				WithArgs(usedAt, id, staleBefore).
				WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()

			require.NoError(t, r.TouchLastUsedAt(context.Background(), id, usedAt, staleBefore))
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("正常系_該当行が無くてもエラーにしない", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			mock.ExpectBegin()
			mock.ExpectExec(`UPDATE "api_tokens"`).WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectCommit()

			require.NoError(t, r.TouchLastUsedAt(context.Background(), id, usedAt, staleBefore))
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_更新エラーをそのまま返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			mock.ExpectBegin()
			mock.ExpectExec(`UPDATE "api_tokens"`).WillReturnError(sql.ErrConnDone)
			mock.ExpectRollback()

			require.ErrorIs(t, r.TouchLastUsedAt(context.Background(), id, usedAt, staleBefore), sql.ErrConnDone)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	})

	t.Run("RevokeByUserIdAndId", func(t *testing.T) {
		at := createdAt.Add(time.Hour)

		t.Run("正常系_本人の失効していない行だけを対象にする", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			// user_id を条件から外すと、ID を知っているだけで他人のトークンを止められる
			mock.ExpectBegin()
			mock.ExpectExec(`UPDATE "api_tokens" SET "revoked_at"=\$1,"updated_at"=\$2 WHERE user_id = \$3 AND id = \$4 AND revoked_at IS NULL`).
				WithArgs(at, at, uid, id).
				WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()

			require.NoError(t, r.RevokeByUserIdAndId(context.Background(), uid, id, at))
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("正常系_該当行が無くてもエラーにしない", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			mock.ExpectBegin()
			mock.ExpectExec(`UPDATE "api_tokens"`).
				WithArgs(at, at, uid, id).
				WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectCommit()

			require.NoError(t, r.RevokeByUserIdAndId(context.Background(), uid, id, at))
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_更新エラーをそのまま返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			mock.ExpectBegin()
			mock.ExpectExec(`UPDATE "api_tokens"`).WillReturnError(sql.ErrConnDone)
			mock.ExpectRollback()

			require.ErrorIs(t, r.RevokeByUserIdAndId(context.Background(), uid, id, at), sql.ErrConnDone)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	})

	t.Run("DeleteByUserId", func(t *testing.T) {
		t.Run("正常系_そのユーザの行を物理削除する", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			mock.ExpectBegin()
			mock.ExpectExec(`DELETE FROM "api_tokens" WHERE user_id = \$1`).
				WithArgs(uid).
				WillReturnResult(sqlmock.NewResult(0, 2))
			mock.ExpectCommit()

			require.NoError(t, r.DeleteByUserId(context.Background(), uid))
			require.NoError(t, mock.ExpectationsWereMet())
		})

		t.Run("異常系_削除エラーをそのまま返す", func(t *testing.T) {
			db, mock := setupSqlmockDB(t)
			r := NewApiToken(db)

			mock.ExpectBegin()
			mock.ExpectExec(`DELETE FROM "api_tokens"`).WillReturnError(sql.ErrConnDone)
			mock.ExpectRollback()

			require.ErrorIs(t, r.DeleteByUserId(context.Background(), uid), sql.ErrConnDone)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	})
}

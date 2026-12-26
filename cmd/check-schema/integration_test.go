package main

import (
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// TestIntegrationLoadCatalog は、構造を読む SQL(catalogQueries)を実際の PostgreSQL に流し、
// db/schema.sql を流した DB から期待した形で読めることと、DB を崩したときに差として見つかることを確かめる。
//
// 単体テスト(main_test.go)は比べる処理しか見られない。システムカタログを引く SQL の誤りや、
// 定義の文字列の出方は、実際に流さないと分からない。
func TestIntegrationLoadCatalog(t *testing.T) {
	dsn := os.Getenv("VSRECORDER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("VSRECORDER_TEST_DATABASE_URL が未設定のためスキップ(make integration-test で実行できます)")
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)

	want, err := loadCatalogReadOnly(db)
	require.NoError(t, err)

	find := func(cat *catalog, kind, owner, name string) *object {
		for i := range cat.Objects {
			o := &cat.Objects[i]
			if o.Kind == kind && o.Owner == owner && o.Name == name {
				return o
			}
		}

		return nil
	}

	t.Run("正常系_schema.sqlを流したDBの構造が読める", func(t *testing.T) {
		assert.Positive(t, want.major())

		require.NotNil(t, find(want, kindTable, "", "users"))

		column := find(want, kindColumn, "records", "private_flg")
		require.NotNil(t, column)
		assert.Equal(t, "boolean NOT NULL DEFAULT true", column.Def)

		check := find(want, kindConstraint, "notifications", "notifications_read_at_chk")
		require.NotNil(t, check)
		assert.Equal(t, "CHECK ((is_read = (read_at IS NOT NULL)))", check.Def)

		// 外部キーの参照先は、スキーマ名を付けずに出る(search_path を public にそろえているため)
		fk := find(want, kindConstraint, "matches", "matches_record_id_fkey")
		require.NotNil(t, fk)
		assert.Equal(t, "FOREIGN KEY (record_id) REFERENCES records(id)", fk.Def)

		// CREATE INDEX で作った索引は読む。主キーの索引は制約の側で見るので、索引としては読まない
		assert.NotNil(t, find(want, kindIndex, "decks", "idx_decks_user_id"))
		assert.Nil(t, find(want, kindIndex, "users", "users_pkey"))
		assert.NotNil(t, find(want, kindConstraint, "users", "users_pkey"))
	})

	t.Run("正常系_同じDBどうしなら差は無い", func(t *testing.T) {
		got, err := loadCatalogReadOnly(db)
		require.NoError(t, err)

		assert.Empty(t, compare(want, got))
	})

	t.Run("正常系_DBを崩すと差として見つかる", func(t *testing.T) {
		// 2026-12-26 に開発 DB で実際に見つかった形の差を作って読む。DDL はトランザクションの中で
		// 流し、最後に必ずロールバックする(ほかの統合テストが同じ DB を使うため)。
		errRollback := errors.New("rollback")

		var findings []finding

		err := db.Transaction(func(tx *gorm.DB) error {
			for _, ddl := range []string{
				`DROP TABLE user_acquisitions`,
				`ALTER TABLE notifications DROP CONSTRAINT notifications_read_at_chk`,
				`ALTER TABLE records ALTER COLUMN private_flg DROP NOT NULL, ALTER COLUMN private_flg DROP DEFAULT`,
				`ALTER TABLE deck_tags ALTER COLUMN position SET DEFAULT 0`,
				`ALTER TABLE matches RENAME CONSTRAINT matches_record_id_fkey TO new_matches_record_id_fkey`,
				`DROP INDEX idx_decks_user_id`,
				`CREATE TABLE player_rankings (player_id VARCHAR(10) PRIMARY KEY, nickname VARCHAR(255) NOT NULL)`,
			} {
				if err := tx.Exec(ddl).Error; err != nil {
					return err
				}
			}

			got, err := loadCatalog(tx)
			if err != nil {
				return err
			}

			findings = compare(want, got)

			return errRollback
		})
		require.ErrorIs(t, err, errRollback)

		assert.ElementsMatch(t, []string{
			"テーブル user_acquisitions",
			"制約 notifications: CHECK ((is_read = (read_at IS NOT NULL)))",
			"索引 decks.idx_decks_user_id",
		}, titles(findings, levelMissing))
		assert.ElementsMatch(t, []string{
			"列 records.private_flg",
			"列 deck_tags.position",
		}, titles(findings, levelDifferent))
		assert.Equal(t, []string{"テーブル player_rankings"}, titles(findings, levelExtra))
		assert.Equal(t, []string{"制約の名前 matches: FOREIGN KEY (record_id) REFERENCES records(id)"}, titles(findings, levelNameOnly))

		// ロールバックしたので、元の構造に戻っている
		got, err := loadCatalogReadOnly(db)
		require.NoError(t, err)
		assert.Empty(t, compare(want, got))
	})
}

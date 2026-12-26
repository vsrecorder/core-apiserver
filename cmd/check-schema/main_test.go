package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// table はテーブル1つと、その列を作る(テストの入力を短く書くため)。
func table(name string, columns ...object) []object {
	objects := []object{{Kind: kindTable, Name: name}}
	for i, c := range columns {
		c.Kind = kindColumn
		c.Owner = name
		c.Pos = i + 1
		objects = append(objects, c)
	}

	return objects
}

func col(name, def string) object {
	return object{Name: name, Def: def}
}

func cat(groups ...[]object) *catalog {
	c := &catalog{ServerVersionNum: 130018}
	for _, g := range groups {
		c.Objects = append(c.Objects, g...)
	}

	return c
}

func titles(findings []finding, lv level) []string {
	var out []string
	for _, f := range findings {
		if f.Level == lv {
			out = append(out, f.Title)
		}
	}

	return out
}

func TestCompare(t *testing.T) {
	users := table("users", col("id", "character varying(32) NOT NULL"), col("name", "character varying(63)"))

	t.Run("正常系_同じ構造なら差は無い", func(t *testing.T) {
		assert.Empty(t, compare(cat(users), cat(users)))
	})

	t.Run("正常系_DBに無いテーブルは不足で、その列は報告しない", func(t *testing.T) {
		acquisitions := table("user_acquisitions", col("user_id", "character varying(32) NOT NULL"))
		acquisitions = append(acquisitions,
			object{Kind: kindConstraint, Owner: "user_acquisitions", Name: "user_acquisitions_pkey", Def: "PRIMARY KEY (user_id)"})

		findings := compare(cat(users, acquisitions), cat(users))

		require.Len(t, findings, 1)
		assert.Equal(t, levelMissing, findings[0].Level)
		assert.Equal(t, "テーブル user_acquisitions", findings[0].Title)
	})

	t.Run("正常系_DBにだけあるテーブルと型は余分で、その列は報告しない", func(t *testing.T) {
		teams := table("teams", col("id", "character varying(26) NOT NULL"))
		teams = append(teams, object{Kind: kindType, Name: "team_join_request_status", Def: "ENUM ('pending', 'approved')"})

		findings := compare(cat(users), cat(users, teams))

		assert.Equal(t, []string{"型 team_join_request_status", "テーブル teams"}, titles(findings, levelExtra))
		assert.Len(t, findings, 2)
	})

	t.Run("正常系_列の不足・定義の違い・DBにだけある列", func(t *testing.T) {
		want := table("records",
			col("id", "character varying(26) NOT NULL"),
			col("private_flg", "boolean NOT NULL DEFAULT true"),
			col("regulation_id", "smallint NOT NULL DEFAULT 1"),
		)
		got := table("records",
			col("id", "character varying(26) NOT NULL"),
			col("private_flg", "boolean"),
			col("old_memo", "text"),
		)

		findings := compare(cat(want), cat(got))

		assert.Equal(t, []string{"列 records.regulation_id"}, titles(findings, levelMissing))
		assert.Equal(t, []string{"列 records.private_flg", "列 records.old_memo が DB にだけある"}, titles(findings, levelDifferent))
		// 列の過不足があるときは、並びの違いまでは報告しない
		assert.Empty(t, titles(findings, levelNameOnly))

		for _, f := range findings {
			if f.Title == "列 records.private_flg" {
				assert.Equal(t, []string{
					"schema.sql: boolean NOT NULL DEFAULT true",
					"DB:         boolean",
				}, f.Detail)
			}
		}
	})

	t.Run("正常系_列の顔ぶれが同じで並びだけ違うなら名前だけの違い", func(t *testing.T) {
		want := table("user_streaks", col("user_id", "x"), col("freeze_regen_progress", "y"), col("updated_at", "z"))
		got := table("user_streaks", col("user_id", "x"), col("updated_at", "z"), col("freeze_regen_progress", "y"))

		findings := compare(cat(want), cat(got))

		require.Len(t, findings, 1)
		assert.Equal(t, levelNameOnly, findings[0].Level)
		assert.Equal(t, "列の並び user_streaks", findings[0].Title)
		assert.Equal(t, []string{
			"schema.sql: user_id, freeze_regen_progress, updated_at",
			"DB:         user_id, updated_at, freeze_regen_progress",
		}, findings[0].Detail)
	})

	t.Run("正常系_制約は定義で突き合わせ、名前だけの違いは名前だけの違いにとどめる", func(t *testing.T) {
		matches := table("matches", col("id", "x"))
		fk := "FOREIGN KEY (record_id) REFERENCES records(id)"

		want := cat(matches, []object{{Kind: kindConstraint, Owner: "matches", Name: "matches_record_id_fkey", Def: fk}})
		got := cat(matches, []object{{Kind: kindConstraint, Owner: "matches", Name: "new_matches_record_id_fkey", Def: fk}})

		findings := compare(want, got)

		require.Len(t, findings, 1)
		assert.Equal(t, levelNameOnly, findings[0].Level)
		assert.Equal(t, "制約の名前 matches: "+fk, findings[0].Title)
	})

	t.Run("正常系_制約の不足とDBにだけある制約", func(t *testing.T) {
		notifications := table("notifications", col("id", "x"))
		check := "CHECK ((is_read = (read_at IS NOT NULL)))"

		want := cat(notifications, []object{
			{Kind: kindConstraint, Owner: "notifications", Name: "notifications_pkey", Def: "PRIMARY KEY (id)"},
			{Kind: kindConstraint, Owner: "notifications", Name: "notifications_read_at_chk", Def: check},
		})
		got := cat(notifications, []object{
			{Kind: kindConstraint, Owner: "notifications", Name: "notifications_pkey", Def: "PRIMARY KEY (id)"},
			{Kind: kindConstraint, Owner: "notifications", Name: "old_chk", Def: "CHECK ((id <> ''::text))"},
		})

		findings := compare(want, got)

		assert.Equal(t, []string{"制約 notifications: " + check}, titles(findings, levelMissing))
		assert.Equal(t, []string{"制約 notifications: CHECK ((id <> ''::text)) が DB にだけある"}, titles(findings, levelDifferent))
	})

	t.Run("正常系_同じ定義の制約が2つあるとき、片方だけでは不足になる", func(t *testing.T) {
		tags := table("tags", col("id", "x"))
		def := "CHECK ((id <> ''::text))"

		want := cat(tags, []object{
			{Kind: kindConstraint, Owner: "tags", Name: "chk_a", Def: def},
			{Kind: kindConstraint, Owner: "tags", Name: "chk_b", Def: def},
		})
		got := cat(tags, []object{{Kind: kindConstraint, Owner: "tags", Name: "chk_a", Def: def}})

		findings := compare(want, got)

		require.Len(t, findings, 1)
		assert.Equal(t, levelMissing, findings[0].Level)
		assert.Equal(t, []string{"schema.sql での名前: chk_b"}, findings[0].Detail)
	})

	t.Run("正常系_索引は名前で突き合わせる", func(t *testing.T) {
		decks := table("decks", col("id", "x"))
		index := func(name, def string) object {
			return object{Kind: kindIndex, Owner: "decks", Name: name, Def: def}
		}

		want := cat(decks, []object{
			index("idx_decks_user_id", "CREATE INDEX idx_decks_user_id ON public.decks USING btree (user_id)"),
			index("idx_decks_created_at", "CREATE INDEX idx_decks_created_at ON public.decks USING btree (created_at)"),
		})
		got := cat(decks, []object{
			index("idx_decks_user_id", "CREATE INDEX idx_decks_user_id ON public.decks USING btree (user_id, created_at)"),
			index("idx_decks_old", "CREATE INDEX idx_decks_old ON public.decks USING btree (name)"),
		})

		findings := compare(want, got)

		assert.Equal(t, []string{"索引 decks.idx_decks_created_at"}, titles(findings, levelMissing))
		assert.Equal(t, []string{"索引 decks.idx_decks_user_id", "索引 decks.idx_decks_old が DB にだけある"}, titles(findings, levelDifferent))
	})

	t.Run("正常系_型の中身が違えば相違", func(t *testing.T) {
		want := cat([]object{{Kind: kindType, Name: "status", Def: "ENUM ('a', 'b')"}})
		got := cat([]object{{Kind: kindType, Name: "status", Def: "ENUM ('a')"}})

		findings := compare(want, got)

		require.Len(t, findings, 1)
		assert.Equal(t, levelDifferent, findings[0].Level)
		assert.Equal(t, "型 status", findings[0].Title)
	})

	t.Run("正常系_不足・相違・余分・名前だけの違いの順に返す", func(t *testing.T) {
		want := cat(
			table("a", col("x", "int"), col("y", "int")),
			table("b", col("x", "int")),
			table("c", col("x", "int")),
		)
		got := cat(
			table("a", col("y", "int"), col("x", "int")),
			table("b", col("x", "text")),
			table("z", col("x", "int")),
		)

		var levels []level
		for _, f := range compare(want, got) {
			levels = append(levels, f.Level)
		}

		assert.Equal(t, []level{levelMissing, levelDifferent, levelExtra, levelNameOnly}, levels)
	})
}

func TestIsFailure(t *testing.T) {
	for _, tt := range []struct {
		name   string
		level  level
		strict bool
		want   bool
	}{
		{"不足はいつも失敗", levelMissing, false, true},
		{"相違はいつも失敗", levelDifferent, false, true},
		{"余分は既定では失敗にしない", levelExtra, false, false},
		{"余分は strict なら失敗", levelExtra, true, true},
		{"名前だけの違いは既定では失敗にしない", levelNameOnly, false, false},
		{"名前だけの違いは strict なら失敗", levelNameOnly, true, true},
	} {
		t.Run("正常系_"+tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isFailure(finding{Level: tt.level}, tt.strict))
		})
	}
}

func TestReport(t *testing.T) {
	findings := []finding{
		{Level: levelMissing, Title: "テーブル user_acquisitions"},
		{Level: levelDifferent, Title: "列 records.private_flg", Detail: []string{"schema.sql: boolean NOT NULL", "DB:         boolean"}},
		{Level: levelExtra, Title: "テーブル teams"},
		{Level: levelNameOnly, Title: "列の並び matches"},
	}

	t.Run("正常系_差が無ければOKで失敗にしない", func(t *testing.T) {
		var buf bytes.Buffer

		assert.False(t, report(&buf, nil, false))
		assert.Equal(t, "OK: 差はありません\n", buf.String())
	})

	t.Run("正常系_不足があれば失敗し、名前だけの違いは件数だけ出す", func(t *testing.T) {
		var buf bytes.Buffer

		assert.True(t, report(&buf, findings, false))

		out := buf.String()
		assert.Contains(t, out, "[不足] テーブル user_acquisitions\n")
		assert.Contains(t, out, "[相違] 列 records.private_flg\n         schema.sql: boolean NOT NULL\n         DB:         boolean\n")
		assert.Contains(t, out, "[余分] テーブル teams\n")
		assert.NotContains(t, out, "列の並び matches")
		assert.Contains(t, out, "不足 1 件 / 相違 1 件 / 余分 1 件 / 名前・並び順だけの違い 1 件\n")
		assert.Contains(t, out, "NG: schema.sql と違うところがあります")
	})

	t.Run("正常系_余分と名前だけの違いだけなら、既定では失敗にしない", func(t *testing.T) {
		var buf bytes.Buffer

		assert.False(t, report(&buf, findings[2:], false))
		assert.True(t, strings.HasSuffix(strings.TrimSpace(buf.String()),
			"OK: 直す必要のある差はありません(余分と、名前・並び順だけの違いは -strict を付けたときだけ失敗にします)"))
	})

	t.Run("正常系_strictなら余分と名前だけの違いも表示して失敗にする", func(t *testing.T) {
		var buf bytes.Buffer

		assert.True(t, report(&buf, findings[2:], true))

		out := buf.String()
		assert.Contains(t, out, "[名前] 列の並び matches\n")
		assert.Contains(t, out, "NG: -strict のため")
	})
}

func TestCatalogJSON(t *testing.T) {
	t.Run("正常系_書き出した一覧を読み戻すと同じになる", func(t *testing.T) {
		want := cat(table("users", col("id", "character varying(32) NOT NULL DEFAULT ''::character varying")))

		var buf bytes.Buffer
		require.NoError(t, writeCatalog(&buf, want))
		// 定義の中の記号(<> や &)は、そのままの文字で書き出す
		assert.NotContains(t, buf.String(), `\u00`)

		got, err := readCatalog(&buf)
		require.NoError(t, err)
		assert.Equal(t, want, got)
		assert.Equal(t, 13, got.major())
	})

	t.Run("異常系_版の無いJSONは受け付けない", func(t *testing.T) {
		_, err := readCatalog(strings.NewReader(`{"objects":[]}`))
		assert.ErrorContains(t, err, "server_version_num")
	})

	t.Run("異常系_JSONでなければ受け付けない", func(t *testing.T) {
		_, err := readCatalog(strings.NewReader("not json"))
		assert.Error(t, err)
	})
}

func TestNormalizeDef(t *testing.T) {
	assert.Equal(t, "SELECT id FROM users;", normalizeDef(" SELECT id\n   FROM users;\n"))
	assert.Equal(t, "", normalizeDef(""))
}

func TestParsePublishedPort(t *testing.T) {
	t.Run("正常系_アドレスからポート番号を取り出す", func(t *testing.T) {
		port, err := parsePublishedPort("127.0.0.1:49153\n")
		require.NoError(t, err)
		assert.Equal(t, "49153", port)
	})

	t.Run("正常系_複数行なら最初の行を使う", func(t *testing.T) {
		port, err := parsePublishedPort("127.0.0.1:49153\n[::1]:49154\n")
		require.NoError(t, err)
		assert.Equal(t, "49153", port)
	})

	t.Run("異常系_ポートが読み取れない出力はエラー", func(t *testing.T) {
		for _, out := range []string{"", "127.0.0.1", "127.0.0.1:"} {
			_, err := parsePublishedPort(out)
			assert.Error(t, err, out)
		}
	})
}

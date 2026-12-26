package infrastructure

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRecordKeywordAlternatives(t *testing.T) {
	group := []string{"CL", "チャンピオンズリーグ"}

	for _, tt := range []struct {
		keyword string
		want    []string
	}{
		{"CL", group},
		// 大文字小文字・全角半角は区別しない
		{"cl", group},
		{"ＣＬ", group},
		// 逆向き。ひらがな・半角カタカナでも当たる
		{"チャンピオンズリーグ", group},
		{"ちゃんぴおんずりーぐ", group},
		{"ﾁｬﾝﾋﾟｵﾝｽﾞﾘｰｸﾞ", group},
		// 語全体で比べる(部分一致では言い換えない)
		{"CLE", nil},
		{"チャンピオンズ", nil},
		{"サーナイト", nil},
	} {
		require.Equal(t, tt.want, recordKeywordAlternatives(tt.keyword), tt.keyword)
	}
}

func TestRecordKeywordQuery(t *testing.T) {
	t.Run("語ごとの正規表現をまとめて照合する", func(t *testing.T) {
		condition, args := recordKeywordQuery([]string{"さナ", "50%"})
		require.True(t, strings.HasPrefix(condition, "concat_ws(chr(10), records.memo,"), condition)
		require.True(t, strings.HasSuffix(condition, " ~* ALL (CAST(ARRAY[?, ?] AS text[]))"), condition)
		require.Equal(t, []any{"(?:さ|サ|ｻ)(?:ナ|な|ﾅ)", `(?:5|５)(?:0|０)(?:\%|％)`}, args)
	})

	t.Run("言い換えのある語は、同じものを指す言い方のどれか", func(t *testing.T) {
		_, args := recordKeywordQuery([]string{"cl", "幕張."})
		require.Equal(t, []any{
			"(?:" + keywordPattern("CL") + "|" + keywordPattern("チャンピオンズリーグ") + ")",
			`幕張(?:\.|．)`,
		}, args)
		// 書き方が違うだけの語は、同じ条件になる
		_, same := recordKeywordQuery([]string{"ＣＬ"})
		require.Equal(t, args[0], same[0])
	})

	t.Run("探す先に対戦のアイコンのポケモン名を含める", func(t *testing.T) {
		require.Contains(t, recordKeywordHaystackSQL, "FROM match_pokemon_sprites mps JOIN pokemon_sprites ps ON ps.id = mps.pokemon_sprite_id WHERE mps.match_id = m.id")
		// 探す先は変換しない(translate() は素の照合の約15倍重い)。GORM の「?」も含めない
		require.NotContains(t, recordKeywordHaystackSQL, "translate(")
		require.NotContains(t, recordKeywordHaystackSQL, "?")
		require.NotContains(t, deckKeywordHaystackSQL, "translate(")
		require.NotContains(t, deckKeywordHaystackSQL, "?")
	})
}

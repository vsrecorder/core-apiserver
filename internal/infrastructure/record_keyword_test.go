package infrastructure

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRecordKeywordAlternatives(t *testing.T) {
	for _, tt := range []struct {
		keyword string
		want    []string
	}{
		{"CL", []string{"CL", "チャンピオンズリーグ"}},
		// 大文字小文字・全角半角は区別しない(語そのものも残す)
		{"cl", []string{"cl", "CL", "チャンピオンズリーグ"}},
		{"ＣＬ", []string{"ＣＬ", "CL", "チャンピオンズリーグ"}},
		// 逆向き。ひらがなでも当たる
		{"チャンピオンズリーグ", []string{"チャンピオンズリーグ", "CL"}},
		{"ちゃんぴおんずりーぐ", []string{"ちゃんぴおんずりーぐ", "CL", "チャンピオンズリーグ"}},
		// 語全体で比べる(部分一致では言い換えない)
		{"CLE", nil},
		{"チャンピオンズ", nil},
		{"サーナイト", nil},
	} {
		require.Equal(t, tt.want, recordKeywordAlternatives(tt.keyword), tt.keyword)
	}
}

func TestEscapeKeywordRegexp(t *testing.T) {
	require.Equal(t, `a\.b\*\(c\)\|\\`, escapeKeywordRegexp(`a.b*(c)|\`))
	// 日本語と英数字はそのまま
	require.Equal(t, "サーナイトex2", escapeKeywordRegexp("サーナイトex2"))
	require.Equal(t, `\*\*\*\:x`, escapeKeywordRegexp("***:x"))
}

func TestRecordKeywordQuery(t *testing.T) {
	t.Run("言い換えの無い語だけならILIKEの部分一致", func(t *testing.T) {
		condition, args := recordKeywordQuery([]string{"さーないと", "50%"})
		require.Contains(t, condition, " ILIKE ALL (CAST(ARRAY[?, ?] AS text[]))")
		require.Equal(t, []any{"%サーナイト%", `%50\%%`}, args)
	})

	t.Run("言い換えのある語を含めば語ごとの正規表現", func(t *testing.T) {
		condition, args := recordKeywordQuery([]string{"cl", "幕張.", "さーないと"})
		require.Contains(t, condition, " ~* ALL (CAST(ARRAY[?, ?, ?] AS text[]))")
		require.Equal(t, []any{"(?:cl|CL|チャンピオンズリーグ)", `幕張\.`, "サーナイト"}, args)
	})
}

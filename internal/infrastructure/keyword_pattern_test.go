package infrastructure

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeKeywordWidth(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		// 全角の英数字・記号は半角に
		{"ｅｘ２", "ex2"},
		{"１００％", "100%"},
		// 半角カタカナは全角に。濁点・半濁点は前の文字と合成する
		{"ｶﾞﾌﾞﾘｱｽ", "ガブリアス"},
		{"ﾊﾟｰﾓｯﾄ", "パーモット"},
		{"ｳﾞｨ", "ヴィ"},
		// ほかの文字には触れない(ひらがな・カタカナ・漢字・半角の英数字)
		{"さーないとサーナイト幕張ex", "さーないとサーナイト幕張ex"},
		{"", ""},
	} {
		require.Equal(t, tt.want, normalizeKeywordWidth(tt.in), tt.in)
	}
}

func TestEscapeKeywordRegexp(t *testing.T) {
	require.Equal(t, `a\.b\*\(c\)\|\\`, escapeKeywordRegexp(`a.b*(c)|\`))
	// 日本語と英数字はそのまま
	require.Equal(t, "サーナイトex2", escapeKeywordRegexp("サーナイトex2"))
	require.Equal(t, `\*\*\*\:x`, escapeKeywordRegexp("***:x"))
}

func TestKeywordPattern(t *testing.T) {
	t.Run("1文字ごとに、その文字の書き方を並べる", func(t *testing.T) {
		for _, tt := range []struct{ keyword, want string }{
			// ひらがな・カタカナ・半角カタカナ
			{"さ", "(?:さ|サ|ｻ)"},
			{"サ", "(?:サ|さ|ｻ)"},
			// 濁音・半濁音の半角は2文字
			{"ガ", "(?:ガ|が|ｶﾞ)"},
			{"ぱ", "(?:ぱ|パ|ﾊﾟ)"},
			// 長音・中黒
			{"ー", "(?:ー|ｰ)"},
			{"・", "(?:・|･)"},
			// 英字は全角の大文字・小文字も(半角の大文字・小文字は照合の ~* に任せ、小文字にそろえる)
			{"e", "(?:e|ｅ|Ｅ)"},
			{"E", "(?:e|ｅ|Ｅ)"},
			{"Ｅ", "(?:e|ｅ|Ｅ)"},
			// 数字・記号は全角も。記号はエスケープする
			{"2", "(?:2|２)"},
			{".", `(?:\.|．)`},
			{"%", `(?:\%|％)`},
			{"_", `(?:\_|＿)`},
			{`\`, `(?:\\|＼)`},
			// 書き方が1つだけの文字はそのまま
			{"幕張", "幕張"},
			// 半角の書き方が無いカタカナ
			{"ヶ", "(?:ヶ|ゖ)"},
		} {
			require.Equal(t, tt.want, keywordPattern(tt.keyword), tt.keyword)
		}
	})

	t.Run("書き方が違うだけの語は同じ正規表現になる", func(t *testing.T) {
		require.Equal(t, keywordPattern("ex2"), keywordPattern("ｅｘ２"))
		require.Equal(t, keywordPattern("ex2"), keywordPattern("EX2"))
		require.Equal(t, keywordPattern("ガブリアス"), keywordPattern("ｶﾞﾌﾞﾘｱｽ"))
	})

	// PostgreSQL の正規表現(ARE)とは方言が違うが、ここで使うのは (?:a|b) と \ のエスケープだけで、
	// Go の正規表現でも同じ意味になる。DB を通した確認は統合テスト(TestIntegrationRecordListFilter)にある
	t.Run("どの書き方にも当たり、ほかの語には当たらない", func(t *testing.T) {
		matches := func(keyword, text string) bool {
			return regexp.MustCompile("(?i)" + keywordPattern(keyword)).MatchString(text)
		}

		for _, keyword := range []string{"さーないとex", "サーナイトEX", "ｻｰﾅｲﾄｅｘ", "さーナイトＥｘ"} {
			for _, text := range []string{"サーナイトex", "さーないとEX", "ｻｰﾅｲﾄex", "サーナイトｅｘ", "サーナイトＥＸ", "相手はｻｰﾅｲﾄＥx でした"} {
				require.True(t, matches(keyword, text), keyword+" / "+text)
			}
			require.False(t, matches(keyword, "サーナイト"), keyword)
			require.False(t, matches(keyword, "サーナイト\nex"), keyword)
		}

		require.True(t, matches("ガブリアス", "シロナのｶﾞﾌﾞﾘｱｽ"))
		require.True(t, matches("ｶﾞﾌﾞﾘｱｽ", "シロナのがぶりあす"))
		require.False(t, matches("ガブリアス", "カブリアス"))
		// 記号は文字どおり
		require.True(t, matches("50%", "勝率５０％"))
		require.False(t, matches("50%", "500"))
		require.True(t, matches("a.b", "a．b"))
		require.False(t, matches("a.b", "axb"))
		require.True(t, matches("(仮)", "デッキ（仮）"))
	})

	t.Run("上限の長さの語でも、正規表現は語の長さに比例した大きさに収まる", func(t *testing.T) {
		pattern := keywordPattern(strings.Repeat("ガ", 100))
		require.Less(t, len(pattern), 100*32)
		require.NotContains(t, pattern, "*")
		require.NotContains(t, pattern, "+")
	})
}

func TestKeywordQuery(t *testing.T) {
	condition, args := keywordQuery("haystack", []string{"さ", "幕張"}, nil)
	require.Equal(t, "haystack ~* ALL (CAST(ARRAY[?, ?] AS text[]))", condition)
	require.Equal(t, []any{"(?:さ|サ|ｻ)", "幕張"}, args)

	_, args = keywordQuery("haystack", []string{"a", "幕張"}, func(keyword string) []string {
		if keyword == "a" {
			// 書き方が違うだけの言い方は1つにまとめる
			return []string{"A", "ａ", "幕"}
		}
		return nil
	})
	require.Equal(t, []any{"(?:(?:a|ａ|Ａ)|幕)", "幕張"}, args)
}

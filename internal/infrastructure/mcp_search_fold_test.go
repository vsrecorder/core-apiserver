package infrastructure

import (
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func TestFoldMcpSearchText(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"空白を取り除く", "ドラパルト ex　ノココッチ", "ドラパルトexノココッチ"},
		{"全角の英数字と記号を半角にする", "ドラパルトｅｘ（１００％＿）", "ドラパルトex(100%_)"},
		{"ひらがなをカタカナにする", "さーないと ぁゖ", "サーナイトァヶ"},
		// 大文字と小文字は ILIKE が区別しないので、ここでは寄せない
		{"大文字と小文字はそのまま", "Nのゾロアーク EX", "NノゾロアークEX"},
		// 半角カタカナは濁点が別の文字なので寄せない(1文字ずつの置き換えでは直せない)
		{"半角カタカナはそのまま", "ﾄﾞﾗﾊﾟﾙﾄ", "ﾄﾞﾗﾊﾟﾙﾄ"},
		{"漢字と長音はそのまま", "悪リザードン・事故", "悪リザードン・事故"},
		{"空白だけなら何も残らない", " 　 ", ""},
		{"空文字", "", ""},
	}

	for _, tt := range tests {
		t.Run("正常系_"+tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, foldMcpSearchText(tt.in))
		})
	}
}

// SQL の translate() に渡す変換表が、Go 側の変換(foldMcpSearchText)と同じ結果になること。
// 食い違うと、探す語と探す先が別の形に寄って、当たるはずの対戦が当たらなくなる。
func TestMcpFoldTable(t *testing.T) {
	from, to := []rune(mcpFoldFrom), []rune(mcpFoldTo)

	t.Run("正常系_変換表の1文字ずつがGo側の変換と同じ結果になる", func(t *testing.T) {
		// translate() は、from の i 文字目を to の i 文字目に置き換え、to に相手のいない文字を取り除く。
		require.Greater(t, len(from), len(to))

		for i, r := range from {
			want := ""
			if i < len(to) {
				want = string(to[i])
			}

			require.Equal(t, want, foldMcpSearchText(string(r)), "%q", r)
		}
	})

	t.Run("正常系_取り除くのは半角と全角の空白だけ", func(t *testing.T) {
		require.Equal(t, []rune{' ', '　'}, from[len(to):])
	})

	t.Run("正常系_同じ文字を2回変換の対象にしない", func(t *testing.T) {
		// translate() は from に同じ文字が2回あると最初のものだけを使う。重なりがあれば表の作りの誤り。
		seen := map[rune]struct{}{}
		for _, r := range from {
			_, dup := seen[r]
			require.False(t, dup, "%q", r)
			seen[r] = struct{}{}
		}

		require.Equal(t, utf8.RuneCountInString(mcpFoldFrom), len(seen))
	})
}

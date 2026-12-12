package entity

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseRecordListKeywords(t *testing.T) {
	t.Run("正常系_空白で区切り_空の語と重複を除く", func(t *testing.T) {
		keywords, ok := ParseRecordListKeywords(" サーナイト　幕張  サーナイト\t")
		require.True(t, ok)
		require.Equal(t, []string{"サーナイト", "幕張"}, keywords)
	})

	t.Run("正常系_空なら絞り込まない", func(t *testing.T) {
		keywords, ok := ParseRecordListKeywords("  　 ")
		require.True(t, ok)
		require.Empty(t, keywords)
	})

	t.Run("正常系_上限ちょうどの長さと語数は受け付ける", func(t *testing.T) {
		_, ok := ParseRecordListKeywords(strings.Repeat("あ", RecordListKeywordMaxLength))
		require.True(t, ok)

		keywords, ok := ParseRecordListKeywords("a b c d e")
		require.True(t, ok)
		require.Len(t, keywords, RecordListKeywordMaxWords)
	})

	t.Run("異常系_長すぎる入力は受け付けない", func(t *testing.T) {
		_, ok := ParseRecordListKeywords(strings.Repeat("あ", RecordListKeywordMaxLength+1))
		require.False(t, ok)
	})

	t.Run("異常系_語が多すぎる入力は受け付けない", func(t *testing.T) {
		_, ok := ParseRecordListKeywords("a b c d e f")
		require.False(t, ok)
	})

	t.Run("異常系_NULや不正なUTF-8は受け付けない", func(t *testing.T) {
		// NUL は空白として扱われず語に残り、PostgreSQL が受け付けずに 500 になる
		_, ok := ParseRecordListKeywords("a\x00b")
		require.False(t, ok)

		_, ok = ParseRecordListKeywords("\xff")
		require.False(t, ok)
	})
}

func TestIsValidOfficialEventTypeId(t *testing.T) {
	for _, id := range []uint{1, 2, 3, 4, 6, 7} {
		require.True(t, IsValidOfficialEventTypeId(id), id)
	}
	for _, id := range []uint{0, 5, 8} {
		require.False(t, IsValidOfficialEventTypeId(id), id)
	}
}

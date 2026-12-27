package entity

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestIsValidPlayerId(t *testing.T) {
	for playerId, expected := range map[string]bool{
		"1234567890":       true,
		"0000000001":       true,
		"":                 false,
		"123456789":        false, // 9桁
		"12345678901":      false, // 11桁
		"１２３４５６７８９０":       false, // 全角数字
		"12345abcde":       false,
		"12345-6789":       false,
		" 1234567890":      false,
		"1234567890\n":     false,
		"AbCdEfGh12345678": false, // バトレコのユーザIDの先頭16文字
	} {
		require.Equal(t, expected, IsValidPlayerId(playerId), "%q", playerId)
	}
}

func TestUserPlayerLockedUntil(t *testing.T) {
	createdAt := time.Date(2026, 12, 5, 10, 0, 0, 0, time.Local)

	t.Run("形の合うプレイヤーIDは紐付けから1ヶ月後まで変更できない", func(t *testing.T) {
		userPlayer := NewUserPlayer("id", createdAt, "uid", "1234567890")

		require.Equal(t, time.Date(2027, 1, 5, 10, 0, 0, 0, time.Local), userPlayer.LockedUntil())
	})

	// 形の合わないものはシティリーグ結果と結び付かないので、待たせない
	t.Run("形の合わないプレイヤーIDは登録した時点から変更できる", func(t *testing.T) {
		for _, malformed := range []string{"123456789", "12345678901", "AbCdEfGh12345678", "ab"} {
			userPlayer := NewUserPlayer("id", createdAt, "uid", malformed)

			require.Equal(t, createdAt, userPlayer.LockedUntil(), malformed)
		}
	})
}

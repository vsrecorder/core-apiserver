package usecase

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestYearRange(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	now := time.Date(2026, time.December, 23, 12, 0, 0, 0, jst)

	t.Run("正常系_指定した年の1月1日から翌年1月1日までを返す", func(t *testing.T) {
		from, to, err := yearRange("2025", now)
		require.NoError(t, err)
		require.Equal(t, time.Date(2025, time.January, 1, 0, 0, 0, 0, jst), from)
		require.Equal(t, time.Date(2026, time.January, 1, 0, 0, 0, 0, jst), to)
	})

	t.Run("正常系_未指定ならnowが属する年を返す", func(t *testing.T) {
		from, to, err := yearRange("", now)
		require.NoError(t, err)
		require.Equal(t, time.Date(2026, time.January, 1, 0, 0, 0, 0, jst), from)
		require.Equal(t, time.Date(2027, time.January, 1, 0, 0, 0, 0, jst), to)
	})

	t.Run("異常系_形式が不正ならエラーを返す", func(t *testing.T) {
		_, _, err := yearRange("2026-01", now)
		require.Error(t, err)
	})
}

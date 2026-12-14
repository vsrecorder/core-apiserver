package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestIsSendDay(t *testing.T) {
	// 日本時間の日曜だけ送る(文言が日曜の夜に合わせてあるため)
	require.True(t, isSendDay(time.Date(2026, 12, 20, 21, 0, 0, 0, jst)))  // 日曜 21:00
	require.False(t, isSendDay(time.Date(2026, 12, 18, 20, 0, 0, 0, jst))) // 金曜 20:00(以前の時刻)
	require.False(t, isSendDay(time.Date(2026, 12, 19, 21, 0, 0, 0, jst))) // 土曜

	// UTC で渡されても日本時間の曜日で判定する。日曜 21:00 JST = 日曜 12:00 UTC
	require.True(t, isSendDay(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)))
	// 土曜 20:00 UTC は日本時間では日曜 05:00
	require.True(t, isSendDay(time.Date(2026, 12, 19, 20, 0, 0, 0, time.UTC)))
	// 日曜 16:00 UTC は日本時間では月曜 01:00
	require.False(t, isSendDay(time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC)))
}

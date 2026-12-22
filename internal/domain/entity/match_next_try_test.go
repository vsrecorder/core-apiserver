package entity

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExtractMatchNextTry(t *testing.T) {
	for name, tc := range map[string]struct {
		memo string
		want string
	}{
		"正常系_行の中身を返す":                  {memo: "事故\n次に試すこと：ボスは終盤まで残す", want: "ボスは終盤まで残す"},
		"正常系_半角のコロンでも拾う":               {memo: "次に試すこと:ボスは終盤まで残す", want: "ボスは終盤まで残す"},
		"正常系_前後の空白と改行コードを除く":           {memo: "  次に試すこと：  ボス温存  \r\n相手の動き：ネオラント", want: "ボス温存"},
		"正常系_中身のある最初の行を使う":             {memo: "次に試すこと：\n次に試すこと：ボス温存", want: "ボス温存"},
		"異常系_行が無ければ空":                  {memo: "事故／プレミ\n相手の動き：ネオラント", want: ""},
		"異常系_中身が空なら空":                  {memo: "次に試すこと：", want: ""},
		"異常系_文の途中の語は拾わない":              {memo: "前回の次に試すこと：ボス温存", want: ""},
		"異常系_「次：」だけの行は拾わない(形がそろっていない)": {memo: "次：ボス温存", want: ""},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, ExtractMatchNextTry(tc.memo))
		})
	}
}

package controller

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMcpAccess(t *testing.T) {
	const (
		uidA = "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		uidB = "Hk3P9QwXy7LmN2bVc5Rt8ZsDfG41"
		uidC = "Qm8T2nVb6XcZ4LkJ9HgF3dSa1Pw7"
	)

	tests := []struct {
		name      string
		enabled   string
		allowed   string
		switched  bool
		wantOn    bool
		allowsAll bool
		count     int
		allows    map[string]bool
	}{
		{"スイッチが未設定なら誰にも許さない", "", "*", false, false, true, 0, map[string]bool{uidA: false, uidB: false}},
		{"スイッチがtrue以外なら誰にも許さない", "TRUE", "*", false, false, true, 0, map[string]bool{uidA: false}},
		{"スイッチが切れていれば許す利用者を書いても誰にも許さない", "false", uidA, false, false, false, 1, map[string]bool{uidA: false, uidB: false}},
		// 書き損じ(変数名の打ち間違い、値の入れ忘れ)が全員に開く側へ倒れないこと
		{"スイッチが入っていても許す利用者が未設定なら誰にも許さない", "true", "", true, false, false, 0, map[string]bool{uidA: false, uidB: false}},
		{"空白とカンマだけも未設定と同じで誰にも許さない", "true", " , ,", true, false, false, 0, map[string]bool{uidA: false, uidB: false}},
		{"星印を書くと全員に許す", "true", "*", true, true, true, 0, map[string]bool{uidA: true, uidB: true}},
		{"星印は前後の空白があっても全員に許す", "true", " * ", true, true, true, 0, map[string]bool{uidA: true}},
		{"星印と uid を並べたら全員に許す", "true", uidA + ",*", true, true, true, 1, map[string]bool{uidA: true, uidB: true}},
		{"1人に絞るとその利用者だけに許す", "true", uidA, true, true, false, 1, map[string]bool{uidA: true, uidB: false, uidC: false}},
		{"カンマ区切りで複数を書け前後の空白は無視する", "true", " " + uidA + " ,," + uidB + " ", true, true, false, 2, map[string]bool{uidA: true, uidB: true, uidC: false}},
		{"大文字と小文字は区別する(Firebase の uid は区別がある)", "true", uidA, true, true, false, 1, map[string]bool{"ZOR5SLFEFWFZ90YRVXZLXBEFARY2": false}},
		{"引用符ごと書かれた uid には一致しない(誰にも許さない側へ倒れる)", "true", `"` + uidA + `"`, true, true, false, 1, map[string]bool{uidA: false}},
		{"空の uid には全員に許していても許さない", "true", "*", true, true, true, 0, map[string]bool{"": false}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := NewMcpAccess(tt.enabled, tt.allowed)

			require.Equal(t, tt.switched, a.SwitchedOn())
			require.Equal(t, tt.wantOn, a.Enabled())
			require.Equal(t, tt.allowsAll, a.AllowsAllUsers())
			require.Equal(t, tt.count, a.AllowedUserCount())

			for uid, want := range tt.allows {
				require.Equal(t, want, a.Allows(uid), uid)
			}
		})
	}
}

package controller

import (
	"strings"
)

// McpAllowAllUsers は、VSRECORDER_MCP_ALLOWED_USER_IDS に書くと全員に許す印。
const McpAllowAllUsers = "*"

// McpAccess は、個人用アクセストークンの発行と MCP エンドポイントを誰に許すか(運用者のスイッチ)。
//
//   - VSRECORDER_MCP_ENABLED が "true" でなければ、誰にも許さない(キルスイッチ。adr の D6)
//   - そのうえで VSRECORDER_MCP_ALLOWED_USER_IDS に書いた利用者にだけ許す(カンマ区切りの uid)。
//     公開の前に、運用者が本番のデータで確かめるためのもの。全員に許すには "*" を書く
//   - VSRECORDER_MCP_ALLOWED_USER_IDS が空・未設定なら、スイッチが入っていても誰にも許さない
//
// 空を「全員」にしていないのは、書き損じ(変数名の打ち間違い、行のコメントアウト、値の入れ忘れ)が
// 全員に開く側へ倒れるのを避けるため。倒れた先が「誰も使えない」なら、確かめる本人がすぐ気づく。
//
// 許さない利用者にも、発行済みのトークンの一覧と失効は使わせる(止めている間も、自分の
// トークンを確かめて失効させられるようにするため。キルスイッチと同じ扱い)。
type McpAccess struct {
	switchedOn  bool
	allowAll    bool
	allowedUIDs map[string]struct{}
}

// NewMcpAccess は環境変数の値から McpAccess を作る。
// allowedUserIDs はカンマ区切りの uid か "*"。前後の空白と空の項目は無視する。
func NewMcpAccess(enabled string, allowedUserIDs string) McpAccess {
	a := McpAccess{
		switchedOn:  enabled == "true",
		allowedUIDs: map[string]struct{}{},
	}

	for _, uid := range strings.Split(allowedUserIDs, ",") {
		uid = strings.TrimSpace(uid)

		switch uid {
		case "":
			continue
		case McpAllowAllUsers:
			a.allowAll = true
		default:
			a.allowedUIDs[uid] = struct{}{}
		}
	}

	return a
}

// SwitchedOn は、キルスイッチ(VSRECORDER_MCP_ENABLED)が入っているかを返す。
// 入っていても、許す利用者を書いていなければ誰も使えない(Enabled を見ること)。
func (a McpAccess) SwitchedOn() bool {
	return a.switchedOn
}

// Enabled は、誰か1人にでも許しているかを返す。
// uid を見る前に断れる要求(認証の前)の判定に使う。
func (a McpAccess) Enabled() bool {
	return a.switchedOn && (a.allowAll || len(a.allowedUIDs) > 0)
}

// Allows は uid の利用者に、発行と MCP を許すかを返す。
func (a McpAccess) Allows(uid string) bool {
	if !a.switchedOn || uid == "" {
		return false
	}

	if a.allowAll {
		return true
	}

	_, ok := a.allowedUIDs[uid]

	return ok
}

// AllowsAllUsers は、全員に許しているか("*" を書いているか)を返す。スイッチが入っているかは見ない。
func (a McpAccess) AllowsAllUsers() bool {
	return a.allowAll
}

// AllowedUserCount は、名指しで許している利用者の数を返す(起動時のログに出す。uid そのものは出さない)。
func (a McpAccess) AllowedUserCount() int {
	return len(a.allowedUIDs)
}

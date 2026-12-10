package repository

import (
	"context"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// McpMatchInterface は、外部の AI エージェントへ返す形の対戦を引く読み取り専用のリポジトリ。
// 記録をまたいだ検索(list_matches)と、記録1件の全対戦(get_record)の両方が使う。
//
// McpRecordInterface と同じく、userId を必ず条件に含める。対戦も、それが属する記録も、
// ゲームも、userId のものだけを返す。削除済みの対戦・記録は返さない。
type McpMatchInterface interface {
	// FindByUserId は userId の対戦を、対戦した日の新しい順(同じ日は記録の ID の新しい順、
	// 対戦した日が未設定のものは最後。記録の中では並び順)に返す。
	// 対戦にはゲーム・相手のスプライト・タグ(userId のものとプリセットだけ)を詰める。
	//
	// filter.Limit が 1 以上なら、その件数までを返す。まだ続きがあるときは、返した最後の対戦の
	// 位置を next に入れる(続きが無ければ nil)。filter.Limit が 0 なら全件を返し、next は nil。
	FindByUserId(
		ctx context.Context,
		userId string,
		filter *entity.McpMatchFilter,
	) (hits []*entity.McpMatchHit, next *entity.McpMatchCursor, err error)
}

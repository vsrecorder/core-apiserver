package infrastructure

import (
	"context"

	"gorm.io/gorm"
)

// dbWithDeadline は、ctx に期限が付いているときだけ、その ctx をクエリに渡す *gorm.DB を返す
// (期限が来るとクエリが止まり、持っていた DB の接続を手放す。途中で止めた接続は使い回さずに
// 閉じられ、次に要るときに張り直される)。期限が無ければ db をそのまま返す。
//
// 画面の API と MCP のツールが共有している読み取りに使う。MCP の要求には処理の期限
// (controller の mcpRequestTimeout)が付いていて、DB が詰まったときにクエリが期限を超えて走り続けると、
// その間ずっと同時実行の枠と DB の接続を持ったままになる。画面の API の要求には期限が無いので、
// これまでどおり最後まで走る(ctx をいつも渡すと、利用者が画面を閉じるたびにクエリが途中で止まり、
// 中断がエラーとして記録されるようになる。その挙動の変更は、ここではしていない)。
//
// トランザクションの中で使う読み取りは、dbFromContext の結果を渡す。
func dbWithDeadline(ctx context.Context, db *gorm.DB) *gorm.DB {
	if _, ok := ctx.Deadline(); ok {
		return db.WithContext(ctx)
	}

	return db
}

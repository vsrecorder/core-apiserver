package batchreport

import "log/slog"

// SkipCounter は、通知しなかった人数を理由ごとに数える。
//
// 対象・通知・失敗の人数だけでは、差の人数がなぜ送られなかったのかをあとから確かめられないので、
// 完了の行に理由ごとの人数を出す。
type SkipCounter[T ~string] struct {
	reasons []T
	counts  map[T]int
}

// NewSkipCounter は、そのバッチで起こりうる理由を受け取って数え始める。
// 渡した理由は 0 人でも Attrs に出る(出ていないのか 0 人なのかを迷わないように)。
func NewSkipCounter[T ~string](reasons ...T) *SkipCounter[T] {
	c := &SkipCounter[T]{counts: make(map[T]int, len(reasons))}
	for _, reason := range reasons {
		c.register(reason)
	}

	return c
}

// Add は理由 reason の人数を1人増やす。渡し忘れていた理由も落とさずに数える。
func (c *SkipCounter[T]) Add(reason T) {
	c.register(reason)
	c.counts[reason]++
}

// Attrs は「skipped_<理由>」の形で、渡した順に人数を返す。
func (c *SkipCounter[T]) Attrs() []any {
	attrs := make([]any, 0, len(c.reasons))
	for _, reason := range c.reasons {
		attrs = append(attrs, slog.Int("skipped_"+string(reason), c.counts[reason]))
	}

	return attrs
}

func (c *SkipCounter[T]) register(reason T) {
	if _, ok := c.counts[reason]; ok {
		return
	}
	c.reasons = append(c.reasons, reason)
	c.counts[reason] = 0
}

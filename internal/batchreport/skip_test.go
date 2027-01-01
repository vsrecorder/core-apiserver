package batchreport

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
)

type testReason string

func TestSkipCounter(t *testing.T) {
	t.Run("正常系_渡した順に、0人の理由も出す", func(t *testing.T) {
		c := NewSkipCounter[testReason]("no_matches", "already_notified")
		c.Add("already_notified")
		c.Add("already_notified")

		require.Equal(t, []any{
			slog.Int("skipped_no_matches", 0),
			slog.Int("skipped_already_notified", 2),
		}, c.Attrs())
	})

	t.Run("正常系_渡し忘れた理由も落とさずに数える", func(t *testing.T) {
		c := NewSkipCounter[testReason]("no_matches")
		c.Add("unknown")

		require.Equal(t, []any{
			slog.Int("skipped_no_matches", 0),
			slog.Int("skipped_unknown", 1),
		}, c.Attrs())
	})
}

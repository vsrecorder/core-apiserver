package validation

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
)

func TestCityleagueResultValidation(t *testing.T) {
	t.Run("CityleagueResultGetEventsMiddleware", func(t *testing.T) {
		t.Run("正常系_期間未指定なら全期間として通過する", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "league_type=4")

			CityleagueResultGetEventsMiddleware()(ctx)

			require.Equal(t, http.StatusOK, w.Code)
			require.Equal(t, uint(4), helper.GetLeagueType(ctx))
			require.True(t, helper.GetFromDate(ctx).IsZero())
			require.True(t, helper.GetToDate(ctx).IsZero())
		})

		t.Run("正常系_期間指定をコンテキストに設定する", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "from_date=2026-07-01&to_date=2026-07-31")

			CityleagueResultGetEventsMiddleware()(ctx)

			require.Equal(t, http.StatusOK, w.Code)
			require.Equal(t, time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local), helper.GetFromDate(ctx))
			require.Equal(t, time.Date(2026, 7, 31, 0, 0, 0, 0, time.Local), helper.GetToDate(ctx))
		})

		t.Run("異常系_league_typeが不正なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "league_type=abc")

			CityleagueResultGetEventsMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})

		t.Run("異常系_from_dateのみ指定なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "from_date=2026-07-01")

			CityleagueResultGetEventsMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})

		t.Run("異常系_from_dateがto_dateより後なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "from_date=2026-07-31&to_date=2026-07-01")

			CityleagueResultGetEventsMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})
	})

	// 優勝者(1イベント1行)は期間を必ず指定させ、幅にも上限を置く
	t.Run("CityleagueResultGetWinnersMiddleware", func(t *testing.T) {
		const layout = "2006-01-02"
		fromDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)
		query := func(toDate time.Time) string {
			return "from_date=" + fromDate.Format(layout) + "&to_date=" + toDate.Format(layout)
		}

		t.Run("正常系_期間とleague_typeをコンテキストに設定する", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "league_type=1&from_date=2026-07-01&to_date=2026-07-31")

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusOK, w.Code)
			require.False(t, ctx.IsAborted())
			require.Equal(t, uint(1), helper.GetLeagueType(ctx))
			require.Equal(t, fromDate, helper.GetFromDate(ctx))
			require.Equal(t, time.Date(2026, 7, 31, 0, 0, 0, 0, time.Local), helper.GetToDate(ctx))
		})

		t.Run("正常系_1日だけの期間を受け付ける", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, query(fromDate))

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusOK, w.Code)
			require.False(t, ctx.IsAborted())
		})

		t.Run("正常系_上限ちょうどの期間指定を受け付ける", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, query(fromDate.AddDate(0, 0, cityleagueResultWinnersRangeMaxDays)))

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusOK, w.Code)
			require.False(t, ctx.IsAborted())
		})

		t.Run("異常系_上限を超える期間指定なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, query(fromDate.AddDate(0, 0, cityleagueResultWinnersRangeMaxDays+1)))

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
			require.True(t, ctx.IsAborted())
		})

		t.Run("異常系_期間未指定なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "league_type=1")

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
			require.True(t, ctx.IsAborted())
		})

		t.Run("異常系_from_dateのみ指定なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "from_date=2026-07-01")

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})

		t.Run("異常系_to_dateのみ指定なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "to_date=2026-07-31")

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})

		t.Run("異常系_from_dateがto_dateより後なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "from_date=2026-07-31&to_date=2026-07-01")

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})

		t.Run("異常系_日付の形式が不正なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "from_date=20260701&to_date=2026-07-31")

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})

		t.Run("異常系_league_typeが不正なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "league_type=abc&from_date=2026-07-01&to_date=2026-07-31")

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})

		// イベントIDで引くときは期間が要らない。期間・リーグとは同時に指定させない
		idsQuery := func(n int) string {
			ids := make([]string, n)
			for i := range ids {
				ids[i] = strconv.Itoa(1170000 + i)
			}
			return "official_event_ids=" + strings.Join(ids, ",")
		}

		t.Run("正常系_イベントIDの並びをコンテキストに設定し、期間は要求しない", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "official_event_ids=1170116,1170115,1170116")

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusOK, w.Code)
			require.False(t, ctx.IsAborted())
			require.Equal(t, []uint{1170116, 1170115}, helper.GetOfficialEventIds(ctx))
			require.True(t, helper.GetFromDate(ctx).IsZero())
			require.True(t, helper.GetToDate(ctx).IsZero())
		})

		t.Run("正常系_上限ちょうどの件数を受け付ける", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, idsQuery(cityleagueResultWinnersMaxEventIds))

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusOK, w.Code)
			require.False(t, ctx.IsAborted())
			require.Len(t, helper.GetOfficialEventIds(ctx), cityleagueResultWinnersMaxEventIds)
		})

		t.Run("異常系_上限を超える件数なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, idsQuery(cityleagueResultWinnersMaxEventIds+1))

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
			require.True(t, ctx.IsAborted())
		})

		for name, extra := range map[string]string{
			"from_dateと同時":   "&from_date=2026-07-01",
			"to_dateと同時":     "&to_date=2026-07-31",
			"期間と同時":          "&from_date=2026-07-01&to_date=2026-07-31",
			"league_typeと同時": "&league_type=1",
		} {
			t.Run("異常系_イベントIDを"+name+"に指定したら400を返す", func(t *testing.T) {
				ctx, w := newValidationGETContext(t, "official_event_ids=1170115"+extra)

				CityleagueResultGetWinnersMiddleware()(ctx)

				require.Equal(t, http.StatusBadRequest, w.Code)
				require.True(t, ctx.IsAborted())
			})
		}

		t.Run("異常系_イベントIDの形式が不正なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "official_event_ids=1170115,abc")

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
			require.True(t, ctx.IsAborted())
		})

		// 空の指定は「指定なし」と同じで、期間が無いので 400
		t.Run("異常系_イベントIDが空で期間も無いなら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "official_event_ids=")

			CityleagueResultGetWinnersMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
			require.True(t, ctx.IsAborted())
		})
	})

	t.Run("CityleagueResultGetByDateMiddleware", func(t *testing.T) {
		t.Run("正常系_league_typeとdateをコンテキストに設定する", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "league_type=4&date=2026-07-18")

			CityleagueResultGetByDateMiddleware()(ctx)

			require.Equal(t, http.StatusOK, w.Code)
			require.Equal(t, uint(4), helper.GetLeagueType(ctx))
			require.Equal(t, time.Date(2026, 7, 18, 0, 0, 0, 0, time.Local), helper.GetDate(ctx))
		})

		t.Run("異常系_dateの形式が不正なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "date=20260718")

			CityleagueResultGetByDateMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})
	})

	t.Run("CityleagueResultGetByTermMiddleware", func(t *testing.T) {
		t.Run("正常系_期間指定をコンテキストに設定する", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "from_date=2026-07-01&to_date=2026-07-31")

			CityleagueResultGetByTermMiddleware()(ctx)

			require.Equal(t, http.StatusOK, w.Code)
			require.Equal(t, time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local), helper.GetFromDate(ctx))
			require.Equal(t, time.Date(2026, 7, 31, 0, 0, 0, 0, time.Local), helper.GetToDate(ctx))
		})

		t.Run("異常系_to_dateのみ指定なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "to_date=2026-07-31")

			CityleagueResultGetByTermMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})

		t.Run("異常系_from_dateがto_dateより後なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "from_date=2026-07-31&to_date=2026-07-01")

			CityleagueResultGetByTermMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})
	})

	// 期間幅の上限。入賞者つきの結果は、全期間を1回指定されるだけで本番のコンテナのメモリ上限に届く
	t.Run("CityleagueResultGetByTermMiddleware_期間幅の上限", func(t *testing.T) {
		const layout = "2006-01-02"
		fromDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)
		query := func(toDate time.Time) string {
			return "from_date=" + fromDate.Format(layout) + "&to_date=" + toDate.Format(layout)
		}

		t.Run("正常系_上限ちょうどの期間指定を受け付ける", func(t *testing.T) {
			toDate := fromDate.AddDate(0, 0, cityleagueResultsRangeMaxDays)
			ctx, w := newValidationGETContext(t, query(toDate))

			CityleagueResultGetByTermMiddleware()(ctx)

			require.Equal(t, http.StatusOK, w.Code)
			require.False(t, ctx.IsAborted())
			require.Equal(t, fromDate, helper.GetFromDate(ctx))
			require.Equal(t, toDate, helper.GetToDate(ctx))
		})

		// webapp の結果一覧が1回に遡る範囲(14日ぶん)は収まる
		t.Run("正常系_結果一覧が1回に遡る14日ぶんを受け付ける", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, query(fromDate.AddDate(0, 0, 13)))

			CityleagueResultGetByTermMiddleware()(ctx)

			require.Equal(t, http.StatusOK, w.Code)
			require.False(t, ctx.IsAborted())
		})

		t.Run("異常系_上限を超える期間指定なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, query(fromDate.AddDate(0, 0, cityleagueResultsRangeMaxDays+1)))

			CityleagueResultGetByTermMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
			require.True(t, ctx.IsAborted())
		})

		// 全期間を1回で引こうとする指定(この上限を入れた理由そのもの)
		t.Run("異常系_全期間の指定なら400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "from_date=2015-01-01&to_date=2030-01-01")

			CityleagueResultGetByTermMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
			require.True(t, ctx.IsAborted())
		})

		// 期間を指定しない要求(開催日・大会IDで引く要求)は、この検証を素通りする
		t.Run("正常系_期間未指定なら通過する", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "official_event_id=606466")

			CityleagueResultGetByTermMiddleware()(ctx)

			require.Equal(t, http.StatusOK, w.Code)
			require.False(t, ctx.IsAborted())
		})

		// 入賞者を含まない /events は全期間で使うので、絞らない
		t.Run("正常系_events_は上限を超える期間でも受け付ける", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "from_date=2015-01-01&to_date=2030-01-01")

			CityleagueResultGetEventsMiddleware()(ctx)

			require.Equal(t, http.StatusOK, w.Code)
			require.False(t, ctx.IsAborted())
		})
	})

	t.Run("CityleagueResultGetByOfficialEventIdMiddleware", func(t *testing.T) {
		t.Run("正常系_official_event_idをコンテキストに設定する", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "official_event_id=606466")

			CityleagueResultGetByOfficialEventIdMiddleware()(ctx)

			require.Equal(t, http.StatusOK, w.Code)
			require.Equal(t, uint(606466), helper.GetOfficialEventId(ctx))
		})

		t.Run("異常系_official_event_idが数値でなければ400を返す", func(t *testing.T) {
			ctx, w := newValidationGETContext(t, "official_event_id=abc")

			CityleagueResultGetByOfficialEventIdMiddleware()(ctx)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})
	})
}

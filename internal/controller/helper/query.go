package helper

import (
	"github.com/gin-gonic/gin"
)

func GetQueryLimit(ctx *gin.Context) string {
	return ctx.Query("limit")
}

func GetQueryOffset(ctx *gin.Context) string {
	return ctx.Query("offset")
}

func GetQueryCursor(ctx *gin.Context) string {
	return ctx.Query("cursor")
}

func GetQueryDate(ctx *gin.Context) string {
	return ctx.Query("date")
}

func GetQueryFromDate(ctx *gin.Context) string {
	return ctx.Query("from_date")
}

func GetQueryToDate(ctx *gin.Context) string {
	return ctx.Query("to_date")
}

func GetQueryStartDate(ctx *gin.Context) string {
	return ctx.Query("start_date")
}

func GetQueryEndDate(ctx *gin.Context) string {
	return ctx.Query("end_date")
}

func GetQueryOfficialEventId(ctx *gin.Context) string {
	return ctx.Query("official_event_id")
}

// GetQueryOfficialEventIds は、カンマ区切りで並べたイベントIDのクエリ(official_event_ids)を返す。
func GetQueryOfficialEventIds(ctx *gin.Context) string {
	return ctx.Query("official_event_ids")
}

func GetQueryDeckId(ctx *gin.Context) string {
	return ctx.Query("deck_id")
}

func GetQueryTypeId(ctx *gin.Context) string {
	return ctx.Query("type_id")
}

func GetQueryLeagueType(ctx *gin.Context) string {
	return ctx.Query("league_type")
}

func GetQueryEventType(ctx *gin.Context) string {
	return ctx.Query("event_type")
}

// GetQueryTagPresetCategory は GET /tags/presets の絞り込み(プリセットの群)。
func GetQueryTagPresetCategory(ctx *gin.Context) string {
	return ctx.Query("category")
}

func GetQueryArchived(ctx *gin.Context) string {
	return ctx.Query("archived")
}

func GetQueryAllTime(ctx *gin.Context) string {
	return ctx.Query("all_time")
}

// GetQueryExcludeDefaultMatches は不戦勝/不戦敗を戦績の集計から外すかどうか。
// 不戦勝/不戦敗は対戦そのものが行われておらず、実力を測る指標としては雑音になるため、
// 利用者が集計に含めるかを選べるようにしている。
func GetQueryExcludeDefaultMatches(ctx *gin.Context) string {
	return ctx.Query("exclude_default_matches")
}

// GetQueryWithMatchResults は相手デッキ別の集計に、対戦ごとの勝敗(match_results)を含めるかどうか。
// 連勝の数え上げなど対戦の順番が要る画面だけが付ける。
func GetQueryWithMatchResults(ctx *gin.Context) string {
	return ctx.Query("with_match_results")
}

func GetQueryYearMonth(ctx *gin.Context) string {
	return ctx.Query("year_month")
}

// GetQueryYear は暦年(1月1日〜12月31日)での絞り込み。シーズン(season)とは別の区切り。
func GetQueryYear(ctx *gin.Context) string {
	return ctx.Query("year")
}

func GetQueryEnvironmentId(ctx *gin.Context) string {
	return ctx.Query("environment_id")
}

// GetQueryStandardRegulationId は期間の絞り込みに使うスタンダードレギュレーション
// (『H・I・J』などのマークの組み合わせと、その適用期間)のID。
// レギュレーション区分(スタンダード/エクストラ/殿堂)の regulation_id とは別物。
func GetQueryStandardRegulationId(ctx *gin.Context) string {
	return ctx.Query("standard_regulation_id")
}

func GetQueryRegulationId(ctx *gin.Context) string {
	return ctx.Query("regulation_id")
}

func GetQuerySeason(ctx *gin.Context) string {
	return ctx.Query("season")
}

func GetQueryPeriod(ctx *gin.Context) string {
	return ctx.Query("period")
}

func GetQueryWeek(ctx *gin.Context) string {
	return ctx.Query("week")
}

// GetQueryGrouping は週次デッキ使用率の集計単位("exact" / "first_sprite")。
func GetQueryGrouping(ctx *gin.Context) string {
	return ctx.Query("grouping")
}

func GetQueryKeyword(ctx *gin.Context) string {
	return ctx.Query("keyword")
}

// GetQueryChampionsleagueScheduleId は GET /championsleague_results の絞り込み対象の大会ID
// (championsleague_schedules.id。例 "cl2027_yokohama")。
func GetQueryChampionsleagueScheduleId(ctx *gin.Context) string {
	return ctx.Query("championsleague_schedule_id")
}

// GetQueryRecordIds は GET /matches/summary の集計対象の記録ID(カンマ区切り)。
func GetQueryRecordIds(ctx *gin.Context) string {
	return ctx.Query("record_ids")
}

// GetQueryTagId は GET /records の絞り込み(記録に付いているタグ。カンマ区切りで複数)。
func GetQueryTagId(ctx *gin.Context) string {
	return ctx.Query("tag_id")
}

// GetQueryDeckStatus は GET /records の絞り込み(使用デッキの状態 = inuse / archived)。
func GetQueryDeckStatus(ctx *gin.Context) string {
	return ctx.Query("deck_status")
}

// GetQueryUsageStatus は GET /decks の絞り込み(記録で使ったかどうか = used / unused)。
func GetQueryUsageStatus(ctx *gin.Context) string {
	return ctx.Query("usage_status")
}

// GetQuerySort は GET /decks の並び(recent = 最近使った順 / matches = 対戦数の多い順。無ければ登録の新しい順)。
func GetQuerySort(ctx *gin.Context) string {
	return ctx.Query("sort")
}

// GetQueryStatsStatus は GET /records の絞り込み(戦績の集計に含めるかどうか = included / excluded)。
func GetQueryStatsStatus(ctx *gin.Context) string {
	return ctx.Query("stats_status")
}

// GetQueryOfficialTypeId は GET /records の絞り込み(公式イベントの種別 = official_events.type_id)。
func GetQueryOfficialTypeId(ctx *gin.Context) string {
	return ctx.Query("official_type_id")
}

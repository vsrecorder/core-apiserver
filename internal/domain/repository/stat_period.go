package repository

import "time"

// StatPeriod はユーザー統計(戦績サマリー・デッキ使用率・相手デッキ使用率)の期間の
// 絞り込み条件。records.event_date に対して適用する(イベントでの絞り込み Event も運ぶ)。
//
// 期間だけでなく例外の公式イベントを持つのは、環境が「期間」では表しきれないため。
// 大型大会(チャンピオンズリーグ・PJCS)は開催日時点で発売済みの最新弾がカードプールに
// 入らないことがあり、開催日が次の環境の期間に入っていても前の環境として集計する必要が
// ある(official_event_environments。usecase.ResolveEnvironmentForOfficialEvent と同じ考え方)。
//
// 期間だけを指定する(環境で絞らない)場合は Include/Exclude が空になり、従来どおり
// event_date の範囲だけで絞られる。
type StatPeriod struct {
	// From / To は event_date の半開区間 [From, To)。両方ゼロ値なら期間で絞らない(全期間)。
	From time.Time
	To   time.Time

	// BaseFrom / BaseTo は環境以外の条件(week / year_month / season / standard_regulation)
	// だけで決まる期間。IncludeOfficialEventIds を拾う範囲に使う。
	//
	// 環境と他の条件は交差を取る仕様なので、期間外から拾い直す例外イベントも他の条件は
	// 満たしている必要がある(例: year_month=2026-10 と environment=m6 を同時に指定したとき、
	// 9月開催のチャンピオンズリーグを拾ってはいけない)。
	BaseFrom time.Time
	BaseTo   time.Time

	// IncludeOfficialEventIds は開催日が From〜To の外でも、この環境の記録として集計する
	// 公式イベントのID。
	IncludeOfficialEventIds []uint

	// ExcludeOfficialEventIds は開催日が From〜To の中でも、別の環境の記録として扱うため
	// 集計から外す公式イベントのID。
	ExcludeOfficialEventIds []uint

	// Event は、記録が紐づくイベントでの絞り込み。期間とは別の条件だが、集計のどの問い合わせにも
	// 期間と同じ場所で効かせる必要があるので、ここに持たせて applyStatPeriod でまとめて付ける
	// (問い合わせごとに付けると、1つ付け忘れただけで数字が食い違う)。ゼロ値なら絞り込まない。
	Event StatEventFilter
}

// StatEventFilter は、記録が紐づくイベントでの絞り込み。ゼロ値の項目は絞り込まない。
// 画面の API は指定しない(MCP の成績のツールだけが使う)。
type StatEventFilter struct {
	// Type はイベントの種類(entity.McpEventTypeOfficial などの値)。
	Type string
	// OfficialEventCategory は公式イベントの種別の名前(entity.McpOfficialEventCategories の値)。
	// 指定すると、その種別の公式イベントの記録だけになる。問い合わせは名前ではなく種別の ID
	// (entity.McpOfficialEventTypeId)で絞る。
	OfficialEventCategory string
}

// IsZero は、絞り込みが何も指定されていないかを返す。
func (f StatEventFilter) IsZero() bool {
	return f.Type == "" && f.OfficialEventCategory == ""
}

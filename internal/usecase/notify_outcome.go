package usecase

// NotifyOutcome は、通知系のバッチ(週次レポート・期間レポート・連続記録の声かけ・週末のリマインド)が
// 利用者1人を処理した結末。通知しなかったときに、その理由をバッチのログへ書けるようにする
// (以前は「作ったかどうか」の bool だけを返していて、送られなかった理由があとから分からなかった)。
// 値はそのままログに出る。エラーを返すときは空文字。
type NotifyOutcome string

const (
	// NotifyOutcomeNotified は通知を作った(dryRun=true なら、作る対象だった)。
	NotifyOutcomeNotified NotifyOutcome = "notified"

	// NotifyOutcomeAlreadyNotified は、同じ期間(週・月・環境・年)の同じ通知が既にあった(再実行や多重起動)。
	NotifyOutcomeAlreadyNotified NotifyOutcome = "already_notified"

	// NotifyOutcomeNoMatches は、期間内に数える対戦が1戦も無かった(期間レポート)。
	// 対象者は「期間内に記録がある人」で選ぶので、対戦結果の無い記録だけの人と、
	// 不戦勝・不戦敗など集計から外れる対戦だけの人がここに入る。
	NotifyOutcomeNoMatches NotifyOutcome = "no_matches"

	// NotifyOutcomeNoMatchesNoPush は、その週に数える対戦が1戦も無く、代わりに環境ニュースを
	// 届けるための push の購読も無かった(週次レポート)。対戦が1戦でもあれば購読は要らない。
	NotifyOutcomeNoMatchesNoPush NotifyOutcome = "no_matches_no_push_subscription"

	// NotifyOutcomeNoEnvironmentData は、環境ニュースの材料になる全体の集計が無い週だった(週次レポート)。
	NotifyOutcomeNoEnvironmentData NotifyOutcome = "no_environment_data"

	// NotifyOutcomeNoPushSubscription は、push の購読が無かった(週末のリマインド)。
	NotifyOutcomeNoPushSubscription NotifyOutcome = "no_push_subscription"

	// NotifyOutcomePushUnresponsive は、push に反応が無い人への隔週の送信で、送らない週(奇数週)だった。
	NotifyOutcomePushUnresponsive NotifyOutcome = "push_unresponsive"

	// NotifyOutcomeNeverRecorded は、一度も記録していない(連続記録の行が無い)人だった。
	NotifyOutcomeNeverRecorded NotifyOutcome = "never_recorded"

	// NotifyOutcomeRecordedThisWeek は、今週の記録が既にあった。
	NotifyOutcomeRecordedThisWeek NotifyOutcome = "recorded_this_week"

	// NotifyOutcomeStreakBroken は、連続記録が既に途切れていて、今週記録してもつながらない。
	NotifyOutcomeStreakBroken NotifyOutcome = "streak_broken"

	// NotifyOutcomeStreakFreezeLeft は、フリーズが残っていて、今週記録しなくても連続記録が途切れない。
	NotifyOutcomeStreakFreezeLeft NotifyOutcome = "streak_freeze_left"

	// NotifyOutcomeStreakNudgeSent は、今週すでに連続記録の声かけ(B-5)を受け取っていた(週末のリマインド)。
	NotifyOutcomeStreakNudgeSent NotifyOutcome = "streak_nudge_sent"
)

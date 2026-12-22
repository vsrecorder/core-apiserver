package entity

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIsKnownUserDailyActivityCategory(t *testing.T) {
	// webapp の utils/dailyActivity.ts が送るカテゴリ。登録簿から漏れると、そのカテゴリだけ
	// 黙って捨てられ、集計で誰も気づけない(Record は未知のカテゴリを読み飛ばす)
	for _, category := range []string{
		"visit", "review", "standalone", "push_capable", "report",
		"onboarding_cta", "record_form", "deck_form",
		"winback_card", "winback_landing",
		"record_form_filled", "record_form_deck", "record_form_submit",
		"next_gym_prompt", "next_gym_register", "next_battle_card",
		"next_step_card", "next_step_action",
	} {
		require.True(t, IsKnownUserDailyActivityCategory(category), category)
	}

	require.False(t, IsKnownUserDailyActivityCategory("record_form_unknown"))
	require.False(t, IsKnownUserDailyActivityCategory(""))
}

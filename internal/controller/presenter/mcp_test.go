package presenter

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

// mcpMemoOf は n 文字のメモを作る。バイトではなく文字で数えていることを確かめるため、日本語にする。
func mcpMemoOf(n int) string {
	return strings.Repeat("あ", n)
}

func TestMcpMemoBudget(t *testing.T) {
	t.Run("上限以下のメモはそのまま返す", func(t *testing.T) {
		budget := newMcpMemoBudget()

		got, truncated := budget.take(mcpMemoOf(entity.McpMatchMemoMaxLength), entity.McpMatchMemoMaxLength)

		require.Equal(t, entity.McpMatchMemoMaxLength, utf8.RuneCountInString(got))
		require.False(t, truncated)
		require.Equal(t, entity.McpMemoBudget-entity.McpMatchMemoMaxLength, budget.remaining)
	})

	t.Run("上限を超えるメモは上限に切り切ったことを返す", func(t *testing.T) {
		budget := newMcpMemoBudget()

		// リポジトリは「上限 + 1 文字」までを読んで渡す
		got, truncated := budget.take(mcpMemoOf(entity.McpMatchMemoMaxLength+1), entity.McpMatchMemoMaxLength)

		require.Equal(t, entity.McpMatchMemoMaxLength, utf8.RuneCountInString(got))
		require.True(t, truncated)
	})

	t.Run("合計が目安に達したあとの長いメモは先頭だけにする", func(t *testing.T) {
		budget := newMcpMemoBudget()

		// 目安をちょうど使い切る
		for range entity.McpMemoBudget / entity.McpMatchMemoMaxLength {
			_, truncated := budget.take(mcpMemoOf(entity.McpMatchMemoMaxLength), entity.McpMatchMemoMaxLength)
			require.False(t, truncated)
		}
		require.Zero(t, budget.remaining)

		got, truncated := budget.take(mcpMemoOf(entity.McpOverBudgetMemoMaxLength+1), entity.McpMatchMemoMaxLength)

		require.Equal(t, entity.McpOverBudgetMemoMaxLength, utf8.RuneCountInString(got))
		require.True(t, truncated)
	})

	t.Run("合計が目安に達したあとでも短いメモは切らない", func(t *testing.T) {
		budget := &mcpMemoBudget{remaining: 0}

		got, truncated := budget.take(mcpMemoOf(entity.McpOverBudgetMemoMaxLength), entity.McpMatchMemoMaxLength)

		require.Equal(t, entity.McpOverBudgetMemoMaxLength, utf8.RuneCountInString(got))
		require.False(t, truncated)
		// 残りは負にしない
		require.Zero(t, budget.remaining)
	})

	t.Run("残りに収まらない長いメモは先頭だけにする", func(t *testing.T) {
		budget := &mcpMemoBudget{remaining: entity.McpMatchMemoMaxLength - 1}

		got, truncated := budget.take(mcpMemoOf(entity.McpMatchMemoMaxLength), entity.McpMatchMemoMaxLength)

		require.Equal(t, entity.McpOverBudgetMemoMaxLength, utf8.RuneCountInString(got))
		require.True(t, truncated)
		require.Equal(t, entity.McpMatchMemoMaxLength-1-entity.McpOverBudgetMemoMaxLength, budget.remaining)
	})
}

// mcpMatchWithMemos は、対戦のメモとゲームのメモの長さ(文字数)を指定した対戦を作る。
func mcpMatchWithMemos(matchMemo int, gameMemos ...int) *entity.Match {
	match := &entity.Match{Memo: mcpMemoOf(matchMemo)}
	for _, n := range gameMemos {
		match.Games = append(match.Games, &entity.Game{Memo: mcpMemoOf(n)})
	}

	return match
}

func TestNewMcpGetRecordOutput_メモと対戦数の上限(t *testing.T) {
	t.Run("ふつうの長さのメモは切らず省いた印も付けない", func(t *testing.T) {
		got := NewMcpGetRecordOutput(&entity.McpRecordDetail{
			Record:  &entity.McpRecord{ID: "rec-1", Memo: mcpMemoOf(300)},
			Matches: []*entity.Match{mcpMatchWithMemos(1312, 100, 100)},
		})

		require.Equal(t, 300, utf8.RuneCountInString(got.Memo))
		require.False(t, got.MemoTruncated)
		require.False(t, got.MatchesTruncated)
		require.Equal(t, 1312, utf8.RuneCountInString(got.Matches[0].Memo))
		require.False(t, got.Matches[0].MemoTruncated)
	})

	t.Run("上限を超える記録のメモ・対戦のメモ・ゲームのメモを切る", func(t *testing.T) {
		got := NewMcpGetRecordOutput(&entity.McpRecordDetail{
			Record: &entity.McpRecord{ID: "rec-1", Memo: mcpMemoOf(entity.McpRecordMemoMaxLength + 1)},
			Matches: []*entity.Match{
				mcpMatchWithMemos(entity.McpMatchMemoMaxLength+1, 10),
				mcpMatchWithMemos(10, 10, entity.McpMatchMemoMaxLength+1),
				mcpMatchWithMemos(10, 10),
			},
		})

		require.Equal(t, entity.McpRecordMemoMaxLength, utf8.RuneCountInString(got.Memo))
		require.True(t, got.MemoTruncated)

		require.Equal(t, entity.McpMatchMemoMaxLength, utf8.RuneCountInString(got.Matches[0].Memo))
		require.True(t, got.Matches[0].MemoTruncated)

		// ゲームのメモを切ったときも、対戦の memo_truncated で知らせる
		require.Equal(t, entity.McpMatchMemoMaxLength, utf8.RuneCountInString(got.Matches[1].Games[1].Memo))
		require.True(t, got.Matches[1].MemoTruncated)

		require.False(t, got.Matches[2].MemoTruncated)
	})

	t.Run("メモを上限まで書いた対戦が並んでも合計は目安の近くで止まる", func(t *testing.T) {
		matches := make([]*entity.Match, 0, entity.McpRecordMatchesMaxCount)
		for range entity.McpRecordMatchesMaxCount {
			matches = append(matches, mcpMatchWithMemos(
				entity.McpMatchMemoMaxLength+1,
				entity.McpMatchMemoMaxLength+1,
				entity.McpMatchMemoMaxLength+1,
				entity.McpMatchMemoMaxLength+1,
			))
		}

		got := NewMcpGetRecordOutput(&entity.McpRecordDetail{
			Record:  &entity.McpRecord{ID: "rec-1", Memo: mcpMemoOf(entity.McpRecordMemoMaxLength + 1)},
			Matches: matches,
		})

		total := utf8.RuneCountInString(got.Memo)
		memos := 1
		for _, match := range got.Matches {
			total += utf8.RuneCountInString(match.Memo)
			memos++
			for _, game := range match.Games {
				total += utf8.RuneCountInString(game.Memo)
				memos++
			}
			// どの対戦も、どこかを切っている
			require.True(t, match.MemoTruncated)
		}

		// 目安までは上限の長さで、そのあとは1件 200 字。切らなければ 80 万字を超える。
		require.LessOrEqual(t, total, entity.McpMemoBudget+memos*entity.McpOverBudgetMemoMaxLength)
		// 最後の対戦のメモは先頭だけ
		last := got.Matches[len(got.Matches)-1]
		require.Equal(t, entity.McpOverBudgetMemoMaxLength, utf8.RuneCountInString(last.Memo))
		// 1戦目は目安の内なので、上限の長さまで返す
		require.Equal(t, entity.McpMatchMemoMaxLength, utf8.RuneCountInString(got.Matches[0].Memo))
	})

	t.Run("対戦を上限で省いたことをそのまま知らせる", func(t *testing.T) {
		got := NewMcpGetRecordOutput(&entity.McpRecordDetail{
			Record:           &entity.McpRecord{ID: "rec-1"},
			Matches:          []*entity.Match{mcpMatchWithMemos(0)},
			MatchesTruncated: true,
		})

		require.True(t, got.MatchesTruncated)
	})
}

func TestNewMcpListMatchesOutput_メモの上限(t *testing.T) {
	record := &entity.McpRecord{ID: "rec-1"}

	t.Run("上限を超えるメモを切り対戦ごとに知らせる", func(t *testing.T) {
		got := NewMcpListMatchesOutput(&entity.McpMatchList{
			Hits: []*entity.McpMatchHit{
				{Record: record, Order: 1, Match: mcpMatchWithMemos(entity.McpMatchMemoMaxLength+1, 10)},
				{Record: record, Order: 2, Match: mcpMatchWithMemos(10, entity.McpMatchMemoMaxLength+1)},
				{Record: record, Order: 3, Match: mcpMatchWithMemos(10, 10)},
			},
		}, "")

		require.Equal(t, entity.McpMatchMemoMaxLength, utf8.RuneCountInString(got.Matches[0].Memo))
		require.True(t, got.Matches[0].MemoTruncated)
		require.Equal(t, entity.McpMatchMemoMaxLength, utf8.RuneCountInString(got.Matches[1].Games[0].Memo))
		require.True(t, got.Matches[1].MemoTruncated)
		require.False(t, got.Matches[2].MemoTruncated)
	})

	t.Run("合計が目安に達したあとの対戦のメモは先頭だけにする", func(t *testing.T) {
		hits := make([]*entity.McpMatchHit, 0, 100)
		for i := range 100 {
			hits = append(hits, &entity.McpMatchHit{
				Record: record,
				Order:  i + 1,
				Match:  mcpMatchWithMemos(entity.McpMatchMemoMaxLength, entity.McpMatchMemoMaxLength),
			})
		}

		got := NewMcpListMatchesOutput(&entity.McpMatchList{Hits: hits}, "")

		// 目安(6 万字)は、2,000 字のメモ 30 件ぶん。対戦 15 件(メモ 2 件ずつ)までは切らない
		within := entity.McpMemoBudget / entity.McpMatchMemoMaxLength / 2
		require.False(t, got.Matches[within-1].MemoTruncated)
		require.True(t, got.Matches[within].MemoTruncated)
		require.Equal(t, entity.McpOverBudgetMemoMaxLength, utf8.RuneCountInString(got.Matches[within].Memo))
		require.Equal(t, entity.McpOverBudgetMemoMaxLength, utf8.RuneCountInString(got.Matches[99].Games[0].Memo))
	})
}

func TestNewMcpGetDeckOutput_バージョンのメモの上限(t *testing.T) {
	got := NewMcpGetDeckOutput(&entity.McpDeckDetail{
		Deck: &entity.McpDeck{ID: "deck-1"},
		Versions: []*entity.McpDeckVersion{
			{ID: "dc-2", Memo: mcpMemoOf(entity.McpDeckVersionMemoMaxLength + 1)},
			{ID: "dc-1", Memo: mcpMemoOf(120)},
		},
	})

	require.Equal(t, entity.McpDeckVersionMemoMaxLength, utf8.RuneCountInString(got.Versions[0].Memo))
	require.True(t, got.Versions[0].MemoTruncated)
	require.Equal(t, 120, utf8.RuneCountInString(got.Versions[1].Memo))
	require.False(t, got.Versions[1].MemoTruncated)
}

// mcpDesignationDefinitions は称号の定義(db/seed の designations と同じ段階・条件の種類)。
func mcpDesignationDefinitions() []*entity.Designation {
	return []*entity.Designation{
		{Tier: 1, Emoji: "🌱", Name: "駆け出し", Description: "記録を作成した", CriteriaType: usecase.DesignationCriteriaTypeRecord, CriteriaValue: 1},
		{Tier: 2, Emoji: "🔰", Name: "見習い", Description: "記録を3つ以上作成した", CriteriaType: usecase.DesignationCriteriaTypeRecord, CriteriaValue: 3},
		{Tier: 3, Emoji: "👍", Name: "一人前", Description: "リーグの記録を作成した", CriteriaType: usecase.DesignationCriteriaTypeOfficialLeagueRecord, CriteriaValue: 1},
		{Tier: 4, Emoji: "🎫", Name: "レギュラー", Description: "シティリーグの記録を続けている", CriteriaType: usecase.DesignationCriteriaTypeOfficialCityLeagueRecord, CriteriaValue: 1},
		{Tier: 5, Emoji: "💪", Name: "ベテラン", Description: "シティリーグで入賞した", CriteriaType: usecase.DesignationCriteriaTypeOfficialCityLeaguePlacement, CriteriaValue: 1},
		{Tier: 6, Emoji: "🎖️", Name: "熟練", Description: "決勝トーナメントに進出した", CriteriaType: usecase.DesignationCriteriaTypeOfficialCityLeagueFinalTournament, CriteriaValue: 1},
		{Tier: 7, Emoji: "🏆", Name: "達人", Description: "シティリーグで優勝した", CriteriaType: usecase.DesignationCriteriaTypeOfficialCityLeagueChampion, CriteriaValue: 1},
		{Tier: 8, Emoji: "👑", Name: "名人", Description: "全4大会で入賞し優勝した", CriteriaType: usecase.DesignationCriteriaTypeOfficialCityLeagueGrandmaster, CriteriaValue: 1},
		{Tier: 9, Emoji: "💎", Name: "レジェンド", Description: "準備中", CriteriaType: "unimplemented", CriteriaValue: 0},
		{Tier: 10, Emoji: "🏛️", Name: "殿堂入り", Description: "準備中", CriteriaType: "unimplemented", CriteriaValue: 0},
	}
}

// mcpDesignationLadder は全段階を未達成・進み具合 0 で作り、edit で段階(tier)ごとに書き換える。
func mcpDesignationLadder(edit func(tier int, item *usecase.DesignationLadderItem)) []*usecase.DesignationLadderItem {
	ladder := []*usecase.DesignationLadderItem{}
	for _, def := range mcpDesignationDefinitions() {
		item := &usecase.DesignationLadderItem{Designation: def}
		if def.CriteriaType == usecase.DesignationCriteriaTypeOfficialCityLeagueGrandmaster {
			// 参加数(入賞の分母)は最低でもシーズンの大会数
			item.CityLeagueParticipationCount = usecase.DesignationCityLeagueSeasonEventCount
		}
		if edit != nil {
			edit(def.Tier, item)
		}
		ladder = append(ladder, item)
	}

	return ladder
}

func TestNewMcpGetDesignationOutput(t *testing.T) {
	t.Run("称号が無い利用者はcurrentがnullで全段階の条件と進み具合を返す", func(t *testing.T) {
		got := NewMcpGetDesignationOutput(&usecase.McpDesignation{
			Season:            "2027",
			PlayersClubLinked: true,
			View:              &usecase.UserDesignationView{Ladder: mcpDesignationLadder(nil)},
		}, true)

		require.Equal(t, "2027", got.Season)
		require.Nil(t, got.Current)
		require.True(t, got.PlayersClubLinked)
		require.Len(t, got.Designations, 10)

		first := got.Designations[0]
		require.Equal(t, 1, first.Tier)
		require.Equal(t, "🌱", first.Emoji)
		require.Equal(t, "駆け出し", first.Name)
		require.Equal(t, "記録を作成した", first.Condition)
		require.False(t, first.Achieved)
		require.Equal(t, "このシーズンの、使用デッキを指定して対戦結果を入れた記録は 0 件です(1 件以上が条件)。", first.Progress)
		require.Empty(t, first.Note)

		// ランクは段階を2つずつまとめたもの
		ranks := []string{}
		for _, step := range got.Designations {
			ranks = append(ranks, step.Rank)
		}
		require.Equal(t, []string{
			"モンスターボール級", "モンスターボール級", "スーパーボール級", "スーパーボール級", "ハイパーボール級",
			"ハイパーボール級", "マスターボール級", "マスターボール級", "ウルトラボール級", "ウルトラボール級",
		}, ranks)

		// 連携済みで、入賞したかどうかだけで決まる段階は、進み具合も案内も無い
		for _, tier := range []int{5, 6, 7} {
			require.Empty(t, got.Designations[tier-1].Progress, tier)
			require.Empty(t, got.Designations[tier-1].Note, tier)
		}

		// 準備中の段階は、条件(準備中)だけ
		for _, tier := range []int{9, 10} {
			require.Equal(t, "準備中", got.Designations[tier-1].Condition, tier)
			require.False(t, got.Designations[tier-1].Achieved, tier)
			require.Empty(t, got.Designations[tier-1].Progress, tier)
			require.Empty(t, got.Designations[tier-1].Note, tier)
		}
	})

	t.Run("今の称号にランクを付け達成済みの段階には進み具合を付けない", func(t *testing.T) {
		ladder := mcpDesignationLadder(func(tier int, item *usecase.DesignationLadderItem) {
			switch tier {
			case 1, 2:
				item.Achieved = true
				item.CurrentValue = 5
			case 3:
				item.Achieved = true
				item.CurrentValue = 2
			case 4:
				// シティリーグの記録は、このシーズン1件・前のシーズン0件(続けていないので未達成)
				item.CurrentValue = 1
			case 8:
				item.CityLeagueWinCount = 1
				item.CityLeaguePlacementCount = 3
				item.CityLeagueParticipationCount = 5
			}
		})

		got := NewMcpGetDesignationOutput(&usecase.McpDesignation{
			Season:            "2027",
			PlayersClubLinked: true,
			View:              &usecase.UserDesignationView{Current: ladder[2].Designation, Ladder: ladder},
		}, true)

		require.NotNil(t, got.Current)
		require.Equal(t, 3, got.Current.Tier)
		require.Equal(t, "👍", got.Current.Emoji)
		require.Equal(t, "一人前", got.Current.Name)
		require.Equal(t, "スーパーボール級", got.Current.Rank)

		for _, tier := range []int{1, 2, 3} {
			require.True(t, got.Designations[tier-1].Achieved, tier)
			require.Empty(t, got.Designations[tier-1].Progress, tier)
			require.Empty(t, got.Designations[tier-1].Note, tier)
		}

		require.Equal(t,
			"シティリーグの記録は、このシーズンが 1 件、前のシーズンが 0 件です(両方のシーズンで 1 件以上か、このシーズンだけで 2 件以上が条件)。",
			got.Designations[3].Progress,
		)
		require.Empty(t, got.Designations[3].Note)

		require.Equal(t,
			"このシーズンのシティリーグは、優勝が 1 回(1 回以上が条件)、入賞が 3 大会です(5 大会すべてで入賞が条件)。",
			got.Designations[7].Progress,
		)
	})

	t.Run("トレーナーズリーグ・シティリーグの記録の進み具合", func(t *testing.T) {
		got := NewMcpGetDesignationOutput(&usecase.McpDesignation{
			View: &usecase.UserDesignationView{Ladder: mcpDesignationLadder(func(tier int, item *usecase.DesignationLadderItem) {
				if tier == 1 {
					item.Achieved = true
					item.CurrentValue = 2
				}
				if tier == 2 {
					item.CurrentValue = 2
				}
			})},
		}, true)

		require.Equal(t, "このシーズンの、使用デッキを指定して対戦結果を入れた記録は 2 件です(3 件以上が条件)。", got.Designations[1].Progress)
		require.Equal(t, "このシーズンのトレーナーズリーグ・シティリーグの記録は 0 件です(1 件以上が条件)。", got.Designations[2].Progress)
	})

	t.Run("プレイヤーズクラブと連携していなければシティリーグの成績で決まる段階に連携の案内を付ける", func(t *testing.T) {
		const (
			needLink        = "判定にはプレイヤーズクラブとの連携が必要です。バトレコのトレーナー情報から連携できます。"
			needLinkHasData = "シティリーグの記録はありますが、プレイヤーズクラブと連携していないため判定されません。バトレコのトレーナー情報から連携すると、達成できる可能性があります。"
		)

		// シティリーグの記録がまだ無い
		got := NewMcpGetDesignationOutput(&usecase.McpDesignation{
			PlayersClubLinked: false,
			View:              &usecase.UserDesignationView{Ladder: mcpDesignationLadder(nil)},
		}, true)

		require.False(t, got.PlayersClubLinked)
		for _, tier := range []int{5, 6, 7, 8} {
			require.Equal(t, needLink, got.Designations[tier-1].Note, tier)
		}
		// 連携が要らない段階には付けない
		for _, tier := range []int{1, 2, 3, 4, 9, 10} {
			require.Empty(t, got.Designations[tier-1].Note, tier)
		}

		// シティリーグの記録はある
		got = NewMcpGetDesignationOutput(&usecase.McpDesignation{
			PlayersClubLinked: false,
			View: &usecase.UserDesignationView{Ladder: mcpDesignationLadder(func(tier int, item *usecase.DesignationLadderItem) {
				if tier >= 5 && tier <= 8 {
					item.CityLeagueRecordWithoutPlayerLink = true
				}
			})},
		}, true)

		for _, tier := range []int{5, 6, 7, 8} {
			require.Equal(t, needLinkHasData, got.Designations[tier-1].Note, tier)
		}
	})

	t.Run("連携の受け付けを止めている間は連携を勧めず止まっていることを伝える", func(t *testing.T) {
		const (
			stopped        = "判定にはプレイヤーズクラブとの連携が必要です。連携の受け付けは、いま一時的に止まっています。"
			stoppedHasData = "シティリーグの記録はありますが、プレイヤーズクラブと連携していないため判定されません。連携の受け付けは、いま一時的に止まっています。"
		)

		// 連携していない利用者
		got := NewMcpGetDesignationOutput(&usecase.McpDesignation{
			PlayersClubLinked: false,
			View: &usecase.UserDesignationView{Ladder: mcpDesignationLadder(func(tier int, item *usecase.DesignationLadderItem) {
				if tier == 7 || tier == 8 {
					item.CityLeagueRecordWithoutPlayerLink = true
				}
			})},
		}, false)

		require.Equal(t, stopped, got.Designations[4].Note)
		require.Equal(t, stopped, got.Designations[5].Note)
		require.Equal(t, stoppedHasData, got.Designations[6].Note)
		require.Equal(t, stoppedHasData, got.Designations[7].Note)
		for _, step := range got.Designations {
			require.NotContains(t, step.Note, "連携できます", step.Tier)
			require.NotContains(t, step.Note, "連携すると", step.Tier)
		}
		// 連携が要らない段階には付けない
		for _, tier := range []int{1, 2, 3, 4, 9, 10} {
			require.Empty(t, got.Designations[tier-1].Note, tier)
		}

		// 連携済みの利用者は、止めている間も保存済みの連携で判定されるので、案内は変わらない
		linked := &usecase.McpDesignation{
			PlayersClubLinked: true,
			View: &usecase.UserDesignationView{Ladder: mcpDesignationLadder(func(tier int, item *usecase.DesignationLadderItem) {
				if tier == 5 {
					item.MissingOfficialEventRecord = true
				}
			})},
		}
		require.Equal(t, NewMcpGetDesignationOutput(linked, true), NewMcpGetDesignationOutput(linked, false))
	})

	t.Run("公式の結果はあるのに記録が無い段階には記録の作成を案内する", func(t *testing.T) {
		got := NewMcpGetDesignationOutput(&usecase.McpDesignation{
			PlayersClubLinked: true,
			View: &usecase.UserDesignationView{Ladder: mcpDesignationLadder(func(tier int, item *usecase.DesignationLadderItem) {
				if tier == 5 {
					item.MissingOfficialEventRecord = true
				}
			})},
		}, true)

		require.Equal(t,
			"公式サイトの結果は確認できましたが、対応する大会の記録がバトレコにありません。その大会の記録を作成すると条件を満たします(記録を成績の集計から外している場合は、集計に戻すと満たします)。",
			got.Designations[4].Note,
		)
		require.Empty(t, got.Designations[5].Note)
	})

	t.Run("条件を満たしていても前の段階が未達成なら達成にならない理由を付ける", func(t *testing.T) {
		const blocked = "この段階の条件は満たしていますが、前の段階の称号をまだ達成していないため、達成になっていません。"

		got := NewMcpGetDesignationOutput(&usecase.McpDesignation{
			PlayersClubLinked: true,
			View: &usecase.UserDesignationView{Ladder: mcpDesignationLadder(func(tier int, item *usecase.DesignationLadderItem) {
				switch tier {
				case 1:
					item.Achieved = true
					item.CurrentValue = 1
				case 2:
					// 記録は1件(3件に届かない)
					item.CurrentValue = 1
				case 3:
					// リーグの記録はある
					item.CurrentValue = 1
				case 4:
					// このシーズンだけで2件(単独の条件を満たす)
					item.CurrentValue = 2
				case 5:
					// 入賞している
					item.CurrentValue = 1
				}
			})},
		}, true)

		require.Empty(t, got.Designations[1].Note)
		for _, tier := range []int{3, 4, 5} {
			require.False(t, got.Designations[tier-1].Achieved, tier)
			require.Equal(t, blocked, got.Designations[tier-1].Note, tier)
		}
		// 条件を満たしていない段階・準備中の段階には付けない
		for _, tier := range []int{6, 7, 8, 9, 10} {
			require.Empty(t, got.Designations[tier-1].Note, tier)
		}

		// シティリーグの記録を前のシーズンから続けている場合も、条件を満たしている
		got = NewMcpGetDesignationOutput(&usecase.McpDesignation{
			PlayersClubLinked: true,
			View: &usecase.UserDesignationView{Ladder: mcpDesignationLadder(func(tier int, item *usecase.DesignationLadderItem) {
				if tier == 4 {
					item.CurrentValue = 1
					item.PreviousValue = 1
				}
			})},
		}, true)

		require.Equal(t, blocked, got.Designations[3].Note)
	})
}

func TestNewMcpGetProfileOutput(t *testing.T) {
	got := NewMcpGetProfileOutput(&usecase.McpProfile{
		User:              &entity.User{ID: "zor5SLfEfwfZ90yRVXzlxBEFARy2", Name: "テストトレーナー", ImageURL: "https://example.com/icon.png"},
		PlayersClubLinked: true,
	})

	require.Equal(t, "zor5SLfEfwfZ90yRVXzlxBEFARy2", got.UserId)
	require.Equal(t, "テストトレーナー", got.Name)
	require.True(t, got.PlayersClubLinked)
}

func TestNewMcpGetDesignationDistributionOutput(t *testing.T) {
	counts := []int{94, 44, 102, 9, 2, 7, 2, 0, 0, 0}

	tiers := []*usecase.McpDesignationDistributionTier{}
	for i, def := range mcpDesignationDefinitions() {
		tiers = append(tiers, &usecase.McpDesignationDistributionTier{Designation: def, UserCount: counts[i]})
	}

	distribution := &usecase.McpDesignationDistribution{
		Season: "2027",
		// 集計した時刻は日本時間(コンテナの TZ)で書く
		AggregatedAt: time.Date(2026, 12, 11, 6, 30, 0, 0, time.UTC),
		TotalUsers:   260,
		Tiers:        tiers,
	}

	got := NewMcpGetDesignationDistributionOutput(distribution)

	require.Equal(t, "2027", got.Season)
	require.Equal(t, time.Date(2026, 12, 11, 6, 30, 0, 0, time.UTC).In(time.Local).Format(time.RFC3339), got.AggregatedAt)
	require.Equal(t, 260, got.TotalUsers)
	require.Len(t, got.Designations, 10)

	require.Equal(t, 1, got.Designations[0].Tier)
	require.Equal(t, "🌱", got.Designations[0].Emoji)
	require.Equal(t, "駆け出し", got.Designations[0].Name)
	require.Equal(t, "モンスターボール級", got.Designations[0].Rank)

	users := []int{}
	atOrAbove := []int{}
	for _, tier := range got.Designations {
		users = append(users, tier.Users)
		atOrAbove = append(atOrAbove, tier.UsersAtOrAbove)
	}
	require.Equal(t, counts, users)
	// その段階以上の人数。いちばん下の段階は、称号を持つ利用者の全員
	require.Equal(t, []int{260, 166, 122, 20, 11, 9, 2, 0, 0, 0}, atOrAbove)

	// ランクごとの人数は、段階を2つずつまとめたもの
	require.Equal(t, []*dto.McpDesignationDistributionRank{
		{Rank: "モンスターボール級", Users: 138},
		{Rank: "スーパーボール級", Users: 111},
		{Rank: "ハイパーボール級", Users: 9},
		{Rank: "マスターボール級", Users: 2},
		{Rank: "ウルトラボール級", Users: 0},
	}, got.Ranks)

	// 使い回される集計の結果を書き換えない
	require.Equal(t, 94, distribution.Tiers[0].UserCount)
	require.Equal(t, 260, distribution.TotalUsers)

	// 称号の定義が無くても、空の配列で返す(null にしない)
	empty := NewMcpGetDesignationDistributionOutput(&usecase.McpDesignationDistribution{Season: "2027"})
	require.NotNil(t, empty.Designations)
	require.NotNil(t, empty.Ranks)
}

func TestNewMcpGetOpponentDeckStatsOutput_先攻と後攻(t *testing.T) {
	stats := &entity.McpOpponentDeckStats{
		TotalMatches: 4,
		TotalDecks:   3,
		Decks: []*entity.OpponentDeckUsage{
			{
				DeckInfo: "リザードンex", Count: 2, Wins: 1, Losses: 1, WinRate: 0.5, UsageRate: 0.5,
				Turns: &entity.OpponentDeckTurns{GoFirstCount: 3, GoFirstWins: 2, GoSecondCount: 2, GoSecondWins: 0},
			},
			// ゲームを記録していない対戦だけの相手デッキ
			{DeckInfo: "ドラパルトex", Count: 1, Turns: &entity.OpponentDeckTurns{}},
			// 数えていない(画面向けの集計が紛れ込んだ)ときも、項目は欠かさずに 0 件で返す
			{DeckInfo: "サーナイトex", Count: 1},
		},
	}

	got := NewMcpGetOpponentDeckStatsOutput(stats)

	require.Len(t, got.OpponentDecks, 3)

	// 先攻と後攻を取り違えない。勝率はゲームの数で割り、小数3桁に丸める(2/3 → 0.667)。
	require.Equal(t, dto.McpTurnStats{Games: 3, Wins: 2, WinRate: 0.667}, got.OpponentDecks[0].WentFirst)
	require.Equal(t, dto.McpTurnStats{Games: 2, Wins: 0, WinRate: 0}, got.OpponentDecks[0].WentSecond)
	// 対戦の成績は、先攻・後攻を足しても変わらない
	require.Equal(t, 2, got.OpponentDecks[0].Result.Matches)
	require.Equal(t, 1, got.OpponentDecks[0].Result.Wins)

	// ゲームが無ければ 0 で割らずに 0
	require.Equal(t, dto.McpTurnStats{}, got.OpponentDecks[1].WentFirst)
	require.Equal(t, dto.McpTurnStats{}, got.OpponentDecks[1].WentSecond)
	require.Equal(t, dto.McpTurnStats{}, got.OpponentDecks[2].WentFirst)
	require.Equal(t, dto.McpTurnStats{}, got.OpponentDecks[2].WentSecond)
}

func TestNewMcpGetStatsTrendOutput(t *testing.T) {
	day := func(year int, month time.Month, d int) time.Time {
		return time.Date(year, month, d, 0, 0, 0, 0, time.Local)
	}

	t.Run("月ごとは年月を区切りの名前にし範囲の最後の日は翌日から1日戻す", func(t *testing.T) {
		got := NewMcpGetStatsTrendOutput(entity.McpStatsTrendUnitMonth, day(2026, 11, 1), day(2027, 1, 1), []*entity.StatTrendBucket{
			{Start: day(2026, 11, 1)},
			// 3勝1敗1分。引き分けは「対戦の数 − 勝ち − 負け」
			{Start: day(2026, 12, 1), TotalMatches: 5, Wins: 3, Losses: 1, WinRate: 0.75},
		})

		require.Equal(t, entity.McpStatsTrendUnitMonth, got.Unit)
		require.Equal(t, "2026-11-01", got.From)
		// usecase へ渡した To(1/1)は最後の区切りの翌日。返すのは「この日を含む」最後の日
		require.Equal(t, "2026-12-31", got.To)

		require.Len(t, got.Periods, 2)
		require.Equal(t, "2026-11", got.Periods[0].Period)
		require.Equal(t, dto.McpStats{}, got.Periods[0].Result)
		require.Equal(t, "2026-12", got.Periods[1].Period)
		require.Equal(t, 5, got.Periods[1].Result.Matches)
		require.Equal(t, 3, got.Periods[1].Result.Wins)
		require.Equal(t, 1, got.Periods[1].Result.Losses)
		require.Equal(t, 1, got.Periods[1].Result.Draws)
		require.InDelta(t, 0.75, got.Periods[1].Result.WinRate, 1e-9)
	})

	t.Run("週ごとは月曜の日付を区切りの名前にする", func(t *testing.T) {
		got := NewMcpGetStatsTrendOutput(entity.McpStatsTrendUnitWeek, day(2026, 12, 28), day(2027, 1, 11), []*entity.StatTrendBucket{
			{Start: day(2026, 12, 28), TotalMatches: 1, Wins: 1, WinRate: 1},
			{Start: day(2027, 1, 4)},
		})

		require.Equal(t, entity.McpStatsTrendUnitWeek, got.Unit)
		require.Equal(t, "2026-12-28", got.From)
		// 最後の週(1/4〜)の日曜
		require.Equal(t, "2027-01-10", got.To)
		require.Equal(t, "2026-12-28", got.Periods[0].Period)
		require.Equal(t, "2027-01-04", got.Periods[1].Period)
	})

	// 区切りが1つも無くても、periods は null ではなく空の配列で返す(JSON にしたとき [] になる)。
	t.Run("区切りが無ければ空の配列で返す", func(t *testing.T) {
		got := NewMcpGetStatsTrendOutput(entity.McpStatsTrendUnitMonth, day(2026, 11, 1), day(2026, 12, 1), nil)

		require.NotNil(t, got.Periods)
		require.Empty(t, got.Periods)
	})
}

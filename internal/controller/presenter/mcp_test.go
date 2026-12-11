package presenter

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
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

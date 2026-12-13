package controller

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// testMcpDeckCards はデッキコード1つぶんのカードリスト(ポケモン・グッズ・エネルギー、ACE SPEC つき)。
func testMcpDeckCards(deckCode string) *entity.McpDeckCards {
	return &entity.McpDeckCards{
		DeckCode: deckCode,
		Version:  &entity.McpDeckCodeVersion{DeckId: "deck-1", DeckName: "リザードン", CreatedOn: "2026-12-01", Latest: true},
		List: &entity.DeckCardList{
			TotalCards: 60,
			AceSpec:    "プライムキャッチャー",
			Sections: []*entity.DeckCardSection{
				{Category: "ポケモン", Count: 20, Cards: []*entity.DeckCardEntry{
					{Name: "ヒトカゲ", Count: 4, Attacks: []string{"ひのこ"}},
					{Name: "リザードンex", Count: 3, Ability: "れんごくしはい", Attacks: []string{"バーニングダーク"}},
					{Name: "ヒトカゲ", Count: 13, Attacks: []string{}},
				}},
				{Category: "グッズ", Count: 30, Cards: []*entity.DeckCardEntry{
					{Name: "プライムキャッチャー", Count: 1, Attacks: []string{}},
					{Name: "ネストボール", Count: 29, Attacks: []string{}},
				}},
				{Category: "エネルギー", Count: 10, Cards: []*entity.DeckCardEntry{
					{Name: "基本炎エネルギー", Count: 10, Attacks: []string{}},
				}},
			},
		},
	}
}

func TestMcpControllerDeckCards(t *testing.T) {
	const deckCode = "R3yXyy-zFOP23-MpRypy"

	t.Run("正常系_カテゴリごとのカードと登録したデッキを返し、特性とワザはポケモンだけに付く", func(t *testing.T) {
		r, mockUsecase := setup4TestMcpController(t, true)

		mockUsecase.EXPECT().GetDeckCards(gomock.Any(), testMcpUID, deckCode).Return(testMcpDeckCards(deckCode), nil)

		isError, text, structured := callMcpTool(t, r, testMcpToken, "get_deck_cards", map[string]any{"deck_code": deckCode})

		require.False(t, isError, text)
		require.JSONEq(t, `{
			"deck_code": "R3yXyy-zFOP23-MpRypy",
			"official_deck_url": "https://www.pokemon-card.com/deck/confirm.html/deckID/R3yXyy-zFOP23-MpRypy/",
			"version": {"deck_id": "deck-1", "deck_name": "リザードン", "created_on": "2026-12-01", "latest": true},
			"total_cards": 60,
			"ace_spec": "プライムキャッチャー",
			"sections": [
				{"category": "ポケモン", "count": 20, "cards": [
					{"name": "ヒトカゲ", "count": 4, "attacks": ["ひのこ"]},
					{"name": "リザードンex", "count": 3, "ability": "れんごくしはい", "attacks": ["バーニングダーク"]},
					{"name": "ヒトカゲ", "count": 13}
				]},
				{"category": "グッズ", "count": 30, "cards": [
					{"name": "プライムキャッチャー", "count": 1},
					{"name": "ネストボール", "count": 29}
				]},
				{"category": "エネルギー", "count": 10, "cards": [{"name": "基本炎エネルギー", "count": 10}]}
			]
		}`, string(structured))
		require.JSONEq(t, string(structured), text)
	})

	t.Run("正常系_ACE_SPECが無ければ項目ごと省き、前後の空白は落として引く", func(t *testing.T) {
		r, mockUsecase := setup4TestMcpController(t, true)

		cards := testMcpDeckCards(deckCode)
		cards.List.AceSpec = ""
		cards.Version.Latest = false
		mockUsecase.EXPECT().GetDeckCards(gomock.Any(), testMcpOtherUID, deckCode).Return(cards, nil)

		isError, text, structured := callMcpTool(t, r, testMcpOtherToken, "get_deck_cards", map[string]any{"deck_code": "  " + deckCode + "\n"})

		require.False(t, isError, text)
		require.NotContains(t, string(structured), "ace_spec")
		require.Contains(t, string(structured), `"latest":false`)
	})

	t.Run("異常系_形式の正しくないコードは、usecaseを呼ばずに直し方を返す", func(t *testing.T) {
		for _, code := range []string{
			"",
			"   ",
			"../../users",
			"aaaaaa/bbbbbb",
			"R3yXyy-zFOP23-MpRypy-xxxxx", // 21 文字を超える
			"R3yXyy%2FzFOP23",            // 区切りに使える文字以外
			"ＲＳＴＵＶＷ-ＸＹＺ",                 // 全角
		} {
			t.Run(fmt.Sprintf("%q", code), func(t *testing.T) {
				r, mockUsecase := setup4TestMcpController(t, true)
				// 期待していない呼び出しを gomock に任せると、ハンドラの goroutine で Fatalf が呼ばれて
				// テストが返らなくなる。呼ばれたら印を付けて失敗を返し、あとで確かめる
				var called atomic.Bool
				mockUsecase.EXPECT().GetDeckCards(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
					func(context.Context, string, string) (*entity.McpDeckCards, error) {
						called.Store(true)
						return nil, errors.New("usecase を呼んではいけない")
					},
				).AnyTimes()

				isError, text, _ := callMcpTool(t, r, testMcpToken, "get_deck_cards", map[string]any{"deck_code": code})

				require.True(t, isError)
				require.Contains(t, text, "deck_code が正しくありません")
				require.False(t, called.Load(), "形式の正しくないコードで usecase を呼んだ")
			})
		}
	})

	t.Run("異常系_理由ごとに、AIエージェントが次にすることの分かる文言を返す", func(t *testing.T) {
		tests := []struct {
			name string
			err  error
			want string
		}{
			{"本人のデッキに無い", apperror.ErrRecordNotFound, "利用者のデッキに登録されていません"},
			{"公式サイトに無い", apperror.ErrDeckCodeInvalid, "公式サイトに、このデッキコードのデッキが見つかりませんでした"},
			// 原因を1つに言い切らず(上流の 500 は一時的な障害でも出る)、公式サイトのページを案内する
			{"デッキとして読めない", apperror.ErrDeckUnreadable, "読み取れないことがあります。カードの内訳は、公式サイトのデッキページ(https://www.pokemon-card.com/deck/confirm.html/deckID/R3yXyy-zFOP23-MpRypy/)で確認できます"},
			{"時間切れ", &url.Error{Op: "Get", URL: "https://example.com", Err: context.DeadlineExceeded}, "少し時間をおいて"},
			{"そのほかの失敗", errors.New("deckcard-api responded with 503"), mcpInternalErrorMessage},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				r, mockUsecase := setup4TestMcpController(t, true)

				mockUsecase.EXPECT().GetDeckCards(gomock.Any(), testMcpUID, deckCode).Return(nil, tt.err)

				isError, text, _ := callMcpTool(t, r, testMcpToken, "get_deck_cards", map[string]any{"deck_code": deckCode})

				require.True(t, isError)
				require.Contains(t, text, tt.want)
				// 中のエラー(上流の状態コードなど)は外へ出さない
				require.NotContains(t, text, "deckcard-api")
				require.NotContains(t, text, "example.com")
			})
		}
	})

	t.Run("異常系_同時に走らせる数を超えたら、usecaseを呼ばずに混み合っている旨を返し、枠が空けば通る", func(t *testing.T) {
		deckCode := "R3yXyy-zFOP23-MpRypy"
		r, mockUsecase := setup4TestMcpController(t, true)
		var calls atomic.Int32
		mockUsecase.EXPECT().GetDeckCards(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
			func(context.Context, string, string) (*entity.McpDeckCards, error) {
				calls.Add(1)
				return testMcpDeckCards(deckCode), nil
			},
		).AnyTimes()

		// 上流を待っている呼び出しで枠が埋まっている状態を作る
		for i := 0; i < mcpDeckCardsConcurrency; i++ {
			mcpDeckCardsSlots <- struct{}{}
		}
		released := false
		release := func() {
			if !released {
				released = true
				for i := 0; i < mcpDeckCardsConcurrency; i++ {
					<-mcpDeckCardsSlots
				}
			}
		}
		t.Cleanup(release)

		isError, text, _ := callMcpTool(t, r, testMcpToken, "get_deck_cards", map[string]any{"deck_code": deckCode})
		require.True(t, isError)
		require.Contains(t, text, mcpBusyMessage)
		require.Zero(t, calls.Load(), "枠が埋まっているのに usecase を呼んだ")

		// ほかのツールは、この枠に関係なく通る
		mockUsecase.EXPECT().ListPeriods(gomock.Any()).Return(&entity.McpPeriods{}, nil)
		isError, _, _ = callMcpTool(t, r, testMcpToken, "list_environments", map[string]any{})
		require.False(t, isError)

		release()
		isError, _, _ = callMcpTool(t, r, testMcpToken, "get_deck_cards", map[string]any{"deck_code": deckCode})
		require.False(t, isError)
		require.EqualValues(t, 1, calls.Load())
		// 使い終わった枠は返っている
		require.Empty(t, mcpDeckCardsSlots)
	})

	t.Run("異常系_知らない引数は受け付けない", func(t *testing.T) {
		r, _ := setup4TestMcpController(t, true)

		isError, _, _ := callMcpTool(t, r, testMcpToken, "get_deck_cards", map[string]any{"deck_code": deckCode, "user_id": testMcpOtherUID})

		require.True(t, isError)
	})
}

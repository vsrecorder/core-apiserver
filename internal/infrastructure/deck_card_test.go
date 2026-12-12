package infrastructure

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

func TestDeckCardFindAceSpec(t *testing.T) {
	t.Run("正常系_card_idが数値で返っても文字列として受ける", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "/api/v1beta/deckcards/cYGaDx-IOYQzZ-8cJYx8/acespec", r.URL.Path)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"card_id":46197,"card_name":"パーフェクトミキサー","detail_url":"https://example.com","image_url":"https://example.com/a.jpg"}`))
		}))
		defer server.Close()

		card, err := NewDeckCard(server.URL).FindAceSpec(context.Background(), "cYGaDx-IOYQzZ-8cJYx8")

		require.NoError(t, err)
		require.NotNil(t, card)
		require.Equal(t, "46197", card.CardId)
		require.Equal(t, "パーフェクトミキサー", card.CardName)
		require.Equal(t, "https://example.com/a.jpg", card.ImageURL)
	})

	t.Run("正常系_204は該当なし", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		defer server.Close()

		card, err := NewDeckCard(server.URL).FindAceSpec(context.Background(), "kVkFF5-pQ2sZa-VFVfkV")

		require.NoError(t, err)
		require.Nil(t, card)
	})

	t.Run("異常系_5xxはエラーを返す", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer server.Close()

		_, err := NewDeckCard(server.URL).FindAceSpec(context.Background(), "kVkFF5-pQ2sZa-VFVfkV")

		require.Error(t, err)
	})
}

// deckCardDetailBody は deckcard-api の detail の応答(本番の形をそのまま縮めたもの)。
// 空のカテゴリ(テクニカルマシン・スタジアム)と、card_*_count の枚数の項目を含む。
const deckCardDetailBody = `{
	"card_pke": [
		{"card_id": 50253, "card_name": "ヒトモシ", "card_count": 4, "detail_url": "https://example.com/1", "image_url": "https://example.com/1.jpg", "ability": "", "attacks": ["おにび"]},
		{"card_id": 50255, "card_name": "シャンデラex", "card_count": 3, "ability": "ゆらめくほのお", "attacks": ["", "ファントムフレイム"]}
	],
	"card_pke_count": 7,
	"card_gds": [{"card_id": 49378, "card_name": "ポケパッド", "card_count": 4}],
	"card_gds_count": 4,
	"card_tool": [{"card_id": 1, "card_name": "ヒーローマント", "card_count": 1}],
	"card_tool_count": 1,
	"card_tech": [],
	"card_tech_count": 0,
	"card_sup": [{"card_id": 2, "card_name": "博士の研究", "card_count": 4}],
	"card_sup_count": 4,
	"card_sta": [],
	"card_sta_count": 0,
	"card_ene": [{"card_id": 3, "card_name": "基本炎エネルギー", "card_count": 44}, {"card_id": 4, "card_name": "数えない行", "card_count": 0}],
	"card_ene_count": 44,
	"card_acespec": {"card_id": 1, "card_name": "ヒーローマント"}
}`

func TestDeckCardFindDeckCardList(t *testing.T) {
	const deckCode = "R3yXyy-zFOP23-MpRypy"

	serve := func(t *testing.T, status int, body string) string {
		t.Helper()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "/api/v1beta/deckcards/"+deckCode+"/detail", r.URL.Path)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(server.Close)
		return server.URL
	}

	t.Run("正常系_公式サイトの並びのカテゴリで、空のカテゴリと0枚の行を除いて返す", func(t *testing.T) {
		list, err := NewDeckCard(serve(t, http.StatusOK, deckCardDetailBody)).FindDeckCardList(context.Background(), deckCode)

		require.NoError(t, err)
		require.Equal(t, &entity.DeckCardList{
			TotalCards: 60,
			AceSpec:    "ヒーローマント",
			Sections: []*entity.DeckCardSection{
				{Category: "ポケモン", Count: 7, Cards: []*entity.DeckCardEntry{
					{Name: "ヒトモシ", Count: 4, Attacks: []string{"おにび"}},
					// 空のワザの名前は落とす
					{Name: "シャンデラex", Count: 3, Ability: "ゆらめくほのお", Attacks: []string{"ファントムフレイム"}},
				}},
				{Category: "グッズ", Count: 4, Cards: []*entity.DeckCardEntry{{Name: "ポケパッド", Count: 4, Attacks: []string{}}}},
				{Category: "ポケモンのどうぐ", Count: 1, Cards: []*entity.DeckCardEntry{{Name: "ヒーローマント", Count: 1, Attacks: []string{}}}},
				{Category: "サポート", Count: 4, Cards: []*entity.DeckCardEntry{{Name: "博士の研究", Count: 4, Attacks: []string{}}}},
				{Category: "エネルギー", Count: 44, Cards: []*entity.DeckCardEntry{{Name: "基本炎エネルギー", Count: 44, Attacks: []string{}}}},
			},
		}, list)
	})

	t.Run("正常系_ACE_SPECが無ければ空文字", func(t *testing.T) {
		list, err := NewDeckCard(serve(t, http.StatusOK, `{"card_ene": [{"card_name": "基本草エネルギー", "card_count": 60}]}`)).
			FindDeckCardList(context.Background(), deckCode)

		require.NoError(t, err)
		require.Equal(t, "", list.AceSpec)
		require.Equal(t, 60, list.TotalCards)
	})

	t.Run("異常系_状態コードごとに理由を分ける", func(t *testing.T) {
		tests := []struct {
			status int
			want   error
		}{
			{http.StatusNotFound, apperror.ErrDeckCodeInvalid},
			{http.StatusBadRequest, apperror.ErrDeckCodeInvalid},
			{http.StatusInternalServerError, apperror.ErrDeckUnreadable},
		}
		for _, tt := range tests {
			_, err := NewDeckCard(serve(t, tt.status, `{}`)).FindDeckCardList(context.Background(), deckCode)
			require.ErrorIs(t, err, tt.want, tt.status)
		}

		// 届かない側の失敗(混雑・入れ替え中)は、利用者のデッキの事情と混ぜない
		for _, status := range []int{http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusTooManyRequests, http.StatusNoContent} {
			_, err := NewDeckCard(serve(t, status, `{}`)).FindDeckCardList(context.Background(), deckCode)
			require.Error(t, err, status)
			require.NotErrorIs(t, err, apperror.ErrDeckCodeInvalid, status)
			require.NotErrorIs(t, err, apperror.ErrDeckUnreadable, status)
		}
	})

	t.Run("異常系_200でもカードが1枚も無い応答はデッキとして読めない", func(t *testing.T) {
		for _, body := range []string{`{}`, `{"card_pke": [], "card_pke_count": 0}`, `{"card_pke": null}`} {
			_, err := NewDeckCard(serve(t, http.StatusOK, body)).FindDeckCardList(context.Background(), deckCode)
			require.ErrorIs(t, err, apperror.ErrDeckUnreadable, body)
		}
	})

	t.Run("異常系_壊れた応答と大きすぎる応答はエラー", func(t *testing.T) {
		for _, body := range []string{
			`<html>busy</html>`,
			`{"card_pke": {"card_name": "配列でない"}}`,
			`{"card_ene": [{"card_name": "x", "card_count": 60}], "card_acespec": "文字列"}`,
			`{"card_ene": [{"card_name": "` + strings.Repeat("あ", 100*1024) + `", "card_count": 60}]}`,
		} {
			_, err := NewDeckCard(serve(t, http.StatusOK, body)).FindDeckCardList(context.Background(), deckCode)
			require.Error(t, err)
			require.NotErrorIs(t, err, apperror.ErrDeckUnreadable)
		}
	})

	t.Run("異常系_呼び出し側の期限で止まる", func(t *testing.T) {
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-release
		}))
		t.Cleanup(server.Close)
		t.Cleanup(func() { close(release) })

		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()

		started := time.Now()
		_, err := NewDeckCard(server.URL).FindDeckCardList(ctx, deckCode)

		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Less(t, time.Since(started), 2*time.Second)
	})

	t.Run("正常系_デッキコードはパスの1区切りとして送る", func(t *testing.T) {
		var gotPath string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.EscapedPath()
			w.WriteHeader(http.StatusNotFound)
		}))
		t.Cleanup(server.Close)

		_, _ = NewDeckCard(server.URL).FindDeckCardList(context.Background(), "a/../b")

		require.Equal(t, "/api/v1beta/deckcards/a%2F..%2Fb/detail", gotPath)
	})
}

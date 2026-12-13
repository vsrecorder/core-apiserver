package usecase

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

func TestMcpUsecase_GetDeckCards(t *testing.T) {
	const (
		uid      = "uid-1"
		deckCode = "R3yXyy-zFOP23-MpRypy"
	)
	version := &entity.McpDeckCodeVersion{DeckId: "deck-1", DeckName: "リザードン", CreatedOn: "2026-12-01", Latest: true}
	list := &entity.DeckCardList{TotalCards: 60, Sections: []*entity.DeckCardSection{
		{Category: "エネルギー", Count: 60, Cards: []*entity.DeckCardEntry{{Name: "基本炎エネルギー", Count: 60}}},
	}}

	t.Run("正常系_本人のデッキに登録したコードなら、カードリストと登録したデッキを返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)
		ctx := context.Background()

		m.deck.EXPECT().FindVersionByDeckCodeAndUserId(ctx, deckCode, uid).Return(version, nil)
		m.deckCard.EXPECT().FindDeckCardList(ctx, deckCode).Return(list, nil)

		got, err := u.GetDeckCards(ctx, uid, deckCode)

		require.NoError(t, err)
		require.Equal(t, &entity.McpDeckCards{DeckCode: deckCode, Version: version, List: list}, got)
	})

	t.Run("異常系_本人のデッキに無いコードは、公式サイトへ問い合わせない", func(t *testing.T) {
		u, m := newMcpUsecase(t)
		ctx := context.Background()

		m.deck.EXPECT().FindVersionByDeckCodeAndUserId(ctx, deckCode, uid).Return(nil, apperror.ErrRecordNotFound)
		// m.deckCard の FindDeckCardList は呼ばれない(呼ばれると gomock が落とす)

		_, err := u.GetDeckCards(ctx, uid, deckCode)

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	})

	t.Run("異常系_持ち主の確認が失敗したら、公式サイトへ問い合わせない", func(t *testing.T) {
		u, m := newMcpUsecase(t)
		ctx := context.Background()

		dbErr := errors.New("connection refused")
		m.deck.EXPECT().FindVersionByDeckCodeAndUserId(ctx, deckCode, uid).Return(nil, dbErr)

		_, err := u.GetDeckCards(ctx, uid, deckCode)

		require.ErrorIs(t, err, dbErr)
	})

	t.Run("異常系_カードリストの失敗は理由を保ったまま返す", func(t *testing.T) {
		for _, want := range []error{apperror.ErrDeckCodeInvalid, apperror.ErrDeckUnreadable, context.DeadlineExceeded, errors.New("deckcard-api responded with 503")} {
			u, m := newMcpUsecase(t)
			ctx := context.Background()

			m.deck.EXPECT().FindVersionByDeckCodeAndUserId(ctx, deckCode, uid).Return(version, nil)
			m.deckCard.EXPECT().FindDeckCardList(ctx, deckCode).Return(nil, want)

			_, err := u.GetDeckCards(ctx, uid, deckCode)

			require.ErrorIs(t, err, want)
		}
	})
}

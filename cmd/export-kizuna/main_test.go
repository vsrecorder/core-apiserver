package main

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/kizunatool"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
)

func testPseudonymizer(t *testing.T) *kizunatool.Pseudonymizer {
	t.Helper()
	p, err := kizunatool.NewPseudonymizer([]byte("0123456789abcdef"))
	require.NoError(t, err)
	return p
}

func TestBuildExport(t *testing.T) {
	createdAt := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	decks := []deckRow{
		{Id: "deck-a1", UserId: "user-a", CreatedAt: createdAt, Sprites: []kizunatool.Sprite{{Id: "0006", Position: 1}, {Id: "0025", Position: 2}}},
		{Id: "deck-a2", UserId: "user-a", CreatedAt: createdAt.Add(time.Hour), ArchivedAt: sql.NullTime{Time: createdAt, Valid: true}},
		{Id: "deck-b1", UserId: "user-b", CreatedAt: createdAt},
		{Id: "deck-c1", UserId: "user-c", CreatedAt: createdAt},
	}

	aggregatesA := []*entity.KizunaDeckAggregate{
		{
			DeckId:        "deck-a1",
			EventDayCount: 12,
			StageCounts:   map[entity.KizunaStageKind]int{entity.KizunaStageCityLeague: 2, entity.KizunaStageGymBattle: 10},
			DeckCodeCount: 4,
			EveCodeCount:  1,
			MatchCount:    30,
			Wins:          12,
		},
		{DeckId: "deck-a2", EventDayCount: 1, StageCounts: map[entity.KizunaStageKind]int{entity.KizunaStageFreeform: 1}, DeckCodeCount: 1, MatchCount: 3, Wins: 3},
		// デッキ一覧を引いたあとに作られたデッキ（付随情報が無い）
		{DeckId: "deck-a3", StageCounts: map[entity.KizunaStageKind]int{}},
	}

	t.Run("正常系_ユーザーごとにAPIと同じ算出で書き出す", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		repo := mock_repository.NewMockKizunaInterface(ctrl)
		repo.EXPECT().FindKizunaDeckAggregates(gomock.Any(), "user-a").Return(aggregatesA, nil)
		repo.EXPECT().FindKizunaDeckAggregates(gomock.Any(), "user-b").Return(nil, errors.New("db error"))
		// 一覧を引いたあとにデッキが全部消された
		repo.EXPECT().FindKizunaDeckAggregates(gomock.Any(), "user-c").Return([]*entity.KizunaDeckAggregate{}, nil)

		pseudo := testPseudonymizer(t)
		export := buildExport(context.Background(), repo, decks, pseudo, 0)

		require.Equal(t, kizunatool.FormatVersion, export.FormatVersion)
		require.Equal(t, entity.DefaultKizunaParams(), export.Params)
		require.Equal(t, 1, export.FailedUsers, "user-b の失敗を数える")
		require.Len(t, export.Users, 1, "失敗した user-b と、デッキの無くなった user-c は入らない")

		u := export.Users[0]
		require.Equal(t, pseudo.User("user-a"), u.Id)
		require.Len(t, u.Decks, 3, "デッキは集計の側（API と同じ一覧）に合わせる")

		want := entity.CalculateKizuna(aggregatesA)
		for i, d := range u.Decks {
			require.Equal(t, pseudo.Deck(aggregatesA[i].DeckId), d.Id)
			require.Equal(t, want[i].Level, d.Level)
			require.Equal(t, kizunatool.NewMetrics(want[i].Metrics), d.Metrics)
			require.Equal(t, kizunatool.NewAggregate(aggregatesA[i]), d.Aggregate)
		}

		require.Equal(t, []kizunatool.Sprite{{Id: "0006", Position: 1}, {Id: "0025", Position: 2}}, u.Decks[0].Sprites)
		require.Empty(t, u.Decks[1].Sprites, "スプライト未設定のデッキは空")
		// 登録日は日付（JST の0時）に丸める。12:00 UTC は JST で 21:00 なので同じ日
		require.Equal(t, "2026-09-01T00:00:00+09:00", u.Decks[0].CreatedAt.Format(time.RFC3339))
		require.False(t, u.Decks[0].Archived)
		require.True(t, u.Decks[1].Archived)
		require.True(t, u.Decks[2].CreatedAt.IsZero(), "付随情報の無いデッキは登録日が空")
	})

	t.Run("正常系_元のIDはファイルに入らない", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		repo := mock_repository.NewMockKizunaInterface(ctrl)
		repo.EXPECT().FindKizunaDeckAggregates(gomock.Any(), gomock.Any()).Return(aggregatesA, nil).AnyTimes()

		export := buildExport(context.Background(), repo, decks[:2], testPseudonymizer(t), 0)

		path := t.TempDir() + "/kizuna.json"
		require.NoError(t, kizunatool.WriteFile(path, export))
		got, err := kizunatool.ReadFile(path)
		require.NoError(t, err)
		for _, u := range got.Users {
			require.NotContains(t, u.Id, "user-a")
			for _, d := range u.Decks {
				require.NotContains(t, d.Id, "deck-")
			}
		}
	})

	t.Run("正常系_デッキが無ければ空", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		repo := mock_repository.NewMockKizunaInterface(ctrl)

		export := buildExport(context.Background(), repo, nil, testPseudonymizer(t), 0)
		require.Empty(t, export.Users)
		require.Equal(t, 0, export.FailedUsers)
	})
}

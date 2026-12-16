package usecase

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
)

type mcpUsecaseMocks struct {
	record                   *mock_repository.MockMcpRecordInterface
	deck                     *mock_repository.MockMcpDeckInterface
	matchSearch              *mock_repository.MockMcpMatchInterface
	match                    *mock_repository.MockMatchInterface
	spriteName               *mock_repository.MockPokemonSpriteNameInterface
	userStat                 *mock_repository.MockUserStatInterface
	deckUsageStat            *mock_repository.MockDeckUsageStatInterface
	opponentDeckUsageStat    *mock_repository.MockOpponentDeckUsageStatInterface
	userStatHistory          *mock_repository.MockUserStatHistoryInterface
	environment              *mock_repository.MockEnvironmentInterface
	officialEventEnvironment *mock_repository.MockOfficialEventEnvironmentInterface
	championshipSeries       *mock_repository.MockChampionshipSeriesInterface
	userGym                  *mock_repository.MockUserGymInterface
	officialEvent            *mock_repository.MockOfficialEventInterface
	designation              *mcpFakeDesignation
	user                     *mock_repository.MockUserInterface
	userPlayer               *mock_repository.MockUserPlayerInterface
	deckCard                 *mock_repository.MockDeckCardInterface
}

// mcpFakeDesignation は称号の usecase の代わり。mock_usecase はこのパッケージを import するので
// ここでは使えない。getByUserId を入れていないテストで呼ばれたら失敗させる。
type mcpFakeDesignation struct {
	t                 *testing.T
	getByUserId       func(userId string, season string) (*UserDesignationView, error)
	getRankStats      func(season string) (*DesignationRankStatsView, error)
	getAllDefinitions func() ([]*entity.Designation, error)
	// rankStatsCtx は、最後の GetRankStats の呼び出しに渡された ctx
	rankStatsCtx atomic.Pointer[context.Context]
}

func (f *mcpFakeDesignation) GetAllDefinitions(context.Context) ([]*entity.Designation, error) {
	if f.getAllDefinitions == nil {
		f.t.Error("想定していない GetAllDefinitions の呼び出し")
		return nil, errors.New("unexpected call")
	}

	return f.getAllDefinitions()
}

func (f *mcpFakeDesignation) GetByUserId(_ context.Context, userId string, season string) (*UserDesignationView, error) {
	if f.getByUserId == nil {
		f.t.Fatal("想定していない GetByUserId の呼び出し")
	}

	return f.getByUserId(userId, season)
}

func (f *mcpFakeDesignation) GetRankStats(ctx context.Context, season string) (*DesignationRankStatsView, error) {
	f.rankStatsCtx.Store(&ctx)

	if f.getRankStats == nil {
		// 別のゴルーチンから呼ばれることがあるので、Fatal ではなく Error にする
		f.t.Error("想定していない GetRankStats の呼び出し")
		return nil, errors.New("unexpected call")
	}

	return f.getRankStats(season)
}

func newMcpUsecase(t *testing.T) (McpInterface, *mcpUsecaseMocks) {
	t.Helper()

	mockCtrl := gomock.NewController(t)
	m := &mcpUsecaseMocks{
		record:                   mock_repository.NewMockMcpRecordInterface(mockCtrl),
		deck:                     mock_repository.NewMockMcpDeckInterface(mockCtrl),
		matchSearch:              mock_repository.NewMockMcpMatchInterface(mockCtrl),
		match:                    mock_repository.NewMockMatchInterface(mockCtrl),
		spriteName:               mock_repository.NewMockPokemonSpriteNameInterface(mockCtrl),
		userStat:                 mock_repository.NewMockUserStatInterface(mockCtrl),
		deckUsageStat:            mock_repository.NewMockDeckUsageStatInterface(mockCtrl),
		opponentDeckUsageStat:    mock_repository.NewMockOpponentDeckUsageStatInterface(mockCtrl),
		userStatHistory:          mock_repository.NewMockUserStatHistoryInterface(mockCtrl),
		environment:              mock_repository.NewMockEnvironmentInterface(mockCtrl),
		officialEventEnvironment: mock_repository.NewMockOfficialEventEnvironmentInterface(mockCtrl),
		championshipSeries:       mock_repository.NewMockChampionshipSeriesInterface(mockCtrl),
		userGym:                  mock_repository.NewMockUserGymInterface(mockCtrl),
		officialEvent:            mock_repository.NewMockOfficialEventInterface(mockCtrl),
		designation:              &mcpFakeDesignation{t: t},
		user:                     mock_repository.NewMockUserInterface(mockCtrl),
		userPlayer:               mock_repository.NewMockUserPlayerInterface(mockCtrl),
		deckCard:                 mock_repository.NewMockDeckCardInterface(mockCtrl),
	}

	return NewMcp(
		m.record, m.deck, m.matchSearch, m.match, m.spriteName,
		m.userStat, m.deckUsageStat, m.opponentDeckUsageStat, m.userStatHistory,
		m.environment, m.officialEventEnvironment, m.championshipSeries,
		m.userGym, m.officialEvent,
		m.designation, m.user, m.userPlayer, m.deckCard,
	), m
}

// mcpRecords は ID が rec-1, rec-2, ... の記録を n 件作る。対戦した日は 12/31 から1日ずつ遡る。
func mcpRecords(n int) []*entity.McpRecord {
	records := make([]*entity.McpRecord, 0, n)
	for i := 1; i <= n; i++ {
		records = append(records, &entity.McpRecord{
			ID:        fmt.Sprintf("rec-%d", i),
			EventDate: fmt.Sprintf("2026-12-%02d", 32-i),
		})
	}

	return records
}

func mcpRecordIds(records []*entity.McpRecord) []string {
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.ID)
	}

	return ids
}

func TestMcpUsecase(t *testing.T) {
	const uid = "user-1"

	t.Run("ListRecords_正常系_続きが無ければ全件を集計つきで返しカーソルは無い", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		records := mcpRecords(2)

		// 続きの有無を知るため、指定の件数より1件多く引く
		m.record.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).DoAndReturn(
			func(_ context.Context, _ string, filter *entity.McpRecordFilter) ([]*entity.McpRecord, error) {
				require.Equal(t, 6, filter.Limit)
				require.Equal(t, "2026-12-01", filter.From)
				return records, nil
			},
		)
		// 集計は必ず本人の uid を添えて引く(他人の記録 ID が紛れても数えない)
		m.match.EXPECT().FindSummariesByRecordIds(gomock.Any(), uid, []string{"rec-1", "rec-2"}).Return(
			[]*entity.MatchSummary{
				{RecordId: "rec-2", Total: 1, Wins: 0, Losses: 1},
				{RecordId: "rec-1", Total: 4, Wins: 3, Losses: 1},
			}, nil,
		)

		filter := &entity.McpRecordFilter{From: "2026-12-01", Limit: 5}
		got, next, err := u.ListRecords(context.Background(), uid, filter)

		require.NoError(t, err)
		require.Nil(t, next)
		require.Len(t, got, 2)
		// 集計は返ってきた順に関係なく、記録 ID で突き合わせる
		require.Equal(t, 3, got[0].Summary.Wins)
		require.Equal(t, 1, got[1].Summary.Losses)
		// 呼び出し元の filter は書き換えない
		require.Equal(t, 5, filter.Limit)
	})

	t.Run("ListRecords_正常系_1件多く返ってきたら切り詰めて最後の記録をカーソルにする", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.record.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return(mcpRecords(3), nil)
		// 切り詰めたあとの2件だけを集計する
		m.match.EXPECT().FindSummariesByRecordIds(gomock.Any(), uid, []string{"rec-1", "rec-2"}).Return(nil, nil)

		got, next, err := u.ListRecords(context.Background(), uid, &entity.McpRecordFilter{Limit: 2})

		require.NoError(t, err)
		require.Equal(t, []string{"rec-1", "rec-2"}, mcpRecordIds(got))
		// カーソルは「返した最後の記録」。3件目(返していない)を指すと、次のページで1件飛ぶ
		require.Equal(t, &entity.McpRecordCursor{EventDate: "2026-12-30", ID: "rec-2"}, next)
	})

	t.Run("ListRecords_正常系_対戦した日が未設定の記録が最後ならカーソルの日付は空になる", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		records := mcpRecords(2)
		records[0].EventDate = ""

		m.record.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return(records, nil)
		m.match.EXPECT().FindSummariesByRecordIds(gomock.Any(), uid, []string{"rec-1"}).Return(nil, nil)

		_, next, err := u.ListRecords(context.Background(), uid, &entity.McpRecordFilter{Limit: 1})

		require.NoError(t, err)
		require.Equal(t, &entity.McpRecordCursor{EventDate: "", ID: "rec-1"}, next)
	})

	t.Run("ListRecords_正常系_件数は既定値と上限に丸める", func(t *testing.T) {
		tests := []struct {
			name      string
			limit     int
			wantQuery int
		}{
			{"未指定は既定の件数", 0, McpRecordsDefaultLimit + 1},
			{"負の値は既定の件数", -1, McpRecordsDefaultLimit + 1},
			{"上限ちょうど", McpRecordsMaxLimit, McpRecordsMaxLimit + 1},
			{"上限を超えたら上限", 1000, McpRecordsMaxLimit + 1},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				u, m := newMcpUsecase(t)

				m.record.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).DoAndReturn(
					func(_ context.Context, _ string, filter *entity.McpRecordFilter) ([]*entity.McpRecord, error) {
						require.Equal(t, tt.wantQuery, filter.Limit)
						return nil, nil
					},
				)

				_, _, err := u.ListRecords(context.Background(), uid, &entity.McpRecordFilter{Limit: tt.limit})

				require.NoError(t, err)
			})
		}
	})

	t.Run("ListRecords_正常系_絞り込みとカーソルをそのままリポジトリへ渡す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		cursor := &entity.McpRecordCursor{EventDate: "2026-11-15", ID: "rec-x"}

		m.record.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).DoAndReturn(
			func(_ context.Context, _ string, filter *entity.McpRecordFilter) ([]*entity.McpRecord, error) {
				require.Equal(t, "2026-11-01", filter.From)
				require.Equal(t, "2026-11-30", filter.To)
				require.Equal(t, "deck-1", filter.DeckId)
				require.Equal(t, entity.McpEventTypeOfficial, filter.EventType)
				require.Equal(t, "シティリーグ", filter.EventCategory)
				require.Equal(t, cursor, filter.Cursor)
				return nil, nil
			},
		)

		_, _, err := u.ListRecords(context.Background(), uid, &entity.McpRecordFilter{
			From: "2026-11-01", To: "2026-11-30", DeckId: "deck-1", EventType: entity.McpEventTypeOfficial, EventCategory: "シティリーグ", Cursor: cursor,
		})

		require.NoError(t, err)
	})

	t.Run("ListRecords_正常系_記録が無ければ集計を引かない", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		// FindSummariesByRecordIds の EXPECT を置かないので、引けば gomock が落とす
		m.record.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return([]*entity.McpRecord{}, nil)

		got, next, err := u.ListRecords(context.Background(), uid, &entity.McpRecordFilter{})

		require.NoError(t, err)
		require.Empty(t, got)
		require.Nil(t, next)
	})

	t.Run("ListRecords_異常系_記録の取得エラーをそのまま返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.record.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return(nil, errors.New("db down"))

		_, _, err := u.ListRecords(context.Background(), uid, &entity.McpRecordFilter{})

		require.Error(t, err)
	})

	t.Run("ListRecords_異常系_集計の取得エラーなら記録も返さない", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.record.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return(mcpRecords(1), nil)
		m.match.EXPECT().FindSummariesByRecordIds(gomock.Any(), uid, gomock.Any()).Return(nil, errors.New("db down"))

		got, _, err := u.ListRecords(context.Background(), uid, &entity.McpRecordFilter{})

		// 集計の無い記録を返すと、AI が「0勝0敗」と読んでしまう
		require.Error(t, err)
		require.Nil(t, got)
	})

	t.Run("GetRecord_正常系_記録と対戦とスプライトの名前を返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		record := &entity.McpRecord{ID: "rec-1", EventDate: "2026-12-01"}
		first := &entity.Match{ID: "mat-1", UserId: uid, PokemonSprites: []*entity.PokemonSprite{{ID: "0006"}, {ID: "0025"}}}
		second := &entity.Match{ID: "mat-2", UserId: uid, PokemonSprites: []*entity.PokemonSprite{{ID: "0006"}}}

		// 持ち主の確認を兼ねるので、記録は必ず uid を添えて引く
		m.record.EXPECT().FindByIdAndUserId(gomock.Any(), "rec-1", uid).Return(record, nil)
		m.match.EXPECT().FindSummariesByRecordIds(gomock.Any(), uid, []string{"rec-1"}).Return(
			[]*entity.MatchSummary{{RecordId: "rec-1", Total: 2, Wins: 1, Losses: 1}}, nil,
		)
		// 対戦は、対戦の検索と同じ読み取りで引く。uid を添え、記録だけで絞り、件数は上限までにする
		// (上限なしで読むと、作り込んだ記録1件で API サーバのメモリを使い切れる)。
		// 対戦・ゲーム・タグの持ち主の絞り込みと並び順は、このリポジトリが受け持つ
		m.matchSearch.EXPECT().FindByUserId(gomock.Any(), uid, &entity.McpMatchFilter{
			RecordId: "rec-1",
			Limit:    entity.McpRecordMatchesMaxCount,
		}).Return(
			[]*entity.McpMatchHit{
				{Record: record, Order: 1, Match: first},
				{Record: record, Order: 2, Match: second},
			}, nil, nil,
		)
		// 同じスプライトが複数の対戦に出ても、名前を引く ID は重複させない
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), []string{"0006", "0025"}).Return(
			map[string]string{"0006": "リザードン", "0025": "ピカチュウ"}, nil,
		)

		got, err := u.GetRecord(context.Background(), uid, "rec-1")

		require.NoError(t, err)
		require.Same(t, record, got.Record)
		require.Equal(t, 2, got.Record.Summary.Total)
		// リポジトリが返した順(記録の中の並び順)のまま返す
		require.Equal(t, []*entity.Match{first, second}, got.Matches)
		require.Equal(t, "リザードン", got.PokemonSpriteNames["0006"])
		// 続きの位置が返らなければ、対戦は全部入っている
		require.False(t, got.MatchesTruncated)
	})

	t.Run("GetRecord_正常系_対戦が上限を超える記録は上限までを返し省いたことを知らせる", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		record := &entity.McpRecord{ID: "rec-1"}
		match := &entity.Match{ID: "mat-1", UserId: uid}

		m.record.EXPECT().FindByIdAndUserId(gomock.Any(), "rec-1", uid).Return(record, nil)
		m.match.EXPECT().FindSummariesByRecordIds(gomock.Any(), uid, []string{"rec-1"}).Return(
			[]*entity.MatchSummary{{RecordId: "rec-1", Total: 250}}, nil,
		)
		// リポジトリは、上限を超える対戦があるときだけ続きの位置を返す
		m.matchSearch.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return(
			[]*entity.McpMatchHit{{Record: record, Order: 1, Match: match}},
			&entity.McpMatchCursor{},
			nil,
		)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), []string{}).Return(map[string]string{}, nil)

		got, err := u.GetRecord(context.Background(), uid, "rec-1")

		require.NoError(t, err)
		require.Equal(t, []*entity.Match{match}, got.Matches)
		// 勝敗の集計は全対戦のまま(省いた対戦も数に入る)
		require.Equal(t, 250, got.Record.Summary.Total)
		require.True(t, got.MatchesTruncated)
	})

	t.Run("GetRecord_正常系_対戦がまだ無い記録は空の対戦一覧で返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.record.EXPECT().FindByIdAndUserId(gomock.Any(), "rec-1", uid).Return(&entity.McpRecord{ID: "rec-1"}, nil)
		m.match.EXPECT().FindSummariesByRecordIds(gomock.Any(), uid, []string{"rec-1"}).Return(
			[]*entity.MatchSummary{{RecordId: "rec-1"}}, nil,
		)
		m.matchSearch.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return([]*entity.McpMatchHit{}, nil, nil)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), []string{}).Return(map[string]string{}, nil)

		got, err := u.GetRecord(context.Background(), uid, "rec-1")

		// 記録はあるので、「存在しない記録」にしてはいけない
		require.NoError(t, err)
		require.NotNil(t, got.Matches)
		require.Empty(t, got.Matches)
	})

	t.Run("GetRecord_異常系_他人の記録や存在しない記録は対戦を引かずに見つからないを返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		// 対戦・集計・スプライトの EXPECT を置かないので、引けば gomock が落とす
		m.record.EXPECT().FindByIdAndUserId(gomock.Any(), "rec-other", uid).Return(nil, apperror.ErrRecordNotFound)

		got, err := u.GetRecord(context.Background(), uid, "rec-other")

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, got)
	})

	t.Run("GetRecord_異常系_対戦の取得エラーをそのまま返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		dbDown := errors.New("db down")
		m.record.EXPECT().FindByIdAndUserId(gomock.Any(), "rec-1", uid).Return(&entity.McpRecord{ID: "rec-1"}, nil)
		m.match.EXPECT().FindSummariesByRecordIds(gomock.Any(), uid, gomock.Any()).Return(nil, nil)
		m.matchSearch.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return(nil, nil, dbDown)

		got, err := u.GetRecord(context.Background(), uid, "rec-1")

		require.ErrorIs(t, err, dbDown)
		require.Nil(t, got)
	})

	t.Run("GetRecord_異常系_スプライトの名前の取得エラーをそのまま返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.record.EXPECT().FindByIdAndUserId(gomock.Any(), "rec-1", uid).Return(&entity.McpRecord{ID: "rec-1"}, nil)
		m.match.EXPECT().FindSummariesByRecordIds(gomock.Any(), uid, gomock.Any()).Return(nil, nil)
		m.matchSearch.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return(
			[]*entity.McpMatchHit{{Order: 1, Match: &entity.Match{ID: "mat-1", UserId: uid}}}, nil, nil,
		)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Any()).Return(nil, errors.New("db down"))

		_, err := u.GetRecord(context.Background(), uid, "rec-1")

		require.Error(t, err)
	})
}

// mcpDecks は ID が deck-09, deck-08, ... と新しい順に並んだデッキを n 件作る。
func mcpDecks(n int) []*entity.McpDeck {
	decks := make([]*entity.McpDeck, 0, n)
	for i := n; i >= 1; i-- {
		decks = append(decks, &entity.McpDeck{ID: fmt.Sprintf("deck-%02d", i), PokemonSpriteIds: []string{}})
	}

	return decks
}

func TestMcpUsecase_Decks(t *testing.T) {
	const uid = "user-1"

	t.Run("ListDecks_正常系_続きが無ければ全件にポケモンの名前を付けて返しカーソルは無い", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		decks := []*entity.McpDeck{
			{ID: "deck-2", PokemonSpriteIds: []string{"0006", "0025"}},
			{ID: "deck-1", PokemonSpriteIds: []string{"0006", "9999"}},
			{ID: "deck-0", PokemonSpriteIds: []string{}},
		}

		m.deck.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return(decks, nil)
		// 同じスプライトが複数のデッキに出ても、名前を引く ID は重複させない
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), []string{"0006", "0025", "9999"}).Return(
			map[string]string{"0006": "リザードン", "0025": "ピカチュウ"}, nil,
		)

		got, next, err := u.ListDecks(context.Background(), uid, &entity.McpDeckFilter{})

		require.NoError(t, err)
		require.Empty(t, next)
		require.Len(t, got, 3)
		require.Equal(t, []string{"リザードン", "ピカチュウ"}, got[0].PokemonNames)
		// マスタに名前の無いスプライトは落とす
		require.Equal(t, []string{"リザードン"}, got[1].PokemonNames)
		require.Equal(t, []string{}, got[2].PokemonNames)
	})

	t.Run("ListDecks_正常系_1件多く返ってきたら切り詰めて最後のデッキのIDをカーソルにする", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.deck.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return(mcpDecks(4), nil)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Any()).Return(map[string]string{}, nil)

		got, next, err := u.ListDecks(context.Background(), uid, &entity.McpDeckFilter{Limit: 3})

		require.NoError(t, err)
		require.Len(t, got, 3)
		// 4件目(deck-01)は「続きがある」ことを知るためだけに引いたもので、返さない
		require.Equal(t, "deck-02", got[2].ID)
		require.Equal(t, "deck-02", next)
	})

	t.Run("ListDecks_正常系_件数は既定値と上限に丸め絞り込みはそのまま渡す", func(t *testing.T) {
		tests := []struct {
			name  string
			limit int
			want  int
		}{
			{"指定なしは既定の50件", 0, McpDecksDefaultLimit + 1},
			{"負の値は既定の50件", -1, McpDecksDefaultLimit + 1},
			{"指定どおり", 7, 8},
			{"上限ちょうど", 100, 101},
			{"上限を超えたら100件", 1000, McpDecksMaxLimit + 1},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				u, m := newMcpUsecase(t)

				filter := &entity.McpDeckFilter{IncludeArchived: true, Limit: tt.limit, Cursor: "deck-50"}

				m.deck.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).DoAndReturn(
					func(_ context.Context, _ string, got *entity.McpDeckFilter) ([]*entity.McpDeck, error) {
						require.Equal(t, tt.want, got.Limit)
						require.True(t, got.IncludeArchived)
						require.Equal(t, "deck-50", got.Cursor)
						return []*entity.McpDeck{}, nil
					},
				)
				m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), []string{}).Return(map[string]string{}, nil)

				_, _, err := u.ListDecks(context.Background(), uid, filter)

				require.NoError(t, err)
				// 呼び出し元の条件は書き換えない
				require.Equal(t, tt.limit, filter.Limit)
			})
		}
	})

	t.Run("ListDecks_異常系_デッキや名前の取得エラーをそのまま返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)
		m.deck.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return(nil, errors.New("db down"))

		got, _, err := u.ListDecks(context.Background(), uid, &entity.McpDeckFilter{})
		require.Error(t, err)
		require.Nil(t, got)

		u, m = newMcpUsecase(t)
		m.deck.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return(mcpDecks(1), nil)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Any()).Return(nil, errors.New("db down"))

		got, _, err = u.ListDecks(context.Background(), uid, &entity.McpDeckFilter{})
		require.Error(t, err)
		require.Nil(t, got)
	})

	t.Run("GetDeck_正常系_バージョンに成績とポケモンの名前を付けて返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		deck := &entity.McpDeck{ID: "deck-1", PokemonSpriteIds: []string{"0006"}}
		versions := []*entity.McpDeckVersion{
			{ID: "dc-3", PokemonSpriteIds: []string{"0025"}},
			{ID: "dc-2", PokemonSpriteIds: []string{}},
			{ID: "dc-1", PokemonSpriteIds: []string{"0006"}},
		}

		// 持ち主の確認を兼ねるので、デッキもバージョンも成績も必ず uid を添えて引く
		m.deck.EXPECT().FindByIdAndUserId(gomock.Any(), "deck-1", uid).Return(deck, nil)
		m.deck.EXPECT().FindVersionsByDeckIdAndUserId(gomock.Any(), "deck-1", uid).Return(versions, nil)
		// 画面(デッキ詳細)と同じく、不戦勝・不戦敗も数える
		m.deckUsageStat.EXPECT().FindDeckCodeUsageStat(gomock.Any(), uid, "deck-1", false).Return(&entity.DeckCodeUsageStat{
			DeckCodes: []*entity.DeckCodeUsage{
				entity.NewDeckCodeUsage("dc-3", 5, 3, 1),
				entity.NewDeckCodeUsage("dc-1", 2, 0, 0),
				// 返すバージョンに無いもの(削除済みのバージョンで記録した対戦)
				entity.NewDeckCodeUsage("dc-deleted", 4, 4, 0),
			},
			UnassignedCount: 2,
		}, nil)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), []string{"0006", "0025"}).Return(
			map[string]string{"0006": "リザードン", "0025": "ピカチュウ"}, nil,
		)

		got, err := u.GetDeck(context.Background(), uid, "deck-1")

		require.NoError(t, err)
		require.Same(t, deck, got.Deck)
		require.Equal(t, []string{"リザードン"}, got.Deck.PokemonNames)
		require.Len(t, got.Versions, 3)

		require.Equal(t, []string{"ピカチュウ"}, got.Versions[0].PokemonNames)
		require.Equal(t, 5, got.Versions[0].Usage.Count)
		require.Equal(t, 3, got.Versions[0].Usage.Wins)
		require.Equal(t, 1, got.Versions[0].Usage.Draws)

		// スプライトを設定していないバージョンは、画面と同じくデッキのスプライトで表す。対戦が無ければ成績は無い
		require.Equal(t, []string{"リザードン"}, got.Versions[1].PokemonNames)
		require.Nil(t, got.Versions[1].Usage)

		require.Equal(t, 2, got.Versions[2].Usage.Count)

		// バージョン未指定の 2 戦 + 返すバージョンに当てはまらない 4 戦
		require.Equal(t, 6, got.UnassignedMatchCount)
	})

	t.Run("GetDeck_正常系_バージョンも対戦も無いデッキを返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.deck.EXPECT().FindByIdAndUserId(gomock.Any(), "deck-1", uid).Return(&entity.McpDeck{ID: "deck-1"}, nil)
		m.deck.EXPECT().FindVersionsByDeckIdAndUserId(gomock.Any(), "deck-1", uid).Return([]*entity.McpDeckVersion{}, nil)
		m.deckUsageStat.EXPECT().FindDeckCodeUsageStat(gomock.Any(), uid, "deck-1", false).Return(
			&entity.DeckCodeUsageStat{DeckCodes: []*entity.DeckCodeUsage{}}, nil,
		)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), []string{}).Return(map[string]string{}, nil)

		got, err := u.GetDeck(context.Background(), uid, "deck-1")

		require.NoError(t, err)
		require.Empty(t, got.Versions)
		require.Zero(t, got.UnassignedMatchCount)
	})

	t.Run("GetDeck_異常系_他人のデッキや存在しないデッキはバージョンも成績も引かずに見つからないを返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		// バージョン・成績・名前のモックに EXPECT を置いていないので、呼ばれたらテストが落ちる
		m.deck.EXPECT().FindByIdAndUserId(gomock.Any(), "deck-other", uid).Return(nil, apperror.ErrRecordNotFound)

		got, err := u.GetDeck(context.Background(), uid, "deck-other")

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, got)
	})

	t.Run("GetDeck_異常系_途中の取得エラーをそのまま返す", func(t *testing.T) {
		dbDown := errors.New("db down")

		u, m := newMcpUsecase(t)
		m.deck.EXPECT().FindByIdAndUserId(gomock.Any(), "deck-1", uid).Return(&entity.McpDeck{ID: "deck-1"}, nil)
		m.deck.EXPECT().FindVersionsByDeckIdAndUserId(gomock.Any(), "deck-1", uid).Return(nil, dbDown)
		_, err := u.GetDeck(context.Background(), uid, "deck-1")
		require.ErrorIs(t, err, dbDown)

		u, m = newMcpUsecase(t)
		m.deck.EXPECT().FindByIdAndUserId(gomock.Any(), "deck-1", uid).Return(&entity.McpDeck{ID: "deck-1"}, nil)
		m.deck.EXPECT().FindVersionsByDeckIdAndUserId(gomock.Any(), "deck-1", uid).Return([]*entity.McpDeckVersion{}, nil)
		m.deckUsageStat.EXPECT().FindDeckCodeUsageStat(gomock.Any(), uid, "deck-1", false).Return(nil, dbDown)
		_, err = u.GetDeck(context.Background(), uid, "deck-1")
		require.ErrorIs(t, err, dbDown)

		u, m = newMcpUsecase(t)
		m.deck.EXPECT().FindByIdAndUserId(gomock.Any(), "deck-1", uid).Return(&entity.McpDeck{ID: "deck-1"}, nil)
		m.deck.EXPECT().FindVersionsByDeckIdAndUserId(gomock.Any(), "deck-1", uid).Return([]*entity.McpDeckVersion{}, nil)
		m.deckUsageStat.EXPECT().FindDeckCodeUsageStat(gomock.Any(), uid, "deck-1", false).Return(&entity.DeckCodeUsageStat{}, nil)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Any()).Return(nil, dbDown)
		_, err = u.GetDeck(context.Background(), uid, "deck-1")
		require.ErrorIs(t, err, dbDown)
	})
}

func TestMcpUsecase_Stats(t *testing.T) {
	const uid = "user-1"

	// 2026-12-10(木)。週は 12/7(月)〜12/13(日)。
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.Local)

	day := func(year int, month time.Month, d int) time.Time {
		return time.Date(year, month, d, 0, 0, 0, 0, time.Local)
	}
	// DATE の列は UTC の 0 時で返る
	date := func(year int, month time.Month, d int) time.Time {
		return time.Date(year, month, d, 0, 0, 0, 0, time.UTC)
	}

	t.Run("期間_正常系_何も指定しなければ全期間で不戦勝敗も含めて集計する", func(t *testing.T) {
		overrideTimeNow(t, now)
		u, m := newMcpUsecase(t)

		want := &entity.UserStat{TotalMatches: 10}
		// 期間のゼロ値は「絞り込まない」。レギュレーションは絞らない(0)。
		// 環境・シーズンのモックに EXPECT を置いていないので、引いたらテストが落ちる
		m.userStat.EXPECT().FindUserStat(gomock.Any(), uid, repository.StatPeriod{}, uint(0), false).Return(want, nil)

		got, err := u.GetOverallStats(context.Background(), uid, &entity.McpStatFilter{})

		require.NoError(t, err)
		require.Same(t, want, got)
	})

	t.Run("期間_正常系_年月と週とシーズンを期間に直す", func(t *testing.T) {
		tests := []struct {
			name   string
			filter *entity.McpStatFilter
			from   time.Time
			to     time.Time
		}{
			{"年月はその月の1日から翌月1日の手前まで", &entity.McpStatFilter{YearMonth: "2026-11"}, day(2026, 11, 1), day(2026, 12, 1)},
			{"12月は年をまたぐ", &entity.McpStatFilter{YearMonth: "2026-12"}, day(2026, 12, 1), day(2027, 1, 1)},
			{"週はその日を含む月曜から次の月曜の手前まで", &entity.McpStatFilter{Week: "2026-12-10"}, day(2026, 12, 7), day(2026, 12, 14)},
			{"日曜は前の月曜からの週に入る", &entity.McpStatFilter{Week: "2026-12-13"}, day(2026, 12, 7), day(2026, 12, 14)},
			{"シーズンは最終日を含む", &entity.McpStatFilter{Season: "2026"}, day(2025, 9, 1), day(2026, 9, 1)},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				overrideTimeNow(t, now)
				u, m := newMcpUsecase(t)

				if tt.filter.Season != "" {
					// シーズンの ID は接頭辞を付けて引く
					m.championshipSeries.EXPECT().FindById(gomock.Any(), "series_2026").Return(
						entity.NewChampionshipSeries("series_2026", "チャンピオンシップシリーズ2026", date(2025, 9, 1), date(2026, 8, 31)), nil,
					)
				}

				m.userStat.EXPECT().FindUserStat(gomock.Any(), uid, gomock.Any(), uint(0), true).DoAndReturn(
					func(_ context.Context, _ string, period repository.StatPeriod, _ uint, _ bool) (*entity.UserStat, error) {
						require.True(t, tt.from.Equal(period.From), "from: %s", period.From)
						require.True(t, tt.to.Equal(period.To), "to: %s", period.To)
						require.Empty(t, period.IncludeOfficialEventIds)
						require.Empty(t, period.ExcludeOfficialEventIds)
						return &entity.UserStat{}, nil
					},
				)

				tt.filter.ExcludeDefaultMatches = true
				_, err := u.GetOverallStats(context.Background(), uid, tt.filter)

				require.NoError(t, err)
			})
		}
	})

	t.Run("期間_正常系_環境は年月との重なりを取り開催日のずれる大会の例外を持たせる", func(t *testing.T) {
		overrideTimeNow(t, now)
		u, m := newMcpUsecase(t)

		m.environment.EXPECT().FindById(gomock.Any(), "m6a").Return(
			entity.NewEnvironment("m6a", "30th CELEBRATION", date(2026, 9, 16), date(2026, 11, 26)), nil,
		)
		// 今日は m6a の終了日を過ぎているので、m6a が今の環境かを確かめに行く(今は m7)
		m.environment.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(
			entity.NewEnvironment("m7", "ハドウシーカー", date(2026, 11, 27), date(2027, 2, 18)), nil,
		)
		m.officialEventEnvironment.EXPECT().FindAll(gomock.Any()).Return(map[uint]string{101: "m6a", 202: "m7"}, nil)

		m.userStat.EXPECT().FindUserStat(gomock.Any(), uid, gomock.Any(), uint(0), false).DoAndReturn(
			func(_ context.Context, _ string, period repository.StatPeriod, _ uint, _ bool) (*entity.UserStat, error) {
				// 11月(11/1〜11/30)と m6a(9/16〜11/26)の重なり
				require.True(t, day(2026, 11, 1).Equal(period.From), "from: %s", period.From)
				require.True(t, day(2026, 11, 27).Equal(period.To), "to: %s", period.To)
				require.Equal(t, []uint{101}, period.IncludeOfficialEventIds)
				require.Equal(t, []uint{202}, period.ExcludeOfficialEventIds)
				return &entity.UserStat{}, nil
			},
		)

		_, err := u.GetOverallStats(context.Background(), uid, &entity.McpStatFilter{YearMonth: "2026-11", EnvironmentId: "m6a"})

		require.NoError(t, err)
	})

	// イベントでの絞り込みは期間と一緒に運ぶ。成績の3本とも同じ statPeriod を通るので、
	// どの集計にも同じ絞り込みが届く。
	t.Run("期間_正常系_イベントの種類と種別を期間に載せて3つの集計すべてへ渡す", func(t *testing.T) {
		overrideTimeNow(t, now)

		filter := func() *entity.McpStatFilter {
			return &entity.McpStatFilter{YearMonth: "2026-11", EventType: entity.McpEventTypeOfficial, EventCategory: "シティリーグ"}
		}
		want := repository.StatPeriod{
			From: day(2026, 11, 1), To: day(2026, 12, 1), BaseFrom: day(2026, 11, 1), BaseTo: day(2026, 12, 1),
			Event: repository.StatEventFilter{Type: entity.McpEventTypeOfficial, OfficialEventCategory: "シティリーグ"},
		}
		samePeriod := func(got repository.StatPeriod) {
			t.Helper()
			require.Equal(t, want.Event, got.Event)
			require.True(t, want.From.Equal(got.From), "from: %s", got.From)
			require.True(t, want.To.Equal(got.To), "to: %s", got.To)
		}

		u, m := newMcpUsecase(t)
		m.userStat.EXPECT().FindUserStat(gomock.Any(), uid, gomock.Any(), uint(0), false).DoAndReturn(
			func(_ context.Context, _ string, period repository.StatPeriod, _ uint, _ bool) (*entity.UserStat, error) {
				samePeriod(period)
				return &entity.UserStat{}, nil
			},
		)
		_, err := u.GetOverallStats(context.Background(), uid, filter())
		require.NoError(t, err)

		u, m = newMcpUsecase(t)
		m.deckUsageStat.EXPECT().FindDeckUsageStat(gomock.Any(), uid, gomock.Any(), uint(0), false).DoAndReturn(
			func(_ context.Context, _ string, period repository.StatPeriod, _ uint, _ bool) (*entity.DeckUsageStat, error) {
				samePeriod(period)
				return entity.NewDeckUsageStat(uid, 0, nil), nil
			},
		)
		m.deck.EXPECT().FindNamesByIdsAndUserId(gomock.Any(), gomock.Any(), uid).Return(map[string]string{}, nil).AnyTimes()
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Any()).Return(map[string]string{}, nil).AnyTimes()
		_, err = u.GetDeckStats(context.Background(), uid, filter(), "")
		require.NoError(t, err)

		u, m = newMcpUsecase(t)
		m.opponentDeckUsageStat.EXPECT().FindOpponentDeckUsageStatWithTurns(gomock.Any(), uid, gomock.Any(), "", uint(0), false).DoAndReturn(
			func(_ context.Context, _ string, period repository.StatPeriod, _ string, _ uint, _ bool) (*entity.OpponentDeckUsageStat, error) {
				samePeriod(period)
				return entity.NewOpponentDeckUsageStat(uid, 0, nil), nil
			},
		)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Any()).Return(map[string]string{}, nil)
		_, err = u.GetOpponentDeckStats(context.Background(), uid, filter(), "", 0)
		require.NoError(t, err)
	})

	// 期間を指定しなくても(全期間でも)、イベントの絞り込みは落とさない。
	t.Run("期間_正常系_期間が無くてもイベントの絞り込みは渡す", func(t *testing.T) {
		overrideTimeNow(t, now)
		u, m := newMcpUsecase(t)

		m.userStat.EXPECT().FindUserStat(gomock.Any(), uid, repository.StatPeriod{
			Event: repository.StatEventFilter{OfficialEventCategory: "ジムイベント"},
		}, uint(0), false).Return(&entity.UserStat{}, nil)

		_, err := u.GetOverallStats(context.Background(), uid, &entity.McpStatFilter{EventCategory: "ジムイベント"})

		require.NoError(t, err)
	})

	t.Run("期間_異常系_無い環境やシーズンは集計せずにそれぞれのエラーを返す", func(t *testing.T) {
		overrideTimeNow(t, now)

		// 集計のモックに EXPECT を置いていないので、集計したらテストが落ちる
		u, m := newMcpUsecase(t)
		m.environment.EXPECT().FindById(gomock.Any(), "zz").Return(nil, apperror.ErrRecordNotFound)
		_, err := u.GetOverallStats(context.Background(), uid, &entity.McpStatFilter{EnvironmentId: "zz"})
		require.ErrorIs(t, err, apperror.ErrEnvironmentNotFound)

		u, m = newMcpUsecase(t)
		m.championshipSeries.EXPECT().FindById(gomock.Any(), "series_1999").Return(nil, apperror.ErrRecordNotFound)
		_, err = u.GetDeckStats(context.Background(), uid, &entity.McpStatFilter{Season: "1999"}, "")
		require.ErrorIs(t, err, apperror.ErrSeasonNotFound)

		u, m = newMcpUsecase(t)
		m.environment.EXPECT().FindById(gomock.Any(), "zz").Return(nil, apperror.ErrRecordNotFound)
		_, err = u.GetOpponentDeckStats(context.Background(), uid, &entity.McpStatFilter{EnvironmentId: "zz"}, "", 0)
		require.ErrorIs(t, err, apperror.ErrEnvironmentNotFound)

		// 環境の DB エラーは「見つからない」に化けさせない
		u, m = newMcpUsecase(t)
		dbDown := errors.New("db down")
		m.environment.EXPECT().FindById(gomock.Any(), "m7").Return(nil, dbDown)
		_, err = u.GetOverallStats(context.Background(), uid, &entity.McpStatFilter{EnvironmentId: "m7"})
		require.ErrorIs(t, err, dbDown)
		require.NotErrorIs(t, err, apperror.ErrEnvironmentNotFound)
	})

	t.Run("期間_異常系_無い環境やシーズンはERRORのログにせずDBのエラーはERRORで残す", func(t *testing.T) {
		overrideTimeNow(t, now)

		var buf bytes.Buffer
		prev := slog.Default()
		t.Cleanup(func() { slog.SetDefault(prev) })
		slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))

		// AI エージェントが ID を取り違えただけで、サーバの異常ではない
		u, m := newMcpUsecase(t)
		m.environment.EXPECT().FindById(gomock.Any(), "zz").Return(nil, apperror.ErrRecordNotFound)
		_, err := u.GetOverallStats(context.Background(), uid, &entity.McpStatFilter{EnvironmentId: "zz"})
		require.ErrorIs(t, err, apperror.ErrEnvironmentNotFound)

		u, m = newMcpUsecase(t)
		m.championshipSeries.EXPECT().FindById(gomock.Any(), "series_1999").Return(nil, apperror.ErrRecordNotFound)
		_, err = u.GetOpponentDeckStats(context.Background(), uid, &entity.McpStatFilter{Season: "1999"}, "", 0)
		require.ErrorIs(t, err, apperror.ErrSeasonNotFound)

		require.NotEmpty(t, buf.String())
		require.NotContains(t, buf.String(), `"level":"ERROR"`)

		u, m = newMcpUsecase(t)
		m.environment.EXPECT().FindById(gomock.Any(), "m7").Return(nil, errors.New("db down"))
		_, err = u.GetOverallStats(context.Background(), uid, &entity.McpStatFilter{EnvironmentId: "m7"})
		require.Error(t, err)
		require.Contains(t, buf.String(), `"level":"ERROR"`)
	})

	t.Run("GetOverallStats_異常系_集計のエラーをそのまま返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)
		m.userStat.EXPECT().FindUserStat(gomock.Any(), uid, gomock.Any(), uint(0), false).Return(nil, errors.New("db down"))

		got, err := u.GetOverallStats(context.Background(), uid, &entity.McpStatFilter{})

		require.Error(t, err)
		require.Nil(t, got)
	})

	deckUsage := func(deckId string, name string, count int, spriteIds ...string) *entity.DeckUsage {
		sprites := []*entity.PokemonSprite{}
		for _, id := range spriteIds {
			sprites = append(sprites, &entity.PokemonSprite{ID: id})
		}

		return &entity.DeckUsage{DeckId: deckId, Name: name, Count: count, PokemonSprites: sprites}
	}

	t.Run("GetDeckStats_正常系_デッキ名は本人のデッキから引き直し対戦の無い行は落とす", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.deckUsageStat.EXPECT().FindDeckUsageStat(gomock.Any(), uid, repository.StatPeriod{}, uint(0), true).Return(
			entity.NewDeckUsageStat(uid, 9, []*entity.DeckUsage{
				deckUsage("deck-1", "集計が付けた名前", 5, "0006", "0025"),
				deckUsage("deck-other", "他人が付けた名前", 3, "0887"),
				deckUsage("deck-deleted", "消したデッキの名前", 1, "0150"),
				// 全期間の集計にだけ入る、対戦の無い行(集計から外した記録しか無いデッキ)
				deckUsage("deck-unused", "使っていない", 0, "0150"),
			}), nil,
		)
		// 名前は対戦のある行のぶんだけ、uid を添えて引く
		m.deck.EXPECT().FindNamesByIdsAndUserId(gomock.Any(), []string{"deck-1", "deck-other", "deck-deleted"}, uid).Return(
			map[string]string{"deck-1": "本人が付けた名前"}, nil,
		)
		// ポケモンの名前も、名前を出すデッキのぶんだけ引く(0887・0150 は引かない)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), []string{"0006", "0025"}).Return(
			map[string]string{"0006": "リザードン"}, nil,
		)

		got, err := u.GetDeckStats(context.Background(), uid, &entity.McpStatFilter{ExcludeDefaultMatches: true}, "")

		require.NoError(t, err)
		require.Equal(t, 9, got.TotalMatches)
		require.Len(t, got.Decks, 3)
		require.Equal(t, "本人が付けた名前", got.Decks[0].Name)
		// 他人のデッキ・削除済みのデッキの名前は出さない(成績は本人のものなので行は残す)
		require.Equal(t, "", got.Decks[1].Name)
		require.Equal(t, 3, got.Decks[1].Count)
		require.Equal(t, "", got.Decks[2].Name)
		// 名前を出さないデッキは、デッキを表すポケモンも出さない(消したデッキのスプライトの行は残っている)
		require.Len(t, got.Decks[0].PokemonSprites, 2)
		require.Empty(t, got.Decks[1].PokemonSprites)
		require.Empty(t, got.Decks[2].PokemonSprites)
		require.Equal(t, "リザードン", got.PokemonSpriteNames["0006"])
	})

	t.Run("GetDeckStats_正常系_deckIdを渡すとその行だけを返し総数は絞る前のまま", func(t *testing.T) {
		stat := func() *entity.DeckUsageStat {
			return entity.NewDeckUsageStat(uid, 8, []*entity.DeckUsage{
				deckUsage("deck-1", "", 5, "0006"),
				deckUsage("deck-2", "", 3, "0025"),
				deckUsage("deck-unused", "", 0, "0150"),
			})
		}

		u, m := newMcpUsecase(t)
		m.deckUsageStat.EXPECT().FindDeckUsageStat(gomock.Any(), uid, repository.StatPeriod{}, uint(0), false).Return(stat(), nil)
		// 名前もポケモンも、返す行のぶんだけ引く
		m.deck.EXPECT().FindNamesByIdsAndUserId(gomock.Any(), []string{"deck-2"}, uid).Return(map[string]string{"deck-2": "2つ目"}, nil)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), []string{"0025"}).Return(map[string]string{"0025": "ピカチュウ"}, nil)

		got, err := u.GetDeckStats(context.Background(), uid, &entity.McpStatFilter{}, "deck-2")

		require.NoError(t, err)
		require.Equal(t, 8, got.TotalMatches)
		require.Len(t, got.Decks, 1)
		require.Equal(t, "2つ目", got.Decks[0].Name)
		require.Equal(t, 3, got.Decks[0].Count)

		// 対戦の無いデッキ・本人が使っていないデッキは、行が無いだけでエラーにはしない
		for _, deckId := range []string{"deck-unused", "deck-other"} {
			u, m = newMcpUsecase(t)
			m.deckUsageStat.EXPECT().FindDeckUsageStat(gomock.Any(), uid, repository.StatPeriod{}, uint(0), false).Return(stat(), nil)
			m.deck.EXPECT().FindNamesByIdsAndUserId(gomock.Any(), gomock.Len(0), uid).Return(map[string]string{}, nil)
			m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Len(0)).Return(map[string]string{}, nil)

			got, err = u.GetDeckStats(context.Background(), uid, &entity.McpStatFilter{}, deckId)

			require.NoError(t, err, deckId)
			require.Equal(t, 8, got.TotalMatches, deckId)
			require.Empty(t, got.Decks, deckId)
		}
	})

	t.Run("GetDeckStats_異常系_途中の取得エラーをそのまま返す", func(t *testing.T) {
		dbDown := errors.New("db down")

		u, m := newMcpUsecase(t)
		m.deckUsageStat.EXPECT().FindDeckUsageStat(gomock.Any(), uid, gomock.Any(), uint(0), false).Return(nil, dbDown)
		_, err := u.GetDeckStats(context.Background(), uid, &entity.McpStatFilter{}, "")
		require.ErrorIs(t, err, dbDown)

		u, m = newMcpUsecase(t)
		m.deckUsageStat.EXPECT().FindDeckUsageStat(gomock.Any(), uid, gomock.Any(), uint(0), false).Return(
			entity.NewDeckUsageStat(uid, 1, []*entity.DeckUsage{deckUsage("deck-1", "", 1)}), nil,
		)
		m.deck.EXPECT().FindNamesByIdsAndUserId(gomock.Any(), gomock.Any(), uid).Return(nil, dbDown)
		_, err = u.GetDeckStats(context.Background(), uid, &entity.McpStatFilter{}, "")
		require.ErrorIs(t, err, dbDown)

		u, m = newMcpUsecase(t)
		m.deckUsageStat.EXPECT().FindDeckUsageStat(gomock.Any(), uid, gomock.Any(), uint(0), false).Return(
			entity.NewDeckUsageStat(uid, 1, []*entity.DeckUsage{deckUsage("deck-1", "", 1)}), nil,
		)
		m.deck.EXPECT().FindNamesByIdsAndUserId(gomock.Any(), gomock.Any(), uid).Return(map[string]string{}, nil)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Any()).Return(nil, dbDown)
		_, err = u.GetDeckStats(context.Background(), uid, &entity.McpStatFilter{}, "")
		require.ErrorIs(t, err, dbDown)
	})

	opponentDecks := func(n int) []*entity.OpponentDeckUsage {
		decks := make([]*entity.OpponentDeckUsage, 0, n)
		for i := 1; i <= n; i++ {
			decks = append(decks, &entity.OpponentDeckUsage{
				DeckInfo:       fmt.Sprintf("相手%d", i),
				Count:          n - i + 1,
				PokemonSprites: []*entity.PokemonSprite{{ID: fmt.Sprintf("%04d", i)}},
			})
		}

		return decks
	}

	t.Run("GetOpponentDeckStats_正常系_対戦の多い順の上から件数で切り種類の数は切る前のものを返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.opponentDeckUsageStat.EXPECT().FindOpponentDeckUsageStatWithTurns(gomock.Any(), uid, repository.StatPeriod{}, "deck-1", uint(0), true).Return(
			entity.NewOpponentDeckUsageStat(uid, 15, opponentDecks(5)), nil,
		)
		// 名前を引くのは、返す行に出てくるスプライトだけ
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), []string{"0001", "0002"}).Return(
			map[string]string{"0001": "フシギダネ"}, nil,
		)

		got, err := u.GetOpponentDeckStats(context.Background(), uid, &entity.McpStatFilter{ExcludeDefaultMatches: true}, "deck-1", 2)

		require.NoError(t, err)
		require.Equal(t, 15, got.TotalMatches)
		require.Equal(t, 5, got.TotalDecks)
		require.Len(t, got.Decks, 2)
		require.Equal(t, "相手1", got.Decks[0].DeckInfo)
		require.Equal(t, "相手2", got.Decks[1].DeckInfo)
		require.Equal(t, "フシギダネ", got.PokemonSpriteNames["0001"])
	})

	// 先攻・後攻のゲームの成績は、数えるほうのリポジトリ(WithTurns)だけが持って返す。
	// 画面向けの FindOpponentDeckUsageStat には EXPECT を置いていないので、そちらを呼ぶとテストが落ちる。
	t.Run("GetOpponentDeckStats_正常系_先攻と後攻のゲームの成績を数えるほうを呼びそのまま返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		decks := opponentDecks(2)
		decks[0].Turns = &entity.OpponentDeckTurns{GoFirstCount: 4, GoFirstWins: 3, GoSecondCount: 2, GoSecondWins: 0}
		decks[1].Turns = &entity.OpponentDeckTurns{}
		m.opponentDeckUsageStat.EXPECT().FindOpponentDeckUsageStatWithTurns(gomock.Any(), uid, repository.StatPeriod{}, "", uint(0), false).Return(
			entity.NewOpponentDeckUsageStat(uid, 3, decks), nil,
		)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Any()).Return(map[string]string{}, nil)

		got, err := u.GetOpponentDeckStats(context.Background(), uid, &entity.McpStatFilter{}, "", 0)

		require.NoError(t, err)
		require.Len(t, got.Decks, 2)
		require.Equal(t, &entity.OpponentDeckTurns{GoFirstCount: 4, GoFirstWins: 3, GoSecondCount: 2}, got.Decks[0].Turns)
		require.Equal(t, &entity.OpponentDeckTurns{}, got.Decks[1].Turns)
	})

	t.Run("GetOpponentDeckStats_正常系_対戦が多くて打ち切ったことをそのまま伝える", func(t *testing.T) {
		for _, truncated := range []bool{true, false} {
			u, m := newMcpUsecase(t)

			stat := entity.NewOpponentDeckUsageStat(uid, 3, opponentDecks(1))
			stat.Truncated = truncated
			m.opponentDeckUsageStat.EXPECT().FindOpponentDeckUsageStatWithTurns(gomock.Any(), uid, gomock.Any(), "", uint(0), false).Return(stat, nil)
			m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Any()).Return(map[string]string{}, nil)

			got, err := u.GetOpponentDeckStats(context.Background(), uid, &entity.McpStatFilter{}, "", 0)

			require.NoError(t, err)
			require.Equal(t, truncated, got.MatchesTruncated)
		}
	})

	t.Run("GetOpponentDeckStats_正常系_件数は既定値と上限に丸める", func(t *testing.T) {
		tests := []struct {
			name  string
			limit int
			want  int
		}{
			{"指定なしは既定の30件", 0, McpOpponentDecksDefaultLimit},
			{"負の値は既定の30件", -5, McpOpponentDecksDefaultLimit},
			{"指定どおり", 40, 40},
			{"上限を超えたら100件", 500, McpOpponentDecksMaxLimit},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				u, m := newMcpUsecase(t)

				m.opponentDeckUsageStat.EXPECT().FindOpponentDeckUsageStatWithTurns(gomock.Any(), uid, gomock.Any(), "", uint(0), false).Return(
					entity.NewOpponentDeckUsageStat(uid, 999, opponentDecks(120)), nil,
				)
				m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Any()).Return(map[string]string{}, nil)

				got, err := u.GetOpponentDeckStats(context.Background(), uid, &entity.McpStatFilter{}, "", tt.limit)

				require.NoError(t, err)
				require.Len(t, got.Decks, tt.want)
				require.Equal(t, 120, got.TotalDecks)
			})
		}
	})

	t.Run("GetOpponentDeckStats_異常系_途中の取得エラーをそのまま返す", func(t *testing.T) {
		dbDown := errors.New("db down")

		u, m := newMcpUsecase(t)
		m.opponentDeckUsageStat.EXPECT().FindOpponentDeckUsageStatWithTurns(gomock.Any(), uid, gomock.Any(), "", uint(0), false).Return(nil, dbDown)
		_, err := u.GetOpponentDeckStats(context.Background(), uid, &entity.McpStatFilter{}, "", 0)
		require.ErrorIs(t, err, dbDown)

		u, m = newMcpUsecase(t)
		m.opponentDeckUsageStat.EXPECT().FindOpponentDeckUsageStatWithTurns(gomock.Any(), uid, gomock.Any(), "", uint(0), false).Return(
			entity.NewOpponentDeckUsageStat(uid, 0, []*entity.OpponentDeckUsage{}), nil,
		)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Any()).Return(nil, dbDown)
		_, err = u.GetOpponentDeckStats(context.Background(), uid, &entity.McpStatFilter{}, "", 0)
		require.ErrorIs(t, err, dbDown)
	})

	trendBucket := func(start time.Time, total int, wins int) *entity.StatTrendBucket {
		return &entity.StatTrendBucket{Start: start, TotalMatches: total, Wins: wins, Losses: total - wins, WinRate: float64(wins) / float64(total)}
	}
	trendStarts := func(buckets []*entity.StatTrendBucket) []string {
		starts := make([]string, 0, len(buckets))
		for _, bucket := range buckets {
			starts = append(starts, bucket.Start.Format(time.DateOnly))
		}

		return starts
	}

	t.Run("GetStatsTrend_正常系_月ごとの区切りを対戦の無い月も0件で埋めて古い順に返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		oct := trendBucket(day(2026, 10, 1), 4, 3)
		dec := trendBucket(day(2026, 12, 1), 2, 1)
		// 期間は呼び出し側が決めた日付の範囲だけ(環境の例外イベントは持たせない)。絞り込みは全部渡す。
		m.userStatHistory.EXPECT().FindUserStatTrend(gomock.Any(), uid, entity.McpStatsTrendUnitMonth, repository.StatPeriod{
			From: day(2026, 9, 1), To: day(2027, 1, 1), BaseFrom: day(2026, 9, 1), BaseTo: day(2027, 1, 1),
			Event: repository.StatEventFilter{Type: entity.McpEventTypeOfficial, OfficialEventCategory: "シティリーグ"},
		}, "deck-1", true).Return([]*entity.StatTrendBucket{oct, dec}, nil)

		got, err := u.GetStatsTrend(context.Background(), uid, &entity.McpStatsTrendFilter{
			Unit: entity.McpStatsTrendUnitMonth, From: day(2026, 9, 1), To: day(2027, 1, 1),
			DeckId: "deck-1", ExcludeDefaultMatches: true,
			EventType: entity.McpEventTypeOfficial, EventCategory: "シティリーグ",
		})

		require.NoError(t, err)
		// To(1/1)は最後の区切りの翌日なので、1月の行は作らない
		require.Equal(t, []string{"2026-09-01", "2026-10-01", "2026-11-01", "2026-12-01"}, trendStarts(got))
		require.Equal(t, &entity.StatTrendBucket{Start: day(2026, 9, 1)}, got[0])
		require.Same(t, oct, got[1])
		require.Equal(t, &entity.StatTrendBucket{Start: day(2026, 11, 1)}, got[2])
		require.Same(t, dec, got[3])
	})

	t.Run("GetStatsTrend_正常系_週ごとは7日ずつ進み年もまたぐ", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		// 2026-12-21・12-28・2027-01-04 はどれも月曜
		hit := trendBucket(day(2026, 12, 28), 1, 1)
		m.userStatHistory.EXPECT().FindUserStatTrend(gomock.Any(), uid, entity.McpStatsTrendUnitWeek, gomock.Any(), "", false).Return(
			[]*entity.StatTrendBucket{hit}, nil,
		)

		got, err := u.GetStatsTrend(context.Background(), uid, &entity.McpStatsTrendFilter{
			Unit: entity.McpStatsTrendUnitWeek, From: day(2026, 12, 21), To: day(2027, 1, 11),
		})

		require.NoError(t, err)
		require.Equal(t, []string{"2026-12-21", "2026-12-28", "2027-01-04"}, trendStarts(got))
		require.Zero(t, got[0].TotalMatches)
		require.Same(t, hit, got[1])
		require.Zero(t, got[2].TotalMatches)
	})

	t.Run("GetStatsTrend_正常系_対戦が1件も無くても区切りの数だけ0件の行を返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.userStatHistory.EXPECT().FindUserStatTrend(gomock.Any(), uid, entity.McpStatsTrendUnitMonth, gomock.Any(), "", false).Return(
			[]*entity.StatTrendBucket{}, nil,
		)

		got, err := u.GetStatsTrend(context.Background(), uid, &entity.McpStatsTrendFilter{
			Unit: entity.McpStatsTrendUnitMonth, From: day(2026, 11, 1), To: day(2027, 1, 1),
		})

		require.NoError(t, err)
		require.Equal(t, []string{"2026-11-01", "2026-12-01"}, trendStarts(got))
		for _, bucket := range got {
			require.Zero(t, bucket.TotalMatches)
			require.Zero(t, bucket.WinRate)
		}
	})

	// DB の区切りと、ここで並べる区切りがずれたとき(どちらかの決め方を変えたとき)は、その対戦が
	// 0 件の行に化ける。黙って捨てずに警告を残す。
	t.Run("GetStatsTrend_正常系_並べた区切りに無い行がDBから返ったら警告を残す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		var buf bytes.Buffer
		prev := slog.Default()
		t.Cleanup(func() { slog.SetDefault(prev) })
		slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))

		nov := trendBucket(day(2026, 11, 1), 3, 2)
		// 月の初日ではない区切り(並べた区切りのどれとも一致しない)
		shifted := trendBucket(day(2026, 12, 2), 5, 5)
		m.userStatHistory.EXPECT().FindUserStatTrend(gomock.Any(), uid, entity.McpStatsTrendUnitMonth, gomock.Any(), "", false).Return(
			[]*entity.StatTrendBucket{nov, shifted}, nil,
		)

		got, err := u.GetStatsTrend(context.Background(), uid, &entity.McpStatsTrendFilter{
			Unit: entity.McpStatsTrendUnitMonth, From: day(2026, 11, 1), To: day(2027, 1, 1),
		})

		require.NoError(t, err)
		require.Equal(t, []string{"2026-11-01", "2026-12-01"}, trendStarts(got))
		require.Same(t, nov, got[0])
		require.Zero(t, got[1].TotalMatches)
		require.Contains(t, buf.String(), `"level":"WARN"`)
		require.Contains(t, buf.String(), "1 of 2 buckets from the database are outside the requested grid")
	})

	t.Run("GetStatsTrend_正常系_区切りがすべて合っていれば警告を出さない", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		var buf bytes.Buffer
		prev := slog.Default()
		t.Cleanup(func() { slog.SetDefault(prev) })
		slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))

		m.userStatHistory.EXPECT().FindUserStatTrend(gomock.Any(), uid, entity.McpStatsTrendUnitMonth, gomock.Any(), "", false).Return(
			[]*entity.StatTrendBucket{trendBucket(day(2026, 11, 1), 3, 2), trendBucket(day(2026, 12, 1), 1, 1)}, nil,
		)

		_, err := u.GetStatsTrend(context.Background(), uid, &entity.McpStatsTrendFilter{
			Unit: entity.McpStatsTrendUnitMonth, From: day(2026, 11, 1), To: day(2027, 1, 1),
		})

		require.NoError(t, err)
		require.NotContains(t, buf.String(), "outside the requested grid")
	})

	t.Run("GetStatsTrend_異常系_集計のエラーをそのまま返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		dbDown := errors.New("db down")
		m.userStatHistory.EXPECT().FindUserStatTrend(gomock.Any(), uid, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, dbDown)

		got, err := u.GetStatsTrend(context.Background(), uid, &entity.McpStatsTrendFilter{
			Unit: entity.McpStatsTrendUnitMonth, From: day(2026, 11, 1), To: day(2027, 1, 1),
		})

		require.ErrorIs(t, err, dbDown)
		require.Nil(t, got)
	})

	environments := []*entity.Environment{
		entity.NewEnvironment("m7", "ハドウシーカー", date(2026, 11, 27), date(2027, 2, 18)),
		entity.NewEnvironment("m6a", "30th CELEBRATION", date(2026, 9, 16), date(2026, 11, 26)),
	}
	seasons := []*entity.ChampionshipSeries{
		entity.NewChampionshipSeries("series_2027", "チャンピオンシップシリーズ2027", date(2026, 9, 1), date(2027, 8, 31)),
		entity.NewChampionshipSeries("series_2026", "チャンピオンシップシリーズ2026", date(2025, 9, 1), date(2026, 8, 31)),
	}

	t.Run("ListPeriods_正常系_環境とシーズンを今のものに印を付けて返す", func(t *testing.T) {
		overrideTimeNow(t, now)
		u, m := newMcpUsecase(t)

		m.environment.EXPECT().Find(gomock.Any()).Return(environments, nil)
		m.environment.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(environments[0], nil)
		m.championshipSeries.EXPECT().Find(gomock.Any()).Return(seasons, nil)
		m.championshipSeries.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(seasons[0], nil)

		got, err := u.ListPeriods(context.Background())

		require.NoError(t, err)
		require.Equal(t, []*entity.McpPeriodOption{
			{ID: "m7", Name: "ハドウシーカー", From: "2026-11-27", To: "2027-02-18", Current: true},
			{ID: "m6a", Name: "30th CELEBRATION", From: "2026-09-16", To: "2026-11-26", Current: false},
		}, got.Environments)
		// シーズンの ID は、成績の条件に渡す形(接頭辞なし)にする
		require.Equal(t, []*entity.McpPeriodOption{
			{ID: "2027", Name: "チャンピオンシップシリーズ2027", From: "2026-09-01", To: "2027-08-31", Current: true},
			{ID: "2026", Name: "チャンピオンシップシリーズ2026", From: "2025-09-01", To: "2026-08-31", Current: false},
		}, got.Seasons)
	})

	t.Run("ListPeriods_正常系_今の環境やシーズンが登録されていなければ印を付けずに返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.environment.EXPECT().Find(gomock.Any()).Return(environments, nil)
		m.environment.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(nil, apperror.ErrRecordNotFound)
		m.championshipSeries.EXPECT().Find(gomock.Any()).Return(seasons, nil)
		m.championshipSeries.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(nil, apperror.ErrRecordNotFound)

		got, err := u.ListPeriods(context.Background())

		require.NoError(t, err)
		require.Len(t, got.Environments, 2)
		require.Len(t, got.Seasons, 2)
		for _, option := range append(got.Environments, got.Seasons...) {
			require.False(t, option.Current)
		}
	})

	t.Run("ListPeriods_異常系_取得エラーをそのまま返す", func(t *testing.T) {
		dbDown := errors.New("db down")

		u, m := newMcpUsecase(t)
		m.environment.EXPECT().Find(gomock.Any()).Return(nil, dbDown)
		_, err := u.ListPeriods(context.Background())
		require.ErrorIs(t, err, dbDown)

		u, m = newMcpUsecase(t)
		m.environment.EXPECT().Find(gomock.Any()).Return(environments, nil)
		m.environment.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(nil, dbDown)
		_, err = u.ListPeriods(context.Background())
		require.ErrorIs(t, err, dbDown)

		u, m = newMcpUsecase(t)
		m.environment.EXPECT().Find(gomock.Any()).Return(environments, nil)
		m.environment.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(environments[0], nil)
		m.championshipSeries.EXPECT().Find(gomock.Any()).Return(nil, dbDown)
		_, err = u.ListPeriods(context.Background())
		require.ErrorIs(t, err, dbDown)

		u, m = newMcpUsecase(t)
		m.environment.EXPECT().Find(gomock.Any()).Return(environments, nil)
		m.environment.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(environments[0], nil)
		m.championshipSeries.EXPECT().Find(gomock.Any()).Return(seasons, nil)
		m.championshipSeries.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(nil, dbDown)
		_, err = u.ListPeriods(context.Background())
		require.ErrorIs(t, err, dbDown)
	})
}

// mcpMatchHits は対戦を n 件作る。1件目から順に rec-1 の 1 戦目、rec-2 の 1 戦目、… と別々の記録に属する。
func mcpMatchHits(n int) []*entity.McpMatchHit {
	hits := make([]*entity.McpMatchHit, 0, n)
	for i := 1; i <= n; i++ {
		hits = append(hits, &entity.McpMatchHit{
			Record: &entity.McpRecord{ID: fmt.Sprintf("rec-%d", i), EventDate: fmt.Sprintf("2026-12-%02d", 32-i)},
			Order:  i,
			Match:  &entity.Match{ID: fmt.Sprintf("mat-%d", i), UserId: "zor5SLfEfwfZ90yRVXzlxBEFARy2"},
		})
	}

	return hits
}

func TestMcpUsecase_Matches(t *testing.T) {
	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	t.Run("ListMatches_正常系_続きが無ければ全件に相手のポケモンの名前の対応を付けて返しカーソルは無い", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		hits := mcpMatchHits(2)
		hits[0].Match.PokemonSprites = []*entity.PokemonSprite{{ID: "0887"}, {ID: "0006"}}
		hits[1].Match.PokemonSprites = []*entity.PokemonSprite{{ID: "0887"}}

		// 件数を指定しなければ既定の件数。持ち主は uid で引く
		m.matchSearch.EXPECT().FindByUserId(gomock.Any(), uid, &entity.McpMatchFilter{
			OpponentDeck: "ドラパルト", Limit: McpMatchesDefaultLimit,
		}).Return(hits, nil, nil)
		// 名前は重複なく、現れた順にまとめて1回で引く
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), []string{"0887", "0006"}).Return(
			map[string]string{"0887": "ドラパルト"}, nil,
		)

		filter := &entity.McpMatchFilter{OpponentDeck: "ドラパルト"}
		got, next, err := u.ListMatches(context.Background(), uid, filter)

		require.NoError(t, err)
		require.Nil(t, next)
		require.Len(t, got.Hits, 2)
		require.Equal(t, map[string]string{"0887": "ドラパルト"}, got.PokemonSpriteNames)
		// 呼び出し元の条件は書き換えない
		require.Equal(t, 0, filter.Limit)
	})

	t.Run("ListMatches_正常系_リポジトリが返した続きの位置をそのまま返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		// 続きの有無と位置は、リポジトリが DB の返した行から決める。ここでは作り直さない
		// (返ってきた対戦の件数から決めると、リポジトリが行を落としたときに続きを見失う)
		cursor := &entity.McpMatchCursor{EventDate: "2026-12-29", RecordID: "rec-9", Order: 7}
		m.matchSearch.EXPECT().FindByUserId(gomock.Any(), uid, &entity.McpMatchFilter{Limit: 3}).Return(mcpMatchHits(2), cursor, nil)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Any()).Return(map[string]string{}, nil)

		got, next, err := u.ListMatches(context.Background(), uid, &entity.McpMatchFilter{Limit: 3})

		require.NoError(t, err)
		require.Len(t, got.Hits, 2)
		require.Same(t, cursor, next)
	})

	t.Run("ListMatches_正常系_件数は既定値と上限に丸め絞り込みはそのまま渡す", func(t *testing.T) {
		tests := []struct {
			name  string
			limit int
			want  int
		}{
			{"0は既定値", 0, McpMatchesDefaultLimit},
			{"負数は既定値", -1, McpMatchesDefaultLimit},
			{"範囲内はそのまま", 7, 7},
			{"上限ちょうど", McpMatchesMaxLimit, McpMatchesMaxLimit},
			{"上限を超えたら上限", McpMatchesMaxLimit + 1, McpMatchesMaxLimit},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				u, m := newMcpUsecase(t)

				cursor := &entity.McpMatchCursor{EventDate: "2026-12-05", RecordID: "rec-9", Order: 2}
				m.matchSearch.EXPECT().FindByUserId(gomock.Any(), uid, &entity.McpMatchFilter{
					OpponentDeck: "サーナイト", Result: "lose", DeckId: "deck-1", From: "2026-11-01", To: "2026-11-30",
					EventType: entity.McpEventTypeOfficial, EventCategory: "シティリーグ", Stage: entity.McpMatchStageFinal,
					HasMemo: true, MemoQuery: "事故",
					Limit: tt.want, Cursor: cursor,
				}).Return([]*entity.McpMatchHit{}, nil, nil)
				m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), []string{}).Return(map[string]string{}, nil)

				got, next, err := u.ListMatches(context.Background(), uid, &entity.McpMatchFilter{
					OpponentDeck: "サーナイト", Result: "lose", DeckId: "deck-1", From: "2026-11-01", To: "2026-11-30",
					EventType: entity.McpEventTypeOfficial, EventCategory: "シティリーグ", Stage: entity.McpMatchStageFinal,
					HasMemo: true, MemoQuery: "事故",
					Limit: tt.limit, Cursor: cursor,
				})

				require.NoError(t, err)
				require.Nil(t, next)
				require.Empty(t, got.Hits)
			})
		}
	})

	t.Run("ListMatches_正常系_記録の絞り込みはget_record専用なので渡さない", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		// 1つの記録の対戦を引く口は、get_record だけが使う
		m.matchSearch.EXPECT().FindByUserId(gomock.Any(), uid, &entity.McpMatchFilter{Limit: McpMatchesDefaultLimit}).Return(
			[]*entity.McpMatchHit{}, nil, nil,
		)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Any()).Return(map[string]string{}, nil)

		filter := &entity.McpMatchFilter{RecordId: "rec-1"}
		_, _, err := u.ListMatches(context.Background(), uid, filter)

		require.NoError(t, err)
		require.Equal(t, "rec-1", filter.RecordId)
	})

	t.Run("ListMatches_異常系_対戦や名前の取得エラーをそのまま返す", func(t *testing.T) {
		dbDown := errors.New("db down")

		u, m := newMcpUsecase(t)
		m.matchSearch.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return(nil, nil, dbDown)
		_, _, err := u.ListMatches(context.Background(), uid, &entity.McpMatchFilter{})
		require.ErrorIs(t, err, dbDown)

		u, m = newMcpUsecase(t)
		m.matchSearch.EXPECT().FindByUserId(gomock.Any(), uid, gomock.Any()).Return(mcpMatchHits(1), nil, nil)
		m.spriteName.EXPECT().FindNamesByIds(gomock.Any(), gomock.Any()).Return(nil, dbDown)
		_, _, err = u.ListMatches(context.Background(), uid, &entity.McpMatchFilter{})
		require.ErrorIs(t, err, dbDown)
	})
}

func TestMcpUsecase_MyGymEvents(t *testing.T) {
	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	from := time.Date(2026, 12, 11, 0, 0, 0, 0, time.Local)
	to := time.Date(2026, 12, 24, 0, 0, 0, 0, time.Local)

	gyms := []*entity.UserGymView{
		{Shop: &entity.Shop{ID: 202, Name: "カードショップB"}},
		{Shop: &entity.Shop{ID: 101, Name: "カードショップA"}},
	}

	events := func(n int) []*entity.OfficialEvent {
		ret := make([]*entity.OfficialEvent, 0, n)
		for i := range n {
			ret = append(ret, &entity.OfficialEvent{ID: uint(900000 + i)})
		}
		return ret
	}

	t.Run("ListMyGymEvents_正常系_本人のMyジムの店舗だけでその期間のイベントを引く", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		// 店舗は uid を添えて引く(持ち主の絞り込みはリポジトリが受け持つ)
		m.userGym.EXPECT().FindByUserId(gomock.Any(), uid).Return(gyms, nil)
		// イベントは、Myジムの店舗の ID(登録した順)と期間だけで引く
		m.officialEvent.EXPECT().FindByShopIds(gomock.Any(), []uint{202, 101}, from, to).Return(events(3), nil)

		got, err := u.ListMyGymEvents(context.Background(), uid, from, to)

		require.NoError(t, err)
		require.Equal(t, gyms, got.Gyms)
		require.Len(t, got.Events, 3)
		require.False(t, got.EventsTruncated)
	})

	t.Run("ListMyGymEvents_正常系_Myジムが無ければイベントを引かずに空で返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.userGym.EXPECT().FindByUserId(gomock.Any(), uid).Return([]*entity.UserGymView{}, nil)

		got, err := u.ListMyGymEvents(context.Background(), uid, from, to)

		require.NoError(t, err)
		require.NotNil(t, got.Gyms)
		require.Empty(t, got.Gyms)
		require.NotNil(t, got.Events)
		require.Empty(t, got.Events)
	})

	t.Run("ListMyGymEvents_正常系_イベントが上限を超えたら早いものから上限までにして省いたことを知らせる", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.userGym.EXPECT().FindByUserId(gomock.Any(), uid).Return(gyms, nil)
		m.officialEvent.EXPECT().FindByShopIds(gomock.Any(), gomock.Any(), from, to).Return(events(entity.McpMyGymEventsMaxCount+1), nil)

		got, err := u.ListMyGymEvents(context.Background(), uid, from, to)

		require.NoError(t, err)
		require.Len(t, got.Events, entity.McpMyGymEventsMaxCount)
		// リポジトリは開催日の早い順に返すので、先頭から残す
		require.EqualValues(t, 900000, got.Events[0].ID)
		require.True(t, got.EventsTruncated)

		// ちょうど上限なら省かない
		m.userGym.EXPECT().FindByUserId(gomock.Any(), uid).Return(gyms, nil)
		m.officialEvent.EXPECT().FindByShopIds(gomock.Any(), gomock.Any(), from, to).Return(events(entity.McpMyGymEventsMaxCount), nil)

		got, err = u.ListMyGymEvents(context.Background(), uid, from, to)

		require.NoError(t, err)
		require.Len(t, got.Events, entity.McpMyGymEventsMaxCount)
		require.False(t, got.EventsTruncated)
	})

	t.Run("ListMyGymEvents_異常系_店舗やイベントの取得エラーをそのまま返す", func(t *testing.T) {
		dbDown := errors.New("db down")

		u, m := newMcpUsecase(t)
		m.userGym.EXPECT().FindByUserId(gomock.Any(), uid).Return(nil, dbDown)
		_, err := u.ListMyGymEvents(context.Background(), uid, from, to)
		require.ErrorIs(t, err, dbDown)

		m.userGym.EXPECT().FindByUserId(gomock.Any(), uid).Return(gyms, nil)
		m.officialEvent.EXPECT().FindByShopIds(gomock.Any(), gomock.Any(), from, to).Return(nil, dbDown)
		_, err = u.ListMyGymEvents(context.Background(), uid, from, to)
		require.ErrorIs(t, err, dbDown)
	})
}

func TestMcpUsecase_DesignationAndProfile(t *testing.T) {
	const uid = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	view := &UserDesignationView{
		Current: &entity.Designation{Tier: 2, Name: "見習い"},
		Ladder:  []*DesignationLadderItem{{Designation: &entity.Designation{Tier: 1, Name: "駆け出し"}, Achieved: true}},
	}
	link := &entity.UserPlayer{ID: "01KGLINK000000000000000000", UserId: uid, PlayerId: "1234567890"}
	dbDown := errors.New("db down")

	t.Run("GetDesignation_正常系_シーズンを指定するとそのシーズンを本人について判定する", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		// シーズンが決まっているので、今のシーズンは引かない(championshipSeries の想定なし)
		calls := 0
		m.designation.getByUserId = func(userId string, season string) (*UserDesignationView, error) {
			calls++
			require.Equal(t, uid, userId)
			require.Equal(t, "2026", season)
			return view, nil
		}
		m.userPlayer.EXPECT().FindByUserId(gomock.Any(), uid).Return(link, nil)

		got, err := u.GetDesignation(context.Background(), uid, "2026")

		require.NoError(t, err)
		require.Equal(t, 1, calls)
		require.Equal(t, "2026", got.Season)
		require.True(t, got.PlayersClubLinked)
		require.Same(t, view, got.View)
	})

	t.Run("GetDesignation_正常系_シーズンを省略すると今のシーズンで判定してその識別子を返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.championshipSeries.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(&entity.ChampionshipSeries{ID: "series_2027"}, nil)
		m.designation.getByUserId = func(userId string, season string) (*UserDesignationView, error) {
			require.Equal(t, uid, userId)
			// 接頭辞を除いた識別子で渡す
			require.Equal(t, "2027", season)
			return view, nil
		}
		// 連携が無いのはエラーではない
		m.userPlayer.EXPECT().FindByUserId(gomock.Any(), uid).Return(nil, apperror.ErrRecordNotFound)

		got, err := u.GetDesignation(context.Background(), uid, "")

		require.NoError(t, err)
		require.Equal(t, "2027", got.Season)
		require.False(t, got.PlayersClubLinked)
		require.Same(t, view, got.View)
	})

	t.Run("GetDesignation_異常系_シーズンが無ければErrSeasonNotFoundを返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)

		m.designation.getByUserId = func(string, string) (*UserDesignationView, error) {
			return nil, fmt.Errorf("find season: %w", apperror.ErrRecordNotFound)
		}

		_, err := u.GetDesignation(context.Background(), uid, "1999")

		require.ErrorIs(t, err, apperror.ErrSeasonNotFound)
	})

	t.Run("GetDesignation_異常系_今のシーズン・判定・連携の取得エラーをそのまま返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)
		m.championshipSeries.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(nil, dbDown)
		_, err := u.GetDesignation(context.Background(), uid, "")
		require.ErrorIs(t, err, dbDown)

		u, m = newMcpUsecase(t)
		m.designation.getByUserId = func(string, string) (*UserDesignationView, error) { return nil, dbDown }
		_, err = u.GetDesignation(context.Background(), uid, "2027")
		require.ErrorIs(t, err, dbDown)
		require.NotErrorIs(t, err, apperror.ErrSeasonNotFound)

		u, m = newMcpUsecase(t)
		m.designation.getByUserId = func(string, string) (*UserDesignationView, error) { return view, nil }
		m.userPlayer.EXPECT().FindByUserId(gomock.Any(), uid).Return(nil, dbDown)
		_, err = u.GetDesignation(context.Background(), uid, "2027")
		require.ErrorIs(t, err, dbDown)
	})

	t.Run("GetProfile_正常系_本人の利用者の情報と連携の有無を返す", func(t *testing.T) {
		user := &entity.User{ID: uid, Name: "テストトレーナー"}

		u, m := newMcpUsecase(t)
		m.user.EXPECT().FindById(gomock.Any(), uid).Return(user, nil)
		m.userPlayer.EXPECT().FindByUserId(gomock.Any(), uid).Return(link, nil)

		got, err := u.GetProfile(context.Background(), uid)

		require.NoError(t, err)
		require.Same(t, user, got.User)
		require.True(t, got.PlayersClubLinked)

		// 連携していない利用者
		u, m = newMcpUsecase(t)
		m.user.EXPECT().FindById(gomock.Any(), uid).Return(user, nil)
		m.userPlayer.EXPECT().FindByUserId(gomock.Any(), uid).Return(nil, apperror.ErrRecordNotFound)

		got, err = u.GetProfile(context.Background(), uid)

		require.NoError(t, err)
		require.False(t, got.PlayersClubLinked)
	})

	t.Run("GetProfile_異常系_利用者や連携の取得エラーをそのまま返す", func(t *testing.T) {
		u, m := newMcpUsecase(t)
		m.user.EXPECT().FindById(gomock.Any(), uid).Return(nil, dbDown)
		_, err := u.GetProfile(context.Background(), uid)
		require.ErrorIs(t, err, dbDown)

		u, m = newMcpUsecase(t)
		m.user.EXPECT().FindById(gomock.Any(), uid).Return(&entity.User{ID: uid}, nil)
		m.userPlayer.EXPECT().FindByUserId(gomock.Any(), uid).Return(nil, dbDown)
		_, err = u.GetProfile(context.Background(), uid)
		require.ErrorIs(t, err, dbDown)
	})
}

func TestMcpUsecase_DesignationDistribution(t *testing.T) {
	definitions := []*entity.Designation{
		{Tier: 1, Emoji: "🌱", Name: "駆け出し"},
		{Tier: 2, Emoji: "🔰", Name: "見習い"},
		{Tier: 3, Emoji: "👍", Name: "一人前"},
	}
	stats := func(total int, counts ...int) *DesignationRankStatsView {
		view := &DesignationRankStatsView{TotalUsers: total}
		for i, count := range counts {
			view.Tiers = append(view.Tiers, &DesignationTierStat{Tier: i + 1, UserCount: count})
		}
		return view
	}
	dbDown := errors.New("db down")

	// 時計を止める(持ち置きの期限を確かめるため)
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, time.Local)
	original := timeNow
	timeNow = func() time.Time { return now }
	t.Cleanup(func() { timeNow = original })

	// setup は、集計(GetRankStats)が呼ばれた回数を数える usecase を作る
	setup := func(t *testing.T) (McpInterface, *mcpUsecaseMocks, *atomic.Int32) {
		u, m := newMcpUsecase(t)
		calls := &atomic.Int32{}
		m.designation.getRankStats = func(string) (*DesignationRankStatsView, error) {
			calls.Add(1)
			return stats(10, 5, 3, 2), nil
		}
		m.designation.getAllDefinitions = func() ([]*entity.Designation, error) { return definitions, nil }
		return u, m, calls
	}

	t.Run("正常系_称号の名前を付けて返し期限のうちは集計し直さない", func(t *testing.T) {
		now = time.Date(2026, 12, 11, 15, 0, 0, 0, time.Local)
		u, m, calls := setup(t)

		seasons := []string{}
		m.designation.getRankStats = func(season string) (*DesignationRankStatsView, error) {
			calls.Add(1)
			seasons = append(seasons, season)
			return stats(10, 5, 3, 2), nil
		}

		got, err := u.GetDesignationDistribution(context.Background(), "2027")

		require.NoError(t, err)
		require.Equal(t, "2027", got.Season)
		require.Equal(t, now, got.AggregatedAt)
		require.Equal(t, 10, got.TotalUsers)
		require.Len(t, got.Tiers, 3)
		require.Equal(t, "駆け出し", got.Tiers[0].Designation.Name)
		require.Equal(t, 5, got.Tiers[0].UserCount)
		require.Equal(t, "一人前", got.Tiers[2].Designation.Name)
		require.Equal(t, 2, got.Tiers[2].UserCount)

		// 期限の直前までは、同じ結果を使い回す
		now = now.Add(McpDesignationDistributionTTL - time.Second)
		again, err := u.GetDesignationDistribution(context.Background(), "2027")

		require.NoError(t, err)
		require.Same(t, got, again)
		require.EqualValues(t, 1, calls.Load())

		// 期限が来たら集計し直す
		now = now.Add(time.Second)
		fresh, err := u.GetDesignationDistribution(context.Background(), "2027")

		require.NoError(t, err)
		require.NotSame(t, got, fresh)
		require.Equal(t, now, fresh.AggregatedAt)
		require.EqualValues(t, 2, calls.Load())
		require.Equal(t, []string{"2027", "2027"}, seasons)
	})

	t.Run("正常系_シーズンを省略すると今のシーズンで同じ持ち置きを使いシーズンごとに分けて持つ", func(t *testing.T) {
		u, m, calls := setup(t)

		// 今のシーズンは毎回確かめる(シーズンの変わり目に前のシーズンを返さないため)
		m.championshipSeries.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(&entity.ChampionshipSeries{ID: "series_2027"}, nil).Times(2)

		omitted, err := u.GetDesignationDistribution(context.Background(), "")
		require.NoError(t, err)
		require.Equal(t, "2027", omitted.Season)

		named, err := u.GetDesignationDistribution(context.Background(), "2027")
		require.NoError(t, err)
		require.Same(t, omitted, named)

		omitted, err = u.GetDesignationDistribution(context.Background(), "")
		require.NoError(t, err)
		require.Same(t, named, omitted)
		require.EqualValues(t, 1, calls.Load())

		// 別のシーズンは別に集計して持つ
		previous, err := u.GetDesignationDistribution(context.Background(), "2026")
		require.NoError(t, err)
		require.Equal(t, "2026", previous.Season)
		require.NotSame(t, named, previous)
		require.EqualValues(t, 2, calls.Load())

		_, err = u.GetDesignationDistribution(context.Background(), "2026")
		require.NoError(t, err)
		require.EqualValues(t, 2, calls.Load())
	})

	t.Run("正常系_同時に呼ばれても集計は1回で全員に同じ結果を返す", func(t *testing.T) {
		u, m, calls := setup(t)

		started := make(chan struct{})
		release := make(chan struct{})
		m.designation.getRankStats = func(string) (*DesignationRankStatsView, error) {
			if calls.Add(1) == 1 {
				close(started)
			}
			<-release
			return stats(10, 5, 3, 2), nil
		}

		const callers = 8
		results := make([]*McpDesignationDistribution, callers)
		errs := make([]error, callers)

		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[0], errs[0] = u.GetDesignationDistribution(context.Background(), "2027")
		}()

		// 1本目が集計を始めてから、残りを呼ぶ
		<-started
		for i := 1; i < callers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results[i], errs[i] = u.GetDesignationDistribution(context.Background(), "2027")
			}()
		}

		// 待っている呼び出しは、自分の期限が来たら待つのをやめる(集計は続く)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := u.GetDesignationDistribution(ctx, "2027")
		require.ErrorIs(t, err, context.Canceled)

		close(release)
		wg.Wait()

		require.EqualValues(t, 1, calls.Load())
		for i := range callers {
			require.NoError(t, errs[i], i)
			require.Same(t, results[0], results[i], i)
		}
	})

	t.Run("異常系_シーズンが無ければErrSeasonNotFoundを返し失敗は持ち置かない", func(t *testing.T) {
		u, m, calls := setup(t)

		m.designation.getRankStats = func(string) (*DesignationRankStatsView, error) {
			calls.Add(1)
			return nil, fmt.Errorf("find season: %w", apperror.ErrRecordNotFound)
		}

		for range 2 {
			_, err := u.GetDesignationDistribution(context.Background(), "1999")
			require.ErrorIs(t, err, apperror.ErrSeasonNotFound)
		}
		// 2回とも確かめに行く(失敗を持ち置くと、無いシーズンの数だけ表が膨らむ)
		require.EqualValues(t, 2, calls.Load())
		require.Empty(t, u.(*Mcp).designationDistributions)
	})

	t.Run("異常系_集計や称号の定義の取得エラーをそのまま返し次の呼び出しで集計し直す", func(t *testing.T) {
		u, m, calls := setup(t)

		m.designation.getRankStats = func(string) (*DesignationRankStatsView, error) {
			if calls.Add(1) == 1 {
				return nil, dbDown
			}
			return stats(10, 5, 3, 2), nil
		}

		_, err := u.GetDesignationDistribution(context.Background(), "2027")
		require.ErrorIs(t, err, dbDown)
		require.NotErrorIs(t, err, apperror.ErrSeasonNotFound)

		got, err := u.GetDesignationDistribution(context.Background(), "2027")
		require.NoError(t, err)
		require.Equal(t, 10, got.TotalUsers)
		require.EqualValues(t, 2, calls.Load())

		// 称号の定義が引けないとき
		u, m, _ = setup(t)
		m.designation.getAllDefinitions = func() ([]*entity.Designation, error) { return nil, dbDown }
		_, err = u.GetDesignationDistribution(context.Background(), "2027")
		require.ErrorIs(t, err, dbDown)
		require.Empty(t, u.(*Mcp).designationDistributions)

		// 今のシーズンが引けないとき
		u, m, calls = setup(t)
		m.championshipSeries.EXPECT().FindByDate(gomock.Any(), gomock.Any()).Return(nil, dbDown)
		_, err = u.GetDesignationDistribution(context.Background(), "")
		require.ErrorIs(t, err, dbDown)
		require.Zero(t, calls.Load())
	})

	t.Run("正常系_集計は要求の期限から切り離して流し集計を始めた呼び出しも自分の期限で戻る", func(t *testing.T) {
		// 集計は別のゴルーチンで流れる。synctest の中なら、「集計中で、始めた呼び出しが待っている」
		// 状態を sleep なしで作れ、時計も止まっているので期限をちょうどの値で確かめられる
		synctest.Test(t, func(t *testing.T) {
			u, m, calls := setup(t)

			type ctxKey struct{}

			parent, cancel := context.WithCancel(context.WithValue(context.Background(), ctxKey{}, "request-id"))
			defer cancel()

			release := make(chan struct{})
			m.designation.getRankStats = func(string) (*DesignationRankStatsView, error) {
				calls.Add(1)
				<-release
				return stats(10, 5, 3, 2), nil
			}

			// 集計を始めた呼び出し
			var startedErr error
			var wg sync.WaitGroup
			wg.Go(func() { _, startedErr = u.GetDesignationDistribution(parent, "2027") })
			synctest.Wait()
			require.EqualValues(t, 1, calls.Load())

			// 専用の期限が付き、要求の ctx の値(ログに付ける ID など)は引き継ぐ
			aggregateCtx := *m.designation.rankStatsCtx.Load()
			deadline, ok := aggregateCtx.Deadline()
			require.True(t, ok)
			require.Equal(t, time.Now().Add(McpDesignationDistributionAggregateTimeout), deadline)
			require.Equal(t, "request-id", aggregateCtx.Value(ctxKey{}))

			// 始めた呼び出しの要求が取り消されると、その呼び出しは集計を待たずに戻る
			// (枠を持ち続けない)。集計は止まらない
			cancel()
			wg.Wait()
			require.ErrorIs(t, startedErr, context.Canceled)
			require.NoError(t, aggregateCtx.Err())

			// 集計が終わると結果は持ち置かれ、次の呼び出しは集計し直さずに受け取る
			close(release)
			synctest.Wait()

			got, err := u.GetDesignationDistribution(context.Background(), "2027")
			require.NoError(t, err)
			require.Equal(t, 10, got.TotalUsers)
			require.EqualValues(t, 1, calls.Load())

			// 集計が終わったら、集計用の ctx は片付ける
			require.ErrorIs(t, aggregateCtx.Err(), context.Canceled)
		})
	})

	t.Run("異常系_集計が失敗やパニックで終わると待っていた呼び出しもすぐ同じ失敗で戻る", func(t *testing.T) {
		cases := []struct {
			name string
			fail func() (*DesignationRankStatsView, error)
			want error
		}{
			{"エラー", func() (*DesignationRankStatsView, error) { return nil, dbDown }, dbDown},
			{"パニック", func() (*DesignationRankStatsView, error) { panic("boom") }, errMcpDesignationDistributionAborted},
		}

		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				// synctest の中では、ゴルーチンが全部止まるまで待てる(Wait)ので、「集計役が集計中で、
				// 待つ側が全員待っている」状態を sleep なしで作れる。待つ側が戻れないまま残れば、
				// デッドロックとしてテストが落ちる(ready を閉じ忘れると、本番では期限の 15 秒まで固まる)
				synctest.Test(t, func(t *testing.T) {
					u, m, calls := setup(t)

					release := make(chan struct{})
					m.designation.getRankStats = func(string) (*DesignationRankStatsView, error) {
						if calls.Add(1) == 1 {
							<-release
							return c.fail()
						}
						return stats(10, 5, 3, 2), nil
					}

					var wg sync.WaitGroup
					wg.Go(func() {
						defer func() { _ = recover() }()
						_, _ = u.GetDesignationDistribution(context.Background(), "2027")
					})
					synctest.Wait()

					const waiters = 4
					errs := make([]error, waiters)
					for i := range waiters {
						wg.Go(func() {
							_, errs[i] = u.GetDesignationDistribution(context.Background(), "2027")
						})
					}
					synctest.Wait()
					require.EqualValues(t, 1, calls.Load())

					close(release)
					wg.Wait()

					// 待っていた呼び出しは、集計をやり直さずに同じ失敗を受け取る
					for i := range waiters {
						require.ErrorIs(t, errs[i], c.want, i)
					}
					require.EqualValues(t, 1, calls.Load())
					require.Empty(t, u.(*Mcp).designationDistributions)
				})
			})
		}
	})

	t.Run("異常系_集計の途中でパニックしても集計中のまま残さない", func(t *testing.T) {
		u, m, calls := setup(t)

		m.designation.getRankStats = func(string) (*DesignationRankStatsView, error) {
			if calls.Add(1) == 1 {
				panic("boom")
			}
			return stats(10, 5, 3, 2), nil
		}

		// 集計は別のゴルーチンで流れるので、パニックは呼び出しまで届かない(届くとプロセスごと落ちる)。
		// 受け止めて、打ち切りの失敗として返す
		_, err := u.GetDesignationDistribution(context.Background(), "2027")
		require.ErrorIs(t, err, errMcpDesignationDistributionAborted)
		require.Empty(t, u.(*Mcp).designationDistributions)

		// 次の呼び出しは、待たされずに集計し直せる
		got, err := u.GetDesignationDistribution(context.Background(), "2027")
		require.NoError(t, err)
		require.Equal(t, 10, got.TotalUsers)
	})
}

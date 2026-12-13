package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
)

// orderTrackingXxxEvaluation は、通知の作成順序(呼び出し順)を記録するためだけの
// 手書きスタブ(mock_usecaseはusecaseパッケージに依存しており、usecaseパッケージ内の
// テストから直接importするとimport cycleになるため、stubBadgeEvaluation等と同じ理由で
// gomockではなくこの手書きスタブを使う)。
type orderTrackingDesignationEvaluation struct {
	calls *[]string
}

func (s orderTrackingDesignationEvaluation) CurrentTier(ctx context.Context, userId string) (int, error) {
	return 0, nil
}

func (s orderTrackingDesignationEvaluation) TierAsOf(ctx context.Context, userId string, asOf time.Time) (int, error) {
	return 0, nil
}

func (s orderTrackingDesignationEvaluation) NotifyIfTierChanged(ctx context.Context, userId string, beforeTier int, achievedAt time.Time) {
	*s.calls = append(*s.calls, "designation")
}

func (s orderTrackingDesignationEvaluation) NotifyIfTierLost(ctx context.Context, userId string, beforeTier int) {
}

type orderTrackingBadgeEvaluation struct {
	calls *[]string
}

func (s orderTrackingBadgeEvaluation) EvaluateOnRecordCreated(ctx context.Context, userId string, record *entity.Record) ([]*entity.UserBadge, error) {
	return nil, nil
}

func (s orderTrackingBadgeEvaluation) EvaluateOnMatchCreated(ctx context.Context, userId string, match *entity.Match) ([]*entity.UserBadge, error) {
	*s.calls = append(*s.calls, "badge")
	return nil, nil
}

func (s orderTrackingBadgeEvaluation) EvaluateOnDeckCreated(ctx context.Context, userId string, deck *entity.Deck) ([]*entity.UserBadge, error) {
	return nil, nil
}

func (s orderTrackingBadgeEvaluation) EvaluateOnDeckCodeCreated(ctx context.Context, userId string, deckCode *entity.DeckCode) {
}

func (s orderTrackingBadgeEvaluation) EvaluateOnUserCreated(ctx context.Context, userId string, createdAt time.Time) ([]*entity.UserBadge, error) {
	return nil, nil
}

func (s orderTrackingBadgeEvaluation) EvaluateOnRecordDeleted(ctx context.Context, userId string) error {
	return nil
}

func (s orderTrackingBadgeEvaluation) EvaluateOnRecordUpdated(ctx context.Context, userId string) error {
	return nil
}

// errMatchBadgeEvaluation は対戦結果作成時のバッジ評価が失敗するスタブ。
type errMatchBadgeEvaluation struct {
	stubBadgeEvaluation
}

func (errMatchBadgeEvaluation) EvaluateOnMatchCreated(
	ctx context.Context,
	userId string,
	match *entity.Match,
) ([]*entity.UserBadge, error) {
	return nil, errors.New("badge evaluation failed")
}

// capturingEnvironmentBadgeEvaluation は環境バッジ判定に渡された引数を記録するスタブ。
type capturingEnvironmentBadgeEvaluation struct {
	officialEventId uint
	basisTime       time.Time
}

func (s *capturingEnvironmentBadgeEvaluation) EvaluateOnMatchCreated(ctx context.Context, userId string, match *entity.Match, officialEventId uint, basisTime time.Time) (*entity.Environment, error) {
	s.officialEventId = officialEventId
	s.basisTime = basisTime
	return nil, nil
}

func (s *capturingEnvironmentBadgeEvaluation) NotifyAchieved(ctx context.Context, userId string, env *entity.Environment, achievedAt time.Time, isRead bool) (string, error) {
	return "", nil
}

func (s *capturingEnvironmentBadgeEvaluation) UpdateAchievedNotification(ctx context.Context, notificationId string, env *entity.Environment, achievedAt time.Time) error {
	return nil
}

type orderTrackingEnvironmentBadgeEvaluation struct {
	calls *[]string
}

func (s orderTrackingEnvironmentBadgeEvaluation) EvaluateOnMatchCreated(ctx context.Context, userId string, match *entity.Match, officialEventId uint, basisTime time.Time) (*entity.Environment, error) {
	*s.calls = append(*s.calls, "environment_badge")
	return nil, nil
}

func (s orderTrackingEnvironmentBadgeEvaluation) NotifyAchieved(ctx context.Context, userId string, env *entity.Environment, achievedAt time.Time, isRead bool) (string, error) {
	return "", nil
}

func (s orderTrackingEnvironmentBadgeEvaluation) UpdateAchievedNotification(ctx context.Context, notificationId string, env *entity.Environment, achievedAt time.Time) error {
	return nil
}

// 通知の作成順は「ユーザバッジ→環境バッジ→称号/ランクアップ」である必要がある。
// created_at DESC(同値時はid DESC)で表示されるため、この作成順により表示順は下から
// 「ユーザバッジ→環境バッジ→称号/ランクアップ」(=上から称号/ランクアップ→環境バッジ→
// ユーザバッジ)になる。この呼び出し順が崩れると通知一覧の並び順バグが再発するため、
// 明示的に固定する。
// matchTestUserId は対戦結果のテストで一貫して使うユーザーID。デッキ・デッキコードの
// 所有者スタブにも同じ値を渡し、所有者検証を通す。
const matchTestUserId = "zor5SLfEfwfZ90yRVXzlxBEFARy2"

func TestMatchUsecase_Create_NotificationCreationOrder(t *testing.T) {
	mockCtrl := gomock.NewController(t)
	mockRepository := mock_repository.NewMockMatchInterface(mockCtrl)
	mockRecordRepository := mock_repository.NewMockRecordInterface(mockCtrl)

	var calls []string
	usecase := NewMatch(
		mockRepository,
		mockRecordRepository,
		stubDeckRepository{owner: matchTestUserId},
		stubDeckCodeRepository{owner: matchTestUserId},
		stubTagRepository{},
		orderTrackingBadgeEvaluation{calls: &calls},
		orderTrackingDesignationEvaluation{calls: &calls},
		orderTrackingEnvironmentBadgeEvaluation{calls: &calls},
		stubTransactionManager{},
	)

	recordId := "01JMPK4VF04QX714CG4PHYJ88K"
	deckId := "01JMKRNBW5TVN902YAE8GYZ367"
	userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	var gameParams []*GameParam
	gameParams = append(gameParams, NewGameParam(true, false, 0, 0, ""))

	matchParam := NewMatchParam(
		recordId, deckId, "", userId, "",
		false, false, false, false, false, false, false, false, false,
		"", "", gameParams, nil,
	)

	mockRepository.EXPECT().LockAndCountByRecordId(context.Background(), gomock.Any()).Return(0, nil)

	mockRepository.EXPECT().Create(context.Background(), gomock.Any()).Return(nil)
	// OfficialEventId != 0 の記録として扱い、環境バッジ評価も呼ばれる経路を通す。
	mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: userId, OfficialEventId: 1}, nil)

	_, err := usecase.Create(context.Background(), matchParam)

	require.NoError(t, err)
	require.Equal(t, []string{"badge", "environment_badge", "designation"}, calls)
}

// 環境バッジの判定には、対戦日だけでなく親recordの公式イベントIDも渡す必要がある。
// 大型大会(チャンピオンズリーグ・PJCS)は開催日から引いた環境と実際の対戦環境がズレるため、
// IDを渡し損ねると例外(official_event_environments)が効かず、開催日基準のバッジが付く。
func TestMatchUsecase_Create_PassesOfficialEventIdToEnvironmentBadge(t *testing.T) {
	mockCtrl := gomock.NewController(t)
	mockRepository := mock_repository.NewMockMatchInterface(mockCtrl)
	mockRecordRepository := mock_repository.NewMockRecordInterface(mockCtrl)

	captured := capturingEnvironmentBadgeEvaluation{}
	usecase := NewMatch(
		mockRepository,
		mockRecordRepository,
		stubDeckRepository{owner: matchTestUserId},
		stubDeckCodeRepository{owner: matchTestUserId},
		stubTagRepository{},
		stubBadgeEvaluation{},
		stubDesignationEvaluation{},
		&captured,
		stubTransactionManager{},
	)

	recordId := "01JMPK4VF04QX714CG4PHYJ88K"
	userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	// チャンピオンズリーグ2027横浜 マスターリーグ1日目予選
	officialEventId := uint(1113193)
	eventDate := time.Date(2026, 9, 20, 0, 0, 0, 0, time.Local)

	matchParam := NewMatchParam(
		recordId, "", "", userId, "",
		false, false, false, false, false, false, false, false, false,
		"", "", []*GameParam{NewGameParam(true, false, 0, 0, "")}, nil,
	)

	mockRepository.EXPECT().LockAndCountByRecordId(context.Background(), gomock.Any()).Return(0, nil)

	mockRepository.EXPECT().Create(context.Background(), gomock.Any()).Return(nil)
	mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(
		&entity.Record{ID: recordId, UserId: userId, OfficialEventId: officialEventId, EventDate: eventDate}, nil,
	)

	_, err := usecase.Create(context.Background(), matchParam)

	require.NoError(t, err)
	require.Equal(t, officialEventId, captured.officialEventId)
	require.Equal(t, eventDate, captured.basisTime)
}

func TestMatchUsecase(t *testing.T) {
	mockCtrl := gomock.NewController(t)
	mockRepository := mock_repository.NewMockMatchInterface(mockCtrl)
	mockRecordRepository := mock_repository.NewMockRecordInterface(mockCtrl)
	usecase := NewMatch(mockRepository, mockRecordRepository, stubDeckRepository{owner: matchTestUserId}, stubDeckCodeRepository{owner: matchTestUserId}, stubTagRepository{}, stubBadgeEvaluation{}, stubDesignationEvaluation{}, stubEnvironmentBadgeEvaluation{}, stubTransactionManager{})

	for scenario, fn := range map[string]func(
		t *testing.T,
		mockRepository *mock_repository.MockMatchInterface,
		mockRecordRepository *mock_repository.MockRecordInterface,
		usecase MatchInterface,
	){
		"FindById":                 test_MatchUsecase_FindById,
		"FindByMatchId":            test_MatchUsecase_FindByRecordId,
		"FindSummariesByRecordIds": test_MatchUsecase_FindSummariesByRecordIds,
		"Create":                   test_MatchUsecase_Create,
		"Update":                   test_MatchUsecase_Update,
		"Delete":                   test_MatchUsecase_Delete,
		"Reorder":                  test_MatchUsecase_Reorder,
	} {
		t.Run(scenario, func(t *testing.T) {
			fn(t, mockRepository, mockRecordRepository, usecase)
		})
	}
}

func test_MatchUsecase_FindById(t *testing.T, mockRepository *mock_repository.MockMatchInterface, mockRecordRepository *mock_repository.MockRecordInterface, usecase MatchInterface) {
	t.Run("正常系_指定IDのマッチを返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		match := &entity.Match{
			ID: id,
		}

		mockRepository.EXPECT().FindById(context.Background(), id).Return(match, nil)

		ret, err := usecase.FindById(context.Background(), id)

		require.NoError(t, err)
		require.Equal(t, id, ret.ID)
	})

	t.Run("異常系_リポジトリのエラーをそのまま返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(nil, errors.New(""))

		ret, err := usecase.FindById(context.Background(), id)

		require.Error(t, err)
		require.Empty(t, ret)
	})
}

func test_MatchUsecase_FindSummariesByRecordIds(t *testing.T, mockRepository *mock_repository.MockMatchInterface, mockRecordRepository *mock_repository.MockRecordInterface, usecase MatchInterface) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	t.Run("正常系_リポジトリの集計をそのまま返す", func(t *testing.T) {
		recordId, err := generateId()
		require.NoError(t, err)

		summaries := []*entity.MatchSummary{
			entity.NewMatchSummary(recordId, 5, 3, 1, 1, false, true, nil),
		}

		mockRepository.EXPECT().
			FindSummariesByRecordIds(context.Background(), uid, []string{recordId}).
			Return(summaries, nil)

		ret, err := usecase.FindSummariesByRecordIds(context.Background(), uid, []string{recordId})

		require.NoError(t, err)
		require.Len(t, ret, 1)
		require.Equal(t, recordId, ret[0].RecordId)
		require.Equal(t, 1, ret[0].Losses)
	})

	t.Run("異常系_リポジトリのエラーをそのまま返す", func(t *testing.T) {
		recordId, err := generateId()
		require.NoError(t, err)

		mockRepository.EXPECT().
			FindSummariesByRecordIds(context.Background(), uid, []string{recordId}).
			Return(nil, errors.New(""))

		ret, err := usecase.FindSummariesByRecordIds(context.Background(), uid, []string{recordId})

		require.Error(t, err)
		require.Empty(t, ret)
	})
}

func test_MatchUsecase_FindByRecordId(t *testing.T, mockRepository *mock_repository.MockMatchInterface, mockRecordRepository *mock_repository.MockRecordInterface, usecase MatchInterface) {
	t.Run("正常系_指定記録IDのマッチ一覧を返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		recordId, err := generateId()
		require.NoError(t, err)

		match := &entity.Match{
			ID:       id,
			RecordId: recordId,
		}

		matches := []*entity.Match{
			match,
		}

		mockRepository.EXPECT().FindByRecordId(context.Background(), recordId).Return(matches, nil)

		ret, err := usecase.FindByRecordId(context.Background(), recordId)

		require.NoError(t, err)
		require.Equal(t, id, ret[0].ID)
		require.Equal(t, recordId, ret[0].RecordId)
	})

	t.Run("正常系_該当なしの場合は空スライスを返す", func(t *testing.T) {
		matchId, err := generateId()
		require.NoError(t, err)

		matches := []*entity.Match{}

		mockRepository.EXPECT().FindByRecordId(context.Background(), matchId).Return(matches, nil)

		ret, err := usecase.FindByRecordId(context.Background(), matchId)

		require.NoError(t, err)
		require.Equal(t, len(matches), len(ret))
	})

	t.Run("異常系_リポジトリのエラーをそのまま返す", func(t *testing.T) {
		recordId, err := generateId()
		require.NoError(t, err)

		mockRepository.EXPECT().FindByRecordId(context.Background(), recordId).Return(nil, errors.New(""))

		ret, err := usecase.FindByRecordId(context.Background(), recordId)

		require.Error(t, err)
		require.Empty(t, ret)
	})
}

// バッジ評価に失敗しても、対戦結果は既に保存されているので作成は成功させる。
// エラーを返すと、保存できているのに「作成に失敗」と見えてユーザーが作り直し、
// 同じ対戦結果が二重に登録されてしまう(記録・デッキの作成と同じ方針)。
func TestMatchUsecase_Create_SucceedsEvenIfBadgeEvaluationFails(t *testing.T) {
	mockCtrl := gomock.NewController(t)
	mockRepository := mock_repository.NewMockMatchInterface(mockCtrl)
	mockRecordRepository := mock_repository.NewMockRecordInterface(mockCtrl)

	usecase := NewMatch(
		mockRepository,
		mockRecordRepository,
		stubDeckRepository{owner: matchTestUserId},
		stubDeckCodeRepository{owner: matchTestUserId},
		stubTagRepository{},
		errMatchBadgeEvaluation{},
		stubDesignationEvaluation{},
		stubEnvironmentBadgeEvaluation{},
		stubTransactionManager{},
	)

	recordId := "01JMPK4VF04QX714CG4PHYJ88K"
	deckId := "01JMKRNBW5TVN902YAE8GYZ367"
	userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	// 検証を通す最小構成は既存の「正常系_BO1のマッチをゲーム込みで作成する」と同じ
	gameParams := []*GameParam{NewGameParam(true, false, 0, 0, "")}

	param := NewMatchParam(
		recordId,
		deckId,
		"",
		userId,
		"",
		false,
		false,
		false,
		false,
		false,
		false,
		false,
		false,
		false,
		"",
		"",
		gameParams,
		nil,
	)

	mockRepository.EXPECT().LockAndCountByRecordId(context.Background(), gomock.Any()).Return(0, nil)

	mockRepository.EXPECT().Create(context.Background(), gomock.Any()).Return(nil)
	mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: userId}, nil).AnyTimes()

	ret, err := usecase.Create(context.Background(), param)

	require.NoError(t, err)
	require.NotNil(t, ret)
}

func test_MatchUsecase_Create(t *testing.T, mockRepository *mock_repository.MockMatchInterface, mockRecordRepository *mock_repository.MockRecordInterface, usecase MatchInterface) {
	t.Run("正常系_BO1のマッチをゲーム込みで作成する", func(t *testing.T) {
		recordId := "01JMPK4VF04QX714CG4PHYJ88K"
		deckId := "01JMKRNBW5TVN902YAE8GYZ367"
		userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		var gameParams []*GameParam
		gameParams = append(
			gameParams,
			NewGameParam(
				true,
				false,
				0,
				0,
				"",
			),
		)

		var pokemonSpriteParams []*PokemonSpriteParam

		matchParam := NewMatchParam(
			recordId,
			deckId,
			"",
			userId,
			"",
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false, // drawFlg
			"",
			"",
			gameParams,
			pokemonSpriteParams,
		)

		mockRepository.EXPECT().LockAndCountByRecordId(context.Background(), gomock.Any()).Return(0, nil)

		mockRepository.EXPECT().Create(context.Background(), gomock.Any()).Return(nil)
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: userId}, nil)

		ret, err := usecase.Create(context.Background(), matchParam)

		require.NoError(t, err)

		require.NotEmpty(t, ret.ID)
		require.NotEmpty(t, ret.CreatedAt)
		require.Equal(t, recordId, ret.RecordId)
		require.Equal(t, deckId, ret.DeckId)
		require.Equal(t, userId, ret.UserId)
		require.Equal(t, matchParam.OpponentsUserId, ret.OpponentsUserId)
		require.Equal(t, matchParam.BO3Flg, ret.BO3Flg)
		require.Equal(t, matchParam.QualifyingRoundFlg, ret.QualifyingRoundFlg)
		require.Equal(t, matchParam.FinalTournamentFlg, ret.FinalTournamentFlg)
		require.Equal(t, matchParam.DefaultVictoryFlg, ret.DefaultVictoryFlg)
		require.Equal(t, matchParam.DefaultDefeatFlg, ret.DefaultDefeatFlg)
		require.Equal(t, matchParam.VictoryFlg, ret.VictoryFlg)
		require.Equal(t, matchParam.OpponentsDeckInfo, ret.OpponentsDeckInfo)
		require.Equal(t, matchParam.Memo, ret.Memo)

		require.Equal(t, len(gameParams), len(ret.Games))
		require.NotEmpty(t, ret.Games[0].ID)
		require.NotEmpty(t, ret.Games[0].CreatedAt)
		require.NotEmpty(t, ret.Games[0].MatchId)
		require.Equal(t, userId, ret.Games[0].UserId)
		require.Equal(t, gameParams[0].GoFirst, ret.Games[0].GoFirst)
		require.Equal(t, gameParams[0].WinningFlg, ret.Games[0].WinningFlg)
		require.Equal(t, gameParams[0].YourPrizeCards, ret.Games[0].YourPrizeCards)
		require.Equal(t, gameParams[0].OpponentsPrizeCards, ret.Games[0].OpponentsPrizeCards)
		require.Equal(t, gameParams[0].Memo, ret.Games[0].Memo)
	})

	t.Run("正常系_集計対象外の指定があれば保存し_指定なしは集計に含める", func(t *testing.T) {
		recordId := "01JMPK4VF04QX714CG4PHYJ88K"
		deckId := "01JMKRNBW5TVN902YAE8GYZ367"
		userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		cases := []struct {
			name string
			flg  *bool
			want bool
		}{
			{"指定なし", nil, false},
			{"含める", boolPtr(false), false},
			{"除外", boolPtr(true), true},
		}
		for _, c := range cases {
			mockRepository.EXPECT().LockAndCountByRecordId(context.Background(), gomock.Any()).Return(0, nil)
			mockRepository.EXPECT().Create(context.Background(), gomock.Any()).DoAndReturn(
				func(_ context.Context, m *entity.Match) error {
					// 保存されるエンティティにもフラグが載っている
					require.Equal(t, c.want, m.IgnoreStatsFlg, c.name)
					return nil
				},
			)
			mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: userId}, nil)

			ret, err := usecase.Create(context.Background(), newIgnoreStatsTestMatchParam(recordId, deckId, userId, c.flg))

			require.NoError(t, err, c.name)
			require.Equal(t, c.want, ret.IgnoreStatsFlg, c.name)
		}
	})

	t.Run("正常系_BO3のマッチを複数ゲーム込みで作成する", func(t *testing.T) {
		recordId := "01JMPK4VF04QX714CG4PHYJ88K"
		deckId := "01JMKRNBW5TVN902YAE8GYZ367"
		userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		var gameParams []*GameParam
		gameParams = append(
			gameParams,
			NewGameParam(
				true,
				true,
				0,
				0,
				"",
			),
			NewGameParam(
				false,
				true,
				0,
				0,
				"",
			),
		)

		var pokemonSpriteParams []*PokemonSpriteParam

		matchParam := NewMatchParam(
			recordId,
			deckId,
			"",
			userId,
			"",
			true,
			false,
			false,
			false,
			false,
			false,
			true,
			false,
			false, // drawFlg
			"",
			"",
			gameParams,
			pokemonSpriteParams,
		)

		mockRepository.EXPECT().LockAndCountByRecordId(context.Background(), gomock.Any()).Return(0, nil)

		mockRepository.EXPECT().Create(context.Background(), gomock.Any()).Return(nil)
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: userId}, nil)

		ret, err := usecase.Create(context.Background(), matchParam)

		require.NoError(t, err)

		require.NotEmpty(t, ret.ID)
		require.NotEmpty(t, ret.CreatedAt)
		require.Equal(t, recordId, ret.RecordId)
		require.Equal(t, deckId, ret.DeckId)
		require.Equal(t, userId, ret.UserId)
		require.Equal(t, matchParam.OpponentsUserId, ret.OpponentsUserId)
		require.Equal(t, matchParam.BO3Flg, ret.BO3Flg)
		require.Equal(t, matchParam.QualifyingRoundFlg, ret.QualifyingRoundFlg)
		require.Equal(t, matchParam.FinalTournamentFlg, ret.FinalTournamentFlg)
		require.Equal(t, matchParam.DefaultVictoryFlg, ret.DefaultVictoryFlg)
		require.Equal(t, matchParam.DefaultDefeatFlg, ret.DefaultDefeatFlg)
		require.Equal(t, matchParam.VictoryFlg, ret.VictoryFlg)
		require.Equal(t, matchParam.OpponentsDeckInfo, ret.OpponentsDeckInfo)
		require.Equal(t, matchParam.Memo, ret.Memo)

		require.Equal(t, len(gameParams), len(ret.Games))
		require.NotEmpty(t, ret.Games[0].ID)
		require.NotEmpty(t, ret.Games[0].CreatedAt)
		require.NotEmpty(t, ret.Games[0].MatchId)
		require.Equal(t, userId, ret.Games[0].UserId)
		require.Equal(t, gameParams[0].GoFirst, ret.Games[0].GoFirst)
		require.Equal(t, gameParams[0].WinningFlg, ret.Games[0].WinningFlg)
		require.Equal(t, gameParams[0].YourPrizeCards, ret.Games[0].YourPrizeCards)
		require.Equal(t, gameParams[0].OpponentsPrizeCards, ret.Games[0].OpponentsPrizeCards)
		require.Equal(t, gameParams[0].Memo, ret.Games[0].Memo)
		require.NotEmpty(t, ret.Games[1].ID)
		require.NotEmpty(t, ret.Games[1].CreatedAt)
		require.NotEmpty(t, ret.Games[1].MatchId)
		require.Equal(t, userId, ret.Games[1].UserId)
		require.Equal(t, gameParams[1].GoFirst, ret.Games[1].GoFirst)
		require.Equal(t, gameParams[1].WinningFlg, ret.Games[1].WinningFlg)
		require.Equal(t, gameParams[1].YourPrizeCards, ret.Games[1].YourPrizeCards)
		require.Equal(t, gameParams[1].OpponentsPrizeCards, ret.Games[1].OpponentsPrizeCards)
		require.Equal(t, gameParams[1].Memo, ret.Games[1].Memo)
	})

	t.Run("異常系_リポジトリのCreate失敗時はエラーを返す", func(t *testing.T) {
		recordId := "01JMPK4VF04QX714CG4PHYJ88K"
		deckId := "01JMKRNBW5TVN902YAE8GYZ367"
		userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		var gameParams []*GameParam
		gameParams = append(
			gameParams,
			NewGameParam(
				true,
				false,
				0,
				0,
				"",
			),
		)

		var pokemonSpriteParams []*PokemonSpriteParam

		matchParam := NewMatchParam(
			recordId,
			deckId,
			"",
			userId,
			"",
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false, // drawFlg
			"",
			"",
			gameParams,
			pokemonSpriteParams,
		)

		// 作成時の所有者検証が親recordを引く(保存に失敗する前に通る)
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: userId}, nil)
		mockRepository.EXPECT().LockAndCountByRecordId(context.Background(), gomock.Any()).Return(0, nil)
		mockRepository.EXPECT().Create(context.Background(), gomock.Any()).Return(errors.New(""))

		ret, err := usecase.Create(context.Background(), matchParam)

		require.Error(t, err)
		require.Empty(t, ret)
	})

	t.Run("異常系_記録の対戦結果が上限に達していれば足さずにErrTooManyMatchesを返す", func(t *testing.T) {
		recordId := "01JMPK4VF04QX714CG4PHYJ88K"
		deckId := "01JMKRNBW5TVN902YAE8GYZ367"
		userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		var gameParams []*GameParam
		gameParams = append(
			gameParams,
			NewGameParam(
				true,
				false,
				0,
				0,
				"",
			),
		)

		var pokemonSpriteParams []*PokemonSpriteParam

		matchParam := NewMatchParam(
			recordId,
			deckId,
			"",
			userId,
			"",
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false, // drawFlg
			"",
			"",
			gameParams,
			pokemonSpriteParams,
		)

		// 作成時の所有者検証が親recordを引く(保存に失敗する前に通る)
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: userId}, nil)
		mockRepository.EXPECT().LockAndCountByRecordId(context.Background(), recordId).Return(MaxMatchesPerRecord, nil)
		// 上限に達しているので、保存(Create)は呼ばれない(呼ばれるとモックが失敗にする)

		ret, err := usecase.Create(context.Background(), matchParam)

		require.ErrorIs(t, err, apperror.ErrTooManyMatches)
		require.Empty(t, ret)
	})

	t.Run("正常系_上限の1件手前までは足せる", func(t *testing.T) {
		recordId := "01JMPK4VF04QX714CG4PHYJ88K"
		deckId := "01JMKRNBW5TVN902YAE8GYZ367"
		userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		var gameParams []*GameParam
		gameParams = append(
			gameParams,
			NewGameParam(
				true,
				false,
				0,
				0,
				"",
			),
		)

		var pokemonSpriteParams []*PokemonSpriteParam

		matchParam := NewMatchParam(
			recordId,
			deckId,
			"",
			userId,
			"",
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false, // drawFlg
			"",
			"",
			gameParams,
			pokemonSpriteParams,
		)

		// 作成時の所有者検証が親recordを引く(保存に失敗する前に通る)
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: userId}, nil)
		mockRepository.EXPECT().LockAndCountByRecordId(context.Background(), recordId).Return(MaxMatchesPerRecord-1, nil)
		// 上限の判定を通ったことを、保存まで進むことで確かめる(保存の失敗は、そのあとの処理を省くため)
		mockRepository.EXPECT().Create(context.Background(), gomock.Any()).Return(errors.New("stop here"))

		ret, err := usecase.Create(context.Background(), matchParam)

		require.ErrorContains(t, err, "stop here")
		require.Empty(t, ret)
	})

	t.Run("異常系_件数の確認に失敗したら足さずにエラーを返す", func(t *testing.T) {
		recordId := "01JMPK4VF04QX714CG4PHYJ88K"
		deckId := "01JMKRNBW5TVN902YAE8GYZ367"
		userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		var gameParams []*GameParam
		gameParams = append(
			gameParams,
			NewGameParam(
				true,
				false,
				0,
				0,
				"",
			),
		)

		var pokemonSpriteParams []*PokemonSpriteParam

		matchParam := NewMatchParam(
			recordId,
			deckId,
			"",
			userId,
			"",
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false, // drawFlg
			"",
			"",
			gameParams,
			pokemonSpriteParams,
		)

		// 作成時の所有者検証が親recordを引く(保存に失敗する前に通る)
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: userId}, nil)
		mockRepository.EXPECT().LockAndCountByRecordId(context.Background(), recordId).Return(0, errors.New("count failed"))

		ret, err := usecase.Create(context.Background(), matchParam)

		require.ErrorContains(t, err, "count failed")
		require.Empty(t, ret)
	})
}

func test_MatchUsecase_Update(t *testing.T, mockRepository *mock_repository.MockMatchInterface, mockRecordRepository *mock_repository.MockRecordInterface, usecase MatchInterface) {
	t.Run("正常系_既存ゲームのIDを維持してゲーム内容を更新する", func(t *testing.T) {
		matchId, _ := generateId()
		datetime := time.Now().Local()
		recordId := "01JMPK4VF04QX714CG4PHYJ88K"
		deckId := "01JMKRNBW5TVN902YAE8GYZ367"
		userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		gameId, _ := generateId()

		var games []*entity.Game
		games = append(
			games,
			entity.NewGame(
				gameId,
				datetime,
				matchId,
				userId,
				true,
				true,
				0,
				0,
				"",
			),
		)

		var pokemonSprite []*entity.PokemonSprite

		match := entity.NewMatch(
			matchId,
			datetime,
			recordId,
			deckId,
			"",
			userId,
			"",
			false,
			false,
			false,
			false,
			false,
			false,
			true,
			false,
			false, // drawFlg
			"",
			"",
			games,
			pokemonSprite,
		)

		mockRepository.EXPECT().FindById(context.Background(), matchId).Return(match, nil)
		// 更新時の所有者検証(verifyRecordOwnership)が親recordを引く
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: userId}, nil)
		mockRepository.EXPECT().Update(context.Background(), gomock.Any()).Return(nil)

		var gameParams []*GameParam
		gameParams = append(
			gameParams,
			NewGameParam(
				true,
				false,
				0,
				0,
				"",
			),
		)

		var pokemonSpriteParams []*PokemonSpriteParam

		matchParam := NewMatchParam(
			recordId,
			deckId,
			"",
			userId,
			"",
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false, // drawFlg
			"",
			"",
			gameParams,
			pokemonSpriteParams,
		)

		ret, err := usecase.Update(context.Background(), matchId, matchParam)

		require.NoError(t, err)
		require.Equal(t, matchId, ret.ID)
		require.Equal(t, datetime, ret.CreatedAt)
		require.Equal(t, recordId, ret.RecordId)
		require.Equal(t, userId, ret.UserId)
		require.Equal(t, false, ret.VictoryFlg)

		require.Equal(t, len(gameParams), len(ret.Games))
		require.Equal(t, gameId, ret.Games[0].ID)
		require.Equal(t, true, ret.Games[0].GoFirst)
		require.Equal(t, false, ret.Games[0].WinningFlg)
	})

	t.Run("正常系_BO3化でゲームが増える場合は新規ゲームにIDを採番する", func(t *testing.T) {
		matchId, _ := generateId()
		datetime := time.Now().Local()
		recordId := "01JMPK4VF04QX714CG4PHYJ88K"
		deckId := "01JMKRNBW5TVN902YAE8GYZ367"
		userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		gameId, _ := generateId()

		var games []*entity.Game
		games = append(
			games,
			entity.NewGame(
				gameId,
				datetime,
				matchId,
				userId,
				true,
				true,
				0,
				0,
				"",
			),
		)

		var pokemonSprite []*entity.PokemonSprite

		match := entity.NewMatch(
			matchId,
			datetime,
			recordId,
			deckId,
			"",
			userId,
			"",
			false,
			false,
			false,
			false,
			false,
			false,
			true,
			false,
			false, // drawFlg
			"",
			"",
			games,
			pokemonSprite,
		)

		mockRepository.EXPECT().FindById(context.Background(), matchId).Return(match, nil)
		// 更新時の所有者検証(verifyRecordOwnership)が親recordを引く
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: userId}, nil)
		mockRepository.EXPECT().Update(context.Background(), gomock.Any()).Return(nil)

		var gameParams []*GameParam
		gameParams = append(
			gameParams,
			NewGameParam(
				true,
				false,
				0,
				0,
				"",
			),
			NewGameParam(
				true,
				true,
				0,
				0,
				"",
			),
			NewGameParam(
				false,
				true,
				0,
				0,
				"",
			),
		)

		var pokemonSpriteParams []*PokemonSpriteParam

		matchParam := NewMatchParam(
			recordId,
			deckId,
			"",
			userId,
			"",
			true,
			false,
			false,
			false,
			false,
			false,
			true,
			false,
			false, // drawFlg
			"",
			"",
			gameParams,
			pokemonSpriteParams,
		)

		ret, err := usecase.Update(context.Background(), matchId, matchParam)

		require.NoError(t, err)
		require.Equal(t, matchId, ret.ID)
		require.Equal(t, datetime, ret.CreatedAt)
		require.Equal(t, recordId, ret.RecordId)
		require.Equal(t, userId, ret.UserId)
		require.Equal(t, true, ret.BO3Flg)
		require.Equal(t, true, ret.VictoryFlg)

		require.Equal(t, len(gameParams), len(ret.Games))

		require.Equal(t, gameId, ret.Games[0].ID)
		require.Equal(t, true, ret.Games[0].GoFirst)
		require.Equal(t, false, ret.Games[0].WinningFlg)

		require.NotEmpty(t, ret.Games[1].ID)
		require.Equal(t, true, ret.Games[1].GoFirst)
		require.Equal(t, true, ret.Games[1].WinningFlg)

		require.NotEmpty(t, ret.Games[2].ID)
		require.Equal(t, false, ret.Games[2].GoFirst)
		require.Equal(t, true, ret.Games[2].WinningFlg)
	})

	t.Run("正常系_集計対象外は指定があれば書き換え_指定なしは今の値を引き継ぐ", func(t *testing.T) {
		recordId := "01JMPK4VF04QX714CG4PHYJ88K"
		deckId := "01JMKRNBW5TVN902YAE8GYZ367"
		userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		cases := []struct {
			name    string
			current bool
			flg     *bool
			want    bool
		}{
			// フラグを知らない古い画面からの更新で、除外が外れないこと
			{"除外中に指定なし", true, nil, true},
			{"含める中に指定なし", false, nil, false},
			{"除外中に含める", true, boolPtr(false), false},
			{"含める中に除外", false, boolPtr(true), true},
		}
		for _, c := range cases {
			matchId, _ := generateId()
			datetime := time.Now().Local()
			gameId, _ := generateId()

			current := entity.NewMatch(
				matchId, datetime, recordId, deckId, "", userId, "",
				false, false, false, false, false, false, true, false, false, "", "",
				[]*entity.Game{entity.NewGame(gameId, datetime, matchId, userId, true, true, 0, 0, "")},
				nil,
			)
			current.IgnoreStatsFlg = c.current

			mockRepository.EXPECT().FindById(context.Background(), matchId).Return(current, nil)
			mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: userId}, nil)
			mockRepository.EXPECT().Update(context.Background(), gomock.Any()).DoAndReturn(
				func(_ context.Context, m *entity.Match) error {
					require.Equal(t, c.want, m.IgnoreStatsFlg, c.name)
					return nil
				},
			)

			ret, err := usecase.Update(context.Background(), matchId, newIgnoreStatsTestMatchParam(recordId, deckId, userId, c.flg))

			require.NoError(t, err, c.name)
			require.Equal(t, c.want, ret.IgnoreStatsFlg, c.name)
		}
	})

	t.Run("正常系_BO1化でゲームが減る場合は先頭ゲームのみ残す", func(t *testing.T) {
		matchId, _ := generateId()
		datetime := time.Now().Local()
		recordId := "01JMPK4VF04QX714CG4PHYJ88K"
		deckId := "01JMKRNBW5TVN902YAE8GYZ367"
		userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		gameId1, _ := generateId()
		gameId2, _ := generateId()

		var games []*entity.Game
		games = append(
			games,
			entity.NewGame(
				gameId1,
				datetime,
				matchId,
				userId,
				true,
				true,
				0,
				0,
				"",
			),
			entity.NewGame(
				gameId2,
				datetime,
				matchId,
				userId,
				true,
				true,
				0,
				0,
				"",
			),
		)

		var pokemonSprite []*entity.PokemonSprite

		match := entity.NewMatch(
			matchId,
			datetime,
			recordId,
			deckId,
			"",
			userId,
			"",
			true,
			false,
			false,
			false,
			false,
			false,
			true,
			false,
			false, // drawFlg
			"",
			"",
			games,
			pokemonSprite,
		)

		mockRepository.EXPECT().FindById(context.Background(), matchId).Return(match, nil)
		// 更新時の所有者検証(verifyRecordOwnership)が親recordを引く
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: userId}, nil)
		mockRepository.EXPECT().Update(context.Background(), gomock.Any()).Return(nil)

		var gameParams []*GameParam
		gameParams = append(
			gameParams,
			NewGameParam(
				true,
				false,
				0,
				0,
				"",
			),
		)

		var pokemonSpriteParams []*PokemonSpriteParam

		matchParam := NewMatchParam(
			recordId,
			deckId,
			"",
			userId,
			"",
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false, // drawFlg
			"",
			"",
			gameParams,
			pokemonSpriteParams,
		)

		ret, err := usecase.Update(context.Background(), matchId, matchParam)

		require.NoError(t, err)
		require.Equal(t, matchId, ret.ID)
		require.Equal(t, datetime, ret.CreatedAt)
		require.Equal(t, recordId, ret.RecordId)
		require.Equal(t, userId, ret.UserId)
		require.Equal(t, false, ret.BO3Flg)
		require.Equal(t, false, ret.VictoryFlg)

		require.Equal(t, len(gameParams), len(ret.Games))

		require.Equal(t, gameId1, ret.Games[0].ID)
		require.Equal(t, true, ret.Games[0].GoFirst)
		require.Equal(t, false, ret.Games[0].WinningFlg)
	})

	t.Run("異常系_取得失敗時はエラーを返す", func(t *testing.T) {
		matchId, _ := generateId()
		recordId := "01JMPK4VF04QX714CG4PHYJ88K"
		deckId := "01JMKRNBW5TVN902YAE8GYZ367"
		userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		var gameParams []*GameParam
		gameParams = append(
			gameParams,
			NewGameParam(
				true,
				false,
				0,
				0,
				"",
			),
		)

		var pokemonSpriteParams []*PokemonSpriteParam

		matchParam := NewMatchParam(
			recordId,
			deckId,
			"",
			userId,
			"",
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false, // drawFlg
			"",
			"",
			gameParams,
			pokemonSpriteParams,
		)

		mockRepository.EXPECT().FindById(context.Background(), matchId).Return(nil, errors.New(""))

		ret, err := usecase.Update(context.Background(), matchId, matchParam)

		require.Error(t, err)
		require.Empty(t, ret)
	})

	t.Run("異常系_リポジトリのUpdate失敗時はエラーを返す", func(t *testing.T) {
		matchId, _ := generateId()
		datetime := time.Now().Local()
		recordId := "01JMPK4VF04QX714CG4PHYJ88K"
		deckId := "01JMKRNBW5TVN902YAE8GYZ367"
		userId := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		gameId, _ := generateId()

		var games []*entity.Game
		games = append(
			games,
			entity.NewGame(
				gameId,
				datetime,
				matchId,
				userId,
				true,
				true,
				0,
				0,
				"",
			),
		)

		var pokemonSprite []*entity.PokemonSprite

		match := entity.NewMatch(
			matchId,
			datetime,
			recordId,
			deckId,
			"",
			userId,
			"",
			false,
			false,
			false,
			false,
			false,
			false,
			true,
			false,
			false, // drawFlg
			"",
			"",
			games,
			pokemonSprite,
		)

		var gameParams []*GameParam
		gameParams = append(
			gameParams,
			NewGameParam(
				true,
				false,
				0,
				0,
				"",
			),
		)

		var pokemonSpriteParams []*PokemonSpriteParam

		matchParam := NewMatchParam(
			recordId,
			deckId,
			"",
			userId,
			"",
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false,
			false, // drawFlg
			"",
			"",
			gameParams,
			pokemonSpriteParams,
		)

		mockRepository.EXPECT().FindById(context.Background(), matchId).Return(match, nil)
		// 更新時の所有者検証(verifyRecordOwnership)が親recordを引く
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: userId}, nil)
		mockRepository.EXPECT().Update(context.Background(), gomock.Any()).Return(errors.New(""))

		ret, err := usecase.Update(context.Background(), matchId, matchParam)

		require.Error(t, err)
		require.Empty(t, ret)
	})
}

func test_MatchUsecase_Delete(t *testing.T, mockRepository *mock_repository.MockMatchInterface, mockRecordRepository *mock_repository.MockRecordInterface, usecase MatchInterface) {
	t.Run("正常系_マッチを取得してから削除する", func(t *testing.T) {
		id, _ := generateId()
		match := &entity.Match{ID: id, UserId: "user-1"}

		mockRepository.EXPECT().FindById(context.Background(), id).Return(match, nil)
		mockRepository.EXPECT().Delete(context.Background(), id).Return(nil)

		err := usecase.Delete(context.Background(), id)

		require.NoError(t, err)
	})

	t.Run("異常系_FindByIdが失敗する場合", func(t *testing.T) {
		id, _ := generateId()

		mockRepository.EXPECT().FindById(context.Background(), id).Return(nil, errors.New(""))

		err := usecase.Delete(context.Background(), id)

		require.Error(t, err)
	})

	t.Run("異常系_Deleteが失敗する場合", func(t *testing.T) {
		id, _ := generateId()
		match := &entity.Match{ID: id, UserId: "user-1"}

		mockRepository.EXPECT().FindById(context.Background(), id).Return(match, nil)
		mockRepository.EXPECT().Delete(context.Background(), id).Return(errors.New(""))

		err := usecase.Delete(context.Background(), id)

		require.Error(t, err)
	})
}

func test_MatchUsecase_Reorder(t *testing.T, mockRepository *mock_repository.MockMatchInterface, mockRecordRepository *mock_repository.MockRecordInterface, usecase MatchInterface) {
	t.Run("正常系_指定順序でリポジトリのReorderを呼び出す", func(t *testing.T) {
		recordId, _ := generateId()
		id1, _ := generateId()
		id2, _ := generateId()

		orders := []*entity.MatchOrder{
			{ID: id1, QualifyingRoundFlg: false, FinalTournamentFlg: true},
			{ID: id2, QualifyingRoundFlg: true, FinalTournamentFlg: false},
		}

		mockRepository.EXPECT().Reorder(context.Background(), recordId, orders).Return(nil)

		err := usecase.Reorder(context.Background(), recordId, orders)

		require.NoError(t, err)
	})

	t.Run("異常系_リポジトリのエラーをそのまま返す", func(t *testing.T) {
		recordId, _ := generateId()
		orders := []*entity.MatchOrder{}

		mockRepository.EXPECT().Reorder(context.Background(), recordId, orders).Return(errors.New(""))

		err := usecase.Reorder(context.Background(), recordId, orders)

		require.Error(t, err)
	})
}

// newIgnoreStatsTestMatchParam は集計対象外の検証に使う、BO1・1ゲームの最小の MatchParam を作る。
func newIgnoreStatsTestMatchParam(recordId, deckId, userId string, ignoreStatsFlg *bool) *MatchParam {
	param := NewMatchParam(
		recordId,
		deckId,
		"",
		userId,
		"",
		false,
		false,
		false,
		false,
		false,
		false,
		true,
		false,
		false, // drawFlg
		"",
		"",
		[]*GameParam{NewGameParam(true, true, 0, 0, "")},
		nil,
	)
	param.IgnoreStatsFlg = ignoreStatsFlg
	return param
}

func boolPtr(v bool) *bool { return &v }

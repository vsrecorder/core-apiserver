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

// 参照先(デッキ・デッキコード・記録)の所有者検証。
// 他人のものと存在しないものは、IDの存在を教えないためどちらも ErrRecordNotFound にする。
func TestVerifyOwnership(t *testing.T) {
	uid := "owner"
	other := "someone-else"
	id := "01HD7Y3K8D6FDHMHTZ2GT41TN2"

	t.Run("verifyDeckOwnership", func(t *testing.T) {
		newMock := func(t *testing.T) *mock_repository.MockDeckInterface {
			return mock_repository.NewMockDeckInterface(gomock.NewController(t))
		}

		t.Run("正常系_未指定なら参照なしとして通す", func(t *testing.T) {
			// 参照が無いのでリポジトリは呼ばれない(EXPECT を書かない)
			require.NoError(t, verifyDeckOwnership(context.Background(), newMock(t), uid, ""))
		})

		t.Run("正常系_本人のデッキは通す", func(t *testing.T) {
			repo := newMock(t)
			repo.EXPECT().FindById(context.Background(), id).Return(&entity.Deck{ID: id, UserId: uid}, nil)

			require.NoError(t, verifyDeckOwnership(context.Background(), repo, uid, id))
		})

		t.Run("異常系_他人のデッキはErrRecordNotFound", func(t *testing.T) {
			repo := newMock(t)
			repo.EXPECT().FindById(context.Background(), id).Return(&entity.Deck{ID: id, UserId: other}, nil)

			require.ErrorIs(t, verifyDeckOwnership(context.Background(), repo, uid, id), apperror.ErrRecordNotFound)
		})

		t.Run("異常系_存在しないデッキはErrRecordNotFound", func(t *testing.T) {
			repo := newMock(t)
			repo.EXPECT().FindById(context.Background(), id).Return(nil, apperror.ErrRecordNotFound)

			require.ErrorIs(t, verifyDeckOwnership(context.Background(), repo, uid, id), apperror.ErrRecordNotFound)
		})

		t.Run("異常系_リポジトリのエラーはそのまま返す", func(t *testing.T) {
			repo := newMock(t)
			repoErr := errors.New("db down")
			repo.EXPECT().FindById(context.Background(), id).Return(nil, repoErr)

			require.ErrorIs(t, verifyDeckOwnership(context.Background(), repo, uid, id), repoErr)
		})
	})

	t.Run("verifyDeckCodeOwnership", func(t *testing.T) {
		newMock := func(t *testing.T) *mock_repository.MockDeckCodeInterface {
			return mock_repository.NewMockDeckCodeInterface(gomock.NewController(t))
		}

		t.Run("正常系_未指定なら参照なしとして通す", func(t *testing.T) {
			require.NoError(t, verifyDeckCodeOwnership(context.Background(), newMock(t), uid, ""))
		})

		t.Run("正常系_本人のデッキコードは通す", func(t *testing.T) {
			repo := newMock(t)
			repo.EXPECT().FindById(context.Background(), id).Return(&entity.DeckCode{ID: id, UserId: uid}, nil)

			require.NoError(t, verifyDeckCodeOwnership(context.Background(), repo, uid, id))
		})

		t.Run("異常系_他人のデッキコードはErrRecordNotFound", func(t *testing.T) {
			repo := newMock(t)
			repo.EXPECT().FindById(context.Background(), id).Return(&entity.DeckCode{ID: id, UserId: other}, nil)

			require.ErrorIs(t, verifyDeckCodeOwnership(context.Background(), repo, uid, id), apperror.ErrRecordNotFound)
		})

		t.Run("異常系_存在しないデッキコードはErrRecordNotFound", func(t *testing.T) {
			repo := newMock(t)
			repo.EXPECT().FindById(context.Background(), id).Return(nil, apperror.ErrRecordNotFound)

			require.ErrorIs(t, verifyDeckCodeOwnership(context.Background(), repo, uid, id), apperror.ErrRecordNotFound)
		})
	})

	t.Run("verifyRecordOwnership", func(t *testing.T) {
		newMock := func(t *testing.T) *mock_repository.MockRecordInterface {
			return mock_repository.NewMockRecordInterface(gomock.NewController(t))
		}

		t.Run("正常系_本人の記録は通す", func(t *testing.T) {
			repo := newMock(t)
			repo.EXPECT().FindById(context.Background(), id).Return(&entity.Record{ID: id, UserId: uid}, nil)

			require.NoError(t, verifyRecordOwnership(context.Background(), repo, uid, id))
		})

		t.Run("異常系_他人の記録はErrRecordNotFound", func(t *testing.T) {
			repo := newMock(t)
			repo.EXPECT().FindById(context.Background(), id).Return(&entity.Record{ID: id, UserId: other}, nil)

			require.ErrorIs(t, verifyRecordOwnership(context.Background(), repo, uid, id), apperror.ErrRecordNotFound)
		})

		t.Run("異常系_存在しない記録はErrRecordNotFound", func(t *testing.T) {
			repo := newMock(t)
			repo.EXPECT().FindById(context.Background(), id).Return(nil, apperror.ErrRecordNotFound)

			require.ErrorIs(t, verifyRecordOwnership(context.Background(), repo, uid, id), apperror.ErrRecordNotFound)
		})
	})

	t.Run("verifyUnofficialEventOwnership", func(t *testing.T) {
		newMock := func(t *testing.T) *mock_repository.MockUnofficialEventInterface {
			return mock_repository.NewMockUnofficialEventInterface(gomock.NewController(t))
		}

		t.Run("正常系_未指定なら参照なしとして通す", func(t *testing.T) {
			// 参照が無いのでリポジトリは呼ばれない(EXPECT を書かない)
			require.NoError(t, verifyUnofficialEventOwnership(context.Background(), newMock(t), uid, ""))
		})

		t.Run("正常系_本人の自由形式イベントは通す", func(t *testing.T) {
			repo := newMock(t)
			repo.EXPECT().FindById(context.Background(), id).Return(&entity.UnofficialEvent{ID: id, UserId: uid}, nil)

			require.NoError(t, verifyUnofficialEventOwnership(context.Background(), repo, uid, id))
		})

		t.Run("異常系_他人の自由形式イベントはErrRecordNotFound", func(t *testing.T) {
			repo := newMock(t)
			repo.EXPECT().FindById(context.Background(), id).Return(&entity.UnofficialEvent{ID: id, UserId: other}, nil)

			require.ErrorIs(t, verifyUnofficialEventOwnership(context.Background(), repo, uid, id), apperror.ErrRecordNotFound)
		})

		t.Run("異常系_存在しない自由形式イベントはErrRecordNotFound", func(t *testing.T) {
			repo := newMock(t)
			repo.EXPECT().FindById(context.Background(), id).Return(nil, apperror.ErrRecordNotFound)

			require.ErrorIs(t, verifyUnofficialEventOwnership(context.Background(), repo, uid, id), apperror.ErrRecordNotFound)
		})

		t.Run("異常系_リポジトリのエラーはそのまま返す", func(t *testing.T) {
			repo := newMock(t)
			repoErr := errors.New("db down")
			repo.EXPECT().FindById(context.Background(), id).Return(nil, repoErr)

			require.ErrorIs(t, verifyUnofficialEventOwnership(context.Background(), repo, uid, id), repoErr)
		})
	})
}

// 他人のデッキにデッキコードを足せると、そのデッキの公開一覧の「最新デッキコード」を
// 差し替えられてしまう。外部サイトへの取得も保存も始める前に弾くこと。
func TestDeckCodeUsecase_Create_RejectsOthersDeck(t *testing.T) {
	uid := "owner"
	deckId := "01HD7Y3K8D6FDHMHTZ2GT41TN2"
	code := "5dbFbk-uBwjqP-VVk5Vv"

	newUsecase := func(t *testing.T, deck *entity.Deck, deckErr error) DeckCodeInterface {
		mockCtrl := gomock.NewController(t)
		mockRepository := mock_repository.NewMockDeckCodeInterface(mockCtrl)
		mockDeckRepository := mock_repository.NewMockDeckInterface(mockCtrl)
		mockDeckAsset := mock_repository.NewMockDeckAssetInterface(mockCtrl)
		mockTagRepository := mock_repository.NewMockTagInterface(mockCtrl)

		mockDeckRepository.EXPECT().FindById(context.Background(), deckId).Return(deck, deckErr)
		// 所有者検証で落ちるため、アップロード(deckAsset)・保存(repository)・タグ(tag)は呼ばれない

		return NewDeckCode(mockRepository, mockDeckRepository, mockDeckAsset, mockTagRepository, spyDeckCodeBadgeEvaluation{called: new(bool)}, stubTransactionManager{}, nil)
	}

	t.Run("異常系_他人のデッキへの作成はErrRecordNotFoundでアップロードも保存もしない", func(t *testing.T) {
		usecase := newUsecase(t, &entity.Deck{ID: deckId, UserId: "someone-else"}, nil)

		ret, err := usecase.Create(context.Background(), NewDeckCodeCreateParam(uid, deckId, code, false, "", nil, nil))

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})

	t.Run("異常系_存在しないデッキへの作成はErrRecordNotFound", func(t *testing.T) {
		usecase := newUsecase(t, nil, apperror.ErrRecordNotFound)

		ret, err := usecase.Create(context.Background(), NewDeckCodeCreateParam(uid, deckId, code, false, "", nil, nil))

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})
}

// 記録の deck_id / deck_code_id に他人のものを指定できると、相手が「記録に使われている」
// としてデッキを削除できなくなる。作成・更新のどちらでも保存前に弾くこと。
func TestRecordUsecase_RejectsOthersDeckReferences(t *testing.T) {
	uid := "owner"
	other := "someone-else"
	deckId := "01HD7Y3K8D6FDHMHTZ2GT41TN2"
	deckCodeId := "01HD7Y3K8D6FDHMHTZ2GT41TC2"

	newUsecase := func(mockRepository *mock_repository.MockRecordInterface, deckOwner string, deckCodeOwner string) RecordInterface {
		return NewRecord(
			testLogger(),
			mockRepository,
			stubDeckRepository{owner: deckOwner},
			stubDeckCodeRepository{owner: deckCodeOwner},
			stubOwnedUnofficialEventRepository{},
			stubTagRepository{},
			stubBadgeEvaluation{},
			stubDesignationEvaluation{},
			&stubTonamelEventFetcher{},
			&stubTonamelEventStore{},
			stubTransactionManager{},
			nil,
			nil,
			nil,
			nil,
		)
	}

	t.Run("異常系_他人のデッキを参照する記録の作成はErrRecordNotFoundで保存しない", func(t *testing.T) {
		mockRepository := mock_repository.NewMockRecordInterface(gomock.NewController(t))
		usecase := newUsecase(mockRepository, other, uid)

		param := NewRecordParam(1, "", "", "", uid, deckId, "", testRecordEventDate, false, false, entity.RegulationIdStandard, "", "")

		ret, err := usecase.Create(context.Background(), param)

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})

	t.Run("異常系_他人のデッキコードを参照する記録の作成はErrRecordNotFoundで保存しない", func(t *testing.T) {
		mockRepository := mock_repository.NewMockRecordInterface(gomock.NewController(t))
		usecase := newUsecase(mockRepository, uid, other)

		param := NewRecordParam(1, "", "", "", uid, deckId, deckCodeId, testRecordEventDate, false, false, entity.RegulationIdStandard, "", "")

		ret, err := usecase.Create(context.Background(), param)

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})

	t.Run("異常系_更新で他人のデッキへ付け替えるとErrRecordNotFoundで保存しない", func(t *testing.T) {
		mockRepository := mock_repository.NewMockRecordInterface(gomock.NewController(t))
		usecase := newUsecase(mockRepository, other, uid)

		id, _ := generateId()
		existing := entity.NewRecord(id, time.Now().Local(), 1, "", "", "", uid, "", "", testRecordEventDate, false, false, entity.RegulationIdStandard, "", "")
		mockRepository.EXPECT().FindById(context.Background(), id).Return(existing, nil)
		// Save は EXPECT しない(所有者検証で弾かれ、呼ばれない)

		param := NewRecordParam(1, "", "", "", uid, deckId, "", testRecordEventDate, false, false, entity.RegulationIdStandard, "", "")

		ret, err := usecase.Update(context.Background(), id, param)

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})

	t.Run("異常系_更新で他人のバージョンへ付け替えるとErrRecordNotFoundで保存しない", func(t *testing.T) {
		mockRepository := mock_repository.NewMockRecordInterface(gomock.NewController(t))
		usecase := newUsecase(mockRepository, uid, other)

		id, _ := generateId()
		existing := entity.NewRecord(id, time.Now().Local(), 1, "", "", "", uid, deckId, "", testRecordEventDate, false, false, entity.RegulationIdStandard, "", "")
		mockRepository.EXPECT().FindById(context.Background(), id).Return(existing, nil)

		param := NewRecordParam(1, "", "", "", uid, deckId, deckCodeId, testRecordEventDate, false, false, entity.RegulationIdStandard, "", "")

		ret, err := usecase.Update(context.Background(), id, param)

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})

	t.Run("正常系_削除済みのデッキとバージョンを指したままの記録も更新できる", func(t *testing.T) {
		mockRepository := mock_repository.NewMockRecordInterface(gomock.NewController(t))
		usecase := NewRecord(
			testLogger(), mockRepository,
			stubDeckRepository{notFound: true}, stubDeckCodeRepository{notFound: true},
			stubOwnedUnofficialEventRepository{}, stubTagRepository{}, stubBadgeEvaluation{}, stubDesignationEvaluation{},
			&stubTonamelEventFetcher{}, &stubTonamelEventStore{}, stubTransactionManager{}, nil, nil, nil, nil,
		)

		id, _ := generateId()
		existing := entity.NewRecord(id, time.Now().Local(), 1, "", "", "", uid, deckId, deckCodeId, testRecordEventDate, false, false, entity.RegulationIdStandard, "", "")
		mockRepository.EXPECT().FindById(context.Background(), id).Return(existing, nil)
		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)

		param := NewRecordParam(1, "", "", "", uid, deckId, deckCodeId, testRecordEventDate, false, false, entity.RegulationIdStandard, "", "変えたメモ")

		ret, err := usecase.Update(context.Background(), id, param)

		require.NoError(t, err)
		require.Equal(t, deckCodeId, ret.DeckCodeId)
	})

	t.Run("正常系_本人のデッキとデッキコードの参照は保存される", func(t *testing.T) {
		mockRepository := mock_repository.NewMockRecordInterface(gomock.NewController(t))
		usecase := newUsecase(mockRepository, uid, uid)

		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)

		param := NewRecordParam(1, "", "", "", uid, deckId, deckCodeId, testRecordEventDate, false, false, entity.RegulationIdStandard, "", "")

		ret, err := usecase.Create(context.Background(), param)

		require.NoError(t, err)
		require.Equal(t, deckId, ret.DeckId)
		require.Equal(t, deckCodeId, ret.DeckCodeId)
	})
}

// 記録の unofficial_event_id に他人の自由形式イベントを指定できると、その記録を消すだけで
// 相手のイベントが消える(記録の削除は紐づく自由形式イベントも消すため)。
// 作成でも、更新での付け替えでも保存前に弾くこと。
func TestRecordUsecase_RejectsOthersUnofficialEventReferences(t *testing.T) {
	uid := "owner"
	other := "someone-else"
	eventId := "01HD7Y3K8D6FDHMHTZ2GT41TE2"
	anotherEventId := "01HD7Y3K8D6FDHMHTZ2GT41TE3"

	newUsecase := func(mockRepository *mock_repository.MockRecordInterface, events stubOwnedUnofficialEventRepository) RecordInterface {
		return NewRecord(
			testLogger(),
			mockRepository,
			stubDeckRepository{owner: uid},
			stubDeckCodeRepository{owner: uid},
			events,
			stubTagRepository{},
			stubBadgeEvaluation{},
			stubDesignationEvaluation{},
			&stubTonamelEventFetcher{},
			&stubTonamelEventStore{},
			stubTransactionManager{},
			nil,
			nil,
			nil,
			nil,
		)
	}

	// 自由形式イベントに紐づく記録のパラメータ(イベント種別は自由形式の1つだけ)
	unofficialParam := func(unofficialEventId string) *RecordParam {
		return NewRecordParam(0, "", "", unofficialEventId, uid, "", "", testRecordEventDate, false, false, entity.RegulationIdStandard, "", "")
	}

	existingRecord := func(id string, unofficialEventId string) *entity.Record {
		officialEventId := uint(0)
		if unofficialEventId == "" {
			officialEventId = 1
		}

		return entity.NewRecord(id, time.Now().Local(), officialEventId, "", "", unofficialEventId, uid, "", "", testRecordEventDate, false, false, entity.RegulationIdStandard, "", "")
	}

	t.Run("異常系_他人の自由形式イベントを参照する記録の作成はErrRecordNotFoundで保存しない", func(t *testing.T) {
		mockRepository := mock_repository.NewMockRecordInterface(gomock.NewController(t))
		usecase := newUsecase(mockRepository, stubOwnedUnofficialEventRepository{owner: other})
		// Save は EXPECT しない(所有者検証で弾かれ、呼ばれない)

		ret, err := usecase.Create(context.Background(), unofficialParam(eventId))

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})

	t.Run("異常系_存在しない自由形式イベントを参照する記録の作成はErrRecordNotFoundで保存しない", func(t *testing.T) {
		mockRepository := mock_repository.NewMockRecordInterface(gomock.NewController(t))
		usecase := newUsecase(mockRepository, stubOwnedUnofficialEventRepository{notFound: true})

		ret, err := usecase.Create(context.Background(), unofficialParam(eventId))

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})

	t.Run("正常系_本人の自由形式イベントを参照する記録は作成される", func(t *testing.T) {
		mockRepository := mock_repository.NewMockRecordInterface(gomock.NewController(t))
		usecase := newUsecase(mockRepository, stubOwnedUnofficialEventRepository{owner: uid})

		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)

		ret, err := usecase.Create(context.Background(), unofficialParam(eventId))

		require.NoError(t, err)
		require.Equal(t, eventId, ret.UnofficialEventId)
	})

	t.Run("異常系_更新で他人の自由形式イベントへ付け替えるとErrRecordNotFoundで保存しない", func(t *testing.T) {
		mockRepository := mock_repository.NewMockRecordInterface(gomock.NewController(t))
		usecase := newUsecase(mockRepository, stubOwnedUnofficialEventRepository{owner: other})

		id, _ := generateId()
		mockRepository.EXPECT().FindById(context.Background(), id).Return(existingRecord(id, eventId), nil)
		// Save は EXPECT しない

		ret, err := usecase.Update(context.Background(), id, unofficialParam(anotherEventId))

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})

	t.Run("異常系_公式イベントの記録を他人の自由形式イベントへ付け替えるとErrRecordNotFoundで保存しない", func(t *testing.T) {
		mockRepository := mock_repository.NewMockRecordInterface(gomock.NewController(t))
		usecase := newUsecase(mockRepository, stubOwnedUnofficialEventRepository{owner: other})

		id, _ := generateId()
		mockRepository.EXPECT().FindById(context.Background(), id).Return(existingRecord(id, ""), nil)

		ret, err := usecase.Update(context.Background(), id, unofficialParam(eventId))

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})

	t.Run("正常系_更新で本人の別の自由形式イベントへ付け替えられる", func(t *testing.T) {
		mockRepository := mock_repository.NewMockRecordInterface(gomock.NewController(t))
		calls := 0
		usecase := newUsecase(mockRepository, stubOwnedUnofficialEventRepository{owner: uid, calls: &calls})

		id, _ := generateId()
		mockRepository.EXPECT().FindById(context.Background(), id).Return(existingRecord(id, eventId), nil)
		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)

		ret, err := usecase.Update(context.Background(), id, unofficialParam(anotherEventId))

		require.NoError(t, err)
		require.Equal(t, anotherEventId, ret.UnofficialEventId)
		require.Equal(t, 1, calls)
	})

	// メモやデッキだけの更新でも、クライアントは今の unofficial_event_id をそのまま送ってくる。
	// 参照先のイベントが消えていても(イベントだけ先に消えた記録)、ほかの項目は更新できること。
	t.Run("正常系_自由形式イベントの参照が変わらない更新は所有者を確かめずに保存する", func(t *testing.T) {
		mockRepository := mock_repository.NewMockRecordInterface(gomock.NewController(t))
		calls := 0
		usecase := newUsecase(mockRepository, stubOwnedUnofficialEventRepository{notFound: true, calls: &calls})

		id, _ := generateId()
		mockRepository.EXPECT().FindById(context.Background(), id).Return(existingRecord(id, eventId), nil)
		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)

		ret, err := usecase.Update(context.Background(), id, unofficialParam(eventId))

		require.NoError(t, err)
		require.Equal(t, eventId, ret.UnofficialEventId)
		require.Equal(t, 0, calls)
	})

	t.Run("正常系_自由形式イベントから公式イベントへの付け替えは所有者を確かめない", func(t *testing.T) {
		mockRepository := mock_repository.NewMockRecordInterface(gomock.NewController(t))
		calls := 0
		usecase := newUsecase(mockRepository, stubOwnedUnofficialEventRepository{notFound: true, calls: &calls})

		id, _ := generateId()
		mockRepository.EXPECT().FindById(context.Background(), id).Return(existingRecord(id, eventId), nil)
		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)

		param := NewRecordParam(1, "", "", "", uid, "", "", testRecordEventDate, false, false, entity.RegulationIdStandard, "", "")

		ret, err := usecase.Update(context.Background(), id, param)

		require.NoError(t, err)
		require.Equal(t, "", ret.UnofficialEventId)
		require.Equal(t, 0, calls)
	})
}

// 対戦は、他人の記録に足せない・他人の記録へ付け替えられない。
// デッキとバージョンはクライアントの値を使わず、親の記録から取る(useRecordDeck)。
func TestMatchUsecase_RejectsOthersReferences(t *testing.T) {
	uid := "owner"
	other := "someone-else"
	recordId := "01JMPK4VF04QX714CG4PHYJ88K"
	recordDeckId := "01JMKRNBW5TVN902YAE8GYZ367"
	recordDeckCodeId := "01JMKRNBW5TVN902YAE8GYZ3C1"
	othersDeckId := "01JMKRNBW5TVN902YAE8GYZ999"
	othersDeckCodeId := "01JMKRNBW5TVN902YAE8GYZ9C9"

	newUsecase := func(t *testing.T) (*mock_repository.MockMatchInterface, *mock_repository.MockRecordInterface, MatchInterface) {
		mockCtrl := gomock.NewController(t)
		mockRepository := mock_repository.NewMockMatchInterface(mockCtrl)
		mockRecordRepository := mock_repository.NewMockRecordInterface(mockCtrl)

		usecase := NewMatch(
			mockRepository,
			mockRecordRepository,
			stubTagRepository{},
			stubBadgeEvaluation{},
			stubDesignationEvaluation{},
			stubEnvironmentBadgeEvaluation{},
			stubTransactionManager{},
		)

		return mockRepository, mockRecordRepository, usecase
	}

	ownRecord := func() *entity.Record {
		return &entity.Record{ID: recordId, UserId: uid, DeckId: recordDeckId, DeckCodeId: recordDeckCodeId}
	}

	// 検証を通す最小構成のパラメータ(既存の「正常系_BO1のマッチをゲーム込みで作成する」と同じ)
	newParam := func(deckId string, deckCodeId string) *MatchParam {
		return NewMatchParam(
			recordId, deckId, deckCodeId, uid, "",
			false, false, false, false, false, false, false, false, false,
			"", "", []*GameParam{NewGameParam(true, false, 0, 0, "")}, nil,
		)
	}

	t.Run("異常系_他人の記録への作成はErrRecordNotFoundで保存しない", func(t *testing.T) {
		_, mockRecordRepository, usecase := newUsecase(t)
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: other}, nil)
		// Create は EXPECT しない(所有者検証で弾かれ、呼ばれない)

		ret, err := usecase.Create(context.Background(), newParam("", ""))

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})

	t.Run("異常系_存在しない記録への作成はErrRecordNotFound", func(t *testing.T) {
		_, mockRecordRepository, usecase := newUsecase(t)
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(nil, apperror.ErrRecordNotFound)

		ret, err := usecase.Create(context.Background(), newParam("", ""))

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})

	t.Run("正常系_作成ではクライアントが送ったデッキとバージョンを使わず記録のものにする", func(t *testing.T) {
		mockRepository, mockRecordRepository, usecase := newUsecase(t)
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(ownRecord(), nil)
		mockRepository.EXPECT().LockAndCountByRecordId(context.Background(), recordId).Return(0, nil)
		var saved *entity.Match
		mockRepository.EXPECT().Create(context.Background(), gomock.Any()).DoAndReturn(func(_ context.Context, m *entity.Match) error {
			saved = m
			return nil
		})

		// 他人のデッキ・バージョンの ID を送っても、他人のものは付かない
		ret, err := usecase.Create(context.Background(), newParam(othersDeckId, othersDeckCodeId))

		require.NoError(t, err)
		require.Equal(t, recordDeckId, saved.DeckId)
		require.Equal(t, recordDeckCodeId, saved.DeckCodeId)
		require.Equal(t, recordDeckId, ret.DeckId)
	})

	t.Run("異常系_更新で他人の記録へ付け替えるとErrRecordNotFoundで保存しない", func(t *testing.T) {
		mockRepository, mockRecordRepository, usecase := newUsecase(t)

		matchId, _ := generateId()
		mockRepository.EXPECT().FindById(context.Background(), matchId).Return(&entity.Match{ID: matchId, UserId: uid, RecordId: "01JMPK4VF04QX714CG4PHYJ000"}, nil)
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(&entity.Record{ID: recordId, UserId: other}, nil)
		// Update は EXPECT しない(所有者検証で弾かれ、呼ばれない)

		ret, err := usecase.Update(context.Background(), matchId, newParam("", ""))

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Nil(t, ret)
	})

	// 2026-12-17 に本番で、削除済みのバージョンを指したままの対戦の保存が 404 になり続けていた
	// (画面は今の対戦の deck_id / deck_code_id を送り直す)。記録の値で保存し直す
	t.Run("正常系_削除済みのバージョンを指したままの対戦も更新でき記録のものにそろう", func(t *testing.T) {
		mockRepository, mockRecordRepository, usecase := newUsecase(t)

		staleDeckCodeId := "01JMKRNBW5TVN902YAE8GYZ3C0"
		matchId, _ := generateId()
		mockRepository.EXPECT().FindById(context.Background(), matchId).Return(&entity.Match{ID: matchId, UserId: uid, RecordId: recordId, DeckId: recordDeckId, DeckCodeId: staleDeckCodeId}, nil)
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(ownRecord(), nil)
		var saved *entity.Match
		mockRepository.EXPECT().Update(context.Background(), gomock.Any()).DoAndReturn(func(_ context.Context, m *entity.Match) error {
			saved = m
			return nil
		})

		ret, err := usecase.Update(context.Background(), matchId, newParam(recordDeckId, staleDeckCodeId))

		require.NoError(t, err)
		require.Equal(t, recordDeckCodeId, saved.DeckCodeId)
		require.Equal(t, recordDeckCodeId, ret.DeckCodeId)
	})

	t.Run("正常系_更新でもクライアントが送った他人のデッキとバージョンは付かない", func(t *testing.T) {
		mockRepository, mockRecordRepository, usecase := newUsecase(t)

		matchId, _ := generateId()
		mockRepository.EXPECT().FindById(context.Background(), matchId).Return(&entity.Match{ID: matchId, UserId: uid, RecordId: recordId}, nil)
		mockRecordRepository.EXPECT().FindById(context.Background(), recordId).Return(ownRecord(), nil)
		var saved *entity.Match
		mockRepository.EXPECT().Update(context.Background(), gomock.Any()).DoAndReturn(func(_ context.Context, m *entity.Match) error {
			saved = m
			return nil
		})

		_, err := usecase.Update(context.Background(), matchId, newParam(othersDeckId, othersDeckCodeId))

		require.NoError(t, err)
		require.Equal(t, recordDeckId, saved.DeckId)
		require.Equal(t, recordDeckCodeId, saved.DeckCodeId)
	})
}

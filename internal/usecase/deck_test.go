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

// errBadgeEvaluation はデッキ作成時のバッジ評価が失敗するケースを再現するスタブ。
// stubBadgeEvaluation(record_test.go)を埋め込み、EvaluateOnDeckCreatedだけを差し替える。
type errBadgeEvaluation struct {
	stubBadgeEvaluation
}

func (errBadgeEvaluation) EvaluateOnDeckCreated(
	ctx context.Context,
	userId string,
	deck *entity.Deck,
) ([]*entity.UserBadge, error) {
	return nil, errors.New("")
}

// stubTransactionManager はトランザクションを張らず、渡された関数をそのまま実行する。
// ここで確かめたいのは usecase がどのリポジトリをどう呼ぶかで、
// ロールバックの挙動は infrastructure 側のテストが受け持つ。
type stubTransactionManager struct{}

func (stubTransactionManager) Do(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

// stubTagRepository はタグ関連を素通りさせるスタブ。デッキのテストで確かめたいのは
// デッキ本体の振る舞いで、タグ付与の詳細は tag のテストが受け持つ。
// 付与タグは常に空(所有タグ無し)として扱う。
type stubTagRepository struct{}

func (stubTagRepository) FindByUserId(ctx context.Context, uid string) ([]*entity.Tag, error) {
	return nil, nil
}

func (stubTagRepository) FindPresets(ctx context.Context, category string) ([]*entity.Tag, error) {
	return nil, nil
}

func (stubTagRepository) FindAttachedToDecksByUserId(ctx context.Context, uid string) ([]*entity.Tag, error) {
	return nil, nil
}

func (stubTagRepository) FindById(ctx context.Context, id string) (*entity.Tag, error) {
	return nil, apperror.ErrRecordNotFound
}

func (stubTagRepository) FindAttachableByIds(ctx context.Context, ids []string, uid string) ([]*entity.Tag, error) {
	return nil, nil
}

func (stubTagRepository) FindByUserIdAndName(ctx context.Context, uid string, name string) (*entity.Tag, error) {
	return nil, apperror.ErrRecordNotFound
}

func (stubTagRepository) Save(ctx context.Context, tag *entity.Tag) error {
	return nil
}

func (stubTagRepository) Delete(ctx context.Context, id string) error {
	return nil
}

func (stubTagRepository) ReplaceDeckTags(ctx context.Context, deckId string, tagIds []string) error {
	return nil
}

func (stubTagRepository) ReplaceDeckCodeTags(ctx context.Context, deckCodeId string, tagIds []string) error {
	return nil
}

func (stubTagRepository) ReplaceMatchTags(ctx context.Context, matchId string, tagIds []string) error {
	return nil
}

func (stubTagRepository) ReplaceRecordTags(ctx context.Context, recordId string, tagIds []string) error {
	return nil
}

func (stubTagRepository) DeleteByUserId(ctx context.Context, uid string) error {
	return nil
}

func TestDeckUsecase(t *testing.T) {
	for scenario, fn := range map[string]func(
		t *testing.T,
		mockRepository *mock_repository.MockDeckInterface,
		mockDeckAsset *mock_repository.MockDeckAssetInterface,
		mockUserFavoriteDeck *mock_repository.MockUserFavoriteDeckInterface,
		mockDeckCodePost *mock_repository.MockDeckCodePostInterface,
		usecase DeckInterface,
	){
		"FindAll":                test_DeckUsecase_FindAll,
		"FindSelectableByUserId": test_DeckUsecase_FindSelectableByUserId,
		"FindById":               test_DeckUsecase_FindById,
		"FindByUserId":           test_DeckUsecase_FindByUserId,
		"FindByUserIdOnCursor":   test_DeckUsecase_FindByUserIdOnCursor,
		"Create":                 test_DeckUsecase_Create,
		"Update":                 test_DeckUsecase_Update,
		"Archive":                test_DeckUsecase_Archive,
		"Unarchive":              test_DeckUsecase_Unarchive,
		"Favorite":               test_DeckUsecase_Favorite,
		"Unfavorite":             test_DeckUsecase_Unfavorite,
		"Delete":                 test_DeckUsecase_Delete,
	} {
		t.Run(scenario, func(t *testing.T) {
			mockCtrl := gomock.NewController(t)
			mockRepository := mock_repository.NewMockDeckInterface(mockCtrl)
			mockDeckAsset := mock_repository.NewMockDeckAssetInterface(mockCtrl)
			mockUserFavoriteDeck := mock_repository.NewMockUserFavoriteDeckInterface(mockCtrl)
			// みんなの公開デッキの投稿。アーカイブ・削除の連動(取り下げ)を Archive / Delete のテストで検証する。
			mockDeckCodePost := mock_repository.NewMockDeckCodePostInterface(mockCtrl)
			usecase := NewDeck(
				mockRepository,
				mockDeckAsset,
				mockUserFavoriteDeck,
				stubTagRepository{},
				stubTransactionManager{},
				stubBadgeEvaluation{},
				mockDeckCodePost,
				mock_repository.NewMockDeckCodeInterface(mockCtrl),
			)

			fn(t, mockRepository, mockDeckAsset, mockUserFavoriteDeck, mockDeckCodePost, usecase)
		})
	}
}

func test_DeckUsecase_FindSelectableByUserId(
	t *testing.T,
	mockRepository *mock_repository.MockDeckInterface,
	mockDeckAsset *mock_repository.MockDeckAssetInterface,
	mockUserFavoriteDeck *mock_repository.MockUserFavoriteDeckInterface,
	mockDeckCodePost *mock_repository.MockDeckCodePostInterface,
	usecase DeckInterface,
) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	t.Run("正常系_リポジトリの結果をそのまま返す", func(t *testing.T) {
		decks := []*entity.SelectableDeck{{Id: "01KDECK0000000000000000001", Name: "ドラパルトex", Archived: true}}
		mockRepository.EXPECT().FindSelectableByUserId(context.Background(), uid).Return(decks, nil)

		ret, err := usecase.FindSelectableByUserId(context.Background(), uid)

		require.NoError(t, err)
		require.Equal(t, decks, ret)
	})

	t.Run("異常系_リポジトリのエラーを返す", func(t *testing.T) {
		mockRepository.EXPECT().FindSelectableByUserId(context.Background(), uid).Return(nil, errors.New(""))

		ret, err := usecase.FindSelectableByUserId(context.Background(), uid)

		require.Error(t, err)
		require.Nil(t, ret)
	})
}

func test_DeckUsecase_FindAll(
	t *testing.T,
	mockRepository *mock_repository.MockDeckInterface,
	mockDeckAsset *mock_repository.MockDeckAssetInterface,
	mockUserFavoriteDeck *mock_repository.MockUserFavoriteDeckInterface,
	mockDeckCodePost *mock_repository.MockDeckCodePostInterface,
	usecase DeckInterface,
) {
	t.Run("正常系_指定ユーザの全デッキを返す", func(t *testing.T) {
		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		id, err := generateId()
		require.NoError(t, err)

		decks := []*entity.Deck{
			{ID: id, UserId: uid},
		}

		mockRepository.EXPECT().FindAll(context.Background(), uid).Return(decks, nil)

		ret, err := usecase.FindAll(context.Background(), uid)

		require.NoError(t, err)
		require.Equal(t, id, ret[0].ID)
		require.Equal(t, uid, ret[0].UserId)
	})

	t.Run("正常系_該当なしの場合は空スライスを返す", func(t *testing.T) {
		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		decks := []*entity.Deck{}

		mockRepository.EXPECT().FindAll(context.Background(), uid).Return(decks, nil)

		ret, err := usecase.FindAll(context.Background(), uid)

		require.NoError(t, err)
		require.Equal(t, len(decks), len(ret))
	})

	t.Run("異常系_リポジトリのエラーをそのまま返す", func(t *testing.T) {
		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

		mockRepository.EXPECT().FindAll(context.Background(), uid).Return(nil, errors.New(""))

		ret, err := usecase.FindAll(context.Background(), uid)

		require.Error(t, err)
		require.Empty(t, ret)
	})
}

func test_DeckUsecase_FindById(
	t *testing.T,
	mockRepository *mock_repository.MockDeckInterface,
	mockDeckAsset *mock_repository.MockDeckAssetInterface,
	mockUserFavoriteDeck *mock_repository.MockUserFavoriteDeckInterface,
	mockDeckCodePost *mock_repository.MockDeckCodePostInterface,
	usecase DeckInterface,
) {
	t.Run("正常系_指定IDのデッキを返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		deck := &entity.Deck{ID: id}

		mockRepository.EXPECT().FindById(context.Background(), id).Return(deck, nil)

		ret, err := usecase.FindById(context.Background(), id)

		require.NoError(t, err)
		require.Equal(t, id, ret.ID)
	})

	t.Run("異常系_存在しないIDはErrRecordNotFoundを返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(nil, apperror.ErrRecordNotFound)

		ret, err := usecase.FindById(context.Background(), id)

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Empty(t, ret)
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

func test_DeckUsecase_FindByUserId(
	t *testing.T,
	mockRepository *mock_repository.MockDeckInterface,
	mockDeckAsset *mock_repository.MockDeckAssetInterface,
	mockUserFavoriteDeck *mock_repository.MockUserFavoriteDeckInterface,
	mockDeckCodePost *mock_repository.MockDeckCodePostInterface,
	usecase DeckInterface,
) {
	t.Run("正常系_未アーカイブのデッキ一覧を返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		archivedFlg := false
		limit := 10
		offset := 0

		decks := []*entity.Deck{
			{ID: id, ArchivedAt: time.Time{}, UserId: uid},
		}

		mockRepository.EXPECT().FindByUserIdWithFilter(context.Background(), uid, archivedFlg, (*entity.DeckListFilter)(nil), limit, offset, time.Time{}).Return(decks, nil)

		ret, err := usecase.FindByUserIdWithFilter(context.Background(), uid, archivedFlg, nil, limit, offset, time.Time{})

		require.NoError(t, err)
		require.Equal(t, id, ret[0].ID)
		require.Equal(t, uid, ret[0].UserId)
		require.Empty(t, ret[0].ArchivedAt)
	})

	t.Run("正常系_アーカイブ済み指定でアーカイブ日時付きのデッキを返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		archivedAt := time.Now().Local()
		archivedFlg := true
		limit := 10
		offset := 0

		decks := []*entity.Deck{
			{ID: id, ArchivedAt: archivedAt, UserId: uid},
		}

		mockRepository.EXPECT().FindByUserIdWithFilter(context.Background(), uid, archivedFlg, (*entity.DeckListFilter)(nil), limit, offset, time.Time{}).Return(decks, nil)

		ret, err := usecase.FindByUserIdWithFilter(context.Background(), uid, archivedFlg, nil, limit, offset, time.Time{})

		require.NoError(t, err)
		require.Equal(t, id, ret[0].ID)
		require.Equal(t, uid, ret[0].UserId)
		require.Equal(t, archivedAt, ret[0].ArchivedAt)
	})

	t.Run("正常系_該当なしの場合は空スライスを返す", func(t *testing.T) {
		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		archivedFlg := false
		limit := 10
		offset := 0

		decks := []*entity.Deck{}

		mockRepository.EXPECT().FindByUserIdWithFilter(context.Background(), uid, archivedFlg, (*entity.DeckListFilter)(nil), limit, offset, time.Time{}).Return(decks, nil)

		ret, err := usecase.FindByUserIdWithFilter(context.Background(), uid, archivedFlg, nil, limit, offset, time.Time{})

		require.NoError(t, err)
		require.Equal(t, len(decks), len(ret))
	})

	t.Run("異常系_リポジトリのエラーをそのまま返す", func(t *testing.T) {
		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		archivedFlg := false
		limit := 10
		offset := 0

		mockRepository.EXPECT().FindByUserIdWithFilter(context.Background(), uid, archivedFlg, (*entity.DeckListFilter)(nil), limit, offset, time.Time{}).Return(nil, errors.New(""))

		ret, err := usecase.FindByUserIdWithFilter(context.Background(), uid, archivedFlg, nil, limit, offset, time.Time{})

		require.Error(t, err)
		require.Empty(t, ret)
	})
}

func test_DeckUsecase_FindByUserIdOnCursor(
	t *testing.T,
	mockRepository *mock_repository.MockDeckInterface,
	mockDeckAsset *mock_repository.MockDeckAssetInterface,
	mockUserFavoriteDeck *mock_repository.MockUserFavoriteDeckInterface,
	mockDeckCodePost *mock_repository.MockDeckCodePostInterface,
	usecase DeckInterface,
) {
	t.Run("正常系_カーソル以降の未アーカイブデッキ一覧を返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		archivedFlg := false
		limit := 10
		cursor := time.Now().Local()

		decks := []*entity.Deck{
			{ID: id, ArchivedAt: time.Time{}, UserId: uid},
		}

		mockRepository.EXPECT().FindByUserIdWithFilter(context.Background(), uid, archivedFlg, (*entity.DeckListFilter)(nil), limit, 0, cursor).Return(decks, nil)

		ret, err := usecase.FindByUserIdWithFilter(context.Background(), uid, archivedFlg, nil, limit, 0, cursor)

		require.NoError(t, err)
		require.Equal(t, id, ret[0].ID)
		require.Equal(t, uid, ret[0].UserId)
		require.Empty(t, ret[0].ArchivedAt)
	})

	t.Run("正常系_アーカイブ済み指定でアーカイブ日時付きのデッキを返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		archivedAt := time.Now().Local()
		archivedFlg := true
		limit := 10
		cursor := time.Now().Local()

		decks := []*entity.Deck{
			{ID: id, ArchivedAt: archivedAt, UserId: uid},
		}

		mockRepository.EXPECT().FindByUserIdWithFilter(context.Background(), uid, archivedFlg, (*entity.DeckListFilter)(nil), limit, 0, cursor).Return(decks, nil)

		ret, err := usecase.FindByUserIdWithFilter(context.Background(), uid, archivedFlg, nil, limit, 0, cursor)

		require.NoError(t, err)
		require.Equal(t, id, ret[0].ID)
		require.Equal(t, uid, ret[0].UserId)
		require.Equal(t, archivedAt, ret[0].ArchivedAt)
	})

	t.Run("正常系_該当なしの場合は空スライスを返す", func(t *testing.T) {
		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		archivedFlg := false
		limit := 10
		cursor := time.Now().Local()

		decks := []*entity.Deck{}

		mockRepository.EXPECT().FindByUserIdWithFilter(context.Background(), uid, archivedFlg, (*entity.DeckListFilter)(nil), limit, 0, cursor).Return(decks, nil)

		ret, err := usecase.FindByUserIdWithFilter(context.Background(), uid, archivedFlg, nil, limit, 0, cursor)

		require.NoError(t, err)
		require.Equal(t, len(decks), len(ret))
	})

	t.Run("異常系_リポジトリのエラーをそのまま返す", func(t *testing.T) {
		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		archivedFlg := false
		limit := 10
		cursor := time.Now().Local()

		mockRepository.EXPECT().FindByUserIdWithFilter(context.Background(), uid, archivedFlg, (*entity.DeckListFilter)(nil), limit, 0, cursor).Return(nil, errors.New(""))

		ret, err := usecase.FindByUserIdWithFilter(context.Background(), uid, archivedFlg, nil, limit, 0, cursor)

		require.Error(t, err)
		require.Empty(t, ret)
	})
}

func test_DeckUsecase_Create(
	t *testing.T,
	mockRepository *mock_repository.MockDeckInterface,
	mockDeckAsset *mock_repository.MockDeckAssetInterface,
	mockUserFavoriteDeck *mock_repository.MockUserFavoriteDeckInterface,
	mockDeckCodePost *mock_repository.MockDeckCodePostInterface,
	usecase DeckInterface,
) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	deckCode := "5dbFbk-uBwjqP-VVk5Vv"

	// デッキコードを指定しない場合、外部リソース(HTML・画像)のアップロードは行われない
	t.Run("正常系_デッキコード未指定なら外部アップロードなしで保存される", func(t *testing.T) {
		param := NewDeckCreateParam(uid, "テストデッキ", false, "", false, nil, nil)

		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)

		ret, err := usecase.Create(context.Background(), param)

		require.NoError(t, err)
		require.NotEmpty(t, ret.ID)
		require.NotEmpty(t, ret.CreatedAt)
		require.Empty(t, ret.ArchivedAt)
		require.Equal(t, uid, ret.UserId)
		require.Equal(t, "テストデッキ", ret.Name)
		require.False(t, ret.PrivateFlg)
		require.Empty(t, ret.LatestDeckCode.Code)
		require.Empty(t, ret.PokemonSprites)
	})

	// デッキコードを指定した場合、HTML→画像の順にアップロードした上でデッキが保存される
	t.Run("正常系_デッキコード指定時はHTMLと画像をアップロードして保存される", func(t *testing.T) {
		param := NewDeckCreateParam(uid, "テストデッキ", true, deckCode, true, nil, nil)

		gomock.InOrder(
			mockDeckAsset.EXPECT().UploadDeckResultHTML(context.Background(), deckCode).Return(nil),
			mockDeckAsset.EXPECT().UploadDeckImage(context.Background(), deckCode).Return(nil),
			mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil),
		)

		ret, err := usecase.Create(context.Background(), param)

		require.NoError(t, err)
		require.True(t, ret.PrivateFlg)
		require.NotEmpty(t, ret.LatestDeckCode.ID)
		require.Equal(t, deckCode, ret.LatestDeckCode.Code)
		require.Equal(t, ret.ID, ret.LatestDeckCode.DeckId)
		require.Equal(t, uid, ret.LatestDeckCode.UserId)
		require.True(t, ret.LatestDeckCode.PrivateCodeFlg)
	})

	// 指定されたポケモンスプライトがエンティティへ引き継がれる
	t.Run("正常系_指定したポケモンスプライトがエンティティへ引き継がれる", func(t *testing.T) {
		pokemonSprites := []*PokemonSpriteParam{
			NewPokemonSpriteParam("pikachu"),
			NewPokemonSpriteParam("raichu"),
		}
		param := NewDeckCreateParam(uid, "テストデッキ", false, "", false, pokemonSprites, nil)

		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)

		ret, err := usecase.Create(context.Background(), param)

		require.NoError(t, err)
		require.Len(t, ret.PokemonSprites, 2)
		require.Equal(t, "pikachu", ret.PokemonSprites[0].ID)
		require.Equal(t, "raichu", ret.PokemonSprites[1].ID)
	})

	// デッキコードのHTMLアップロードに失敗した場合(=不正なデッキコード)、
	// 画像アップロードもデッキ保存も行わずに中止する
	t.Run("異常系_HTMLアップロード失敗時は画像アップロードも保存も行わない", func(t *testing.T) {
		param := NewDeckCreateParam(uid, "テストデッキ", false, deckCode, false, nil, nil)

		mockDeckAsset.EXPECT().UploadDeckResultHTML(context.Background(), deckCode).Return(errors.New(""))

		ret, err := usecase.Create(context.Background(), param)

		require.Error(t, err)
		require.Empty(t, ret)
	})

	// デッキ画像のアップロードに失敗した場合もデッキ保存は行わずに中止する
	t.Run("異常系_画像アップロード失敗時は保存を行わない", func(t *testing.T) {
		param := NewDeckCreateParam(uid, "テストデッキ", false, deckCode, false, nil, nil)

		gomock.InOrder(
			mockDeckAsset.EXPECT().UploadDeckResultHTML(context.Background(), deckCode).Return(nil),
			mockDeckAsset.EXPECT().UploadDeckImage(context.Background(), deckCode).Return(errors.New("")),
		)

		ret, err := usecase.Create(context.Background(), param)

		require.Error(t, err)
		require.Empty(t, ret)
	})

	t.Run("異常系_保存失敗時はエラーを返す", func(t *testing.T) {
		param := NewDeckCreateParam(uid, "テストデッキ", false, "", false, nil, nil)

		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(errors.New(""))

		ret, err := usecase.Create(context.Background(), param)

		require.Error(t, err)
		require.Empty(t, ret)
	})

	// バッジ評価に失敗しても、デッキは既に保存されているので作成は成功させる。
	// エラーを返すと、保存できているのに「作成に失敗」と見えてユーザーが作り直し、
	// 同じデッキが二重に登録されてしまう(記録・対戦結果の作成と同じ方針)。
	t.Run("正常系_バッジ評価に失敗してもデッキ作成は成功する", func(t *testing.T) {
		usecase := NewDeck(
			mockRepository,
			mockDeckAsset,
			mockUserFavoriteDeck,
			stubTagRepository{},
			stubTransactionManager{},
			errBadgeEvaluation{},
			mockDeckCodePost,
			nil,
		)
		param := NewDeckCreateParam(uid, "テストデッキ", false, "", false, nil, nil)

		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)

		ret, err := usecase.Create(context.Background(), param)

		require.NoError(t, err)
		require.NotNil(t, ret)
	})
}

func test_DeckUsecase_Update(
	t *testing.T,
	mockRepository *mock_repository.MockDeckInterface,
	mockDeckAsset *mock_repository.MockDeckAssetInterface,
	mockUserFavoriteDeck *mock_repository.MockUserFavoriteDeckInterface,
	mockDeckCodePost *mock_repository.MockDeckCodePostInterface,
	usecase DeckInterface,
) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	// 名前・公開設定・ポケモンスプライトのみが更新され、
	// ID・作成日時・ユーザID・デッキコードは更新前の値が引き継がれる
	t.Run("正常系_名前と公開設定とスプライトのみ更新され他は維持される", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		createdAt := time.Now().Local()
		latestDeckCode := entity.NewDeckCode("01HD7Y3K8D6FDHMHTZ2GT41TN2", createdAt, uid, id, "5dbFbk-uBwjqP-VVk5Vv", false, "")

		deck := entity.NewDeck(
			id,
			createdAt,
			time.Time{},
			time.Time{},
			uid,
			"更新前のデッキ",
			false,
			latestDeckCode,
			[]*entity.PokemonSprite{entity.NewPokemonSprite("pikachu")},
		)

		param := NewDeckUpdateParam("更新後のデッキ", true, []*PokemonSpriteParam{NewPokemonSpriteParam("raichu")}, nil)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(deck, nil)
		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)

		ret, err := usecase.Update(context.Background(), id, param)

		require.NoError(t, err)
		require.Equal(t, id, ret.ID)
		require.Equal(t, createdAt, ret.CreatedAt)
		require.Equal(t, uid, ret.UserId)
		require.Equal(t, "更新後のデッキ", ret.Name)
		require.True(t, ret.PrivateFlg)
		require.Equal(t, latestDeckCode, ret.LatestDeckCode)
		require.Len(t, ret.PokemonSprites, 1)
		require.Equal(t, "raichu", ret.PokemonSprites[0].ID)
		require.Empty(t, ret.ArchivedAt)
	})

	// アーカイブ済みのデッキを更新してもアーカイブ日時は維持される
	t.Run("正常系_アーカイブ済みデッキを更新してもアーカイブ日時は維持される", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		createdAt := time.Now().Local()
		archivedAt := time.Now().Local()

		deck := entity.NewDeck(id, createdAt, archivedAt, time.Time{}, uid, "更新前のデッキ", false, nil, nil)
		param := NewDeckUpdateParam("更新後のデッキ", false, nil, nil)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(deck, nil)
		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)

		ret, err := usecase.Update(context.Background(), id, param)

		require.NoError(t, err)
		require.Equal(t, archivedAt, ret.ArchivedAt)
	})

	t.Run("異常系_存在しないIDはErrRecordNotFoundを返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		param := NewDeckUpdateParam("更新後のデッキ", false, nil, nil)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(nil, apperror.ErrRecordNotFound)

		ret, err := usecase.Update(context.Background(), id, param)

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Empty(t, ret)
	})

	t.Run("異常系_保存失敗時はエラーを返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		deck := entity.NewDeck(id, time.Now().Local(), time.Time{}, time.Time{}, uid, "更新前のデッキ", false, nil, nil)
		param := NewDeckUpdateParam("更新後のデッキ", false, nil, nil)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(deck, nil)
		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(errors.New(""))

		ret, err := usecase.Update(context.Background(), id, param)

		require.Error(t, err)
		require.Empty(t, ret)
	})
}

func test_DeckUsecase_Archive(
	t *testing.T,
	mockRepository *mock_repository.MockDeckInterface,
	mockDeckAsset *mock_repository.MockDeckAssetInterface,
	mockUserFavoriteDeck *mock_repository.MockUserFavoriteDeckInterface,
	mockDeckCodePost *mock_repository.MockDeckCodePostInterface,
	usecase DeckInterface,
) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	// アーカイブ日時が設定され、その他の値は維持される
	t.Run("正常系_アーカイブ日時が設定され他の値は維持される", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		createdAt := time.Now().Local()
		deck := entity.NewDeck(id, createdAt, time.Time{}, time.Time{}, uid, "テストデッキ", false, nil, nil)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(deck, nil)
		gomock.InOrder(
			mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil),
			// アーカイブすると、みんなの公開デッキの投稿は取り下がり、お気に入りも解除される
			mockDeckCodePost.EXPECT().UnpublishByDeckId(context.Background(), id, gomock.Any()).Return(nil),
			mockUserFavoriteDeck.EXPECT().Delete(context.Background(), uid, id).Return(nil),
		)

		ret, err := usecase.Archive(context.Background(), id)

		require.NoError(t, err)
		require.NotEmpty(t, ret.ArchivedAt)
		require.Empty(t, ret.FavoritedAt)
		require.Equal(t, id, ret.ID)
		require.Equal(t, createdAt, ret.CreatedAt)
		require.Equal(t, "テストデッキ", ret.Name)
	})

	t.Run("異常系_存在しないIDはErrRecordNotFoundを返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(nil, apperror.ErrRecordNotFound)

		ret, err := usecase.Archive(context.Background(), id)

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Empty(t, ret)
	})

	t.Run("異常系_保存失敗時はエラーを返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		deck := entity.NewDeck(id, time.Now().Local(), time.Time{}, time.Time{}, uid, "テストデッキ", false, nil, nil)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(deck, nil)
		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(errors.New(""))

		ret, err := usecase.Archive(context.Background(), id)

		require.Error(t, err)
		require.Empty(t, ret)
	})

	t.Run("異常系_投稿の取り下げに失敗したらエラーを返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		deck := entity.NewDeck(id, time.Now().Local(), time.Time{}, time.Time{}, uid, "テストデッキ", false, nil, nil)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(deck, nil)
		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)
		mockDeckCodePost.EXPECT().UnpublishByDeckId(context.Background(), id, gomock.Any()).Return(errors.New(""))

		ret, err := usecase.Archive(context.Background(), id)

		require.Error(t, err)
		require.Empty(t, ret)
	})

	// DB接続エラーなど ErrRecordNotFound 以外のエラーもそのまま返す
	// (取得できていないDeckを参照してnilパニックを起こさないこと)
	t.Run("異常系_NotFound以外の取得エラーもそのまま返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(nil, errors.New(""))

		ret, err := usecase.Archive(context.Background(), id)

		require.Error(t, err)
		require.Empty(t, ret)
	})
}

func test_DeckUsecase_Unarchive(
	t *testing.T,
	mockRepository *mock_repository.MockDeckInterface,
	mockDeckAsset *mock_repository.MockDeckAssetInterface,
	mockUserFavoriteDeck *mock_repository.MockUserFavoriteDeckInterface,
	mockDeckCodePost *mock_repository.MockDeckCodePostInterface,
	usecase DeckInterface,
) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	// アーカイブ日時がクリアされ、その他の値は維持される
	t.Run("正常系_アーカイブ日時がクリアされ他の値は維持される", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		createdAt := time.Now().Local()
		archivedDeck := entity.NewDeck(id, createdAt, time.Now().Local(), time.Time{}, uid, "テストデッキ", false, nil, nil)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(archivedDeck, nil)
		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)

		ret, err := usecase.Unarchive(context.Background(), id)

		require.NoError(t, err)
		require.Equal(t, time.Time{}, ret.ArchivedAt)
		require.Equal(t, id, ret.ID)
		require.Equal(t, createdAt, ret.CreatedAt)
		require.Equal(t, "テストデッキ", ret.Name)
	})

	t.Run("異常系_存在しないIDはErrRecordNotFoundを返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(nil, apperror.ErrRecordNotFound)

		ret, err := usecase.Unarchive(context.Background(), id)

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Empty(t, ret)
	})

	t.Run("異常系_保存失敗時はエラーを返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		deck := entity.NewDeck(id, time.Now().Local(), time.Now().Local(), time.Time{}, uid, "テストデッキ", false, nil, nil)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(deck, nil)
		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(errors.New(""))

		ret, err := usecase.Unarchive(context.Background(), id)

		require.Error(t, err)
		require.Empty(t, ret)
	})

	// DB接続エラーなど ErrRecordNotFound 以外のエラーもそのまま返す
	// (取得できていないDeckを参照してnilパニックを起こさないこと)
	t.Run("異常系_NotFound以外の取得エラーもそのまま返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(nil, errors.New(""))

		ret, err := usecase.Unarchive(context.Background(), id)

		require.Error(t, err)
		require.Empty(t, ret)
	})
}

func test_DeckUsecase_Favorite(
	t *testing.T,
	mockRepository *mock_repository.MockDeckInterface,
	mockDeckAsset *mock_repository.MockDeckAssetInterface,
	mockUserFavoriteDeck *mock_repository.MockUserFavoriteDeckInterface,
	mockDeckCodePost *mock_repository.MockDeckCodePostInterface,
	usecase DeckInterface,
) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	// お気に入りが1件も無いときは、解除は発生せず追加だけが行われる
	t.Run("正常系_お気に入りが無ければそのまま追加する", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		deck := entity.NewDeck(id, time.Now().Local(), time.Time{}, time.Time{}, uid, "テストデッキ", false, nil, nil)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(deck, nil)
		mockUserFavoriteDeck.EXPECT().FindByUserId(context.Background(), uid).Return(
			[]*entity.UserFavoriteDeck{}, nil,
		)
		mockUserFavoriteDeck.EXPECT().Create(context.Background(), gomock.Any()).Return(nil)

		ret, err := usecase.Favorite(context.Background(), id)

		require.NoError(t, err)
		require.NotEmpty(t, ret.FavoritedAt)
		require.Equal(t, id, ret.ID)
	})

	// 上限に達している場合、古いものを外してから追加する(上限1なら入れ替えになる)
	t.Run("正常系_上限に達していれば古いものを外してから追加する", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		oldestId, err := generateId()
		require.NoError(t, err)

		deck := entity.NewDeck(id, time.Now().Local(), time.Time{}, time.Time{}, uid, "テストデッキ", false, nil, nil)

		// MaxFavoriteDecksPerUser 件ちょうど登録されている状態を作る
		favorites := []*entity.UserFavoriteDeck{}
		for i := 0; i < MaxFavoriteDecksPerUser; i++ {
			favoriteDeckId := oldestId
			if i > 0 {
				favoriteDeckId, err = generateId()
				require.NoError(t, err)
			}
			favorites = append(favorites, entity.NewUserFavoriteDeck(
				uid,
				favoriteDeckId,
				time.Now().Local().Add(time.Duration(i)*time.Minute),
			))
		}

		mockRepository.EXPECT().FindById(context.Background(), id).Return(deck, nil)
		mockUserFavoriteDeck.EXPECT().FindByUserId(context.Background(), uid).Return(favorites, nil)
		// 最も古い1件だけが外れる
		mockUserFavoriteDeck.EXPECT().Delete(context.Background(), uid, oldestId).Return(nil)
		mockUserFavoriteDeck.EXPECT().Create(context.Background(), gomock.Any()).Return(nil)

		ret, err := usecase.Favorite(context.Background(), id)

		require.NoError(t, err)
		require.NotEmpty(t, ret.FavoritedAt)
	})

	// 既にお気に入りのデッキを再度指定しても、二重登録も日時の更新もしない
	t.Run("正常系_既にお気に入りなら何もしない", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		favoritedAt := time.Now().Local().Add(-time.Hour)
		deck := entity.NewDeck(id, time.Now().Local(), time.Time{}, time.Time{}, uid, "テストデッキ", false, nil, nil)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(deck, nil)
		mockUserFavoriteDeck.EXPECT().FindByUserId(context.Background(), uid).Return(
			[]*entity.UserFavoriteDeck{entity.NewUserFavoriteDeck(uid, id, favoritedAt)}, nil,
		)

		ret, err := usecase.Favorite(context.Background(), id)

		require.NoError(t, err)
		require.Equal(t, favoritedAt, ret.FavoritedAt)
	})

	t.Run("異常系_存在しないIDはErrRecordNotFoundを返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(nil, apperror.ErrRecordNotFound)

		ret, err := usecase.Favorite(context.Background(), id)

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Empty(t, ret)
	})
}

func test_DeckUsecase_Unfavorite(
	t *testing.T,
	mockRepository *mock_repository.MockDeckInterface,
	mockDeckAsset *mock_repository.MockDeckAssetInterface,
	mockUserFavoriteDeck *mock_repository.MockUserFavoriteDeckInterface,
	mockDeckCodePost *mock_repository.MockDeckCodePostInterface,
	usecase DeckInterface,
) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"

	t.Run("正常系_お気に入りを解除する", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		deck := entity.NewDeck(id, time.Now().Local(), time.Time{}, time.Now().Local(), uid, "テストデッキ", false, nil, nil)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(deck, nil)
		mockUserFavoriteDeck.EXPECT().Delete(context.Background(), uid, id).Return(nil)

		ret, err := usecase.Unfavorite(context.Background(), id)

		require.NoError(t, err)
		require.Empty(t, ret.FavoritedAt)
	})

	t.Run("異常系_存在しないIDはErrRecordNotFoundを返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		mockRepository.EXPECT().FindById(context.Background(), id).Return(nil, apperror.ErrRecordNotFound)

		ret, err := usecase.Unfavorite(context.Background(), id)

		require.ErrorIs(t, err, apperror.ErrRecordNotFound)
		require.Empty(t, ret)
	})
}

func test_DeckUsecase_Delete(
	t *testing.T,
	mockRepository *mock_repository.MockDeckInterface,
	mockDeckAsset *mock_repository.MockDeckAssetInterface,
	mockUserFavoriteDeck *mock_repository.MockUserFavoriteDeckInterface,
	mockDeckCodePost *mock_repository.MockDeckCodePostInterface,
	usecase DeckInterface,
) {
	t.Run("正常系_投稿を取り下げてからリポジトリのDeleteを呼び出す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		gomock.InOrder(
			// 削除したデッキがみんなの公開デッキに残らないよう、先に取り下げる
			mockDeckCodePost.EXPECT().UnpublishByDeckId(context.Background(), id, gomock.Any()).Return(nil),
			mockRepository.EXPECT().Delete(context.Background(), id).Return(nil),
		)

		require.NoError(t, usecase.Delete(context.Background(), id))
	})

	t.Run("異常系_取り下げに失敗したら削除しない", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		mockDeckCodePost.EXPECT().UnpublishByDeckId(context.Background(), id, gomock.Any()).Return(errors.New(""))

		require.Error(t, usecase.Delete(context.Background(), id))
	})

	t.Run("異常系_リポジトリのエラーをそのまま返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		mockDeckCodePost.EXPECT().UnpublishByDeckId(context.Background(), id, gomock.Any()).Return(nil)
		mockRepository.EXPECT().Delete(context.Background(), id).Return(errors.New(""))

		require.Equal(t, usecase.Delete(context.Background(), id), errors.New(""))
	})
}

// デッキ登録時にデッキコードとタグの両方が指定された場合、
// デッキ本体だけでなくそのデッキコード(バージョン)にも同じタグが付くことを確認する。
func TestDeckUsecaseCreateAppliesTagsToDeckCode(t *testing.T) {
	mockCtrl := gomock.NewController(t)
	mockRepository := mock_repository.NewMockDeckInterface(mockCtrl)
	mockDeckAsset := mock_repository.NewMockDeckAssetInterface(mockCtrl)
	mockUserFavoriteDeck := mock_repository.NewMockUserFavoriteDeckInterface(mockCtrl)
	mockTag := mock_repository.NewMockTagInterface(mockCtrl)

	usecase := NewDeck(
		mockRepository,
		mockDeckAsset,
		mockUserFavoriteDeck,
		mockTag,
		stubTransactionManager{},
		stubBadgeEvaluation{},
		mock_repository.NewMockDeckCodePostInterface(mockCtrl),
		mock_repository.NewMockDeckCodeInterface(mockCtrl),
	)

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	deckCode := "5dbFbk-uBwjqP-VVk5Vv"
	now := time.Now().Local()
	tag := entity.NewTag("tag-1", now, now, uid, "アグロ", "", false, "", "")

	// デッキコードのアップロードとデッキ本体の保存
	mockDeckAsset.EXPECT().UploadDeckResultHTML(context.Background(), deckCode).Return(nil)
	mockDeckAsset.EXPECT().UploadDeckImage(context.Background(), deckCode).Return(nil)
	mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)

	// 所有権チェックで tag-1 が返り、デッキ本体・デッキコードの双方に同じタグIDが付与される
	mockTag.EXPECT().FindAttachableByIds(context.Background(), []string{"tag-1"}, uid).Return([]*entity.Tag{tag}, nil)
	mockTag.EXPECT().ReplaceDeckTags(context.Background(), gomock.Any(), []string{"tag-1"}).Return(nil)
	mockTag.EXPECT().ReplaceDeckCodeTags(context.Background(), gomock.Any(), []string{"tag-1"}).Return(nil)

	param := NewDeckCreateParam(uid, "テストデッキ", false, deckCode, false, nil, []string{"tag-1"})

	deck, err := usecase.Create(context.Background(), param)

	require.NoError(t, err)
	require.Len(t, deck.Tags, 1)
	require.Equal(t, "tag-1", deck.Tags[0].ID)
	// レスポンスのデッキコードにも同じタグが載る
	require.NotNil(t, deck.LatestDeckCode)
	require.Len(t, deck.LatestDeckCode.Tags, 1)
	require.Equal(t, "tag-1", deck.LatestDeckCode.Tags[0].ID)
}

// デッキコードはあるがタグが無い場合は、デッキコードへのタグ付与(ReplaceDeckCodeTags)を呼ばない。
func TestDeckUsecaseCreateDeckCodeWithoutTags(t *testing.T) {
	mockCtrl := gomock.NewController(t)
	mockRepository := mock_repository.NewMockDeckInterface(mockCtrl)
	mockDeckAsset := mock_repository.NewMockDeckAssetInterface(mockCtrl)
	mockUserFavoriteDeck := mock_repository.NewMockUserFavoriteDeckInterface(mockCtrl)
	mockTag := mock_repository.NewMockTagInterface(mockCtrl)

	usecase := NewDeck(
		mockRepository,
		mockDeckAsset,
		mockUserFavoriteDeck,
		mockTag,
		stubTransactionManager{},
		stubBadgeEvaluation{},
		mock_repository.NewMockDeckCodePostInterface(mockCtrl),
		mock_repository.NewMockDeckCodeInterface(mockCtrl),
	)

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	deckCode := "5dbFbk-uBwjqP-VVk5Vv"

	mockDeckAsset.EXPECT().UploadDeckResultHTML(context.Background(), deckCode).Return(nil)
	mockDeckAsset.EXPECT().UploadDeckImage(context.Background(), deckCode).Return(nil)
	mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)

	// タグ無し: 付与可能タグは空。ReplaceDeckTags は空で呼ばれるが ReplaceDeckCodeTags は呼ばれない。
	mockTag.EXPECT().FindAttachableByIds(context.Background(), gomock.Nil(), uid).Return([]*entity.Tag{}, nil)
	mockTag.EXPECT().ReplaceDeckTags(context.Background(), gomock.Any(), []string{}).Return(nil)

	param := NewDeckCreateParam(uid, "テストデッキ", false, deckCode, false, nil, nil)

	deck, err := usecase.Create(context.Background(), param)

	require.NoError(t, err)
	require.Empty(t, deck.Tags)
}

// デッキのタグを変えたら、最新バージョンのタグも同じにする(deck_tag_sync.go)。
func TestDeckUsecaseUpdateSyncsLatestVersionTags(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	deckId := "01HD7Y3K8D6FDHMHTZ2GT41TD1"
	now := time.Now().Local()
	tag := entity.NewTag("tag-1", now, now, uid, "アグロ", "", false, "", "")

	setup := func(t *testing.T, latest *entity.DeckCode) (*mock_repository.MockTagInterface, DeckInterface) {
		mockCtrl := gomock.NewController(t)
		mockRepository := mock_repository.NewMockDeckInterface(mockCtrl)
		mockTag := mock_repository.NewMockTagInterface(mockCtrl)

		mockRepository.EXPECT().FindById(context.Background(), deckId).
			Return(&entity.Deck{ID: deckId, UserId: uid, LatestDeckCode: latest}, nil)
		mockRepository.EXPECT().Save(context.Background(), gomock.Any()).Return(nil)
		mockTag.EXPECT().FindAttachableByIds(context.Background(), []string{"tag-1"}, uid).Return([]*entity.Tag{tag}, nil)
		mockTag.EXPECT().ReplaceDeckTags(context.Background(), deckId, []string{"tag-1"}).Return(nil)

		usecase := NewDeck(
			mockRepository,
			mock_repository.NewMockDeckAssetInterface(mockCtrl),
			mock_repository.NewMockUserFavoriteDeckInterface(mockCtrl),
			mockTag,
			stubTransactionManager{},
			stubBadgeEvaluation{},
			mock_repository.NewMockDeckCodePostInterface(mockCtrl),
			mock_repository.NewMockDeckCodeInterface(mockCtrl),
		)

		return mockTag, usecase
	}

	t.Run("正常系_最新バージョンのタグもデッキと同じにしてレスポンスにも載せる", func(t *testing.T) {
		latest := entity.NewDeckCode("v2", now, uid, deckId, "5dbFbk-uBwjqP-VVk5Vv", false, "")
		mockTag, usecase := setup(t, latest)

		mockTag.EXPECT().ReplaceDeckCodeTags(context.Background(), "v2", []string{"tag-1"}).Return(nil)

		deck, err := usecase.Update(context.Background(), deckId, NewDeckUpdateParam("テストデッキ", false, nil, []string{"tag-1"}))

		require.NoError(t, err)
		require.Len(t, deck.LatestDeckCode.Tags, 1)
		require.Equal(t, "tag-1", deck.LatestDeckCode.Tags[0].ID)
	})

	t.Run("正常系_バージョンが無ければデッキだけ変える", func(t *testing.T) {
		// バージョンの無いデッキは ID の空の LatestDeckCode を持つ
		mockTag, usecase := setup(t, entity.NewDeckCode("", time.Time{}, "", "", "", false, ""))

		mockTag.EXPECT().ReplaceDeckCodeTags(gomock.Any(), gomock.Any(), gomock.Any()).Times(0)

		deck, err := usecase.Update(context.Background(), deckId, NewDeckUpdateParam("テストデッキ", false, nil, []string{"tag-1"}))

		require.NoError(t, err)
		require.Len(t, deck.Tags, 1)
	})
}

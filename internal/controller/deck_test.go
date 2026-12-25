package controller

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_usecase"
	"github.com/vsrecorder/core-apiserver/internal/testutil"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

func setupMock4TestDeckController(t *testing.T) (
	*mock_repository.MockDeckInterface,
	*mock_repository.MockRecordInterface,
	*mock_usecase.MockDeckInterface,
) {
	mockCtrl := gomock.NewController(t)
	mockDeckRepository := mock_repository.NewMockDeckInterface(mockCtrl)
	mockRecordRepository := mock_repository.NewMockRecordInterface(mockCtrl)
	mockUsecase := mock_usecase.NewMockDeckInterface(mockCtrl)

	return mockDeckRepository, mockRecordRepository, mockUsecase
}

func setup4TestDeckController(t *testing.T, r *gin.Engine) (
	*Deck,
	*mock_repository.MockDeckInterface,
	*mock_repository.MockRecordInterface,
	*mock_usecase.MockDeckInterface,
) {
	mockDeckRepository, mockRecordRepository, mockUsecase := setupMock4TestDeckController(t)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	c := NewDeck(logger, r, mockDeckRepository, mockRecordRepository, mockUsecase)
	c.RegisterRoute("")

	return c, mockDeckRepository, mockRecordRepository, mockUsecase
}

func encodeTestDeckCursor(createdAt time.Time) string {
	return base64.StdEncoding.EncodeToString([]byte(createdAt.Format(time.RFC3339)))
}

// encodeTestDeckSortCursor は、並びを指定した一覧のカーソル(JSON の base64)を作る。
// 不正な値も作れるよう、値と登録日時は文字列のまま受ける。
func encodeTestDeckSortCursor(sort string, value string, createdAt string) string {
	b, _ := json.Marshal(map[string]string{"sort": sort, "value": value, "created_at": createdAt})
	return base64.StdEncoding.EncodeToString(b)
}

// cursorEq はカーソルの時刻を検証するgomockマッチャ。
// カーソルはRFC3339の文字列を経由して復元されるため、モノトニッククロックや
// Locationのポインタがリクエスト前の値と一致せず、gomock既定のDeepEqualでは
// 一致しない。時刻そのものが等しいかをtime.Equalで見る。
func cursorEq(expected time.Time) gomock.Matcher {
	return gomock.Cond(func(actual time.Time) bool {
		return actual.Equal(expected)
	})
}

// newTestDeck はレスポンス生成に必要な値(LatestDeckCodeは必須)を埋めたDeckを返す。
func newTestDeck(id string, uid string, deckCode string, privateCodeFlg bool) *entity.Deck {
	return &entity.Deck{
		ID:         id,
		CreatedAt:  time.Now().Local(),
		UserId:     uid,
		Name:       "テストデッキ",
		PrivateFlg: false,
		LatestDeckCode: &entity.DeckCode{
			ID:             "01HD7Y3K8D6FDHMHTZ2GT41TC1",
			UserId:         uid,
			DeckId:         id,
			Code:           deckCode,
			PrivateCodeFlg: privateCodeFlg,
		},
	}
}

func TestDeckController(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for scenario, fn := range map[string]func(t *testing.T){
		"Get":           test_DeckController_Get,
		"GetAll":        test_DeckController_GetAll,
		"GetSelectable": test_DeckController_GetSelectable,
		"GetFilterTags": test_DeckController_GetFilterTags,
		"GetById":       test_DeckController_GetById,
		"GetByUserId":   test_DeckController_GetByUserId,
		"Create":        test_DeckController_Create,
		"Update":        test_DeckController_Update,
		"Archive":       test_DeckController_Archive,
		"Unarchive":     test_DeckController_Unarchive,
		"Delete":        test_DeckController_Delete,
	} {
		t.Run(scenario, func(t *testing.T) {
			fn(t)
		})
	}
}

// test_DeckController_Get は、一覧(GET /decks)がログイン必須であることを確かめる。
// 以前は未ログインの要求に全ユーザーの公開デッキを、最新デッキコードのメモごと返していた
// (2026-10-31 の精査。記録の一覧(M-4)と同じ作り)。
// usecase のモックに期待を置いていないので、拒否する前に一覧を取りに行けばこのテストは落ちる。
func test_DeckController_Get(t *testing.T) {
	r := gin.Default()

	secretKey, err := testutil.GenerateJWTSecret()
	require.NoError(t, err)
	t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

	c, _, _, _ := setup4TestDeckController(t, r)

	for _, tt := range []struct {
		name  string
		path  string
		token string
	}{
		{name: "異常系_未ログインなら401を返し一覧を取りに行かない", path: DecksPath},
		{name: "異常系_ページ指定があっても未ログインなら401", path: DecksPath + "?limit=100&offset=0"},
		{name: "異常系_アーカイブ指定でも未ログインなら401", path: DecksPath + "?archived=true"},
		{name: "異常系_カーソル指定でも未ログインなら401", path: DecksPath + "?cursor=" + encodeTestDeckCursor(time.Now().Local().Truncate(time.Second))},
		{name: "異常系_検証できないトークンなら401", path: DecksPath, token: "invalid-token"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()

			req, err := http.NewRequest("GET", tt.path, nil)
			require.NoError(t, err)
			if tt.token != "" {
				req.Header.Set("Authorization", "Bearer "+tt.token)
			}

			c.router.ServeHTTP(w, req)

			require.Equal(t, http.StatusUnauthorized, w.Code)
			require.NotContains(t, w.Body.String(), `"decks"`)
		})
	}
}

func test_DeckController_GetAll(t *testing.T) {
	r := gin.Default()

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	secretKey, err := testutil.GenerateJWTSecret()
	require.NoError(t, err)
	t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

	c, _, _, mockUsecase := setup4TestDeckController(t, r)

	t.Run("正常系_自分の全デッキを返す", func(t *testing.T) {
		decks := []*entity.Deck{
			newTestDeck("01HD7Y3K8D6FDHMHTZ2GT41TN2", uid, "5dbFbk-uBwjqP-VVk5Vv", false),
		}

		mockUsecase.EXPECT().FindAll(gomock.Any(), uid, "").Return(decks, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", DecksPath+"/all", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.DeckGetAllResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, len(decks), len(res))
		require.Equal(t, "01HD7Y3K8D6FDHMHTZ2GT41TN2", res[0].ID)
		// 並びを指定しない呼び出しには「最後に使った日」を載せない(項目ごと省く)
		require.NotContains(t, w.Body.String(), "last_used_on")
	})

	// 並び(sort=activity = 最近使った順)はユースケースへそのまま渡す
	t.Run("正常系_並びを指定したらユースケースへ渡す", func(t *testing.T) {
		used := newTestDeck("01HD7Y3K8D6FDHMHTZ2GT41TN2", uid, "5dbFbk-uBwjqP-VVk5Vv", false)
		used.ListSortValue = "2026-12-20"
		unused := newTestDeck("01HD7Y3K8D6FDHMHTZ2GT41TN3", uid, "5dbFbk-uBwjqP-VVk5Vv", false)
		decks := []*entity.Deck{used, unused}

		mockUsecase.EXPECT().FindAll(gomock.Any(), uid, entity.DeckAllSortActivity).Return(decks, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", DecksPath+"/all?sort=activity", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)

		// 選択肢の行に並びの基準と同じ日を出せるよう、最後に使った日を付ける(使っていなければ空文字)
		var res dto.DeckGetAllResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		require.Len(t, res, 2)
		require.NotNil(t, res[0].LastUsedOn)
		require.Equal(t, "2026-12-20", *res[0].LastUsedOn)
		require.NotNil(t, res[1].LastUsedOn)
		require.Equal(t, "", *res[1].LastUsedOn)
		require.Contains(t, w.Body.String(), `"last_used_on":""`)
	})

	// 知らない並びを既定の並びに丸めない(一覧の並びの値 recent もここでは通さない)
	t.Run("異常系_知らない並びなら400を返す", func(t *testing.T) {
		for _, sort := range []string{"name", "recent", "matches"} {
			w := httptest.NewRecorder()

			req, err := http.NewRequest("GET", DecksPath+"/all?sort="+sort, nil)
			require.NoError(t, err)
			setJWTAuthHeader(t, req, uid, secretKey)

			c.router.ServeHTTP(w, req)

			require.Equal(t, http.StatusBadRequest, w.Code, sort)
		}
	})

	// 認証が必須のエンドポイント
	t.Run("異常系_未認証なら401を返す", func(t *testing.T) {
		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", DecksPath+"/all", nil)
		require.NoError(t, err)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindAll(gomock.Any(), uid, "").Return(nil, errors.New(""))

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", DecksPath+"/all", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

// test_DeckController_GetSelectable は、記録の一覧の絞り込みで選べるデッキ(GET /decks/selectable)を確かめる。
// /decks/:id より先に一致し(ID として扱わない)、ログイン必須であること。
func test_DeckController_GetSelectable(t *testing.T) {
	r := gin.Default()

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	secretKey, err := testutil.GenerateJWTSecret()
	require.NoError(t, err)
	t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

	c, _, _, mockUsecase := setup4TestDeckController(t, r)

	t.Run("正常系_デッキを利用中かどうかとスプライトつきで返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindSelectableByUserId(gomock.Any(), uid).Return([]*entity.SelectableDeck{
			{Id: "01KDECK0000000000000000002", Name: "サーナイトex", PokemonSprites: []*entity.PokemonSprite{
				entity.NewPokemonSpriteWithPosition("0282", 1),
			}},
			{Id: "01KDECK0000000000000000001", Name: "ドラパルトex", Archived: true},
		}, nil)

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath+"/selectable", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.JSONEq(t, `[
			{"id": "01KDECK0000000000000000002", "name": "サーナイトex", "archived": false, "pokemon_sprites": [{"id": "0282", "position": 1}]},
			{"id": "01KDECK0000000000000000001", "name": "ドラパルトex", "archived": true, "pokemon_sprites": []}
		]`, w.Body.String())
	})

	t.Run("正常系_選べるデッキが無ければ空の配列を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindSelectableByUserId(gomock.Any(), uid).Return([]*entity.SelectableDeck{}, nil)

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath+"/selectable", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.JSONEq(t, `[]`, w.Body.String())
	})

	t.Run("異常系_未認証なら401を返す", func(t *testing.T) {
		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath+"/selectable", nil)
		require.NoError(t, err)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindSelectableByUserId(gomock.Any(), uid).Return(nil, errors.New(""))

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath+"/selectable", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func test_DeckController_GetById(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	id := "01HD7Y3K8D6FDHMHTZ2GT41TN2"

	t.Run("正常系_指定IDのデッキを返す", func(t *testing.T) {
		r := gin.Default()
		c, mockRepository, _, mockUsecase := setup4TestDeckController(t, r)

		deck := newTestDeck(id, uid, "5dbFbk-uBwjqP-VVk5Vv", false)

		// DeckGetByIdAuthorizationMiddlewareが公開設定の確認のために参照する
		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(deck, nil)
		mockUsecase.EXPECT().FindById(gomock.Any(), id).Return(deck, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", DecksPath+"/"+id, nil)
		require.NoError(t, err)

		c.router.ServeHTTP(w, req)

		var res dto.DeckGetByIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, id, res.ID)
		require.Equal(t, "5dbFbk-uBwjqP-VVk5Vv", res.LatestDeckCode.Code)
	})

	// 非公開のデッキコードは、他人には伏せられる
	t.Run("正常系_非公開デッキコードは他人には伏せられる", func(t *testing.T) {
		r := gin.Default()
		c, mockRepository, _, mockUsecase := setup4TestDeckController(t, r)

		deck := newTestDeck(id, uid, "5dbFbk-uBwjqP-VVk5Vv", true)

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(deck, nil)
		mockUsecase.EXPECT().FindById(gomock.Any(), id).Return(deck, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", DecksPath+"/"+id, nil)
		require.NoError(t, err)

		c.router.ServeHTTP(w, req)

		var res dto.DeckGetByIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Empty(t, res.LatestDeckCode.Code)
	})

	// 非公開のデッキコードでも、本人であれば参照できる
	t.Run("正常系_非公開デッキコードでも本人には見える", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, _, mockUsecase := setup4TestDeckController(t, r)

		deck := newTestDeck(id, uid, "5dbFbk-uBwjqP-VVk5Vv", true)

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(deck, nil)
		mockUsecase.EXPECT().FindById(gomock.Any(), id).Return(deck, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", DecksPath+"/"+id, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.DeckGetByIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "5dbFbk-uBwjqP-VVk5Vv", res.LatestDeckCode.Code)
	})

	// 非公開のデッキは他人からは参照できない
	t.Run("異常系_非公開デッキは他人からは403", func(t *testing.T) {
		r := gin.Default()
		c, mockRepository, _, _ := setup4TestDeckController(t, r)

		deck := newTestDeck(id, uid, "", false)
		deck.PrivateFlg = true

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(deck, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", DecksPath+"/"+id, nil)
		require.NoError(t, err)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("異常系_存在しないデッキは404を返す", func(t *testing.T) {
		r := gin.Default()
		c, mockRepository, _, _ := setup4TestDeckController(t, r)

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(nil, apperror.ErrRecordNotFound)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", DecksPath+"/"+id, nil)
		require.NoError(t, err)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		r := gin.Default()
		c, mockRepository, _, mockUsecase := setup4TestDeckController(t, r)

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(newTestDeck(id, uid, "", false), nil)
		mockUsecase.EXPECT().FindById(gomock.Any(), id).Return(nil, errors.New(""))

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", DecksPath+"/"+id, nil)
		require.NoError(t, err)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func test_DeckController_GetByUserId(t *testing.T) {
	r := gin.Default()

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	secretKey, err := testutil.GenerateJWTSecret()
	require.NoError(t, err)
	t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

	c, _, _, mockUsecase := setup4TestDeckController(t, r)

	// 認証済みの場合、同じGETでも自分のデッキ一覧が返る
	t.Run("正常系_認証済みなら自分のデッキ一覧を返す", func(t *testing.T) {
		limit := 10
		offset := 0
		archived := false

		decks := []*entity.Deck{
			newTestDeck("01HD7Y3K8D6FDHMHTZ2GT41TN2", uid, "5dbFbk-uBwjqP-VVk5Vv", true),
		}

		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, archived, &entity.DeckListFilter{}, limit, offset, time.Time{}).Return(decks, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, archived, &entity.DeckListFilter{}).Return(1, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", fmt.Sprintf(DecksPath+"?limit=%d&offset=%d", limit, offset), nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.DeckGetByUserIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, limit, res.Limit)
		require.Equal(t, offset, res.Offset)
		require.False(t, res.Archived)
		require.Equal(t, len(decks), len(res.Decks))
		// 本人のデッキコードは非公開設定でも伏せられない
		require.Equal(t, "5dbFbk-uBwjqP-VVk5Vv", res.Decks[0].Data.LatestDeckCode.Code)
	})

	// archived=true の場合、アーカイブ済みのデッキ一覧が返る
	t.Run("正常系_archived指定でアーカイブ済み一覧を返す", func(t *testing.T) {
		limit := 10
		offset := 0
		archived := true

		decks := []*entity.Deck{
			newTestDeck("01HD7Y3K8D6FDHMHTZ2GT41TN2", uid, "", false),
		}
		decks[0].ArchivedAt = time.Now().Local()

		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, archived, &entity.DeckListFilter{}, limit, offset, time.Time{}).Return(decks, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, archived, &entity.DeckListFilter{}).Return(1, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", fmt.Sprintf(DecksPath+"?limit=%d&offset=%d&archived=true", limit, offset), nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.DeckGetByUserIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.True(t, res.Archived)
		require.NotEmpty(t, res.Decks[0].Data.ArchivedAt)
	})

	// カーソルが指定された場合は、カーソルを渡して続きを取る
	t.Run("正常系_カーソル指定時はカーソルを渡して取得する", func(t *testing.T) {
		limit := 10
		archived := false
		cursor := time.Now().Local().Truncate(time.Second)

		decks := []*entity.Deck{
			newTestDeck("01HD7Y3K8D6FDHMHTZ2GT41TN2", uid, "", false),
		}

		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, archived, &entity.DeckListFilter{}, limit, 0, cursorEq(cursor)).Return(decks, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", fmt.Sprintf(DecksPath+"?limit=%d&cursor=%s", limit, encodeTestDeckCursor(cursor)), nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.DeckGetByUserIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, len(decks), len(res.Decks))
	})

	// 他人の非公開のデッキコードは伏せられる
	t.Run("正常系_他人の非公開デッキコードは伏せられる", func(t *testing.T) {
		limit := 10
		offset := 0
		archived := false

		decks := []*entity.Deck{
			newTestDeck("01HD7Y3K8D6FDHMHTZ2GT41TN2", "CeQ0Oa9g9uRThL11lj4l45VAg8p1", "5dbFbk-uBwjqP-VVk5Vv", true),
		}

		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, archived, &entity.DeckListFilter{}, limit, offset, time.Time{}).Return(decks, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, archived, &entity.DeckListFilter{}).Return(1, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", fmt.Sprintf(DecksPath+"?limit=%d&offset=%d", limit, offset), nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.DeckGetByUserIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Empty(t, res.Decks[0].Data.LatestDeckCode.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		limit := 10
		offset := 0
		archived := false

		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, archived, &entity.DeckListFilter{}, limit, offset, time.Time{}).Return(nil, errors.New(""))

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", fmt.Sprintf(DecksPath+"?limit=%d&offset=%d", limit, offset), nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})

	// 不正なarchivedはバリデーションで弾かれる
	t.Run("異常系_archivedが不正なら400を返す", func(t *testing.T) {
		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", DecksPath+"?archived=invalid", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	// 絞り込み(キーワード・タグ・記録で使ったかどうか・使った期間)は、読んだままユースケースへ渡す
	t.Run("正常系_絞り込みをユースケースへ渡す", func(t *testing.T) {
		query := url.Values{}
		query.Set("archived", "true")
		query.Set("keyword", "サーナイト　メモ サーナイト")
		query.Set("tag_id", "01KTAG00000000000000000001,,01KTAG00000000000000000002,01KTAG00000000000000000001")
		query.Set("usage_status", "unused")
		query.Set("from_date", "2026-11-01")
		query.Set("to_date", "2026-11-30")
		query.Set("environment_id", "m7")
		query.Set("season", "2027")
		query.Set("standard_regulation_id", "HIJ")

		want := &entity.DeckListFilter{
			// 全角の空白でも区切り、重複は除く
			Keywords:    []string{"サーナイト", "メモ"},
			TagIds:      []string{"01KTAG00000000000000000001", "01KTAG00000000000000000002"},
			UsageStatus: entity.DeckListUsageStatusUnused,
			UsedPeriod: &entity.RecordListFilter{
				From:                 "2026-11-01",
				To:                   "2026-11-30",
				EnvironmentId:        "m7",
				Season:               "2027",
				StandardRegulationId: "HIJ",
			},
		}
		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, true, want, helper.DefaultLimit, 0, time.Time{}).Return([]*entity.Deck{}, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, true, want).Return(1, nil)

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath+"?"+query.Encode(), nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
	})

	// 期間の指定が無ければ UsedPeriod は nil(期間では絞らない)
	t.Run("正常系_期間の指定が無ければ使った期間は渡さない", func(t *testing.T) {
		want := &entity.DeckListFilter{UsageStatus: entity.DeckListUsageStatusUsed}
		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, false, want, helper.DefaultLimit, 0, time.Time{}).Return([]*entity.Deck{}, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, false, want).Return(1, nil)

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath+"?usage_status=used", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
	})

	// 知らない値を「絞り込まない」に丸めない(絞り込んだつもりで全件を見せない)
	t.Run("異常系_絞り込みの値が不正なら400を返す", func(t *testing.T) {
		tooManyTags := make([]string, 0, entity.DeckListTagMaxCount+1)
		for i := 0; i <= entity.DeckListTagMaxCount; i++ {
			tooManyTags = append(tooManyTags, fmt.Sprintf("01KTAG000000000000000000%02d", i))
		}

		cases := map[string]url.Values{
			"usage_statusが知らない値":          {"usage_status": {"sometimes"}},
			"キーワードの語が多すぎる":                {"keyword": {"a b c d e f"}},
			"キーワードが長すぎる":                  {"keyword": {strings.Repeat("あ", entity.RecordListKeywordMaxLength+1)}},
			"キーワードにNULを含む":                {"keyword": {"a\x00b"}},
			"タグが多すぎる":                     {"tag_id": {strings.Join(tooManyTags, ",")}},
			"タグのIDが長すぎる":                  {"tag_id": {strings.Repeat("A", 27)}},
			"from_dateが日付でない":             {"from_date": {"2026-13-01"}},
			"from_dateが0年":                {"from_date": {"0000-01-01"}},
			"from_dateがto_dateより後":        {"from_date": {"2026-12-01"}, "to_date": {"2026-11-30"}},
			"seasonの形が違う":                 {"season": {"26"}},
			"environment_idが長すぎる":         {"environment_id": {"123456789"}},
			"standard_regulation_idが長すぎる": {"standard_regulation_id": {"ABCDEFGHIJ"}},
		}

		for name, query := range cases {
			t.Run(name, func(t *testing.T) {
				w := httptest.NewRecorder()
				req, err := http.NewRequest("GET", DecksPath+"?"+query.Encode(), nil)
				require.NoError(t, err)
				setJWTAuthHeader(t, req, uid, secretKey)

				c.router.ServeHTTP(w, req)

				require.Equal(t, http.StatusBadRequest, w.Code)
			})
		}
	})

	// 知らない対戦環境・シーズン・レギュレーションは入力の誤りなので 400
	t.Run("異常系_知らない期間は400を返す", func(t *testing.T) {
		for _, notFound := range []error{
			apperror.ErrEnvironmentNotFound,
			apperror.ErrSeasonNotFound,
			apperror.ErrStandardRegulationNotFound,
		} {
			mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, false, gomock.Any(), helper.DefaultLimit, 0, time.Time{}).Return(nil, notFound)

			w := httptest.NewRecorder()
			req, err := http.NewRequest("GET", DecksPath+"?environment_id=zz9", nil)
			require.NoError(t, err)
			setJWTAuthHeader(t, req, uid, secretKey)

			c.router.ServeHTTP(w, req)

			require.Equal(t, http.StatusBadRequest, w.Code)
		}
	})

	// 条件に当たるデッキの件数は、先頭のページでだけ数えて返す
	t.Run("正常系_先頭のページは条件に当たる件数を返す", func(t *testing.T) {
		want := &entity.DeckListFilter{UsageStatus: entity.DeckListUsageStatusUsed}
		decks := []*entity.Deck{newTestDeck("01HD7Y3K8D6FDHMHTZ2GT41TN2", uid, "", false)}
		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, false, want, helper.DefaultLimit, 0, time.Time{}).Return(decks, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, false, want).Return(42, nil)

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath+"?usage_status=used", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.DeckGetByUserIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.NotNil(t, res.TotalCount)
		require.Equal(t, 42, *res.TotalCount)
	})

	// 0 件も「数えた結果」として返す(項目を省くのは、数えていないときだけ)
	t.Run("正常系_件数が0でも項目を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, false, &entity.DeckListFilter{}, helper.DefaultLimit, 0, time.Time{}).Return([]*entity.Deck{}, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, false, &entity.DeckListFilter{}).Return(0, nil)

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Body.String(), `"total_count":0`)
	})

	// 件数は補助の表示なので、数えられなくても一覧は返す(項目ごと省く)
	t.Run("正常系_件数を数えられなくても一覧は返す", func(t *testing.T) {
		decks := []*entity.Deck{newTestDeck("01HD7Y3K8D6FDHMHTZ2GT41TN2", uid, "", false)}
		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, false, &entity.DeckListFilter{}, helper.DefaultLimit, 0, time.Time{}).Return(decks, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, false, &entity.DeckListFilter{}).Return(0, errors.New("db down"))

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.DeckGetByUserIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Len(t, res.Decks, 1)
		require.NotContains(t, w.Body.String(), "total_count")
	})

	// offset で途中から取るときは先頭のページではないので数えない(期待していない CountByUserIdWithFilter が呼ばれたら落ちる)
	t.Run("正常系_offsetで途中から取るときは件数を数えない", func(t *testing.T) {
		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, false, &entity.DeckListFilter{}, helper.DefaultLimit, 10, time.Time{}).Return([]*entity.Deck{}, nil)

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath+"?offset=10", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.NotContains(t, w.Body.String(), "total_count")
	})

	// 並び(sort)はユースケースへ渡し、返したデッキのカーソルを次の要求にそのまま付けると続きが取れる
	t.Run("正常系_並びを指定した一覧は並べ替えの値を持つカーソルで続きを取る", func(t *testing.T) {
		for sort, value := range map[string]string{
			entity.DeckListSortRecent:  "2026-12-20",
			entity.DeckListSortMatches: "12",
		} {
			t.Run(sort, func(t *testing.T) {
				deck := newTestDeck("01HD7Y3K8D6FDHMHTZ2GT41TN2", uid, "", false)
				// 登録日時は秒より細かい桁まで持つ(カーソルで切り捨てないこと)
				deck.CreatedAt = time.Date(2026, 10, 1, 10, 0, 0, 123456000, time.Local)
				deck.ListSortValue = value

				first := &entity.DeckListFilter{Sort: sort}
				mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, false, first, helper.DefaultLimit, 0, time.Time{}).Return([]*entity.Deck{deck}, nil)
				mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, false, first).Return(31, nil)

				w := httptest.NewRecorder()
				req, err := http.NewRequest("GET", DecksPath+"?sort="+sort, nil)
				require.NoError(t, err)
				setJWTAuthHeader(t, req, uid, secretKey)

				c.router.ServeHTTP(w, req)

				var res dto.DeckGetByUserIdResponse
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
				require.Equal(t, http.StatusOK, w.Code)
				require.Len(t, res.Decks, 1)

				// 最後に使った日は、最近使った順のときだけ返す(カードに並びの理由を出すため)
				if sort == entity.DeckListSortRecent {
					require.NotNil(t, res.Decks[0].Data.LastUsedOn)
					require.Equal(t, value, *res.Decks[0].Data.LastUsedOn)
				} else {
					require.Nil(t, res.Decks[0].Data.LastUsedOn)
					require.NotContains(t, w.Body.String(), "last_used_on")
				}

				// 続き。カーソルから並べ替えの値と登録日時が戻る。続きのページでは件数を数えない
				// (期待していない CountByUserIdWithFilter が呼ばれたら落ちる)
				mockUsecase.EXPECT().FindByUserIdWithFilter(
					gomock.Any(), uid, false,
					gomock.Cond(func(filter *entity.DeckListFilter) bool {
						return filter.Sort == sort && filter.SortCursor != nil &&
							filter.SortCursor.Value == value && filter.SortCursor.CreatedAt.Equal(deck.CreatedAt)
					}),
					helper.DefaultLimit, 0, time.Time{},
				).Return([]*entity.Deck{}, nil)

				w = httptest.NewRecorder()
				req, err = http.NewRequest("GET", DecksPath+"?sort="+sort+"&cursor="+url.QueryEscape(res.Decks[0].Cursor), nil)
				require.NoError(t, err)
				setJWTAuthHeader(t, req, uid, secretKey)

				c.router.ServeHTTP(w, req)

				require.Equal(t, http.StatusOK, w.Code)
				require.NotContains(t, w.Body.String(), "total_count")
			})
		}
	})

	// 使っていないデッキは、項目を省かずに空文字で返す(画面が「まだ使っていない」と出せるように)。
	// 並びを指定しない一覧には載せない
	t.Run("正常系_最後に使った日は使っていなければ空文字で_既定の並びでは省く", func(t *testing.T) {
		deck := newTestDeck("01HD7Y3K8D6FDHMHTZ2GT41TN2", uid, "", false)

		recent := &entity.DeckListFilter{Sort: entity.DeckListSortRecent}
		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, false, recent, helper.DefaultLimit, 0, time.Time{}).Return([]*entity.Deck{deck}, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, false, recent).Return(1, nil)

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath+"?sort=recent", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)
		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Body.String(), `"last_used_on":""`)

		none := &entity.DeckListFilter{}
		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, false, none, helper.DefaultLimit, 0, time.Time{}).Return([]*entity.Deck{deck}, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, false, none).Return(1, nil)

		w = httptest.NewRecorder()
		req, err = http.NewRequest("GET", DecksPath, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)
		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.NotContains(t, w.Body.String(), "last_used_on")
	})

	// 最近使った順で、使っていないデッキ(並べ替えの値が空)のカーソルも続きに使える
	t.Run("正常系_使っていないデッキのカーソルは空の値で渡る", func(t *testing.T) {
		createdAt := time.Date(2026, 10, 1, 10, 0, 0, 0, time.Local)
		cursor := encodeTestDeckSortCursor(entity.DeckListSortRecent, "", createdAt.Format(time.RFC3339Nano))

		mockUsecase.EXPECT().FindByUserIdWithFilter(
			gomock.Any(), uid, false,
			gomock.Cond(func(filter *entity.DeckListFilter) bool {
				return filter.SortCursor != nil && filter.SortCursor.Value == "" && filter.SortCursor.CreatedAt.Equal(createdAt)
			}),
			helper.DefaultLimit, 0, time.Time{},
		).Return([]*entity.Deck{}, nil)

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath+"?sort=recent&cursor="+url.QueryEscape(cursor), nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
	})

	// 知らない並び・並びに合わないカーソルを、既定の並びや先頭からに丸めない
	t.Run("異常系_並びやそのカーソルが不正なら400を返す", func(t *testing.T) {
		createdAt := time.Date(2026, 10, 1, 10, 0, 0, 0, time.Local)
		at := createdAt.Format(time.RFC3339Nano)

		cases := map[string]url.Values{
			"sortが知らない値":         {"sort": {"name"}},
			"別の並びで作ったカーソル":       {"sort": {"matches"}, "cursor": {encodeTestDeckSortCursor("recent", "2026-12-20", at)}},
			"登録の新しい順のカーソル":       {"sort": {"recent"}, "cursor": {encodeTestDeckCursor(createdAt)}},
			"並びのカーソルを登録の新しい順に渡す": {"cursor": {encodeTestDeckSortCursor("recent", "2026-12-20", at)}},
			"recentの値が日付でない":     {"sort": {"recent"}, "cursor": {encodeTestDeckSortCursor("recent", "12", at)}},
			"matchesの値が数でない":     {"sort": {"matches"}, "cursor": {encodeTestDeckSortCursor("matches", "", at)}},
			"matchesの値が負":        {"sort": {"matches"}, "cursor": {encodeTestDeckSortCursor("matches", "-1", at)}},
			"登録日時が時刻でない":         {"sort": {"matches"}, "cursor": {encodeTestDeckSortCursor("matches", "3", "yesterday")}},
			"カーソルがbase64でない":     {"sort": {"recent"}, "cursor": {"!!!"}},
		}

		for name, query := range cases {
			t.Run(name, func(t *testing.T) {
				w := httptest.NewRecorder()
				req, err := http.NewRequest("GET", DecksPath+"?"+query.Encode(), nil)
				require.NoError(t, err)
				setJWTAuthHeader(t, req, uid, secretKey)

				c.router.ServeHTTP(w, req)

				require.Equal(t, http.StatusBadRequest, w.Code)
			})
		}
	})
}

// test_DeckController_GetFilterTags は、一覧の絞り込みで選べるタグ(GET /decks/tags)を確かめる。
// /decks/:id より先に一致し(ID として扱わない)、ログイン必須であること。
func test_DeckController_GetFilterTags(t *testing.T) {
	r := gin.Default()

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	secretKey, err := testutil.GenerateJWTSecret()
	require.NoError(t, err)
	t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

	c, _, _, mockUsecase := setup4TestDeckController(t, r)

	t.Run("正常系_デッキに付いているタグを返す", func(t *testing.T) {
		createdAt := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
		mockUsecase.EXPECT().FindFilterTagsByUserId(gomock.Any(), uid).Return([]*entity.Tag{
			entity.NewTag("01KTAG00000000000000000001", createdAt, createdAt, "", "プライムキャッチャー", "#C0C0C0", true, entity.TagPresetCategoryAceSpec, ""),
			entity.NewTag("01KTAG00000000000000000002", createdAt, createdAt, uid, "大会用", "#FF0000", false, "", ""),
		}, nil)

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath+"/tags", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)

		var res dto.TagGetResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		require.Len(t, res, 2)
		require.Equal(t, "プライムキャッチャー", res[0].Name)
		require.True(t, res[0].PresetFlg)
		require.Equal(t, "大会用", res[1].Name)
		require.False(t, res[1].PresetFlg)
	})

	t.Run("正常系_タグの付いたデッキが無ければ空の配列を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindFilterTagsByUserId(gomock.Any(), uid).Return([]*entity.Tag{}, nil)

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath+"/tags", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.JSONEq(t, `[]`, w.Body.String())
	})

	t.Run("異常系_未認証なら401を返す", func(t *testing.T) {
		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath+"/tags", nil)
		require.NoError(t, err)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindFilterTagsByUserId(gomock.Any(), uid).Return(nil, errors.New(""))

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", DecksPath+"/tags", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func test_DeckController_Create(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	id := "01HD7Y3K8D6FDHMHTZ2GT41TN2"

	// デッキコードを指定する場合、バリデーションが公式サイトへ問い合わせるため、
	// ここではデッキコードなしのリクエストのみを扱う
	t.Run("正常系_デッキコードなしのデッキを作成する", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, _, _, mockUsecase := setup4TestDeckController(t, r)

		deck := newTestDeck(id, uid, "", false)

		param := usecase.NewDeckCreateParam(
			uid,
			"テストデッキ",
			false,
			"",
			false,
			nil,
			nil,
		)

		mockUsecase.EXPECT().Create(gomock.Any(), param).Return(deck, nil)

		data := dto.DeckCreateRequest{
			Name:       "テストデッキ",
			PrivateFlg: false,
		}

		dataBytes, err := json.Marshal(data)
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("POST", DecksPath, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.DeckCreateResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusCreated, w.Code)
		require.Equal(t, id, res.ID)
		require.Equal(t, uid, res.UserId)
	})

	// private_flg を省いた要求は非公開として作る。bool の既定値(false)のままだと公開になり、
	// 他人から GET /decks/:id とデッキコードを読まれる
	t.Run("正常系_private_flgを省くと非公開で作成する", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, _, _, mockUsecase := setup4TestDeckController(t, r)

		deck := newTestDeck(id, uid, "", false)
		deck.PrivateFlg = true

		param := usecase.NewDeckCreateParam(
			uid,
			"テストデッキ",
			true,
			"",
			false,
			nil,
			nil,
		)

		mockUsecase.EXPECT().Create(gomock.Any(), param).Return(deck, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("POST", DecksPath, strings.NewReader(`{"name":"テストデッキ"}`))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusCreated, w.Code)
	})

	// ポケモンスプライトはリクエストからパラメータへ引き継がれる
	t.Run("正常系_ポケモンスプライトがパラメータへ引き継がれる", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, _, _, mockUsecase := setup4TestDeckController(t, r)

		deck := newTestDeck(id, uid, "", false)
		deck.PokemonSprites = []*entity.PokemonSprite{entity.NewPokemonSprite("pikachu")}

		param := usecase.NewDeckCreateParam(
			uid,
			"テストデッキ",
			true,
			"",
			false,
			[]*usecase.PokemonSpriteParam{usecase.NewPokemonSpriteParam("pikachu")},
			nil,
		)

		mockUsecase.EXPECT().Create(gomock.Any(), param).Return(deck, nil)

		data := dto.DeckCreateRequest{
			Name:           "テストデッキ",
			PrivateFlg:     true,
			PokemonSprites: []*dto.PokemonSpriteRequest{{ID: "pikachu"}},
		}

		dataBytes, err := json.Marshal(data)
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("POST", DecksPath, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.DeckCreateResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusCreated, w.Code)
		require.Len(t, res.PokemonSprites, 1)
		require.Equal(t, "pikachu", res.PokemonSprites[0].ID)
	})

	// デッキ名は必須
	t.Run("異常系_デッキ名が空なら400を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, _, _, _ := setup4TestDeckController(t, r)

		dataBytes, err := json.Marshal(dto.DeckCreateRequest{Name: ""})
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("POST", DecksPath, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	// 認証が必須のエンドポイント
	t.Run("異常系_未認証なら401を返す", func(t *testing.T) {
		r := gin.Default()
		c, _, _, _ := setup4TestDeckController(t, r)

		dataBytes, err := json.Marshal(dto.DeckCreateRequest{Name: "テストデッキ"})
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("POST", DecksPath, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, _, _, mockUsecase := setup4TestDeckController(t, r)

		mockUsecase.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil, errors.New(""))

		dataBytes, err := json.Marshal(dto.DeckCreateRequest{Name: "テストデッキ"})
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("POST", DecksPath, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})

	// デッキコードの取得元がメンテナンス中の場合は503を返す
	t.Run("異常系_公式サイトメンテナンス中は503を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, _, _, mockUsecase := setup4TestDeckController(t, r)

		mockUsecase.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil, apperror.ErrUnderMaintenance)

		dataBytes, err := json.Marshal(dto.DeckCreateRequest{Name: "テストデッキ"})
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("POST", DecksPath, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusServiceUnavailable, w.Code)
	})
}

func test_DeckController_Update(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	id := "01HD7Y3K8D6FDHMHTZ2GT41TN2"

	t.Run("正常系_本人のデッキを更新する", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, _, mockUsecase := setup4TestDeckController(t, r)

		deck := newTestDeck(id, uid, "", false)

		// DeckUpdateAuthorizationMiddlewareが本人確認のために参照する
		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(deck, nil)

		param := usecase.NewDeckUpdateParam(
			"更新後のデッキ",
			true,
			[]*usecase.PokemonSpriteParam{usecase.NewPokemonSpriteParam("pikachu")},
			nil,
		)

		mockUsecase.EXPECT().Update(gomock.Any(), id, param).Return(deck, nil)

		data := dto.DeckUpdateRequest{
			Name:           "更新後のデッキ",
			PrivateFlg:     true,
			PokemonSprites: []*dto.PokemonSpriteRequest{{ID: "pikachu"}},
		}

		dataBytes, err := json.Marshal(data)
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PUT", DecksPath+"/"+id, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.DeckUpdateResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, id, res.ID)
	})

	// private_flg を省いた更新は非公開にする(作成と同じ)
	t.Run("正常系_private_flgを省くと非公開で更新する", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, _, mockUsecase := setup4TestDeckController(t, r)

		deck := newTestDeck(id, uid, "", false)

		// DeckUpdateAuthorizationMiddlewareが本人確認のために参照する
		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(deck, nil)

		param := usecase.NewDeckUpdateParam(
			"更新後のデッキ",
			true,
			nil,
			nil,
		)

		mockUsecase.EXPECT().Update(gomock.Any(), id, param).Return(deck, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PUT", DecksPath+"/"+id, strings.NewReader(`{"name":"更新後のデッキ"}`))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
	})

	// 他人のデッキは更新できない
	t.Run("異常系_他人のデッキは403を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, _, _ := setup4TestDeckController(t, r)

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(
			newTestDeck(id, "CeQ0Oa9g9uRThL11lj4l45VAg8p1", "", false), nil,
		)

		dataBytes, err := json.Marshal(dto.DeckUpdateRequest{Name: "更新後のデッキ"})
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PUT", DecksPath+"/"+id, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusForbidden, w.Code)
	})

	// デッキ名は必須
	t.Run("異常系_デッキ名が空なら400を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, _, _ := setup4TestDeckController(t, r)

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(newTestDeck(id, uid, "", false), nil)

		dataBytes, err := json.Marshal(dto.DeckUpdateRequest{Name: ""})
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PUT", DecksPath+"/"+id, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, _, mockUsecase := setup4TestDeckController(t, r)

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(newTestDeck(id, uid, "", false), nil)
		mockUsecase.EXPECT().Update(gomock.Any(), id, gomock.Any()).Return(nil, errors.New(""))

		dataBytes, err := json.Marshal(dto.DeckUpdateRequest{Name: "更新後のデッキ"})
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PUT", DecksPath+"/"+id, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func test_DeckController_Archive(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	id := "01HD7Y3K8D6FDHMHTZ2GT41TN2"

	t.Run("正常系_本人のデッキをアーカイブする", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, _, mockUsecase := setup4TestDeckController(t, r)

		deck := newTestDeck(id, uid, "", false)
		archivedDeck := newTestDeck(id, uid, "", false)
		archivedDeck.ArchivedAt = time.Now().Local()

		// DeckArchiveAuthorizationMiddlewareが本人確認のために参照する
		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(deck, nil)
		mockUsecase.EXPECT().Archive(gomock.Any(), id).Return(archivedDeck, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PATCH", DecksPath+"/"+id+"/archive", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.DeckArchiveResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.NotEmpty(t, res.ArchivedAt)
	})

	// 他人のデッキはアーカイブできない
	t.Run("異常系_他人のデッキは403を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, _, _ := setup4TestDeckController(t, r)

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(
			newTestDeck(id, "CeQ0Oa9g9uRThL11lj4l45VAg8p1", "", false), nil,
		)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PATCH", DecksPath+"/"+id+"/archive", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, _, mockUsecase := setup4TestDeckController(t, r)

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(newTestDeck(id, uid, "", false), nil)
		mockUsecase.EXPECT().Archive(gomock.Any(), id).Return(nil, errors.New(""))

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PATCH", DecksPath+"/"+id+"/archive", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func test_DeckController_Unarchive(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	id := "01HD7Y3K8D6FDHMHTZ2GT41TN2"

	t.Run("正常系_本人のデッキをアーカイブ解除する", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, _, mockUsecase := setup4TestDeckController(t, r)

		archivedDeck := newTestDeck(id, uid, "", false)
		archivedDeck.ArchivedAt = time.Now().Local()

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(archivedDeck, nil)
		mockUsecase.EXPECT().Unarchive(gomock.Any(), id).Return(newTestDeck(id, uid, "", false), nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PATCH", DecksPath+"/"+id+"/unarchive", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.DeckUnarchiveResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Empty(t, res.ArchivedAt)
	})

	t.Run("異常系_他人のデッキは403を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, _, _ := setup4TestDeckController(t, r)

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(
			newTestDeck(id, "CeQ0Oa9g9uRThL11lj4l45VAg8p1", "", false), nil,
		)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PATCH", DecksPath+"/"+id+"/unarchive", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, _, mockUsecase := setup4TestDeckController(t, r)

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(newTestDeck(id, uid, "", false), nil)
		mockUsecase.EXPECT().Unarchive(gomock.Any(), id).Return(nil, errors.New(""))

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PATCH", DecksPath+"/"+id+"/unarchive", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func test_DeckController_Delete(t *testing.T) {
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	id := "01HD7Y3K8D6FDHMHTZ2GT41TN2"

	t.Run("正常系_記録に未使用の本人デッキを削除する", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockDeckRepository, mockRecordRepository, mockUsecase := setup4TestDeckController(t, r)

		// DeckDeleteAuthorizationMiddlewareが本人確認と、
		// 紐づく対戦記録が無いことの確認のために参照する
		mockDeckRepository.EXPECT().FindById(gomock.Any(), id).Return(newTestDeck(id, uid, "", false), nil)
		mockRecordRepository.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{DeckId: id}, 1, 0, time.Time{}, time.Time{}).Return([]*entity.Record{}, nil)
		mockUsecase.EXPECT().Delete(gomock.Any(), id).Return(nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("DELETE", DecksPath+"/"+id, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusNoContent, w.Code)
	})

	// 対戦記録に使われているデッキは削除できない
	t.Run("異常系_記録に使用中のデッキは409を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockDeckRepository, mockRecordRepository, _ := setup4TestDeckController(t, r)

		mockDeckRepository.EXPECT().FindById(gomock.Any(), id).Return(newTestDeck(id, uid, "", false), nil)
		mockRecordRepository.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{DeckId: id}, 1, 0, time.Time{}, time.Time{}).Return(
			[]*entity.Record{{ID: "01HD7Y3K8D6FDHMHTZ2GT41TR1"}}, nil,
		)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("DELETE", DecksPath+"/"+id, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusConflict, w.Code)
	})

	// 他人のデッキは削除できない
	t.Run("異常系_他人のデッキは403を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockDeckRepository, _, _ := setup4TestDeckController(t, r)

		mockDeckRepository.EXPECT().FindById(gomock.Any(), id).Return(
			newTestDeck(id, "CeQ0Oa9g9uRThL11lj4l45VAg8p1", "", false), nil,
		)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("DELETE", DecksPath+"/"+id, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockDeckRepository, mockRecordRepository, mockUsecase := setup4TestDeckController(t, r)

		mockDeckRepository.EXPECT().FindById(gomock.Any(), id).Return(newTestDeck(id, uid, "", false), nil)
		mockRecordRepository.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{DeckId: id}, 1, 0, time.Time{}, time.Time{}).Return([]*entity.Record{}, nil)
		mockUsecase.EXPECT().Delete(gomock.Any(), id).Return(errors.New(""))

		w := httptest.NewRecorder()

		req, err := http.NewRequest("DELETE", DecksPath+"/"+id, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})

	// 認可を通過した後に削除対象が消えていた場合(競合)は、404ではなく400を返す
	t.Run("異常系_認可後に消えていた場合は400を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockDeckRepository, mockRecordRepository, mockUsecase := setup4TestDeckController(t, r)

		mockDeckRepository.EXPECT().FindById(gomock.Any(), id).Return(newTestDeck(id, uid, "", false), nil)
		mockRecordRepository.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{DeckId: id}, 1, 0, time.Time{}, time.Time{}).Return([]*entity.Record{}, nil)
		mockUsecase.EXPECT().Delete(gomock.Any(), id).Return(apperror.ErrRecordNotFound)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("DELETE", DecksPath+"/"+id, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	// 存在しないデッキは認可の段階で404になる
	t.Run("異常系_存在しないデッキは認可段階で404を返す", func(t *testing.T) {
		r := gin.Default()

		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockDeckRepository, _, _ := setup4TestDeckController(t, r)

		mockDeckRepository.EXPECT().FindById(gomock.Any(), id).Return(nil, apperror.ErrRecordNotFound)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("DELETE", DecksPath+"/"+id, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusNotFound, w.Code)
	})
}

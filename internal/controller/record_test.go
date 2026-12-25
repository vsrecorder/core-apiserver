package controller

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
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
	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_repository"
	"github.com/vsrecorder/core-apiserver/internal/mock/mock_usecase"
	"github.com/vsrecorder/core-apiserver/internal/testutil"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

// testControllerEventDate は記録リクエストに必ず入れる対戦日。
// 対戦日は必須入力(entity.IsValidRecordEventDate)のため、正常系のリクエストでは省略できない。
// Location は UTC で固定する。time.Local にすると JSON へ実行環境のオフセットで出力され、
// パースし直した Location が環境ごとに変わって、リクエストの突き合わせが落ちる
// (CIはUTC、開発機はJSTで結果が変わる)。
var testControllerEventDate = time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)

func encodeTestCursor(eventDate, createdAt time.Time) string {
	b, _ := json.Marshal(struct {
		EventDate string `json:"event_date"`
		CreatedAt string `json:"created_at"`
	}{
		EventDate: eventDate.Format(time.RFC3339),
		CreatedAt: createdAt.Format(time.RFC3339),
	})
	return base64.StdEncoding.EncodeToString(b)
}

func setupMock4TestRecordController(t *testing.T) (*mock_repository.MockRecordInterface, *mock_usecase.MockRecordInterface) {
	mockCtrl := gomock.NewController(t)
	mockRepository := mock_repository.NewMockRecordInterface(mockCtrl)
	mockUsecase := mock_usecase.NewMockRecordInterface(mockCtrl)

	return mockRepository, mockUsecase
}

func setup4TestRecordController(t *testing.T, r *gin.Engine) (
	*Record,
	*mock_repository.MockRecordInterface,
	*mock_usecase.MockRecordInterface,
) {
	mockRepository, mockUsecase := setupMock4TestRecordController(t)

	c := NewRecord(r, mockRepository, mockUsecase)
	c.RegisterRoute("")

	return c, mockRepository, mockUsecase
}

func TestRecordController(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for scenario, fn := range map[string]func(t *testing.T){
		"Get":         test_RecordController_Get,
		"GetById":     test_RecordController_GetById,
		"GetByUserId": test_RecordController_GetByUserId,
		"Create":      test_RecordController_Create,
		"Update":      test_RecordController_Update,
		"Delete":      test_RecordController_Delete,
	} {
		t.Run(scenario, func(t *testing.T) {
			fn(t)
		})
	}
}

// test_RecordController_Get は、一覧(GET /records)がログイン必須であることを確かめる。
// 以前は未ログインの要求に全ユーザーの公開記録をメモごと返していた(2026-10-31 の精査の M-4)。
// usecase のモックに期待を置いていないので、拒否する前に一覧を取りに行けばこのテストは落ちる。
func test_RecordController_Get(t *testing.T) {
	r := gin.Default()

	secretKey, err := testutil.GenerateJWTSecret()
	require.NoError(t, err)
	t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

	c, _, _ := setup4TestRecordController(t, r)

	for _, tt := range []struct {
		name  string
		path  string
		token string
	}{
		{name: "異常系_未ログインなら401を返し一覧を取りに行かない", path: RecordsPath},
		{name: "異常系_絞り込みやページ指定があっても未ログインなら401", path: RecordsPath + "?limit=100&offset=0&event_type=official"},
		{name: "異常系_カーソル指定でも未ログインなら401", path: RecordsPath + "?cursor=" + encodeTestCursor(testControllerEventDate, testControllerEventDate)},
		{name: "異常系_検証できないトークンなら401", path: RecordsPath, token: "invalid-token"},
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
			require.NotContains(t, w.Body.String(), `"records"`)
		})
	}
}

func test_RecordController_GetById(t *testing.T) {
	r := gin.Default()
	c, mockRepository, mockUsecase := setup4TestRecordController(t, r)

	t.Run("正常系_指定IDの記録を返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		createdAt := time.Now().Local()
		officialEventId := uint(10000)
		privateFlg := false

		record := &entity.Record{
			ID:              id,
			CreatedAt:       createdAt,
			OfficialEventId: officialEventId,
			PrivateFlg:      privateFlg,
		}

		// RecordGetByIdAuthorizationMiddlewareが参照する
		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(record, nil)
		mockUsecase.EXPECT().FindById(gomock.Any(), id).Return(record, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", RecordsPath+"/"+id, nil)
		require.NoError(t, err)

		c.router.ServeHTTP(w, req)

		var res dto.RecordGetByIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, id, res.ID)
		require.WithinDuration(t, createdAt, res.CreatedAt, time.Second)
		require.Equal(t, officialEventId, res.OfficialEventId)
		require.Equal(t, privateFlg, res.PrivateFlg)
	})

	t.Run("異常系_記録が存在しなければ404を返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		// RecordGetByIdAuthorizationMiddlewareが参照する
		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(&entity.Record{ID: id, PrivateFlg: false}, nil)
		mockUsecase.EXPECT().FindById(gomock.Any(), id).Return(nil, apperror.ErrRecordNotFound)

		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", RecordsPath+"/"+id, nil)
		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		// RecordGetByIdAuthorizationMiddlewareが参照する
		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(&entity.Record{ID: id, PrivateFlg: false}, nil)
		mockUsecase.EXPECT().FindById(gomock.Any(), id).Return(nil, errors.New(""))

		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", RecordsPath+"/"+id, nil)
		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func test_RecordController_GetByUserId(t *testing.T) {
	r := gin.Default()

	// 認証済みとするためにJWTを生成
	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	secretKey, err := testutil.GenerateJWTSecret()
	require.NoError(t, err)
	t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

	c, _, mockUsecase := setup4TestRecordController(t, r)

	t.Run("正常系_認証済みなら自分の記録一覧を返す", func(t *testing.T) {
		record := entity.Record{
			UserId: uid,
		}

		records := []*entity.Record{
			&record,
		}

		limit := 10
		offset := 0

		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{}, limit, offset, time.Time{}, time.Time{}).Return(records, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{}).Return(1, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", fmt.Sprintf(RecordsPath+"?limit=%d&offset=%d", limit, offset), nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.RecordGetByUserIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, limit, res.Limit)
		require.Equal(t, offset, res.Offset)
		require.Equal(t, len(records), len(res.Records))
		require.Equal(t, uid, res.Records[0].Data.UserId)
	})

	t.Run("正常系_クエリ未指定ならデフォルト値で自分の記録一覧を返す", func(t *testing.T) {
		record := entity.Record{
			UserId: uid,
		}

		records := []*entity.Record{
			&record,
		}

		limit := 10
		offset := 0

		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{}, limit, offset, time.Time{}, time.Time{}).Return(records, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{}).Return(1, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", RecordsPath, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.RecordGetByUserIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, limit, res.Limit)
		require.Equal(t, offset, res.Offset)
		require.Equal(t, len(records), len(res.Records))
		require.Equal(t, uid, res.Records[0].Data.UserId)
	})

	t.Run("正常系_該当なしでも空の記録一覧と空カーソルを返す", func(t *testing.T) {
		records := []*entity.Record{}

		limit := 10
		offset := 0
		cursor := encodeTestCursor(time.Time{}, time.Time{})

		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{}, limit, offset, time.Time{}, time.Time{}).Return(records, nil)
		// 0 件も「数えた結果」として返す(項目を省くのは、数えていないときだけ)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{}).Return(0, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", RecordsPath, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.RecordGetByUserIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, limit, res.Limit)
		require.Equal(t, offset, res.Offset)
		require.Equal(t, len(records), len(res.Records))
		require.Equal(t, "{\"limit\":10,\"offset\":0,\"cursor\":\""+cursor+"\",\"total_count\":0,\"records\":[]}", w.Body.String())
	})

	// 絞り込みに当たる記録の件数は、先頭のページでだけ数えて返す
	t.Run("正常系_先頭のページは絞り込みに当たる件数を返す", func(t *testing.T) {
		filter := &entity.RecordListFilter{EventType: "official"}
		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, filter, 10, 0, time.Time{}, time.Time{}).Return([]*entity.Record{{UserId: uid}}, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, filter).Return(143, nil)

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", RecordsPath+"?event_type=official", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.RecordGetByUserIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.NotNil(t, res.TotalCount)
		require.Equal(t, 143, *res.TotalCount)
	})

	// 件数は補助の表示なので、数えられなくても一覧は返す(項目ごと省く)
	t.Run("正常系_件数を数えられなくても一覧は返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{}, 10, 0, time.Time{}, time.Time{}).Return([]*entity.Record{{UserId: uid}}, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{}).Return(0, errors.New("db down"))

		w := httptest.NewRecorder()
		req, err := http.NewRequest("GET", RecordsPath, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.RecordGetByUserIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Len(t, res.Records, 1)
		require.NotContains(t, w.Body.String(), "total_count")
	})

	t.Run("正常系_カーソル指定時はその続きを取得する", func(t *testing.T) {
		record := entity.Record{
			UserId: uid,
		}

		records := []*entity.Record{
			&record,
		}

		limit := 10
		offset := 0
		cursorEventDate, err := time.Parse(time.RFC3339, time.Now().Local().Format(time.RFC3339))
		require.NoError(t, err)
		cursorCreatedAt, err := time.Parse(time.RFC3339, time.Now().Local().Format(time.RFC3339))
		require.NoError(t, err)

		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{}, limit, offset, cursorEventDate, cursorCreatedAt).Return(records, nil)

		compositeCursor := encodeTestCursor(cursorEventDate, cursorCreatedAt)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", fmt.Sprintf(RecordsPath+"?cursor=%s", compositeCursor), nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.RecordGetByUserIdResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, limit, res.Limit)
		require.Equal(t, offset, res.Offset)
		require.Equal(t, len(records), len(res.Records))
		require.Equal(t, uid, res.Records[0].Data.UserId)
		require.Equal(t, compositeCursor, res.Cursor)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		limit := 10
		offset := 0

		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{}, limit, offset, time.Time{}, time.Time{}).Return(nil, errors.New(""))

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", RecordsPath, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("異常系_知らない対戦環境なら400を返す", func(t *testing.T) {
		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, &entity.RecordListFilter{EnvironmentId: "zz9"}, 10, 0, time.Time{}, time.Time{}).
			Return(nil, apperror.ErrEnvironmentNotFound)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", RecordsPath+"?environment_id=zz9", nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	for _, tt := range []struct {
		name   string
		query  string
		filter *entity.RecordListFilter
		err    error
	}{
		{"異常系_知らないシーズンなら400を返す", "season=1999", &entity.RecordListFilter{Season: "1999"}, apperror.ErrSeasonNotFound},
		{"異常系_知らないレギュレーションなら400を返す", "standard_regulation_id=ZZZ", &entity.RecordListFilter{StandardRegulationId: "ZZZ"}, apperror.ErrStandardRegulationNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, tt.filter, 10, 0, time.Time{}, time.Time{}).Return(nil, tt.err)

			w := httptest.NewRecorder()

			req, err := http.NewRequest("GET", RecordsPath+"?"+tt.query, nil)
			require.NoError(t, err)
			setJWTAuthHeader(t, req, uid, secretKey)

			c.router.ServeHTTP(w, req)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})
	}

	t.Run("異常系_カーソル取得のエラーで500を返す", func(t *testing.T) {
		cursorEventDate, err := time.Parse(time.RFC3339, time.Now().Local().Format(time.RFC3339))
		require.NoError(t, err)
		cursorCreatedAt, err := time.Parse(time.RFC3339, time.Now().Local().Format(time.RFC3339))
		require.NoError(t, err)

		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, errors.New(""))

		compositeCursor := encodeTestCursor(cursorEventDate, cursorCreatedAt)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", fmt.Sprintf(RecordsPath+"?cursor=%s", compositeCursor), nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
	t.Run("正常系_絞り込みのクエリを読んでユースケースへ渡す", func(t *testing.T) {
		filter := &entity.RecordListFilter{
			EventType: "official",
			DeckId:    "01JDECK0000000000000000000",
			From:      "2026-11-01",
			To:        "2026-11-30",
			// 全角の空白でも区切り、重複は除く
			Keywords: []string{"サーナイト", "幕張"},
			// カンマ区切りで複数。空の要素と重複は除く
			TagIds:               []string{"01JTAG00000000000000000000", "01JTAG00000000000000000001"},
			OfficialEventTypeId:  1,
			EnvironmentId:        "m6a",
			Season:               "2026",
			StandardRegulationId: "HIJ",
			RegulationId:         2,
			DeckStatus:           "archived",
			StatsStatus:          "excluded",
		}

		mockUsecase.EXPECT().FindByUserIdWithFilter(gomock.Any(), uid, filter, 10, 0, time.Time{}, time.Time{}).Return([]*entity.Record{}, nil)
		mockUsecase.EXPECT().CountByUserIdWithFilter(gomock.Any(), uid, filter).Return(1, nil)

		query := url.Values{}
		query.Set("event_type", "official")
		query.Set("deck_id", "01JDECK0000000000000000000")
		query.Set("from_date", "2026-11-01")
		query.Set("to_date", "2026-11-30")
		query.Set("keyword", " サーナイト　幕張 サーナイト ")
		query.Set("tag_id", "01JTAG00000000000000000000,,01JTAG00000000000000000001,01JTAG00000000000000000000")
		query.Set("official_type_id", "1")
		query.Set("environment_id", "m6a")
		query.Set("season", "2026")
		query.Set("standard_regulation_id", "HIJ")
		query.Set("regulation_id", "2")
		query.Set("deck_status", "archived")
		query.Set("stats_status", "excluded")

		w := httptest.NewRecorder()

		req, err := http.NewRequest("GET", RecordsPath+"?"+query.Encode(), nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
	})

	for _, tt := range []struct {
		name  string
		query url.Values
	}{
		{"異常系_日付の形式が違えば400を返す", url.Values{"from_date": {"2026/11/01"}}},
		{"異常系_開始日が終了日より後なら400を返す", url.Values{"from_date": {"2026-12-01"}, "to_date": {"2026-11-30"}}},
		{"異常系_知らない公式イベントの種別なら400を返す", url.Values{"official_type_id": {"5"}}},
		{"異常系_公式イベントの種別が数でなければ400を返す", url.Values{"official_type_id": {"gym"}}},
		{"異常系_キーワードが長すぎれば400を返す", url.Values{"keyword": {strings.Repeat("あ", entity.RecordListKeywordMaxLength+1)}}},
		{"異常系_キーワードの語が多すぎれば400を返す", url.Values{"keyword": {"a b c d e f"}}},
		{"異常系_タグのIDが長すぎれば400を返す", url.Values{"tag_id": {strings.Repeat("A", 27)}}},
		{"異常系_0年の日付は400を返す", url.Values{"from_date": {"0000-01-01"}}},
		{"異常系_0年の終了日も400を返す", url.Values{"to_date": {"0000-12-31"}}},
		{"異常系_キーワードにNULがあれば400を返す", url.Values{"keyword": {"a\x00b"}}},
		{"異常系_キーワードが不正なUTF-8なら400を返す", url.Values{"keyword": {"\xff"}}},
		{"異常系_タグのIDにNULがあれば400を返す", url.Values{"tag_id": {"01J\x00"}}},
		{"異常系_複数のタグの1つが長すぎれば400を返す", url.Values{"tag_id": {"01JTAG00000000000000000000," + strings.Repeat("A", 27)}}},
		{"異常系_タグが多すぎれば400を返す", url.Values{"tag_id": {"t1,t2,t3,t4,t5,t6,t7,t8,t9,t10,t11"}}},
		{"異常系_デッキのIDにNULがあれば400を返す", url.Values{"deck_id": {"01J\x00"}}},
		{"異常系_デッキのIDが不正なUTF-8なら400を返す", url.Values{"deck_id": {"\xff"}}},
		{"異常系_対戦環境のIDが長すぎれば400を返す", url.Values{"environment_id": {"m6a456789"}}},
		{"異常系_対戦環境のIDにNULがあれば400を返す", url.Values{"environment_id": {"m6\x00"}}},
		{"異常系_知らない使用デッキの状態なら400を返す", url.Values{"deck_status": {"all"}}},
		{"異常系_知らない集計の区分なら400を返す", url.Values{"stats_status": {"all"}}},
		{"異常系_知らないレギュレーションの区分なら400を返す", url.Values{"regulation_id": {"9"}}},
		{"異常系_レギュレーションの区分が数でなければ400を返す", url.Values{"regulation_id": {"HIJ"}}},
		{"異常系_レギュレーションの区分が0なら400を返す", url.Values{"regulation_id": {"0"}}},
		{"異常系_シーズンが4桁の年でなければ400を返す", url.Values{"season": {"26"}}},
		{"異常系_シーズンが数でなければ400を返す", url.Values{"season": {"series_2026"}}},
		{"異常系_レギュレーションのIDが長すぎれば400を返す", url.Values{"standard_regulation_id": {"ABCDEFGHIJ"}}},
		{"異常系_レギュレーションのIDにNULがあれば400を返す", url.Values{"standard_regulation_id": {"HI\x00"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()

			req, err := http.NewRequest("GET", RecordsPath+"?"+tt.query.Encode(), nil)
			require.NoError(t, err)
			setJWTAuthHeader(t, req, uid, secretKey)

			c.router.ServeHTTP(w, req)

			require.Equal(t, http.StatusBadRequest, w.Code)
		})
	}
}

// recordRequestBodyWithoutPrivateFlg は、private_flg のキーを含まない記録の要求本文を返す。
func recordRequestBodyWithoutPrivateFlg(t *testing.T, officialEventId uint) string {
	t.Helper()

	dataBytes, err := json.Marshal(dto.RecordRequest{
		OfficialEventId: officialEventId,
		EventDate:       testControllerEventDate,
	})
	require.NoError(t, err)

	body := map[string]any{}
	require.NoError(t, json.Unmarshal(dataBytes, &body))
	delete(body, "private_flg")

	dataBytes, err = json.Marshal(body)
	require.NoError(t, err)

	return string(dataBytes)
}

func test_RecordController_Create(t *testing.T) {
	// private_flg を省いた要求は非公開として作成する。bool の既定値(false)のままだと公開になり、
	// 他人から GET /records/:id でメモごと読まれる
	t.Run("正常系_private_flgを省くと非公開で作成する", func(t *testing.T) {
		r := gin.Default()

		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, _, mockUsecase := setup4TestRecordController(t, r)

		id, err := generateId()
		require.NoError(t, err)

		officialEventId := uint(10000)

		param := usecase.NewRecordParam(
			officialEventId,
			"",
			"",
			"",
			uid,
			"",
			"",
			testControllerEventDate,
			true,
			false,
			uint(0),
			"",
			"",
		)

		mockUsecase.EXPECT().Create(gomock.Any(), param).Return(&entity.Record{ID: id, UserId: uid, OfficialEventId: officialEventId, PrivateFlg: true}, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("POST", RecordsPath, strings.NewReader(recordRequestBodyWithoutPrivateFlg(t, officialEventId)))
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("正常系_公式イベントの記録を作成する", func(t *testing.T) {
		r := gin.Default()

		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, _, mockUsecase := setup4TestRecordController(t, r)

		id, err := generateId()
		require.NoError(t, err)

		createdAt := time.Now().Local()
		officialEventId := uint(10000)
		privateFlg := false

		record := &entity.Record{
			ID:              id,
			CreatedAt:       createdAt,
			OfficialEventId: officialEventId,
			UserId:          uid,
			PrivateFlg:      privateFlg,
		}

		param := usecase.NewRecordParam(
			officialEventId,
			"",
			"",
			"",
			uid,
			"",
			"",
			testControllerEventDate,
			privateFlg,
			false,
			uint(0),
			"",
			"",
		)

		mockUsecase.EXPECT().Create(gomock.Any(), param).Return(record, nil)

		data := dto.RecordCreateRequest{
			RecordRequest: dto.RecordRequest{
				OfficialEventId:   officialEventId,
				TonamelEventId:    "",
				FriendId:          "",
				UnofficialEventId: "",
				DeckId:            "",
				DeckCodeId:        "",
				EventDate:         testControllerEventDate,
				PrivateFlg:        privateFlg,
				TCGMeisterURL:     "",
				Memo:              "",
			},
		}

		dataBytes, err := json.Marshal(data)
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("POST", RecordsPath, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.RecordCreateResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusCreated, w.Code)
		require.Equal(t, id, res.ID)
		require.WithinDuration(t, createdAt, res.CreatedAt, time.Second)
		require.Equal(t, officialEventId, res.OfficialEventId)
		require.Equal(t, privateFlg, res.PrivateFlg)
		require.Equal(t, uid, res.UserId)
	})

	t.Run("異常系_存在しない公式イベントなら400を返す", func(t *testing.T) {
		r := gin.Default()

		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, _, mockUsecase := setup4TestRecordController(t, r)

		mockUsecase.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil, apperror.ErrInvalidReference)

		officialEventId := uint(10000)
		privateFlg := false

		data := dto.RecordCreateRequest{
			RecordRequest: dto.RecordRequest{
				EventDate:       testControllerEventDate,
				OfficialEventId: officialEventId,
				TonamelEventId:  "",
				FriendId:        "",
				DeckId:          "",
				PrivateFlg:      privateFlg,
				TCGMeisterURL:   "",
				Memo:            "",
			},
		}

		dataBytes, err := json.Marshal(data)
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("POST", RecordsPath, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.RecordCreateResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		r := gin.Default()

		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, _, mockUsecase := setup4TestRecordController(t, r)

		mockUsecase.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil, errors.New(""))

		officialEventId := uint(10000)
		privateFlg := false

		data := dto.RecordCreateRequest{
			RecordRequest: dto.RecordRequest{
				EventDate:       testControllerEventDate,
				OfficialEventId: officialEventId,
				TonamelEventId:  "",
				FriendId:        "",
				DeckId:          "",
				PrivateFlg:      privateFlg,
				TCGMeisterURL:   "",
				Memo:            "",
			},
		}

		dataBytes, err := json.Marshal(data)
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("POST", RecordsPath, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.RecordCreateResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func test_RecordController_Update(t *testing.T) {
	// private_flg を省いた要求は非公開として更新する。bool の既定値(false)のままだと公開になり、
	// 他人から GET /records/:id でメモごと読まれる
	t.Run("正常系_private_flgを省くと非公開で更新する", func(t *testing.T) {
		r := gin.Default()

		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, mockUsecase := setup4TestRecordController(t, r)

		id, err := generateId()
		require.NoError(t, err)

		officialEventId := uint(10000)

		// RecordUpdateAuthorizationMiddlewareが本人確認のために参照する
		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(&entity.Record{ID: id, UserId: uid}, nil)

		param := usecase.NewRecordParam(
			officialEventId,
			"",
			"",
			"",
			uid,
			"",
			"",
			testControllerEventDate,
			true,
			false,
			uint(0),
			"",
			"",
		)

		mockUsecase.EXPECT().Update(gomock.Any(), id, param).Return(&entity.Record{ID: id, UserId: uid, OfficialEventId: officialEventId, PrivateFlg: true}, nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PUT", RecordsPath+"/"+id, strings.NewReader(recordRequestBodyWithoutPrivateFlg(t, officialEventId)))
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("正常系_本人の記録を更新する", func(t *testing.T) {
		r := gin.Default()

		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, mockUsecase := setup4TestRecordController(t, r)

		id, err := generateId()
		require.NoError(t, err)

		createdAt := time.Now().Local()
		officialEventId := uint(10000)
		privateFlg := false

		record := &entity.Record{
			ID:              id,
			CreatedAt:       createdAt,
			OfficialEventId: officialEventId,
			UserId:          uid,
			PrivateFlg:      privateFlg,
		}

		// RecordUpdateAuthorizationMiddlewareが本人確認のために参照する
		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(&entity.Record{ID: id, UserId: uid}, nil)

		param := usecase.NewRecordParam(
			officialEventId,
			"",
			"",
			"",
			uid,
			"",
			"",
			testControllerEventDate,
			privateFlg,
			false,
			uint(0),
			"",
			"",
		)

		mockUsecase.EXPECT().Update(gomock.Any(), id, param).Return(record, nil)

		data := dto.RecordCreateRequest{
			RecordRequest: dto.RecordRequest{
				OfficialEventId:   officialEventId,
				TonamelEventId:    "",
				FriendId:          "",
				UnofficialEventId: "",
				DeckId:            "",
				DeckCodeId:        "",
				EventDate:         testControllerEventDate,
				PrivateFlg:        privateFlg,
				TCGMeisterURL:     "",
				Memo:              "",
			},
		}

		dataBytes, err := json.Marshal(data)
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PUT", RecordsPath+"/"+id, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.RecordCreateResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, id, res.ID)
		require.WithinDuration(t, createdAt, res.CreatedAt, time.Second)
		require.Equal(t, officialEventId, res.OfficialEventId)
		require.Equal(t, privateFlg, res.PrivateFlg)
		require.Equal(t, uid, res.UserId)
	})

	t.Run("異常系_存在しない公式イベントなら400を返す", func(t *testing.T) {
		r := gin.Default()

		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, mockUsecase := setup4TestRecordController(t, r)

		id, err := generateId()
		require.NoError(t, err)

		officialEventId := uint(10000)
		privateFlg := false

		// RecordUpdateAuthorizationMiddlewareが本人確認のために参照する
		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(&entity.Record{ID: id, UserId: uid}, nil)

		param := usecase.NewRecordParam(
			officialEventId,
			"",
			"",
			"",
			uid,
			"",
			"",
			testControllerEventDate,
			privateFlg,
			false,
			uint(0),
			"",
			"",
		)

		mockUsecase.EXPECT().Update(gomock.Any(), id, param).Return(nil, apperror.ErrInvalidReference)

		data := dto.RecordCreateRequest{
			RecordRequest: dto.RecordRequest{
				EventDate:       testControllerEventDate,
				OfficialEventId: officialEventId,
				TonamelEventId:  "",
				FriendId:        "",
				DeckId:          "",
				DeckCodeId:      "",
				PrivateFlg:      privateFlg,
				TCGMeisterURL:   "",
				Memo:            "",
			},
		}

		dataBytes, err := json.Marshal(data)
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PUT", RecordsPath+"/"+id, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.RecordCreateResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		r := gin.Default()

		uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
		secretKey, err := testutil.GenerateJWTSecret()
		require.NoError(t, err)
		t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

		c, mockRepository, mockUsecase := setup4TestRecordController(t, r)

		id, err := generateId()
		require.NoError(t, err)

		officialEventId := uint(10000)
		privateFlg := false

		// RecordUpdateAuthorizationMiddlewareが本人確認のために参照する
		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(&entity.Record{ID: id, UserId: uid}, nil)

		param := usecase.NewRecordParam(
			officialEventId,
			"",
			"",
			"",
			uid,
			"",
			"",
			testControllerEventDate,
			privateFlg,
			false,
			uint(0),
			"",
			"",
		)

		mockUsecase.EXPECT().Update(gomock.Any(), id, param).Return(nil, errors.New(""))

		data := dto.RecordCreateRequest{
			RecordRequest: dto.RecordRequest{
				EventDate:       testControllerEventDate,
				OfficialEventId: officialEventId,
				TonamelEventId:  "",
				FriendId:        "",
				DeckId:          "",
				DeckCodeId:      "",
				PrivateFlg:      privateFlg,
				TCGMeisterURL:   "",
				Memo:            "",
			},
		}

		dataBytes, err := json.Marshal(data)
		require.NoError(t, err)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("PUT", RecordsPath+"/"+id, strings.NewReader(string(dataBytes)))
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		var res dto.RecordCreateResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})

}

func test_RecordController_Delete(t *testing.T) {
	r := gin.Default()
	c, mockRepository, mockUsecase := setup4TestRecordController(t, r)

	uid := "zor5SLfEfwfZ90yRVXzlxBEFARy2"
	secretKey, err := testutil.GenerateJWTSecret()
	require.NoError(t, err)
	t.Setenv("VSRECORDER_JWT_SECRET", secretKey)

	t.Run("正常系_本人の記録を削除する", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		// RecordDeleteAuthorizationMiddlewareが本人確認のために参照する
		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(&entity.Record{ID: id, UserId: uid}, nil)
		mockUsecase.EXPECT().Delete(gomock.Any(), id).Return(nil)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("DELETE", RecordsPath+"/"+id, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("異常系_削除対象が存在しなければ400を返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(&entity.Record{ID: id, UserId: uid}, nil)
		mockUsecase.EXPECT().Delete(gomock.Any(), id).Return(apperror.ErrRecordNotFound)

		w := httptest.NewRecorder()

		req, err := http.NewRequest("DELETE", RecordsPath+"/"+id, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("異常系_ユースケースのエラーで500を返す", func(t *testing.T) {
		id, err := generateId()
		require.NoError(t, err)

		mockRepository.EXPECT().FindById(gomock.Any(), id).Return(&entity.Record{ID: id, UserId: uid}, nil)
		mockUsecase.EXPECT().Delete(gomock.Any(), id).Return(errors.New(""))

		w := httptest.NewRecorder()

		req, err := http.NewRequest("DELETE", RecordsPath+"/"+id, nil)
		require.NoError(t, err)
		setJWTAuthHeader(t, req, uid, secretKey)

		c.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

package validation

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/controller/apierror"
	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/controller/helper"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

func RecordGetMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		limit, err := helper.ParseQueryLimit(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		offset, err := helper.ParseQueryOffset(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		cursorEventDate, cursorCreatedAt, err := helper.ParseQueryCursor(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		eventType, err := helper.ParseQueryEventType(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		filter, err := parseRecordListFilter(ctx)
		if err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}
		filter.EventType = eventType

		// NUL や不正な UTF-8 は PostgreSQL がエラーにするので、ここで 400 にする(素通しすると 500 になる)
		deckId := helper.GetQueryDeckId(ctx)
		if !entity.IsSafeQueryText(deckId) {
			apierror.ErrBadRequest.JSON(ctx, errors.New("invalid deck_id"))
			return
		}
		filter.DeckId = deckId

		helper.SetLimit(ctx, limit)
		helper.SetOffset(ctx, offset)
		helper.SetCursorEventDate(ctx, cursorEventDate)
		helper.SetCursorCreatedAt(ctx, cursorCreatedAt)
		helper.SetRecordListFilter(ctx, filter)
	}
}

// recordListTagIdMaxLength は tag_id の長さの上限(タグの ID は ULID の 26 文字)。
const recordListTagIdMaxLength = 26

// recordListEnvironmentIdMaxLength は environment_id の長さの上限(environments.id の列の長さ)。
const recordListEnvironmentIdMaxLength = 8

// recordListStandardRegulationIdMaxLength は standard_regulation_id の長さの上限
// (standard_regulations.id の列の長さ)。
const recordListStandardRegulationIdMaxLength = 9

/*
 * parseRecordListFilter は GET /records の絞り込みのうち、期間・キーワード・タグ・公式イベントの種別を読む
 * (種類と使用デッキは呼び出し側が詰める)。
 *
 *   - from_date / to_date: 対戦した日の範囲(YYYY-MM-DD、両端を含む)。from_date が to_date より後なら 400
 *   - keyword: 空白区切りの語(すべてを含む記録)。長すぎる・語が多すぎるなら 400
 *   - tag_id: 記録に付いているタグ。カンマ区切りで最大 10 個(順位のタグどうしは「いずれか」、ほかは「すべて」)
 *   - official_type_id: 公式イベントの種別(official_events.type_id)。知らない種別なら 400
 *   - deck_status: 使用デッキの状態(inuse / archived)。ほかの値なら 400
 *   - regulation_id: 記録のレギュレーション(スタンダード・エクストラ・殿堂・その他)。知らない値なら 400
 *     (統計の regulation_id は知らない値を「絞らない」に丸めるが、一覧は種別と同じく 400 にする)
 *   - season: シーズン(YYYY)。形が違えば 400、知らないシーズンは usecase が 400 にする
 *   - standard_regulation_id: スタンダードレギュレーション。長すぎる・NUL を含むなら 400
 *
 * 種類(event_type)は知らない値を「絞り込まない」に丸めているが、こちらは 400 にする。
 * 丸めると、利用者は絞り込んだつもりで全件を見ることになり、誤りに気づけないため。
 */
func parseRecordListFilter(ctx *gin.Context) (*entity.RecordListFilter, error) {
	filter := &entity.RecordListFilter{}

	if err := parseListPeriod(ctx, filter); err != nil {
		return nil, err
	}

	var err error
	if filter.Keywords, err = parseListKeywords(ctx); err != nil {
		return nil, err
	}

	if filter.TagIds, err = parseListTagIds(ctx); err != nil {
		return nil, err
	}

	switch value := helper.GetQueryDeckStatus(ctx); value {
	case "":
	case entity.RecordListDeckStatusInUse, entity.RecordListDeckStatusArchived:
		filter.DeckStatus = value
	default:
		return nil, errors.New("invalid deck_status")
	}

	switch value := helper.GetQueryStatsStatus(ctx); value {
	case "":
	case entity.RecordListStatsStatusIncluded, entity.RecordListStatsStatusExcluded:
		filter.StatsStatus = value
	default:
		return nil, errors.New("invalid stats_status")
	}

	if value := helper.GetQueryRegulationId(ctx); value != "" {
		regulationId, err := strconv.ParseUint(value, 10, 32)
		if err != nil || !entity.IsValidRegulationId(uint(regulationId)) {
			return nil, errors.New("invalid regulation_id")
		}
		filter.RegulationId = uint(regulationId)
	}

	if value := helper.GetQueryOfficialTypeId(ctx); value != "" {
		typeId, err := strconv.ParseUint(value, 10, 32)
		if err != nil || !entity.IsValidOfficialEventTypeId(uint(typeId)) {
			return nil, errors.New("invalid official_type_id")
		}
		filter.OfficialEventTypeId = uint(typeId)
	}

	return filter, nil
}

/*
 * parseListPeriod は一覧の絞り込みの期間(from_date / to_date / environment_id / season /
 * standard_regulation_id)を読み、filter の期間の項目へ詰める。
 * 記録の一覧(GET /records)と、デッキの一覧の「使った期間」(GET /decks)が同じ読み方をする。
 */
func parseListPeriod(ctx *gin.Context, filter *entity.RecordListFilter) error {
	parseDate := func(value string) (string, error) {
		if value == "" {
			return "", nil
		}
		date, err := time.Parse(time.DateOnly, value)
		if err != nil {
			return "", err
		}
		// Go は 0000 年も読めるが、PostgreSQL の DATE は 0 年を持たず、比べる段で 500 になる
		if date.Year() < 1 {
			return "", errors.New("date is out of range")
		}
		return value, nil
	}

	var err error
	if filter.From, err = parseDate(helper.GetQueryFromDate(ctx)); err != nil {
		return err
	}
	if filter.To, err = parseDate(helper.GetQueryToDate(ctx)); err != nil {
		return err
	}
	// YYYY-MM-DD どうしは文字列の大小が日付の前後と一致する
	if filter.From != "" && filter.To != "" && filter.From > filter.To {
		return errors.New("from_date is after to_date")
	}

	if environmentId := helper.GetQueryEnvironmentId(ctx); environmentId != "" {
		if len(environmentId) > recordListEnvironmentIdMaxLength || !entity.IsSafeQueryText(environmentId) {
			return errors.New("invalid environment_id")
		}
		filter.EnvironmentId = environmentId
	}

	season, err := helper.ParseQuerySeason(ctx)
	if err != nil {
		return errors.New("invalid season")
	}
	filter.Season = season

	if regulationId := helper.GetQueryStandardRegulationId(ctx); regulationId != "" {
		if len(regulationId) > recordListStandardRegulationIdMaxLength || !entity.IsSafeQueryText(regulationId) {
			return errors.New("invalid standard_regulation_id")
		}
		filter.StandardRegulationId = regulationId
	}

	return nil
}

// parseListKeywords は一覧の絞り込みのキーワード(keyword。空白区切りの語)を読む。長すぎる・語が多すぎるならエラー。
func parseListKeywords(ctx *gin.Context) ([]string, error) {
	keywords, ok := entity.ParseRecordListKeywords(helper.GetQueryKeyword(ctx))
	if !ok {
		return nil, errors.New("keyword is too long or has too many words")
	}

	return keywords, nil
}

// parseListTagIds は一覧の絞り込みのタグ(tag_id)を読む。
// カンマ区切りで複数(ULID はカンマを含まない)。空の要素と重複は除く。多すぎる・形が違えばエラー。
func parseListTagIds(ctx *gin.Context) ([]string, error) {
	raw := helper.GetQueryTagId(ctx)
	if raw == "" {
		return nil, nil
	}

	var tagIds []string
	for _, tagId := range strings.Split(raw, ",") {
		if tagId == "" || slices.Contains(tagIds, tagId) {
			continue
		}
		if len(tagId) > recordListTagIdMaxLength || !entity.IsSafeQueryText(tagId) {
			return nil, errors.New("invalid tag_id")
		}
		tagIds = append(tagIds, tagId)
	}
	if len(tagIds) > entity.RecordListTagMaxCount {
		return nil, errors.New("too many tag_id")
	}

	return tagIds, nil
}

func RecordCreateMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		// private_flg を省いた要求は非公開として扱う。bool の既定値(false)のままだと公開になり、
		// 他人から GET /records/:id でメモ・TCG マイスターの URL ごと読まれる。JSON に無いキーは
		// ShouldBindJSON が上書きしないので、先に入れた true が残る。webapp は常に値を送る。
		req := dto.RecordCreateRequest{RecordRequest: dto.RecordRequest{PrivateFlg: true}}
		if err := ctx.ShouldBindJSON(&req); err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		if !isValidRecordEventSource(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidRecordTonamelEventId(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !entity.IsValidRecordEventDate(req.RecordRequest.EventDate) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidRecordLength(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidTCGMeisterURL(req.RecordRequest.TCGMeisterURL) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidRecordRegulation(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !validateTagIds(req.TagIds) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		helper.SetRecordCreateRequest(ctx, req)
	}
}

func RecordUpdateMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		// private_flg を省いた要求は非公開として扱う。bool の既定値(false)のままだと公開になり、
		// 他人から GET /records/:id でメモ・TCG マイスターの URL ごと読まれる。JSON に無いキーは
		// ShouldBindJSON が上書きしないので、先に入れた true が残る。webapp は常に値を送る。
		req := dto.RecordUpdateRequest{RecordRequest: dto.RecordRequest{PrivateFlg: true}}
		if err := ctx.ShouldBindJSON(&req); err != nil {
			apierror.ErrBadRequest.JSON(ctx, err)
			return
		}

		if !isValidRecordEventSource(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidRecordTonamelEventId(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !entity.IsValidRecordEventDate(req.RecordRequest.EventDate) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidRecordLength(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidTCGMeisterURL(req.RecordRequest.TCGMeisterURL) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !isValidRecordRegulation(req.RecordRequest) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		if !validateTagIds(req.TagIds) {
			apierror.ErrBadRequest.JSON(ctx)
			return
		}

		helper.SetRecordUpdateRequest(ctx, req)
	}
}

// isValidRecordTonamelEventId は Tonamel 記録の大会IDが形式どおりかを確認する。
// 未指定(他のイベント種別)は対象外。形式の根拠は entity.IsValidTonamelEventId を参照。
func isValidRecordTonamelEventId(req dto.RecordRequest) bool {
	if req.TonamelEventId == "" {
		return true
	}

	return entity.IsValidTonamelEventId(req.TonamelEventId)
}

/*
記録の紐づくイベントは以下の4種類のうち、ちょうど1つだけ指定されている必要がある。
2つ以上指定されている場合も、1つも指定されていない場合も bad request とする。
  - 公式イベント   : OfficialEventId
  - Tonamel       : TonamelEventId
  - フレンド対戦   : FriendId
  - 自由形式       : UnofficialEventId
*/
func isValidRecordEventSource(req dto.RecordRequest) bool {
	// 整合ルールは domain 層の単一関数に集約している
	// (usecase 層でも同じ関数を使い、検証の二重実装による乖離を防ぐ)
	return entity.IsValidRecordEventSource(entity.RecordEventSource{
		OfficialEventId:   req.OfficialEventId,
		TonamelEventId:    req.TonamelEventId,
		FriendId:          req.FriendId,
		UnofficialEventId: req.UnofficialEventId,
	})
}

// isValidRecordRegulation はレギュレーションが regulations に存在するIDかを確認する。
// 未指定(0)は許容し、usecase 層で既定のスタンダードへ寄せる
// (regulation_id を送らない旧クライアントからの記録作成を弾かないため)。
func isValidRecordRegulation(req dto.RecordRequest) bool {
	return entity.IsValidRegulationId(entity.NormalizeRegulationId(req.RegulationId))
}

// isValidRecordLength は自由入力欄と参照先IDが上限内に収まっているかを確認する。
// memo と tcg_meister_url はDB上TEXTで上限が無いため、ここで歯止めをかける。
// 参照先ID(friend_id / unofficial_event_id / deck_id / deck_code_id)は列幅(VARCHAR)を
// 超えると保存時にDBエラー(500)になるため、入口で 400 にする。
func isValidRecordLength(req dto.RecordRequest) bool {
	if exceedsLength(req.Memo, MaxMemoLength) {
		return false
	}

	if exceedsLength(req.TCGMeisterURL, MaxURLLength) {
		return false
	}

	if !isValidOptionalId(req.FriendId, MaxUserIdLength) ||
		!isValidOptionalId(req.UnofficialEventId, MaxEntityIdLength) ||
		!isValidOptionalId(req.DeckId, MaxEntityIdLength) ||
		!isValidOptionalId(req.DeckCodeId, MaxEntityIdLength) {
		return false
	}

	return true
}

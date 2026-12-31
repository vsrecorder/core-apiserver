package helper

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

const (
	DefaultLimit           = 10
	DefaultOffset          = 0
	DefaultOfficialEventId = 0
	DefaultTypeId          = 0
	DefaultLeagueType      = 0
	DefaultEventType       = ""
	DefaultArchived        = false
	DefaultAllTime         = false
	// DefaultExcludeDefaultMatches は「不戦勝/不戦敗も集計に含める」を表す。
	// 未指定を「絞り込まない」とするのは他の絞り込みパラメータ(regulation_id など)と
	// 同じ流儀で、表示上どちらを既定にするかは呼び出し側(webapp)が決める。
	// webapp のトレーナー情報パネルは既定で外す側にしてあり、そのため常に明示して送ってくる。
	DefaultExcludeDefaultMatches = false
	// DefaultRegulationId は「レギュレーションで絞り込まない」を表す。
	DefaultRegulationId = 0
	// MaxKeywordLength は店舗検索のキーワードの最大長。
	// 一致対象の shops.name / shops.address がどちらも VARCHAR(255) のため。
	MaxKeywordLength = 255

	// MaxRecordIds は GET /matches/summary で一度に集計できる記録の数。
	// webappの記録一覧は1ページ10件のため十分な余裕があり、上限を設けないと
	// IN句が無制限に伸びて1リクエストでDBを重く走らせられてしまう。
	MaxRecordIds = 50

	// MaxLimit は一覧系APIの limit クエリの上限。これを超える指定は上限に丸める。
	//
	// 上限が無いと、未認証でも叩ける公開一覧(GET /records など)に巨大な limit を渡す
	// だけで全件をメモリに載せさせられる。APIサーバのコンテナはメモリ上限を低く
	// 抑えてある(docker-compose.yml の mem_limit)ため、これだけで OOM で落とせてしまう。
	// webapp が使う最大は 100(相手デッキの入力候補の取得)なので、それを上限にする。
	MaxLimit = 100

	DateLayout = time.DateOnly
)

func ParseQueryLimit(ctx *gin.Context) (int, error) {
	query := GetQueryLimit(ctx)

	if query == "" {
		return DefaultLimit, nil
	}

	limit, err := strconv.Atoi(query)

	if err != nil { // 取得したクエリパラメータが数値か否か
		return -1, err
	} else if limit <= 0 {
		return DefaultLimit, nil
	}

	// 超過はエラーにせず上限へ丸める(0以下を既定値へ寄せるのと同じ扱い)。
	if limit > MaxLimit {
		return MaxLimit, nil
	}

	return limit, nil
}

// ParseQueryRegulationId はレギュレーション区分(スタンダード/エクストラ/殿堂)での
// 絞り込みを解析する。未指定は 0(絞り込みなし)。
//
// 数値でない値・未知のIDもエラーにせず 0 として扱う。この regulation_id は以前は
// スタンダードレギュレーションのID(『H・I・J』などの文字列)を渡すクエリだったため、
// 更新前の webapp から文字列が飛んできても 400 にせず、絞り込み無しで応答する。
func ParseQueryRegulationId(ctx *gin.Context) uint {
	query := GetQueryRegulationId(ctx)

	if query == "" {
		return DefaultRegulationId
	}

	regulationId, err := strconv.Atoi(query)
	if err != nil || regulationId < 0 {
		return DefaultRegulationId
	}

	if !entity.IsValidRegulationId(uint(regulationId)) {
		return DefaultRegulationId
	}

	return uint(regulationId)
}

func ParseQueryOffset(ctx *gin.Context) (int, error) {
	query := GetQueryOffset(ctx)

	if query == "" {
		return DefaultOffset, nil
	}

	offset, err := strconv.Atoi(query)

	if err != nil { // 取得したクエリパラメータが数値か否か
		return -1, err
	} else if offset <= 0 {
		return DefaultOffset, nil
	}

	return offset, nil
}

// ParseQuerySingleCursor は単一 time.Time カーソル（base64(RFC3339)）を解析して返す。
// deck など event_date を持たないエンティティで使用する。
func ParseQuerySingleCursor(ctx *gin.Context) (time.Time, error) {
	query := GetQueryCursor(ctx)

	if query == "" {
		return time.Time{}, nil
	}

	decodedQuery, err := base64.StdEncoding.DecodeString(query)
	if err != nil {
		return time.Time{}, err
	}

	t, err := time.Parse(time.RFC3339, string(decodedQuery))
	if err != nil {
		return time.Time{}, err
	}

	return t, nil
}

// deckSortCursorJSON は、並びを指定したデッキの一覧のカーソルの中身(presenter の encodeDeckSortCursor と対)。
type deckSortCursorJSON struct {
	Sort      string `json:"sort"`
	Value     string `json:"value"`
	CreatedAt string `json:"created_at"`
}

/*
 * ParseQueryDeckSortCursor は、並び(sort)を指定したデッキの一覧のカーソル(JSON の base64)を読む。
 * カーソルが空なら nil(先頭から)。
 *
 * 次のカーソルはエラーにする(呼び出し側は 400 を返す)。黙って先頭から返すと、続きを取ったつもりの
 * 呼び出し側が同じページを繰り返し受け取る。
 *   - 別の並びで作ったカーソル(並びを変えたら先頭から取り直すこと)
 *   - 値がその並びの形でない(recent は日付か空文字、matches は 0 以上の整数)
 */
func ParseQueryDeckSortCursor(ctx *gin.Context, sort string) (*entity.DeckListSortCursor, error) {
	query := GetQueryCursor(ctx)

	if query == "" {
		return nil, nil
	}

	decodedQuery, err := base64.StdEncoding.DecodeString(query)
	if err != nil {
		return nil, err
	}

	var c deckSortCursorJSON
	if err := json.Unmarshal(decodedQuery, &c); err != nil {
		return nil, err
	}

	if c.Sort != sort {
		return nil, errors.New("cursor is for another sort")
	}

	switch sort {
	case entity.DeckListSortRecent:
		if c.Value != "" {
			if _, err := time.Parse(time.DateOnly, c.Value); err != nil {
				return nil, err
			}
		}
	case entity.DeckListSortMatches:
		if count, err := strconv.Atoi(c.Value); err != nil || count < 0 {
			return nil, errors.New("invalid cursor value")
		}
	default:
		return nil, errors.New("invalid sort")
	}

	createdAt, err := time.Parse(time.RFC3339Nano, c.CreatedAt)
	if err != nil {
		return nil, err
	}

	return &entity.DeckListSortCursor{Value: c.Value, CreatedAt: createdAt}, nil
}

type cursorJSON struct {
	EventDate string `json:"event_date"`
	CreatedAt string `json:"created_at"`
}

// ParseQueryCursor はコンポジットカーソル（JSON の base64 エンコード）を
// event_date カーソルと created_at カーソルに分解して返す。
// カーソルが空の場合は両方ゼロ値を返す。
func ParseQueryCursor(ctx *gin.Context) (time.Time, time.Time, error) {
	query := GetQueryCursor(ctx)

	if query == "" {
		return time.Time{}, time.Time{}, nil
	}

	decodedQuery, err := base64.StdEncoding.DecodeString(query)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}

	var c cursorJSON
	if err := json.Unmarshal(decodedQuery, &c); err != nil {
		return time.Time{}, time.Time{}, err
	}

	if c.EventDate == "" || c.CreatedAt == "" {
		return time.Time{}, time.Time{}, errors.New("invalid cursor format")
	}

	cursorEventDate, err := time.Parse(time.RFC3339, c.EventDate)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}

	cursorCreatedAt, err := time.Parse(time.RFC3339, c.CreatedAt)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}

	return cursorEventDate, cursorCreatedAt, nil
}

func ParseQueryDate(ctx *gin.Context) (date time.Time, err error) {
	query := GetQueryDate(ctx)

	if query == "" {
		date = time.Time{}
	} else {
		date, err = time.Parse(DateLayout, query)

		if err != nil {
			return time.Time{}, err
		}

		date = time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.Local)
	}

	return date, nil
}

func ParseQueryFromDate(ctx *gin.Context) (fromDate time.Time, err error) {
	query := GetQueryFromDate(ctx)

	if query == "" {
		fromDate = time.Time{}
	} else {
		fromDate, err = time.Parse(DateLayout, query)

		if err != nil {
			return time.Time{}, err
		}

		fromDate = time.Date(fromDate.Year(), fromDate.Month(), fromDate.Day(), 0, 0, 0, 0, time.Local)
	}

	return fromDate, nil
}

func ParseQueryToDate(ctx *gin.Context) (toDate time.Time, err error) {
	query := GetQueryToDate(ctx)

	if query == "" {
		toDate = time.Time{}
	} else {
		toDate, err = time.Parse(DateLayout, query)

		if err != nil {
			return time.Time{}, err
		}

		toDate = time.Date(toDate.Year(), toDate.Month(), toDate.Day(), 0, 0, 0, 0, time.Local)
	}

	return toDate, nil
}

func ParseQueryStartDate(ctx *gin.Context) (startDate time.Time, err error) {
	query := GetQueryStartDate(ctx)

	if query == "" {
		now := time.Now()
		startDate = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	} else {
		startDate, err = time.Parse(DateLayout, query)

		if err != nil {
			return time.Time{}, err
		}

		startDate = time.Date(startDate.Year(), startDate.Month(), startDate.Day(), 0, 0, 0, 0, time.Local)
	}

	return startDate, nil
}

func ParseQueryEndDate(ctx *gin.Context) (endDate time.Time, err error) {
	query := GetQueryEndDate(ctx)

	if query == "" {
		now := time.Now()
		endDate = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	} else {
		endDate, err = time.Parse(DateLayout, query)

		if err != nil {
			return time.Time{}, err
		}

		endDate = time.Date(endDate.Year(), endDate.Month(), endDate.Day(), 0, 0, 0, 0, time.Local)
	}

	return endDate, nil
}

func ParseQueryOfficialEventId(ctx *gin.Context) (uint, error) {
	query := GetQueryOfficialEventId(ctx)

	if query == "" {
		return DefaultOfficialEventId, nil
	}

	officialEventId, err := strconv.Atoi(query)

	if err != nil { // 取得したクエリパラメータが数値か否か
		return DefaultOfficialEventId, err
	} else if officialEventId < 0 {
		return uint(officialEventId), errors.New("bad query parameter")
	}

	return uint(officialEventId), nil
}

// ParseQueryOfficialEventIds は、カンマ区切りのイベントID(official_event_ids=1170115,1170116)を読む。
// クエリが無いときは nil を返す。同じIDが重なっていたら1つにまとめ、最初に出てきた順に並べる。
// 空の要素(1,,2・末尾のカンマ)、数値でないもの、0 は不正として扱う。件数の上限は呼び出す側で見る。
func ParseQueryOfficialEventIds(ctx *gin.Context) ([]uint, error) {
	query := GetQueryOfficialEventIds(ctx)

	if query == "" {
		return nil, nil
	}

	parts := strings.Split(query, ",")
	ids := make([]uint, 0, len(parts))
	seen := make(map[uint]struct{}, len(parts))

	for _, part := range parts {
		// 公式のイベントIDは 7 桁ほど。uint に収まる 32 ビットの範囲だけを受け付ける
		id, err := strconv.ParseUint(part, 10, 32)
		if err != nil {
			return nil, err
		}

		if id == 0 {
			return nil, errors.New("bad query parameter")
		}

		if _, ok := seen[uint(id)]; ok {
			continue
		}

		seen[uint(id)] = struct{}{}
		ids = append(ids, uint(id))
	}

	return ids, nil
}

func ParseQueryTypeId(ctx *gin.Context) (uint, error) {
	query := GetQueryTypeId(ctx)

	if query == "" {
		return DefaultTypeId, nil
	}

	typeId, err := strconv.Atoi(query)

	if err != nil { // 取得したクエリパラメータが数値か否か
		return 0, err
	} else if typeId <= 0 {
		return uint(DefaultTypeId), nil
	} else if typeId == 5 || typeId >= 8 { // 大型大会(typeId: 1) / シティ(typeId: 2) / トレリ(typeId: 3) / ジムイベント(typeId: 4) / オーガナイザーイベント(typeId: 6) / その他(typeId: 7)以外の場合
		return uint(DefaultTypeId), errors.New("bad query parameter")
	}

	return uint(typeId), nil
}

func ParseQueryLeagueType(ctx *gin.Context) (uint, error) {
	query := GetQueryLeagueType(ctx)

	if query == "" {
		return DefaultLeagueType, nil
	}

	leagueType, err := strconv.Atoi(query)

	if err != nil { // 取得したクエリパラメータが数値か否か
		return 0, err
	} else if leagueType <= 0 {
		return uint(DefaultLeagueType), nil
	} else if leagueType >= 5 { // オープン(leagueType: 1) / ジュニア(leagueType: 2) / シニア(leagueType: 3) / マスター(leagueType: 4) 以外の場合
		return uint(DefaultLeagueType), errors.New("bad query parameter")
	}

	return uint(leagueType), nil
}

func ParseQueryEventType(ctx *gin.Context) (string, error) {
	query := GetQueryEventType(ctx)

	if query == "" {
		return DefaultEventType, nil
	}

	switch query {
	case "official":
		return "official", nil
	case "tonamel":
		return "tonamel", nil
	case "unofficial":
		return "unofficial", nil
	default:
		return DefaultEventType, nil
	}
}

// ParseQueryTagPresetCategory は GET /tags/presets の category クエリを解釈する。
// 未定義の値は空文字(群で絞らない=全プリセット)へ丸める(ParseQueryEventType と同じ方針)。
func ParseQueryTagPresetCategory(ctx *gin.Context) string {
	query := GetQueryTagPresetCategory(ctx)

	if !entity.IsValidTagPresetCategory(query) {
		return ""
	}

	return query
}

func ParseQueryArchive(ctx *gin.Context) (bool, error) {
	query := GetQueryArchived(ctx)

	if query == "" {
		return DefaultArchived, nil
	}

	ret, err := strconv.ParseBool(query)

	if err != nil {
		return DefaultArchived, err
	}

	return ret, nil
}

func ParseQueryAllTime(ctx *gin.Context) (bool, error) {
	query := GetQueryAllTime(ctx)

	if query == "" {
		return DefaultAllTime, nil
	}

	ret, err := strconv.ParseBool(query)

	if err != nil {
		return DefaultAllTime, err
	}

	return ret, nil
}

func ParseQueryExcludeDefaultMatches(ctx *gin.Context) (bool, error) {
	query := GetQueryExcludeDefaultMatches(ctx)

	if query == "" {
		return DefaultExcludeDefaultMatches, nil
	}

	ret, err := strconv.ParseBool(query)

	if err != nil {
		return DefaultExcludeDefaultMatches, err
	}

	return ret, nil
}

// ParseQueryWithMatchResults は with_match_results を真偽値として読む。未指定は false(含めない)。
func ParseQueryWithMatchResults(ctx *gin.Context) (bool, error) {
	query := GetQueryWithMatchResults(ctx)

	if query == "" {
		return false, nil
	}

	return strconv.ParseBool(query)
}

func ParseQueryYearMonth(ctx *gin.Context) (string, error) {
	query := GetQueryYearMonth(ctx)

	if query == "" {
		return "", nil
	}

	// 形式 YYYY-MM のバリデーション
	_, err := time.Parse("2006-01", query)
	if err != nil {
		return "", err
	}

	return query, nil
}

// ParseQueryYear は year(暦年。1月1日〜12月31日)を YYYY として読む。未指定は空文字。
//
// season も YYYY だが、あちらはチャンピオンシップシリーズ(秋始まり)の識別子で、暦年ではない。
func ParseQueryYear(ctx *gin.Context) (string, error) {
	query := GetQueryYear(ctx)

	if query == "" {
		return "", nil
	}

	// 形式 YYYY のバリデーション。Go は 0000 年も読めるが、PostgreSQL の DATE は 0 年を持たず、
	// 比べる段で 500 になるので、ここで弾く
	t, err := time.Parse("2006", query)
	if err != nil {
		return "", err
	}
	if t.Year() < 1 {
		return "", errors.New("year is out of range")
	}

	return query, nil
}

func ParseQuerySeason(ctx *gin.Context) (string, error) {
	query := GetQuerySeason(ctx)

	if query == "" {
		return "", nil
	}

	// 形式 YYYY のバリデーション
	_, err := time.Parse("2006", query)
	if err != nil {
		return "", err
	}

	return query, nil
}

func ParseQueryWeek(ctx *gin.Context) (string, error) {
	query := GetQueryWeek(ctx)

	if query == "" {
		return "", nil
	}

	// 形式 YYYY-MM-DD のバリデーション
	_, err := time.Parse("2006-01-02", query)
	if err != nil {
		return "", err
	}

	return query, nil
}

// ParseQueryDeckUsageGrouping は週次デッキ使用率の集計単位を解析する。
//
// 未指定は既定の exact（スプライトの組み合わせ一致）として扱う。未知の値は 400 にする
// （タイプミスを黙って既定へ寄せると、まとめたつもりの数字を見て環境を読み違えるため）。
func ParseQueryDeckUsageGrouping(ctx *gin.Context) (entity.DeckUsageGrouping, error) {
	query := GetQueryGrouping(ctx)

	if query == "" {
		return entity.DeckUsageGroupingExact, nil
	}

	grouping := entity.DeckUsageGrouping(query)
	if !grouping.IsValid() {
		return "", errors.New("bad query parameter")
	}

	return grouping, nil
}

// ParseQueryKeyword は店舗検索のキーワードを解析する。
//
// 前後の空白は落とし、長すぎる入力は弾く(部分一致の対象は店舗名と住所で、
// どちらも VARCHAR(255) のため、それを超える長さは一致しようがない)。
func ParseQueryKeyword(ctx *gin.Context) (string, error) {
	keyword := strings.TrimSpace(GetQueryKeyword(ctx))

	if len(keyword) > MaxKeywordLength {
		return "", errors.New("bad query parameter")
	}

	return keyword, nil
}

// ParseParamShopId はパスの :shop_id を解析する。
func ParseParamShopId(ctx *gin.Context) (uint, error) {
	shopId, err := strconv.Atoi(GetParamShopId(ctx))

	if err != nil {
		return 0, err
	} else if shopId <= 0 {
		return 0, errors.New("bad path parameter")
	}

	return uint(shopId), nil
}

// ParseQueryLimitOptional は limit を解析する。未指定のときは 0 を返し、
// 既定値の決定を呼び出し側(usecase)へ委ねる。
//
// ParseQueryLimit は未指定を一覧向けの DefaultLimit(10) で埋めるため、
// 既定件数がそれと異なるAPI(店舗検索など)ではこちらを使う。
func ParseQueryLimitOptional(ctx *gin.Context) (int, error) {
	query := GetQueryLimit(ctx)

	if query == "" {
		return 0, nil
	}

	limit, err := strconv.Atoi(query)

	if err != nil { // 取得したクエリパラメータが数値か否か
		return 0, err
	} else if limit < 0 {
		return 0, errors.New("bad query parameter")
	}

	return limit, nil
}

// ParseQueryRecordIds は record_ids クエリ(カンマ区切り)を解析する。
//
// 未指定・空は空スライスを返す(集計対象が無いだけでエラーではない)。
// 空要素と重複は取り除き、残った件数が MaxRecordIds を超える場合だけエラーを返す。
// 重複を除いてから数えるのは、実際にDBへ渡すIN句の長さが歯止めの対象のため。
func ParseQueryRecordIds(ctx *gin.Context) ([]string, error) {
	query := GetQueryRecordIds(ctx)

	if query == "" {
		return []string{}, nil
	}

	rawIds := strings.Split(query, ",")

	seen := make(map[string]struct{}, len(rawIds))
	recordIds := make([]string, 0, len(rawIds))

	for _, rawId := range rawIds {
		recordId := strings.TrimSpace(rawId)

		if recordId == "" {
			continue
		}

		if _, ok := seen[recordId]; ok {
			continue
		}

		seen[recordId] = struct{}{}
		recordIds = append(recordIds, recordId)
	}

	if len(recordIds) > MaxRecordIds {
		return nil, errors.New("bad query parameter")
	}

	return recordIds, nil
}

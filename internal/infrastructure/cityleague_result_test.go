package infrastructure

import (
	"context"
	"database/sql/driver"
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

func setup4CityleagueResultInfrastructure() (repository.CityleagueResultInterface, sqlmock.Sqlmock, error) {
	mockDB, mock, err := sqlmock.New()
	if err != nil {
		return nil, nil, err
	}

	db, err := gorm.Open(
		postgres.New(postgres.Config{
			Conn: mockDB,
		}),
		&gorm.Config{},
	)
	if err != nil {
		return nil, nil, err
	}

	return NewCityleagueResult(db), mock, nil
}

func TestCityleagueResultInfrastructure(t *testing.T) {
	for scenario, fn := range map[string]func(
		t *testing.T,
	){
		"FindEvents":                          test_CityleagueResultInfrastructure_FindEvents,
		"FindEventsWithLeagueType":            test_CityleagueResultInfrastructure_FindEventsWithLeagueType,
		"FindEventsWithTerm":                  test_CityleagueResultInfrastructure_FindEventsWithTerm,
		"FindEventsReturnsEmptySlice":         test_CityleagueResultInfrastructure_FindEventsReturnsEmptySlice,
		"FindWinners":                         test_CityleagueResultInfrastructure_FindWinners,
		"FindWinnersWithLeagueType":           test_CityleagueResultInfrastructure_FindWinnersWithLeagueType,
		"FindWinnersReturnsEmptySlice":        test_CityleagueResultInfrastructure_FindWinnersReturnsEmptySlice,
		"FindWinnersByOfficialEventIds":       test_CityleagueResultInfrastructure_FindWinnersByOfficialEventIds,
		"FindWinnersByOfficialEventIdsEmpty":  test_CityleagueResultInfrastructure_FindWinnersByOfficialEventIdsEmpty,
		"FindShops":                           test_CityleagueResultInfrastructure_FindShops,
		"FindShopsReturnsEmptySlice":          test_CityleagueResultInfrastructure_FindShopsReturnsEmptySlice,
		"FindShopEvents":                      test_CityleagueResultInfrastructure_FindShopEvents,
		"FindShopEventsNotFound":              test_CityleagueResultInfrastructure_FindShopEventsNotFound,
		"FindByPlayerId":                      test_CityleagueResultInfrastructure_FindByPlayerId,
		"FindByPlayerIdWithoutTerm":           test_CityleagueResultInfrastructure_FindByPlayerIdWithoutTerm,
		"FindByPlayerIdReturnsEmptySlice":     test_CityleagueResultInfrastructure_FindByPlayerIdReturnsEmptySlice,
		"FindByPlayerIdWithNullOfficialEvent": test_CityleagueResultInfrastructure_FindByPlayerIdWithNullOfficialEvent,
	} {
		t.Run(scenario, func(t *testing.T) {
			fn(t)
		})
	}
}

const cityleagueResultWinnersSelect = `SELECT cityleague_results.official_event_id AS official_event_id,cityleague_results.cityleague_schedule_id AS cityleague_schedule_id,COALESCE(players.name, '') AS player_name,cityleague_results.deck_code AS deck_code FROM "cityleague_results" LEFT JOIN players ON players.id = cityleague_results.player_id WHERE cityleague_results.rank = $1 AND (cityleague_results.event_date >= $2 AND cityleague_results.event_date <= $3)`

const cityleagueResultWinnersOrder = ` ORDER BY cityleague_results.event_date DESC, cityleague_results.official_event_id ASC, cityleague_results.player_id ASC`

// 期間内の1位の行を、players の名前と合わせて返す。
func test_CityleagueResultInfrastructure_FindWinners(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	fromDate, err := time.Parse(time.RFC3339, "2026-12-05T00:00:00Z")
	require.NoError(t, err)
	toDate, err := time.Parse(time.RFC3339, "2027-01-17T00:00:00Z")
	require.NoError(t, err)

	rows := sqlmock.NewRows([]string{"official_event_id", "cityleague_schedule_id", "player_name", "deck_code"}).
		AddRow(uint(1170115), "2027s2", "ソラ", "kVVFvV-Vn0Idc-fvvFwk").
		// players に行が無いプレイヤーは、名前が空文字で返る
		AddRow(uint(1170116), "2027s2", "", "QnQgLn-2nEdSg-nHLQnL")

	mock.ExpectQuery(regexp.QuoteMeta(
		cityleagueResultWinnersSelect+cityleagueResultWinnersOrder,
	)).WithArgs(1, fromDate, toDate).WillReturnRows(rows)

	ret, err := r.FindWinners(context.Background(), 0, fromDate, toDate)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.Len(t, ret, 2)
	require.Equal(t, uint(1170115), ret[0].OfficialEventId)
	require.Equal(t, "2027s2", ret[0].CityleagueScheduleId)
	require.Equal(t, "ソラ", ret[0].PlayerName)
	require.Equal(t, "kVVFvV-Vn0Idc-fvvFwk", ret[0].DeckCode)
	require.Equal(t, uint(1170116), ret[1].OfficialEventId)
	require.Equal(t, "", ret[1].PlayerName)
}

// leagueType が指定された場合、league_type でも絞り込む。
func test_CityleagueResultInfrastructure_FindWinnersWithLeagueType(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	fromDate, err := time.Parse(time.RFC3339, "2026-12-05T00:00:00Z")
	require.NoError(t, err)
	toDate, err := time.Parse(time.RFC3339, "2027-01-17T00:00:00Z")
	require.NoError(t, err)

	rows := sqlmock.NewRows([]string{"official_event_id", "cityleague_schedule_id", "player_name", "deck_code"}).
		AddRow(uint(1170115), "2027s2", "ソラ", "kVVFvV-Vn0Idc-fvvFwk")

	mock.ExpectQuery(regexp.QuoteMeta(
		cityleagueResultWinnersSelect+` AND cityleague_results.league_type = $4`+cityleagueResultWinnersOrder,
	)).WithArgs(1, fromDate, toDate, uint(1)).WillReturnRows(rows)

	ret, err := r.FindWinners(context.Background(), 1, fromDate, toDate)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.Len(t, ret, 1)
	require.Equal(t, uint(1170115), ret[0].OfficialEventId)
}

// 該当が無い場合は、エラーではなく空のスライスを返す。
func test_CityleagueResultInfrastructure_FindWinnersReturnsEmptySlice(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	fromDate, err := time.Parse(time.RFC3339, "2026-12-05T00:00:00Z")
	require.NoError(t, err)
	toDate, err := time.Parse(time.RFC3339, "2027-01-17T00:00:00Z")
	require.NoError(t, err)

	rows := sqlmock.NewRows([]string{"official_event_id", "cityleague_schedule_id", "player_name", "deck_code"})

	mock.ExpectQuery(regexp.QuoteMeta(
		cityleagueResultWinnersSelect+cityleagueResultWinnersOrder,
	)).WithArgs(1, fromDate, toDate).WillReturnRows(rows)

	ret, err := r.FindWinners(context.Background(), 0, fromDate, toDate)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.NotNil(t, ret)
	require.Empty(t, ret)
}

// イベントIDで引くときは、期間の代わりに official_event_id の IN で絞る(並びは FindWinners と同じ)。
func test_CityleagueResultInfrastructure_FindWinnersByOfficialEventIds(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	rows := sqlmock.NewRows([]string{"official_event_id", "cityleague_schedule_id", "player_name", "deck_code"}).
		AddRow(uint(1170115), "2027s2", "ソラ", "kVVFvV-Vn0Idc-fvvFwk").
		AddRow(uint(1170116), "2027s2", "", "QnQgLn-2nEdSg-nHLQnL")

	mock.ExpectQuery(regexp.QuoteMeta(
		`SELECT cityleague_results.official_event_id AS official_event_id,cityleague_results.cityleague_schedule_id AS cityleague_schedule_id,COALESCE(players.name, '') AS player_name,cityleague_results.deck_code AS deck_code FROM "cityleague_results" LEFT JOIN players ON players.id = cityleague_results.player_id WHERE cityleague_results.rank = $1 AND cityleague_results.official_event_id IN ($2,$3,$4)`+
			cityleagueResultWinnersOrder,
	)).WithArgs(1, uint(1170116), uint(1170115), uint(952760)).WillReturnRows(rows)

	ret, err := r.FindWinnersByOfficialEventIds(context.Background(), []uint{1170116, 1170115, 952760})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.Len(t, ret, 2)
	require.Equal(t, uint(1170115), ret[0].OfficialEventId)
	require.Equal(t, "2027s2", ret[0].CityleagueScheduleId)
	require.Equal(t, "ソラ", ret[0].PlayerName)
	require.Equal(t, "kVVFvV-Vn0Idc-fvvFwk", ret[0].DeckCode)
	require.Equal(t, "", ret[1].PlayerName)
}

// イベントIDが空なら、DB に問い合わせずに空のスライスを返す(IN () は SQL として書けない)。
func test_CityleagueResultInfrastructure_FindWinnersByOfficialEventIdsEmpty(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	ret, err := r.FindWinnersByOfficialEventIds(context.Background(), nil)
	require.NoError(t, err)
	// 期待した問い合わせが1つも無いので、何か流れていればここで落ちる
	require.NoError(t, mock.ExpectationsWereMet())

	require.NotNil(t, ret)
	require.Empty(t, ret)
}

// leagueType が 0 かつ期間の指定が無い場合、絞り込み条件を付けずに全イベントを返す。
const cityleagueResultEventsSelect = `SELECT events.official_event_id, events.league_type, events.event_date, COALESCE(official_events.shop_name, '') AS shop_name, COALESCE(prefectures.name, '') AS prefecture_name FROM (SELECT official_event_id, league_type, event_date, ROW_NUMBER() OVER (PARTITION BY event_date, league_type ORDER BY MIN(created_at) DESC, official_event_id ASC) AS position FROM "cityleague_results"`

// venueArg は、会場を付ける件数のプレースホルダの番号(絞り込みの条件より後ろに来る)
func cityleagueResultEventsJoin(venueArg int) string {
	return fmt.Sprintf(` GROUP BY official_event_id, league_type, event_date) AS events LEFT JOIN official_events ON official_events.id = events.official_event_id AND events.position <= $%d LEFT JOIN shops ON shops.id = official_events.shop_id LEFT JOIN prefectures ON prefectures.id = shops.prefecture_id ORDER BY events.event_date DESC, events.league_type ASC, events.position ASC`, venueArg)
}

func test_CityleagueResultInfrastructure_FindEvents(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	eventDate, err := time.Parse(time.RFC3339, "2026-04-30T00:00:00Z")
	require.NoError(t, err)

	values := [][]driver.Value{
		{uint(952749), uint(1), eventDate, "GIRAFULL京都店", "京都府"},
		{uint(952750), uint(2), eventDate, "", ""},
	}

	rows := sqlmock.NewRows([]string{"official_event_id", "league_type", "event_date", "shop_name", "prefecture_name"})
	for _, value := range values {
		rows.AddRow(value...)
	}

	mock.ExpectQuery(regexp.QuoteMeta(
		cityleagueResultEventsSelect + cityleagueResultEventsJoin(1),
	)).WithArgs(2).WillReturnRows(rows)

	ret, err := r.FindEvents(context.Background(), 0, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.Len(t, ret, 2)
	require.Equal(t, uint(952749), ret[0].OfficialEventId)
	require.Equal(t, uint(1), ret[0].LeagueType)
	require.Equal(t, eventDate, ret[0].EventDate)
	require.Equal(t, "GIRAFULL京都店", ret[0].ShopName)
	require.Equal(t, "京都府", ret[0].PrefectureName)
	require.Equal(t, uint(952750), ret[1].OfficialEventId)
	require.Equal(t, uint(2), ret[1].LeagueType)
}

// leagueType が指定された場合、league_type で絞り込む。
func test_CityleagueResultInfrastructure_FindEventsWithLeagueType(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	eventDate, err := time.Parse(time.RFC3339, "2026-04-30T00:00:00Z")
	require.NoError(t, err)

	rows := sqlmock.NewRows([]string{"official_event_id", "league_type", "event_date", "shop_name", "prefecture_name"}).
		AddRow(uint(952749), uint(1), eventDate, "GIRAFULL京都店", "京都府")

	mock.ExpectQuery(regexp.QuoteMeta(
		cityleagueResultEventsSelect+` WHERE league_type = $1`+cityleagueResultEventsJoin(2),
	)).WithArgs(uint(1), 2).WillReturnRows(rows)

	ret, err := r.FindEvents(context.Background(), 1, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.Len(t, ret, 1)
	require.Equal(t, uint(952749), ret[0].OfficialEventId)
}

// fromDate と toDate が指定された場合、event_date で絞り込む。
func test_CityleagueResultInfrastructure_FindEventsWithTerm(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	fromDate, err := time.Parse(time.RFC3339, "2026-04-01T00:00:00Z")
	require.NoError(t, err)
	toDate, err := time.Parse(time.RFC3339, "2026-04-30T00:00:00Z")
	require.NoError(t, err)

	rows := sqlmock.NewRows([]string{"official_event_id", "league_type", "event_date", "shop_name", "prefecture_name"}).
		AddRow(uint(952749), uint(1), toDate, "GIRAFULL京都店", "京都府")

	mock.ExpectQuery(regexp.QuoteMeta(
		cityleagueResultEventsSelect+` WHERE event_date >= $1 AND event_date <= $2`+cityleagueResultEventsJoin(3),
	)).WithArgs(fromDate, toDate, 2).WillReturnRows(rows)

	ret, err := r.FindEvents(context.Background(), 0, fromDate, toDate)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.Len(t, ret, 1)
	require.Equal(t, uint(952749), ret[0].OfficialEventId)
}

// 該当が無い場合は、エラーではなく空のスライスを返す。
func test_CityleagueResultInfrastructure_FindEventsReturnsEmptySlice(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	rows := sqlmock.NewRows([]string{"official_event_id", "league_type", "event_date", "shop_name", "prefecture_name"})

	mock.ExpectQuery(regexp.QuoteMeta(
		cityleagueResultEventsSelect,
	)).WillReturnRows(rows)

	ret, err := r.FindEvents(context.Background(), 0, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.NotNil(t, ret)
	require.Empty(t, ret)
}

// FindByPlayerId が生成するSELECT句(official_events・shops・prefectures の結合込み)。
// テストごとに書き下すと差分が読みにくくなるため定数にまとめる。
const findByPlayerIdSelect = `SELECT cityleague_results.cityleague_schedule_id AS cityleague_schedule_id,` +
	`cityleague_results.official_event_id AS official_event_id,` +
	`cityleague_results.league_type AS league_type,` +
	`cityleague_results.event_date AS event_date,` +
	`cityleague_results.rank AS rank,` +
	`cityleague_results.point AS point,` +
	`cityleague_results.deck_code AS deck_code,` +
	`official_events.title AS event_title,` +
	`official_events.shop_name AS shop_name,` +
	`prefectures.name AS prefecture_name,` +
	`environments.title AS environment_title ` +
	`FROM "cityleague_results" ` +
	`LEFT JOIN official_events ON official_events.id = cityleague_results.official_event_id ` +
	`LEFT JOIN shops ON shops.id = official_events.shop_id ` +
	`LEFT JOIN prefectures ON prefectures.id = shops.prefecture_id ` +
	`LEFT JOIN official_event_environments AS oee ON oee.official_event_id = cityleague_results.official_event_id ` +
	`LEFT JOIN environments ON environments.id = COALESCE(oee.environment_id, (SELECT e.id FROM environments AS e WHERE e.from_date <= cityleague_results.event_date AND e.to_date >= cityleague_results.event_date)) `

const findByPlayerIdOrder = ` ORDER BY cityleague_results.event_date DESC, cityleague_results.rank ASC, cityleague_results.official_event_id ASC`

var findByPlayerIdColumns = []string{
	"cityleague_schedule_id",
	"official_event_id",
	"league_type",
	"event_date",
	"rank",
	"point",
	"deck_code",
	"event_title",
	"shop_name",
	"prefecture_name",
	"environment_title",
}

// 期間が指定された場合、event_date の半開区間 [fromDate, toDate) で絞り込む。
func test_CityleagueResultInfrastructure_FindByPlayerId(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	fromDate := time.Date(2025, 9, 1, 0, 0, 0, 0, time.Local)
	toDate := time.Date(2026, 9, 1, 0, 0, 0, 0, time.Local)
	eventDate := time.Date(2026, 6, 7, 0, 0, 0, 0, time.Local)

	values := [][]driver.Value{
		{"250607", uint(952749), uint(1), eventDate, uint(1), uint(15), "gnnHHn-Vg3aWc-LHNnHH", "シティリーグ2026 シーズン4", "ポケモンカードステーション・渋谷", "東京都", "ニンジャスピナー"},
		{"250607", uint(952750), uint(1), eventDate, uint(3), uint(12), "xxxYYY-ZZZzzz-AAAbbb", "シティリーグ2026 シーズン4", "ポケモンカードジム・札幌", "北海道", "ニンジャスピナー"},
	}

	rows := sqlmock.NewRows(findByPlayerIdColumns)
	for _, value := range values {
		rows.AddRow(value...)
	}

	mock.ExpectQuery(regexp.QuoteMeta(
		findByPlayerIdSelect+
			`WHERE cityleague_results.player_id = $1 AND cityleague_results.event_date >= $2 AND cityleague_results.event_date < $3`+
			findByPlayerIdOrder,
	)).WithArgs("1234567890", fromDate, toDate).WillReturnRows(rows)

	ret, err := r.FindByPlayerId(context.Background(), "1234567890", fromDate, toDate)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.Len(t, ret, 2)
	require.Equal(t, "250607", ret[0].CityleagueScheduleId)
	require.Equal(t, uint(952749), ret[0].OfficialEventId)
	require.Equal(t, uint(1), ret[0].LeagueType)
	require.Equal(t, eventDate, ret[0].EventDate)
	require.Equal(t, uint(1), ret[0].Rank)
	require.Equal(t, uint(15), ret[0].Point)
	require.Equal(t, "gnnHHn-Vg3aWc-LHNnHH", ret[0].DeckCode)
	require.Equal(t, "シティリーグ2026 シーズン4", ret[0].EventTitle)
	require.Equal(t, "ポケモンカードステーション・渋谷", ret[0].ShopName)
	require.Equal(t, "東京都", ret[0].PrefectureName)
	require.Equal(t, "ニンジャスピナー", ret[0].EnvironmentTitle)
	require.Equal(t, uint(3), ret[1].Rank)
}

// 期間がゼロ値の場合、event_date の条件を付けず全期間を対象にする。
func test_CityleagueResultInfrastructure_FindByPlayerIdWithoutTerm(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	eventDate := time.Date(2026, 6, 7, 0, 0, 0, 0, time.Local)

	rows := sqlmock.NewRows(findByPlayerIdColumns).
		AddRow("250607", uint(952749), uint(1), eventDate, uint(1), uint(15), "gnnHHn-Vg3aWc-LHNnHH", "シティリーグ2026 シーズン4", "ポケモンカードステーション・渋谷", "東京都", "ニンジャスピナー")

	mock.ExpectQuery(regexp.QuoteMeta(
		findByPlayerIdSelect + `WHERE cityleague_results.player_id = $1` + findByPlayerIdOrder,
	)).WithArgs("1234567890").WillReturnRows(rows)

	ret, err := r.FindByPlayerId(context.Background(), "1234567890", time.Time{}, time.Time{})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.Len(t, ret, 1)
}

// 入賞が無い場合は、エラーではなく空のスライスを返す
// (連携済みでまだ入賞していないユーザは正常系のため)。
func test_CityleagueResultInfrastructure_FindByPlayerIdReturnsEmptySlice(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	rows := sqlmock.NewRows(findByPlayerIdColumns)

	mock.ExpectQuery(regexp.QuoteMeta(findByPlayerIdSelect)).WillReturnRows(rows)

	ret, err := r.FindByPlayerId(context.Background(), "1234567890", time.Time{}, time.Time{})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.NotNil(t, ret)
	require.Empty(t, ret)
}

// official_events 側が引けない入賞でも、入賞そのものは落とさずに返す(LEFT JOIN)。
func test_CityleagueResultInfrastructure_FindByPlayerIdWithNullOfficialEvent(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	eventDate := time.Date(2026, 6, 7, 0, 0, 0, 0, time.Local)

	rows := sqlmock.NewRows(findByPlayerIdColumns).
		AddRow("250607", uint(952749), uint(1), eventDate, uint(1), uint(15), "gnnHHn-Vg3aWc-LHNnHH", nil, nil, nil, nil)

	mock.ExpectQuery(regexp.QuoteMeta(findByPlayerIdSelect)).WillReturnRows(rows)

	ret, err := r.FindByPlayerId(context.Background(), "1234567890", time.Time{}, time.Time{})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.Len(t, ret, 1)
	require.Equal(t, uint(952749), ret[0].OfficialEventId)
	require.Empty(t, ret[0].EventTitle)
	require.Empty(t, ret[0].ShopName)
	require.Empty(t, ret[0].PrefectureName)
	require.Empty(t, ret[0].EnvironmentTitle)
}

// 店舗の行の列。SQL の全文は実DBの統合テスト(TestIntegrationCityleagueResultShops)で確かめるので、
// ここでは問い合わせを見分けられる断片だけを見て、受け取ったあとの組み立て(埋め直し・並べ替え・重複の除去)を確かめる
var cityleagueResultShopColumns = []string{
	"shop_id", "shop_name", "prefecture_id", "prefecture_name", "address", "url",
	"event_shop_name", "event_address", "event_count", "first_date", "last_date",
}

const (
	cityleagueResultShopsQuery      = `shops.id AS shop_id, shops.name AS shop_name`
	cityleagueResultShopEventsQuery = `LEFT JOIN cityleague_results AS winners`
	cityleagueResultPrefecturesSQL  = `SELECT id, name FROM "prefectures" WHERE id > 0 ORDER BY id ASC`
)

// 店舗一覧から外れた店舗を埋め直したうえで、都道府県順(分からない店舗は最後)・件数の多い順・店舗ID順に並べる。
func test_CityleagueResultInfrastructure_FindShops(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	firstDate, err := time.Parse(time.RFC3339, "2022-10-13T00:00:00Z")
	require.NoError(t, err)
	lastDate, err := time.Parse(time.RFC3339, "2026-12-24T00:00:00Z")
	require.NoError(t, err)

	// SQL は並べ替えないので、わざと並びを崩して返す
	rows := sqlmock.NewRows(cityleagueResultShopColumns).
		AddRow(uint(9106), "", uint(0), "不明", "", "", "住所の変わった店", "オンライン開催", 1, firstDate, lastDate).
		AddRow(uint(9103), "カードショップ大阪", uint(27), "大阪府", "大阪市1-1", "", "カードショップ大阪", "大阪府大阪市1-1", 1, firstDate, lastDate).
		AddRow(uint(9105), "", uint(0), "不明", "", "", "閉じた店", "大阪府　堺市1-2-3", 2, firstDate, lastDate).
		AddRow(uint(9102), "カードショップ東京2", uint(13), "東京都", "", "", "カードショップ東京2", "東京都港区2-2", 1, firstDate, lastDate).
		AddRow(uint(9101), "カードショップ東京 新店", uint(13), "東京都", "千代田区1-1", "https://example.com/tokyo", "カードショップ東京 旧店", "東京都千代田区0-0", 3, firstDate, lastDate)

	mock.ExpectQuery(regexp.QuoteMeta(cityleagueResultShopsQuery)).WillReturnRows(rows)
	mock.ExpectQuery(regexp.QuoteMeta(cityleagueResultPrefecturesSQL)).WillReturnRows(
		sqlmock.NewRows([]string{"id", "name"}).AddRow(uint(13), "東京都").AddRow(uint(27), "大阪府"),
	)

	ret, err := r.FindShops(context.Background())
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.Len(t, ret, 5)

	ids := []uint{}
	for _, shop := range ret {
		ids = append(ids, shop.ShopId)
	}
	require.Equal(t, []uint{9101, 9102, 9105, 9103, 9106}, ids)

	require.Equal(t, "カードショップ東京 新店", ret[0].ShopName)
	require.Equal(t, "カードショップ東京 旧店", ret[0].EventShopName)
	// いちばん新しいイベントの住所は、店舗マスタの住所と食い違っていてもそのまま返す
	require.Equal(t, "東京都千代田区0-0", ret[0].EventAddress)
	require.True(t, ret[0].Listed)
	require.Equal(t, "千代田区1-1", ret[0].Address)
	require.Equal(t, "https://example.com/tokyo", ret[0].URL)
	require.Equal(t, 3, ret[0].EventCount)
	require.Equal(t, firstDate, ret[0].FirstDate)
	require.Equal(t, lastDate, ret[0].LastDate)

	// 店舗一覧から外れた店舗: 名前はイベントの表記、都道府県と住所はイベントの住所から
	require.Equal(t, "閉じた店", ret[2].ShopName)
	require.False(t, ret[2].Listed)
	require.Equal(t, uint(27), ret[2].PrefectureId)
	require.Equal(t, "大阪府", ret[2].PrefectureName)
	require.Equal(t, "堺市1-2-3", ret[2].Address)

	// イベントの住所が都道府県から始まらなければ、都道府県は 0 のまま
	require.Equal(t, "住所の変わった店", ret[4].ShopName)
	require.Equal(t, uint(0), ret[4].PrefectureId)
	require.Equal(t, "不明", ret[4].PrefectureName)
	require.Equal(t, "", ret[4].Address)
}

// 結果が1件も無ければ、エラーではなく空のスライスを返す(都道府県も引かない)。
func test_CityleagueResultInfrastructure_FindShopsReturnsEmptySlice(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	mock.ExpectQuery(regexp.QuoteMeta(cityleagueResultShopsQuery)).
		WillReturnRows(sqlmock.NewRows(cityleagueResultShopColumns))

	ret, err := r.FindShops(context.Background())
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.NotNil(t, ret)
	require.Empty(t, ret)
}

// 店舗と、そのイベントを優勝者つきで返す。同じイベントの1位が2行あっても、イベントは1行にする。
func test_CityleagueResultInfrastructure_FindShopEvents(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	firstDate, err := time.Parse(time.RFC3339, "2026-04-11T00:00:00Z")
	require.NoError(t, err)
	lastDate, err := time.Parse(time.RFC3339, "2026-12-12T00:00:00Z")
	require.NoError(t, err)

	// 店舗マスタに載っている店舗だけなら、都道府県は引かない
	mock.ExpectQuery(regexp.QuoteMeta(cityleagueResultShopsQuery)).WithArgs(uint(9101)).WillReturnRows(
		sqlmock.NewRows(cityleagueResultShopColumns).
			AddRow(uint(9101), "カードショップ東京", uint(13), "東京都", "千代田区1-1", "", "カードショップ東京", "東京都千代田区1-1", 3, firstDate, lastDate),
	)
	mock.ExpectQuery(regexp.QuoteMeta(cityleagueResultShopEventsQuery)).WithArgs(uint(9101), 1).WillReturnRows(
		sqlmock.NewRows([]string{"official_event_id", "cityleague_schedule_id", "league_type", "event_date", "player_name", "deck_code"}).
			// 1位の行が無いイベントは、優勝者が空で返る
			AddRow(uint(952802), "2026s4", uint(1), lastDate, "", "").
			AddRow(uint(952803), "2026s4", uint(3), lastDate, "ソラ", "QnQgLn-2nEdSg-nHLQnL").
			// 同じイベントの1位が2行(取り込みの不整合)。先頭の1人だけを使う
			AddRow(uint(952801), "2026s3", uint(1), firstDate, "アオ", "kVVFvV-Vn0Idc-fvvFwk").
			AddRow(uint(952801), "2026s3", uint(1), firstDate, "ミドリ", "gnNLgN-UMY2lR-nLgnNQ"),
	)

	shop, events, err := r.FindShopEvents(context.Background(), 9101)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	require.Equal(t, uint(9101), shop.ShopId)
	require.Equal(t, "カードショップ東京", shop.ShopName)
	require.True(t, shop.Listed)
	require.Equal(t, 3, shop.EventCount)

	require.Len(t, events, 3)
	require.Equal(t, uint(952802), events[0].OfficialEventId)
	require.Equal(t, "", events[0].PlayerName)
	require.Equal(t, "", events[0].DeckCode)
	require.Equal(t, uint(952803), events[1].OfficialEventId)
	require.Equal(t, uint(3), events[1].LeagueType)
	require.Equal(t, "ソラ", events[1].PlayerName)
	require.Equal(t, uint(952801), events[2].OfficialEventId)
	require.Equal(t, "2026s3", events[2].CityleagueScheduleId)
	require.Equal(t, firstDate, events[2].EventDate)
	require.Equal(t, "アオ", events[2].PlayerName)
	require.Equal(t, "kVVFvV-Vn0Idc-fvvFwk", events[2].DeckCode)
}

// 店舗が無い・結果のあるイベントが無いときは、イベントを引かずに見つからない扱いにする。
func test_CityleagueResultInfrastructure_FindShopEventsNotFound(t *testing.T) {
	r, mock, err := setup4CityleagueResultInfrastructure()
	require.NoError(t, err)

	mock.ExpectQuery(regexp.QuoteMeta(cityleagueResultShopsQuery)).WithArgs(uint(99999)).
		WillReturnRows(sqlmock.NewRows(cityleagueResultShopColumns))

	shop, events, err := r.FindShopEvents(context.Background(), 99999)
	require.ErrorIs(t, err, apperror.ErrRecordNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
	require.Nil(t, shop)
	require.Nil(t, events)
}

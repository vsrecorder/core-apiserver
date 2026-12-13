package presenter

import (
	"fmt"
	"math"
	"net/url"
	"time"
	"unicode/utf8"

	"github.com/vsrecorder/core-apiserver/internal/controller/dto"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/usecase"
)

/*
 * メモの切り方(上限の値と理由は entity/mcp_limit.go)。
 *
 * リポジトリは、メモを「上限 + 1 文字」までしか読まない。ここでは上限を超えていれば上限に切り、
 * 切ったことを memo_truncated で知らせる。加えて、1回の応答に入れるメモの合計が目安
 * (entity.McpMemoBudget)に達したら、残りのメモは先頭だけにする(mcpMemoBudget)。
 */

// mcpMemoBudget は、1回の応答に入れたメモの合計を数える。
type mcpMemoBudget struct {
	// remaining は、目安までの残り(文字数)。
	remaining int
}

func newMcpMemoBudget() *mcpMemoBudget {
	return &mcpMemoBudget{remaining: entity.McpMemoBudget}
}

// take は memo を maxLength 文字までに切って返す。メモの合計が目安に達していれば、さらに
// entity.McpOverBudgetMemoMaxLength 文字までに切る。2つ目の戻り値は、切ったかどうか。
func (b *mcpMemoBudget) take(memo string, maxLength int) (string, bool) {
	memo, truncated := truncateMcpMemo(memo, maxLength)

	length := utf8.RuneCountInString(memo)
	if length > b.remaining && length > entity.McpOverBudgetMemoMaxLength {
		memo, _ = truncateMcpMemo(memo, entity.McpOverBudgetMemoMaxLength)
		length = entity.McpOverBudgetMemoMaxLength
		truncated = true
	}

	b.remaining = max(b.remaining-length, 0)

	return memo, truncated
}

// limitMcpMatchMemos は、対戦のメモとゲームのメモを上限までに切る。
// どれかを切ったら、対戦の memo_truncated を立てる。
func limitMcpMatchMemos(match *dto.McpMatch, budget *mcpMemoBudget) {
	match.Memo, match.MemoTruncated = budget.take(match.Memo, entity.McpMatchMemoMaxLength)

	for _, game := range match.Games {
		var truncated bool
		game.Memo, truncated = budget.take(game.Memo, entity.McpMatchMemoMaxLength)
		match.MemoTruncated = match.MemoTruncated || truncated
	}
}

func newMcpRecord(record *entity.McpRecord) *dto.McpRecord {
	res := &dto.McpRecord{
		ID:                record.ID,
		EventDate:         record.EventDate,
		Regulation:        record.Regulation,
		ExcludedFromStats: record.IgnoreStatsFlg,
		Tags:              []string{},
		Memo:              record.Memo,
	}

	if len(record.Tags) > 0 {
		res.Tags = record.Tags
	}

	if event := record.Event; event != nil {
		res.Event = &dto.McpEvent{
			Type:     event.Type,
			Title:    event.Title,
			Category: event.Category,
			League:   event.League,
			Place:    event.Place,
		}
	}

	// デッキが削除済みなら ID も名前も空で届く(リポジトリが繋がない)。そのときは null にする。
	if record.DeckId != "" {
		res.Deck = &dto.McpDeck{
			ID:       record.DeckId,
			Name:     record.DeckName,
			DeckCode: record.DeckCode,
		}
	}

	if summary := record.Summary; summary != nil {
		res.Result = dto.McpResult{
			Matches: summary.Total,
			Wins:    summary.Wins,
			Losses:  summary.Losses,
			Draws:   summary.Draws,
		}
	}

	return res
}

// NewMcpListRecordsOutput は list_records の結果を作る。
// nextCursor は続きの位置を文字列にしたもの(続きが無ければ空文字)。
func NewMcpListRecordsOutput(
	records []*entity.McpRecord,
	nextCursor string,
) *dto.McpListRecordsOutput {
	ret := []*dto.McpRecord{}

	for _, record := range records {
		res := newMcpRecord(record)
		res.Memo, res.MemoTruncated = truncateMcpMemo(res.Memo, entity.McpRecordListMemoMaxLength)
		ret = append(ret, res)
	}

	return &dto.McpListRecordsOutput{
		Records:    ret,
		NextCursor: nextCursor,
	}
}

func newMcpGame(game *entity.Game, order int) *dto.McpGame {
	return &dto.McpGame{
		Order:                   order,
		WentFirst:               game.GoFirst,
		Won:                     game.WinningFlg,
		PrizeCardsTaken:         game.YourPrizeCards,
		OpponentPrizeCardsTaken: game.OpponentsPrizeCards,
		Memo:                    game.Memo,
	}
}

func newMcpMatch(match *entity.Match, order int, pokemonSpriteNames map[string]string) *dto.McpMatch {
	res := &dto.McpMatch{
		Order:           order,
		Result:          string(match.Result()),
		OpponentDeck:    match.OpponentsDeckInfo,
		OpponentPokemon: []string{},
		BestOfThree:     match.BO3Flg,
		TeamMatch:       match.GroupMatchFlg,
		Tags:            []string{},
		Memo:            match.Memo,
		Games:           []*dto.McpGame{},
		// 記録ごとの除外は呼び出し側で重ねる(この関数は記録を受け取らない)
		ExcludedFromStats: match.IgnoreStatsFlg,
	}

	// マスタに名前の無いスプライトは出さない(ID だけ渡しても AI には意味が伝わらない)。
	for _, sprite := range match.PokemonSprites {
		if name, ok := pokemonSpriteNames[sprite.ID]; ok && name != "" {
			res.OpponentPokemon = append(res.OpponentPokemon, name)
		}
	}

	switch {
	case match.FinalTournamentFlg:
		res.Stage = "final"
	case match.QualifyingRoundFlg:
		res.Stage = "qualifying"
	}

	switch {
	case match.DefaultVictoryFlg:
		res.DefaultResult = string(entity.MatchResultWin)
	case match.DefaultDefeatFlg:
		res.DefaultResult = string(entity.MatchResultLose)
	}

	// チームとしての勝敗を記録できるのは、チーム戦の BO1 だけ(entity.IsValidMatchResult)。
	// BO3 のチーム戦は勝敗を持たないので、「負け」と出さずに項目ごと省く。
	if match.GroupMatchFlg && !match.BO3Flg {
		res.TeamResult = string(entity.MatchResultLose)
		if match.GroupMatchVictoryFlg {
			res.TeamResult = string(entity.MatchResultWin)
		}
	}

	for _, tag := range match.Tags {
		res.Tags = append(res.Tags, tag.Name)
	}

	for i, game := range match.Games {
		res.Games = append(res.Games, newMcpGame(game, i+1))
	}

	return res
}

// NewMcpGetRecordOutput は get_record の結果を作る。
func NewMcpGetRecordOutput(
	detail *entity.McpRecordDetail,
) *dto.McpGetRecordOutput {
	budget := newMcpMemoBudget()

	record := newMcpRecord(detail.Record)
	record.Memo, record.MemoTruncated = budget.take(record.Memo, entity.McpRecordMemoMaxLength)

	matches := []*dto.McpMatch{}

	// 並び順は取得した順(リポジトリが position 順に返す)をそのまま 1 始まりの番号にする。
	// position の値そのものは並べ替えの内部表現で、欠番があり得るため外へ出さない。
	// 対戦が上限(entity.McpRecordMatchesMaxCount)を超える記録では、1戦目から上限までが入っている。
	for i, match := range detail.Matches {
		res := newMcpMatch(match, i+1, detail.PokemonSpriteNames)
		res.ExcludedFromStats = res.ExcludedFromStats || record.ExcludedFromStats
		limitMcpMatchMemos(res, budget)
		matches = append(matches, res)
	}

	return &dto.McpGetRecordOutput{
		McpRecord:        *record,
		Matches:          matches,
		MatchesTruncated: detail.MatchesTruncated,
	}
}

// NewMcpListMatchesOutput は list_matches の結果を作る。
// nextCursor は続きの位置を文字列にしたもの(続きが無ければ空文字)。
func NewMcpListMatchesOutput(
	list *entity.McpMatchList,
	nextCursor string,
) *dto.McpListMatchesOutput {
	budget := newMcpMemoBudget()
	ret := []*dto.McpMatchItem{}

	for _, hit := range list.Hits {
		record := newMcpRecord(hit.Record)

		item := &dto.McpMatchItem{
			RecordId:  record.ID,
			EventDate: record.EventDate,
			Event:     record.Event,
			Deck:      record.Deck,
			McpMatch:  *newMcpMatch(hit.Match, hit.Order, list.PokemonSpriteNames),
		}
		item.ExcludedFromStats = item.ExcludedFromStats || record.ExcludedFromStats

		// 対戦の検索はメモを読むためのものなので、ふつうの長さのメモは切らない
		// (本番の 2026-12-11 時点で、対戦のメモはいちばん長いもので 1,312 文字)。
		limitMcpMatchMemos(&item.McpMatch, budget)

		ret = append(ret, item)
	}

	return &dto.McpListMatchesOutput{
		Matches:    ret,
		NextCursor: nextCursor,
	}
}

// truncateMcpMemo は memo が maxLength 文字を超えていれば、先頭の maxLength 文字に切る。
// 文字の途中で切らないよう、バイトではなく文字(rune)で数える。
func truncateMcpMemo(memo string, maxLength int) (string, bool) {
	if utf8.RuneCountInString(memo) <= maxLength {
		return memo, false
	}

	return string([]rune(memo)[:maxLength]), true
}

// mcpRate は割合を小数第3位までに丸める(0.6666666666666666 のような値を AI に読ませない)。
func mcpRate(rate float64) float64 {
	return math.Round(rate*1000) / 1000
}

// newMcpStats は対戦の成績を作る。引き分けは「対戦の数 − 勝ち − 負け」。
// 集計のリポジトリはどれも、負けを「対戦の数 − 勝ち − 引き分け」で出している。
func newMcpStats(matches int, wins int, losses int, winRate float64) dto.McpStats {
	return dto.McpStats{
		Matches: matches,
		Wins:    wins,
		Losses:  losses,
		Draws:   matches - wins - losses,
		WinRate: mcpRate(winRate),
	}
}

// mcpNamesOrEmpty は nil を空の配列にする(JSON で null ではなく [] を返す)。
func mcpNamesOrEmpty(names []string) []string {
	if names == nil {
		return []string{}
	}

	return names
}

// mcpSpriteNames はスプライトの並びを名前の並びに直す。マスタに名前の無いものは落とす。
func mcpSpriteNames(sprites []*entity.PokemonSprite, names map[string]string) []string {
	ret := []string{}
	for _, sprite := range sprites {
		if name := names[sprite.ID]; name != "" {
			ret = append(ret, name)
		}
	}

	return ret
}

func newMcpDeckItem(deck *entity.McpDeck) *dto.McpDeckItem {
	return &dto.McpDeckItem{
		ID:        deck.ID,
		Name:      deck.Name,
		CreatedOn: deck.CreatedOn,
		Archived:  deck.Archived,
		DeckCode:  deck.LatestDeckCode,
		Pokemon:   mcpNamesOrEmpty(deck.PokemonNames),
		Tags:      mcpNamesOrEmpty(deck.Tags),
	}
}

// NewMcpListDecksOutput は list_decks の結果を作る。
func NewMcpListDecksOutput(
	decks []*entity.McpDeck,
	nextCursor string,
) *dto.McpListDecksOutput {
	ret := []*dto.McpDeckItem{}

	for _, deck := range decks {
		ret = append(ret, newMcpDeckItem(deck))
	}

	return &dto.McpListDecksOutput{
		Decks:      ret,
		NextCursor: nextCursor,
	}
}

// mcpOfficialDeckUrlFormat は公式サイトのデッキページ(デッキコードの確認のページ)。
const mcpOfficialDeckUrlFormat = "https://www.pokemon-card.com/deck/confirm.html/deckID/%s/"

// McpOfficialDeckUrl は、デッキコードの公式サイトのデッキページの URL。
func McpOfficialDeckUrl(deckCode string) string {
	return fmt.Sprintf(mcpOfficialDeckUrlFormat, url.PathEscape(deckCode))
}

// NewMcpGetDeckCardsOutput は get_deck_cards の結果を作る。
func NewMcpGetDeckCardsOutput(
	cards *entity.McpDeckCards,
) *dto.McpGetDeckCardsOutput {
	sections := make([]*dto.McpDeckCardSection, 0, len(cards.List.Sections))
	for _, section := range cards.List.Sections {
		entries := make([]*dto.McpDeckCard, 0, len(section.Cards))
		for _, card := range section.Cards {
			entries = append(entries, &dto.McpDeckCard{
				Name:    card.Name,
				Count:   card.Count,
				Ability: card.Ability,
				Attacks: card.Attacks,
			})
		}
		sections = append(sections, &dto.McpDeckCardSection{
			Category: section.Category,
			Count:    section.Count,
			Cards:    entries,
		})
	}

	return &dto.McpGetDeckCardsOutput{
		DeckCode:        cards.DeckCode,
		OfficialDeckUrl: McpOfficialDeckUrl(cards.DeckCode),
		Version: &dto.McpDeckCardsVersion{
			DeckId:    cards.Version.DeckId,
			DeckName:  cards.Version.DeckName,
			CreatedOn: cards.Version.CreatedOn,
			Latest:    cards.Version.Latest,
		},
		TotalCards: cards.List.TotalCards,
		AceSpec:    cards.List.AceSpec,
		Sections:   sections,
	}
}

// NewMcpGetDeckOutput は get_deck の結果を作る。
func NewMcpGetDeckOutput(
	detail *entity.McpDeckDetail,
) *dto.McpGetDeckOutput {
	budget := newMcpMemoBudget()
	versions := []*dto.McpDeckVersion{}

	for _, version := range detail.Versions {
		res := &dto.McpDeckVersion{
			CreatedOn: version.CreatedOn,
			DeckCode:  version.DeckCode,
			Pokemon:   mcpNamesOrEmpty(version.PokemonNames),
			Tags:      mcpNamesOrEmpty(version.Tags),
		}
		res.Memo, res.MemoTruncated = budget.take(version.Memo, entity.McpDeckVersionMemoMaxLength)

		// 対戦の無いバージョンの成績は、すべて 0 のまま返す。
		if usage := version.Usage; usage != nil {
			res.Result = dto.McpStats{
				Matches: usage.Count,
				Wins:    usage.Wins,
				Losses:  usage.Losses,
				Draws:   usage.Draws,
				WinRate: mcpRate(usage.WinRate),
			}
		}

		versions = append(versions, res)
	}

	return &dto.McpGetDeckOutput{
		McpDeckItem:       *newMcpDeckItem(detail.Deck),
		Versions:          versions,
		UnassignedMatches: detail.UnassignedMatchCount,
	}
}

// NewMcpGetOverallStatsOutput は get_overall_stats の結果を作る。
func NewMcpGetOverallStatsOutput(
	stat *entity.UserStat,
) *dto.McpGetOverallStatsOutput {
	return &dto.McpGetOverallStatsOutput{
		Records:          stat.TotalRecords,
		OfficialEvents:   stat.OfficialEventCount,
		TonamelEvents:    stat.TonamelEventCount,
		UnofficialEvents: stat.UnofficialEventCount,
		Result:           newMcpStats(stat.TotalMatches, stat.Wins, stat.Losses, stat.WinRate),
	}
}

// NewMcpGetDeckStatsOutput は get_deck_stats の結果を作る。
func NewMcpGetDeckStatsOutput(
	stats *entity.McpDeckStats,
) *dto.McpGetDeckStatsOutput {
	decks := []*dto.McpDeckStat{}

	for _, deck := range stats.Decks {
		decks = append(decks, &dto.McpDeckStat{
			DeckId:    deck.DeckId,
			DeckName:  deck.Name,
			Pokemon:   mcpSpriteNames(deck.PokemonSprites, stats.PokemonSpriteNames),
			Result:    newMcpStats(deck.Count, deck.Wins, deck.Losses, deck.WinRate),
			UsageRate: mcpRate(deck.UsageRate),
			WentFirst: dto.McpTurnStats{
				Games:   deck.GoFirstCount,
				Wins:    deck.GoFirstWins,
				WinRate: mcpRate(deck.GoFirstWinRate),
			},
			WentSecond: dto.McpTurnStats{
				Games:   deck.GoSecondCount,
				Wins:    deck.GoSecondWins,
				WinRate: mcpRate(deck.GoSecondWinRate),
			},
		})
	}

	return &dto.McpGetDeckStatsOutput{
		TotalMatches: stats.TotalMatches,
		Decks:        decks,
	}
}

// NewMcpGetOpponentDeckStatsOutput は get_opponent_deck_stats の結果を作る。
func NewMcpGetOpponentDeckStatsOutput(
	stats *entity.McpOpponentDeckStats,
) *dto.McpGetOpponentDeckStatsOutput {
	decks := []*dto.McpOpponentDeckStat{}

	for _, deck := range stats.Decks {
		decks = append(decks, &dto.McpOpponentDeckStat{
			OpponentDeck:    deck.DeckInfo,
			OpponentPokemon: mcpSpriteNames(deck.PokemonSprites, stats.PokemonSpriteNames),
			Result:          newMcpStats(deck.Count, deck.Wins, deck.Losses, deck.WinRate),
			Share:           mcpRate(deck.UsageRate),
			WentFirst:       newMcpTurnStats(deck.Turns, true),
			WentSecond:      newMcpTurnStats(deck.Turns, false),
		})
	}

	return &dto.McpGetOpponentDeckStatsOutput{
		TotalMatches:       stats.TotalMatches,
		MatchesTruncated:   stats.MatchesTruncated,
		TotalOpponentDecks: stats.TotalDecks,
		OpponentDecks:      decks,
	}
}

// newMcpTurnStats は、相手デッキとの対戦の先攻(first が true)または後攻のゲームの成績を作る。
// 数えていない(turns が nil)ときは 0 件として返す。
func newMcpTurnStats(turns *entity.OpponentDeckTurns, first bool) dto.McpTurnStats {
	if turns == nil {
		return dto.McpTurnStats{}
	}

	games, wins := turns.GoSecondCount, turns.GoSecondWins
	if first {
		games, wins = turns.GoFirstCount, turns.GoFirstWins
	}

	var winRate float64
	if games > 0 {
		winRate = float64(wins) / float64(games)
	}

	return dto.McpTurnStats{Games: games, Wins: wins, WinRate: mcpRate(winRate)}
}

// NewMcpGetStatsTrendOutput は成績の推移を返す形に直す。
// from は最初の区切りの初日、to は最後の区切りの翌日(usecase へ渡した範囲)。
func NewMcpGetStatsTrendOutput(
	unit string,
	from time.Time,
	to time.Time,
	buckets []*entity.StatTrendBucket,
) *dto.McpGetStatsTrendOutput {
	// 月ごとは年月、週ごとはその週の月曜の日付を、区切りの名前にする。
	layout := "2006-01"
	if unit == entity.McpStatsTrendUnitWeek {
		layout = time.DateOnly
	}

	periods := []*dto.McpStatsTrendPeriod{}
	for _, bucket := range buckets {
		periods = append(periods, &dto.McpStatsTrendPeriod{
			Period: bucket.Start.Format(layout),
			Result: newMcpStats(bucket.TotalMatches, bucket.Wins, bucket.Losses, bucket.WinRate),
		})
	}

	return &dto.McpGetStatsTrendOutput{
		Unit: unit,
		From: from.Format(time.DateOnly),
		// to は最後の区切りの翌日なので、1日戻して「この日を含む」最後の日にする。
		To:      to.AddDate(0, 0, -1).Format(time.DateOnly),
		Periods: periods,
	}
}

func newMcpPeriodOptions(options []*entity.McpPeriodOption) []*dto.McpPeriodOption {
	ret := []*dto.McpPeriodOption{}

	for _, option := range options {
		ret = append(ret, &dto.McpPeriodOption{
			ID:      option.ID,
			Name:    option.Name,
			From:    option.From,
			To:      option.To,
			Current: option.Current,
		})
	}

	return ret
}

// NewMcpListEnvironmentsOutput は list_environments の結果を作る。
func NewMcpListEnvironmentsOutput(
	periods *entity.McpPeriods,
) *dto.McpListEnvironmentsOutput {
	return &dto.McpListEnvironmentsOutput{
		Environments: newMcpPeriodOptions(periods.Environments),
		Seasons:      newMcpPeriodOptions(periods.Seasons),
	}
}

// mcpEventTime は公式イベントの開催時刻を HH:MM にする。公式サイトに時刻が入っていないイベントは
// 00:00 で届くので、空文字にする(画面のMyジムのパネルと同じ扱い)。
// DB の時刻は日本時間の壁時計の値で届くので、タイムゾーンは変えずにそのまま書く。
func mcpEventTime(t time.Time) string {
	if t.IsZero() || (t.Hour() == 0 && t.Minute() == 0) {
		return ""
	}

	return t.Format("15:04")
}

// NewMcpListMyGymEventsOutput は list_my_gym_events の結果を作る。from・to は検証済みの期間。
func NewMcpListMyGymEventsOutput(
	from time.Time,
	to time.Time,
	result *entity.McpMyGymEvents,
) *dto.McpListMyGymEventsOutput {
	gyms := make([]*dto.McpMyGym, 0, len(result.Gyms))
	for _, gym := range result.Gyms {
		gyms = append(gyms, &dto.McpMyGym{
			ShopId:     gym.Shop.ID,
			Name:       gym.Shop.Name,
			Prefecture: gym.Shop.PrefectureName,
			Address:    gym.Shop.Address,
		})
	}

	events := make([]*dto.McpMyGymEvent, 0, len(result.Events))
	for _, event := range result.Events {
		start := mcpEventTime(event.StartedAt)

		end := ""
		if start != "" {
			end = mcpEventTime(event.EndedAt)
		}

		events = append(events, &dto.McpMyGymEvent{
			// DATE の列は UTC の 0 時で届くので、タイムゾーンを変えずに日付の部分だけを使う。
			Date:       fmt.Sprintf("%04d-%02d-%02d", event.Date.Year(), event.Date.Month(), event.Date.Day()),
			StartTime:  start,
			EndTime:    end,
			Title:      event.Title,
			Category:   event.TypeName,
			League:     event.LeagueTitle,
			Regulation: event.RegulationTitle,
			Capacity:   event.Capacity,
			ShopId:     event.ShopId,
			ShopName:   event.ShopName,
		})
	}

	return &dto.McpListMyGymEventsOutput{
		From:            from.Format(time.DateOnly),
		To:              to.Format(time.DateOnly),
		MyGyms:          gyms,
		Events:          events,
		EventsTruncated: result.EventsTruncated,
	}
}

// newMcpDesignation は称号1つを、ランク(称号の段階から決まる)つきで作る。
func newMcpDesignation(def *entity.Designation) dto.McpDesignation {
	return dto.McpDesignation{
		Tier:  def.Tier,
		Emoji: def.Emoji,
		Name:  def.Name,
		Rank:  usecase.RankNameForTier(def.Tier),
	}
}

// mcpDesignationRequiresPlayersClub は、判定にプレイヤーズクラブとの連携が要る称号かを返す
// (シティリーグの公式の結果を、連携したプレイヤーIDで引くもの)。
func mcpDesignationRequiresPlayersClub(criteriaType string) bool {
	switch criteriaType {
	case usecase.DesignationCriteriaTypeOfficialCityLeaguePlacement,
		usecase.DesignationCriteriaTypeOfficialCityLeagueFinalTournament,
		usecase.DesignationCriteriaTypeOfficialCityLeagueChampion,
		usecase.DesignationCriteriaTypeOfficialCityLeagueGrandmaster:
		return true
	}

	return false
}

// mcpDesignationConditionMet は、その段階だけの条件を満たしているかを返す
// (前の段階の称号を持っているかは見ない)。判定そのものは usecase.DesignationCriteriaMet に任せ、
// ここでは判定のある段階かどうかだけを見分ける。
func mcpDesignationConditionMet(item *usecase.DesignationLadderItem) bool {
	def := item.Designation

	switch def.CriteriaType {
	case usecase.DesignationCriteriaTypeRecord,
		usecase.DesignationCriteriaTypeOfficialLeagueRecord,
		usecase.DesignationCriteriaTypeOfficialCityLeagueRecord,
		usecase.DesignationCriteriaTypeOfficialCityLeaguePlacement,
		usecase.DesignationCriteriaTypeOfficialCityLeagueFinalTournament,
		usecase.DesignationCriteriaTypeOfficialCityLeagueChampion,
		usecase.DesignationCriteriaTypeOfficialCityLeagueGrandmaster:
		return usecase.DesignationCriteriaMet(def, item.CurrentValue, item.PreviousValue)
	}

	// 判定がまだ無い(準備中の)段階
	return false
}

// mcpDesignationProgress は、まだ達成していない段階の進み具合を文にする(画面の称号の詳細に出る
// 進み具合のバーと同じ数字)。数字の意味が段階ごとに違うので、数字のまま渡さずに文で渡す。
// 進み具合を数字で表せない段階(入賞したかどうかだけで決まるものなど)は空文字。
func mcpDesignationProgress(item *usecase.DesignationLadderItem) string {
	def := item.Designation

	switch def.CriteriaType {
	case usecase.DesignationCriteriaTypeRecord:
		return fmt.Sprintf("このシーズンの、使用デッキを指定して対戦結果を入れた記録は %d 件です(%d 件以上が条件)。", item.CurrentValue, def.CriteriaValue)
	case usecase.DesignationCriteriaTypeOfficialLeagueRecord:
		return fmt.Sprintf("このシーズンのトレーナーズリーグ・シティリーグの記録は %d 件です(%d 件以上が条件)。", item.CurrentValue, def.CriteriaValue)
	case usecase.DesignationCriteriaTypeOfficialCityLeagueRecord:
		return fmt.Sprintf(
			"シティリーグの記録は、このシーズンが %d 件、前のシーズンが %d 件です(両方のシーズンで %d 件以上か、このシーズンだけで %d 件以上が条件)。",
			item.CurrentValue, item.PreviousValue, def.CriteriaValue, usecase.DesignationCityLeagueStandaloneThreshold,
		)
	case usecase.DesignationCriteriaTypeOfficialCityLeagueGrandmaster:
		return fmt.Sprintf(
			"このシーズンのシティリーグは、優勝が %d 回(%d 回以上が条件)、入賞が %d 大会です(%d 大会すべてで入賞が条件)。",
			item.CityLeagueWinCount, def.CriteriaValue, item.CityLeaguePlacementCount, item.CityLeagueParticipationCount,
		)
	}

	return ""
}

// mcpDesignationNote は、まだ達成していない段階について、達成に要る手続きや、条件を満たしているのに
// 達成になっていない理由を文にする(画面の称号の詳細に出る案内と同じ出し分け)。無ければ空文字。
//
// playersClubLinkingEnabled が false(運用者が連携の受け付けを止めている)の間は、連携していない
// 利用者に「連携できます」とは言わず、止まっていることを伝える。判定そのものは、止めている間も
// 保存済みの連携で行われるので、連携が要ることは変わらず伝える。
func mcpDesignationNote(item *usecase.DesignationLadderItem, playersClubLinked bool, playersClubLinkingEnabled bool) string {
	def := item.Designation

	switch {
	case mcpDesignationRequiresPlayersClub(def.CriteriaType) && !playersClubLinked:
		reason := "判定にはプレイヤーズクラブとの連携が必要です。"
		if item.CityLeagueRecordWithoutPlayerLink {
			reason = "シティリーグの記録はありますが、プレイヤーズクラブと連携していないため判定されません。"
		}

		switch {
		case !playersClubLinkingEnabled:
			return reason + "連携の受け付けは、いま一時的に止まっています。"
		case item.CityLeagueRecordWithoutPlayerLink:
			return reason + "バトレコのトレーナー情報から連携すると、達成できる可能性があります。"
		}

		return reason + "バトレコのトレーナー情報から連携できます。"
	case item.MissingOfficialEventRecord:
		return "公式サイトの結果は確認できましたが、対応する大会の記録がバトレコにありません。その大会の記録を作成すると条件を満たします(記録を成績の集計から外している場合は、集計に戻すと満たします)。"
	case mcpDesignationConditionMet(item):
		return "この段階の条件は満たしていますが、前の段階の称号をまだ達成していないため、達成になっていません。"
	}

	return ""
}

// NewMcpGetDesignationOutput は get_designation の結果を作る。
// playersClubLinkingEnabled は、プレイヤーズクラブとの連携を受け付けているか(mcpDesignationNote を参照)。
func NewMcpGetDesignationOutput(
	result *usecase.McpDesignation,
	playersClubLinkingEnabled bool,
) *dto.McpGetDesignationOutput {
	var current *dto.McpDesignation
	if result.View.Current != nil {
		designation := newMcpDesignation(result.View.Current)
		current = &designation
	}

	steps := make([]*dto.McpDesignationStep, 0, len(result.View.Ladder))
	for _, item := range result.View.Ladder {
		step := &dto.McpDesignationStep{
			McpDesignation: newMcpDesignation(item.Designation),
			Condition:      item.Designation.Description,
			Achieved:       item.Achieved,
		}

		if !item.Achieved {
			step.Progress = mcpDesignationProgress(item)
			step.Note = mcpDesignationNote(item, result.PlayersClubLinked, playersClubLinkingEnabled)
		}

		steps = append(steps, step)
	}

	return &dto.McpGetDesignationOutput{
		Season:            result.Season,
		Current:           current,
		PlayersClubLinked: result.PlayersClubLinked,
		Designations:      steps,
	}
}

// NewMcpGetProfileOutput は get_profile の結果を作る。
func NewMcpGetProfileOutput(
	profile *usecase.McpProfile,
) *dto.McpGetProfileOutput {
	return &dto.McpGetProfileOutput{
		UserId:            profile.User.ID,
		Name:              profile.User.Name,
		PlayersClubLinked: profile.PlayersClubLinked,
	}
}

// NewMcpGetDesignationDistributionOutput は get_designation_distribution の結果を作る。
// distribution は使い回されるので、書き換えない。
func NewMcpGetDesignationDistributionOutput(
	distribution *usecase.McpDesignationDistribution,
) *dto.McpGetDesignationDistributionOutput {
	tiers := make([]*dto.McpDesignationDistributionTier, 0, len(distribution.Tiers))
	ranks := []*dto.McpDesignationDistributionRank{}

	for _, tier := range distribution.Tiers {
		designation := newMcpDesignation(tier.Designation)
		tiers = append(tiers, &dto.McpDesignationDistributionTier{McpDesignation: designation, Users: tier.UserCount})

		// ランクごとの人数。段階は低い順に並んでいるので、同じランクは続けて現れる。
		if len(ranks) == 0 || ranks[len(ranks)-1].Rank != designation.Rank {
			ranks = append(ranks, &dto.McpDesignationDistributionRank{Rank: designation.Rank})
		}
		ranks[len(ranks)-1].Users += tier.UserCount
	}

	// その段階以上の人数(上位何 % かを出すための累計)。上の段階から足していく。
	atOrAbove := 0
	for i := len(tiers) - 1; i >= 0; i-- {
		atOrAbove += tiers[i].Users
		tiers[i].UsersAtOrAbove = atOrAbove
	}

	return &dto.McpGetDesignationDistributionOutput{
		Season:       distribution.Season,
		AggregatedAt: distribution.AggregatedAt.In(time.Local).Format(time.RFC3339),
		TotalUsers:   distribution.TotalUsers,
		Designations: tiers,
		Ranks:        ranks,
	}
}

package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

const (
	// McpRecordsDefaultLimit は記録の一覧で件数を指定しなかったときの件数。
	McpRecordsDefaultLimit = 20
	// McpRecordsMaxLimit は記録の一覧で1回に返す件数の上限。
	// AI エージェントは返ってきた全文を読み込むので、既存の一覧(helper.MaxLimit=100)より小さくする。
	// 続きはカーソルで取れる。
	McpRecordsMaxLimit = 50

	// McpDecksDefaultLimit / McpDecksMaxLimit はデッキの一覧の件数。1件が小さいので記録より多く返す。
	McpDecksDefaultLimit = 50
	McpDecksMaxLimit     = 100

	// McpOpponentDecksDefaultLimit / McpOpponentDecksMaxLimit は相手デッキ別の成績で返す行数。
	// 相手デッキは表記のゆれごとに行が分かれ、対戦が多いと数百行になるので、対戦数の多い順に切る。
	McpOpponentDecksDefaultLimit = 30
	McpOpponentDecksMaxLimit     = 100

	// McpMatchesDefaultLimit / McpMatchesMaxLimit は対戦の検索で返す件数。対戦1件は記録1件より
	// 小さいので多めに返す(本番の 2026-12-11 時点で、対戦がいちばん多い利用者でも 461 件)。
	McpMatchesDefaultLimit = 30
	McpMatchesMaxLimit     = 100

	// McpDesignationDistributionTTL は、称号の分布(全利用者の集計)の結果を使い回す時間。
	//
	// 分布は全利用者の記録を数える集計を 7 本流す(本番で 2026-12-11 に測ると 1 回 0.13〜0.19 秒、
	// DB のキャッシュが冷えていると約 1.1 秒。ほかのツールは中央値 0.009 秒)。結果は誰が呼んでも
	// 同じで、数分で大きく変わるものでもないので、シーズンごとに結果を持っておき、集計を
	// 10 分に 1 回までにする。
	McpDesignationDistributionTTL = 10 * time.Minute

	// McpDesignationDistributionAggregateTimeout は、称号の分布の集計1回にかけてよい時間の上限。
	//
	// 集計は、集計を始めた呼び出しの要求の期限ではなく、この期限で止める。集計の結果は同じシーズンを
	// 待っている呼び出し全員が受け取るので、始めた要求がたまたま期限の近くで始まった(枠を待って
	// いた)ときに、待っている全員が道連れで失敗しないようにするため。MCP の要求の期限
	// (controller の mcpRequestTimeout)と同じ長さにしてある。
	// 集計は別のゴルーチンで流れるので、始めた呼び出しも自分の要求の期限で戻る(枠を持ち続けない)。
	McpDesignationDistributionAggregateTimeout = 15 * time.Second
)

/*
 * McpInterface は、外部の AI エージェントへ MCP で見せる読み取りをまとめる
 * (adr/personal-access-token-and-mcp.md の D4)。
 *
 * どのメソッドも userId(個人用アクセストークンの持ち主)のデータだけを返す。
 * 引数で他人を指定できる余地は作らない。
 */
type McpInterface interface {
	// ListRecords は userId の記録を、対戦した日の新しい順に返す。勝敗の集計つき。
	// next は続きの位置で、最後のページなら nil。
	// filter.Limit は 0 以下なら既定の件数に、上限を超えていれば上限に丸める。
	ListRecords(
		ctx context.Context,
		userId string,
		filter *entity.McpRecordFilter,
	) (records []*entity.McpRecord, next *entity.McpRecordCursor, err error)

	// GetRecord は userId の記録1件と、その全対戦を返す。
	// 存在しない・削除済み・他人の記録は、区別せず apperror.ErrRecordNotFound を返す。
	GetRecord(
		ctx context.Context,
		userId string,
		recordId string,
	) (*entity.McpRecordDetail, error)

	// ListMatches は userId の対戦を、記録をまたいで探す。対戦した日の新しい順
	// (同じ日は記録ごとにまとめ、記録の中では並び順)。対戦が属する記録の情報つき。
	// next は続きの位置で、最後のページなら nil。
	// filter.Limit は 0 以下なら既定の件数に、上限を超えていれば上限に丸める。
	ListMatches(
		ctx context.Context,
		userId string,
		filter *entity.McpMatchFilter,
	) (list *entity.McpMatchList, next *entity.McpMatchCursor, err error)

	// ListDecks は userId のデッキを新しい順に返す。next は続きの位置で、最後のページなら空文字。
	// filter.Limit は 0 以下なら既定の件数に、上限を超えていれば上限に丸める。
	ListDecks(
		ctx context.Context,
		userId string,
		filter *entity.McpDeckFilter,
	) (decks []*entity.McpDeck, next string, err error)

	// GetDeck は userId のデッキ1件と、その全バージョン(バージョンごとの成績つき)を返す。
	// 存在しない・削除済み・他人のデッキは、区別せず apperror.ErrRecordNotFound を返す。
	GetDeck(
		ctx context.Context,
		userId string,
		deckId string,
	) (*entity.McpDeckDetail, error)

	// GetDeckCards は、userId が自分のデッキに登録したデッキコードのカードリストを返す。
	// 登録していないコード(他人だけが登録したコード・削除したバージョンのコードを含む)は、
	// 公式サイトへ問い合わせずに *entity.McpUnownedDeckCodeError を返す(errors.Is で
	// apperror.ErrRecordNotFound と判定でき、Kind に断ったコードの種類が入る)。
	// 公式サイトに無いコードは apperror.ErrDeckCodeInvalid、デッキとして読めなかったものは
	// apperror.ErrDeckUnreadable を返す。
	GetDeckCards(
		ctx context.Context,
		userId string,
		deckCode string,
	) (*entity.McpDeckCards, error)

	// 以下の成績は、画面と同じ数え方(既存の集計のリポジトリ)で集計する。
	// 本人が成績の集計から外した記録・対戦は含まない。filter の期間がすべて空なら全期間。
	// 指定された環境・シーズンが無ければ apperror.ErrEnvironmentNotFound / ErrSeasonNotFound を返す。

	// GetOverallStats は userId の全体の成績(記録数・イベント数・対戦の勝敗)を返す。
	GetOverallStats(
		ctx context.Context,
		userId string,
		filter *entity.McpStatFilter,
	) (*entity.UserStat, error)

	// GetDeckStats は userId の使用デッキ別の成績を、対戦数の多い順に返す。
	// deckId が空でなければ、そのデッキの行だけを返す。対戦の総数と使用率の分母は絞る前のまま
	// (すべてのデッキの対戦)で、絞らずに呼んだときの同じ行と値が一致する。
	GetDeckStats(
		ctx context.Context,
		userId string,
		filter *entity.McpStatFilter,
		deckId string,
	) (*entity.McpDeckStats, error)

	// GetOpponentDeckStats は userId の相手デッキ別の成績を、対戦数の多い順に返す。
	// deckId が空でなければ、そのデッキを使った記録だけを集計する。
	// limit は 0 以下なら既定の行数に、上限を超えていれば上限に丸める。
	GetOpponentDeckStats(
		ctx context.Context,
		userId string,
		filter *entity.McpStatFilter,
		deckId string,
		limit int,
	) (*entity.McpOpponentDeckStats, error)

	// GetStatsTrend は userId の対戦の成績を、filter.Unit(月または週)ごとに分けて古い順に返す。
	// filter.From から filter.To の手前までの区切りを、対戦が無い区切りも含めてすべて返す。
	// 数え方はほかの成績と同じ(本人が成績の集計から外した記録・対戦は含まない)。
	GetStatsTrend(
		ctx context.Context,
		userId string,
		filter *entity.McpStatsTrendFilter,
	) ([]*entity.StatTrendBucket, error)

	// ListPeriods は成績の期間に指定できる環境とシーズンを返す。利用者によらない。
	ListPeriods(
		ctx context.Context,
	) (*entity.McpPeriods, error)

	// ListMyGymEvents は userId のMyジム(登録した順)と、その店舗で from〜to(両端を含む暦日)に
	// 開かれる公式イベントを、開催日・開始時刻の順に返す。イベントは entity.McpMyGymEventsMaxCount 件まで。
	// Myジムが無ければ、どちらも空で返す。期間の検証(前後と長さ)は呼び出し側が済ませる。
	ListMyGymEvents(
		ctx context.Context,
		userId string,
		from time.Time,
		to time.Time,
	) (*entity.McpMyGymEvents, error)

	// GetDesignation は userId の称号とランクを、season(championship_series.id から接頭辞を除いた
	// 識別子。空文字なら今のシーズン)について返す。画面の称号のパネルと同じ判定(Designation.GetByUserId)。
	// 指定されたシーズンが無ければ apperror.ErrSeasonNotFound を返す。
	GetDesignation(
		ctx context.Context,
		userId string,
		season string,
	) (*McpDesignation, error)

	// GetProfile は userId 本人の利用者の情報(名前と、プレイヤーズクラブと連携しているか)を返す。
	GetProfile(
		ctx context.Context,
		userId string,
	) (*McpProfile, error)

	// GetDesignationDistribution は、season(空文字なら今のシーズン)の称号ごとの利用者の数を返す。
	// 全利用者の集計で、利用者によらない(このインターフェースで唯一、userId を取らない集計)。
	// 画面の「称号ランク一覧」と同じ集計(Designation.GetRankStats)で、結果は
	// McpDesignationDistributionTTL の間、使い回す。
	// 指定されたシーズンが無ければ apperror.ErrSeasonNotFound を返す。
	GetDesignationDistribution(
		ctx context.Context,
		season string,
	) (*McpDesignationDistribution, error)
}

// McpDesignationDistribution は、1シーズンの称号ごとの利用者の数。
// 使い回すので、受け取った側は書き換えないこと。
type McpDesignationDistribution struct {
	// Season は集計したシーズンの識別子(例: "2027")。
	Season string
	// AggregatedAt は集計した時刻。
	AggregatedAt time.Time
	// TotalUsers は、そのシーズンにいずれかの称号を持つ利用者の数(称号の無い利用者は含まない)。
	TotalUsers int
	// Tiers は称号の段階の低い順。
	Tiers []*McpDesignationDistributionTier
}

// McpDesignationDistributionTier は、称号1つと、それが今の称号である利用者の数。
type McpDesignationDistributionTier struct {
	Designation *entity.Designation
	UserCount   int
}

// mcpDesignationDistributionEntry は、称号の分布の、1シーズンぶんの持ち置き。
// ready が閉じるまでは集計中で、閉じたあと distribution か err が入っている。
type mcpDesignationDistributionEntry struct {
	ready        chan struct{}
	distribution *McpDesignationDistribution
	err          error
	expiresAt    time.Time
}

// McpDesignation は利用者の称号とランク(1シーズン分)。
type McpDesignation struct {
	// Season は判定したシーズンの識別子(例: "2027")。指定が無ければ今のシーズンが入る。
	Season string
	// PlayersClubLinked は、プレイヤーズクラブと連携しているか。シティリーグの成績で決まる称号
	// (ベテラン以上)は連携していないと判定されないので、進み具合の説明に使う。
	PlayersClubLinked bool
	// View は今の称号と、全段階の達成の状況。
	View *UserDesignationView
}

// McpProfile は利用者本人の情報。
type McpProfile struct {
	User *entity.User
	// PlayersClubLinked は、プレイヤーズクラブと連携しているか(プレイヤーIDを登録しているか)。
	PlayersClubLinked bool
}

type Mcp struct {
	recordRepository                   repository.McpRecordInterface
	deckRepository                     repository.McpDeckInterface
	matchSearchRepository              repository.McpMatchInterface
	matchRepository                    repository.MatchInterface
	pokemonSpriteNameRepository        repository.PokemonSpriteNameInterface
	userStatRepository                 repository.UserStatInterface
	deckUsageStatRepository            repository.DeckUsageStatInterface
	opponentDeckUsageStatRepository    repository.OpponentDeckUsageStatInterface
	userStatHistoryRepository          repository.UserStatHistoryInterface
	environmentRepository              repository.EnvironmentInterface
	officialEventEnvironmentRepository repository.OfficialEventEnvironmentInterface
	championshipSeriesRepository       repository.ChampionshipSeriesInterface
	userGymRepository                  repository.UserGymInterface
	officialEventRepository            repository.OfficialEventInterface
	designationUsecase                 DesignationInterface
	userRepository                     repository.UserInterface
	userPlayerRepository               repository.UserPlayerInterface
	deckCardRepository                 repository.DeckCardInterface

	// 称号の分布の持ち置き(シーズンの識別子ごと)。プロセスに1つで、再起動で消える。
	designationDistributionMu sync.Mutex
	designationDistributions  map[string]*mcpDesignationDistributionEntry
}

func NewMcp(
	recordRepository repository.McpRecordInterface,
	deckRepository repository.McpDeckInterface,
	matchSearchRepository repository.McpMatchInterface,
	matchRepository repository.MatchInterface,
	pokemonSpriteNameRepository repository.PokemonSpriteNameInterface,
	userStatRepository repository.UserStatInterface,
	deckUsageStatRepository repository.DeckUsageStatInterface,
	opponentDeckUsageStatRepository repository.OpponentDeckUsageStatInterface,
	userStatHistoryRepository repository.UserStatHistoryInterface,
	environmentRepository repository.EnvironmentInterface,
	officialEventEnvironmentRepository repository.OfficialEventEnvironmentInterface,
	championshipSeriesRepository repository.ChampionshipSeriesInterface,
	userGymRepository repository.UserGymInterface,
	officialEventRepository repository.OfficialEventInterface,
	designationUsecase DesignationInterface,
	userRepository repository.UserInterface,
	userPlayerRepository repository.UserPlayerInterface,
	deckCardRepository repository.DeckCardInterface,
) McpInterface {
	return &Mcp{
		recordRepository:                   recordRepository,
		deckRepository:                     deckRepository,
		matchSearchRepository:              matchSearchRepository,
		matchRepository:                    matchRepository,
		pokemonSpriteNameRepository:        pokemonSpriteNameRepository,
		userStatRepository:                 userStatRepository,
		deckUsageStatRepository:            deckUsageStatRepository,
		opponentDeckUsageStatRepository:    opponentDeckUsageStatRepository,
		userStatHistoryRepository:          userStatHistoryRepository,
		environmentRepository:              environmentRepository,
		officialEventEnvironmentRepository: officialEventEnvironmentRepository,
		championshipSeriesRepository:       championshipSeriesRepository,
		userGymRepository:                  userGymRepository,
		officialEventRepository:            officialEventRepository,
		designationUsecase:                 designationUsecase,
		userRepository:                     userRepository,
		userPlayerRepository:               userPlayerRepository,
		deckCardRepository:                 deckCardRepository,
		designationDistributions:           map[string]*mcpDesignationDistributionEntry{},
	}
}

// clampMcpLimit は件数の指定を、0 以下なら既定値に、上限を超えていれば上限に丸める。
func clampMcpLimit(limit int, defaultLimit int, maxLimit int) int {
	if limit <= 0 {
		return defaultLimit
	}
	if limit > maxLimit {
		return maxLimit
	}

	return limit
}

func (u *Mcp) ListRecords(
	ctx context.Context,
	userId string,
	filter *entity.McpRecordFilter,
) ([]*entity.McpRecord, *entity.McpRecordCursor, error) {
	limit := clampMcpLimit(filter.Limit, McpRecordsDefaultLimit, McpRecordsMaxLimit)

	// 続きがあるかを知るために1件多く引く(件数を数える別のクエリを足さない)。
	// 呼び出し元の filter は書き換えない。
	query := *filter
	query.Limit = limit + 1

	records, err := u.recordRepository.FindByUserId(ctx, userId, &query)
	if err != nil {
		logError(ctx, err)
		return nil, nil, err
	}

	var next *entity.McpRecordCursor
	if len(records) > limit {
		records = records[:limit]
		last := records[len(records)-1]
		next = &entity.McpRecordCursor{EventDate: last.EventDate, ID: last.ID}
	}

	if err := u.attachSummaries(ctx, userId, records); err != nil {
		logError(ctx, err)
		return nil, nil, err
	}

	return records, next, nil
}

func (u *Mcp) GetRecord(
	ctx context.Context,
	userId string,
	recordId string,
) (*entity.McpRecordDetail, error) {
	// 持ち主の確認はこの取得が兼ねる(リポジトリが user_id を条件に含める)。
	// ここを通った後の recordId は本人の記録なので、以降は recordId だけで引いてよい。
	record, err := u.recordRepository.FindByIdAndUserId(ctx, recordId, userId)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	if err := u.attachSummaries(ctx, userId, []*entity.McpRecord{record}); err != nil {
		logError(ctx, err)
		return nil, err
	}

	// 対戦は、対戦の検索(list_matches)と同じ読み取りで引く。対戦・ゲームは本人のものだけ、タグは
	// 本人のものとプリセットだけが返り、並びは記録の中の並び順(1戦目から)。「何戦目か」を数える
	// 場所が1つなので、list_matches の order と食い違わない。
	// 既存の Match.FindByRecordId は記録の ID だけで引き、対戦・ゲーム・タグの持ち主を見ない。
	// 参照先が本人のものかは今は保存時に検証しているが(usecase/ownership.go)、それ以前は
	// 他人の記録へ対戦を足す書き込みができた。その頃の行が残っていても、他人が書いた
	// 相手デッキやメモを外へ出さない。
	// 勝敗の集計(attachSummaries)は既存の一覧と同じ数え方のままにしてあるので、返さない対戦が
	// あるときは集計と対戦の数が合わなくなる。画面の数字と揃えることを優先している。
	//
	// 対戦の数には上限を付ける(entity/mcp_limit.go)。1つの記録に付けられる対戦の数に上限は無く、
	// 上限なしで読むと、作り込んだ記録1件で API サーバのメモリを使い切れる。続きの位置が返れば、
	// 上限を超える対戦がある。
	hits, next, err := u.matchSearchRepository.FindByUserId(ctx, userId, &entity.McpMatchFilter{
		RecordId: recordId,
		Limit:    entity.McpRecordMatchesMaxCount,
	})
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	matches := make([]*entity.Match, 0, len(hits))
	for _, hit := range hits {
		matches = append(matches, hit.Match)
	}

	// スプライトは ID(図鑑番号など)のままでは AI に意味が伝わらないので、名前に直す対応を付ける。
	spriteIds := []string{}
	seen := map[string]struct{}{}
	for _, match := range matches {
		for _, sprite := range match.PokemonSprites {
			if _, ok := seen[sprite.ID]; ok {
				continue
			}
			seen[sprite.ID] = struct{}{}
			spriteIds = append(spriteIds, sprite.ID)
		}
	}

	spriteNames, err := u.pokemonSpriteNameRepository.FindNamesByIds(ctx, spriteIds)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return &entity.McpRecordDetail{
		Record:             record,
		Matches:            matches,
		MatchesTruncated:   next != nil,
		PokemonSpriteNames: spriteNames,
	}, nil
}

// attachSummaries は records に対戦の勝敗の集計を付ける。記録が何件でも1クエリで済ませる。
// 勝敗の数え方は既存の記録一覧と同じもの(repository.MatchInterface.FindSummariesByRecordIds)を使い、
// 画面と AI の答えで数字が食い違わないようにする。
func (u *Mcp) attachSummaries(
	ctx context.Context,
	userId string,
	records []*entity.McpRecord,
) error {
	if len(records) == 0 {
		return nil
	}

	recordIds := make([]string, 0, len(records))
	for _, record := range records {
		recordIds = append(recordIds, record.ID)
	}

	summaries, err := u.matchRepository.FindSummariesByRecordIds(ctx, userId, recordIds)
	if err != nil {
		return err
	}

	summaryByRecordId := make(map[string]*entity.MatchSummary, len(summaries))
	for _, summary := range summaries {
		summaryByRecordId[summary.RecordId] = summary
	}

	for _, record := range records {
		record.Summary = summaryByRecordId[record.ID]
	}

	return nil
}

func (u *Mcp) ListMatches(
	ctx context.Context,
	userId string,
	filter *entity.McpMatchFilter,
) (*entity.McpMatchList, *entity.McpMatchCursor, error) {
	limit := clampMcpLimit(filter.Limit, McpMatchesDefaultLimit, McpMatchesMaxLimit)

	// 件数だけを丸めて渡す(呼び出し元の条件は書き換えない)。続きの有無と位置は、リポジトリが
	// DB の返した行から決める。RecordId は get_record 専用で、ここでは受け取らない。
	query := *filter
	query.Limit = limit
	query.RecordId = ""

	// 持ち主の絞り込みはリポジトリが兼ねる(対戦・記録・ゲームのどれも user_id を条件に含める)。
	hits, next, err := u.matchSearchRepository.FindByUserId(ctx, userId, &query)
	if err != nil {
		logError(ctx, err)
		return nil, nil, err
	}

	spriteIds := newMcpSpriteIdSet()
	for _, hit := range hits {
		for _, sprite := range hit.Match.PokemonSprites {
			spriteIds.add(sprite.ID)
		}
	}

	spriteNames, err := u.pokemonSpriteNameRepository.FindNamesByIds(ctx, spriteIds.ids)
	if err != nil {
		logError(ctx, err)
		return nil, nil, err
	}

	return &entity.McpMatchList{
		Hits:               hits,
		PokemonSpriteNames: spriteNames,
	}, next, nil
}

func (u *Mcp) ListDecks(
	ctx context.Context,
	userId string,
	filter *entity.McpDeckFilter,
) ([]*entity.McpDeck, string, error) {
	limit := clampMcpLimit(filter.Limit, McpDecksDefaultLimit, McpDecksMaxLimit)

	// 続きがあるかを知るために1件多く引く(ListRecords と同じ)。
	query := *filter
	query.Limit = limit + 1

	decks, err := u.deckRepository.FindByUserId(ctx, userId, &query)
	if err != nil {
		logError(ctx, err)
		return nil, "", err
	}

	next := ""
	if len(decks) > limit {
		decks = decks[:limit]
		next = decks[len(decks)-1].ID
	}

	spriteIds := newMcpSpriteIdSet()
	for _, deck := range decks {
		spriteIds.add(deck.PokemonSpriteIds...)
	}

	spriteNames, err := u.pokemonSpriteNameRepository.FindNamesByIds(ctx, spriteIds.ids)
	if err != nil {
		logError(ctx, err)
		return nil, "", err
	}

	for _, deck := range decks {
		deck.PokemonNames = mcpPokemonNames(deck.PokemonSpriteIds, spriteNames)
	}

	return decks, next, nil
}

func (u *Mcp) GetDeckCards(
	ctx context.Context,
	userId string,
	deckCode string,
) (*entity.McpDeckCards, error) {
	// 先に本人のデッキに登録したコードかを確かめる。任意のコードを受けると、公式サイトへの問い合わせの
	// 中継に使える(deckcard-api は初めて見るコードを公式サイトまで取りに行く)。
	version, err := u.deckRepository.FindVersionByDeckCodeAndUserId(ctx, deckCode, userId)
	if err != nil {
		if !errors.Is(err, apperror.ErrRecordNotFound) {
			logError(ctx, err)
			return nil, err
		}

		// 断ったコードがどこから来たのかを運営者が追えるよう、種類を添える(controller がログに残す)。
		// 種類を調べられなくても、断ること自体は変えない。
		kind, classifyErr := u.deckRepository.ClassifyUnownedDeckCode(ctx, deckCode, userId)
		if classifyErr != nil {
			kind = entity.McpRejectedDeckCodeLookupFailed
		}
		return nil, &entity.McpUnownedDeckCodeError{Kind: kind}
	}

	list, err := u.deckCardRepository.FindDeckCardList(ctx, deckCode)
	if err != nil {
		// 公式サイトに無い・読めないは、利用者のデッキの側の事情(ログには残さない)
		if !errors.Is(err, apperror.ErrDeckCodeInvalid) && !errors.Is(err, apperror.ErrDeckUnreadable) {
			logError(ctx, err)
		}
		return nil, err
	}

	return &entity.McpDeckCards{
		DeckCode: deckCode,
		Version:  version,
		List:     list,
	}, nil
}

func (u *Mcp) GetDeck(
	ctx context.Context,
	userId string,
	deckId string,
) (*entity.McpDeckDetail, error) {
	// 持ち主の確認はこの取得が兼ねる(リポジトリが user_id を条件に含める)。
	deck, err := u.deckRepository.FindByIdAndUserId(ctx, deckId, userId)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	versions, err := u.deckRepository.FindVersionsByDeckIdAndUserId(ctx, deckId, userId)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	// バージョンごとの成績は、デッキ詳細の画面と同じ集計を使う(全期間、不戦勝・不戦敗も数える)。
	usage, err := u.deckUsageStatRepository.FindDeckCodeUsageStat(ctx, userId, deckId, false)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	spriteIds := newMcpSpriteIdSet()
	spriteIds.add(deck.PokemonSpriteIds...)
	for _, version := range versions {
		spriteIds.add(version.PokemonSpriteIds...)
	}

	spriteNames, err := u.pokemonSpriteNameRepository.FindNamesByIds(ctx, spriteIds.ids)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	deck.PokemonNames = mcpPokemonNames(deck.PokemonSpriteIds, spriteNames)

	usageByDeckCodeId := make(map[string]*entity.DeckCodeUsage, len(usage.DeckCodes))
	for _, deckCodeUsage := range usage.DeckCodes {
		usageByDeckCodeId[deckCodeUsage.DeckCodeId] = deckCodeUsage
	}

	for _, version := range versions {
		// スプライトを設定していないバージョンは、画面と同じくデッキのスプライトで表す。
		if len(version.PokemonSpriteIds) == 0 {
			version.PokemonNames = deck.PokemonNames
		} else {
			version.PokemonNames = mcpPokemonNames(version.PokemonSpriteIds, spriteNames)
		}

		version.Usage = usageByDeckCodeId[version.ID]
		delete(usageByDeckCodeId, version.ID)
	}

	// 返すバージョンに当てはまらなかった成績(削除済みのバージョンで記録した対戦など)は、
	// 「どのバージョンにも入らない対戦」に足す。捨てると、バージョンの合計がデッキ全体の対戦数と
	// 合わない理由が AI にも利用者にも分からなくなる。
	unassigned := usage.UnassignedCount
	for _, deckCodeUsage := range usageByDeckCodeId {
		unassigned += deckCodeUsage.Count
	}

	return &entity.McpDeckDetail{
		Deck:                 deck,
		Versions:             versions,
		UnassignedMatchCount: unassigned,
	}, nil
}

/*
 * statPeriod は成績の条件を、集計のリポジトリへ渡す期間(repository.StatPeriod)に直す。
 *
 * 期間の作り方(週は月曜始まり、シーズンは championship_series、環境は例外イベントつき)は
 * 画面向けの集計(UserStat・DeckUsageStat・OpponentDeckUsageStat)と同じ部品を使う。それらの
 * usecase を呼ばずにここで組み立てているのは、何も指定しなかったときの扱いが usecase ごとに
 * 違うため(当月になるもの・全期間になるもの・全期間用の引数を持つものがある)。AI エージェントから
 * 見て3つの成績のツールで期間の意味が食い違わないよう、ここで「指定なしは全期間」に揃える。
 */
func (u *Mcp) statPeriod(
	ctx context.Context,
	filter *entity.McpStatFilter,
) (repository.StatPeriod, error) {
	now := timeNow().Local()

	var from, to time.Time

	switch {
	case filter.Week != "":
		var err error
		from, to, err = weekRange(filter.Week, now)
		if err != nil {
			return repository.StatPeriod{}, err
		}
	case filter.YearMonth != "":
		t, err := time.Parse("2006-01", filter.YearMonth)
		if err != nil {
			return repository.StatPeriod{}, err
		}
		from = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.Local)
		to = from.AddDate(0, 1, 0)
	case filter.Season != "":
		var err error
		from, to, err = seasonRange(ctx, u.championshipSeriesRepository, filter.Season, now)
		if err != nil {
			if errors.Is(err, apperror.ErrRecordNotFound) {
				return repository.StatPeriod{}, apperror.ErrSeasonNotFound
			}
			return repository.StatPeriod{}, err
		}
	}

	period, err := buildStatPeriod(ctx, u.environmentRepository, u.officialEventEnvironmentRepository, filter.EnvironmentId, from, to)
	if err != nil {
		// buildStatPeriod が「見つからない」を返すのは、指定された環境が無いときだけ
		// (今の環境を引く処理の「見つからない」は中で握っている)。
		if errors.Is(err, apperror.ErrRecordNotFound) {
			return repository.StatPeriod{}, apperror.ErrEnvironmentNotFound
		}
		return repository.StatPeriod{}, err
	}

	// イベントでの絞り込みは期間と一緒に運び、集計のどの問い合わせにも同じ場所で効かせる
	// (repository.StatPeriod.Event)。
	period.Event = repository.StatEventFilter{
		Type:                  filter.EventType,
		OfficialEventCategory: filter.EventCategory,
	}

	return period, nil
}

func (u *Mcp) GetOverallStats(
	ctx context.Context,
	userId string,
	filter *entity.McpStatFilter,
) (*entity.UserStat, error) {
	period, err := u.statPeriod(ctx, filter)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	// レギュレーション(0 = 絞り込まない)は条件に取っていない。
	stat, err := u.userStatRepository.FindUserStat(ctx, userId, period, 0, filter.ExcludeDefaultMatches)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return stat, nil
}

func (u *Mcp) GetDeckStats(
	ctx context.Context,
	userId string,
	filter *entity.McpStatFilter,
	deckId string,
) (*entity.McpDeckStats, error) {
	period, err := u.statPeriod(ctx, filter)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	stat, err := u.deckUsageStatRepository.FindDeckUsageStat(ctx, userId, period, 0, filter.ExcludeDefaultMatches)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	// 全期間の集計には、対戦が1つも無いデッキ(集計から外した記録しか無いものなど)の行も入っている
	// (デッキ一覧の画面向け)。成績としては意味が無いので落とす。
	decks := make([]*entity.DeckUsage, 0, len(stat.Decks))
	deckIds := make([]string, 0, len(stat.Decks))
	spriteIds := newMcpSpriteIdSet()
	for _, deck := range stat.Decks {
		if deck.Count == 0 {
			continue
		}

		// 集計のあとで行を選ぶ(クエリを deckId で絞ると、使用率の分母がそのデッキの対戦だけになり、
		// いつも 1 になる)。集計は userId の記録だけが対象なので、他人のデッキの ID を渡されても
		// 他人のデータは混ざらない。
		if deckId != "" && deck.DeckId != deckId {
			continue
		}

		decks = append(decks, deck)
		deckIds = append(deckIds, deck.DeckId)
	}

	// デッキ名は、本人のデッキ(削除済みを除く)から引き直す。集計のクエリは記録の deck_id を
	// そのまま decks に繋いでいて、持ち主も削除済みかも見ない(画面は削除済みのデッキ名も出す)。
	// list_records と同じく、他人が付けた名前と、利用者が消したデッキの名前は出さない。
	names, err := u.deckRepository.FindNamesByIdsAndUserId(ctx, deckIds, userId)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	for _, deck := range decks {
		name, ok := names[deck.DeckId]
		deck.Name = name

		// 名前を出さないデッキは、デッキを表すポケモンも出さない。集計のクエリはスプライトも
		// 記録の deck_id・deck_code_id からそのまま引いていて、デッキを消しても
		// スプライトの行は残る(論理削除)。
		if !ok {
			deck.PokemonSprites = nil
		}
	}

	for _, deck := range decks {
		for _, sprite := range deck.PokemonSprites {
			spriteIds.add(sprite.ID)
		}
	}

	spriteNames, err := u.pokemonSpriteNameRepository.FindNamesByIds(ctx, spriteIds.ids)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return &entity.McpDeckStats{
		// DeckUsageStat.TotalRecords は名前に反して対戦の数(infrastructure.DeckUsageStat が対戦数を入れている)。
		TotalMatches:       stat.TotalRecords,
		Decks:              decks,
		PokemonSpriteNames: spriteNames,
	}, nil
}

func (u *Mcp) GetOpponentDeckStats(
	ctx context.Context,
	userId string,
	filter *entity.McpStatFilter,
	deckId string,
	limit int,
) (*entity.McpOpponentDeckStats, error) {
	period, err := u.statPeriod(ctx, filter)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	// deckId が他人のデッキでも、集計は userId の記録だけが対象なので他人のデータは混ざらない
	// (そのデッキを使った本人の記録が無ければ 0 件になる)。
	// 先攻・後攻のゲームの成績も数える(画面の API は使わないので、数えるほうを呼ぶのはここだけ)。
	stat, err := u.opponentDeckUsageStatRepository.FindOpponentDeckUsageStatWithTurns(ctx, userId, period, deckId, 0, filter.ExcludeDefaultMatches)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	decks := stat.Decks
	totalDecks := len(decks)
	if limit = clampMcpLimit(limit, McpOpponentDecksDefaultLimit, McpOpponentDecksMaxLimit); len(decks) > limit {
		decks = decks[:limit]
	}

	spriteIds := newMcpSpriteIdSet()
	for _, deck := range decks {
		for _, sprite := range deck.PokemonSprites {
			spriteIds.add(sprite.ID)
		}
	}

	spriteNames, err := u.pokemonSpriteNameRepository.FindNamesByIds(ctx, spriteIds.ids)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return &entity.McpOpponentDeckStats{
		TotalMatches:       stat.TotalMatches,
		MatchesTruncated:   stat.Truncated,
		TotalDecks:         totalDecks,
		Decks:              decks,
		PokemonSpriteNames: spriteNames,
	}, nil
}

func (u *Mcp) GetStatsTrend(
	ctx context.Context,
	userId string,
	filter *entity.McpStatsTrendFilter,
) ([]*entity.StatTrendBucket, error) {
	// 環境の例外イベントは使わない(期間は呼び出し側が決めた日付の範囲だけ)。
	period := repository.StatPeriod{
		From:     filter.From,
		To:       filter.To,
		BaseFrom: filter.From,
		BaseTo:   filter.To,
		Event: repository.StatEventFilter{
			Type:                  filter.EventType,
			OfficialEventCategory: filter.EventCategory,
		},
	}

	// deckId が他人のデッキでも、集計は userId の対戦だけが対象なので他人のデータは混ざらない。
	found, err := u.userStatHistoryRepository.FindUserStatTrend(ctx, userId, filter.Unit, period, filter.DeckId, filter.ExcludeDefaultMatches)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	const dayLayout = "2006-01-02"
	byStart := make(map[string]*entity.StatTrendBucket, len(found))
	for _, bucket := range found {
		byStart[bucket.Start.Format(dayLayout)] = bucket
	}

	// 対戦の無い区切りも 0 件の行として返す。抜けていると、AI は「その月は対戦が無かった」のか
	// 「返ってこなかった」のかを見分けられない。区切りの数は呼び出し側が上限までに絞ってある。
	buckets := []*entity.StatTrendBucket{}
	used := 0
	for start := filter.From; start.Before(filter.To); start = entity.McpStatsTrendNextBucket(filter.Unit, start) {
		if bucket, ok := byStart[start.Format(dayLayout)]; ok {
			buckets = append(buckets, bucket)
			used++

			continue
		}

		buckets = append(buckets, &entity.StatTrendBucket{Start: start})
	}

	// DB の区切り(DATE_TRUNC)と、ここで並べた区切りがずれると、その対戦は 0 件の行に化けて
	// 誰も気づかない。今の実装ではずれないが、どちらかを変えたときに分かるよう、警告を残す。
	if used != len(byStart) {
		logWarn(ctx, fmt.Errorf("stats trend: %d of %d buckets from the database are outside the requested grid (unit=%s)",
			len(byStart)-used, len(byStart), filter.Unit))
	}

	return buckets, nil
}

func (u *Mcp) ListPeriods(
	ctx context.Context,
) (*entity.McpPeriods, error) {
	environments, err := u.environmentRepository.Find(ctx)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	// 「今の環境」「今のシーズン」の決め方は、成績の集計(buildStatPeriod・seasonRange)と同じ問い合わせを使う。
	// 見つからない(マスタがまだ登録されていない)のは異常ではなく、どれにも印を付けないだけ。
	currentEnvironmentId := ""
	currentEnvironment, err := u.environmentRepository.FindByDate(ctx, timeNow())
	if err != nil && !errors.Is(err, apperror.ErrRecordNotFound) {
		logError(ctx, err)
		return nil, err
	}
	if currentEnvironment != nil {
		currentEnvironmentId = currentEnvironment.ID
	}

	seasons, err := u.championshipSeriesRepository.Find(ctx)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	currentSeasonId := ""
	currentSeason, err := u.championshipSeriesRepository.FindByDate(ctx, timeNow().Local())
	if err != nil && !errors.Is(err, apperror.ErrRecordNotFound) {
		logError(ctx, err)
		return nil, err
	}
	if currentSeason != nil {
		currentSeasonId = currentSeason.ID
	}

	periods := &entity.McpPeriods{
		Environments: make([]*entity.McpPeriodOption, 0, len(environments)),
		Seasons:      make([]*entity.McpPeriodOption, 0, len(seasons)),
	}

	// 期間は DATE の列で、時刻 0 時の time.Time で返る。Location を変換せず、その値の年月日を
	// そのまま使う(変換すると前日・翌日にずれる)。
	for _, environment := range environments {
		periods.Environments = append(periods.Environments, &entity.McpPeriodOption{
			ID:      environment.ID,
			Name:    environment.Title,
			From:    environment.FromDate.Format(time.DateOnly),
			To:      environment.ToDate.Format(time.DateOnly),
			Current: environment.ID == currentEnvironmentId,
		})
	}

	for _, season := range seasons {
		periods.Seasons = append(periods.Seasons, &entity.McpPeriodOption{
			// 成績の条件の season は、championship_series.id から接頭辞を除いた識別子(seasonRange を参照)。
			ID:      strings.TrimPrefix(season.ID, championshipSeriesIdPrefix),
			Name:    season.Title,
			From:    season.FromDate.Format(time.DateOnly),
			To:      season.ToDate.Format(time.DateOnly),
			Current: season.ID == currentSeasonId,
		})
	}

	return periods, nil
}

// mcpSpriteIdSet は、名前を引くスプライト ID を重複なく、現れた順に集める。
type mcpSpriteIdSet struct {
	ids  []string
	seen map[string]struct{}
}

func newMcpSpriteIdSet() *mcpSpriteIdSet {
	return &mcpSpriteIdSet{ids: []string{}, seen: map[string]struct{}{}}
}

func (s *mcpSpriteIdSet) add(ids ...string) {
	for _, id := range ids {
		if _, ok := s.seen[id]; ok {
			continue
		}
		s.seen[id] = struct{}{}
		s.ids = append(s.ids, id)
	}
}

// mcpPokemonNames はスプライト ID の並びを名前の並びに直す。
// マスタに名前の無い ID は落とす(ID だけ渡しても AI には意味が伝わらない)。
func mcpPokemonNames(spriteIds []string, names map[string]string) []string {
	ret := make([]string, 0, len(spriteIds))
	for _, id := range spriteIds {
		if name := names[id]; name != "" {
			ret = append(ret, name)
		}
	}

	return ret
}

func (u *Mcp) ListMyGymEvents(
	ctx context.Context,
	userId string,
	from time.Time,
	to time.Time,
) (*entity.McpMyGymEvents, error) {
	// 画面のMyジムのパネル(UserGym.FindOfficialEvents)と同じ読み取り。店舗はリポジトリが
	// user_id で絞り、イベントは本人のMyジムの店舗の ID だけで引く。
	gyms, err := u.userGymRepository.FindByUserId(ctx, userId)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	if len(gyms) == 0 {
		return &entity.McpMyGymEvents{Gyms: []*entity.UserGymView{}, Events: []*entity.OfficialEvent{}}, nil
	}

	shopIds := make([]uint, 0, len(gyms))
	for _, gym := range gyms {
		shopIds = append(shopIds, gym.Shop.ID)
	}

	// 店舗は5つまで・期間は 62 日までなので、全件を読んでから切っても数百件で済む。
	events, err := u.officialEventRepository.FindByShopIds(ctx, shopIds, from, to)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	truncated := len(events) > entity.McpMyGymEventsMaxCount
	if truncated {
		events = events[:entity.McpMyGymEventsMaxCount]
	}

	return &entity.McpMyGymEvents{Gyms: gyms, Events: events, EventsTruncated: truncated}, nil
}

func (u *Mcp) GetDesignation(
	ctx context.Context,
	userId string,
	season string,
) (*McpDesignation, error) {
	// 画面の API(controller.Designation.GetByUserId)と同じく、指定が無ければ今のシーズンの
	// 識別子を先に決める(どのシーズンの結果かを AI に返すため)。
	if season == "" {
		current, err := CurrentSeasonLabel(ctx, u.championshipSeriesRepository, timeNow().Local())
		if err != nil {
			logError(ctx, err)
			return nil, err
		}

		season = current
	}

	view, err := u.designationUsecase.GetByUserId(ctx, userId, season)
	if err != nil {
		// GetByUserId が「見つからない」を返すのは、シーズンが championship_series に無いときだけ
		// (プレイヤーズクラブと連携していない・前のシーズンが無いは、エラーにせず扱っている)。
		if errors.Is(err, apperror.ErrRecordNotFound) {
			return nil, apperror.ErrSeasonNotFound
		}

		logError(ctx, err)
		return nil, err
	}

	linked, err := u.isPlayersClubLinked(ctx, userId)
	if err != nil {
		return nil, err
	}

	return &McpDesignation{Season: season, PlayersClubLinked: linked, View: view}, nil
}

func (u *Mcp) GetProfile(
	ctx context.Context,
	userId string,
) (*McpProfile, error) {
	user, err := u.userRepository.FindById(ctx, userId)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	linked, err := u.isPlayersClubLinked(ctx, userId)
	if err != nil {
		return nil, err
	}

	return &McpProfile{User: user, PlayersClubLinked: linked}, nil
}

// isPlayersClubLinked は userId がプレイヤーズクラブと連携しているか(有効な紐付けがあるか)を返す。
// 紐付けが無いのはエラーではない。プレイヤーIDそのものは外へ出さないので、有無だけを返す。
func (u *Mcp) isPlayersClubLinked(ctx context.Context, userId string) (bool, error) {
	if _, err := u.userPlayerRepository.FindByUserId(ctx, userId); err != nil {
		if errors.Is(err, apperror.ErrRecordNotFound) {
			return false, nil
		}

		logError(ctx, err)
		return false, err
	}

	return true, nil
}

func (u *Mcp) GetDesignationDistribution(
	ctx context.Context,
	season string,
) (*McpDesignationDistribution, error) {
	// 持ち置きはシーズンの識別子ごとなので、指定が無ければ今のシーズンを先に決める
	// (シーズンの変わり目に、前のシーズンの結果を返し続けないため)。
	if season == "" {
		current, err := CurrentSeasonLabel(ctx, u.championshipSeriesRepository, timeNow().Local())
		if err != nil {
			logError(ctx, err)
			return nil, err
		}

		season = current
	}

	u.designationDistributionMu.Lock()
	entry := u.designationDistributions[season]
	if entry != nil {
		select {
		case <-entry.ready:
			// 集計済み。期限が切れていたら捨てて、下で集計し直す。
			if !timeNow().Before(entry.expiresAt) {
				entry = nil
			}
		default:
			// ほかの呼び出しが集計中。同じ集計を重ねて流さず、終わるのを待つ。
		}
	}

	if entry == nil {
		// 集計は別のゴルーチンで流し、始めた呼び出しも、ほかの呼び出しと同じように終わるのを待つ。
		//
		// 以前は始めた呼び出しが自分で集計していたので、枠(controller の同時実行の上限)を待ってから
		// 始めると、待ち(最大 5 秒)+集計の期限(15 秒)のあいだ枠を持ち続けた。別にしておけば、
		// どの呼び出しも自分の要求の期限で戻り、枠を持つ時間はほかのツールと同じ上限に収まる
		// (集計そのものは続き、次の呼び出しが結果を使う)。
		entry = &mcpDesignationDistributionEntry{ready: make(chan struct{})}
		u.designationDistributions[season] = entry

		// 集計は、始めた要求の取り消し・期限から切り離して、専用の期限で流す
		// (McpDesignationDistributionAggregateTimeout を参照。ログに付ける値は引き継ぐ)。
		go u.runDesignationDistributionAggregation(context.WithoutCancel(ctx), season, entry)
	}
	u.designationDistributionMu.Unlock()

	select {
	case <-entry.ready:
		return entry.distribution, entry.err
	case <-ctx.Done():
		// 集計を待っている間に、自分の期限が来た(集計は続いている)。
		// ここで残さないと、集計が長引いたことがログのどこにも出ない
		err := ctx.Err()
		logError(ctx, err)

		return nil, err
	}
}

// runDesignationDistributionAggregation は、season の称号の分布を集計して entry に入れ、
// 待っている呼び出しを起こす。GetDesignationDistribution が別のゴルーチンで呼ぶ。
func (u *Mcp) runDesignationDistributionAggregation(
	ctx context.Context,
	season string,
	entry *mcpDesignationDistributionEntry,
) {
	ctx, cancel := context.WithTimeout(ctx, McpDesignationDistributionAggregateTimeout)
	defer cancel()

	// 集計の途中でパニックしても、待っている呼び出しを起こし、集計中のまま残さない
	// (残ると、そのシーズンの分布がプロセスの再起動まで取れなくなる)。
	// 要求のゴルーチンではないので、ここで受け止めないとプロセスごと落ちる。
	entry.err = errMcpDesignationDistributionAborted
	defer func() {
		if recovered := recover(); recovered != nil {
			logError(ctx, fmt.Errorf("designation distribution aggregation panicked: %v", recovered))
		}

		if entry.err != nil {
			// 失敗(無いシーズン・DB のエラー)は持ち置かない。待っていた呼び出しには同じ失敗を返し、
			// 次の呼び出しで集計し直す。無いシーズンの識別子で表が膨らむことも無い。
			u.designationDistributionMu.Lock()
			if u.designationDistributions[season] == entry {
				delete(u.designationDistributions, season)
			}
			u.designationDistributionMu.Unlock()
		}

		close(entry.ready)
	}()

	distribution, err := u.aggregateDesignationDistribution(ctx, season)
	entry.expiresAt = timeNow().Add(McpDesignationDistributionTTL)
	entry.distribution, entry.err = distribution, err
}

// errMcpDesignationDistributionAborted は、称号の分布の集計が終わらずに打ち切られたときに、
// 同じ集計を待っていた呼び出しへ返すエラー。
var errMcpDesignationDistributionAborted = errors.New("designation distribution aggregation aborted")

// aggregateDesignationDistribution は、season の称号の分布を集計する(持ち置きを使わない)。
func (u *Mcp) aggregateDesignationDistribution(
	ctx context.Context,
	season string,
) (*McpDesignationDistribution, error) {
	stats, err := u.designationUsecase.GetRankStats(ctx, season)
	if err != nil {
		// GetRankStats が「見つからない」を返すのは、シーズンが championship_series に無いときだけ。
		if errors.Is(err, apperror.ErrRecordNotFound) {
			return nil, apperror.ErrSeasonNotFound
		}

		logError(ctx, err)
		return nil, err
	}

	// 集計の結果には段階の番号しか無いので、称号の名前を引いて付ける。
	definitions, err := u.designationUsecase.GetAllDefinitions(ctx)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	counts := make(map[int]int, len(stats.Tiers))
	for _, tier := range stats.Tiers {
		counts[tier.Tier] = tier.UserCount
	}

	tiers := make([]*McpDesignationDistributionTier, 0, len(definitions))
	for _, def := range definitions {
		tiers = append(tiers, &McpDesignationDistributionTier{Designation: def, UserCount: counts[def.Tier]})
	}

	return &McpDesignationDistribution{
		Season:       season,
		AggregatedAt: timeNow(),
		TotalUsers:   stats.TotalUsers,
		Tiers:        tiers,
	}, nil
}

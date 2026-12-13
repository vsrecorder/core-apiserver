package infrastructure

import (
	"context"
	"slices"
	"sort"
	"strings"

	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

type OpponentDeckUsageStat struct {
	db *gorm.DB
	// 一度の集計で読む対戦の上限(entity.OpponentDeckUsageStatMaxMatches。テストだけが小さくする)。
	maxMatches int
}

func NewOpponentDeckUsageStat(
	db *gorm.DB,
) repository.OpponentDeckUsageStatInterface {
	return &OpponentDeckUsageStat{db: db, maxMatches: entity.OpponentDeckUsageStatMaxMatches}
}

type opponentMatchResult struct {
	MatchId    string
	DeckInfo   string
	VictoryFlg bool
	DrawFlg    bool
}

type opponentDeckGroup struct {
	deckInfo string
	// position ASC 順のスプライト。表示スロット固定のため position も保持する。
	sprites []*model.MatchPokemonSprite
	count   int
	wins    int
	draws   int
	// 古い順の勝敗。Seq は rows 全体での通し番号
	results []*entity.OpponentDeckMatchResult
	// 先攻・後攻のゲームの数(頼まれたときだけ数える)
	turns entity.OpponentDeckTurns
}

// opponentMatchTurnResult は、対戦1件のゲームを先攻・後攻で数えたもの。
type opponentMatchTurnResult struct {
	MatchId      string
	GameCount    int
	GoFirstCount int
	GoFirstWins  int
	GoSecondWins int
}

func (i *OpponentDeckUsageStat) FindOpponentDeckUsageStat(
	ctx context.Context,
	userId string,
	period repository.StatPeriod,
	deckId string,
	regulationId uint,
	excludeDefaultMatches bool,
) (*entity.OpponentDeckUsageStat, error) {
	return i.findOpponentDeckUsageStat(ctx, userId, period, deckId, regulationId, excludeDefaultMatches, false)
}

func (i *OpponentDeckUsageStat) FindOpponentDeckUsageStatWithTurns(
	ctx context.Context,
	userId string,
	period repository.StatPeriod,
	deckId string,
	regulationId uint,
	excludeDefaultMatches bool,
) (*entity.OpponentDeckUsageStat, error) {
	return i.findOpponentDeckUsageStat(ctx, userId, period, deckId, regulationId, excludeDefaultMatches, true)
}

// findOpponentDeckUsageStat は相手デッキごとの対戦状況を集計する。
// withTurns が true なら、相手デッキごとの先攻・後攻のゲームの成績(Turns)も数える。
func (i *OpponentDeckUsageStat) findOpponentDeckUsageStat(
	ctx context.Context,
	userId string,
	period repository.StatPeriod,
	deckId string,
	regulationId uint,
	excludeDefaultMatches bool,
	withTurns bool,
) (*entity.OpponentDeckUsageStat, error) {
	var rows []opponentMatchResult

	// matches と records を結合し、対戦相手デッキ名が記録されている対戦を取得する。
	// opponents_deck_info が空の対戦（未記録）は除外する。
	//
	// 並べ替えに使う列も一緒に取る(並べ替えと件数の上限は、下で絞り込みの外側に付ける)。
	// これは下の問い合わせに埋め込む部品で、単独では実行しない(期限は、実行する下の問い合わせに付ける)。
	matched := i.db.Table("matches").
		Select("matches.id AS match_id, matches.opponents_deck_info AS deck_info, matches.victory_flg AS victory_flg, matches.draw_flg AS draw_flg, "+
			"records.event_date AS event_date, records.created_at AS record_created_at, matches.position AS position, matches.created_at AS match_created_at").
		Joins("JOIN records ON matches.record_id = records.id").
		Where(
			"records.user_id = ? AND records.deleted_at IS NULL AND records.ignore_stats_flg = false AND matches.deleted_at IS NULL AND matches.ignore_stats_flg = false AND matches.opponents_deck_info != ''",
			userId,
		)

	// レギュレーション(スタンダード/エクストラ/殿堂)での絞り込み。0 は絞り込みなし。
	if regulationId != 0 {
		matched = matched.Where("records.regulation_id = ?", regulationId)
	}

	// 不戦勝/不戦敗を集計から外す。
	//
	// この分析は「相手デッキが記録されている対戦」だけが対象で、入力画面は不戦を選ぶと
	// 相手デッキ名を消すため、実際には上の opponents_deck_info != '' で既に落ちている
	// (結果は変わらない)。それでも残しているのは、APIを直接叩けば不戦のまま相手デッキ名を
	// 入れられるため。画面側に「不戦勝・不戦敗を除いて集計しています」と断りを出していないのは
	// このため。母数に入りようが無いものを断ると、かえって入りうるように読めてしまう。
	matched = applyExcludeDefaultMatches(matched, excludeDefaultMatches)

	matched = applyStatPeriod(matched, period)
	if deckId != "" {
		// 「自分のデッキ」セレクタは records.deck_id を基準に選択肢を作っている（deck_usage_stat.go参照）。
		// matches.deck_id はマッチ作成時点の値がコピーされたまま更新されないため、
		// 記録後にデッキを変更した場合にズレて対戦相手デッキが見つからなくなる。
		// そのため records.deck_id で絞り込み、選択肢と実データの基準を一致させる。
		matched = matched.Where("records.deck_id = ?", deckId)
	}

	// 読む対戦の数に上限を付ける。対戦の数は作る側で縛っていないので、上限が無いと、対戦を
	// 大量に作り込んだ利用者の集計1回がメモリを対戦の数だけ使う(3万対戦で +36MB を実測。
	// 画面の API と MCP の両方がここを通る)。上限を超えていたら、新しいほうから上限の数だけで
	// 集計し、Truncated で知らせる。超えたかどうかを知るために1件多く読む。
	//
	// 新しい順に取り、あとで古い順へ戻す。古い順は、連勝の数え上げなどで使う MatchResults の
	// Seq の並び(開催日が同じ記録は作成順、記録の中は対戦の並び(position)→作成順)。
	// 最後の match_id は、ここまでが全部同じ対戦の順番を毎回同じにするためのもの。
	//
	// 絞り込みを MATERIALIZED の WITH に入れているのは、並べ替えと LIMIT を足したことで絞り込みの
	// 実行計画が変わらないようにするため(LIMIT があると、PostgreSQL は並べ替えの列の索引を
	// 全利用者ぶん辿る計画を選ぶことがある。WITH の中は LIMIT を知らずに、これまでと同じ計画で動く)。
	if tx := dbWithDeadline(ctx, i.db).Raw(
		"WITH matched AS MATERIALIZED (?) "+
			"SELECT match_id, deck_info, victory_flg, draw_flg FROM matched "+
			"ORDER BY event_date DESC, record_created_at DESC, position DESC, match_created_at DESC, match_id DESC LIMIT ?",
		matched, i.maxMatches+1,
	).Scan(&rows); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	truncated := len(rows) > i.maxMatches
	if truncated {
		rows = rows[:i.maxMatches]
	}

	slices.Reverse(rows)

	if len(rows) == 0 {
		return entity.NewOpponentDeckUsageStat(userId, 0, []*entity.OpponentDeckUsage{}), nil
	}

	matchIds := make([]string, 0, len(rows))
	for _, r := range rows {
		matchIds = append(matchIds, r.MatchId)
	}

	var spriteModels []*model.MatchPokemonSprite
	if tx := dbWithDeadline(ctx, i.db).Where("match_id IN ?", matchIds).Order("position ASC").Find(&spriteModels); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

	// position ASC 順でスプライトモデルを保持する(表示スロット固定に position を使う)
	spritesByMatch := make(map[string][]*model.MatchPokemonSprite, len(rows))
	for _, s := range spriteModels {
		spritesByMatch[s.MatchId] = append(spritesByMatch[s.MatchId], s)
	}

	// 先攻・後攻のゲームの数は、対戦ごとに数えてから相手デッキの行へ足し込む。数え方は使用デッキ別の
	// 集計(deck_usage_stat.go)と同じ(削除済みのゲームは数えず、先攻でないゲームは後攻に数える)。
	// 読む対戦は上で上限の数までに絞ってあるので、ここで読む行もその数まで。
	turnsByMatch := map[string]*opponentMatchTurnResult{}
	if withTurns {
		var turnRows []*opponentMatchTurnResult
		if tx := dbWithDeadline(ctx, i.db).Table("games").
			Select("games.match_id AS match_id, COUNT(games.id) AS game_count, "+
				"SUM(CASE WHEN games.go_first THEN 1 ELSE 0 END) AS go_first_count, "+
				"SUM(CASE WHEN games.go_first AND games.winning_flg THEN 1 ELSE 0 END) AS go_first_wins, "+
				"SUM(CASE WHEN games.go_first = false AND games.winning_flg THEN 1 ELSE 0 END) AS go_second_wins").
			Where("games.match_id IN ? AND games.deleted_at IS NULL", matchIds).
			Group("games.match_id").
			Scan(&turnRows); tx.Error != nil {
			logError(ctx, tx.Error)
			return nil, tx.Error
		}

		for _, row := range turnRows {
			turnsByMatch[row.MatchId] = row
		}
	}

	// デッキ名が同じでも、対戦相手デッキのスプライト構成が異なれば別デッキとして扱う。
	// そのためグループキーはデッキ名とスプライト構成の組み合わせにする。
	groups := make(map[string]*opponentDeckGroup, len(rows))
	order := make([]string, 0, len(rows))
	totalMatches := 0

	for seq, r := range rows {
		sprites := spritesByMatch[r.MatchId]
		// グループキーは position ASC 順のスプライトID列で作る(順序=構成の違いを区別する)
		spriteIds := make([]string, len(sprites))
		for idx, s := range sprites {
			spriteIds[idx] = s.PokemonSpriteId
		}
		key := r.DeckInfo + "|" + strings.Join(spriteIds, ",")

		g, ok := groups[key]
		if !ok {
			g = &opponentDeckGroup{deckInfo: r.DeckInfo, sprites: sprites}
			groups[key] = g
			order = append(order, key)
		}

		if turn, ok := turnsByMatch[r.MatchId]; ok {
			g.turns.GoFirstCount += turn.GoFirstCount
			g.turns.GoFirstWins += turn.GoFirstWins
			g.turns.GoSecondCount += turn.GameCount - turn.GoFirstCount
			g.turns.GoSecondWins += turn.GoSecondWins
		}

		g.count++
		result := entity.OpponentDeckMatchResultLoss
		if r.VictoryFlg {
			g.wins++
			result = entity.OpponentDeckMatchResultWin
		}
		if r.DrawFlg {
			g.draws++
			result = entity.OpponentDeckMatchResultDraw
		}
		g.results = append(g.results, &entity.OpponentDeckMatchResult{Seq: seq, Result: result})
		totalMatches++
	}

	// 出現件数の降順（同数の場合は初出順=対戦日の古い順を維持）にソートする
	sort.SliceStable(order, func(a, b int) bool {
		return groups[order[a]].count > groups[order[b]].count
	})

	decks := make([]*entity.OpponentDeckUsage, 0, len(order))
	for _, key := range order {
		g := groups[key]

		var usageRate float64
		if totalMatches > 0 {
			usageRate = float64(g.count) / float64(totalMatches)
		}

		// 引き分けは負けに数えない。勝率も分母から除外する(勝ち/(勝ち+負け))。
		losses := g.count - g.wins - g.draws
		var winRate float64
		if decided := g.wins + losses; decided > 0 {
			winRate = float64(g.wins) / float64(decided)
		}

		pokemonSprites := make([]*entity.PokemonSprite, 0, len(g.sprites))
		for _, s := range g.sprites {
			pokemonSprites = append(pokemonSprites, entity.NewPokemonSpriteWithPosition(s.PokemonSpriteId, s.Position))
		}

		deck := entity.NewOpponentDeckUsage(g.deckInfo, g.count, usageRate, g.wins, losses, winRate, pokemonSprites)
		deck.MatchResults = g.results
		if withTurns {
			turns := g.turns
			deck.Turns = &turns
		}
		decks = append(decks, deck)
	}

	stat := entity.NewOpponentDeckUsageStat(userId, totalMatches, decks)
	stat.Truncated = truncated

	return stat, nil
}

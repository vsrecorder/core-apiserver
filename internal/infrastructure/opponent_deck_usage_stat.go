package infrastructure

import (
	"context"
	"sort"
	"strings"

	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

type OpponentDeckUsageStat struct {
	db *gorm.DB
}

func NewOpponentDeckUsageStat(
	db *gorm.DB,
) repository.OpponentDeckUsageStatInterface {
	return &OpponentDeckUsageStat{db}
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
}

func (i *OpponentDeckUsageStat) FindOpponentDeckUsageStat(
	ctx context.Context,
	userId string,
	period repository.StatPeriod,
	deckId string,
	regulationId uint,
	excludeDefaultMatches bool,
) (*entity.OpponentDeckUsageStat, error) {
	var rows []opponentMatchResult

	// matches と records を結合し、対戦相手デッキ名が記録されている対戦を全件取得する。
	// opponents_deck_info が空の対戦（未記録）は除外する。
	query := dbWithDeadline(ctx, i.db).Table("matches").
		Select("matches.id AS match_id, matches.opponents_deck_info AS deck_info, matches.victory_flg AS victory_flg, matches.draw_flg AS draw_flg").
		Joins("JOIN records ON matches.record_id = records.id").
		Where(
			"records.user_id = ? AND records.deleted_at IS NULL AND records.ignore_stats_flg = false AND matches.deleted_at IS NULL AND matches.opponents_deck_info != ''",
			userId,
		)

	// レギュレーション(スタンダード/エクストラ/殿堂)での絞り込み。0 は絞り込みなし。
	if regulationId != 0 {
		query = query.Where("records.regulation_id = ?", regulationId)
	}

	// 不戦勝/不戦敗を集計から外す。
	//
	// この分析は「相手デッキが記録されている対戦」だけが対象で、入力画面は不戦を選ぶと
	// 相手デッキ名を消すため、実際には上の opponents_deck_info != '' で既に落ちている
	// (結果は変わらない)。それでも残しているのは、APIを直接叩けば不戦のまま相手デッキ名を
	// 入れられるため。画面側に「不戦勝・不戦敗を除いて集計しています」と断りを出していないのは
	// このため。母数に入りようが無いものを断ると、かえって入りうるように読めてしまう。
	query = applyExcludeDefaultMatches(query, excludeDefaultMatches)

	query = applyStatPeriod(query, period)
	if deckId != "" {
		// 「自分のデッキ」セレクタは records.deck_id を基準に選択肢を作っている（deck_usage_stat.go参照）。
		// matches.deck_id はマッチ作成時点の値がコピーされたまま更新されないため、
		// 記録後にデッキを変更した場合にズレて対戦相手デッキが見つからなくなる。
		// そのため records.deck_id で絞り込み、選択肢と実データの基準を一致させる。
		query = query.Where("records.deck_id = ?", deckId)
	}

	// 対戦の順番を確定させる(連勝の数え上げなどで使う MatchResults の Seq がこの並び)。
	// 開催日が同じ記録は作成順、記録の中は対戦の並び(position)→作成順。
	query = query.Order("records.event_date ASC, records.created_at ASC, matches.position ASC, matches.created_at ASC")

	if tx := query.Scan(&rows); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, tx.Error
	}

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
		decks = append(decks, deck)
	}

	return entity.NewOpponentDeckUsageStat(userId, totalMatches, decks), nil
}

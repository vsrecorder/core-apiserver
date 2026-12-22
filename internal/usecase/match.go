package usecase

import (
	"context"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

type GameParam struct {
	GoFirst             bool
	WinningFlg          bool
	YourPrizeCards      uint
	OpponentsPrizeCards uint
	Memo                string
}

type MatchParam struct {
	RecordId             string
	DeckId               string
	DeckCodeId           string
	UserId               string
	OpponentsUserId      string
	BO3Flg               bool
	GroupMatchFlg        bool
	QualifyingRoundFlg   bool
	FinalTournamentFlg   bool
	DefaultVictoryFlg    bool
	DefaultDefeatFlg     bool
	VictoryFlg           bool
	DrawFlg              bool
	GroupMatchVictoryFlg bool
	OpponentsDeckInfo    string
	Memo                 string
	Games                []*GameParam
	PokemonSprites       []*PokemonSpriteParam
	// TagIds は付与するタグID。NewMatchParam の引数には含めず、controller が
	// param.TagIds に直接設定する(既存の NewMatchParam 呼び出しを壊さないため)。
	TagIds []string
	// IgnoreStatsFlg はこの対戦を戦績集計から外すかどうか。TagIds と同じく controller が直接設定する。
	// nil は「指定なし」で、作成では false(集計に含める)、更新では今の値を引き継ぐ。
	// 更新で false に倒すと、このフラグを知らない呼び出し(開きっぱなしの古い画面など)が
	// 対戦を編集しただけで除外が外れてしまうため、指定があったときだけ書き換える。
	IgnoreStatsFlg *bool
}

func NewGameParam(
	goFirst bool,
	winningFlg bool,
	yourPrizeCards uint,
	opponentsPrizeCards uint,
	memo string,
) *GameParam {
	return &GameParam{
		GoFirst:             goFirst,
		WinningFlg:          winningFlg,
		YourPrizeCards:      yourPrizeCards,
		OpponentsPrizeCards: opponentsPrizeCards,
		Memo:                memo,
	}
}

func NewMatchParam(
	recordId string,
	deckId string,
	deckCodeId string,
	userId string,
	opponentsUserId string,
	bo3Flg bool,
	groupMatchFlg bool,
	qualifyingRoundFlg bool,
	finalTournamentFlg bool,
	defaultVictoryFlg bool,
	defaultDefeatFlg bool,
	victoryFlg bool,
	drawFlg bool,
	groupMatchVictoryFlg bool,
	opponentsDeckInfo string,
	memo string,
	games []*GameParam,
	pokemonSprites []*PokemonSpriteParam,
) *MatchParam {
	return &MatchParam{
		RecordId:             recordId,
		DeckId:               deckId,
		DeckCodeId:           deckCodeId,
		UserId:               userId,
		OpponentsUserId:      opponentsUserId,
		BO3Flg:               bo3Flg,
		GroupMatchFlg:        groupMatchFlg,
		QualifyingRoundFlg:   qualifyingRoundFlg,
		FinalTournamentFlg:   finalTournamentFlg,
		DefaultVictoryFlg:    defaultVictoryFlg,
		DefaultDefeatFlg:     defaultDefeatFlg,
		VictoryFlg:           victoryFlg,
		DrawFlg:              drawFlg,
		GroupMatchVictoryFlg: groupMatchVictoryFlg,
		OpponentsDeckInfo:    opponentsDeckInfo,
		Memo:                 memo,
		Games:                games,
		PokemonSprites:       pokemonSprites,
	}
}

type MatchInterface interface {
	FindById(
		ctx context.Context,
		id string,
	) (*entity.Match, error)

	FindByRecordId(
		ctx context.Context,
		recordId string,
	) ([]*entity.Match, error)

	FindByUserId(
		ctx context.Context,
		userId string,
		limit int,
	) ([]*entity.Match, error)

	// FindNextTries は、userId の対戦メモの「次に試すこと：」の行を、開催日の新しい順に最大 limit 件返す。
	// 開催日が MatchNextTryDays 日より前の記録は含めない。deckId・excludeRecordId は空なら絞らない。
	FindNextTries(
		ctx context.Context,
		userId string,
		deckId string,
		excludeRecordId string,
		limit int,
	) ([]*entity.MatchNextTry, error)

	// FindSummariesByRecordIds は recordIds のうち userId が所有する記録について、
	// 対戦の集計を返す。他人の記録・存在しない記録は結果から除外される。
	FindSummariesByRecordIds(
		ctx context.Context,
		userId string,
		recordIds []string,
	) ([]*entity.MatchSummary, error)

	Create(
		ctx context.Context,
		param *MatchParam,
	) (*entity.Match, error)

	Update(
		ctx context.Context,
		id string,
		param *MatchParam,
	) (*entity.Match, error)

	Delete(
		ctx context.Context,
		id string,
	) error

	Reorder(
		ctx context.Context,
		recordId string,
		orders []*entity.MatchOrder,
	) error
}

// MaxMatchesPerRecord は、1つの記録に入れられる対戦結果の数。
//
// 記録の対戦一覧(GET /records/{id}/matches)や MCP の get_record は、記録の対戦結果を全件まとめて
// 返す。上限が無いと、1つの記録へ対戦結果を大量に作り込むだけで、1回の読み取りが使うメモリと
// 時間をいくらでも大きくできる。大会の1日の対戦は多くても十数戦で、フリー対戦をまとめて
// 付ける使い方でも届かない数にしてある(2026-12-12 の本番は、最大 40 件・99% の記録が 11 件以内)。
// すでに上限を超えている記録があっても、読むこと・直すこと・消すことはできる(足せないだけ)。
const MaxMatchesPerRecord = 100

type Match struct {
	repository       repository.MatchInterface
	recordRepository repository.RecordInterface
	// 対戦のデッキとバージョンは親の記録から取るので、デッキのリポジトリは持たない(useRecordDeck)
	tag                   repository.TagInterface
	badgeEvaluation       BadgeEvaluationInterface
	designationEvaluation DesignationEvaluationInterface
	environmentBadgeEval  EnvironmentBadgeEvaluationInterface
	// transactionManager は対戦結果本体(matches/games)とタグの付与(match_tags)を
	// 1つのトランザクションにまとめるために使う。
	transactionManager repository.TransactionManager
}

func NewMatch(
	repository repository.MatchInterface,
	recordRepository repository.RecordInterface,
	tag repository.TagInterface,
	badgeEvaluation BadgeEvaluationInterface,
	designationEvaluation DesignationEvaluationInterface,
	environmentBadgeEval EnvironmentBadgeEvaluationInterface,
	transactionManager repository.TransactionManager,
) MatchInterface {
	return &Match{repository, recordRepository, tag, badgeEvaluation, designationEvaluation, environmentBadgeEval, transactionManager}
}

/*
 * useRecordDeck は、対戦のデッキとバージョンを、親の記録のものに置き換える。
 *
 * 対戦はデッキを自分の列にも持つが、画面に対戦ごとにデッキを選ぶ欄は無く、作るときに記録の値を
 * 写すだけだった(webapp の CreateMatchModal)。クライアントが送った値を使うと、記録とずれたままの
 * 値(編集の画面は今の対戦の値を送り直す)や、削除済みのバージョンが残り続ける(2026-12-17 に本番で
 * 1,907 件がずれ、44 件は削除済みを指して編集の保存が 404 になっていた)。
 * 記録の値は記録の保存のときに持ち主を確かめてあるので、ここで確かめ直す必要は無い。
 * 記録のデッキを変えたときに対戦をそろえるのは、infrastructure の Record.Save。
 */
func useRecordDeck(param *MatchParam, record *entity.Record) {
	param.DeckId = record.DeckId
	param.DeckCodeId = record.DeckCodeId
}

// syncMatchTags は対戦結果について、userId が付与できる有効なタグ(自分のタグ or
// プリセット)だけを残して match_tags を更新し、付与後のタグを返す。
// 挙動は Deck.syncDeckTags と同じ。
func (u *Match) syncMatchTags(
	ctx context.Context,
	matchId string,
	userId string,
	tagIds []string,
) ([]*entity.Tag, error) {
	tags, err := u.tag.FindAttachableByIds(ctx, tagIds, userId)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	// FindAttachableByIds の戻り順は不定なので、付与順(tagIds)に整列してから採番する。
	orderedTags, attachableTagIds := orderAttachableTagsByIds(tags, tagIds)

	if err := u.tag.ReplaceMatchTags(ctx, matchId, attachableTagIds); err != nil {
		logError(ctx, err)
		return nil, err
	}

	return orderedTags, nil
}

func (u *Match) FindById(
	ctx context.Context,
	id string,
) (*entity.Match, error) {
	match, err := u.repository.FindById(ctx, id)

	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return match, nil
}

func (u *Match) FindByRecordId(
	ctx context.Context,
	recordId string,
) ([]*entity.Match, error) {
	matches, err := u.repository.FindByRecordId(ctx, recordId)

	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return matches, nil
}

func (u *Match) FindByUserId(
	ctx context.Context,
	userId string,
	limit int,
) ([]*entity.Match, error) {
	matches, err := u.repository.FindByUserId(ctx, userId, limit)

	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return matches, nil
}

func (u *Match) FindSummariesByRecordIds(
	ctx context.Context,
	userId string,
	recordIds []string,
) ([]*entity.MatchSummary, error) {
	summaries, err := u.repository.FindSummariesByRecordIds(ctx, userId, recordIds)

	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return summaries, nil
}

// validateMatchParam は対戦結果の整合性を domain 層の共通関数で検証する。
// controller の middleware と同じルールを使い、middleware を通らない経路でも
// 不整合なデータが保存されないようにする。
func validateMatchParam(param *MatchParam) error {
	gameWinningFlgs := make([]bool, 0, len(param.Games))
	for _, g := range param.Games {
		gameWinningFlgs = append(gameWinningFlgs, g.WinningFlg)
	}

	if !entity.IsValidMatchResult(entity.MatchResultInput{
		BO3Flg:               param.BO3Flg,
		GroupMatchFlg:        param.GroupMatchFlg,
		DefaultVictoryFlg:    param.DefaultVictoryFlg,
		DefaultDefeatFlg:     param.DefaultDefeatFlg,
		VictoryFlg:           param.VictoryFlg,
		DrawFlg:              param.DrawFlg,
		GroupMatchVictoryFlg: param.GroupMatchVictoryFlg,
		GameWinningFlgs:      gameWinningFlgs,
	}) {
		return apperror.ErrInvalidMatch
	}

	return nil
}

func (u *Match) Create(
	ctx context.Context,
	param *MatchParam,
) (*entity.Match, error) {
	if err := validateMatchParam(param); err != nil {
		logError(ctx, err)
		return nil, err
	}

	// 対戦結果を紐づける記録は本人のものに限る。他人の記録に対戦結果を混ぜられると、
	// その人の記録の対戦一覧・集計に他人の対戦が現れる。
	// 親recordは後段の環境バッジの判定でも使うため、ここで1度だけ取得しておく。
	// 他人の記録は「存在しない」として扱い、IDの存在を教えない(ownership.go と同じ方針)。
	record, err := u.recordRepository.FindById(ctx, param.RecordId)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}
	if record.UserId != param.UserId {
		return nil, apperror.ErrRecordNotFound
	}

	// 対戦のデッキとバージョンは記録から取る(useRecordDeck を参照)
	useRecordDeck(param, record)

	matchId, err := generateId()
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	// 称号のtier変化を対戦結果作成の前後で比較するため、保存前の時点で取得しておく。
	// 称号の「記録数」条件は対戦結果が1件以上紐づく記録のみをカウントするため、
	// 記録作成時点ではなく対戦結果作成時点でtierが上がることが多い。
	beforeTier, tierErr := u.designationEvaluation.CurrentTier(ctx, param.UserId)

	createdAt := time.Now().Local()

	var games []*entity.Game
	for _, game := range param.Games {
		gameId, err := generateId()
		if err != nil {
			logError(ctx, err)
			return nil, err
		}

		createdAt := time.Now().Local()

		games = append(
			games,
			entity.NewGame(
				gameId,
				createdAt,
				matchId,
				param.UserId,
				game.GoFirst,
				game.WinningFlg,
				game.YourPrizeCards,
				game.OpponentsPrizeCards,
				game.Memo,
			),
		)
	}

	var pokemonSprites []*entity.PokemonSprite
	for _, pokemonSprite := range param.PokemonSprites {
		pokemonSprites = append(
			pokemonSprites,
			entity.NewPokemonSpriteWithPosition(pokemonSprite.ID, pokemonSprite.Position),
		)
	}

	match := entity.NewMatch(
		matchId,
		createdAt,
		param.RecordId,
		param.DeckId,
		param.DeckCodeId,
		param.UserId,
		param.OpponentsUserId,
		param.BO3Flg,
		param.GroupMatchFlg,
		param.QualifyingRoundFlg,
		param.FinalTournamentFlg,
		param.DefaultVictoryFlg,
		param.DefaultDefeatFlg,
		param.VictoryFlg,
		param.DrawFlg,
		param.GroupMatchVictoryFlg,
		param.OpponentsDeckInfo,
		param.Memo,
		games,
		pokemonSprites,
	)
	match.IgnoreStatsFlg = param.IgnoreStatsFlg != nil && *param.IgnoreStatsFlg

	// 対戦結果本体とタグの付与は別テーブルだが、片方だけ成功して食い違わないよう
	// 1つのトランザクションにまとめる。ここが失敗したときだけ matches に行が残らず、
	// 呼び出し側はそのまま再試行できる。
	if err := u.transactionManager.Do(ctx, func(ctx context.Context) error {
		// 「今の件数を数える」と「1件足す」の間に同じ記録への別の追加が割り込むと、双方が上限未満と
		// 判断して上限を超える。記録単位のロックを取ってから数える(MaxMatchesPerRecord を参照)。
		count, err := u.repository.LockAndCountByRecordId(ctx, param.RecordId)
		if err != nil {
			logError(ctx, err)
			return err
		}
		if count >= MaxMatchesPerRecord {
			return apperror.ErrTooManyMatches
		}

		if err := u.repository.Create(ctx, match); err != nil {
			logError(ctx, err)
			return err
		}

		// タグの付与は対戦結果本体とは別テーブルのため Create とは分けて反映する。
		tags, err := u.syncMatchTags(ctx, match.ID, param.UserId, param.TagIds)
		if err != nil {
			logError(ctx, err)
			return err
		}
		match.Tags = tags

		return nil
	}); err != nil {
		return nil, err
	}

	// ここから先は対戦結果が既に保存されているため、失敗しても作成そのものは成功で返す。
	// エラーにすると、保存できているのに「作成に失敗」と見えてユーザーが作り直し、
	// 同じ対戦結果が二重に登録されてしまう(記録の作成と同じ方針)。

	// 通知一覧はcreated_at DESC(新しい順、同値時はid DESC)で表示されるため、後から
	// 生成した通知ほど上に表示される。作成順序を「ユーザバッジ→環境バッジ→称号/
	// ランクアップ」にすることで、表示順序は下から「ユーザバッジ→環境バッジ→称号/
	// ランクアップ」(=上から称号/ランクアップ→環境バッジ→ユーザバッジ)になる。
	if _, err := u.badgeEvaluation.EvaluateOnMatchCreated(ctx, param.UserId, match); err != nil {
		logError(ctx, err)
	}

	// 環境バッジは公式イベント(OfficialEventId != 0)に紐づく記録のみを対象とする。
	// 環境判定も「対戦結果を入力した日時」ではなく「実際に対戦した日」(紐づくrecordの
	// event_date)を使いたいため、冒頭で取得した親recordを使う。
	// 公式イベントでない記録の場合は環境バッジの判定自体を行わない。
	//
	// 公式イベントIDも渡すのは、大型大会のように開催日から引いた環境と実際の対戦環境が
	// ズレるイベントがあるため(ResolveEnvironmentForOfficialEvent 参照)。
	if record.OfficialEventId != 0 {
		basisTime := RecordBasisTime(record.EventDate, record.CreatedAt)

		if _, err := u.environmentBadgeEval.EvaluateOnMatchCreated(ctx, param.UserId, match, record.OfficialEventId, basisTime); err != nil {
			logError(ctx, err)
		}
	}

	if tierErr == nil {
		// 通知のcreated_atは対戦日(event_date)ではなく実際の処理時刻を使う。
		// event_dateを使うと登録直後に過去日の対戦を記録した際、他の通知より
		// 過去のcreated_atになり通知の並び順が崩れるため使わない(basisTimeは環境
		// 判定にのみ使う)。
		u.designationEvaluation.NotifyIfTierChanged(ctx, param.UserId, beforeTier, match.CreatedAt)
	}

	return match, nil
}

func (u *Match) Update(
	ctx context.Context,
	id string,
	param *MatchParam,
) (*entity.Match, error) {
	if err := validateMatchParam(param); err != nil {
		logError(ctx, err)
		return nil, err
	}

	// 指定されたidのMatchを取得
	ret, err := u.repository.FindById(ctx, id)
	if err == apperror.ErrRecordNotFound {
		return nil, err
	} else if err != nil {
		logError(ctx, err)
		return nil, err
	}

	// 更新で record_id を他人の記録へ付け替えられないよう、作成時と同じ検証を行う。
	// 他人の記録は「存在しない」として扱う(ownership.go と同じ方針)。
	record, err := u.recordRepository.FindById(ctx, param.RecordId)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}
	if record.UserId != param.UserId {
		return nil, apperror.ErrRecordNotFound
	}

	// 対戦のデッキとバージョンは記録から取る(useRecordDeck を参照)
	useRecordDeck(param, record)

	var games []*entity.Game

	// len(ret.Games) <= len(param.Games) の場合は新しくGameが追加されている可能性がある
	if len(ret.Games) <= len(param.Games) {
		for i, game := range param.Games {
			if i < len(ret.Games) { // 既存のGameを上書き
				games = append(
					games,
					entity.NewGame(
						ret.Games[i].ID,
						ret.Games[i].CreatedAt,
						id,
						param.UserId,
						game.GoFirst,
						game.WinningFlg,
						game.YourPrizeCards,
						game.OpponentsPrizeCards,
						game.Memo,
					),
				)
			} else { // 新しくGameを追加
				gameId, err := generateId()
				if err != nil {
					logError(ctx, err)
					return nil, err
				}

				createdAt := time.Now().Local()

				games = append(
					games,
					entity.NewGame(
						gameId,
						createdAt,
						id,
						param.UserId,
						game.GoFirst,
						game.WinningFlg,
						game.YourPrizeCards,
						game.OpponentsPrizeCards,
						game.Memo,
					),
				)
			}
		}
	} else { // それ以外(len(ret.Games) > len(param.Games))はGameが削除されている
		for i, game := range param.Games {
			games = append(
				games,
				entity.NewGame(
					ret.Games[i].ID,
					ret.Games[i].CreatedAt,
					id,
					param.UserId,
					game.GoFirst,
					game.WinningFlg,
					game.YourPrizeCards,
					game.OpponentsPrizeCards,
					game.Memo,
				),
			)
		}
	}

	var pokemonSprites []*entity.PokemonSprite
	for _, pokemonSprite := range param.PokemonSprites {
		pokemonSprites = append(
			pokemonSprites,
			entity.NewPokemonSpriteWithPosition(pokemonSprite.ID, pokemonSprite.Position),
		)
	}

	match := entity.NewMatch(
		ret.ID,
		ret.CreatedAt,
		param.RecordId,
		param.DeckId,
		param.DeckCodeId,
		param.UserId,
		param.OpponentsUserId,
		param.BO3Flg,
		param.GroupMatchFlg,
		param.QualifyingRoundFlg,
		param.FinalTournamentFlg,
		param.DefaultVictoryFlg,
		param.DefaultDefeatFlg,
		param.VictoryFlg,
		param.DrawFlg,
		param.GroupMatchVictoryFlg,
		param.OpponentsDeckInfo,
		param.Memo,
		games,
		pokemonSprites,
	)
	// position は通常の更新では変更しないため、既存値を引き継ぐ
	match.Position = ret.Position
	// 集計からの除外は、指定があったときだけ書き換える(MatchParam.IgnoreStatsFlg を参照)
	match.IgnoreStatsFlg = ret.IgnoreStatsFlg
	if param.IgnoreStatsFlg != nil {
		match.IgnoreStatsFlg = *param.IgnoreStatsFlg
	}

	// 本体とタグの付与は別テーブルだが、片方だけ成功して食い違わないよう
	// 1つのトランザクションにまとめる(作成時と同じ方針)。
	if err := u.transactionManager.Do(ctx, func(ctx context.Context) error {
		if err := u.repository.Update(ctx, match); err != nil {
			logError(ctx, err)
			return err
		}

		// タグの付与を param.TagIds の集合に合わせて更新する。
		tags, err := u.syncMatchTags(ctx, match.ID, param.UserId, param.TagIds)
		if err != nil {
			logError(ctx, err)
			return err
		}
		match.Tags = tags

		return nil
	}); err != nil {
		return nil, err
	}

	// 別の記録へ付け替えると、元の記録から対戦結果が外れ(最後の1件なら連続記録に数えられなく
	// なる)、付け替え先の記録には対戦結果が付く。どちらも連続記録を作り直せば反映される。
	// 更新はもう保存済みなので、作り直しの失敗は更新の失敗にしない。
	if ret.RecordId != match.RecordId {
		if err := u.badgeEvaluation.EvaluateOnMatchDeleted(ctx, param.UserId); err != nil {
			logError(ctx, err)
		}
	}

	return match, nil
}

func (u *Match) Delete(
	ctx context.Context,
	id string,
) error {
	match, err := u.repository.FindById(ctx, id)
	if err != nil {
		logError(ctx, err)
		return err
	}

	// 称号のtier変化を削除の前後で比較するため、削除前の時点で取得しておく。
	beforeTier, tierErr := u.designationEvaluation.CurrentTier(ctx, match.UserId)

	if err := u.repository.Delete(ctx, id); err != nil {
		logError(ctx, err)
		return err
	}

	// 記録の最後の対戦結果を消すと、その記録の週は連続記録に数えられなくなる。
	// 削除はもう済んでいるので、作り直しの失敗は削除の失敗にしない。
	if err := u.badgeEvaluation.EvaluateOnMatchDeleted(ctx, match.UserId); err != nil {
		logError(ctx, err)
	}

	if tierErr == nil {
		u.designationEvaluation.NotifyIfTierLost(ctx, match.UserId, beforeTier)
	}

	return nil
}

func (u *Match) Reorder(
	ctx context.Context,
	recordId string,
	orders []*entity.MatchOrder,
) error {
	return u.repository.Reorder(ctx, recordId, orders)
}

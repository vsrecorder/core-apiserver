package usecase

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

type RecordParam struct {
	officialEventId   uint
	tonamelEventId    string
	friendId          string
	unofficialEventId string
	userId            string
	deckId            string
	deckCodeId        string
	eventDate         time.Time
	privateFlg        bool
	ignoreStatsFlg    bool
	regulationId      uint
	tcgMeisterURL     string
	memo              string
	// TagIds は付与するタグID。NewRecordParam の引数には含めず、controller が
	// param.TagIds に直接設定する(既存の NewRecordParam 呼び出しを壊さないため。
	// MatchParam.TagIds と同じ扱い)。
	TagIds []string
}

func NewRecordParam(
	officialEventId uint,
	tonamelEventId string,
	friendId string,
	unofficialEventId string,
	userId string,
	deckId string,
	deckCodeId string,
	eventDate time.Time,
	privateFlg bool,
	ignoreStatsFlg bool,
	regulationId uint,
	tcgMeisterURL string,
	memo string,
) *RecordParam {
	return &RecordParam{
		officialEventId:   officialEventId,
		tonamelEventId:    tonamelEventId,
		friendId:          friendId,
		unofficialEventId: unofficialEventId,
		userId:            userId,
		deckId:            deckId,
		deckCodeId:        deckCodeId,
		eventDate:         eventDate,
		privateFlg:        privateFlg,
		ignoreStatsFlg:    ignoreStatsFlg,
		regulationId:      regulationId,
		tcgMeisterURL:     tcgMeisterURL,
		memo:              memo,
	}
}

type RecordInterface interface {
	FindById(
		ctx context.Context,
		id string,
	) (*entity.Record, error)

	// FindByUserIdWithFilter は uid 自身の記録の一覧を、絞り込みを掛けて返す
	// (repository.RecordInterface.FindByUserIdWithFilter)。
	FindByUserIdWithFilter(
		ctx context.Context,
		uid string,
		filter *entity.RecordListFilter,
		limit int,
		offset int,
		cursorEventDate time.Time,
		cursorCreatedAt time.Time,
	) ([]*entity.Record, error)

	FindByOfficialEventId(
		ctx context.Context,
		officialEventId uint,
		limit int,
		offset int,
	) ([]*entity.Record, error)

	FindByTonamelEventId(
		ctx context.Context,
		tonamelEventId string,
		limit int,
		offset int,
	) ([]*entity.Record, error)

	// FindByDeckCodeId は uid 自身の記録に限って返す
	// (他人のデッキコードIDを指定しても、その人の記録は返らない)。
	FindByDeckCodeId(
		ctx context.Context,
		uid string,
		deckCodeId string,
		limit int,
		offset int,
	) ([]*entity.Record, error)

	Create(
		ctx context.Context,
		param *RecordParam,
	) (*entity.Record, error)

	Update(
		ctx context.Context,
		id string,
		param *RecordParam,
	) (*entity.Record, error)

	Delete(
		ctx context.Context,
		id string,
	) error
}

type Record struct {
	logger     *slog.Logger
	repository repository.RecordInterface
	// deckRepository / deckCodeRepository / unofficialEventRepository は、記録に紐づける
	// deck_id / deck_code_id / unofficial_event_id が本人のものかを保存前に確かめるために使う
	// (ownership.go)。
	deckRepository            repository.DeckInterface
	deckCodeRepository        repository.DeckCodeInterface
	unofficialEventRepository repository.UnofficialEventInterface
	tag                       repository.TagInterface
	badgeEvaluation           BadgeEvaluationInterface
	designationEvaluation     DesignationEvaluationInterface
	// tonamelEventRepo は tonamel.com から大会情報を取得する(HTTP)。
	// tonamelEventStore は取得結果をDBへ保存・参照する。
	// 記録作成時に一度だけ取得して保存し、カレンダー等の参照を外部通信なしにする。
	tonamelEventRepo  repository.TonamelEventInterface
	tonamelEventStore repository.TonamelEventStoreInterface
	// transactionManager は記録本体(records)とタグの付与(record_tags)を
	// 1つのトランザクションにまとめるために使う。
	transactionManager repository.TransactionManager
	// environmentRepo / officialEventEnvironmentRepo は、一覧を対戦環境で絞るときに
	// 環境の範囲(統計と同じ buildStatPeriod)を解決するために使う。
	environmentRepo              repository.EnvironmentInterface
	officialEventEnvironmentRepo repository.OfficialEventEnvironmentInterface
	// championshipSeriesRepo / standardRegulationRepo は、一覧をシーズン・スタンダードレギュレーションで
	// 絞るときに、その期間(統計と同じ from_date〜to_date)を引くために使う。
	championshipSeriesRepo repository.ChampionshipSeriesInterface
	standardRegulationRepo repository.StandardRegulationInterface
	// environmentBadgeEval / matchRepository は、記録の編集で公式イベントや開催日が
	// 変わったときに環境バッジを判定し直すために使う(WithRecordEnvironmentBadge)。
	environmentBadgeEval EnvironmentBadgeEvaluationInterface
	matchRepository      repository.MatchInterface
}

func NewRecord(
	logger *slog.Logger,
	repository repository.RecordInterface,
	deckRepository repository.DeckInterface,
	deckCodeRepository repository.DeckCodeInterface,
	unofficialEventRepository repository.UnofficialEventInterface,
	tag repository.TagInterface,
	badgeEvaluation BadgeEvaluationInterface,
	designationEvaluation DesignationEvaluationInterface,
	tonamelEventRepo repository.TonamelEventInterface,
	tonamelEventStore repository.TonamelEventStoreInterface,
	transactionManager repository.TransactionManager,
	environmentRepo repository.EnvironmentInterface,
	officialEventEnvironmentRepo repository.OfficialEventEnvironmentInterface,
	championshipSeriesRepo repository.ChampionshipSeriesInterface,
	standardRegulationRepo repository.StandardRegulationInterface,
	opts ...RecordOption,
) RecordInterface {
	u := &Record{
		environmentRepo:              environmentRepo,
		officialEventEnvironmentRepo: officialEventEnvironmentRepo,
		championshipSeriesRepo:       championshipSeriesRepo,
		standardRegulationRepo:       standardRegulationRepo,
		logger:                       logger,
		repository:                   repository,
		deckRepository:               deckRepository,
		deckCodeRepository:           deckCodeRepository,
		unofficialEventRepository:    unofficialEventRepository,
		tag:                          tag,
		badgeEvaluation:              badgeEvaluation,
		designationEvaluation:        designationEvaluation,
		tonamelEventRepo:             tonamelEventRepo,
		tonamelEventStore:            tonamelEventStore,
		transactionManager:           transactionManager,
	}
	for _, opt := range opts {
		opt(u)
	}

	return u
}

// RecordOption は NewRecord に任意の依存を渡す。
type RecordOption func(*Record)

// WithRecordEnvironmentBadge は、記録の編集で公式イベントや開催日が変わったときに
// 環境バッジを判定し直すための依存を渡す(Record.evaluateEnvironmentBadge)。
// 渡さなければ判定しない(テストで記録の編集だけを確かめるとき)。
func WithRecordEnvironmentBadge(
	environmentBadgeEval EnvironmentBadgeEvaluationInterface,
	matchRepository repository.MatchInterface,
) RecordOption {
	return func(u *Record) {
		u.environmentBadgeEval = environmentBadgeEval
		u.matchRepository = matchRepository
	}
}

// syncRecordTags は記録について、userId が付与できる有効なタグ(自分のタグ or
// プリセット)だけを残して record_tags を更新し、付与後のタグを返す。
// 挙動は Match.syncMatchTags と同じ。
func (u *Record) syncRecordTags(
	ctx context.Context,
	recordId string,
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

	if err := u.tag.ReplaceRecordTags(ctx, recordId, attachableTagIds); err != nil {
		logError(ctx, err)
		return nil, err
	}

	return orderedTags, nil
}

func (u *Record) FindById(
	ctx context.Context,
	id string,
) (*entity.Record, error) {
	record, err := u.repository.FindById(ctx, id)

	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return record, nil
}

func (u *Record) FindByUserIdWithFilter(
	ctx context.Context,
	uid string,
	filter *entity.RecordListFilter,
	limit int,
	offset int,
	cursorEventDate time.Time,
	cursorCreatedAt time.Time,
) ([]*entity.Record, error) {
	if filter != nil && (filter.Season != "" || filter.StandardRegulationId != "") {
		resolved, err := u.resolveRecordListPeriod(ctx, filter)
		if err != nil {
			return nil, err
		}
		filter = resolved
	}

	if filter != nil && filter.EnvironmentId != "" {
		resolved, err := u.resolveRecordListEnvironment(ctx, filter)
		if err != nil {
			return nil, err
		}
		filter = resolved
	}

	records, err := u.repository.FindByUserIdWithFilter(ctx, uid, filter, limit, offset, cursorEventDate, cursorCreatedAt)

	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return records, nil
}

/*
 * resolveRecordListPeriod は、一覧の絞り込みのシーズン・スタンダードレギュレーションを、それぞれの
 * 期間(統計の season / standard_regulation_id と同じ from_date〜to_date)に解決し、From / To を狭める。
 * 日付の指定(From / To)と同時に指定されていれば、すべての期間の交差になる。交差が空なら From > To になり、
 * リポジトリは0件を返す。呼び出し元の filter は書き換えず、範囲を詰めた写しを返す。
 * 知らないシーズン・レギュレーションなら apperror.ErrSeasonNotFound / ErrStandardRegulationNotFound を返す。
 */
func (u *Record) resolveRecordListPeriod(
	ctx context.Context,
	filter *entity.RecordListFilter,
) (*entity.RecordListFilter, error) {
	resolved := *filter

	// from は含む日、toExclusive は含まない日(翌日0時)。From / To はどちらも含む日で持つ
	narrow := func(from time.Time, toExclusive time.Time) {
		fromDate := from.Format(time.DateOnly)
		toDate := toExclusive.AddDate(0, 0, -1).Format(time.DateOnly)
		// YYYY-MM-DD どうしは文字列の大小が日付の前後と一致する
		if resolved.From == "" || fromDate > resolved.From {
			resolved.From = fromDate
		}
		if resolved.To == "" || toDate < resolved.To {
			resolved.To = toDate
		}
	}

	if filter.Season != "" {
		from, to, err := seasonRange(ctx, u.championshipSeriesRepo, filter.Season, timeNow())
		if err != nil {
			if errors.Is(err, apperror.ErrRecordNotFound) {
				return nil, apperror.ErrSeasonNotFound
			}
			return nil, err
		}
		narrow(from, to)
	}

	if filter.StandardRegulationId != "" {
		reg, err := u.standardRegulationRepo.FindById(ctx, filter.StandardRegulationId)
		if err != nil {
			if errors.Is(err, apperror.ErrRecordNotFound) {
				return nil, apperror.ErrStandardRegulationNotFound
			}
			logError(ctx, err)
			return nil, err
		}
		// to_date は含む日なので、翌日を含まない上限にする(統計の StatPeriodFor と同じ)
		from := time.Date(reg.FromDate.Year(), reg.FromDate.Month(), reg.FromDate.Day(), 0, 0, 0, 0, time.Local)
		to := time.Date(reg.ToDate.Year(), reg.ToDate.Month(), reg.ToDate.Day(), 0, 0, 0, 0, time.Local).AddDate(0, 0, 1)
		narrow(from, to)
	}

	return &resolved, nil
}

/*
 * resolveRecordListEnvironment は、一覧の絞り込みの対戦環境を、環境別の成績と同じ範囲に解決する
 * (buildStatPeriod: いまの環境は終了日で区切らない・開催日と環境がずれる公式イベントの例外を効かせる)。
 * 呼び出し元の filter は書き換えず、範囲を詰めた写しを返す。
 * 知らない環境なら apperror.ErrEnvironmentNotFound を返す。
 */
func (u *Record) resolveRecordListEnvironment(
	ctx context.Context,
	filter *entity.RecordListFilter,
) (*entity.RecordListFilter, error) {
	period, err := buildStatPeriod(ctx, u.environmentRepo, u.officialEventEnvironmentRepo, filter.EnvironmentId, time.Time{}, time.Time{})
	if err != nil {
		if errors.Is(err, apperror.ErrRecordNotFound) {
			return nil, apperror.ErrEnvironmentNotFound
		}
		return nil, err
	}

	// period.From / To は環境の暦日の 0 時(time.Local)。日付だけを渡す
	envPeriod := &entity.RecordListEnvironmentPeriod{
		From:                    period.From.Format(time.DateOnly),
		IncludeOfficialEventIds: period.IncludeOfficialEventIds,
		ExcludeOfficialEventIds: period.ExcludeOfficialEventIds,
	}
	if !period.To.IsZero() {
		envPeriod.To = period.To.Format(time.DateOnly)
	}

	resolved := *filter
	resolved.EnvironmentPeriod = envPeriod
	return &resolved, nil
}

func (u *Record) FindByOfficialEventId(
	ctx context.Context,
	officialEventId uint,
	limit int,
	offset int,
) ([]*entity.Record, error) {
	records, err := u.repository.FindByOfficialEventId(ctx, officialEventId, limit, offset)

	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return records, nil
}

func (u *Record) FindByTonamelEventId(
	ctx context.Context,
	tonamelEventId string,
	limit int,
	offset int,
) ([]*entity.Record, error) {
	records, err := u.repository.FindByTonamelEventId(ctx, tonamelEventId, limit, offset)

	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return records, nil
}

func (u *Record) FindByDeckCodeId(
	ctx context.Context,
	uid string,
	deckCodeId string,
	limit int,
	offset int,
) ([]*entity.Record, error) {
	records, err := u.repository.FindByDeckCodeId(ctx, uid, deckCodeId, limit, offset)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return records, nil
}

// verifyDeckReferences は記録に紐づける deck_id / deck_code_id が本人のものかを確かめる。
// 他人のデッキを参照できると、その人が「記録に使われている」としてデッキを削除できなく
// なる(DeckDeleteAuthorizationMiddleware)など、相手側に影響が出る。
func (u *Record) verifyDeckReferences(ctx context.Context, param *RecordParam) error {
	if err := verifyDeckOwnership(ctx, u.deckRepository, param.userId, param.deckId); err != nil {
		return err
	}

	return verifyDeckCodeOwnership(ctx, u.deckCodeRepository, param.userId, param.deckCodeId)
}

// normalizeAndValidateRecordParam は記録の整合性を domain 層の共通関数で検証する。
// controller の middleware と同じルールを使い、middleware を通らない経路でも
// 不整合な記録が保存されないようにする。
// レギュレーション未指定(0)だけは弾かずに既定値へ寄せる(regulation_id を送らない
// 旧クライアントからの記録作成を、DB側の DEFAULT と同じ扱いで受け付けるため)。
func normalizeAndValidateRecordParam(param *RecordParam) error {
	if !entity.IsValidRecordEventSource(entity.RecordEventSource{
		OfficialEventId:   param.officialEventId,
		TonamelEventId:    param.tonamelEventId,
		FriendId:          param.friendId,
		UnofficialEventId: param.unofficialEventId,
	}) {
		return apperror.ErrInvalidRecord
	}

	param.regulationId = entity.NormalizeRegulationId(param.regulationId)
	if !entity.IsValidRegulationId(param.regulationId) {
		return apperror.ErrInvalidRecord
	}

	if !entity.IsValidRecordEventDate(param.eventDate) {
		return apperror.ErrInvalidRecord
	}

	// Tonamel の大会IDはそのまま外部サイトのURLとDB(VARCHAR(8))に使うため、形式も見る。
	if param.tonamelEventId != "" && !entity.IsValidTonamelEventId(param.tonamelEventId) {
		return apperror.ErrInvalidRecord
	}

	return nil
}

func (u *Record) Create(
	ctx context.Context,
	param *RecordParam,
) (*entity.Record, error) {
	if err := normalizeAndValidateRecordParam(param); err != nil {
		logError(ctx, err)
		return nil, err
	}

	if err := u.verifyDeckReferences(ctx, param); err != nil {
		logError(ctx, err)
		return nil, err
	}

	if err := verifyUnofficialEventOwnership(
		ctx, u.unofficialEventRepository, param.userId, param.unofficialEventId,
	); err != nil {
		logError(ctx, err)
		return nil, err
	}

	id, err := generateId()
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	createdAt := time.Now().Local()

	// 称号のtier変化を記録の前後で比較するため、保存前の時点で取得しておく。
	// シーズン範囲が定まらない等でエラーになった場合は、この記録作成では
	// 称号/ランクの通知判定自体を行わない(記録作成そのものは失敗させない)。
	beforeTier, tierErr := u.designationEvaluation.CurrentTier(ctx, param.userId)

	record := entity.NewRecord(
		id,
		createdAt,
		param.officialEventId,
		param.tonamelEventId,
		param.friendId,
		param.unofficialEventId,
		param.userId,
		param.deckId,
		param.deckCodeId,
		param.eventDate,
		param.privateFlg,
		param.ignoreStatsFlg,
		param.regulationId,
		param.tcgMeisterURL,
		param.memo,
	)
	if param.deckId != "" || param.deckCodeId != "" {
		record.DeckRegisteredAt = &createdAt
	}

	// 記録本体とタグの付与は別テーブルだが、片方だけ成功して食い違わないよう
	// 1つのトランザクションにまとめる。ここが失敗したときだけ records に行が残らず、
	// 呼び出し側はそのまま再試行できる。
	if err := u.transactionManager.Do(ctx, func(ctx context.Context) error {
		if err := u.repository.Save(ctx, record); err != nil {
			logError(ctx, err)
			return err
		}

		// タグの付与は記録本体とは別テーブルのため Save とは分けて反映する。
		tags, err := u.syncRecordTags(ctx, record.ID, param.userId, param.TagIds)
		if err != nil {
			logError(ctx, err)
			return err
		}
		record.Tags = tags

		return nil
	}); err != nil {
		return nil, err
	}

	// ここから先は記録が既に保存されているため、失敗しても記録作成そのものは成功で返す。
	// エラーにすると、保存できているのに「作成に失敗」と見えてユーザーが作り直し、
	// 同じ記録が二重に登録されてしまう(IDはサーバ採番なので重複を防げない)。
	// 取りこぼした集計・通知は cmd/repair-streaks と cmd/backfill-notifications で回復できる。

	// Tonamel記録なら、大会情報をこの時点で一度だけ取得してDBへ保存しておく。
	// カレンダー等はこれを参照するだけで済み、表示のたびに外部サイトを引かずに済む。
	// 外部通信を含むため、上のトランザクションの外で行う。
	u.persistTonamelEvent(ctx, param.tonamelEventId)

	// 通知一覧はcreated_at DESC(新しい順、同値時はid DESC)で表示されるため、後から
	// 生成した通知ほど上に表示される。作成順序を「ユーザバッジ→称号/ランクアップ」に
	// することで、表示順序は下から「ユーザバッジ→称号/ランクアップ」(=上から称号/
	// ランクアップ→ユーザバッジ)になる。
	if _, err := u.badgeEvaluation.EvaluateOnRecordCreated(ctx, param.userId, record); err != nil {
		logError(ctx, err)
	}

	if tierErr == nil {
		// 通知のcreated_atは対戦日(event_date)ではなく実際の処理時刻を使う。
		// event_dateはユーザ登録直後に過去日を入力されると、登録バッジ通知より
		// 過去のcreated_atになり通知の並び順が崩れるため使わない。
		u.designationEvaluation.NotifyIfTierChanged(ctx, param.userId, beforeTier, record.CreatedAt)
	}

	return record, nil
}

// persistTonamelEvent は Tonamel の大会情報を tonamel_events へ保存する。
//
// すべてベストエフォートで、失敗しても記録作成自体は成功させる(大会情報が
// 無くてもタイトル不明として扱えるため。カレンダー側と同じ寛容な方針)。
//   - tonamelEventId が空なら何もしない。
//   - 既に保存済みなら再取得しない(大会情報は不変で全ユーザー共通のため、
//     別のユーザーや過去の記録作成で保存済みなら外部通信を省ける)。
//   - 未保存なら tonamel.com から取得して保存する。
func (u *Record) persistTonamelEvent(
	ctx context.Context,
	tonamelEventId string,
) {
	if tonamelEventId == "" {
		return
	}

	existing, err := u.tonamelEventStore.FindByIds(ctx, []string{tonamelEventId})
	if err != nil {
		u.logger.WarnContext(
			ctx,
			"failed to look up tonamel event before persisting",
			slog.String("tonamel_event_id", tonamelEventId),
			slog.String("error_message", err.Error()),
		)
		return
	}
	if len(existing) > 0 {
		return
	}

	tonamelEvent, err := u.tonamelEventRepo.FindById(ctx, tonamelEventId)
	if err != nil {
		u.logger.WarnContext(
			ctx,
			"failed to fetch tonamel event for persisting",
			slog.String("tonamel_event_id", tonamelEventId),
			slog.String("error_message", err.Error()),
		)
		return
	}

	if err := u.tonamelEventStore.Save(ctx, tonamelEvent); err != nil {
		u.logger.WarnContext(
			ctx,
			"failed to save tonamel event",
			slog.String("tonamel_event_id", tonamelEventId),
			slog.String("error_message", err.Error()),
		)
	}
}

func (u *Record) Update(
	ctx context.Context,
	id string,
	param *RecordParam,
) (*entity.Record, error) {
	if err := normalizeAndValidateRecordParam(param); err != nil {
		logError(ctx, err)
		return nil, err
	}

	// 指定されたidのRecordが存在するか確認
	ret, err := u.repository.FindById(ctx, id)
	if err == apperror.ErrRecordNotFound {
		return nil, err
	} else if err != nil {
		logError(ctx, err)
		return nil, err
	}

	// デッキとバージョンは、付け替えるときだけ確かめる(verifyChangedDeckReferences を参照)。
	if err := verifyChangedDeckReferences(
		ctx, u.deckRepository, u.deckCodeRepository, param.userId,
		param.deckId, ret.DeckId, param.deckCodeId, ret.DeckCodeId,
	); err != nil {
		logError(ctx, err)
		return nil, err
	}

	// 自由形式イベントは、別のイベントへ付け替えるときだけ本人のものかを確かめる。
	// メモやデッキだけの更新でも、クライアントは今の unofficial_event_id をそのまま送ってくる。
	// 毎回確かめると、参照先のイベントが消えている記録(イベントだけ先に消えた等)は、
	// どの項目も更新できなくなる。参照が変わらないなら、この更新で新しく起きる問題は無い。
	if param.unofficialEventId != ret.UnofficialEventId {
		if err := verifyUnofficialEventOwnership(
			ctx, u.unofficialEventRepository, param.userId, param.unofficialEventId,
		); err != nil {
			logError(ctx, err)
			return nil, err
		}
	}

	// 称号のtier変化を更新の前後で比較するため、保存前の時点で取得しておく。
	// デッキ未登録のまま作成した記録に、後からデッキを登録するケースでは、この
	// Updateで初めて称号のrecordカウント対象になりtierが変化しうる(Createと同様)。
	beforeTier, tierErr := u.designationEvaluation.CurrentTier(ctx, param.userId)

	record := entity.NewRecord(
		id,
		ret.CreatedAt,
		param.officialEventId,
		param.tonamelEventId,
		param.friendId,
		param.unofficialEventId,
		param.userId,
		param.deckId,
		param.deckCodeId,
		param.eventDate,
		param.privateFlg,
		param.ignoreStatsFlg,
		param.regulationId,
		param.tcgMeisterURL,
		param.memo,
	)
	// デッキ未登録のまま作成した記録に、後からデッキを登録した瞬間だけ
	// DeckRegisteredAtを更新する。それ以外(既に登録済み/デッキ以外の編集/
	// デッキ未登録のまま)は更新前の値をそのまま引き継ぐ。
	record.DeckRegisteredAt = ret.DeckRegisteredAt
	if record.DeckRegisteredAt == nil && (param.deckId != "" || param.deckCodeId != "") {
		now := time.Now().Local()
		record.DeckRegisteredAt = &now
	}

	// 作成時と同じく、記録本体とタグの付与は1つのトランザクションにまとめる。
	if err := u.transactionManager.Do(ctx, func(ctx context.Context) error {
		if err := u.repository.Save(ctx, record); err != nil {
			logError(ctx, err)
			return err
		}

		// タグの付与を param.TagIds の集合に合わせて更新する。
		tags, err := u.syncRecordTags(ctx, record.ID, param.userId, param.TagIds)
		if err != nil {
			logError(ctx, err)
			return err
		}
		record.Tags = tags

		return nil
	}); err != nil {
		return nil, err
	}

	// 編集で Tonamel記録に変わった/別の大会に付け替えられたケースに追随する。
	// 既に保存済みの大会なら再取得しない(persistTonamelEvent 内で判定)。
	u.persistTonamelEvent(ctx, param.tonamelEventId)

	// 環境バッジは対戦の作成時に判定する。記録をあとから公式イベントに付け替えたり開催日を
	// 動かしたりすると、その記録の対戦は判定を通らないまま残る(2026-12-18 に取りこぼし 2 件)。
	// 公式イベントか開催日が変わったときは、この記録の対戦で判定し直す。
	if record.OfficialEventId != 0 &&
		(ret.OfficialEventId != record.OfficialEventId || !isSameEventDate(ret.EventDate, record.EventDate)) {
		u.evaluateEnvironmentBadge(ctx, record)
	}

	// 対戦日を動かすと週次ストリークの連続週数が変わりうる(週が埋まって伸びることも、
	// 空いて途切れることもある)。Createで使う updateStreak は加算のみの差分更新で
	// 減少を追えないため、削除時と同じく現存する記録からゼロで作り直す。
	// 対戦日が変わらない更新(メモやデッキの編集)では集計結果も変わらないため呼ばない。
	// 削除時と同じ理由で、再計算の失敗は更新自体の失敗にしない(更新はもう保存済み)。
	if !isSameEventDate(ret.EventDate, record.EventDate) {
		if err := u.badgeEvaluation.EvaluateOnRecordUpdated(ctx, param.userId); err != nil {
			logError(ctx, err)
		}
	}

	if tierErr == nil {
		u.designationEvaluation.NotifyIfTierChanged(ctx, param.userId, beforeTier, time.Now().Local())
		u.designationEvaluation.NotifyIfTierLost(ctx, param.userId, beforeTier)
	}

	return record, nil
}

func (u *Record) Delete(
	ctx context.Context,
	id string,
) error {
	record, err := u.repository.FindById(ctx, id)
	if err != nil {
		logError(ctx, err)
		return err
	}

	// 称号のtier変化を削除の前後で比較するため、削除前の時点で取得しておく。
	beforeTier, tierErr := u.designationEvaluation.CurrentTier(ctx, record.UserId)

	if err := u.repository.Delete(ctx, id); err != nil {
		logError(ctx, err)
		return err
	}

	// ストリークの再計算に失敗しても、記録の削除自体は完了しているので成功として返す。
	// ここでエラーにすると、消えているのに「削除に失敗」と見えてしまう。ズレは次の
	// 記録の作成・削除・更新での再計算か、repair-streaks で解消できる。
	if err := u.badgeEvaluation.EvaluateOnRecordDeleted(ctx, record.UserId); err != nil {
		logError(ctx, err)
	}

	if tierErr == nil {
		u.designationEvaluation.NotifyIfTierLost(ctx, record.UserId, beforeTier)
	}

	return nil
}

// evaluateEnvironmentBadge は、記録の対戦のうち最も早く作ったもので環境バッジを判定する。
// 対戦の作成時と同じ判定(EvaluateOnMatchCreated)を使い、取得済みなら何もしない。
// 記録の更新はもう保存済みなので、失敗しても更新の失敗にはしない(記録の作成と同じ方針)。
func (u *Record) evaluateEnvironmentBadge(ctx context.Context, record *entity.Record) {
	if u.environmentBadgeEval == nil || u.matchRepository == nil {
		return
	}

	matches, err := u.matchRepository.FindByRecordId(ctx, record.ID)
	if err != nil {
		logError(ctx, err)
		return
	}

	var first *entity.Match
	for _, match := range matches {
		if first == nil || match.CreatedAt.Before(first.CreatedAt) ||
			(match.CreatedAt.Equal(first.CreatedAt) && match.ID < first.ID) {
			first = match
		}
	}
	if first == nil {
		// 対戦がまだ無ければ、対戦の作成時に判定される
		return
	}

	basisTime := RecordBasisTime(record.EventDate, record.CreatedAt)
	if _, err := u.environmentBadgeEval.EvaluateOnMatchCreated(
		ctx, record.UserId, first, record.OfficialEventId, basisTime,
	); err != nil {
		logError(ctx, err)
	}
}

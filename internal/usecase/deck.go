package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

// MaxFavoriteDecksPerUser は1ユーザがお気に入りにできるデッキの数。
//
// お気に入りは user_favorite_decks テーブルで管理していて、DB側には件数の制約を
// 置いていない。増やすときはこの値を変えるだけでよく、上限を超えた分は
// お気に入りにした日時が古いものから外れる。
const MaxFavoriteDecksPerUser = 1

type DeckCreateParam struct {
	UserId             string
	Name               string
	PrivateFlg         bool
	DeckCode           string
	PrivateDeckCodeFlg bool
	PokemonSprites     []*PokemonSpriteParam
	TagIds             []string
}

func NewDeckCreateParam(
	userId string,
	name string,
	privateFlg bool,
	deckcode string,
	privateDeckCodeFlg bool,
	pokemonSprites []*PokemonSpriteParam,
	tagIds []string,
) *DeckCreateParam {
	return &DeckCreateParam{
		UserId:             userId,
		Name:               name,
		PrivateFlg:         privateFlg,
		DeckCode:           deckcode,
		PrivateDeckCodeFlg: privateDeckCodeFlg,
		PokemonSprites:     pokemonSprites,
		TagIds:             tagIds,
	}
}

type DeckUpdateParam struct {
	Name           string
	PrivateFlg     bool
	PokemonSprites []*PokemonSpriteParam
	TagIds         []string
}

func NewDeckUpdateParam(
	name string,
	privateFlg bool,
	pokemonSprites []*PokemonSpriteParam,
	tagIds []string,
) *DeckUpdateParam {
	return &DeckUpdateParam{
		Name:           name,
		PrivateFlg:     privateFlg,
		PokemonSprites: pokemonSprites,
		TagIds:         tagIds,
	}
}

type DeckInterface interface {
	FindAll(
		ctx context.Context,
		uid string,
		sort string,
	) ([]*entity.Deck, error)

	FindSelectableByUserId(
		ctx context.Context,
		uid string,
	) ([]*entity.SelectableDeck, error)

	FindById(
		ctx context.Context,
		id string,
	) (*entity.Deck, error)

	// FindByUserIdWithFilter は uid のデッキを、絞り込み(filter)を効かせて返す。並びは登録の新しい順で、
	// filter.Sort があればその並び(最近使った順・対戦数の多い順)。
	// archivedFlg が false なら利用中、true ならアーカイブ済み。カーソル(登録の新しい順は cursor、並びを指定した
	// ときは filter.SortCursor)が無ければ offset から取る。
	// 知らない対戦環境・シーズン・スタンダードレギュレーションで絞ろうとしたら
	// apperror.ErrEnvironmentNotFound / ErrSeasonNotFound / ErrStandardRegulationNotFound を返す。
	FindByUserIdWithFilter(
		ctx context.Context,
		uid string,
		archivedFlg bool,
		filter *entity.DeckListFilter,
		limit int,
		offset int,
		cursor time.Time,
	) ([]*entity.Deck, error)

	// CountByUserIdWithFilter は、FindByUserIdWithFilter が同じ条件で返すデッキの件数(続きをすべて辿った
	// ときの合計)を返す。返すエラーは FindByUserIdWithFilter と同じ。
	CountByUserIdWithFilter(
		ctx context.Context,
		uid string,
		archivedFlg bool,
		filter *entity.DeckListFilter,
	) (int, error)

	// FindFilterTagsByUserId は、デッキの一覧の絞り込みで選べるタグ(uid のデッキに付いているタグ)を返す。
	FindFilterTagsByUserId(
		ctx context.Context,
		uid string,
	) ([]*entity.Tag, error)

	Create(
		ctx context.Context,
		param *DeckCreateParam,
	) (*entity.Deck, error)

	Update(
		ctx context.Context,
		id string,
		param *DeckUpdateParam,
	) (*entity.Deck, error)

	Archive(
		ctx context.Context,
		id string,
	) (*entity.Deck, error)

	Unarchive(
		ctx context.Context,
		id string,
	) (*entity.Deck, error)

	Favorite(
		ctx context.Context,
		id string,
	) (*entity.Deck, error)

	Unfavorite(
		ctx context.Context,
		id string,
	) (*entity.Deck, error)

	Delete(
		ctx context.Context,
		id string,
	) error
}

type Deck struct {
	repository         repository.DeckInterface
	deckAsset          repository.DeckAssetInterface
	userFavoriteDeck   repository.UserFavoriteDeckInterface
	tag                repository.TagInterface
	transactionManager repository.TransactionManager
	badgeEvaluation    BadgeEvaluationInterface
	// deckCode はデッキのスプライトを変えたときに、最新バージョンのスプライトを揃えるために使う
	// (deck_sprite_sync.go)。
	deckCode repository.DeckCodeInterface
	// listPeriod は、一覧を「使った期間」(対戦環境・シーズン・スタンダードレギュレーション)で絞るときに、
	// その期間を解決するために使う(WithDeckListPeriod)。渡されていなければ、これらの期間での絞り込みは
	// エラーにする(条件を落として全件を返すと、絞り込んだつもりで全デッキを見ることになるため)。
	listPeriod *recordListPeriodRepos
}

// DeckOption は NewDeck に任意の依存を渡す。
type DeckOption func(*Deck)

// WithDeckListPeriod は、一覧の「使った期間」のうち対戦環境・シーズン・スタンダードレギュレーションを
// 解決するための依存を渡す(記録の一覧と同じ解決。record_list_period.go)。
func WithDeckListPeriod(
	environmentRepo repository.EnvironmentInterface,
	officialEventEnvironmentRepo repository.OfficialEventEnvironmentInterface,
	championshipSeriesRepo repository.ChampionshipSeriesInterface,
	standardRegulationRepo repository.StandardRegulationInterface,
) DeckOption {
	return func(u *Deck) {
		u.listPeriod = &recordListPeriodRepos{
			environment:              environmentRepo,
			officialEventEnvironment: officialEventEnvironmentRepo,
			championshipSeries:       championshipSeriesRepo,
			standardRegulation:       standardRegulationRepo,
		}
	}
}

func NewDeck(
	repository repository.DeckInterface,
	deckAsset repository.DeckAssetInterface,
	userFavoriteDeck repository.UserFavoriteDeckInterface,
	tag repository.TagInterface,
	transactionManager repository.TransactionManager,
	badgeEvaluation BadgeEvaluationInterface,
	deckCode repository.DeckCodeInterface,
	opts ...DeckOption,
) DeckInterface {
	u := &Deck{
		repository:         repository,
		deckAsset:          deckAsset,
		userFavoriteDeck:   userFavoriteDeck,
		tag:                tag,
		transactionManager: transactionManager,
		badgeEvaluation:    badgeEvaluation,
		deckCode:           deckCode,
	}

	for _, opt := range opts {
		opt(u)
	}

	return u
}

// syncDeckTags は付与先について、param で指定されたタグIDのうち userId が付与できる
// 有効なタグ(自分のタグ or プリセット)だけを残して中間テーブルを更新し、付与後のタグを返す。
// 他人のタグIDや存在しないIDは黙って捨てる(フロントからは付与可能なタグしか送られない想定で、
// 不正な値はエラーにせず無視して防御する)。
func (u *Deck) syncDeckTags(
	ctx context.Context,
	deckId string,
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

	if err := u.tag.ReplaceDeckTags(ctx, deckId, attachableTagIds); err != nil {
		logError(ctx, err)
		return nil, err
	}

	return orderedTags, nil
}

// FindAll は uid の利用中のデッキをすべて返す(使用デッキの選択肢など)。sort は並び(entity.DeckAllSortActivity。空なら登録の新しい順)。
func (u *Deck) FindAll(
	ctx context.Context,
	uid string,
	sort string,
) ([]*entity.Deck, error) {
	decks, err := u.repository.FindAll(ctx, uid, sort)

	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return decks, nil
}

// FindSelectableByUserId は記録の一覧の絞り込みで選べるデッキを返す。
func (u *Deck) FindSelectableByUserId(
	ctx context.Context,
	uid string,
) ([]*entity.SelectableDeck, error) {
	decks, err := u.repository.FindSelectableByUserId(ctx, uid)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return decks, nil
}

func (u *Deck) FindById(
	ctx context.Context,
	id string,
) (*entity.Deck, error) {
	deck, err := u.repository.FindById(ctx, id)

	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return deck, nil
}

/*
 * resolveListFilter は、一覧の絞り込みの「使った期間」(filter.UsedPeriod)のシーズン・スタンダードレギュレーション・
 * 対戦環境を、記録の一覧と同じ期間に解決した絞り込みを返す(呼び出し元の filter は書き換えない)。
 * 解決の要らない絞り込みは、そのまま返す。
 */
func (u *Deck) resolveListFilter(
	ctx context.Context,
	filter *entity.DeckListFilter,
) (*entity.DeckListFilter, error) {
	if filter == nil || !filter.UsedPeriod.HasPeriod() {
		return filter, nil
	}

	period := filter.UsedPeriod
	needsResolve := period.Season != "" || period.StandardRegulationId != "" || period.EnvironmentId != ""
	if !needsResolve {
		return filter, nil
	}

	if u.listPeriod == nil {
		err := errors.New("deck list period resolver is not configured")
		logError(ctx, err)
		return nil, err
	}

	resolved, err := u.listPeriod.resolve(ctx, period)
	if err != nil {
		return nil, err
	}

	copied := *filter
	copied.UsedPeriod = resolved

	return &copied, nil
}

/*
 * FindByUserIdWithFilter は uid のデッキを、絞り込み(filter)を効かせて返す(並びは登録の新しい順か、filter.Sort)。
 *
 * 「使った期間」(filter.UsedPeriod)のシーズン・スタンダードレギュレーション・対戦環境は、記録の一覧と同じ
 * 期間に解決してからリポジトリへ渡す(resolveListFilter)。
 */
func (u *Deck) FindByUserIdWithFilter(
	ctx context.Context,
	uid string,
	archivedFlg bool,
	filter *entity.DeckListFilter,
	limit int,
	offset int,
	cursor time.Time,
) ([]*entity.Deck, error) {
	filter, err := u.resolveListFilter(ctx, filter)
	if err != nil {
		return nil, err
	}

	decks, err := u.repository.FindByUserIdWithFilter(ctx, uid, archivedFlg, filter, limit, offset, cursor)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return decks, nil
}

// CountByUserIdWithFilter は、FindByUserIdWithFilter が同じ条件で返すデッキの件数を返す。
// 期間の解決も同じ(片方だけ解決すると、一覧と件数が食い違う)。
func (u *Deck) CountByUserIdWithFilter(
	ctx context.Context,
	uid string,
	archivedFlg bool,
	filter *entity.DeckListFilter,
) (int, error) {
	filter, err := u.resolveListFilter(ctx, filter)
	if err != nil {
		return 0, err
	}

	count, err := u.repository.CountByUserIdWithFilter(ctx, uid, archivedFlg, filter)
	if err != nil {
		logError(ctx, err)
		return 0, err
	}

	return count, nil
}

// FindFilterTagsByUserId は、デッキの一覧の絞り込みで選べるタグ(uid のデッキに付いているタグ)を返す。
func (u *Deck) FindFilterTagsByUserId(
	ctx context.Context,
	uid string,
) ([]*entity.Tag, error) {
	tags, err := u.tag.FindAttachedToDecksByUserId(ctx, uid)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return tags, nil
}

func (u *Deck) Create(
	ctx context.Context,
	param *DeckCreateParam,
) (*entity.Deck, error) {
	deckId, err := generateId()
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	createdAt := time.Now().Local()
	archivedAt := time.Time{}
	favoritedAt := time.Time{}
	LatestDeckCode := entity.NewDeckCode("", time.Time{}, "", "", "", false, "")

	if param.DeckCode != "" {
		deckCodeId, err := generateId()
		if err != nil {
			logError(ctx, err)
			return nil, err
		}

		memo := ""
		LatestDeckCode = entity.NewDeckCode(
			deckCodeId,
			createdAt,
			param.UserId,
			deckId,
			param.DeckCode,
			param.PrivateDeckCodeFlg,
			memo,
		)

		if LatestDeckCode.Code != "" {
			// 先にデッキコードのHTMLページをアップロードする。
			// デッキ画像のアップロードでは、そのデッキコードが存在するか確認することができないが、
			// デッキコードのHTMLページのアップロードでは、デッキコードが正しいかどうかを確認することができるため、
			// 先にデッキコードのHTMLページをアップロードすることで、デッキコードが正しいかどうかを確認することができる。
			// アップロードに失敗した場合はデッキ作成を中止する。
			if err := u.deckAsset.UploadDeckResultHTML(ctx, LatestDeckCode.Code); err != nil {
				logError(ctx, err)
				return nil, err
			}

			if err := u.deckAsset.UploadDeckImage(ctx, LatestDeckCode.Code); err != nil {
				logError(ctx, err)
				return nil, err
			}
		}
	}

	var pokemonSprites []*entity.PokemonSprite
	for _, pokemonSprite := range param.PokemonSprites {
		pokemonSprites = append(
			pokemonSprites,
			entity.NewPokemonSpriteWithPosition(pokemonSprite.ID, pokemonSprite.Position),
		)
	}

	deck := entity.NewDeck(
		deckId,
		createdAt,
		archivedAt,
		favoritedAt,
		param.UserId,
		param.Name,
		param.PrivateFlg,
		LatestDeckCode,
		pokemonSprites,
	)

	// デッキ本体とタグの付与は別テーブルだが、片方だけ成功して食い違わないよう
	// 1つのトランザクションにまとめる。ここが失敗したときだけ decks に行が残らず、
	// 呼び出し側はそのまま再試行できる。
	if err := u.transactionManager.Do(ctx, func(ctx context.Context) error {
		if err := u.repository.Save(ctx, deck); err != nil {
			logError(ctx, err)
			return err
		}

		// タグの付与はデッキ本体とは別テーブルのため Save とは分けて反映する。
		tags, err := u.syncDeckTags(ctx, deck.ID, param.UserId, param.TagIds)
		if err != nil {
			logError(ctx, err)
			return err
		}
		deck.Tags = tags

		// デッキ登録と同時にデッキコード(バージョン)も作られ、かつタグが付与された場合は、
		// 同じタグをそのデッキコードにも付ける。tags は所有権チェック済みのものを流用する。
		if LatestDeckCode.ID != "" && len(tags) > 0 {
			tagIds := make([]string, 0, len(tags))
			for _, tag := range tags {
				tagIds = append(tagIds, tag.ID)
			}
			if err := u.tag.ReplaceDeckCodeTags(ctx, LatestDeckCode.ID, tagIds); err != nil {
				logError(ctx, err)
				return err
			}
			// deck.LatestDeckCode は LatestDeckCode と同じ実体を指すため、レスポンスにも反映される。
			LatestDeckCode.Tags = tags
		}

		// デッキ登録と同時に作られた最初のバージョンにも、デッキと同じスプライトを設定しておく。
		// 未設定のままだとデッキのスプライトで表示されるので見た目は同じだが、あとでデッキの
		// スプライトを変えたときに、このバージョン(とそれを使った記録)の表示まで変わってしまう。
		// どのバージョンも自分のスプライトを持つようにそろえる(既存分は導入時のバックフィルで設定済み)。
		if LatestDeckCode.ID != "" && len(pokemonSprites) > 0 {
			versionSprites := copyPokemonSprites(pokemonSprites)
			if err := u.deckCode.ReplacePokemonSprites(ctx, LatestDeckCode.ID, versionSprites); err != nil {
				logError(ctx, err)
				return err
			}
			LatestDeckCode.PokemonSprites = versionSprites
		}

		return nil
	}); err != nil {
		return nil, err
	}

	// ここから先はデッキが既に保存されているため、失敗しても作成そのものは成功で返す。
	// エラーにすると、保存できているのに「作成に失敗」と見えてユーザーが作り直し、
	// 同じデッキが二重に登録されてしまう(記録・対戦結果の作成と同じ方針)。
	if _, err := u.badgeEvaluation.EvaluateOnDeckCreated(ctx, param.UserId, deck); err != nil {
		logError(ctx, err)
	}

	return deck, nil
}

func (u *Deck) Update(
	ctx context.Context,
	id string,
	param *DeckUpdateParam,
) (*entity.Deck, error) {
	// 指定されたidのDeckが存在するか確認
	ret, err := u.repository.FindById(ctx, id)
	if err == apperror.ErrRecordNotFound {
		return nil, err
	} else if err != nil {
		logError(ctx, err)
		return nil, err
	}

	var pokemonSprites []*entity.PokemonSprite
	for _, pokemonSprite := range param.PokemonSprites {
		pokemonSprites = append(
			pokemonSprites,
			entity.NewPokemonSpriteWithPosition(pokemonSprite.ID, pokemonSprite.Position),
		)
	}

	deck := entity.NewDeck(
		id,
		ret.CreatedAt,
		ret.ArchivedAt,
		ret.FavoritedAt,
		ret.UserId,
		param.Name,
		param.PrivateFlg,
		ret.LatestDeckCode,
		pokemonSprites,
	)

	// 本体とタグの付与は別テーブルだが、片方だけ成功して食い違わないよう
	// 1つのトランザクションにまとめる(作成時と同じ方針)。
	if err := u.transactionManager.Do(ctx, func(ctx context.Context) error {
		if err := u.repository.Save(ctx, deck); err != nil {
			logError(ctx, err)
			return err
		}

		// タグの付与を param.TagIds の集合に合わせて更新する。
		tags, err := u.syncDeckTags(ctx, deck.ID, ret.UserId, param.TagIds)
		if err != nil {
			logError(ctx, err)
			return err
		}
		deck.Tags = tags

		// デッキのタグを変えたら、最新バージョンのタグも同じにする(deck_tag_sync.go)。
		// ret.LatestDeckCode は deck.LatestDeckCode と同じ実体なので、レスポンスにも反映される。
		if err := syncLatestVersionTagsWithDeck(ctx, u.tag, ret.LatestDeckCode, tags); err != nil {
			logError(ctx, err)
			return err
		}

		// デッキのスプライトを変えたら、最新バージョンに設定があればそれも同じにする
		// (デッキと最新バージョンのスプライトを常に揃える。deck_sprite_sync.go)。
		// 最新バージョンが未設定ならデッキのスプライトで表示されるので、何もしなくても揃う。
		// デッキのスプライトを空にしたときは、最新バージョンも未設定に戻る。
		if latest := ret.LatestDeckCode; latest != nil && latest.ID != "" &&
			len(latest.PokemonSprites) > 0 && !samePokemonSprites(latest.PokemonSprites, pokemonSprites) {
			synced := copyPokemonSprites(pokemonSprites)
			if err := u.deckCode.ReplacePokemonSprites(ctx, latest.ID, synced); err != nil {
				logError(ctx, err)
				return err
			}
			// deck.LatestDeckCode は latest と同じ実体を指すため、レスポンスにも反映される。
			latest.PokemonSprites = synced
		}

		return nil
	}); err != nil {
		return nil, err
	}

	return deck, nil
}

func (u *Deck) Archive(
	ctx context.Context,
	id string,
) (*entity.Deck, error) {
	// 指定されたidのDeckが存在するか確認
	ret, err := u.repository.FindById(ctx, id)
	if err == apperror.ErrRecordNotFound {
		return nil, err
	} else if err != nil {
		logError(ctx, err)
		return nil, err
	}

	archivedAt := time.Now().Local()

	// アーカイブしたデッキは一覧の先頭にもデッキ選択にも現れなくなるため、
	// お気に入りも同時に解除する。使わなくなったデッキがお気に入りの枠を
	// 占有し続けるのを防ぐ。
	favoritedAt := time.Time{}

	deck := entity.NewDeck(
		id,
		ret.CreatedAt,
		archivedAt,
		favoritedAt,
		ret.UserId,
		ret.Name,
		ret.PrivateFlg,
		ret.LatestDeckCode,
		ret.PokemonSprites,
	)

	// アーカイブとお気に入りの解除は別テーブルへの更新になるため、
	// 一部だけが成功して食い違わないよう1つのトランザクションにまとめる。
	if err := u.transactionManager.Do(ctx, func(ctx context.Context) error {
		if err := u.repository.Save(ctx, deck); err != nil {
			logError(ctx, err)
			return err
		}

		return u.userFavoriteDeck.Delete(ctx, ret.UserId, id)
	}); err != nil {
		return nil, err
	}

	// アーカイブはタグを変更しないので、読み込んだ付与タグをそのままレスポンスに引き継ぐ。
	deck.Tags = ret.Tags

	return deck, nil
}

func (u *Deck) Unarchive(
	ctx context.Context,
	id string,
) (*entity.Deck, error) {
	// 指定されたidのDeckが存在するか確認
	ret, err := u.repository.FindById(ctx, id)
	if err == apperror.ErrRecordNotFound {
		return nil, err
	} else if err != nil {
		logError(ctx, err)
		return nil, err
	}

	archivedAt := time.Time{}

	// アーカイブ時にお気に入りは解除済み(ret.FavoritedAt はゼロ値)のため、
	// アーカイブ解除でお気に入りが復活することはない。
	deck := entity.NewDeck(
		id,
		ret.CreatedAt,
		archivedAt,
		ret.FavoritedAt,
		ret.UserId,
		ret.Name,
		ret.PrivateFlg,
		ret.LatestDeckCode,
		ret.PokemonSprites,
	)

	if err := u.repository.Save(ctx, deck); err != nil {
		logError(ctx, err)
		return nil, err
	}

	// アーカイブ解除もタグを変更しないので、付与タグをそのまま引き継ぐ。
	deck.Tags = ret.Tags

	return deck, nil
}

// Favorite は指定されたデッキをお気に入りにする。
//
// 上限(MaxFavoriteDecksPerUser)に達している場合は、お気に入りにした日時が
// 最も古いものから外して枠を空ける。上限が1の間はこれが「入れ替え」になり、
// ★を押せば必ず設定できる。上限を増やしてもこの挙動のまま破綻しない。
func (u *Deck) Favorite(
	ctx context.Context,
	id string,
) (*entity.Deck, error) {
	// 指定されたidのDeckが存在するか確認
	ret, err := u.repository.FindById(ctx, id)
	if err == apperror.ErrRecordNotFound {
		return nil, err
	} else if err != nil {
		logError(ctx, err)
		return nil, err
	}

	favoritedAt := time.Now().Local()

	// 件数の確認から追加までを1つのトランザクションで行う。
	// 分けると、同時に2回設定された際に上限を超えて登録され得る。
	if err := u.transactionManager.Do(ctx, func(ctx context.Context) error {
		favorites, err := u.userFavoriteDeck.FindByUserId(ctx, ret.UserId)
		if err != nil {
			logError(ctx, err)
			return err
		}

		for _, favorite := range favorites {
			// 既にお気に入りなら日時を変えない(★の二度押しで順番が変わらないように)
			if favorite.DeckId == id {
				favoritedAt = favorite.CreatedAt
				return nil
			}
		}

		// 1件追加すると上限を超える場合、超える分だけ古いものから外す。
		// favorites は古い順に並んでいる。
		excess := len(favorites) + 1 - MaxFavoriteDecksPerUser
		for i := 0; i < excess && i < len(favorites); i++ {
			if err := u.userFavoriteDeck.Delete(
				ctx, ret.UserId, favorites[i].DeckId,
			); err != nil {
				return err
			}
		}

		return u.userFavoriteDeck.Create(
			ctx,
			entity.NewUserFavoriteDeck(ret.UserId, id, favoritedAt),
		)
	}); err != nil {
		return nil, err
	}

	ret.FavoritedAt = favoritedAt

	return ret, nil
}

// Unfavorite は指定されたデッキのお気に入りを解除する。
func (u *Deck) Unfavorite(
	ctx context.Context,
	id string,
) (*entity.Deck, error) {
	// 指定されたidのDeckが存在するか確認
	ret, err := u.repository.FindById(ctx, id)
	if err == apperror.ErrRecordNotFound {
		return nil, err
	} else if err != nil {
		logError(ctx, err)
		return nil, err
	}

	if err := u.userFavoriteDeck.Delete(ctx, ret.UserId, id); err != nil {
		logError(ctx, err)
		return nil, err
	}

	ret.FavoritedAt = time.Time{}

	return ret, nil
}

func (u *Deck) Delete(
	ctx context.Context,
	id string,
) error {
	if err := u.repository.Delete(ctx, id); err != nil {
		logError(ctx, err)
		return err
	}

	return nil
}

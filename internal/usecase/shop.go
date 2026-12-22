package usecase

import (
	"context"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

const (
	// ShopSearchDefaultLimit は店舗検索で limit の指定が無いときに返す件数。
	// Myジムを選ぶための検索なので、絞り込みを促す程度の件数に留める。
	ShopSearchDefaultLimit = 50

	// ShopSearchMaxLimit は店舗検索で返せる件数の上限。
	// 店舗マスタは数千件あり、上限が無いと全件をJSONにして返せてしまう。
	ShopSearchMaxLimit = 100
)

type ShopInterface interface {
	Find(
		ctx context.Context,
		keyword string,
		limit int,
	) ([]*entity.Shop, error)

	// FindOfficialEvents は店舗と、その店舗で期間内に開催される公式イベントを返す。
	//
	// 記録した直後に「この店の次の予定」を見せて Myジムへの登録を勧めるために使う
	// (SECOND_WEEK_PLAN.md 案A)。まだ登録していない店舗が対象なので、
	// Myジムの予定(UserGym.FindOfficialEvents)とは別に、店舗を指定して引けるようにする。
	// 店舗が実在しない場合は apperror.ErrRecordNotFound を返す。
	FindOfficialEvents(
		ctx context.Context,
		shopId uint,
		startDate time.Time,
		endDate time.Time,
	) (*entity.Shop, []*entity.OfficialEvent, error)
}

type Shop struct {
	repository              repository.ShopInterface
	officialEventRepository repository.OfficialEventInterface
}

func NewShop(
	repository repository.ShopInterface,
	officialEventRepository repository.OfficialEventInterface,
) ShopInterface {
	return &Shop{
		repository:              repository,
		officialEventRepository: officialEventRepository,
	}
}

func (u *Shop) Find(
	ctx context.Context,
	keyword string,
	limit int,
) ([]*entity.Shop, error) {
	if limit <= 0 {
		limit = ShopSearchDefaultLimit
	} else if limit > ShopSearchMaxLimit {
		limit = ShopSearchMaxLimit
	}

	shops, err := u.repository.Find(ctx, keyword, limit)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return shops, nil
}

func (u *Shop) FindOfficialEvents(
	ctx context.Context,
	shopId uint,
	startDate time.Time,
	endDate time.Time,
) (*entity.Shop, []*entity.OfficialEvent, error) {
	// 店舗が無ければイベントも引かない。消えた店舗を「予定0件」と返すと、
	// 呼び出し側が「この店はしばらく予定が無い」と誤って案内してしまう。
	shop, err := u.repository.FindById(ctx, shopId)
	if err != nil {
		logError(ctx, err)
		return nil, nil, err
	}

	officialEvents, err := u.officialEventRepository.FindByShopIds(
		ctx,
		[]uint{shopId},
		startDate,
		endDate,
	)
	if err != nil {
		logError(ctx, err)
		return nil, nil, err
	}

	return shop, officialEvents, nil
}

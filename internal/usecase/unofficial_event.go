package usecase

import (
	"context"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

type UnofficialEventParam struct {
	userId string
	title  string
	date   time.Time
}

func NewUnofficialEventParam(
	userId string,
	title string,
	date time.Time,
) *UnofficialEventParam {
	return &UnofficialEventParam{
		userId: userId,
		title:  title,
		date:   date,
	}
}

type UnofficialEventInterface interface {
	// FindById は viewerUid(未認証なら空文字)に見せてよいイベントだけを返す。
	// 見せてよいのは、持ち主か、公開記録から参照されているイベント。それ以外は存在しない
	// ものと同じく apperror.ErrRecordNotFound にする(IDの存在を教えない)。
	FindById(
		ctx context.Context,
		id string,
		viewerUid string,
	) (*entity.UnofficialEvent, error)

	Create(
		ctx context.Context,
		param *UnofficialEventParam,
	) (*entity.UnofficialEvent, error)

	Update(
		ctx context.Context,
		id string,
		param *UnofficialEventParam,
	) (*entity.UnofficialEvent, error)

	Delete(
		ctx context.Context,
		id string,
	) error
}

type UnofficialEvent struct {
	repository repository.UnofficialEventInterface
}

func NewUnofficialEvent(
	repository repository.UnofficialEventInterface,
) UnofficialEventInterface {
	return &UnofficialEvent{repository}
}

func (u *UnofficialEvent) FindById(
	ctx context.Context,
	id string,
	viewerUid string,
) (*entity.UnofficialEvent, error) {
	unofficialEvent, err := u.repository.FindById(ctx, id)

	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	if viewerUid != "" && unofficialEvent.UserId == viewerUid {
		return unofficialEvent, nil
	}

	// 持ち主以外には、公開記録から参照されているときだけ見せる。以前は誰にでも返しており、
	// 公開していた記録をあとで非公開にしても、以前に見られたIDからイベント名と日付を
	// 読めていた(2026-11-29 に修正)。デッキIDと同じく「IDを知らなければ辿れない」を
	// 防御にしない(AGENTS.md の不変条件)。
	public, err := u.repository.IsReferencedByPublicRecord(ctx, id)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}
	if !public {
		return nil, apperror.ErrRecordNotFound
	}

	return unofficialEvent, nil
}

func (u *UnofficialEvent) Create(
	ctx context.Context,
	param *UnofficialEventParam,
) (*entity.UnofficialEvent, error) {
	id, err := generateId()
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	unofficialEvent := entity.NewUnofficialEvent(
		id,
		param.userId,
		param.title,
		param.date,
	)

	if err := u.repository.Save(ctx, unofficialEvent); err != nil {
		logError(ctx, err)
		return nil, err
	}

	return unofficialEvent, nil
}

func (u *UnofficialEvent) Update(
	ctx context.Context,
	id string,
	param *UnofficialEventParam,
) (*entity.UnofficialEvent, error) {
	// 指定されたidのUnofficialEventが存在するか確認
	ret, err := u.repository.FindById(ctx, id)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	unofficialEvent := entity.NewUnofficialEvent(
		id,
		param.userId,
		param.title,
		param.date,
	)
	// 作成日時は更新対象ではないため、保存済みの値を引き継ぐ
	unofficialEvent.CreatedAt = ret.CreatedAt

	if err := u.repository.Save(ctx, unofficialEvent); err != nil {
		logError(ctx, err)
		return nil, err
	}

	return unofficialEvent, nil
}

func (u *UnofficialEvent) Delete(
	ctx context.Context,
	id string,
) error {
	// 指定されたidのUnofficialEventが存在するか確認
	if _, err := u.repository.FindById(ctx, id); err != nil {
		logError(ctx, err)
		return err
	}

	return u.repository.Delete(ctx, id)
}

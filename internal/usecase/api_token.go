package usecase

import (
	"context"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

// MaxApiTokensPerUser は1ユーザーが同時に持てる、使えるトークン(失効しておらず期限内)の上限。
// 預け先のサービスごとに1本ずつ発行しても数本で足りる。上限が無いと、漏れたときに
// 「どれを止めればよいか」を利用者が追えなくなる。
const MaxApiTokensPerUser = 5

type ApiTokenInterface interface {
	// Find は失効させていないトークンを作成順に返す。期限切れも含む。
	Find(
		ctx context.Context,
		userId string,
	) ([]*entity.ApiToken, error)

	// Create はトークンを発行し、保存した内容と平文を返す。
	//
	// 平文が手に入るのはこの戻り値だけ(DB にはハッシュしか残らない)。呼び出し側は
	// 応答に1回載せたら捨て、ログにも出さないこと。
	// lifetimeDays は entity.IsValidApiTokenLifetimeDays を通した値を渡す。
	// 使えるトークンが上限に達していれば apperror.ErrTooManyApiTokens を返す。
	Create(
		ctx context.Context,
		userId string,
		name string,
		lifetimeDays int,
	) (token *entity.ApiToken, plaintext string, err error)

	// Revoke は本人のトークンを失効させる。既に失効済み・存在しない・他人のものでもエラーにしない。
	Revoke(
		ctx context.Context,
		userId string,
		id string,
	) error
}

type ApiToken struct {
	repository         repository.ApiTokenInterface
	transactionManager repository.TransactionManager
}

func NewApiToken(
	repository repository.ApiTokenInterface,
	transactionManager repository.TransactionManager,
) ApiTokenInterface {
	return &ApiToken{
		repository:         repository,
		transactionManager: transactionManager,
	}
}

func (u *ApiToken) Find(
	ctx context.Context,
	userId string,
) ([]*entity.ApiToken, error) {
	tokens, err := u.repository.FindByUserId(ctx, userId)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return tokens, nil
}

func (u *ApiToken) Create(
	ctx context.Context,
	userId string,
	name string,
	lifetimeDays int,
) (*entity.ApiToken, string, error) {
	now := timeNow()

	id, err := generateId()
	if err != nil {
		logError(ctx, err)
		return nil, "", err
	}

	plaintext, err := entity.GenerateApiToken()
	if err != nil {
		logError(ctx, err)
		return nil, "", err
	}

	token := entity.NewApiToken(
		id,
		now,
		userId,
		name,
		entity.HashApiToken(plaintext),
		entity.ApiTokenHint(plaintext),
		now.Add(time.Duration(lifetimeDays)*24*time.Hour),
	)

	// 「今の本数を数える」と「1本足す」の間に同じユーザの別リクエストが割り込むと、
	// 双方が上限未満と判断して上限を超えて発行できてしまう。1つのトランザクションに
	// まとめたうえで、先頭でユーザ単位のロックを取って直列化する(UserGym.Add と同じ形)。
	if err := u.transactionManager.Do(ctx, func(ctx context.Context) error {
		if err := u.repository.LockByUserId(ctx, userId); err != nil {
			logError(ctx, err)
			return err
		}

		existing, err := u.repository.FindByUserId(ctx, userId)
		if err != nil {
			logError(ctx, err)
			return err
		}

		// 期限切れは数えない。数えると、切れたものを利用者が自分で消すまで発行し直せなくなる。
		usable := 0
		for _, t := range existing {
			if t.IsUsable(now) {
				usable++
			}
		}
		if usable >= MaxApiTokensPerUser {
			return apperror.ErrTooManyApiTokens
		}

		if err := u.repository.Create(ctx, token); err != nil {
			logError(ctx, err)
			return err
		}

		return nil
	}); err != nil {
		return nil, "", err
	}

	return token, plaintext, nil
}

func (u *ApiToken) Revoke(
	ctx context.Context,
	userId string,
	id string,
) error {
	if err := u.repository.RevokeByUserIdAndId(ctx, userId, id, timeNow()); err != nil {
		logError(ctx, err)
		return err
	}

	return nil
}

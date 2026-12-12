package infrastructure

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

type ApiToken struct {
	db *gorm.DB
}

func NewApiToken(
	db *gorm.DB,
) repository.ApiTokenInterface {
	return &ApiToken{db}
}

func newApiTokenEntity(m *model.ApiToken) *entity.ApiToken {
	e := entity.NewApiToken(
		m.ID,
		m.CreatedAt,
		m.UserId,
		m.Name,
		m.TokenHash,
		m.TokenHint,
		m.ExpiresAt,
	)
	e.UpdatedAt = m.UpdatedAt
	if m.RevokedAt != nil {
		e.RevokedAt = *m.RevokedAt
	}
	if m.LastUsedAt != nil {
		e.LastUsedAt = *m.LastUsedAt
	}

	return e
}

// LockByUserId はユーザ単位のアドバイザリロックを取る。
//
// pg_advisory_xact_lock はトランザクションの終了で自動解放されるため、明示的な解放は要らない。
// キーに接頭辞を付けるのは、同じ uid をキーにする他の機能のロック(UserGym.LockByUserId)と
// 待ち合わないようにするため。
func (i *ApiToken) LockByUserId(
	ctx context.Context,
	userId string,
) error {
	if tx := dbFromContext(ctx, i.db).Exec(
		"SELECT pg_advisory_xact_lock(hashtext(?))", "api_tokens:"+userId,
	); tx.Error != nil {
		logError(ctx, tx.Error)
		return tx.Error
	}

	return nil
}

func (i *ApiToken) Create(
	ctx context.Context,
	entity *entity.ApiToken,
) error {
	m := &model.ApiToken{
		ID:        entity.ID,
		CreatedAt: entity.CreatedAt,
		UpdatedAt: entity.UpdatedAt,
		UserId:    entity.UserId,
		Name:      entity.Name,
		TokenHash: entity.TokenHash,
		TokenHint: entity.TokenHint,
		ExpiresAt: entity.ExpiresAt,
	}

	if tx := dbFromContext(ctx, i.db).Create(m); tx.Error != nil {
		logError(ctx, tx.Error)
		return wrapError(tx.Error)
	}

	return nil
}

func (i *ApiToken) FindByUserId(
	ctx context.Context,
	userId string,
) ([]*entity.ApiToken, error) {
	var models []*model.ApiToken

	tx := dbFromContext(ctx, i.db).
		Where("user_id = ? AND revoked_at IS NULL", userId).
		Order("created_at ASC").
		Find(&models)
	if tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, wrapError(tx.Error)
	}

	entities := make([]*entity.ApiToken, 0, len(models))
	for _, m := range models {
		entities = append(entities, newApiTokenEntity(m))
	}

	return entities, nil
}

// FindByTokenHash はハッシュの一致するトークンを1件返す。token_hash には UNIQUE 制約があるため高々1件。
// 失効済みも返すのが FindByUserId との違い(拒否の理由をログに残せるようにするため)。
func (i *ApiToken) FindByTokenHash(
	ctx context.Context,
	tokenHash string,
) (*entity.ApiToken, error) {
	var m model.ApiToken

	// 認証のたびに引くので、ctx の期限(authentication の apiTokenAuthTimeout)で止める。
	// DB が詰まったときに、要求が DB の接続を持ったまま止まり続けないようにするため
	if tx := dbWithDeadline(ctx, dbFromContext(ctx, i.db)).Where("token_hash = ?", tokenHash).First(&m); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, wrapError(tx.Error)
	}

	return newApiTokenEntity(&m), nil
}

// TouchLastUsedAt は最終利用日時を更新する。
//
// updated_at は動かさない(UpdateColumn)。updated_at は「利用者がこのトークンを変更した時刻」で、
// 使われるたびに動くと失効などの変更と区別できなくなる。
func (i *ApiToken) TouchLastUsedAt(
	ctx context.Context,
	id string,
	usedAt time.Time,
	staleBefore time.Time,
) error {
	// FindByTokenHash と同じく、認証の途中で流れるので ctx の期限で止める
	tx := dbWithDeadline(ctx, dbFromContext(ctx, i.db)).Model(&model.ApiToken{}).
		Where("id = ? AND (last_used_at IS NULL OR last_used_at < ?)", id, staleBefore).
		UpdateColumn("last_used_at", usedAt)
	if tx.Error != nil {
		logError(ctx, tx.Error)
		return wrapError(tx.Error)
	}

	return nil
}

// RevokeByUserIdAndId は本人のトークンを失効させる。
// user_id を条件に含めるので、他人のトークンの ID を指定しても何も起きない。
func (i *ApiToken) RevokeByUserIdAndId(
	ctx context.Context,
	userId string,
	id string,
	revokedAt time.Time,
) error {
	tx := dbFromContext(ctx, i.db).Model(&model.ApiToken{}).
		Where("user_id = ? AND id = ? AND revoked_at IS NULL", userId, id).
		Updates(map[string]any{
			"revoked_at": revokedAt,
			"updated_at": revokedAt,
		})
	if tx.Error != nil {
		logError(ctx, tx.Error)
		return wrapError(tx.Error)
	}

	// 失効は冪等な操作として扱い、該当行が無くてもエラーにしない
	return nil
}

// DeleteByUserId は退会時に、そのユーザのトークンを行ごと削除する。
// 退会済みの uid は認証で弾かれるので残っていても使えないが、ハッシュを持ち続ける理由が無い。
func (i *ApiToken) DeleteByUserId(
	ctx context.Context,
	uid string,
) error {
	if tx := dbFromContext(ctx, i.db).Where("user_id = ?", uid).Delete(&model.ApiToken{}); tx.Error != nil {
		logError(ctx, tx.Error)
		return tx.Error
	}

	return nil
}

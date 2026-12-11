package infrastructure

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/infrastructure/model"
)

type User struct {
	db *gorm.DB
}

func NewUser(
	db *gorm.DB,
) repository.UserInterface {
	return &User{db}
}

func (i *User) FindById(
	ctx context.Context,
	id string,
) (*entity.User, error) {
	var model *model.User
	if tx := dbWithDeadline(ctx, i.db).Where("id = ?", id).First(&model); tx.Error != nil {
		logError(ctx, tx.Error)
		return nil, wrapError(tx.Error)
	}

	// Twitter/Googleのアイコン画像を大きくする
	model.ImageURL = normalizeUserImageURL(model.ImageURL)

	user := entity.NewUser(
		model.ID,
		model.CreatedAt,
		model.Name,
		model.ImageURL,
	)

	return user, nil
}

// IsWithdrawn は退会済み(論理削除済み)のユーザーが残っているかを返す。
//
// gorm のソフトデリートにより FindById には deleted_at IS NULL が自動で付くため、
// 退会済みのユーザーは「存在しない」ものとして扱われる。
// 一方 Save の UPDATE にも同じ条件が付くので、退会済みの行に対する作成は
// 0件更新のまま成功してしまう。それを検知できるようにするための確認用。
func (i *User) IsWithdrawn(
	ctx context.Context,
	id string,
) (bool, error) {
	var count int64

	if tx := dbFromContext(ctx, i.db).Unscoped().Model(&model.User{}).
		Where("id = ? AND deleted_at IS NOT NULL", id).
		Count(&count); tx.Error != nil {
		return false, tx.Error
	}

	return count > 0, nil
}

func (i *User) Save(
	ctx context.Context,
	user *entity.User,
) error {
	model := model.NewUser(
		user.ID,
		user.CreatedAt,
		user.Name,
		user.ImageURL,
	)

	if tx := dbFromContext(ctx, i.db).Save(model); tx.Error != nil {
		logError(ctx, tx.Error)
		return tx.Error
	}

	return nil
}

func (i *User) Delete(
	ctx context.Context,
	id string,
) error {
	if tx := dbFromContext(ctx, i.db).Where("id = ?", id).Delete(&model.User{}); tx.Error != nil {
		logError(ctx, tx.Error)
		return tx.Error
	}

	return nil
}

// normalizeUserImageURL はプロバイダから受け取ったアイコンURLを、大きいサイズを指す形に直す。
// X(Twitter)の "_normal"(48px)と Google の "=s96-c"(96px)の指定を外す。
// ユーザの読み取りと、投稿者・いいねした人のアイコン(みんなの公開デッキ)で共通に使う。
func normalizeUserImageURL(imageURL string) string {
	return strings.Replace(strings.Replace(imageURL, "_normal", "", -1), "=s96-c", "", -1)
}

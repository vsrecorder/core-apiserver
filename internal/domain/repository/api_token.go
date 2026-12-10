package repository

import (
	"context"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

type ApiTokenInterface interface {
	// LockByUserId は、そのユーザのトークンの発行を直列化するためのロックを取る。
	// トランザクションの中で呼ぶこと(トランザクションの終了で解放される)。
	LockByUserId(
		ctx context.Context,
		userId string,
	) error

	// Create はトークンを1本保存する。平文は受け取らない(entity はハッシュしか持たない)。
	Create(
		ctx context.Context,
		entity *entity.ApiToken,
	) error

	// FindByUserId は失効させていないトークンを作成順に返す。期限切れは含む
	// (一覧に「期限切れ」として見せ、なぜ使えなくなったかを利用者が分かるようにするため)。
	FindByUserId(
		ctx context.Context,
		userId string,
	) ([]*entity.ApiToken, error)

	// FindByTokenHash はハッシュの一致するトークンを1件返す。失効済み・期限切れも返す
	// (使えるかどうかの判定は呼び出し側が entity.ApiToken.IsUsable で行う)。
	// 見つからなければ apperror.ErrRecordNotFound を返す。
	FindByTokenHash(
		ctx context.Context,
		tokenHash string,
	) (*entity.ApiToken, error)

	// TouchLastUsedAt は最終利用日時を usedAt に更新する。
	// last_used_at が staleBefore より新しい行は書き換えない(読み取りの要求のたびに
	// 書き込みを起こさないため。呼び出し側の判定と二重にしてあるのは、同時に来た要求が
	// どちらも「古い」と判定して重ねて書くのを防ぐため)。
	TouchLastUsedAt(
		ctx context.Context,
		id string,
		usedAt time.Time,
		staleBefore time.Time,
	) error

	// RevokeByUserIdAndId は本人のトークンを失効させる。
	// 既に失効済み・存在しない・他人のものを指定された場合もエラーにしない
	// (失効は冪等な操作として扱い、ID の存在も教えない)。
	RevokeByUserIdAndId(
		ctx context.Context,
		userId string,
		id string,
		revokedAt time.Time,
	) error

	// DeleteByUserId は退会時に、そのユーザのトークンをまとめて削除する。
	// このテーブルは論理削除を持たないため行ごと物理削除する。
	DeleteByUserId(
		ctx context.Context,
		uid string,
	) error
}

package repository

import (
	"context"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

type RecordInterface interface {
	FindById(
		ctx context.Context,
		id string,
	) (*entity.Record, error)

	// FindByUserIdWithFilter は uid の記録の一覧を、絞り込み(filter)を掛けて返す。
	// 並びは対戦した日の新しい順(未設定は最後)、同じ日は作成日時の新しい順。
	// cursorCreatedAt がゼロでなければカーソル(直前のページの最後の記録)の続きを返し、
	// offset は使わない。ゼロなら先頭から offset 件を飛ばして返す。
	//
	// filter.DeckId で絞るときも uid の記録に限る。デッキIDは公開記録などから
	// 他人にも知られうるため、deck_id だけで絞ると他人の非公開記録(メモ等)まで読めてしまう。
	FindByUserIdWithFilter(
		ctx context.Context,
		uid string,
		filter *entity.RecordListFilter,
		limit int,
		offset int,
		cursorEventDate time.Time,
		cursorCreatedAt time.Time,
	) ([]*entity.Record, error)

	// CountByUserIdWithFilter は、FindByUserIdWithFilter が同じ uid・filter で返す記録の件数
	// (続きをすべて辿ったときの合計)を返す。
	// 実装は、どの絞り込みを指定しても user_id = uid の条件を外してはならない。
	CountByUserIdWithFilter(
		ctx context.Context,
		uid string,
		filter *entity.RecordListFilter,
	) (int, error)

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

	// FindByDeckCodeId は uid の記録に限って返す。デッキコードの ID も公開情報から知り得るため
	// (FindByUserIdWithFilter の deck_id と同じ理由)。
	// 記録のデッキ参照は本人のデッキに限られる(usecase が保存時に検証する)ので、
	// 「そのデッキの記録」と「本人のそのデッキの記録」は同じ集合になる。
	FindByDeckCodeId(
		ctx context.Context,
		uid string,
		deckCodeId string,
		limit int,
		offset int,
	) ([]*entity.Record, error)

	// DeleteByUserId は退会時に、そのユーザの記録と、記録に紐づく対戦結果・対局・
	// 自由形式イベントをまとめて論理削除する。
	// 記録を1件ずつ Delete すると記録数(と対戦数)に比例してクエリが増え、
	// 1トランザクションの保持時間がそのまま延びるため、退会処理ではこちらを使う。
	DeleteByUserId(
		ctx context.Context,
		uid string,
	) error

	Save(
		ctx context.Context,
		entity *entity.Record,
	) error

	Delete(
		ctx context.Context,
		id string,
	) error
}

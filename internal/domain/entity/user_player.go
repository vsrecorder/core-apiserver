package entity

import (
	"regexp"
	"time"
)

// プレイヤーズクラブのプレイヤーIDは半角数字10桁(シティリーグ結果の player_id は全件この形)。
var playerIdPattern = regexp.MustCompile(`^[0-9]{10}$`)

// IsValidPlayerId は、プレイヤーIDの形(半角数字10桁)に合っているかを返す。
//
// 実在するか・本人のものかは確かめない(自己申告として受け入れる)。確かめるのは形だけで、
// 桁の打ち間違いや、別のID(バトレコのユーザIDなど)の貼り付けを登録の前に止めるためのもの。
func IsValidPlayerId(playerId string) bool {
	return playerIdPattern.MatchString(playerId)
}

type UserPlayer struct {
	ID        string
	CreatedAt time.Time
	UserId    string
	PlayerId  string
}

func NewUserPlayer(
	id string,
	createdAt time.Time,
	userId string,
	playerId string,
) *UserPlayer {
	return &UserPlayer{
		ID:        id,
		CreatedAt: createdAt,
		UserId:    userId,
		PlayerId:  playerId,
	}
}

// LockedUntil は紐付けの変更が可能になる日時(紐付けから1ヶ月後)を返す。
//
// 形の合わないプレイヤーID(形を確かめる前に登録されたもの)は、シティリーグ結果と
// 結び付くことが無い。1ヶ月待たせる意味が無いので、登録した時点から変更できる扱いにする。
func (e *UserPlayer) LockedUntil() time.Time {
	if !IsValidPlayerId(e.PlayerId) {
		return e.CreatedAt
	}

	return e.CreatedAt.AddDate(0, 1, 0)
}

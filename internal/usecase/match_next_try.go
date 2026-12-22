package usecase

import (
	"context"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// MatchNextTryDays は、「次に試すこと」を見せる記録の開催日の古さの上限(日)。
// いつまでも同じ課題が残らないよう、直近の分だけにする。
const MatchNextTryDays = 30

// matchNextTryNow は今の時刻。テストで日付を固定するために差し替える。
var matchNextTryNow = time.Now

// matchNextTryJST は開催日の暦日を数える時間帯(サーバの TZ に頼らない)。
var matchNextTryJST = time.FixedZone("Asia/Tokyo", 9*60*60)

func (u *Match) FindNextTries(
	ctx context.Context,
	userId string,
	deckId string,
	excludeRecordId string,
	limit int,
) ([]*entity.MatchNextTry, error) {
	// 開催日は JST の暦日なので、今日(JST)から数える
	today := matchNextTryNow().In(matchNextTryJST)
	since := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location()).
		AddDate(0, 0, -MatchNextTryDays)

	return u.repository.FindNextTriesByUserId(ctx, userId, deckId, excludeRecordId, since, limit)
}

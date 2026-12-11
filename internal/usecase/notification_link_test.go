package usecase

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// バッジ・称号・ランクの通知は、押すと称号とバッジのパネルがあるページへ移動する。
// webapp はトレーナー情報のページ(/users)からそれらのパネルを外し、ホームにだけ置いている。
// リンク先を /users に戻すと、通知を押しても獲得したものが見えないページに着く。
func TestNotificationLinkUrl_称号とバッジの通知はホームへ送る(t *testing.T) {
	require.Equal(t, "/", notificationLinkUrlForBadge)
	require.Equal(t, "/", notificationLinkUrlForDesignation)
}

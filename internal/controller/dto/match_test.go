package dto

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// リクエストと応答で同じキーを使っていることの確認。以前はリクエスト側だけ
// opponentes_user_id と綴りを誤っていて、webapp の送る値が黙って捨てられていた。
func TestMatchRequestOpponentsUserIdKey(t *testing.T) {
	t.Run("正常系_opponents_user_idを受け取る", func(t *testing.T) {
		var req MatchRequest
		require.NoError(t, json.Unmarshal([]byte(`{"opponents_user_id":"uid-123"}`), &req))
		require.Equal(t, "uid-123", req.OpponentsUserId)
	})

	t.Run("正常系_応答も同じキーで返す", func(t *testing.T) {
		b, err := json.Marshal(MatchResponse{OpponentsUserId: "uid-123"})
		require.NoError(t, err)

		var m map[string]any
		require.NoError(t, json.Unmarshal(b, &m))
		require.Equal(t, "uid-123", m["opponents_user_id"])
	})
}

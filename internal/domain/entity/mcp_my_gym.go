package entity

// McpMyGymEvents は、利用者のMyジムと、その店舗で期間内に開かれる公式イベント(list_my_gym_events)。
type McpMyGymEvents struct {
	// Gyms は登録した順(古い順)。
	Gyms []*UserGymView
	// Events は開催日・開始時刻の順。McpMyGymEventsMaxCount 件まで。
	Events []*OfficialEvent
	// EventsTruncated は、期間内のイベントが上限を超えて、後ろ(遅い日付)を省いたか。
	EventsTruncated bool
}

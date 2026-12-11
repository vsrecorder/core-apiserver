package entity

import (
	"testing"
	"time"
)

func TestMcpStatsTrendBucketStart(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)
	at := func(year int, month time.Month, day int, hour int) time.Time {
		return time.Date(year, month, day, hour, 0, 0, 0, jst)
	}

	tests := []struct {
		name string
		unit string
		day  time.Time
		want time.Time
	}{
		{"月はその月の1日", McpStatsTrendUnitMonth, at(2026, 12, 12, 15), at(2026, 12, 1, 0)},
		{"月の1日はそのまま", McpStatsTrendUnitMonth, at(2026, 12, 1, 0), at(2026, 12, 1, 0)},
		{"月の末日もその月の1日", McpStatsTrendUnitMonth, at(2026, 12, 31, 23), at(2026, 12, 1, 0)},

		// 2026-12-07 は月曜、12-13 は日曜
		{"週の月曜はそのまま", McpStatsTrendUnitWeek, at(2026, 12, 7, 0), at(2026, 12, 7, 0)},
		{"週の途中はその週の月曜", McpStatsTrendUnitWeek, at(2026, 12, 10, 15), at(2026, 12, 7, 0)},
		// 日曜を週の始まりにすると、画面の週の集計と1日ずれる
		{"日曜は前の月曜からの週に入る", McpStatsTrendUnitWeek, at(2026, 12, 13, 23), at(2026, 12, 7, 0)},
		{"月をまたぐ週は前の月の月曜", McpStatsTrendUnitWeek, at(2026, 12, 2, 9), at(2026, 11, 30, 0)},
		{"年をまたぐ週は前の年の月曜", McpStatsTrendUnitWeek, at(2027, 1, 1, 9), at(2026, 12, 28, 0)},

		// 知らない区切りは月として扱う(検証は呼び出し側の役目)
		{"知らない区切りは月", "day", at(2026, 12, 12, 15), at(2026, 12, 1, 0)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := McpStatsTrendBucketStart(tt.unit, tt.day)

			if !got.Equal(tt.want) {
				t.Errorf("McpStatsTrendBucketStart(%q, %s) = %s, want %s", tt.unit, tt.day, got, tt.want)
			}
			// 渡した日と同じタイムゾーンの 0 時で返す(UTC に直すと、日本時間の暦日とずれる)
			if got.Location() != jst {
				t.Errorf("location = %s, want %s", got.Location(), jst)
			}
		})
	}
}

func TestMcpStatsTrendNextBucket(t *testing.T) {
	day := func(year int, month time.Month, d int) time.Time {
		return time.Date(year, month, d, 0, 0, 0, 0, time.UTC)
	}

	tests := []struct {
		name  string
		unit  string
		start time.Time
		want  time.Time
	}{
		{"月は翌月の1日", McpStatsTrendUnitMonth, day(2026, 11, 1), day(2026, 12, 1)},
		{"12月の次は翌年の1月", McpStatsTrendUnitMonth, day(2026, 12, 1), day(2027, 1, 1)},
		{"週は7日後", McpStatsTrendUnitWeek, day(2026, 12, 7), day(2026, 12, 14)},
		{"週は年をまたぐ", McpStatsTrendUnitWeek, day(2026, 12, 28), day(2027, 1, 4)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := McpStatsTrendNextBucket(tt.unit, tt.start); !got.Equal(tt.want) {
				t.Errorf("McpStatsTrendNextBucket(%q, %s) = %s, want %s", tt.unit, tt.start, got, tt.want)
			}
		})
	}
}

func TestIsValidMcpStatsTrendUnit(t *testing.T) {
	for value, want := range map[string]bool{
		McpStatsTrendUnitMonth: true,
		McpStatsTrendUnitWeek:  true,
		"":                     false,
		"day":                  false,
		"Month":                false,
	} {
		if got := IsValidMcpStatsTrendUnit(value); got != want {
			t.Errorf("IsValidMcpStatsTrendUnit(%q) = %v, want %v", value, got, want)
		}
	}
}

func TestIsValidMcpOfficialEventCategory(t *testing.T) {
	for _, value := range McpOfficialEventCategories {
		if !IsValidMcpOfficialEventCategory(value) {
			t.Errorf("IsValidMcpOfficialEventCategory(%q) = false, want true", value)
		}
	}

	// 部分一致や表記ゆれは受けない(SQL には等号でそのまま渡すので、当たらない値を黙って通さない)
	for _, value := range []string{"", "シティ", "シティリーグ ", "ジムバトル", "cityleague"} {
		if IsValidMcpOfficialEventCategory(value) {
			t.Errorf("IsValidMcpOfficialEventCategory(%q) = true, want false", value)
		}
	}
}

package infrastructure

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

// statPeriodSQL は applyStatPeriod が組み立てるWHERE句を、DryRunでSQL文字列として取り出す。
func statPeriodSQL(t *testing.T, period repository.StatPeriod) (string, []any) {
	t.Helper()

	db, _ := setupSqlmockDB(t)

	var rows []struct{}
	query := db.Session(&gorm.Session{DryRun: true}).Table("records").Select("records.id")
	query = applyStatPeriod(query, period)

	stmt := query.Find(&rows).Statement

	return stmt.SQL.String(), stmt.Vars
}

func TestApplyStatPeriod(t *testing.T) {
	from := time.Date(2026, 7, 31, 0, 0, 0, 0, time.Local)
	to := time.Date(2026, 9, 16, 0, 0, 0, 0, time.Local)

	t.Run("正常系_期間がゼロ値なら絞り込みを付けない", func(t *testing.T) {
		sql, vars := statPeriodSQL(t, repository.StatPeriod{})

		require.NotContains(t, sql, "WHERE")
		require.Empty(t, vars)
	})

	t.Run("正常系_例外イベントが無ければevent_dateの範囲だけで絞る", func(t *testing.T) {
		sql, vars := statPeriodSQL(t, repository.StatPeriod{From: from, To: to, BaseFrom: from, BaseTo: to})

		require.Contains(t, sql, "records.event_date >= $1 AND records.event_date < $2")
		require.NotContains(t, sql, "official_event_id")
		require.Equal(t, []any{from, to}, vars)
	})

	// 開催日は環境の期間内でも、別の環境として登録されているイベントは集計から外す。
	// 公式イベントに紐づかない記録まで落とさないよう、NULL は明示的に許可する
	// (NOT IN は NULL に対して不定になるため)。
	t.Run("正常系_別環境として登録されたイベントを除外する", func(t *testing.T) {
		sql, vars := statPeriodSQL(t, repository.StatPeriod{
			From: from, To: to, BaseFrom: from, BaseTo: to,
			ExcludeOfficialEventIds: []uint{1113193, 1113194},
		})

		require.Contains(t, sql, "records.official_event_id IS NULL OR records.official_event_id NOT IN ($3,$4)")
		require.Equal(t, []any{from, to, uint(1113193), uint(1113194)}, vars)
	})

	// 開催日が環境の期間外でも、その環境として登録されたイベントは拾い直す。
	t.Run("正常系_期間外の例外イベントをORで拾い直す", func(t *testing.T) {
		sql, vars := statPeriodSQL(t, repository.StatPeriod{
			From: from, To: to, BaseFrom: from, BaseTo: to,
			IncludeOfficialEventIds: []uint{1113193},
		})

		require.Contains(t, sql, "OR (records.official_event_id IN ($3)")
		require.Contains(t, sql, "records.event_date >= $4 AND records.event_date < $5")
		require.Equal(t, []any{from, to, uint(1113193), from, to}, vars)
	})

	// 環境以外の条件(week / year_month / season / standard_regulation)は例外イベントにも
	// 効かせる。ここを付け忘れると、期間の交差を指定しているのに環境の全期間から
	// 例外イベントを拾ってしまう。
	t.Run("正常系_拾い直す範囲には環境以外の条件の期間を使う", func(t *testing.T) {
		baseFrom := time.Date(2026, 9, 1, 0, 0, 0, 0, time.Local)
		baseTo := time.Date(2026, 10, 1, 0, 0, 0, 0, time.Local)

		_, vars := statPeriodSQL(t, repository.StatPeriod{
			From: from, To: to, BaseFrom: baseFrom, BaseTo: baseTo,
			IncludeOfficialEventIds: []uint{1113193},
		})

		require.Equal(t, []any{from, to, uint(1113193), baseFrom, baseTo}, vars)
	})

	// 期間の指定が無いときは全期間が対象なので、例外イベントも当然含まれる。
	// ここでORを足すと「例外イベントだけ」に絞られてしまう。
	t.Run("正常系_期間がゼロ値なら例外イベントがあっても絞り込みを付けない", func(t *testing.T) {
		sql, vars := statPeriodSQL(t, repository.StatPeriod{
			IncludeOfficialEventIds: []uint{1113193},
		})

		require.NotContains(t, sql, "WHERE")
		require.Empty(t, vars)
	})
}

// イベントでの絞り込み(repository.StatPeriod.Event)は、成績のどの問い合わせにも applyStatPeriod を
// 通して付く。期間の条件とは別の Where なので、期間の OR(例外イベントの拾い直し)より強く結び付く。
func TestApplyStatPeriod_イベントでの絞り込み(t *testing.T) {
	from := time.Date(2026, 7, 31, 0, 0, 0, 0, time.Local)
	to := time.Date(2026, 9, 16, 0, 0, 0, 0, time.Local)

	const categoryCond = `EXISTS (SELECT 1 FROM official_events stat_oe WHERE stat_oe.id = records.official_event_id AND stat_oe.type_id = $1)`

	t.Run("正常系_種類ごとに記録の列で絞る", func(t *testing.T) {
		tests := []struct {
			eventType string
			cond      string
		}{
			{entity.McpEventTypeOfficial, "WHERE records.official_event_id != 0"},
			{entity.McpEventTypeTonamel, "WHERE records.tonamel_event_id != ''"},
			{entity.McpEventTypeUnofficial, "WHERE records.unofficial_event_id != ''"},
		}

		for _, tt := range tests {
			t.Run(tt.eventType, func(t *testing.T) {
				sql, vars := statPeriodSQL(t, repository.StatPeriod{Event: repository.StatEventFilter{Type: tt.eventType}})

				require.Contains(t, sql, tt.cond)
				require.Empty(t, vars)
			})
		}
	})

	// 知らない種類が届いても、条件を足さないだけで SQL には入れない(検証は controller の役目)。
	t.Run("正常系_知らない種類は条件を足さない", func(t *testing.T) {
		sql, vars := statPeriodSQL(t, repository.StatPeriod{Event: repository.StatEventFilter{Type: "x' OR '1'='1"}})

		require.NotContains(t, sql, "WHERE")
		require.Empty(t, vars)
	})

	// 期間が無くても(全期間でも)イベントの絞り込みは付く。ここを期間の早期 return の後ろに置くと、
	// 全期間のときだけ絞り込みが黙って外れる。
	t.Run("正常系_期間がゼロ値でも種別で絞る", func(t *testing.T) {
		sql, vars := statPeriodSQL(t, repository.StatPeriod{
			Event: repository.StatEventFilter{OfficialEventCategory: "シティリーグ"},
		})

		require.Contains(t, sql, "WHERE "+categoryCond)
		require.Equal(t, []any{uint(2)}, vars)
	})

	// 引数は種別の名前だが、問い合わせは公式の種別の ID で絞る(名前は公式サイトの表記で、変わり得る)。
	t.Run("正常系_種別は名前ごとに決まった種別のIDで絞る", func(t *testing.T) {
		want := map[string]uint{
			"大型大会": 1, "シティリーグ": 2, "トレーナーズリーグ": 3, "ジムイベント": 4, "オーガナイザーイベント": 6, "その他": 7,
		}
		require.Len(t, entity.McpOfficialEventCategories, len(want))

		for _, category := range entity.McpOfficialEventCategories {
			_, vars := statPeriodSQL(t, repository.StatPeriod{
				Event: repository.StatEventFilter{OfficialEventCategory: category},
			})

			require.Equal(t, []any{want[category]}, vars, category)
		}
	})

	// 知らない名前が届いたら、どの記録にも当たらない ID(0)で絞る。条件を外して全件を返すことはしない。
	t.Run("正常系_知らない種別はどの記録にも当たらない", func(t *testing.T) {
		sql, vars := statPeriodSQL(t, repository.StatPeriod{
			Event: repository.StatEventFilter{OfficialEventCategory: "ジムバトル"},
		})

		require.Contains(t, sql, "WHERE "+categoryCond)
		require.Equal(t, []any{uint(0)}, vars)
	})

	t.Run("正常系_種類と種別は両方とも付く", func(t *testing.T) {
		sql, vars := statPeriodSQL(t, repository.StatPeriod{
			Event: repository.StatEventFilter{Type: entity.McpEventTypeOfficial, OfficialEventCategory: "ジムイベント"},
		})

		// 条件が複数あるとき、GORM は AND を含む条件を括弧で包む
		require.Contains(t, sql, "WHERE records.official_event_id != 0 AND ("+categoryCond+")")
		require.Equal(t, []any{uint(4)}, vars)
	})

	// 例外イベントを拾い直す OR は括弧で包まれ、イベントの絞り込みとは AND で結び付く。
	// 括弧が外れると、種別で絞っているのに例外イベントの記録が種別に関係なく混ざる。
	t.Run("正常系_期間のORより強く結び付く", func(t *testing.T) {
		sql, vars := statPeriodSQL(t, repository.StatPeriod{
			From: from, To: to, BaseFrom: from, BaseTo: to,
			IncludeOfficialEventIds: []uint{1113193},
			Event:                   repository.StatEventFilter{OfficialEventCategory: "シティリーグ"},
		})

		require.Contains(t, sql, "WHERE ("+categoryCond+")"+
			" AND ((records.event_date >= $2 AND records.event_date < $3) OR (records.official_event_id IN ($4) AND records.event_date >= $5 AND records.event_date < $6))")
		require.Equal(t, []any{uint(2), from, to, uint(1113193), from, to}, vars)
	})
}

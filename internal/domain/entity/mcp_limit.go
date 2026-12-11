package entity

/*
 * MCP(AI エージェント向けの口)が1回の応答に載せる量の上限。
 *
 * メモは1件1万字まで書け、1つの記録に付けられる対戦の数や、デッキのバージョンの数には上限が無い。
 * 上限なしで読むと、作り込んだデータ1件で応答が十数 MB になり、API サーバのメモリの上限
 * (docker-compose.yml の mem_limit。当時は 128m、今は 256m)を1回の呼び出しで超える(2026-12-11 の実測:
 * メモを上限まで書いた対戦 100 件の記録を get_record で読むと、常駐メモリが 30MB → 238MB)。
 * API サーバは全利用者で1つなので、落ちれば全員の画面が止まる。
 *
 * そこで、**DB から読む時点で**切る(リポジトリが LEFT(memo, 上限+1) で読む。+1 は「続きがあるか」を
 * 知るため)。読んでから切るのでは、読み込んだ分のメモリは使ってしまう。
 *
 * 値は本番の実データより十分大きい(2026-12-11 時点で、メモの最長は 1,312 字、1記録の対戦は
 * 最大 26、デッキのバージョンは最大 45)。ふつうの利用では何も切られない。
 */
const (
	// McpMatchMemoMaxLength は、対戦・ゲームのメモ1件の上限(文字数)。list_matches と get_record で同じ。
	McpMatchMemoMaxLength = 2000

	// McpRecordListMemoMaxLength は、記録の一覧(list_records)で返す記録のメモの上限(文字数)。
	// 一覧では先頭だけを返す。
	McpRecordListMemoMaxLength = 500

	// McpRecordMemoMaxLength は、記録1件(get_record)で返す記録のメモの上限(文字数)。
	McpRecordMemoMaxLength = 2000

	// McpDeckVersionMemoMaxLength は、デッキのバージョン(get_deck)のメモ1件の上限(文字数)。
	McpDeckVersionMemoMaxLength = 2000

	// McpRecordMatchesMaxCount は、get_record が返す対戦の数の上限(1戦目から)。
	McpRecordMatchesMaxCount = 100

	// McpDeckVersionsMaxCount は、get_deck が返すバージョンの数の上限(新しい順)。
	McpDeckVersionsMaxCount = 100

	// McpMemoBudget は、1回の応答に入れるメモの合計の目安(文字数)。
	// 1件ずつの上限だけでは、上限いっぱいのメモが並ぶと応答が数 MB になる(対戦 100 件 ×
	// 対戦とゲーム3つのメモ × 2,000 字)。AI が1回で読める量でもないので、合計がこの値に
	// 達したら、残りのメモは先頭 McpOverBudgetMemoMaxLength 文字だけにする。
	McpMemoBudget = 60000

	// McpOverBudgetMemoMaxLength は、メモの合計が McpMemoBudget に達したあとの、メモ1件の上限(文字数)。
	McpOverBudgetMemoMaxLength = 200

	// McpMyGymEventsMaxCount は list_my_gym_events が返すイベントの数(開催日の早い順から)。
	//
	// Myジムは1人5店舗まで(usecase.MaxUserGymsPerUser)で、期間は最大 62 日。イベントの多い店舗を
	// 5つ選ぶと、62 日で 500 件を超える(作業機の開発用 DB、2026-12-11)。1件は 300 バイトほどなので、
	// 全部を返すと AI の文脈を大きく使う。超えたら events_truncated を立て、期間を狭めてもらう。
	McpMyGymEventsMaxCount = 200
)

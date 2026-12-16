package dto

/*
 * MCP のツールの入出力(adr/personal-access-token-and-mcp.md の D4・D5)。
 *
 * 入力(〜Input)の型は、そのまま AI エージェントに見える。jsonschema タグの文言は引数の説明として
 * 渡るので、項目の意味と値の取り方を書く。omitempty を付けた入力は省略でき、付けない入力は必須になる。
 *
 * 出力(〜Output と、その中の型)の jsonschema タグは、**AI エージェントには渡らない**。出力のスキーマを
 * ツールの定義に載せていないため(載せると定義が 38KB になり、うち 65% が出力のスキーマだった。
 * controller/mcp.go の addMcpTool を参照)。タグは項目の意味の覚え書きとして残してある。AI に伝える
 * 必要のある決まりごと(値の取り方、切り詰めの印など)は、ツールの説明(controller/mcp.go)に書くこと。
 *
 * 外へ出す項目はここに書いたものだけ。足すときは D5(返さない項目)に当たらないかを確かめること。
 */

// McpEventFilterInput は、記録が紐づくイベントでの絞り込み。記録の一覧・対戦の検索・成績のツールに共通。
type McpEventFilterInput struct {
	EventType     string `json:"event_type,omitempty" jsonschema:"イベントの種類で絞る。official(公式イベント)・tonamel(Tonamel の大会)・unofficial(利用者が作ったイベント)のいずれか"`
	EventCategory string `json:"event_category,omitempty" jsonschema:"公式イベントの種別で絞る。大型大会・シティリーグ・トレーナーズリーグ・ジムイベント(ジムバトルなど)・オーガナイザーイベント・その他のいずれか(記録の event.category の値)"`
}

// McpListRecordsInput は list_records の引数。
type McpListRecordsInput struct {
	From   string `json:"from,omitempty" jsonschema:"対戦した日の範囲の始まり(YYYY-MM-DD、この日を含む)。省略すると始まりを絞らない。from か to を指定すると、対戦した日を入れていない記録は結果に出ない"`
	To     string `json:"to,omitempty" jsonschema:"対戦した日の範囲の終わり(YYYY-MM-DD、この日を含む)。省略すると終わりを絞らない"`
	DeckId string `json:"deck_id,omitempty" jsonschema:"使用デッキの ID。このデッキを使った記録だけに絞る。list_decks の結果の id、または記録の deck.id"`
	McpEventFilterInput
	Limit  int    `json:"limit,omitempty" jsonschema:"1回に返す件数。省略すると20、最大50"`
	Cursor string `json:"cursor,omitempty" jsonschema:"続きを取るときに、前回の結果の next_cursor をそのまま渡す。絞り込みの条件は前回と同じにすること"`
}

// McpGetRecordInput は get_record の引数。
type McpGetRecordInput struct {
	RecordId string `json:"record_id" jsonschema:"記録の ID。list_records の結果の id"`
}

// McpEvent は記録が紐づくイベント。
type McpEvent struct {
	Type     string `json:"type" jsonschema:"イベントの種類。official(公式イベント)、tonamel(Tonamel の大会)、unofficial(利用者が自分で作ったイベント)"`
	Title    string `json:"title" jsonschema:"イベント名。不明なら空文字"`
	Category string `json:"category,omitempty" jsonschema:"公式イベントの種別(ジムイベント、シティリーグなど)"`
	League   string `json:"league,omitempty" jsonschema:"公式イベントのリーグ(オープン、ジュニアなど)"`
	Place    string `json:"place,omitempty" jsonschema:"公式イベントの店舗名または会場名"`
}

// McpDeck は記録で使ったデッキ。
type McpDeck struct {
	ID       string `json:"id" jsonschema:"デッキの ID"`
	Name     string `json:"name" jsonschema:"利用者が付けたデッキ名"`
	DeckCode string `json:"deck_code,omitempty" jsonschema:"このとき使ったバージョンの、ポケモンカード公式サイトのデッキコード"`
}

// McpResult は記録の勝敗の集計。
type McpResult struct {
	Matches int `json:"matches" jsonschema:"対戦の数"`
	Wins    int `json:"wins" jsonschema:"勝ちの数"`
	Losses  int `json:"losses" jsonschema:"負けの数"`
	Draws   int `json:"draws" jsonschema:"引き分けの数"`
}

// McpRecord は記録1件。
type McpRecord struct {
	ID                string    `json:"id" jsonschema:"記録の ID"`
	EventDate         string    `json:"event_date" jsonschema:"対戦した日(YYYY-MM-DD、日本時間)。未設定なら空文字"`
	Event             *McpEvent `json:"event" jsonschema:"紐づくイベント。どのイベントにも紐づかない記録では null"`
	Deck              *McpDeck  `json:"deck" jsonschema:"使用デッキ。未設定または削除済みなら null"`
	Regulation        string    `json:"regulation" jsonschema:"レギュレーション(スタンダード、エクストラ、殿堂、その他)"`
	Result            McpResult `json:"result" jsonschema:"この記録の勝敗の集計"`
	ExcludedFromStats bool      `json:"excluded_from_stats" jsonschema:"true なら、利用者がこの記録を成績の集計から外している(練習など)"`
	Tags              []string  `json:"tags" jsonschema:"利用者が付けたタグの名前"`
	Memo              string    `json:"memo" jsonschema:"利用者が書いたメモ。list_records では長いメモを先頭だけに切る(そのとき memo_truncated が true)。全文は get_record で取れる"`
	MemoTruncated     bool      `json:"memo_truncated,omitempty" jsonschema:"true なら memo は先頭だけで、続きがある"`
}

// McpListRecordsOutput は list_records の結果。
type McpListRecordsOutput struct {
	Records    []*McpRecord `json:"records" jsonschema:"記録。対戦した日の新しい順。対戦した日を入れていない記録は最後に並ぶ"`
	NextCursor string       `json:"next_cursor,omitempty" jsonschema:"続きがあるときだけ入る。同じ条件に cursor として渡すと続きが取れる"`
}

// McpGame は対戦の中の1ゲーム。
type McpGame struct {
	Order                   int    `json:"order" jsonschema:"何ゲーム目か(1始まり)"`
	WentFirst               bool   `json:"went_first" jsonschema:"true なら利用者が先攻、false なら後攻"`
	Won                     bool   `json:"won" jsonschema:"true なら利用者の勝ち"`
	PrizeCardsTaken         uint   `json:"prize_cards_taken" jsonschema:"利用者が取ったサイドの枚数"`
	OpponentPrizeCardsTaken uint   `json:"opponent_prize_cards_taken" jsonschema:"相手が取ったサイドの枚数"`
	Memo                    string `json:"memo" jsonschema:"利用者が書いたメモ"`
}

// McpMatch は記録の中の1対戦。
type McpMatch struct {
	Order           int        `json:"order" jsonschema:"記録の中での並び順(1始まり)"`
	Result          string     `json:"result" jsonschema:"利用者から見た結果。win(勝ち)、lose(負け)、draw(引き分け)"`
	OpponentDeck    string     `json:"opponent_deck" jsonschema:"相手のデッキ。利用者が入力した表記"`
	OpponentPokemon []string   `json:"opponent_pokemon" jsonschema:"相手のデッキを表すポケモンの名前(利用者が選んだもの)"`
	Stage           string     `json:"stage,omitempty" jsonschema:"大会の中の段階。qualifying(予選)、final(決勝トーナメント)。区別の無い対戦では省略"`
	BestOfThree     bool       `json:"best_of_three" jsonschema:"true なら BO3(2本先取)。games に複数のゲームが入る"`
	DefaultResult   string     `json:"default_result,omitempty" jsonschema:"不戦勝・不戦敗のときだけ入る。win(不戦勝)、lose(不戦敗)。実際には対戦していない"`
	TeamMatch       bool       `json:"team_match" jsonschema:"true ならチーム戦。result は利用者個人の結果"`
	TeamResult      string     `json:"team_result,omitempty" jsonschema:"チーム戦(BO1)のときだけ入る、チームとしての結果。win または lose"`
	Tags            []string   `json:"tags" jsonschema:"利用者が付けたタグの名前"`
	Memo            string     `json:"memo" jsonschema:"利用者が書いたメモ"`
	MemoTruncated   bool       `json:"memo_truncated,omitempty" jsonschema:"true なら、memo かゲームの memo が長くて先頭だけになっている"`
	Games           []*McpGame `json:"games" jsonschema:"この対戦のゲーム。BO3 でなければ1件。不戦勝・不戦敗の対戦は0件"`
	// ExcludedFromStats は記録の除外(Record.IgnoreStatsFlg)と対戦の除外(Match.IgnoreStatsFlg)の
	// どちらかが立っていれば true。list_matches では McpMatchItem にそのまま出る(以前は記録の除外だけを
	// McpMatchItem に持っていた。キーは同じ)。
	ExcludedFromStats bool `json:"excluded_from_stats" jsonschema:"true なら、この対戦は成績の集計に入っていない(成績のツールの数字には入らない)。利用者が、この対戦だけ(レギュレーション外のカードを使われた試合など)か、この対戦の記録ごと外している"`
}

// McpGetRecordOutput は get_record の結果。
type McpGetRecordOutput struct {
	McpRecord
	Matches          []*McpMatch `json:"matches" jsonschema:"この記録の対戦。記録の中での並び順"`
	MatchesTruncated bool        `json:"matches_truncated,omitempty" jsonschema:"true なら、対戦が多くて1戦目から途中までになっている"`
}

// McpListMatchesInput は list_matches の引数。
type McpListMatchesInput struct {
	OpponentDeck string `json:"opponent_deck,omitempty" jsonschema:"相手のデッキの表記に含まれる文字列で絞る(部分一致。大文字と小文字・全角と半角・ひらがなとカタカナ・空白の有無は区別しない)。get_opponent_deck_stats の opponent_deck をそのまま渡せる。利用者ごとに呼び方がゆれるので、短い語(例: ドラパルト)で探すと拾いやすい。短い語は名前のよく似た別のデッキ(メガルカリオ と メガルカリオZ)の対戦も拾うので、結果の opponent_pokemon で見分ける"`
	Result       string `json:"result,omitempty" jsonschema:"利用者から見た結果で絞る。win(勝ち)、lose(負け)、draw(引き分け)のいずれか"`
	DeckId       string `json:"deck_id,omitempty" jsonschema:"使用デッキの ID。このデッキを使った記録の対戦だけに絞る。list_decks の結果の id、または記録の deck.id"`
	From         string `json:"from,omitempty" jsonschema:"対戦した日の範囲の始まり(YYYY-MM-DD、この日を含む)。省略すると始まりを絞らない。from か to を指定すると、対戦した日を入れていない記録の対戦は結果に出ない"`
	To           string `json:"to,omitempty" jsonschema:"対戦した日の範囲の終わり(YYYY-MM-DD、この日を含む)。省略すると終わりを絞らない"`
	McpEventFilterInput
	Stage     string `json:"stage,omitempty" jsonschema:"大会の中の段階で絞る。qualifying(予選)、final(決勝トーナメント)のいずれか"`
	HasMemo   bool   `json:"has_memo,omitempty" jsonschema:"true なら、利用者が対戦のメモ(memo)を書いた対戦だけに絞る(振り返りを読みたいとき)。ゲームごとのメモは見ない"`
	MemoQuery string `json:"memo_query,omitempty" jsonschema:"メモに含まれる語で絞る(部分一致。大文字と小文字・全角と半角・ひらがなとカタカナ・空白の有無は区別しない)。対戦のメモか、その対戦のゲームごとのメモに含まれていれば当たる。語は1つだけ渡す(空白で区切っても、空白を除いた1つの語として探す)。has_memo とは併用しない(併用すると、ゲームのメモだけに語がある対戦が外れる)"`
	Limit     int    `json:"limit,omitempty" jsonschema:"1回に返す件数。省略すると30、最大100"`
	Cursor    string `json:"cursor,omitempty" jsonschema:"続きを取るときに、前回の結果の next_cursor をそのまま渡す。絞り込みの条件は前回と同じにすること"`
}

// McpMatchItem は検索に当たった対戦1件。属する記録の情報と、対戦の中身(McpMatch)を持つ。
type McpMatchItem struct {
	RecordId  string    `json:"record_id" jsonschema:"この対戦が属する記録の ID。get_record に渡すと、同じ記録のほかの対戦も見られる"`
	EventDate string    `json:"event_date" jsonschema:"対戦した日(YYYY-MM-DD、日本時間)。未設定なら空文字"`
	Event     *McpEvent `json:"event" jsonschema:"記録が紐づくイベント。どのイベントにも紐づかない記録では null"`
	Deck      *McpDeck  `json:"deck" jsonschema:"このとき使ったデッキ。未設定または削除済みなら null"`
	McpMatch
}

// McpListMatchesOutput は list_matches の結果。
type McpListMatchesOutput struct {
	Matches    []*McpMatchItem `json:"matches" jsonschema:"対戦。対戦した日の新しい順。同じ日は記録ごとにまとまり、記録の中では order の順"`
	NextCursor string          `json:"next_cursor,omitempty" jsonschema:"続きがあるときだけ入る。同じ条件に cursor として渡すと続きが取れる"`
}

// McpListDecksInput は list_decks の引数。
type McpListDecksInput struct {
	IncludeArchived bool   `json:"include_archived,omitempty" jsonschema:"true ならアーカイブ済みのデッキも含める。省略すると、いま使っているデッキだけを返す"`
	Limit           int    `json:"limit,omitempty" jsonschema:"1回に返す件数。省略すると50、最大100"`
	Cursor          string `json:"cursor,omitempty" jsonschema:"続きを取るときに、前回の結果の next_cursor をそのまま渡す。include_archived は前回と同じにすること"`
}

// McpGetDeckInput は get_deck の引数。
type McpGetDeckInput struct {
	DeckId string `json:"deck_id" jsonschema:"デッキの ID。list_decks の結果の id、または記録の deck.id"`
}

// McpDeckItem はデッキ1件。
type McpDeckItem struct {
	ID        string   `json:"id" jsonschema:"デッキの ID"`
	Name      string   `json:"name" jsonschema:"利用者が付けたデッキ名"`
	CreatedOn string   `json:"created_on" jsonschema:"デッキを作った日(YYYY-MM-DD、日本時間)"`
	Archived  bool     `json:"archived" jsonschema:"true なら、利用者がアーカイブしたデッキ(使い終えたものとして一覧から外している)"`
	DeckCode  string   `json:"deck_code,omitempty" jsonschema:"最新バージョンの、ポケモンカード公式サイトのデッキコード"`
	Pokemon   []string `json:"pokemon" jsonschema:"デッキを表すポケモンの名前(利用者が選んだもの)"`
	Tags      []string `json:"tags" jsonschema:"利用者が付けたタグの名前"`
}

// McpListDecksOutput は list_decks の結果。
type McpListDecksOutput struct {
	Decks      []*McpDeckItem `json:"decks" jsonschema:"デッキ。作った日の新しい順"`
	NextCursor string         `json:"next_cursor,omitempty" jsonschema:"続きがあるときだけ入る。同じ条件に cursor として渡すと続きが取れる"`
}

// McpStats は対戦の成績。
type McpStats struct {
	Matches int     `json:"matches" jsonschema:"対戦の数"`
	Wins    int     `json:"wins" jsonschema:"勝ちの数"`
	Losses  int     `json:"losses" jsonschema:"負けの数"`
	Draws   int     `json:"draws" jsonschema:"引き分けの数"`
	WinRate float64 `json:"win_rate" jsonschema:"勝率(0〜1)。勝ち ÷ (勝ち + 負け)で、引き分けは分母に入れない。勝ちも負けも無ければ 0"`
}

// McpDeckVersion はデッキの1バージョン。
type McpDeckVersion struct {
	CreatedOn     string   `json:"created_on" jsonschema:"このバージョンを作った日(YYYY-MM-DD、日本時間)"`
	DeckCode      string   `json:"deck_code,omitempty" jsonschema:"ポケモンカード公式サイトのデッキコード"`
	Pokemon       []string `json:"pokemon" jsonschema:"このバージョンを表すポケモンの名前(利用者が選んだもの)"`
	Tags          []string `json:"tags" jsonschema:"利用者が付けたタグの名前"`
	Memo          string   `json:"memo" jsonschema:"利用者が書いたメモ(構築の意図や変更点など)"`
	MemoTruncated bool     `json:"memo_truncated,omitempty" jsonschema:"true なら memo は先頭だけで、続きがある"`
	Result        McpStats `json:"result" jsonschema:"このバージョンで戦った対戦の成績(全期間。不戦勝・不戦敗を含む。利用者が成績の集計から外した記録・対戦は含まない)"`
}

// McpGetDeckOutput は get_deck の結果。
type McpGetDeckOutput struct {
	McpDeckItem
	Versions          []*McpDeckVersion `json:"versions" jsonschema:"このデッキのバージョン(デッキコードの履歴)。新しい順で、先頭が最新"`
	UnassignedMatches int               `json:"unassigned_matches" jsonschema:"このデッキで戦った対戦のうち、どのバージョンの成績にも入っていない数(バージョンを指定せずに記録した対戦や、削除したバージョンで記録した対戦)。利用者が成績の集計から外した記録・対戦は、ここにも入らない"`
}

// McpGetDeckCardsInput は get_deck_cards の引数。
type McpGetDeckCardsInput struct {
	DeckCode string `json:"deck_code" jsonschema:"デッキコード(例: R3yXyy-zFOP23-MpRypy)。list_decks の deck_code、または get_deck の versions の deck_code"`
}

// McpDeckCardsVersion は、デッキコードを登録したデッキとバージョン。
type McpDeckCardsVersion struct {
	DeckId    string `json:"deck_id" jsonschema:"デッキの ID"`
	DeckName  string `json:"deck_name" jsonschema:"利用者が付けたデッキ名"`
	CreatedOn string `json:"created_on" jsonschema:"このバージョンを作った日(YYYY-MM-DD)"`
	Latest    bool   `json:"latest" jsonschema:"true なら、そのデッキの最新のバージョン"`
}

// McpDeckCard はカード1種類。
type McpDeckCard struct {
	Name    string   `json:"name" jsonschema:"カード名"`
	Count   int      `json:"count" jsonschema:"枚数"`
	Ability string   `json:"ability,omitempty" jsonschema:"特性の名前(ポケモンだけ)"`
	Attacks []string `json:"attacks,omitempty" jsonschema:"ワザの名前(ポケモンだけ)"`
}

// McpDeckCardSection はカテゴリ1つぶんのカード。
type McpDeckCardSection struct {
	Category string         `json:"category" jsonschema:"カテゴリ(ポケモン・グッズ・ポケモンのどうぐ・テクニカルマシン・サポート・スタジアム・エネルギー)"`
	Count    int            `json:"count" jsonschema:"このカテゴリの枚数"`
	Cards    []*McpDeckCard `json:"cards" jsonschema:"公式サイトのデッキページの並び。絵柄違いは別の行"`
}

// McpGetDeckCardsOutput は get_deck_cards の結果。
type McpGetDeckCardsOutput struct {
	DeckCode        string                `json:"deck_code" jsonschema:"デッキコード"`
	OfficialDeckUrl string                `json:"official_deck_url" jsonschema:"公式サイトのデッキページ"`
	Version         *McpDeckCardsVersion  `json:"version" jsonschema:"このデッキコードを登録したデッキとバージョン(同じコードが複数あれば、いちばん新しく登録したもの)"`
	TotalCards      int                   `json:"total_cards" jsonschema:"デッキの枚数(ふつうは 60)"`
	AceSpec         string                `json:"ace_spec,omitempty" jsonschema:"ACE SPEC のカード名(sections のどれかにも入っている)。入っていなければ省く"`
	Sections        []*McpDeckCardSection `json:"sections" jsonschema:"カテゴリごとのカード。カードの無いカテゴリは含まない"`
}

// McpStatPeriodInput は成績のツールに共通の、集計の条件。
type McpStatPeriodInput struct {
	YearMonth             string `json:"year_month,omitempty" jsonschema:"年月(YYYY-MM)。その月に対戦した記録だけを集計する"`
	Week                  string `json:"week,omitempty" jsonschema:"週の中の任意の日(YYYY-MM-DD)。その日を含む月曜から日曜までに対戦した記録だけを集計する"`
	Season                string `json:"season,omitempty" jsonschema:"シーズンの ID(例: 2026)。list_environments の結果の seasons の id"`
	EnvironmentId         string `json:"environment_id,omitempty" jsonschema:"環境の ID(例: m7)。list_environments の結果の environments の id。year_month・week・season のどれかと一緒に指定すると、両方に当てはまる範囲になる"`
	ExcludeDefaultResults bool   `json:"exclude_default_results,omitempty" jsonschema:"true なら不戦勝・不戦敗を対戦の集計から外す。省略すると含める"`
	McpEventFilterInput
}

// McpGetOverallStatsInput は get_overall_stats の引数。
type McpGetOverallStatsInput struct {
	McpStatPeriodInput
}

// McpGetOverallStatsOutput は get_overall_stats の結果。
type McpGetOverallStatsOutput struct {
	Records          int      `json:"records" jsonschema:"記録の数"`
	OfficialEvents   int      `json:"official_events" jsonschema:"参加した公式イベントの数(同じイベントの記録が複数あっても1回と数える)"`
	TonamelEvents    int      `json:"tonamel_events" jsonschema:"参加した Tonamel の大会の数"`
	UnofficialEvents int      `json:"unofficial_events" jsonschema:"利用者が自分で作ったイベントの数"`
	Result           McpStats `json:"result" jsonschema:"対戦の成績"`
}

// McpGetDeckStatsInput は get_deck_stats の引数。
type McpGetDeckStatsInput struct {
	McpStatPeriodInput
	DeckId string `json:"deck_id,omitempty" jsonschema:"使用デッキの ID。このデッキの行だけを返す"`
}

// McpTurnStats は先攻または後攻だったゲームの成績。
type McpTurnStats struct {
	Games   int     `json:"games" jsonschema:"ゲームの数"`
	Wins    int     `json:"wins" jsonschema:"勝ったゲームの数"`
	WinRate float64 `json:"win_rate" jsonschema:"勝率(0〜1)。勝ったゲーム ÷ ゲームの数。ゲームが無ければ 0"`
}

// McpDeckStat は使用デッキ1つの成績。
type McpDeckStat struct {
	DeckId     string       `json:"deck_id" jsonschema:"デッキの ID"`
	DeckName   string       `json:"deck_name" jsonschema:"利用者が付けたデッキ名。削除済みのデッキは空文字"`
	Pokemon    []string     `json:"pokemon" jsonschema:"デッキを表すポケモンの名前(この期間にいちばん多く使ったバージョンのもの)。削除済みのデッキは空"`
	Result     McpStats     `json:"result" jsonschema:"このデッキで戦った対戦の成績"`
	UsageRate  float64      `json:"usage_rate" jsonschema:"使用率(0〜1)。このデッキの対戦の数 ÷ total_matches"`
	WentFirst  McpTurnStats `json:"went_first" jsonschema:"先攻だったゲームの成績。BO3 の対戦は1対戦で複数のゲームを数える"`
	WentSecond McpTurnStats `json:"went_second" jsonschema:"後攻だったゲームの成績"`
}

// McpGetDeckStatsOutput は get_deck_stats の結果。
type McpGetDeckStatsOutput struct {
	TotalMatches int            `json:"total_matches" jsonschema:"集計した対戦の数(使用デッキを設定していない記録の対戦は含まない)"`
	Decks        []*McpDeckStat `json:"decks" jsonschema:"使用デッキごとの成績。対戦の数の多い順"`
}

// McpGetOpponentDeckStatsInput は get_opponent_deck_stats の引数。
type McpGetOpponentDeckStatsInput struct {
	McpStatPeriodInput
	DeckId string `json:"deck_id,omitempty" jsonschema:"使用デッキの ID。このデッキを使った記録だけを集計する(デッキごとの相性を見るとき)。省略するとすべてのデッキ"`
	Limit  int    `json:"limit,omitempty" jsonschema:"返す相手デッキの種類の数(対戦の数の多い順に上から)。省略すると30、最大100"`
}

// McpOpponentDeckStat は相手デッキ1種類との成績。
type McpOpponentDeckStat struct {
	OpponentDeck    string       `json:"opponent_deck" jsonschema:"相手のデッキ。利用者が入力した表記(同じデッキでも表記が違えば別の行になる)。表記が同じでも opponent_pokemon の組み合わせや並びが違えば別の行になるので、ある相手デッキ全体の成績は該当する行を足し合わせる(メガルカリオ と メガルカリオZ のように、ポケモンが違う行は別のデッキなので足さない)"`
	OpponentPokemon []string     `json:"opponent_pokemon" jsonschema:"相手のデッキを表すポケモンの名前(利用者が選んだもの)"`
	Result          McpStats     `json:"result" jsonschema:"この相手デッキとの対戦の成績(利用者から見た勝敗)"`
	Share           float64      `json:"share" jsonschema:"当たった割合(0〜1)。この相手デッキとの対戦の数 ÷ total_matches"`
	WentFirst       McpTurnStats `json:"went_first" jsonschema:"この相手デッキとの対戦で、利用者が先攻だったゲームの成績。BO3 の対戦は1対戦で複数のゲームを数える"`
	WentSecond      McpTurnStats `json:"went_second" jsonschema:"利用者が後攻だったゲームの成績"`
}

// McpGetOpponentDeckStatsOutput は get_opponent_deck_stats の結果。
type McpGetOpponentDeckStatsOutput struct {
	TotalMatches       int                    `json:"total_matches" jsonschema:"集計した対戦の数(相手のデッキを入力していない対戦は含まない)"`
	MatchesTruncated   bool                   `json:"matches_truncated,omitempty" jsonschema:"true なら、対戦が多くて新しいほうから途中までで集計している"`
	TotalOpponentDecks int                    `json:"total_opponent_decks" jsonschema:"相手デッキの行の数(表記とポケモンの組み合わせごとに1行)。opponent_decks の件数より多ければ、対戦の少ないものが limit で省かれている"`
	OpponentDecks      []*McpOpponentDeckStat `json:"opponent_decks" jsonschema:"相手デッキごとの成績。対戦の数の多い順"`
}

// McpGetStatsTrendInput は get_stats_trend の引数。
type McpGetStatsTrendInput struct {
	Unit                  string `json:"unit,omitempty" jsonschema:"区切り。month(月ごと)か week(週ごと。月曜から日曜)。省略すると month"`
	From                  string `json:"from,omitempty" jsonschema:"期間の始まり(YYYY-MM-DD)。この日を含む月(週)から返す。省略すると、to を含む月(週)までの12か月(12週)"`
	To                    string `json:"to,omitempty" jsonschema:"期間の終わり(YYYY-MM-DD)。この日を含む月(週)まで返す。省略すると今日"`
	DeckId                string `json:"deck_id,omitempty" jsonschema:"使用デッキの ID。このデッキを使った記録だけを集計する。省略するとすべてのデッキ"`
	ExcludeDefaultResults bool   `json:"exclude_default_results,omitempty" jsonschema:"true なら不戦勝・不戦敗を対戦の集計から外す。省略すると含める"`
	McpEventFilterInput
}

// McpStatsTrendPeriod は成績の推移の1区切り(1か月または1週間)。
type McpStatsTrendPeriod struct {
	Period string   `json:"period" jsonschema:"月ごとなら年月(YYYY-MM)、週ごとならその週の月曜の日付(YYYY-MM-DD)"`
	Result McpStats `json:"result" jsonschema:"その月(週)に対戦した記録の成績。対戦が無ければ 0"`
}

// McpGetStatsTrendOutput は get_stats_trend の結果。
type McpGetStatsTrendOutput struct {
	Unit    string                 `json:"unit" jsonschema:"区切り(month か week)"`
	From    string                 `json:"from" jsonschema:"返した範囲の最初の日(YYYY-MM-DD)"`
	To      string                 `json:"to" jsonschema:"返した範囲の最後の日(YYYY-MM-DD、この日を含む)"`
	Periods []*McpStatsTrendPeriod `json:"periods" jsonschema:"月(週)ごとの成績。古い順で、対戦の無い月(週)も含む"`
}

// McpListEnvironmentsInput は list_environments の引数(無し)。
type McpListEnvironmentsInput struct{}

// McpPeriodOption は成績の期間に指定できる環境またはシーズン。
type McpPeriodOption struct {
	ID      string `json:"id" jsonschema:"成績のツールの environment_id または season に渡す値"`
	Name    string `json:"name" jsonschema:"名前"`
	From    string `json:"from" jsonschema:"期間の始まり(YYYY-MM-DD、この日を含む)"`
	To      string `json:"to" jsonschema:"期間の終わり(YYYY-MM-DD、この日を含む)。今の環境(current が true)は、次の環境が始まるまでこの日を過ぎても続く"`
	Current bool   `json:"current" jsonschema:"true なら今日が属している"`
}

// McpListEnvironmentsOutput は list_environments の結果。
type McpListEnvironmentsOutput struct {
	Environments []*McpPeriodOption `json:"environments" jsonschema:"環境(新しい拡張パックが出るごとに区切った期間)。新しい順。成績を environment_id で絞ると、開催日が期間の外でもその環境のカードで行われた大会の記録が入ることがあるので、list_records を from・to で絞った結果と数が合わないことがある"`
	Seasons      []*McpPeriodOption `json:"seasons" jsonschema:"シーズン(チャンピオンシップシリーズの年度)。新しい順"`
}

// McpListMyGymEventsInput は list_my_gym_events の引数。
type McpListMyGymEventsInput struct {
	From string `json:"from,omitempty" jsonschema:"期間の始まり(YYYY-MM-DD、その日を含む)。省略すると今日"`
	To   string `json:"to,omitempty" jsonschema:"期間の終わり(YYYY-MM-DD、その日を含む)。省略すると from から14日間。from から最大62日間"`
}

// McpMyGym はMyジムに登録した店舗。
type McpMyGym struct {
	ShopId     uint   `json:"shop_id"`
	Name       string `json:"name"`
	Prefecture string `json:"prefecture"`
	Address    string `json:"address"`
}

// McpMyGymEvent はMyジムの店舗で開かれる公式イベント1つ。
type McpMyGymEvent struct {
	Date       string `json:"date"`
	StartTime  string `json:"start_time,omitempty"`
	EndTime    string `json:"end_time,omitempty"`
	Title      string `json:"title"`
	Category   string `json:"category"`
	League     string `json:"league,omitempty"`
	Regulation string `json:"regulation,omitempty"`
	Capacity   uint   `json:"capacity,omitempty"`
	ShopId     uint   `json:"shop_id"`
	ShopName   string `json:"shop_name"`
}

// McpListMyGymEventsOutput は list_my_gym_events の結果。
type McpListMyGymEventsOutput struct {
	From            string           `json:"from"`
	To              string           `json:"to"`
	MyGyms          []*McpMyGym      `json:"my_gyms"`
	Events          []*McpMyGymEvent `json:"events"`
	EventsTruncated bool             `json:"events_truncated,omitempty"`
}

// McpGetDesignationInput は get_designation の引数。
type McpGetDesignationInput struct {
	Season string `json:"season,omitempty" jsonschema:"シーズン(list_environments の結果の seasons の id)。省略すると今のシーズン"`
}

// McpDesignation は称号1つ。
type McpDesignation struct {
	Tier  int    `json:"tier"`
	Emoji string `json:"emoji"`
	Name  string `json:"name"`
	Rank  string `json:"rank"`
}

// McpDesignationStep は称号の段階1つと、利用者の達成の状況。
type McpDesignationStep struct {
	McpDesignation
	Condition string `json:"condition"`
	Achieved  bool   `json:"achieved"`
	Progress  string `json:"progress,omitempty"`
	Note      string `json:"note,omitempty"`
}

// McpGetDesignationOutput は get_designation の結果。
type McpGetDesignationOutput struct {
	Season            string                `json:"season"`
	Current           *McpDesignation       `json:"current"`
	PlayersClubLinked bool                  `json:"players_club_linked"`
	Designations      []*McpDesignationStep `json:"designations"`
}

// McpGetProfileInput は get_profile の引数(無し)。
type McpGetProfileInput struct{}

// McpGetProfileOutput は get_profile の結果。
// プレイヤーズクラブのプレイヤーIDそのものは返さない(連携しているかどうかだけ)。
type McpGetProfileOutput struct {
	UserId            string `json:"user_id"`
	Name              string `json:"name"`
	PlayersClubLinked bool   `json:"players_club_linked"`
}

// McpGetDesignationDistributionInput は get_designation_distribution の引数。
type McpGetDesignationDistributionInput struct {
	Season string `json:"season,omitempty" jsonschema:"シーズン(list_environments の結果の seasons の id)。省略すると今のシーズン"`
}

// McpDesignationDistributionTier は称号1つと、その人数。
type McpDesignationDistributionTier struct {
	McpDesignation
	Users          int `json:"users"`
	UsersAtOrAbove int `json:"users_at_or_above"`
}

// McpDesignationDistributionRank はランク1つと、その人数。
type McpDesignationDistributionRank struct {
	Rank  string `json:"rank"`
	Users int    `json:"users"`
}

// McpGetDesignationDistributionOutput は get_designation_distribution の結果。
// 全利用者の集計で、個々の利用者の情報は入らない。
type McpGetDesignationDistributionOutput struct {
	Season       string                            `json:"season"`
	AggregatedAt string                            `json:"aggregated_at"`
	TotalUsers   int                               `json:"total_users"`
	Designations []*McpDesignationDistributionTier `json:"designations"`
	Ranks        []*McpDesignationDistributionRank `json:"ranks"`
}

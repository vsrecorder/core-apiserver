package entity

/*
 * UsedDeck は、本人の記録で使ったデッキ(GET /decks/used の1件)。
 * 記録の一覧の絞り込みで「使用デッキ」の候補に使う。
 *
 * デッキの使用状況(DeckUsageStat)は対戦から数えるため、対戦を1件も入れていない記録でしか
 * 使っていないデッキは載らない。こちらは記録(records.deck_id)から引くので、対戦の有無を問わない。
 */
type UsedDeck struct {
	Id   string
	Name string
	// Archived は、デッキが利用中でないこと(アーカイブ済み・削除済み)。
	// 利用中の判定は記録の一覧の deck_status(RecordListDeckStatusInUse)と同じ
	// (本人の、アーカイブも削除もされていないデッキ)。
	Archived bool
	// PokemonSprites はデッキのいまのスプライト(デッキ一覧と同じもの)。
	PokemonSprites []*PokemonSprite
}

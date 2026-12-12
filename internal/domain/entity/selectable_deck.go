package entity

/*
 * SelectableDeck は、記録の一覧の絞り込みで「使用デッキ」に選べるデッキ(GET /decks/selectable の1件)。
 *
 * 本人のデッキすべて(利用中・アーカイブ済み。記録で使っていないデッキも含む)と、本人の記録に残っている
 * 削除済みのデッキ。削除済みのデッキは、記録で使っていなければ出さない(消したデッキが並ばないように)。
 * デッキの使用状況(DeckUsageStat)は対戦から数えるので、対戦の無い記録のデッキや記録の無いデッキが載らず、
 * 候補には使わない。
 */
type SelectableDeck struct {
	Id   string
	Name string
	// Archived は、デッキが利用中でないこと(アーカイブ済み・削除済み)。
	// 利用中の判定は記録の一覧の deck_status(RecordListDeckStatusInUse)と同じ
	// (本人の、アーカイブも削除もされていないデッキ)。
	Archived bool
	// PokemonSprites はデッキのいまのスプライト(デッキ一覧と同じもの)。
	PokemonSprites []*PokemonSprite
}

// Package apperror はアプリケーション全体で共有するドメインエラーを定義する。
//
// 各層(infrastructure / usecase / controller)は、ここで定義された
// センチネルエラーを errors.Is で判定することで、特定のライブラリ実装
// (gorm など)や層をまたいだ重複定義に依存せず、エラーの種類を一意に
// 扱えるようにする。
package apperror

import "errors"

var (
	// ErrRecordNotFound は対象のリソースが存在しない場合に返す。
	// infrastructure 層で gorm.ErrRecordNotFound から変換され、
	// 上位層は gorm に依存せずこのエラーで判定する。
	// HTTP では 404 Not Found に対応する。
	ErrRecordNotFound = errors.New("record not found")

	// ErrAlreadyExists は作成しようとしたリソースが既に存在する場合に返す。
	// HTTP では 409 Conflict に対応する。
	ErrAlreadyExists = errors.New("already exists")

	// ErrWithdrawn は退会済み(論理削除済み)のユーザーに対する操作を拒否する場合に返す。
	// 「まだ存在しない(404)」ではなく「かつて存在したが失われた」ことを表すため、
	// HTTP では 410 Gone に対応する。
	ErrWithdrawn = errors.New("withdrawn")

	// ErrUnderMaintenance は依存する外部サイトがメンテナンス中で、
	// 処理を継続できない場合に返す。HTTP では 503 Service Unavailable に対応する。
	ErrUnderMaintenance = errors.New("under maintenance")

	// ErrDeckCodeInvalid はデッキコードが正しくない場合に返す。
	// HTTP では 400 Bad Request に対応する。
	ErrDeckCodeInvalid = errors.New("deck code is invalid")

	// ErrLocked は一定期間内の再変更が禁止されている場合に返す。
	// HTTP では 409 Conflict に対応する。
	ErrLocked = errors.New("locked")

	// ErrInvalidMatchOrder は match の並び替えリクエストに含まれるIDが、
	// 対象record内の未削除match集合と過不足なく一致しない場合に返す。
	// HTTP では 400 Bad Request に対応する。
	ErrInvalidMatchOrder = errors.New("invalid match order")

	// ErrInvalidMatch は対戦結果(BO3/両者引き分け含む)の整合性が取れていない場合に返す。
	// 例: BO3なのにゲーム数が不正、ゲームの勝敗と対戦全体の勝敗が食い違う 等。
	// HTTP では 400 Bad Request に対応する。
	ErrInvalidMatch = errors.New("invalid match")

	// ErrInvalidRecord は記録の整合性が取れていない場合に返す。
	// 例: 紐づくイベント種別(公式/Tonamel/フレンド/自由形式)がちょうど1つでない。
	// HTTP では 400 Bad Request に対応する。
	ErrInvalidRecord = errors.New("invalid record")

	// ErrNoKnownActivityCategory は日次活動の記録リクエストに、既知の計測カテゴリが
	// 1つも含まれていない場合に返す。未知のカテゴリが混ざっているだけでは返さない
	// (既知のぶんだけ記録する)。HTTP では 400 Bad Request に対応する。
	ErrNoKnownActivityCategory = errors.New("no known activity category")

	// ErrTooManyPushSubscriptions は1ユーザーの生きている push 購読が上限に達している場合に返す。
	// endpoint を変えて無制限に登録されると、配信バッチが外部へ POST を繰り返す増幅器になるため。
	// HTTP では 409 Conflict に対応する。
	ErrTooManyPushSubscriptions = errors.New("too many push subscriptions")

	// ErrInvalidReference はリクエストが参照するマスタ(ポケモンのスプライト等)が存在しない
	// 場合に返す。入口の形式検証は通るが外部キー制約で弾かれる値で、クライアント起因のため
	// HTTP では 400 Bad Request に対応する。
	ErrInvalidReference = errors.New("invalid reference")

	// ErrDeckUnreadable は、公式サイトのデッキページを読めたが、デッキとして扱えなかった場合に返す
	// (60 枚になっていない・ページの形が想定と違うなど。deckcard-api が 500 を返す)。
	// デッキコードは実在するので ErrDeckCodeInvalid とは分ける。
	ErrDeckUnreadable = errors.New("deck is unreadable")

	// ErrExternalFetchBusy は外部サイトへの同時取得数が上限に達していて、取得を断った場合に返す。
	// 一時的な状態なので HTTP では 503 Service Unavailable に対応する。
	ErrExternalFetchBusy = errors.New("external fetch is busy")

	// ErrPushSubscriptionOwnedByOther は、他人が登録した endpoint を別の鍵で登録し直そうとした
	// 場合に返す。同じ端末でのアカウント切替(鍵は同じ)は許し、endpoint だけを知る第三者が
	// 持ち主を奪って元の持ち主への通知を止めるのを防ぐ。HTTP では 409 Conflict に対応する。
	ErrPushSubscriptionOwnedByOther = errors.New("push subscription is owned by another user")

	// ErrTooManyUserGyms は1ユーザーのMyジム登録数が上限に達している場合に返す。
	// 上限を超えたぶんを黙って押し出さず、どれを外すかはユーザーに選ばせる。
	// HTTP では 409 Conflict に対応する。
	ErrTooManyUserGyms = errors.New("too many user gyms")

	// ErrTooManyMatches は1つの記録の対戦結果が上限に達している場合に返す。
	// HTTP では 409 Conflict に対応する。
	ErrTooManyMatches = errors.New("too many matches")

	// ErrTooManyApiTokens は1ユーザーの使える個人用アクセストークンが上限に達している場合に返す。
	// どれを失効させるかは利用者に選ばせる(古いものを黙って止めると、預け先が急に動かなくなる)。
	// HTTP では 409 Conflict に対応する。
	ErrTooManyApiTokens = errors.New("too many api tokens")

	// ErrEnvironmentNotFound / ErrSeasonNotFound は、成績の期間に指定された環境・シーズンが
	// 存在しない場合に返す。ErrRecordNotFound と分けているのは、MCP のツールが
	// 「どの引数が違うか」を AI エージェントへ伝えるため(usecase.Mcp)。
	ErrEnvironmentNotFound = errors.New("environment not found")
	ErrSeasonNotFound      = errors.New("season not found")
	// ErrStandardRegulationNotFound は、記録の一覧の期間に指定されたスタンダードレギュレーションが
	// 存在しない場合に返す(入力の誤り。HTTP では 400)。
	ErrStandardRegulationNotFound = errors.New("standard regulation not found")

	// ErrDeckArchived はアーカイブ済みのデッキに対して、公開など
	// 利用中のデッキにしかできない操作をしようとした場合に返す。HTTP では 409 に対応する。
	ErrDeckArchived = errors.New("deck is archived")

	// ErrRepublishTooSoon は同じデッキコードを短い間隔で公開し直そうとした場合に返す
	// (みんなの公開デッキへの掲載)。HTTP では 429 に対応する。
	ErrRepublishTooSoon = errors.New("republish too soon")

	// ErrDeckCodePostHidden は運営が非表示にした投稿のデッキコードを公開し直そうとした場合に返す
	// (取り下げて別の投稿として作り直しても表示に戻せないようにする)。HTTP では 403 に対応する。
	ErrDeckCodePostHidden = errors.New("deck code post is hidden")

	// ErrTooManyResults は条件に合う件数が、1度に返せる上限を超えた場合に返す。
	// 一部だけを返すと呼び出し側が欠けに気づけないため、絞り込みを促すエラーにする。
	// HTTP では 400 Bad Request に対応する。
	ErrTooManyResults = errors.New("too many results")
)

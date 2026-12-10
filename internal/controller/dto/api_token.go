package dto

import (
	"time"
)

// ApiTokenCreateRequest は個人用アクセストークンの発行。
type ApiTokenCreateRequest struct {
	// Name は利用者が付ける名前(預け先のサービス名など)。一覧で見分けるために使う。
	Name string `json:"name"`
	// ExpiresInDays は有効期限(日数)。省略(0)なら既定の日数になる。
	// 選べる値は entity.IsValidApiTokenLifetimeDays を参照。
	ExpiresInDays int `json:"expires_in_days"`
}

// ApiTokenResponse はトークン1本の表示用の情報。平文もハッシュも含まない。
type ApiTokenResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// TokenHint は平文の末尾4文字。手元の平文と突き合わせて見分けるために出す。
	TokenHint string    `json:"token_hint"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	// Expired は応答を作った時点で期限が切れているか。クライアントの時計に頼らず判定できるよう返す。
	Expired bool `json:"expired"`
	// LastUsedAt は最後に使われた日時。一度も使われていなければ null。
	LastUsedAt *time.Time `json:"last_used_at"`
}

type ApiTokenGetResponse struct {
	// Enabled は、この利用者に発行と MCP エンドポイントを許しているか(運用者のスイッチ
	// VSRECORDER_MCP_ENABLED と VSRECORDER_MCP_ALLOWED_USER_IDS。controller.McpAccess)。
	// 利用者ごとの値で、許す利用者を絞っている間は、許した利用者にだけ true になる。
	// 止めている間も一覧と失効は使えるので、画面はこれを見て「発行できない」ことを先に伝える。
	// 公開前(スイッチを入れる前)に画面だけ先に出ても、欄を見せないようにするのにも使う。
	Enabled bool `json:"enabled"`
	// Limit は同時に持てる、使えるトークンの上限。
	Limit     int                 `json:"limit"`
	ApiTokens []*ApiTokenResponse `json:"api_tokens"`
}

// ApiTokenCreateResponse は発行の結果。
//
// Token(平文)を返すのはこの応答だけ。サーバにはハッシュしか残らないため、
// 利用者が控え損ねたら発行し直すしかない。
type ApiTokenCreateResponse struct {
	ApiTokenResponse
	Token string `json:"token"`
}

package entity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"time"
)

/*
 * 個人用アクセストークン(adr/personal-access-token-and-mcp.md)。
 *
 * 利用者が設定画面で発行し、AI エージェントなど外部のサービスに預ける読み取り専用の鍵。
 * webapp が発行する短命の JWT とは別物で、検証する経路も別にしてある
 * (既存のルートへ送っても JWT として解釈できず 401 になる)。
 */
const (
	// ApiTokenPrefix は平文の先頭に付ける目印。漏れたときに検索や秘密情報の検査で
	// 見つけやすくするためと、JWT と取り違えた要求を早く弾くために付ける。
	ApiTokenPrefix = "vsr_pat_"

	// apiTokenRandomBytes は平文の乱数部分の長さ。256 ビットあれば総当たりは現実的でなく、
	// 保存側もパスワード用の遅いハッシュでなく SHA-256 で足りる。
	apiTokenRandomBytes = 32

	// apiTokenHintLength は一覧で見分けるために残す、平文の末尾の文字数。
	apiTokenHintLength = 4

	// ApiTokenNameMaxLength はトークンに付ける名前の上限(文字数)。スキーマの VARCHAR(32) に合わせる。
	ApiTokenNameMaxLength = 32

	// ApiTokenDefaultLifetimeDays は発行時に期限を指定しなかったときの日数。
	ApiTokenDefaultLifetimeDays = 90
)

// apiTokenLifetimeDays は発行時に選べる有効期限(日数)。無期限は作らない
// (漏れたり、使わなくなったまま放置されたりしても、いずれ必ず無効になるようにするため)。
var apiTokenLifetimeDays = map[int]struct{}{
	30:  {},
	90:  {},
	365: {},
}

// IsValidApiTokenLifetimeDays は days が発行時に選べる有効期限かを返す。
func IsValidApiTokenLifetimeDays(days int) bool {
	_, ok := apiTokenLifetimeDays[days]

	return ok
}

// ApiToken は個人用アクセストークン1本。平文は持たず、TokenHash との照合だけで検証する。
// RevokedAt / LastUsedAt がゼロ値なら、それぞれ「失効していない」「一度も使われていない」。
type ApiToken struct {
	ID         string
	CreatedAt  time.Time
	UpdatedAt  time.Time
	RevokedAt  time.Time
	UserId     string
	Name       string
	TokenHash  string
	TokenHint  string
	ExpiresAt  time.Time
	LastUsedAt time.Time
}

func NewApiToken(
	id string,
	createdAt time.Time,
	userId string,
	name string,
	tokenHash string,
	tokenHint string,
	expiresAt time.Time,
) *ApiToken {
	return &ApiToken{
		ID:        id,
		CreatedAt: createdAt,
		UpdatedAt: createdAt,
		UserId:    userId,
		Name:      name,
		TokenHash: tokenHash,
		TokenHint: tokenHint,
		ExpiresAt: expiresAt,
	}
}

// IsRevoked は利用者が失効させたかを返す。
func (t *ApiToken) IsRevoked() bool {
	return !t.RevokedAt.IsZero()
}

// IsExpired は now の時点で期限が切れているかを返す。期限ちょうどは切れている扱い。
func (t *ApiToken) IsExpired(now time.Time) bool {
	return !now.Before(t.ExpiresAt)
}

// IsUsable は now の時点で検証を通してよい(失効しておらず、期限内)かを返す。
func (t *ApiToken) IsUsable(now time.Time) bool {
	return !t.IsRevoked() && !t.IsExpired(now)
}

// GenerateApiToken は新しいトークンの平文を作る。
//
// 平文を返すのはここだけで、呼び出し側は発行時の応答に1回載せたら捨てること
// (保存するのは HashApiToken と ApiTokenHint の結果だけ)。
func GenerateApiToken() (string, error) {
	b := make([]byte, apiTokenRandomBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}

	return ApiTokenPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// apiTokenRandomLength は乱数部分を base64url(パディング無し)にしたときの文字数(43)。
var apiTokenRandomLength = base64.RawURLEncoding.EncodedLen(apiTokenRandomBytes)

// IsApiTokenFormat は value が個人用アクセストークンの形(目印 + 乱数部分の base64url 43文字)かを返す。
//
// 検証では、形の違う値を DB を引く前にここで弾く。トークンで認証する経路は、認証が通る前に
// DB を引く(引かないと認証できない)ので、でたらめな値を送り続けるだけで DB に問い合わせを
// 起こせる。形の合う値だけに絞っても総当たりの防ぎにはならないが(そもそも 256 ビットは当たらない)、
// JWT の取り違えや壊れた値で DB を引くことは無くなる。
func IsApiTokenFormat(value string) bool {
	random, ok := strings.CutPrefix(value, ApiTokenPrefix)
	if !ok || len(random) != apiTokenRandomLength {
		return false
	}

	for i := 0; i < len(random); i++ {
		c := random[i]
		isAlnum := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if !isAlnum && c != '-' && c != '_' {
			return false
		}
	}

	return true
}

// HashApiToken は平文から、保存・照合に使うハッシュ(SHA-256 の16進64文字)を返す。
func HashApiToken(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))

	return hex.EncodeToString(sum[:])
}

// ApiTokenHint は平文の末尾数文字を返す。一覧で「どのトークンか」を見分けるためだけに使う。
// 乱数部分 256 ビットのうち 24 ビットぶんしか明かさないので、推測の助けにはならない。
func ApiTokenHint(plaintext string) string {
	if len(plaintext) <= apiTokenHintLength {
		return ""
	}

	return plaintext[len(plaintext)-apiTokenHintLength:]
}

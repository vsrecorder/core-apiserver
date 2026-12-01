package kizunatool

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
)

// pseudonymHexLength は置き換えたIDに使う16進の桁数（48ビット）。
// デッキが100万個あっても衝突の確率は数百分の1程度で、一覧で目で追える短さを優先した。
const pseudonymHexLength = 12

/*
 * Pseudonymizer はユーザーID・デッキIDを鍵付きハッシュ（HMAC-SHA256）で置き換える。
 *
 * 鍵を知らなければ、置き換えたIDから元のIDは辿れない（ユーザーIDは Firebase の uid で、
 * 総当たりできる長さではないが、単なるハッシュにしない理由は公開デッキのIDを手がかりに
 * 照合されないようにするため）。同じ鍵なら同じIDに置き換わるので、鍵を保管しておけば
 * 別の日に書き出したファイル同士でデッキを突き合わせられる。
 */
type Pseudonymizer struct {
	key []byte
}

func NewPseudonymizer(key []byte) (*Pseudonymizer, error) {
	if len(key) < 16 {
		return nil, fmt.Errorf("pseudonym key must be at least 16 bytes: %d", len(key))
	}
	return &Pseudonymizer{key: key}, nil
}

// NewRandomPseudonymizer はその場限りの鍵で作る。鍵はどこにも残らないため、
// 置き換えたIDはそのファイルの中でしか意味を持たない。
func NewRandomPseudonymizer() (*Pseudonymizer, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return NewPseudonymizer(key)
}

// NewPseudonymizerFromFile は鍵をファイルから読む。
func NewPseudonymizerFromFile(path string) (*Pseudonymizer, error) {
	key, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return NewPseudonymizer(key)
}

func (p *Pseudonymizer) User(userId string) string {
	return "u_" + p.sum("user:"+userId)
}

func (p *Pseudonymizer) Deck(deckId string) string {
	return "d_" + p.sum("deck:"+deckId)
}

func (p *Pseudonymizer) sum(s string) string {
	mac := hmac.New(sha256.New, p.key)
	mac.Write([]byte(s))
	return hex.EncodeToString(mac.Sum(nil))[:pseudonymHexLength]
}

package infrastructure

import (
	"bytes"
	"fmt"
	"regexp"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
)

// デッキ結果ページ HTML を、ストレージへ保存してよいか確かめる。
//
// 公式サイトは混雑時やメンテナンス時にも HTTP 200 で別のページを返す。
// 保存先は「保存済みなら取り直さない」作りのため、一度でも誤ったページを保存すると、
// 配信網(ウェブアクセラレータ)を通して期限なしに配信され続け、deckcard-api のデッキ詳細が
// 500 を返し続ける(2026-11-25 に「ただいま、アクセスが集中しております。」のページが
// 4 件保存され、12 月に発覚した)。
//
// 知らないエラーページもすべて弾けるよう、「メンテナンスの文言が無いこと」ではなく
// 「カード情報(PCGDECK.searchItemName[...])が含まれていること」を保存の条件にする。
//
// 同じ判定を import-cityleague-result-bat・import-cityleague-result-job・
// import-championsleague-result-bat の internal/deckresult でも使っている。方針を変えるときは合わせること。
// (バッチは存在しないデッキコードのページを従来どおり保存するが、ここではデッキ登録の入力の誤りとして弾く)
var (
	deckResultMaintenanceMarker = []byte("現在メンテナンスをしております")
	deckResultCardDataMarker    = []byte("PCGDECK.searchItemName[")

	// 存在しないデッキコードのページの目印。本文中に両方が現れたときだけ該当とみなす
	// (deckcard-api の is_deck_not_found と同じ条件)
	deckResultNotFoundMarkers = [][]byte{[]byte("デッキコードエラー"), []byte("は見つかりません")}

	// 以前の公式サイトが存在しないデッキコードに対して出していた文言
	deckResultLegacyInvalidMarker = []byte("デッキコードが正しくありません")

	deckResultTitlePattern = regexp.MustCompile(`(?s)<title>(.*?)</title>`)
)

// validateDeckResultHTML は body をデッキ結果ページとして保存してよいか確かめる。
//
//   - メンテナンス中のページ: apperror.ErrUnderMaintenance(503)
//   - 存在しないデッキコードのページ: apperror.ErrDeckCodeInvalid(400)
//   - それ以外でカード情報を含まないページ(混雑時のページなど): apperror.ErrUnderMaintenance を
//     包んだエラー。公式サイトが一時的に使えない状態なので、利用者には少し待って試してもらう(503)
func validateDeckResultHTML(body []byte) error {
	if bytes.Contains(body, deckResultMaintenanceMarker) {
		return apperror.ErrUnderMaintenance
	}

	if isDeckResultNotFound(body) {
		return apperror.ErrDeckCodeInvalid
	}

	if !bytes.Contains(body, deckResultCardDataMarker) {
		return fmt.Errorf("%w: deck result page has no card data (title: %q)",
			apperror.ErrUnderMaintenance, deckResultPageTitle(body))
	}

	return nil
}

func isDeckResultNotFound(body []byte) bool {
	if bytes.Contains(body, deckResultLegacyInvalidMarker) {
		return true
	}

	for _, marker := range deckResultNotFoundMarkers {
		if !bytes.Contains(body, marker) {
			return false
		}
	}

	return true
}

// deckResultPageTitle はログ用に HTML の title を取り出す(無ければ空文字)。
func deckResultPageTitle(body []byte) string {
	m := deckResultTitlePattern.FindSubmatch(body)
	if m == nil {
		return ""
	}

	return string(bytes.TrimSpace(m[1]))
}

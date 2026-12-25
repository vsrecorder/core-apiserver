package infrastructure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

// deckCardAPIDefaultBaseURL は deckcard-api の既定の接続先。
// 本番の nginx は /api/v1beta/deckcards を deckcard-api へ振り分けているため、
// 専用の環境変数(DECKCARD_API_BASE_URL)が無ければ公開ドメイン経由で引く。
const deckCardAPIDefaultBaseURL = "https://vsrecorder.mobi"

// deckCardDetailPathFormat はカードリスト(カテゴリごと、ポケモンは特性・ワザつき)のパス。
const deckCardDetailPathFormat = "/api/v1beta/deckcards/%s/detail"

// deckCardDetailMaxBytes は、カードリストの応答として読む大きさの上限。
// 60 枚のデッキで 7KB ほど(カードの種類が最も多い 60 種類でも 30KB 程度)。上限を超える応答は壊れたものとして扱う。
const deckCardDetailMaxBytes = 256 * 1024

// deckCardSections は、応答のカテゴリの鍵と、返すときの名前。並びは公式サイトのデッキページと同じ。
var deckCardSections = []struct {
	key   string
	label string
}{
	{"card_pke", "ポケモン"},
	{"card_gds", "グッズ"},
	{"card_tool", "ポケモンのどうぐ"},
	{"card_tech", "テクニカルマシン"},
	{"card_sup", "サポート"},
	{"card_sta", "スタジアム"},
	{"card_ene", "エネルギー"},
}

// deckCardAPITimeout は deckcard-api への問い合わせの上限。
//
// そのデッキコードを deckcard-api が初めて見るときは公式サイトからの取得が挟まり、
// 数秒かかることがある。ここで諦めるとカードリストを返せないため、多少長くなっても
// 待つほうを取る(共通の httpclient と同じ10秒)。
const deckCardAPITimeout = 10 * time.Second

// deckCardHTTPClient は deckcard-api 用の HTTP クライアント。
var deckCardHTTPClient = &http.Client{Timeout: deckCardAPITimeout}

// DeckCardAPIBaseURLFromEnv は環境変数 DECKCARD_API_BASE_URL(未設定なら既定値)を返す。
// godotenv.Load() の後に呼ぶ必要があるため、パッケージ変数ではなく関数にしている。
func DeckCardAPIBaseURLFromEnv() string {
	if v := strings.TrimRight(os.Getenv("DECKCARD_API_BASE_URL"), "/"); v != "" {
		return v
	}

	return deckCardAPIDefaultBaseURL
}

// DeckCard は deckcard-api(別サービス)への問い合わせ。
type DeckCard struct {
	baseURL string
}

func NewDeckCard(baseURL string) repository.DeckCardInterface {
	return &DeckCard{baseURL: strings.TrimRight(baseURL, "/")}
}

// deckCardDetailCard は deckcard-api の detail の応答のカード1種類。ポケモンだけが ability・attacks を持つ。
type deckCardDetailCard struct {
	CardName  string   `json:"card_name"`
	CardCount int      `json:"card_count"`
	Ability   string   `json:"ability"`
	Attacks   []string `json:"attacks"`
}

// FindDeckCardList はデッキコードのカードリストを deckcard-api の detail から引く。
//
// deckcard-api は、初めて見るデッキコードを公式サイトのデッキページまで取りに行き、結果を自分で
// 持ち置く(2回目からは速い)。状態コードは、404 が公式サイトに無いコード、500 がデッキとして
// 読めなかった(60 枚でないなど)、400 が形式の誤り。
func (i *DeckCard) FindDeckCardList(
	ctx context.Context,
	deckCode string,
) (*entity.DeckCardList, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, i.baseURL+fmt.Sprintf(deckCardDetailPathFormat, url.PathEscape(deckCode)), nil)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}
	req.Header.Set("Accept", "application/json")

	res, err := deckCardHTTPClient.Do(req)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}
	defer res.Body.Close()

	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusBadRequest:
		return nil, apperror.ErrDeckCodeInvalid
	case http.StatusInternalServerError:
		return nil, apperror.ErrDeckUnreadable
	default:
		err := fmt.Errorf("deckcard-api responded with %d", res.StatusCode)
		logError(ctx, err)
		return nil, err
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, deckCardDetailMaxBytes+1))
	if err != nil {
		logError(ctx, err)
		return nil, err
	}
	if len(body) > deckCardDetailMaxBytes {
		err := errors.New("deckcard-api responded with an oversized deck")
		logError(ctx, err)
		return nil, err
	}

	// カテゴリの配列と枚数(card_*_count)・ACE SPEC が同じ階層に並ぶので、いったん生の値で受ける
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		logError(ctx, err)
		return nil, err
	}

	list := &entity.DeckCardList{Sections: []*entity.DeckCardSection{}}
	for _, section := range deckCardSections {
		value, ok := raw[section.key]
		if !ok || string(value) == "null" {
			continue
		}

		var cards []*deckCardDetailCard
		if err := json.Unmarshal(value, &cards); err != nil {
			logError(ctx, err)
			return nil, err
		}

		entries := make([]*entity.DeckCardEntry, 0, len(cards))
		count := 0
		for _, card := range cards {
			if card == nil || card.CardCount <= 0 {
				continue
			}
			attacks := []string{}
			for _, attack := range card.Attacks {
				if attack != "" {
					attacks = append(attacks, attack)
				}
			}
			entries = append(entries, &entity.DeckCardEntry{
				Name:    card.CardName,
				Count:   card.CardCount,
				Ability: card.Ability,
				Attacks: attacks,
			})
			count += card.CardCount
		}
		if len(entries) == 0 {
			continue
		}

		list.Sections = append(list.Sections, &entity.DeckCardSection{
			Category: section.label,
			Count:    count,
			Cards:    entries,
		})
		list.TotalCards += count
	}

	// 200 なのにカードが1枚も無い応答は、デッキとして扱えない
	if list.TotalCards == 0 {
		return nil, apperror.ErrDeckUnreadable
	}

	if value, ok := raw["card_acespec"]; ok && string(value) != "null" {
		var ace struct {
			CardName string `json:"card_name"`
		}
		if err := json.Unmarshal(value, &ace); err != nil {
			logError(ctx, err)
			return nil, err
		}
		list.AceSpec = ace.CardName
	}

	return list, nil
}

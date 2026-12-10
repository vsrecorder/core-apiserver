package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
)

// apiTokenLastUsedInterval は最終利用日時を更新する最短の間隔。
// 設定画面で「最近使われているか」が分かれば足りるので、1時間に1回だけ書く
// (AI エージェントは1回の質問で何本も続けて呼ぶ。そのたびに書き込みを起こさない)。
const apiTokenLastUsedInterval = time.Hour

/*
 * ApiTokenVerifier は、個人用アクセストークンの平文が今使えるものかを答える
 * (authentication.ApiTokenVerifier の実装。adr/personal-access-token-and-mcp.md の D2)。
 *
 * 結果は保持しない(ActiveUserVerifier と違い、毎回 DB を引く)。失効させたトークンが
 * その瞬間から使えなくなることが、利用者にとっての「止める手段」なので、遅れを作らない。
 * 引くのは UNIQUE インデックスの1行で、流量もトークン単位のレート制限で抑えてある。
 */
type ApiTokenVerifier struct {
	repository repository.ApiTokenInterface
}

func NewApiTokenVerifier(repository repository.ApiTokenInterface) *ApiTokenVerifier {
	return &ApiTokenVerifier{repository}
}

// VerifyApiToken は平文が使えるトークンなら、その ID と持ち主の uid を返す。
// 形が違う・存在しない・失効済み・期限切れは、区別せず ok=false を返す
// (どれに当たったかを呼び出し元へ伝えると、漏れたトークンの状態を外から探れてしまう)。
// 確認できない(DB エラー)場合だけ err を返す。
func (v *ApiTokenVerifier) VerifyApiToken(ctx context.Context, plaintext string) (tokenId string, uid string, ok bool, err error) {
	if !entity.IsApiTokenFormat(plaintext) {
		return "", "", false, nil
	}

	token, err := v.repository.FindByTokenHash(ctx, entity.HashApiToken(plaintext))
	if err != nil {
		if errors.Is(err, apperror.ErrRecordNotFound) {
			return "", "", false, nil
		}

		logError(ctx, err)
		return "", "", false, err
	}

	now := timeNow()
	if !token.IsUsable(now) {
		return "", "", false, nil
	}

	// 最終利用日時の記録に失敗しても、要求は通す。表示用の値で、認証の成否には関わらない。
	staleBefore := now.Add(-apiTokenLastUsedInterval)
	if token.LastUsedAt.Before(staleBefore) {
		if err := v.repository.TouchLastUsedAt(ctx, token.ID, now, staleBefore); err != nil {
			logWarn(ctx, err)
		}
	}

	return token.ID, token.UserId, true, nil
}

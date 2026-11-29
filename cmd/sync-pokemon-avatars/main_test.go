package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// withAvatarSearchServer は取得先を httptest のサーバへ差し替える。
// パッケージ変数を書き換えるため、これを使うテストは並列実行しない。
func withAvatarSearchServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	orig := avatarSearchURL
	avatarSearchURL = srv.URL
	t.Cleanup(func() { avatarSearchURL = orig })
}

func TestFetchAvatarList(t *testing.T) {
	t.Run("正常系_一覧を返す", func(t *testing.T) {
		withAvatarSearchServer(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"code":200,"avatarList":[{"avatar_id":1,"title":"ピカチュウ","avatarImage":"https://example.com/1.png","avatarDetail":"説明"}]}`))
		})

		avatars, err := fetchAvatarList()
		require.NoError(t, err)
		require.Equal(t, []avatarEntry{{
			AvatarId:     1,
			Title:        "ピカチュウ",
			AvatarImage:  "https://example.com/1.png",
			AvatarDetail: "説明",
		}}, avatars)
	})

	t.Run("異常系_ブロックされて403が返るとステータスで止める", func(t *testing.T) {
		withAvatarSearchServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("<html>Attention Required!</html>"))
		})

		_, err := fetchAvatarList()
		require.ErrorContains(t, err, "unexpected status code: 403")
	})

	t.Run("異常系_応答のcodeが200以外", func(t *testing.T) {
		withAvatarSearchServer(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"code":500,"avatarList":[]}`))
		})

		_, err := fetchAvatarList()
		require.ErrorContains(t, err, "unexpected response code: 500")
	})

	t.Run("異常系_応答本文が上限を超えると読み切らずに止める", func(t *testing.T) {
		withAvatarSearchServer(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat("a", avatarSearchMaxBodyBytes+1)))
		})

		_, err := fetchAvatarList()
		require.ErrorContains(t, err, "response body exceeds")
	})
}

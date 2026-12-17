package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// doMcpWithHeaders は、ヘッダを自由に決めて MCP の経路へ要求を送る(doMcp は Accept とキーを決め打ちで付ける)。
func doMcpWithHeaders(t *testing.T, r *gin.Engine, method string, path string, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()

	req, err := http.NewRequest(method, path, strings.NewReader(body))
	require.NoError(t, err)

	for name, value := range headers {
		req.Header.Set(name, value)
	}

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	return w
}

// 接続先の URL をブラウザで開いた人を、画面へ送る(browserRedirectMiddleware)。
func TestMcpBrowserRedirect(t *testing.T) {
	browserAccept := "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"

	t.Run("正常系_キーもtext/event-streamも無いGETはトレーナー情報のページへ送る", func(t *testing.T) {
		for _, path := range McpPaths("") {
			// Accept が無い取得(リンクのカードを作るための取得など)も同じ
			for _, accept := range []string{browserAccept, "*/*", ""} {
				r, _ := setup4TestMcpController(t, true)

				headers := map[string]string{}
				if accept != "" {
					headers["Accept"] = accept
				}

				w := doMcpWithHeaders(t, r, http.MethodGet, path, "", headers)

				require.Equal(t, http.StatusFound, w.Code, "%s %q", path, accept)
				// ホスト名を付けない(本番と手元のどちらでも、開いたホストの画面へ送る)
				// 印(from=mcp)を付けて、着いた先で何が起きたかを説明できるようにする
				require.Equal(t, "/users?from=mcp", w.Header().Get("Location"))
				// 同じ URL がヘッダしだいで別のものを返すので、どこにも覚えさせない
				require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
				require.Contains(t, w.Header().Get("Vary"), "Accept")
			}
		}
	})

	t.Run("正常系_機能を止めている間も送る", func(t *testing.T) {
		r, _ := setup4TestMcpController(t, false)

		w := doMcpWithHeaders(t, r, http.MethodGet, McpPath, "", map[string]string{"Accept": browserAccept})

		require.Equal(t, http.StatusFound, w.Code)
	})

	t.Run("異常系_MCPのクライアントの要求は送らずにこれまでどおり扱う", func(t *testing.T) {
		tests := []struct {
			name    string
			method  string
			headers map[string]string
			want    int
		}{
			// 通知の待ち受けの GET(仕様で Accept に text/event-stream を含める)。キーが無ければ 401
			{"待ち受けのGETでキーなし", http.MethodGet, map[string]string{"Accept": "text/event-stream"}, http.StatusUnauthorized},
			{"待ち受けのGETでキーあり", http.MethodGet, map[string]string{"Accept": "text/event-stream", "Authorization": "Bearer " + testMcpToken}, http.StatusMethodNotAllowed},
			// キーを付けた要求は、Accept が何であってもクライアントのもの
			{"キーありでAcceptがHTML", http.MethodGet, map[string]string{"Accept": browserAccept, "Authorization": "Bearer " + testMcpToken}, http.StatusMethodNotAllowed},
			// 正しくないキーでも、付いていれば送らない(キーの誤りに気づけるように 401 を返す)
			{"正しくないキー", http.MethodGet, map[string]string{"Accept": browserAccept, "Authorization": "Bearer vsr_pat_ZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZ"}, http.StatusUnauthorized},
			// GET 以外は送らない
			{"キーなしのPOST", http.MethodPost, map[string]string{"Accept": browserAccept, "Content-Type": "application/json"}, http.StatusUnauthorized},
			{"キーなしのHEAD", http.MethodHead, map[string]string{"Accept": browserAccept}, http.StatusUnauthorized},
			{"キーなしのDELETE", http.MethodDelete, map[string]string{"Accept": browserAccept}, http.StatusUnauthorized},
		}

		for _, tt := range tests {
			r, _ := setup4TestMcpController(t, true)

			w := doMcpWithHeaders(t, r, tt.method, McpPath, "", tt.headers)

			require.Equal(t, tt.want, w.Code, tt.name)
			require.Empty(t, w.Header().Get("Location"), tt.name)
		}
	})
}

// サーバの情報(initialize の serverInfo)に、説明・サイトの URL・アイコンを載せる。
func TestMcpServerInfo(t *testing.T) {
	r, _ := setup4TestMcpController(t, true)

	res := decodeMcpResponse(t, doMcp(t, r, "POST", mcpRequestBody(t, "initialize", map[string]any{
		"protocolVersion": "2025-11-25",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test", "version": "1"},
	}), testMcpToken))
	require.Nil(t, res.Error)

	var result struct {
		ServerInfo struct {
			Title       string `json:"title"`
			Description string `json:"description"`
			WebsiteURL  string `json:"websiteUrl"`
			Icons       []struct {
				Src      string   `json:"src"`
				MIMEType string   `json:"mimeType"`
				Sizes    []string `json:"sizes"`
			} `json:"icons"`
		} `json:"serverInfo"`
	}
	require.NoError(t, json.Unmarshal(res.Result, &result))

	require.Equal(t, "バトレコ", result.ServerInfo.Title)
	require.Contains(t, result.ServerInfo.Description, "読み取り専用")
	require.Equal(t, "https://vsrecorder.mobi", result.ServerInfo.WebsiteURL)

	// PNG は対応が必須の形式。URL は絶対 URL で渡す(クライアントはこのサーバのホスト名を補わない)
	require.Len(t, result.ServerInfo.Icons, 2)
	for _, icon := range result.ServerInfo.Icons {
		require.True(t, strings.HasPrefix(icon.Src, "https://vsrecorder.mobi/"), icon.Src)
		require.Equal(t, "image/png", icon.MIMEType)
		require.Len(t, icon.Sizes, 1)
	}
}

// 数値・真偽値の引数を文字列で送ってきたときに、型を直して受ける(coerceMcpArgumentTypes)。
func TestCoerceMcpArgumentTypes(t *testing.T) {
	tests := []struct {
		name      string
		arguments string
		want      string
	}{
		{"数字の文字列を数にする", `{"limit":"5"}`, `{"limit":5}`},
		{"前後の空白を除いて読む", `{"limit":" 12 "}`, `{"limit":12}`},
		// 負の数も数にする(範囲の外であることは、ツールが直し方を添えて断る)
		{"負の数", `{"limit":"-1"}`, `{"limit":-1}`},
		{"0", `{"limit":"0"}`, `{"limit":0}`},
		{"真偽値の文字列を真偽値にする", `{"has_memo":"true","include_archived":"false","exclude_default_results":"True"}`, `{"has_memo":true,"include_archived":false,"exclude_default_results":true}`},
		{"ほかの引数は触らない", `{"limit":"5","from":"2026-11-01","opponent_deck":"5","memo_query":"true"}`, `{"limit":5,"from":"2026-11-01","opponent_deck":"5","memo_query":"true"}`},
	}

	for _, tt := range tests {
		t.Run("正常系_"+tt.name, func(t *testing.T) {
			require.JSONEq(t, tt.want, string(coerceMcpArgumentTypes(json.RawMessage(tt.arguments))))
		})
	}

	t.Run("正常系_読み替えられない値は送られてきたバイト列のまま返す", func(t *testing.T) {
		for _, arguments := range []string{
			// 正しい型で送られてきたもの
			`{"limit": 5}`, `{"has_memo": true}`, `{}`,
			// 数として読めない文字列。SDK の検査に断らせる
			`{"limit":"5件"}`, `{"limit":"abc"}`, `{"limit":""}`, `{"limit":"1.5"}`, `{"limit":"1e3"}`, `{"limit":"+5"}`, `{"limit":"0x10"}`,
			// 先頭の 0 は JSON の数として書けない。10 桁以上は int32 に収まるとは限らない
			`{"limit":"007"}`, `{"limit":"1234567890"}`, `{"limit":"-"}`,
			// 真偽値として読めない文字列
			`{"has_memo":"yes"}`, `{"has_memo":"1"}`, `{"has_memo":""}`,
			// 真偽値の引数に数字の文字列、数値の引数に true の文字列は、どちらも直さない
			`{"has_memo":"5"}`, `{"limit":"true"}`,
			// 入れ子の値・オブジェクトでないもの・JSON として読めないもの
			`{"limit":["5"]}`, `{"limit":{"v":"5"}}`, ``, `null`, `["5"]`, `"5"`, `{"limit":`,
		} {
			require.Equal(t, arguments, string(coerceMcpArgumentTypes(json.RawMessage(arguments))), arguments)
		}
	})
}

// 読み替えの対象の名前(mcpIntegerArgumentNames・mcpBooleanArgumentNames)が、ツールの定義と食い違わないこと。
// 数値・真偽値の引数を足して表に足し忘れると、その引数だけ文字列を受けなくなる。逆に、表にある名前を
// 文字列の引数に使うと、利用者が書いた "5" や "true" を勝手に別の型へ変えてしまう。
func TestMcpCoercedArgumentNames(t *testing.T) {
	r, _ := setup4TestMcpController(t, true)

	res := decodeMcpResponse(t, doMcp(t, r, "POST", mcpRequestBody(t, "tools/list", nil), testMcpToken))
	require.Nil(t, res.Error)

	var result struct {
		Tools []struct {
			Name        string `json:"name"`
			InputSchema struct {
				Properties map[string]struct {
					Type string `json:"type"`
				} `json:"properties"`
			} `json:"inputSchema"`
		} `json:"tools"`
	}
	require.NoError(t, json.Unmarshal(res.Result, &result))
	require.NotEmpty(t, result.Tools)

	seenIntegers, seenBooleans := map[string]struct{}{}, map[string]struct{}{}
	for _, tool := range result.Tools {
		for name, property := range tool.InputSchema.Properties {
			_, isInteger := mcpIntegerArgumentNames[name]
			_, isBoolean := mcpBooleanArgumentNames[name]

			switch property.Type {
			case "integer":
				require.True(t, isInteger, "%s の %s は数値の引数なのに、読み替えの表に無い", tool.Name, name)
				seenIntegers[name] = struct{}{}
			case "boolean":
				require.True(t, isBoolean, "%s の %s は真偽値の引数なのに、読み替えの表に無い", tool.Name, name)
				seenBooleans[name] = struct{}{}
			default:
				require.False(t, isInteger || isBoolean, "%s の %s は %s の引数なのに、読み替えの表にある", tool.Name, name, property.Type)
			}
		}
	}

	// 使われなくなった名前を表に残さない
	require.Len(t, seenIntegers, len(mcpIntegerArgumentNames))
	require.Len(t, seenBooleans, len(mcpBooleanArgumentNames))
}

// 文字列で送られてきた数値・真偽値が、直した型でツールへ届くこと(SDK の検査を通る)。
func TestMcpControllerCoercedArguments(t *testing.T) {
	t.Run("正常系_list_decksのlimitとinclude_archivedを文字列で受ける", func(t *testing.T) {
		r, mockUsecase := setup4TestMcpController(t, true)

		var got *entity.McpDeckFilter
		mockUsecase.EXPECT().ListDecks(gomock.Any(), testMcpUID, gomock.Any()).DoAndReturn(
			func(_ context.Context, _ string, filter *entity.McpDeckFilter) ([]*entity.McpDeck, string, error) {
				got = filter
				return nil, "", nil
			},
		)

		isError, text, _ := callMcpTool(t, r, testMcpToken, "list_decks", map[string]any{"limit": "10", "include_archived": "true"})

		require.False(t, isError, text)
		require.Equal(t, &entity.McpDeckFilter{Limit: 10, IncludeArchived: true}, got)
	})

	t.Run("異常系_数に直したあとの範囲の誤りは直し方を添えて断る", func(t *testing.T) {
		r, _ := setup4TestMcpController(t, true)

		isError, text, _ := callMcpTool(t, r, testMcpToken, "list_decks", map[string]any{"limit": "-1"})

		require.True(t, isError)
		require.Equal(t, "limit は 1 以上を指定してください。", text)
	})
}

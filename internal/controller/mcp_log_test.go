package controller

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// mcpFinishedLog は、ツールの呼び出しが終わったときのログ1行のうち、テストで見る部分。
type mcpFinishedLog struct {
	Message     string  `json:"msg"`
	Method      string  `json:"method"`
	Tool        string  `json:"tool"`
	Outcome     string  `json:"outcome"`
	DurationMs  *int64  `json:"duration_ms"`
	ResultBytes *int    `json:"result_bytes"`
	Reason      *string `json:"reason"`
	UserAgent   string  `json:"user_agent"`
	// ツールが addMcpLogAttr で足す欄
	RejectedDeckCode *string `json:"rejected_deck_code"`
}

// captureMcpLogs は、既定のロガーをテストの間だけ差し替えて、出たログ(JSON の行)を貯める。
func captureMcpLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	return &buf
}

// finishedMcpLogs は、貯めたログから「ツールの呼び出しが終わった」行だけを取り出す。
func finishedMcpLogs(t *testing.T, buf *bytes.Buffer) []mcpFinishedLog {
	t.Helper()

	var logs []mcpFinishedLog
	scanner := bufio.NewScanner(bytes.NewReader(buf.Bytes()))
	scanner.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for scanner.Scan() {
		var line mcpFinishedLog
		require.NoError(t, json.Unmarshal(scanner.Bytes(), &line), scanner.Text())
		if line.Message == "mcp tool call finished" {
			logs = append(logs, line)
		}
	}
	require.NoError(t, scanner.Err())

	return logs
}

// ツールの呼び出し1回につき、結果を1行残す(logMcpToolCallFinished)。
func TestMcpToolCallFinishedLog(t *testing.T) {
	callBody := func(name string, arguments map[string]any) string {
		return mcpRequestBody(t, "tools/call", map[string]any{"name": name, "arguments": arguments})
	}

	headers := func(userAgent string) map[string]string {
		h := map[string]string{
			"Content-Type":  "application/json",
			"Accept":        "application/json, text/event-stream",
			"Authorization": "Bearer " + testMcpToken,
		}
		if userAgent != "" {
			h["User-Agent"] = userAgent
		}

		return h
	}

	t.Run("正常系_成功した呼び出しはokと所要時間と結果の大きさとUser-Agentを残す", func(t *testing.T) {
		r, mockUsecase := setup4TestMcpController(t, true)
		buf := captureMcpLogs(t)

		mockUsecase.EXPECT().ListDecks(gomock.Any(), testMcpUID, gomock.Any()).Return(
			[]*entity.McpDeck{{ID: "deck-1", CreatedOn: "2026-11-01", Name: "ひみつのデッキ"}}, "", nil,
		)

		w := doMcpWithHeaders(t, r, http.MethodPost, McpPath, callBody("list_decks", map[string]any{}), headers("Python-urllib/3.12"))
		require.Equal(t, http.StatusOK, w.Code)

		var res mcpResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		var result mcpToolResult
		require.NoError(t, json.Unmarshal(res.Result, &result))
		require.False(t, result.IsError)

		logs := finishedMcpLogs(t, buf)
		require.Len(t, logs, 1)
		require.Equal(t, "tools/call", logs[0].Method)
		require.Equal(t, "list_decks", logs[0].Tool)
		require.Equal(t, "ok", logs[0].Outcome)
		require.NotNil(t, logs[0].DurationMs)
		require.GreaterOrEqual(t, *logs[0].DurationMs, int64(0))
		// 結果の大きさは、返したテキスト(JSON)のバイト数
		require.NotNil(t, logs[0].ResultBytes)
		require.Equal(t, len(result.Content[0].Text), *logs[0].ResultBytes)
		require.Nil(t, logs[0].Reason)
		require.Equal(t, "Python-urllib/3.12", logs[0].UserAgent)

		// 結果の中身(デッキ名)はログに出さない
		require.NotContains(t, buf.String(), "ひみつのデッキ")
	})

	t.Run("異常系_get_deck_cardsが断ったときは断ったコードの種類を残し、応答とコードには出さない", func(t *testing.T) {
		const deckCode = "R3yXyy-zFOP23-MpRypy"
		r, mockUsecase := setup4TestMcpController(t, true)
		buf := captureMcpLogs(t)

		mockUsecase.EXPECT().GetDeckCards(gomock.Any(), testMcpUID, deckCode).Return(
			nil, &entity.McpUnownedDeckCodeError{Kind: entity.McpRejectedDeckCodeOtherUser},
		)

		isError, text, _ := callMcpTool(t, r, testMcpToken, "get_deck_cards", map[string]any{"deck_code": deckCode})
		require.True(t, isError)
		// AI エージェントへの応答は今までどおり(他人が登録したコードかどうかは明かさない)
		require.Equal(t, "このデッキコードは、利用者のデッキに登録されていません。list_decks の deck_code か、get_deck の versions の deck_code を渡してください。", text)

		logs := finishedMcpLogs(t, buf)
		require.Len(t, logs, 1)
		require.Equal(t, "get_deck_cards", logs[0].Tool)
		require.Equal(t, "error", logs[0].Outcome)
		require.NotNil(t, logs[0].RejectedDeckCode)
		require.Equal(t, "other_user", *logs[0].RejectedDeckCode)
		// コードそのものはログに出さない
		require.NotContains(t, buf.String(), deckCode)
	})

	t.Run("正常系_種類の無いエラーや、ほかのツールの呼び出しには断ったコードの欄を付けない", func(t *testing.T) {
		const deckCode = "R3yXyy-zFOP23-MpRypy"
		r, mockUsecase := setup4TestMcpController(t, true)
		buf := captureMcpLogs(t)

		mockUsecase.EXPECT().GetDeckCards(gomock.Any(), testMcpUID, deckCode).Return(nil, apperror.ErrRecordNotFound)
		isError, _, _ := callMcpTool(t, r, testMcpToken, "get_deck_cards", map[string]any{"deck_code": deckCode})
		require.True(t, isError)

		mockUsecase.EXPECT().ListDecks(gomock.Any(), testMcpUID, gomock.Any()).Return(nil, "", nil)
		isError, _, _ = callMcpTool(t, r, testMcpToken, "list_decks", map[string]any{})
		require.False(t, isError)

		logs := finishedMcpLogs(t, buf)
		require.Len(t, logs, 2)
		for _, line := range logs {
			require.Nil(t, line.RejectedDeckCode, line.Tool)
		}
	})

	t.Run("異常系_ツールが断った呼び出しはerrorと返した文言を残す", func(t *testing.T) {
		r, _ := setup4TestMcpController(t, true)
		buf := captureMcpLogs(t)

		isError, text, _ := callMcpTool(t, r, testMcpToken, "list_matches", map[string]any{"result": "loss"})
		require.True(t, isError)

		logs := finishedMcpLogs(t, buf)
		require.Len(t, logs, 1)
		require.Equal(t, "list_matches", logs[0].Tool)
		require.Equal(t, "error", logs[0].Outcome)
		require.NotNil(t, logs[0].Reason)
		require.Equal(t, text, *logs[0].Reason)
		require.Nil(t, logs[0].ResultBytes)
		// User-Agent が無ければ "-"
		require.Equal(t, "-", logs[0].UserAgent)
	})

	t.Run("異常系_引数の検査で断ったときは引数の名前を残し送られてきた値は残さない", func(t *testing.T) {
		tests := []struct {
			name      string
			arguments map[string]any
			want      []string
			secret    string
		}{
			{"型の違う値", map[string]any{"opponent_deck": 8870123}, []string{"/properties/opponent_deck", `has type "integer", want "string"`}, "8870123"},
			{"配列で送られた語", map[string]any{"memo_query": []string{"ひみつの語"}}, []string{"/properties/memo_query", `want "string"`}, "ひみつの語"},
			{"知らない引数", map[string]any{"deckId": "ひみつの値"}, []string{"unexpected additional properties", "deckId"}, "ひみつの値"},
		}

		for _, tt := range tests {
			r, _ := setup4TestMcpController(t, true)
			buf := captureMcpLogs(t)

			isError, text, _ := callMcpTool(t, r, testMcpToken, "list_matches", tt.arguments)
			require.True(t, isError, tt.name)

			logs := finishedMcpLogs(t, buf)
			require.Len(t, logs, 1, tt.name)
			require.Equal(t, "error", logs[0].Outcome, tt.name)
			require.NotNil(t, logs[0].Reason, tt.name)
			for _, want := range tt.want {
				require.Contains(t, *logs[0].Reason, want, "%s: 返した文言は %s", tt.name, text)
			}
			require.NotContains(t, buf.String(), tt.secret, tt.name)
		}
	})

	t.Run("異常系_必須の引数が無いときは足りない引数の名前を残す", func(t *testing.T) {
		r, _ := setup4TestMcpController(t, true)
		buf := captureMcpLogs(t)

		isError, _, _ := callMcpTool(t, r, testMcpToken, "get_record", map[string]any{})
		require.True(t, isError)

		logs := finishedMcpLogs(t, buf)
		require.Len(t, logs, 1)
		require.Contains(t, *logs[0].Reason, "missing properties")
		require.Contains(t, *logs[0].Reason, "record_id")
	})

	t.Run("異常系_知らないツールはプロトコルのエラーの番号だけを残す", func(t *testing.T) {
		r, _ := setup4TestMcpController(t, true)
		buf := captureMcpLogs(t)

		w := doMcp(t, r, "POST", callBody("ひみつのツール", map[string]any{}), testMcpToken)
		require.NotNil(t, decodeMcpResponse(t, w).Error)

		logs := finishedMcpLogs(t, buf)
		require.Len(t, logs, 1)
		require.Equal(t, "error", logs[0].Outcome)
		require.Equal(t, "jsonrpc error -32602", *logs[0].Reason)
	})

	t.Run("異常系_パニックした呼び出しもerrorとして残す", func(t *testing.T) {
		r, mockUsecase := setup4TestMcpController(t, true)
		buf := captureMcpLogs(t)

		mockUsecase.EXPECT().ListPeriods(gomock.Any()).DoAndReturn(func(context.Context) (*entity.McpPeriods, error) {
			panic("ひみつの中身")
		})

		w := doMcp(t, r, "POST", callBody("list_environments", map[string]any{}), testMcpToken)
		require.Equal(t, http.StatusOK, w.Code)

		logs := finishedMcpLogs(t, buf)
		require.Len(t, logs, 1)
		require.Equal(t, "list_environments", logs[0].Tool)
		require.Equal(t, "error", logs[0].Outcome)
		require.Equal(t, "internal error", *logs[0].Reason)
	})

	t.Run("異常系_内部のエラーは返した決まった文言を残し原因は別の行に任せる", func(t *testing.T) {
		r, mockUsecase := setup4TestMcpController(t, true)
		buf := captureMcpLogs(t)

		mockUsecase.EXPECT().ListPeriods(gomock.Any()).Return(nil, context.DeadlineExceeded)

		isError, _, _ := callMcpTool(t, r, testMcpToken, "list_environments", nil)
		require.True(t, isError)

		logs := finishedMcpLogs(t, buf)
		require.Len(t, logs, 1)
		require.Equal(t, mcpInternalErrorMessage, *logs[0].Reason)
	})

	t.Run("正常系_引数の値はログに出さない", func(t *testing.T) {
		r, mockUsecase := setup4TestMcpController(t, true)
		buf := captureMcpLogs(t)

		mockUsecase.EXPECT().ListMatches(gomock.Any(), testMcpUID, gomock.Any()).Return(&entity.McpMatchList{}, nil, nil)

		isError, text, _ := callMcpTool(t, r, testMcpToken, "list_matches", map[string]any{"opponent_deck": "ひみつの相手", "memo_query": "ひみつの語"})
		require.False(t, isError, text)

		logs := finishedMcpLogs(t, buf)
		require.Len(t, logs, 1)
		require.Equal(t, "ok", logs[0].Outcome)
		require.NotContains(t, buf.String(), "ひみつ")
	})

	t.Run("正常系_ツールの呼び出しでない要求には残さない", func(t *testing.T) {
		r, _ := setup4TestMcpController(t, true)
		buf := captureMcpLogs(t)

		require.Equal(t, http.StatusOK, doMcp(t, r, "POST", mcpRequestBody(t, "tools/list", nil), testMcpToken).Code)

		require.Empty(t, finishedMcpLogs(t, buf))
		// 受け付けた行はこれまでどおり残る
		require.Contains(t, buf.String(), `"msg":"mcp request received"`)
	})
}

func TestMcpLogReason(t *testing.T) {
	t.Run("正常系_このコントローラが返す決まった文言はそのまま残す", func(t *testing.T) {
		for _, text := range []string{mcpBusyMessage, mcpTooManyToolCallsMessage, mcpInternalErrorMessage, "limit は 1 以上を指定してください。"} {
			require.Equal(t, text, mcpLogReason(text))
		}
	})

	t.Run("正常系_引数の検査の文言は送られてきた値を伏せる", func(t *testing.T) {
		got := mcpLogReason(`validating "arguments": validating root: validating /properties/limit: type: 5件 has type "string", want "integer"`)

		require.Equal(t, `validating "arguments": validating root: validating /properties/limit: type: (値は残さない) has type "string", want "integer"`, got)
	})

	t.Run("正常系_値の中に同じ言い回しがあっても値の終わりまで伏せる", func(t *testing.T) {
		// 送られてきた値に「 has type 」が入っていても、その後ろを値の続きとして残さない
		got := mcpLogReason(`validating "arguments": validating root: validating /properties/limit: type: ひみつ has type 続き has type "string", want "integer"`)

		require.NotContains(t, got, "ひみつ")
		require.NotContains(t, got, "続き")
		require.True(t, strings.HasSuffix(got, `has type "string", want "integer"`), got)
	})

	t.Run("正常系_検査の文言でなければ伏せない", func(t *testing.T) {
		text := "type: A has type B という文言"

		require.Equal(t, text, mcpLogReason(text))
	})

	t.Run("正常系_制御文字は空白にして長さを切る", func(t *testing.T) {
		require.Equal(t, "1行目 2行目 3", mcpLogReason("1行目\n2行目\t3"))

		long := strings.Repeat("あ", mcpLogReasonMaxLength+50)
		got := []rune(mcpLogReason(long))
		require.Len(t, got, mcpLogReasonMaxLength+1)
		require.Equal(t, '…', got[len(got)-1])

		// ちょうどの長さなら切らない
		exact := strings.Repeat("あ", mcpLogReasonMaxLength)
		require.Equal(t, exact, mcpLogReason(exact))
	})
}

func TestMcpLogUserAgent(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"そのまま", "Python-urllib/3.12", "Python-urllib/3.12"},
		{"無ければハイフン", "", "-"},
		{"印字できるASCII以外は?にする", "agent\r\nfake\tエ", "agent??fake??"},
		{"長さを切る", strings.Repeat("a", mcpLogUserAgentMaxLength+10), strings.Repeat("a", mcpLogUserAgentMaxLength)},
	}

	for _, tt := range tests {
		t.Run("正常系_"+tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, mcpLogUserAgent(tt.in))
		})
	}
}

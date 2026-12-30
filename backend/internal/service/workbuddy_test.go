//go:build unit

package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func workBuddyTestAccount() *Account {
	return &Account{ID: 81, Platform: PlatformWorkBuddy, Type: AccountTypeAPIKey, Concurrency: 1, Credentials: map[string]any{
		"api_key": "test-token", "workbuddy_uid": "test-user", "workbuddy_enterprise_id": "test-org",
		"base_url": "https://untrusted.example", "api_protocol": "anthropic",
	}}
}

func workBuddyTestUpstream(data string) *httpUpstreamRecorder {
	return &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(data)),
	}}
}

func TestWorkBuddyGateway(t *testing.T) {
	const sse = `data: {"id":"chatcmpl-1","model":"deepseek-v4.1-flash","choices":[{"index":0,"delta":{"role":"assistant","content":"hello"}}]}

data: {"choices":[{"index":0,"delta":{"content":" world"},"finish_reason":"stop"}]}

data: {"choices":[],"usage":{"prompt_tokens":7,"completion_tokens":3}}

data: [DONE]

`
	for _, tc := range []struct{ path, input, textPath, terminal string }{
		{"/v1/chat/completions", `"messages":[{"role":"user","content":"hi"}]`, "choices.0.message.content", "[DONE]"},
		{"/v1/responses", `"input":"hi"`, "output.0.content.0.text", "response.completed"},
		{"/v1/messages", `"max_tokens":128,"messages":[{"role":"user","content":"hi"}]`, "content.0.text", "message_stop"},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", tc.path, stream), func(t *testing.T) {
				body := fmt.Sprintf(`{"model":"deepseek-v4.1-flash","stream":%t,%s}`, stream, tc.input)
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(body))
				c.Request.Header.Set("X-User-Id", "not-the-account")
				up := workBuddyTestUpstream(sse)
				svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
				a := workBuddyTestAccount()
				var result *OpenAIForwardResult
				var err error
				ctx := c.Request.Context()
				switch tc.path {
				case "/v1/chat/completions":
					result, err = svc.ForwardAsChatCompletions(ctx, c, a, []byte(body), "", "")
				case "/v1/messages":
					result, err = svc.ForwardAsAnthropic(ctx, c, a, []byte(body), "", "")
				default:
					result, err = svc.Forward(ctx, c, a, []byte(body))
				}
				require.NoError(t, err, rec.Body.String())
				require.Equal(t, "https://www.workbuddy.cn/v2/chat/completions", up.lastReq.URL.String())
				require.Equal(t, "Bearer test-token", up.lastReq.Header.Get("Authorization"))
				require.Equal(t, "test-user", up.lastReq.Header.Get("X-User-Id"))
				require.Equal(t, "test-org", up.lastReq.Header.Get("X-Tenant-Id"))
				require.NotEmpty(t, up.lastReq.Header.Get("X-Conversation-ID"))
				require.True(t, gjson.GetBytes(up.lastBody, "stream").Bool())
				require.Equal(t, "system", gjson.GetBytes(up.lastBody, "messages.0.role").String())
				require.True(t, gjson.GetBytes(up.lastBody, "stream_options.include_usage").Bool())
				require.Equal(t, stream, result.Stream)
				require.Equal(t, 7, result.Usage.InputTokens)
				require.Equal(t, 3, result.Usage.OutputTokens)
				if stream {
					require.Contains(t, rec.Body.String(), tc.terminal)
				} else {
					require.Equal(t, "hello world", gjson.Get(rec.Body.String(), tc.textPath).String(), rec.Body.String())
				}
			})
		}
	}
}

func TestWorkBuddyAccountProbe(t *testing.T) {
	account := workBuddyTestAccount()
	account.Credentials["account_mode"] = "global"
	svc, upstream := adaptiveCNAccountTestService(account, adaptiveCNChatTestResponse())
	c, recorder := newTestContext()
	require.NoError(t, svc.TestAccountConnection(c, account.ID, "", "hi", AccountTestModeDefault))
	require.Len(t, upstream.requests, 1)
	require.Equal(t, "https://www.workbuddy.ai/v2/chat/completions", upstream.requests[0].URL.String())
	require.Equal(t, "test-user", upstream.requests[0].Header.Get("X-User-Id"))
	require.Equal(t, "system", gjson.GetBytes(upstream.bodies[0], "messages.0.role").String())
	require.True(t, gjson.GetBytes(upstream.bodies[0], "stream").Bool())
	require.Contains(t, recorder.Body.String(), `"type":"test_complete"`)
}

func TestWorkBuddyCatalog(t *testing.T) {
	a := workBuddyTestAccount()
	a.Credentials["account_mode"] = "global"
	up := workBuddyTestUpstream(`{"code":0,"data":{"models":[{"id":"b"},{"id":"hidden","disabled":true},{"modelId":"a"},{"id":"b"}]}}`)
	svc := &AccountTestService{cfg: upstreamModelSyncTestConfig(), httpUpstream: up}
	models, err := svc.FetchUpstreamSupportedModels(context.Background(), a)
	require.NoError(t, err)
	require.Equal(t, []string{"a", "b"}, models)
	require.Equal(t, "https://www.workbuddy.ai/v3/config", up.lastReq.URL.String())
	require.True(t, up.lastReq.Close)
	_, bounded := up.lastReq.Context().Deadline()
	require.True(t, bounded)
	require.Equal(t, "www.workbuddy.ai", up.lastReq.Header.Get("X-Domain"))
	require.Equal(t, "test-org", up.lastReq.Header.Get("X-Enterprise-Id"))
	require.Empty(t, up.lastReq.Header.Get("X-Conversation-ID"))
	a.Credentials["account_mode"] = "invalid"
	require.Error(t, a.validateWorkBuddy())
	require.Empty(t, a.GetOpenAIBaseURL())
}

func TestWorkBuddyDSH(t *testing.T) {
	raw := []byte(`{"messages":[{"role":"user","content":"hi"},{"role":"assistant","reasoning_content":"prior","tool_calls":[{"id":"x"}]}],"tools":[{"type":"function","function":{"name":"read","parameters":{"required":"path","properties":{"path":{"type":"string"}}}}}],"tool_choice":{"type":"function","function":{"name":"read"}}}`)
	body, err := prepareWorkBuddyChat(raw, true)
	require.NoError(t, err)
	require.Equal(t, "read", gjson.GetBytes(body, "tool_choice").String())
	require.Equal(t, "prior", gjson.GetBytes(body, "messages.2.reasoning").String())
	require.Equal(t, "path", gjson.GetBytes(body, "tools.0.function.parameters.required.0").String())
	normal, err := workBuddyChatBody(raw)
	require.NoError(t, err)
	require.Equal(t, "required", gjson.GetBytes(normal, "tool_choice").String())
	body, err = prepareWorkBuddyChat([]byte(`{"messages":[{"role":"user","content":"ok"}],"tool_choice":"none","tools":[{}]}`), true)
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(body, "tools").Exists())
}

func TestWorkBuddyReplayReasoning(t *testing.T) {
	body, err := workBuddyChatBody([]byte(`{"messages":[
		{"role":"user","content":"hello"},
		{"role":"assistant","content":[{"type":"reasoning_text","text":"private"}]},
		{"role":"assistant","content":[{"type":"reasoning","text":"private"},{"type":"output_text","text":"ok"}]},
		{"role":"assistant","content":[{"type":"thinking","text":"private"}],"tool_calls":[{"id":"call1"}]},
		{"role":"tool","tool_call_id":"call1","content":"result"},
		{"role":"user","content":[{"type":"input_text","text":"next"},{"type":"input_image","image_url":"https://example.org/image"}]}
	]}`))
	require.NoError(t, err)
	require.NotContains(t, string(body), "private")
	require.Equal(t, "ok", gjson.GetBytes(body, "messages.2.content.0.text").String())
	require.Equal(t, "call1", gjson.GetBytes(body, "messages.3.tool_calls.0.id").String())
	require.Equal(t, "result", gjson.GetBytes(body, "messages.4.content").String())
	require.Equal(t, "text", gjson.GetBytes(body, "messages.5.content.0.type").String())
	require.Equal(t, "https://example.org/image", gjson.GetBytes(body, "messages.5.content.1.image_url.url").String())
}

func TestWorkBuddyDSHChannelRejection(t *testing.T) {
	for _, raw := range []string{`{"code":"11128"}`, `{"error":{"code":11128}}`} {
		resp := &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader(raw))}
		normalizeWorkBuddyBadRequest(resp)
		require.Equal(t, 400, resp.StatusCode)
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Contains(t, extractUpstreamErrorMessage(data), "rejected this channel")
	}
	raw := `{"code":401,"request_id":"11128"}`
	resp := &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader(raw))}
	normalizeWorkBuddyBadRequest(resp)
	require.Equal(t, 403, resp.StatusCode)
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, raw, string(data))
}

func TestWorkBuddyBadRequestDetails(t *testing.T) {
	for _, code := range []int{11101, 11115, 11128, 11135} {
		raw := fmt.Sprintf(`{"code":%d,"msg":"sensitive"}`, code)
		resp := &http.Response{Body: io.NopCloser(strings.NewReader(raw))}
		normalizeWorkBuddyBadRequest(resp)
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Contains(t, extractUpstreamErrorMessage(data), fmt.Sprintf("WorkBuddy %d", code))
		require.NotContains(t, string(data), "sensitive")
	}
}

func TestWorkBuddyToolCalls(t *testing.T) {
	body, err := workBuddyChatBody([]byte(`{"messages":[{"role":"developer","content":"instructions"},{"role":"user","content":[{"type":"image_url","image_url":"https://example.org/image"}]}],"tools":[{"function":{"name":"a"}},{"function":{"name":"b"}}],"tool_choice":{"type":"function","function":{"name":"b"}}}`))
	require.NoError(t, err)
	require.Equal(t, "system", gjson.GetBytes(body, "messages.0.role").String())
	require.Equal(t, "https://example.org/image", gjson.GetBytes(body, "messages.1.content.0.image_url.url").String())
	require.Equal(t, "required", gjson.GetBytes(body, "tool_choice").String())
	require.Equal(t, "b", gjson.GetBytes(body, "tools.0.function.name").String())
	up := workBuddyTestUpstream(`data: {"choices":[{"delta":{"reasoning_content":"think","tool_calls":[{"index":0,"id":"call1","function":{"name":"b","arguments":"{"}}]}}]}
data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"}"}}]},"finish_reason":"tool_calls"}]}
data: [DONE]

`)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig()}
	svc.bufferWorkBuddyStream(c, workBuddyTestAccount(), up.resp)
	data, err := io.ReadAll(up.resp.Body)
	require.NoError(t, err)
	require.Equal(t, "think", gjson.GetBytes(data, "choices.0.message.reasoning_content").String())
	require.Equal(t, "{}", gjson.GetBytes(data, "choices.0.message.tool_calls.0.function.arguments").String())
}

func TestWorkBuddyRejectsIncompleteStream(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig()}
	for _, payload := range []string{`[DONE]`, `{"error":{"message":"bad"}}`, `{"choices":[{"delta":{"content":"partial"}}]}`} {
		resp := workBuddyTestUpstream("data: " + payload + "\n\n").resp
		svc.bufferWorkBuddyStream(c, workBuddyTestAccount(), resp)
		require.Equal(t, http.StatusBadGateway, resp.StatusCode)
	}
}

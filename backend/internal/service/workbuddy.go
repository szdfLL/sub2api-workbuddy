package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

// WorkBuddy 只提供 Chat Completions 上游。令牌沿用 api_key 的脱敏、更新与导入逻辑。
const (
	workBuddyCNBase     = "https://www.workbuddy.cn/v2"
	workBuddyGlobalBase = "https://www.workbuddy.ai/v2"
	workBuddyTestModel  = "deepseek-v4.1-flash"
)

// DefaultWorkBuddyModelIDs 仅在未配置模型映射时兜底，实际权限以账号目录为准。
func DefaultWorkBuddyModelIDs() []string {
	return []string{workBuddyTestModel, "glm-5.3-flash", "glm-5.3"}
}

func (a *Account) workBuddyBaseURL() string {
	switch a.GetCredential("account_mode") {
	case "cn", "":
		return workBuddyCNBase
	case "global":
		return workBuddyGlobalBase
	default:
		return ""
	}
}

func (a *Account) validateWorkBuddy() error {
	if a.Platform != PlatformWorkBuddy {
		return nil
	}
	if a.Type != AccountTypeAPIKey || strings.TrimSpace(a.GetCredential("api_key")) == "" {
		return errors.New("WorkBuddy requires an access token in api_key")
	}
	if a.workBuddyBaseURL() == "" {
		return errors.New("invalid WorkBuddy region")
	}
	if a.workBuddyEnabled("auto_refresh") && strings.TrimSpace(a.GetCredential("refresh_token")) == "" {
		return errors.New("WorkBuddy automatic refresh requires a refresh token")
	}
	for _, key := range []string{"api_key", "refresh_token", "workbuddy_uid", "workbuddy_enterprise_id"} {
		if strings.ContainsAny(a.GetCredential(key), "\r\n") {
			return fmt.Errorf("invalid WorkBuddy %s", key)
		}
	}
	return nil
}

func (a *Account) applyWorkBuddyHeaders(req *http.Request, c *gin.Context, body []byte) {
	a.applyWorkBuddyIdentity(req)
	h := req.Header
	h.Set("X-Requested-With", "XMLHttpRequest")
	h.Set("X-Product", "SaaS")
	if req.Method == http.MethodGet {
		return
	}
	h.Set("X-Private-Data", "true")
	h.Set("X-Agent-Intent", "craft")
	h.Set("X-Agent-Type", "main")
	h.Set("X-Agent-Purpose", "conversation")
	h.Set("X-Agent-Runtime", "local-agent")
	h.Set("X-Agent-Core", "agent-cli")
	h.Set("X-Auth-Method", "bearer")
	session := resolveOpenCodeSessionID(c, nil, true, append(openCodeInboundBodies(c), body)...)
	h.Set("X-Conversation-ID", deriveStableUUIDv4(fmt.Sprintf("workbuddy:%d:%d:%s", a.ID, getAPIKeyIDFromContext(c), session)))
	turn := strings.ReplaceAll(uuid.NewString(), "-", "")
	h.Set("X-Conversation-Request-ID", turn)
	h.Set("X-Root-Request-ID", turn)
	h.Set("X-Conversation-Message-ID", h.Get("X-Request-ID"))
}

func (a *Account) applyWorkBuddyIdentity(req *http.Request) {
	h := req.Header
	h.Set("Accept", "application/json")
	h.Set("X-Domain", req.URL.Hostname())
	product := "WorkBuddy"
	if a.workBuddyBaseURL() == workBuddyGlobalBase {
		product = "workbuddy-ai"
	}
	h.Set("X-Client-Product", product)
	if uid := strings.TrimSpace(a.GetCredential("workbuddy_uid")); uid != "" {
		h.Set("X-User-Id", uid)
	}
	if org := strings.TrimSpace(a.GetCredential("workbuddy_enterprise_id")); org != "" {
		h.Set("X-Enterprise-Id", org)
		h.Set("X-Tenant-Id", org)
	}
	messageID := strings.ReplaceAll(uuid.NewString(), "-", "")
	h.Set("X-Request-ID", messageID)
}

// 不改变客户端的 stream 语义；非流式由网关收齐 SSE 后再走原有的协议转换。
func workBuddyChatBody(body []byte) ([]byte, error) {
	return prepareWorkBuddyChat(body, false)
}

func prepareWorkBuddyChat(body []byte, dsh bool) ([]byte, error) {
	var request map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&request); err != nil || request == nil {
		return nil, errors.New("invalid WorkBuddy chat request")
	}
	request["stream"] = true
	request["stream_options"] = map[string]bool{"include_usage": true}
	messages, _ := request["messages"].([]any)
	if dsh {
		if err := adaptDSHWorkBuddy(request, messages); err != nil {
			return nil, err
		}
	}
	normalized := messages[:0]
	for _, raw := range messages {
		msg, _ := raw.(map[string]any)
		if msg["role"] == "developer" {
			msg["role"] = "system"
		}
		// Clients can replay Responses reasoning blocks on later turns.
		// These are not valid WorkBuddy chat content, even for reasoning models.
		if parts, ok := msg["content"].([]any); ok {
			kept := parts[:0]
			for _, part := range parts {
				item, _ := part.(map[string]any)
				kind, _ := item["type"].(string)
				switch strings.TrimSpace(kind) {
				case "reasoning", "reasoning_text", "thinking", "redacted_thinking":
					continue
				case "input_text", "output_text":
					item["type"] = "text"
				case "input_image":
					item["type"] = "image_url"
				}
				if url, ok := item["image_url"].(string); ok {
					item["image_url"] = map[string]string{"url": url}
				}
				kept = append(kept, part)
			}
			if len(kept) == 0 && len(parts) > 0 {
				calls, _ := msg["tool_calls"].([]any)
				if msg["role"] == "assistant" && len(calls) == 0 && msg["function_call"] == nil {
					continue
				}
				msg["content"] = ""
			} else {
				msg["content"] = kept
			}
		}
		normalized = append(normalized, raw)
	}
	messages = normalized
	if len(messages) == 0 {
		return nil, errors.New("WorkBuddy requires at least one chat message")
	}
	request["messages"] = messages
	// 国际版要求第一条消息为 system（11128）；保留已有指令及其顺序。
	if len(messages) > 0 {
		first, _ := messages[0].(map[string]any)
		if first["role"] != "system" {
			request["messages"] = append([]any{map[string]string{"role": "system", "content": "You are a helpful assistant."}}, messages...)
		}
	}
	// 上游不接受对象形式的 tool_choice；限定为指定函数并要求调用。
	if choice, ok := request["tool_choice"].(map[string]any); ok {
		fn, _ := choice["function"].(map[string]any)
		name, _ := fn["name"].(string)
		tools, _ := request["tools"].([]any)
		for _, raw := range tools {
			tool, _ := raw.(map[string]any)
			def, _ := tool["function"].(map[string]any)
			if name != "" && def["name"] == name {
				request["tools"] = []any{raw}
				request["tool_choice"] = "required"
				break
			}
		}
		if _, invalid := request["tool_choice"].(map[string]any); invalid {
			return nil, errors.New("WorkBuddy tool_choice must reference a declared function")
		}
	}
	return json.Marshal(request)
}

// Map WB business codes without echoing raw provider payloads or prompt text.
func normalizeWorkBuddyBadRequest(resp *http.Response) {
	if resp.Body == nil {
		return
	}
	const maxSize = 64 << 10
	original := resp.Body
	raw, err := io.ReadAll(io.LimitReader(original, maxSize+1))
	if err != nil || len(raw) > maxSize {
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(raw), original), original}
		return
	}
	_ = original.Close()
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	code := gjson.GetBytes(raw, "code").Int()
	if code == 0 {
		code = gjson.GetBytes(raw, "error.code").Int()
	}
	if resp.StatusCode == http.StatusForbidden {
		// These are request-level rejections, not a reason to rotate credentials.
		// Keep all other 403s on the standard account error path.
		if code != 11128 && code != 11140 {
			return
		}
		resp.StatusCode = http.StatusBadRequest
		resp.Status = "400 Bad Request"
	}
	var hint string
	switch code {
	case 11101:
		hint = "Invalid chat parameters. Check message content types and tool definitions."
	case 11115:
		hint = "Prompt is too long. Shorten the conversation or start a new chat."
	case 11128:
		hint = "WorkBuddy rejected this channel. Use a provider-approved integration."
	case 11140:
		hint = "WorkBuddy rejected the request under its content policy."
	case 11135:
		hint = "Invalid image data. Remove or replace the image."
	default:
		if extractUpstreamErrorMessage(raw) != "" {
			return
		}
		hint = "Chat request rejected. Check the selected model and request format."
	}
	label := "WorkBuddy HTTP 400"
	if code > 0 {
		label = fmt.Sprintf("WorkBuddy %d", code)
	}
	data, _ := json.Marshal(map[string]any{"error": map[string]string{
		"type": "invalid_request_error", "message": label + ": " + hint,
	}})
	resp.Body = io.NopCloser(bytes.NewReader(data))
	resp.ContentLength = int64(len(data))
	resp.Header.Del("Content-Length")
	if resp.Header != nil {
		resp.Header.Set("Content-Type", "application/json")
	}
}

// 将 /v3/config 的目录转换为通用同步器识别的结构，不保存其他账号配置。
func workBuddyModelCatalog(body []byte) ([]byte, error) {
	if !gjson.ValidBytes(body) {
		return nil, errors.New("invalid WorkBuddy JSON")
	}
	entries := gjson.GetBytes(body, "data.models")
	if !entries.IsArray() {
		entries = gjson.GetBytes(body, "models")
	}
	if !entries.IsArray() || gjson.GetBytes(body, "code").Int() != 0 {
		return nil, errors.New("invalid WorkBuddy model catalog")
	}
	var models []map[string]any
	for _, item := range entries.Array() {
		if item.Get("disabled").Bool() {
			continue
		}
		id := ""
		for _, key := range []string{"id", "modelId", "model"} {
			if id = strings.TrimSpace(item.Get(key).String()); id != "" {
				break
			}
		}
		if id != "" {
			models = append(models, map[string]any{
				"id": id, "display_name": item.Get("name").String(),
				"context_window":    item.Get("maxInputTokens").Int(),
				"max_output_tokens": item.Get("maxOutputTokens").Int(),
				"supportsImages":    item.Get("supportsImages").Value(),
				"reasoning":         item.Get("supportsReasoning").Value(),
			})
		}
	}
	return json.Marshal(map[string]any{"data": models})
}

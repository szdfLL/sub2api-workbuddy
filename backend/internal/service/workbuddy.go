package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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
	var request map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&request); err != nil || request == nil {
		return nil, errors.New("invalid WorkBuddy chat request")
	}
	request["stream"] = true
	request["stream_options"] = map[string]bool{"include_usage": true}
	messages, _ := request["messages"].([]any)
	for _, raw := range messages {
		msg, _ := raw.(map[string]any)
		if msg["role"] == "developer" {
			msg["role"] = "system"
		}
		parts, _ := msg["content"].([]any)
		for _, part := range parts {
			item, _ := part.(map[string]any)
			if url, ok := item["image_url"].(string); ok {
				item["image_url"] = map[string]string{"url": url}
			}
		}
	}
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

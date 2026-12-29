package service

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func workBuddyStreamError(payload string) bool {
	return !gjson.Valid(payload) || gjson.Get(payload, "error").Value() != nil || gjson.Get(payload, "code").Int() != 0
}

type workBuddyTool struct {
	id, name string
	args     strings.Builder
}

type workBuddyChoice struct {
	text, reasoning, refusal strings.Builder
	tools                    map[int]*workBuddyTool
	finish                   string
}

func (w *workBuddyChoice) add(chunk apicompat.ChatChunkChoice) {
	d := chunk.Delta
	if d.Content != nil {
		w.text.WriteString(*d.Content)
	}
	if d.ReasoningContent != nil {
		w.reasoning.WriteString(*d.ReasoningContent)
	} else if d.Reasoning != nil {
		w.reasoning.WriteString(*d.Reasoning)
	}
	if d.Refusal != nil {
		w.refusal.WriteString(*d.Refusal)
	}
	for i, call := range d.ToolCalls {
		if call.Index != nil {
			i = *call.Index
		}
		if w.tools[i] == nil {
			w.tools[i] = &workBuddyTool{}
		}
		t := w.tools[i]
		if call.ID != "" {
			t.id = call.ID
		}
		if call.Function.Name != "" {
			t.name = call.Function.Name
		}
		t.args.WriteString(call.Function.Arguments)
	}
	if chunk.FinishReason != nil {
		w.finish = *chunk.FinishReason
	}
}

func (w *workBuddyChoice) message() apicompat.ChatMessage {
	content, _ := json.Marshal(w.text.String())
	msg := apicompat.ChatMessage{Role: "assistant", Content: content, ReasoningContent: w.reasoning.String(), Refusal: w.refusal.String()}
	for _, i := range slices.Sorted(maps.Keys(w.tools)) {
		t := w.tools[i]
		msg.ToolCalls = append(msg.ToolCalls, apicompat.ChatToolCall{
			ID: t.id, Type: "function", Function: apicompat.ChatFunctionCall{Name: t.name, Arguments: t.args.String()},
		})
	}
	return msg
}

// 复用 CC 的读间隔超时、用量与模型观测。限制原始 SSE 总量，避免无限制聚合。
// 出错时生成上游错误响应，让三条入口分别按原有策略处理重试和错误格式。
func (s *OpenAIGatewayService) bufferWorkBuddyStream(c *gin.Context, account *Account, resp *http.Response) {
	defer resp.Body.Close()
	limited := &io.LimitedReader{R: resp.Body, N: resolveUpstreamResponseReadLimit(s.cfg) + 1}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{limited, resp.Body}
	out := apicompat.ChatCompletionsResponse{Object: "chat.completion"}
	choices := make(map[int]*workBuddyChoice)
	scan := s.scanCCStream(c, resp, account, "", "workbuddy", resp.Header.Get("X-Request-ID"), time.Now(), func(chunk *apicompat.ChatCompletionsChunk) {
		if out.ID == "" {
			out.ID = chunk.ID
		}
		if out.Model == "" {
			out.Model = chunk.Model
		}
		if out.Created == 0 {
			out.Created = chunk.Created
		}
		if chunk.Usage != nil {
			out.Usage = chunk.Usage
			if out.Usage.TotalTokens == 0 {
				out.Usage.TotalTokens = out.Usage.PromptTokens + out.Usage.CompletionTokens
			}
		}
		for _, delta := range chunk.Choices {
			if choices[delta.Index] == nil {
				choices[delta.Index] = &workBuddyChoice{tools: make(map[int]*workBuddyTool)}
			}
			choices[delta.Index].add(delta)
		}
	})
	complete := scan.Err == nil && limited.N > 0 && len(choices) > 0
	for _, i := range slices.Sorted(maps.Keys(choices)) {
		w := choices[i]
		if w.finish == "" {
			complete = false
			break
		}
		out.Choices = append(out.Choices, apicompat.ChatChoice{Index: i, Message: w.message(), FinishReason: w.finish})
	}
	data, err := json.Marshal(out)
	if !complete || err != nil {
		resp.StatusCode = http.StatusBadGateway
		resp.Status = "502 Bad Gateway"
		data = []byte(`{"error":{"type":"upstream_error","message":"Incomplete or invalid WorkBuddy stream"}}`)
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	resp.ContentLength = int64(len(data))
	resp.Header.Del("Content-Length")
	resp.Header.Set("Content-Type", "application/json")
}

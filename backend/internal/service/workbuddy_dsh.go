package service

import (
	"errors"
	"strings"
)

// Only set by the authenticated DSH route, never from client headers.
const DSHWorkBuddyKey = "sub2api.dsh.workbuddy"

func adaptDSHWorkBuddy(req map[string]any, messages []any) error {
	for _, raw := range messages {
		msg, _ := raw.(map[string]any)
		if msg["role"] != "assistant" {
			continue
		}
		if reasoning, ok := msg["reasoning_content"].(string); ok && reasoning != "" && msg["reasoning"] == nil {
			msg["reasoning"] = reasoning
		}
		if calls, _ := msg["tool_calls"].([]any); len(calls) > 0 && msg["content"] == nil {
			msg["content"] = ""
		}
	}

	choice, _ := req["tool_choice"].(string)
	if obj, ok := req["tool_choice"].(map[string]any); ok {
		kind, _ := obj["type"].(string)
		choice = strings.ToLower(strings.TrimSpace(kind))
		switch choice {
		case "function":
			fn, _ := obj["function"].(map[string]any)
			name, _ := fn["name"].(string)
			if name == "" {
				name, _ = obj["name"].(string)
			}
			if name == "" {
				return errors.New("DSH: missing function name in tool_choice")
			}
			choice = name
		case "auto", "required", "none":
		default:
			return errors.New("DSH: unsupported tool_choice type")
		}
	}
	if strings.EqualFold(strings.TrimSpace(choice), "none") {
		for _, k := range []string{"tools", "functions", "tool_choice", "function_call", "parallel_tool_calls"} {
			delete(req, k)
		}
		return nil
	}
	tools, _ := req["tools"].([]any)
	declared := false
	for _, raw := range tools {
		tool, _ := raw.(map[string]any)
		fn, _ := tool["function"].(map[string]any)
		if fn["name"] == choice {
			declared = true
		}
		normalizeDSHSchema(fn["parameters"], 0)
	}
	switch choice {
	case "", "auto":
		if len(tools) == 0 || choice == "" {
			delete(req, "tool_choice")
		} else {
			req["tool_choice"] = choice
		}
	default:
		if !declared && (choice != "required" || len(tools) == 0) {
			return errors.New("DSH: tool_choice requires a declared function")
		}
		req["tool_choice"] = choice
	}
	return nil
}

// Walk schema positions only. A property named "required" is a user field.
func normalizeDSHSchema(value any, depth int) {
	node, ok := value.(map[string]any)
	if !ok || depth > 48 {
		return
	}
	switch required := node["required"].(type) {
	case string:
		if required == "" {
			delete(node, "required")
		} else {
			node["required"] = []string{required}
		}
	case []any:
		names := make([]string, 0, len(required))
		seen := map[string]bool{}
		for _, v := range required {
			if name, ok := v.(string); ok && name != "" && !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
		node["required"] = names
	default:
		delete(node, "required")
	}
	if items, ok := node["items"].([]any); ok {
		if len(items) > 0 && node["prefixItems"] == nil {
			node["prefixItems"] = items
		}
		delete(node, "items")
		if tail, exists := node["additionalItems"]; exists {
			node["items"] = tail
			delete(node, "additionalItems")
		}
	}
	for _, key := range []string{"properties", "$defs", "definitions", "patternProperties"} {
		children, _ := node[key].(map[string]any)
		for _, child := range children {
			normalizeDSHSchema(child, depth+1)
		}
	}
	for _, key := range []string{"oneOf", "anyOf", "allOf", "prefixItems"} {
		children, _ := node[key].([]any)
		for _, child := range children {
			normalizeDSHSchema(child, depth+1)
		}
	}
	for _, key := range []string{"items", "additionalProperties", "not", "contains"} {
		normalizeDSHSchema(node[key], depth+1)
	}
}

package api

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolResult marshals data after redacting secrets and wraps it for MCP.
func ToolResult(data any, failed bool) (*mcp.CallToolResult, any, error) {
	b, err := json.Marshal(Redact(data))
	if err != nil {
		return nil, nil, fmt.Errorf("encode result: %w", err)
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(b)}},
		IsError: failed,
	}, nil, nil
}

// ErrorResult returns the stable error envelope used by every tool.
func ErrorResult(code, message, hint string) (*mcp.CallToolResult, any, error) {
	return ToolResult(map[string]any{
		"error": map[string]any{"code": code, "message": message, "hint": hint},
	}, true)
}

var secretKeys = map[string]bool{
	"token":                true,
	"refresh_token":        true,
	"refreshtoken":         true,
	"access_code":          true,
	"accesscode":           true,
	"access_sign":          true,
	"accesssign":           true,
	"password":             true,
	"legacypassworddigest": true,
	"plusaccesscode":       true,
	"plusaccesssign":       true,
	"authorization":        true,
}

// Redact removes credential fields recursively from maps, slices and structs.
func Redact(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var generic any
	if err := json.Unmarshal(b, &generic); err != nil {
		return v
	}
	return redactJSON(generic)
}

func redactJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if secretKeys[strings.ToLower(k)] {
				continue
			}
			out[k] = redactJSON(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = redactJSON(val)
		}
		return out
	default:
		return v
	}
}

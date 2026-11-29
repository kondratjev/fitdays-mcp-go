package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestAuxiliaryHistory(t *testing.T) {
	cs, _, _ := measurementTools(t, auxPayload())
	out := callJSON(t, cs, "get_auxiliary_history", map[string]any{"collection": "girth"})
	rows := out["rows"].([]any)
	if len(rows) != 3 {
		t.Fatalf("rows = %v", out)
	}
	row := rows[0].(map[string]any)
	if row["measured_time"] != float64(1756000000) || row["body_part"] != "waist" {
		t.Fatalf("row = %v", row)
	}
	normalized, _ := row["normalized"].(map[string]any)
	if normalized["waist_cm"] != float64(80) {
		t.Fatalf("normalized = %v", row)
	}

	page := callJSON(t, cs, "get_auxiliary_history", map[string]any{
		"collection": "girth", "limit": 1, "offset": 1,
	})
	rows = page["rows"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["body_part"] != "hip" {
		t.Fatalf("page = %v", page)
	}
	old := callJSON(t, cs, "get_auxiliary_history", map[string]any{
		"collection": "girth", "since": "2000-01-01T00:00:00Z",
	})
	if old["truncated"] != true {
		t.Fatalf("expected truncated auxiliary history, got %v", old)
	}

	height := callJSON(t, cs, "get_auxiliary_history", map[string]any{"collection": "height"})
	if rows, ok := height["rows"].([]any); !ok || len(rows) != 0 {
		t.Fatalf("null height = %v", height)
	}
}

func TestAuxiliaryHistoryUnknownCollection(t *testing.T) {
	cs, _, _ := measurementTools(t, auxPayload())
	res, err := cs.CallTool(context.Background(), toolCall("get_auxiliary_history", map[string]any{"collection": "bogus"}))
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(contentText(res), "height") {
		t.Fatalf("expected enum error, got %s", contentText(res))
	}
}

func TestRawCollectionRedactsTokens(t *testing.T) {
	cs, _, _ := measurementTools(t, auxPayload())
	out := callJSON(t, cs, "get_raw_collection", map[string]any{"collection": "account"})
	data, _ := out["data"].(map[string]any)
	if data["email"] != "u@example.com" {
		t.Fatalf("raw account = %v", out)
	}
	text := contentText(mustCall(t, cs, "get_raw_collection", map[string]any{"collection": "account"}))
	if strings.Contains(text, "secret-token") || strings.Contains(text, "refresh-token") {
		t.Fatalf("token leaked: %s", text)
	}
}

func TestRawCollectionUnknownKey(t *testing.T) {
	cs, _, _ := measurementTools(t, auxPayload())
	res, err := cs.CallTool(context.Background(), toolCall("get_raw_collection", map[string]any{"collection": "bogus"}))
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(contentText(res), "account") {
		t.Fatalf("expected available keys, got %s", contentText(res))
	}
}

func TestRawCollectionPaginatesArrays(t *testing.T) {
	cs, _, _ := measurementTools(t, auxPayload())
	out := callJSON(t, cs, "get_raw_collection", map[string]any{"collection": "rulers_list", "limit": 1, "offset": 1})
	rows := out["rows"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["body_part"] != "hip" {
		t.Fatalf("raw page = %v", out)
	}
	if out["total"] != float64(3) {
		t.Fatalf("total = %v", out)
	}
}

func TestRawCollectionFindsNestedPlusPayloads(t *testing.T) {
	raw := map[string]any{
		"sync":       map[string]any{"account": map[string]any{"account_id": 42}},
		"increments": map[string]any{"users": []any{map[string]any{"uid": 42}}},
	}
	if value, ok := rawCollectionValue(raw, "account"); !ok || value.(map[string]any)["account_id"] != 42 {
		t.Fatalf("nested account = %v, %v", value, ok)
	}
	if _, ok := rawCollectionValue(raw, "users"); !ok {
		t.Fatal("nested users missing")
	}
	keys := strings.Join(rawCollectionKeys(raw), ",")
	if !strings.Contains(keys, "account") || !strings.Contains(keys, "users") {
		t.Fatalf("keys = %s", keys)
	}
}

func auxPayload() map[string]any {
	payload := measurementPayload()
	delete(payload, "height_list")
	payload["account"] = map[string]any{
		"uid": 1, "active_suid": 7, "email": "u@example.com",
		"token": "secret-token", "refresh_token": "refresh-token",
	}
	payload["rulers_list"] = []any{
		map[string]any{"suid": 7, "measured_time": 1756000000, "body_part": "waist", "value": 80},
		map[string]any{"suid": 7, "measured_time": 1756000100, "body_part": "hip", "value": 90},
		map[string]any{"suid": 7, "measured_time": 1756000200, "body_part": "neck", "value": 40},
	}
	return payload
}

func mustCall(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), toolCall(name, args))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestNormalizeAux(t *testing.T) {
	height := normalizeAux("height", map[string]any{"measureTime": 1756000000000, "height": 180})
	if height["height_cm"] != float64(180) || height["measured_at"] == nil {
		t.Fatalf("height = %v", height)
	}
	hr := normalizeAux("heart_rate", map[string]any{"heartRate": 62})
	if hr["heart_rate"] != float64(62) {
		t.Fatalf("heart rate = %v", hr)
	}
	girth := normalizeAux("girth", map[string]any{"bodyPart": "waist", "value": 80})
	if girth["waist_cm"] != float64(80) {
		t.Fatalf("girth = %v", girth)
	}
}

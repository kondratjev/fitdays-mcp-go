package tools

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/kondratjev/fitdays-mcp-go/internal/api"
	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var auxCollectionNames = []string{"height", "girth", "balance", "gravity", "heart_rate", "impedance", "jump_rope"}

type auxiliaryInput struct {
	Collection string `json:"collection" jsonschema:"height, girth, balance, gravity, heart_rate, impedance or jump_rope"`
	SUID       *int64 `json:"suid,omitempty" jsonschema:"Profile id; defaults to the active profile"`
	Since      string `json:"since,omitempty" jsonschema:"Earliest measured time (RFC3339 or date)"`
	Until      string `json:"until,omitempty" jsonschema:"Latest measured time (RFC3339 or date)"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum rows, default 100, max 1000"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Rows to skip"`
}

type rawInput struct {
	Collection string `json:"collection" jsonschema:"Any top-level sync key, for example account, products or bind_device"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum array rows, default 50, max 1000"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Array rows to skip"`
}

func registerAuxTools(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_auxiliary_history",
		Description: "Read-only. Call check_auth_status first. History rows from height, girth, balance, gravity, heart_rate, impedance or jump_rope, filtered by profile and time. Each row keeps raw fields and adds a normalized map.",
		Annotations: readOnly(),
	}, bind(s, handleAuxiliaryHistory))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_raw_collection",
		Description: "Read-only. Call check_auth_status first. Redacted raw top-level sync payload key, escape hatch for unknown fields.",
		Annotations: readOnly(),
	}, bind(s, handleRawCollection))
}

func handleAuxiliaryHistory(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in auxiliaryInput) (*mcp.CallToolResult, any, error) {
	if !validAuxCollection(in.Collection) {
		return api.ErrorResult("invalid_collection", "unknown collection "+in.Collection, "Use one of: "+strings.Join(auxCollectionNames, ", ")+".")
	}
	since, until, err := parseWindow(in.Since, in.Until)
	if err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	suid := resolveSUID(snapshot, in.SUID)
	rows := make([]map[string]any, 0)
	for _, row := range snapshot.Collections[in.Collection] {
		if rowSUID, ok := rowProfile(row); ok && rowSUID != suid {
			continue
		}
		if at, ok := rowTime(row); ok {
			if !since.IsZero() && at.Before(since) {
				continue
			}
			if !until.IsZero() && at.After(until) {
				continue
			}
		}
		copyRow := make(map[string]any, len(row)+1)
		for key, value := range row {
			copyRow[key] = value
		}
		if normalized := normalizeAux(in.Collection, row); len(normalized) > 0 {
			copyRow["normalized"] = normalized
		}
		rows = append(rows, copyRow)
	}
	total := len(rows)
	rows = page(rows, in.Limit, in.Offset)
	return api.ToolResult(map[string]any{
		"collection": in.Collection,
		"suid":       suid,
		"rows":       api.Redact(rows),
		"count":      len(rows),
		"total":      total,
		"truncated":  truncated(snapshot, since),
	}, false)
}

func handleRawCollection(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in rawInput) (*mcp.CallToolResult, any, error) {
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	value, ok := rawCollectionValue(snapshot.Raw, in.Collection)
	if !ok {
		return api.ErrorResult("invalid_collection", "unknown collection "+in.Collection, "Available: "+strings.Join(rawCollectionKeys(snapshot.Raw), ", ")+".")
	}
	redacted := api.Redact(value)
	if rows, ok := redacted.([]any); ok {
		total := len(rows)
		limit := in.Limit
		if limit <= 0 {
			limit = 50
		}
		rows = page(rows, limit, in.Offset)
		return api.ToolResult(map[string]any{
			"collection": in.Collection, "rows": rows, "count": len(rows), "total": total,
		}, false)
	}
	return api.ToolResult(map[string]any{"collection": in.Collection, "data": redacted}, false)
}

func rawCollectionValue(raw map[string]any, key string) (any, bool) {
	if value, ok := raw[key]; ok {
		return value, true
	}
	for _, wrapper := range []string{"sync", "increments"} {
		nested, _ := raw[wrapper].(map[string]any)
		if value, ok := nested[key]; ok {
			return value, true
		}
	}
	return nil, false
}

func rawCollectionKeys(raw map[string]any) []string {
	keys := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for key := range raw {
		seen[key] = true
		keys = append(keys, key)
	}
	for _, wrapper := range []string{"sync", "increments"} {
		if nested, ok := raw[wrapper].(map[string]any); ok {
			for key := range nested {
				if !seen[key] {
					seen[key] = true
					keys = append(keys, key)
				}
			}
		}
	}
	sort.Strings(keys)
	return keys
}

func validAuxCollection(name string) bool {
	for _, collection := range auxCollectionNames {
		if collection == name {
			return true
		}
	}
	return false
}

func normalizeAux(collection string, row map[string]any) map[string]any {
	out := map[string]any{}
	if at, ok := rowTime(row); ok {
		out["measured_at"] = at.UTC()
	}
	set := func(key string, values ...string) {
		if v, ok := auxNumber(row, values...); ok && v != 0 {
			out[key] = v
		}
	}
	switch collection {
	case "height":
		set("height_cm", "height", "heightCm", "height_cm")
		set("height_in", "heightInch", "height_in", "heightIn")
	case "girth":
		for _, part := range []string{"neck", "chest", "waist", "hip", "thigh", "arm", "calf"} {
			set(part+"_cm", part, part+"Cm", part+"_cm")
		}
		if part := strings.ToLower(firstStringValue(row, "bodyPart", "body_part", "part")); part != "" {
			set(part+"_cm", "value", "length", "size")
		}
	case "heart_rate":
		set("heart_rate", "heartRate", "heart_rate", "hr", "pulse", "value")
	case "impedance":
		set("impedance", "impedance", "value", "imp")
	case "jump_rope":
		set("count", "skipCount", "skip_count", "count", "value")
		set("duration_sec", "duration", "durationSec", "duration_sec")
		set("calories", "calories", "kcal", "energy")
	case "balance":
		set("balance", "balance", "value")
	case "gravity":
		set("gravity", "gravity", "specificGravity", "specific_gravity", "value")
	}
	return out
}

func auxNumber(row map[string]any, keys ...string) (float64, bool) {
	return fitdays.Number(firstValue(row, keys...))
}

func rowProfile(row map[string]any) (int64, bool) {
	for _, key := range []string{"suid", "uid", "accountUserId", "account_user_id"} {
		if v, ok := fitdays.Number(row[key]); ok {
			return int64(v), true
		}
	}
	return 0, false
}

func rowTime(row map[string]any) (time.Time, bool) {
	for _, key := range []string{"measured_time", "measure_time", "measureTime", "dataAt", "data_at", "recordTime", "created_at", "time", "timestamp"} {
		if v, ok := row[key]; ok {
			if at, ok := fitdays.ParseTime(v); ok {
				return at, true
			}
		}
	}
	return time.Time{}, false
}

package tools

import (
	"strings"

	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"
)

func mapObject(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func firstValue(m map[string]any, keys ...string) any {
	for _, key := range keys {
		if v, ok := m[key]; ok && v != nil {
			return v
		}
	}
	return nil
}

func firstStringValue(m map[string]any, keys ...string) string {
	if v := firstValue(m, keys...); v != nil {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func firstIntValue(m map[string]any, keys ...string) int64 {
	if v, ok := fitdays.Number(firstValue(m, keys...)); ok {
		return int64(v)
	}
	return 0
}

func num(v any) float64 {
	n, _ := fitdays.Number(v)
	return n
}

func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}

func waterML(row map[string]any) float64 {
	v := num(firstValue(row, "waterMl", "water_ml", "water", "amount", "volume", "ml", "intake", "quantity"))
	unit := strings.ToLower(firstStringValue(row, "unit", "displayUnit", "unitType"))
	switch {
	case strings.Contains(unit, "cup"):
		return round1(v * 240)
	case strings.Contains(unit, "oz"):
		return round1(v * 29.5735)
	case strings.Contains(unit, "l") && !strings.Contains(unit, "ml"):
		return round1(v * 1000)
	default:
		return round1(v)
	}
}

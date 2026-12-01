package fitdays

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

func TestParseImpsFirstValue(t *testing.T) {
	if got := parseImps([]any{float64(0), float64(500)}); got != 0 {
		t.Fatalf("array = %v, want first zero", got)
	}
	if got := parseImps([]any{"", float64(500)}); got != 500 {
		t.Fatalf("array = %v, want 500", got)
	}
	if got := parseImps("0,512"); got != 0 {
		t.Fatalf("string = %v, want first zero", got)
	}
	if got := parseImps("NaN,512"); got != 512 {
		t.Fatalf("string = %v, want 512", got)
	}
}

func TestNumberRejectsNonFinite(t *testing.T) {
	for _, v := range []any{math.NaN(), math.Inf(1), "NaN", "Inf", "-Inf", "1e309"} {
		if n, ok := Number(v); ok {
			t.Fatalf("Number(%v) = %v, want rejected", v, n)
		}
	}
}

func TestSnapshotJSONHidesBindings(t *testing.T) {
	s := ParseLegacy(map[string]any{
		"bind_device": []any{map[string]any{"token": "secret"}},
	})
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret") {
		t.Fatalf("bindings leaked: %s", raw)
	}
}

func TestParseLegacy(t *testing.T) {
	raw := map[string]any{
		"account": map[string]any{"uid": float64(1), "active_suid": "7", "weight_unit": "kg"},
		"users":   []any{map[string]any{"suid": float64(7), "nickname": "Ann", "sex": "1", "target_weight": "65.5"}},
		"devices": []any{map[string]any{"device_id": "d1", "name": "Scale"}},
		"weight_list": []any{
			map[string]any{"measured_time": "1756000000", "weight_g": "72500", "bmi": "22.1", "bfr": 18.5,
				"ext_data": `{"bodyType":5,"weightMin":60,"sex":1}`, "is_deleted": "0", "suid": float64(7)},
			map[string]any{"measured_time": float64(1755900000), "weight_kg": 72.4, "is_deleted": float64(1), "suid": float64(7)},
		},
		"height_list": nil, "rulers_list": []any{map[string]any{"measured_time": "1755800000", "waist": 80}},
	}

	s := ParseLegacy(raw)
	if len(s.Measurements) != 2 {
		t.Fatalf("measurements = %d, want 2", len(s.Measurements))
	}
	first := s.Measurements[0]
	if first.WeightKg != 72.5 || first.BMI != 22.1 || first.BodyFatPct != 18.5 {
		t.Fatalf("first = %+v", first)
	}
	if got, _ := Number(first.Ext["bodyType"]); got != 5 {
		t.Fatalf("bodyType = %v", first.Ext["bodyType"])
	}
	if first.Deleted {
		t.Fatal("first is deleted")
	}
	if !s.Measurements[1].Deleted {
		t.Fatal("second is not deleted")
	}
	if s.Account.ActiveSUID != 7 {
		t.Fatalf("active suid = %d", s.Account.ActiveSUID)
	}
	if len(s.Users) != 1 || s.Users[0].TargetWeight != 65.5 {
		t.Fatalf("users = %+v", s.Users)
	}
	if len(s.Collections["height"]) != 0 {
		t.Fatalf("height rows = %d", len(s.Collections["height"]))
	}
	if len(s.Collections["girth"]) != 1 {
		t.Fatalf("girth rows = %d", len(s.Collections["girth"]))
	}
	got, ok := ParseTime("1756000000")
	if !ok || !got.Equal(time.Unix(1756000000, 0).UTC()) {
		t.Fatalf("ParseTime = %v, %v", got, ok)
	}
}

func TestNumberScalarVariants(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want float64
		ok   bool
	}{
		{"int", int(-3), -3, true},
		{"int8", int8(8), 8, true},
		{"int16", int16(16), 16, true},
		{"int32", int32(32), 32, true},
		{"int64", int64(64), 64, true},
		{"uint", uint(1), 1, true},
		{"uint8", uint8(8), 8, true},
		{"uint16", uint16(16), 16, true},
		{"uint32", uint32(32), 32, true},
		{"uint64", uint64(64), 64, true},
		{"float32", float32(1.5), 1.5, true},
		{"json number", json.Number("12.5"), 12.5, true},
		{"json number invalid", json.Number("nope"), 0, false},
		{"padded string", " 42 ", 42, true},
		{"blank string", " ", 0, false},
		{"non-numeric string", "x", 0, false},
		{"bool unsupported", true, 0, false},
		{"nil unsupported", nil, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Number(tt.in)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("Number(%v) = %v, %v; want %v, %v", tt.in, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestStringScalarVariants(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"string", "  x ", "  x "},
		{"json number", json.Number("12.5"), "12.5"},
		{"float64 large", 1e21, "1000000000000000000000"},
		{"float32", float32(1.5), "1.5"},
		{"int", int(-3), "-3"},
		{"int8", int8(8), "8"},
		{"int16", int16(16), "16"},
		{"int32", int32(32), "32"},
		{"int64", int64(64), "64"},
		{"uint", uint(1), "1"},
		{"uint8", uint8(8), "8"},
		{"uint16", uint16(16), "16"},
		{"uint32", uint32(32), "32"},
		{"uint64", uint64(64), "64"},
		{"bool unsupported", true, ""},
		{"nil unsupported", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := String(tt.in); got != tt.want {
				t.Fatalf("String(%v) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestBoolVariants(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want bool
	}{
		{"true", true, true},
		{"false", false, false},
		{"upper true", "TRUE", true},
		{"padded yes", " yes ", true},
		{"no", "no", false},
		{"zero string", "0", false},
		{"numeric string one", "1", true},
		{"numeric string two", "2", false},
		{"int", 1, true},
		{"zero", 0, false},
		{"json number", json.Number("1"), true},
		{"nil", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Bool(tt.in); got != tt.want {
				t.Fatalf("Bool(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestCollectionHelpers(t *testing.T) {
	if got := mapValue(`{"a":1}`); got["a"] != float64(1) {
		t.Fatalf("mapValue json = %v", got)
	}
	for _, in := range []any{"not json", " ", 42, nil} {
		if got := mapValue(in); got != nil {
			t.Fatalf("mapValue(%v) = %v, want nil", in, got)
		}
	}
	direct := map[string]any{"a": 1}
	if got := mapValue(direct); len(got) != 1 {
		t.Fatalf("mapValue map = %v", got)
	}
	if got := extValue(direct); len(got) != 1 {
		t.Fatalf("extValue = %v", got)
	}

	rows := mapsValue([]any{
		map[string]any{"a": 1},
		`{"b":2}`,
		5,
		"not json",
		nil,
	})
	if len(rows) != 2 || rows[1]["b"] != float64(2) {
		t.Fatalf("mapsValue mixed = %v", rows)
	}
	if got := mapsValue([]map[string]any{{"a": 1}, {"b": 2}}); len(got) != 2 {
		t.Fatalf("mapsValue typed = %v", got)
	}
	if got := mapsValue(map[string]any{"a": 1}); len(got) != 1 {
		t.Fatalf("mapsValue map = %v", got)
	}
	if got := mapsValue("scalar"); got == nil || len(got) != 0 {
		t.Fatalf("mapsValue scalar = %v, want empty non-nil", got)
	}

	if got := listValue(nil); got != nil {
		t.Fatalf("listValue(nil) = %v", got)
	}
	if got := listValue([]string{"a", "b"}); len(got) != 2 || got[0] != "a" {
		t.Fatalf("listValue strings = %v", got)
	}
	if got := listValue("x"); len(got) != 1 || got[0] != "x" {
		t.Fatalf("listValue scalar = %v", got)
	}
	slice := []any{1, 2}
	if got := listValue(slice); len(got) != 2 {
		t.Fatalf("listValue slice = %v", got)
	}
}

func TestParseTimeVariants(t *testing.T) {
	utc := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tests := []struct {
		name string
		in   any
		want time.Time
		ok   bool
	}{
		{"zero time", time.Time{}, time.Time{}, false},
		{"time", utc.In(time.FixedZone("x", 3600)), utc, true},
		{"json number", json.Number("1756000000"), time.Unix(1756000000, 0).UTC(), true},
		{"rfc3339", " 2026-01-02T05:04:05+02:00 ", utc, true},
		{"date", "2026-01-02", time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), true},
		{"milliseconds", float64(1_756_000_000_000), time.Unix(1756000000, 0).UTC(), true},
		{"zero number", float64(0), time.Time{}, false},
		{"negative number", -5, time.Time{}, false},
		{"invalid string", "not a date", time.Time{}, false},
		{"unsupported", true, time.Time{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ParseTime(tt.in)
			if ok != tt.ok || (!got.Equal(tt.want) && tt.ok) {
				t.Fatalf("ParseTime(%v) = %v, %v; want %v, %v", tt.in, got, ok, tt.want, tt.ok)
			}
		})
	}
}

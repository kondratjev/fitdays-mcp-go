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

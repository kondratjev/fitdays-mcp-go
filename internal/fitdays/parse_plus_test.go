package fitdays

import (
	"math"
	"testing"
)

func TestParsePlus(t *testing.T) {
	sync := map[string]any{
		"account":    map[string]any{"account_id": "acc", "email": "x@example.com"},
		"devices":    []any{map[string]any{"device_id": "d2", "remark": "Scale"}},
		"hrs":        []any{map[string]any{"measured_time": float64(1756000000), "hr": 62}},
		"impedances": []any{map[string]any{"measured_time": float64(1756000000), "impedance": 512}},
		"weights": []any{
			map[string]any{"uid": float64(7), "measure_time": float64(1756000000), "weight_g": "72500", "pbf": 18.5,
				"imps": "512,600", "height": "172", "data_id": "w1",
				"ext": `{"body_composition":{"subcutaneousFatPercent":12.5,"visceralFat":5,"musclePercent":40,"smPercent":30,"boneMass":3.1,"moisturePercent":55,"proteinPercent":18,"bmr":1600,"physicalAge":30,"hr":62}}`},
			map[string]any{"uid": float64(7), "measure_time": float64(1755900000), "weight_kg": 70, "pbf": 20, "is_weight_only": true, "data_id": "w2"},
		},
		"weight_delete_list": []any{"w2"},
	}
	increments := map[string]any{"users": []any{map[string]any{"uid": float64(7), "account_id": "acc", "nickname": "Ann"}}}

	s := ParsePlus(sync, increments)
	if len(s.Measurements) != 2 {
		t.Fatalf("measurements = %d, want 2", len(s.Measurements))
	}
	first := s.Measurements[0]
	if first.WeightKg != 72.5 || first.BodyFatPct != 18.5 || first.Impedance != 512 || first.HeightCm != 172 {
		t.Fatalf("first = %+v", first)
	}
	for name, got := range map[string]float64{
		"muscle_mass": first.MuscleMassKg, "skeletal_muscle": first.SkeletalMuscleKg,
		"body_water": first.BodyWaterKg, "protein": first.ProteinKg, "body_fat": first.BodyFatKg,
		"subcutaneous": first.SubcutaneousFatPct, "visceral": first.VisceralFat,
		"muscle_pct": first.MusclePct, "skeletal_pct": first.SkeletalMusclePct,
		"bone": first.BoneMassKg, "water_pct": first.BodyWaterPct, "protein_pct": first.ProteinPct,
		"bmr": first.BMR, "age": first.BodyAge, "hr": first.HeartRate,
	} {
		want := map[string]float64{
			"muscle_mass": 29, "skeletal_muscle": 21.75, "body_water": 39.875, "protein": 13.05,
			"body_fat": 13.4125, "subcutaneous": 12.5, "visceral": 5, "muscle_pct": 40,
			"skeletal_pct": 30, "bone": 3.1, "water_pct": 55, "protein_pct": 18,
			"bmr": 1600, "age": 30, "hr": 62,
		}[name]
		if math.Abs(got-want) > 1e-9 {
			t.Fatalf("%s = %v, want %v (measurement %+v)", name, got, want, first)
		}
	}
	if first.Deleted || first.IsWeightOnly {
		t.Fatalf("first = %+v", first)
	}
	if !s.Measurements[1].Deleted || !s.Measurements[1].IsWeightOnly || s.DeletedWeights != 1 {
		t.Fatalf("second = %+v / %d", s.Measurements[1], s.DeletedWeights)
	}
	if len(s.Collections["heart_rate"]) != 1 || len(s.Collections["impedance"]) != 1 {
		t.Fatalf("collections = %+v", s.Collections)
	}
	if len(s.Users) != 1 || s.Users[0].SUID != 7 || s.Account.ActiveSUID != 7 {
		t.Fatalf("users = %+v account = %+v", s.Users, s.Account)
	}
	if len(s.Devices) != 1 || s.Devices[0].Remark != "Scale" {
		t.Fatalf("devices = %+v", s.Devices)
	}
}

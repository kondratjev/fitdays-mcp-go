package fitdays

import "testing"

func TestApplyAnalysisFillsComposition(t *testing.T) {
	m := &Measurement{IsWeightOnly: true}
	ApplyAnalysis(m, map[string]any{
		"rawData": map[string]any{
			"bodyScore": map[string]any{"score": 74},
			"healthDimensions": map[string]any{
				"bodyAge":    map[string]any{"value": 31},
				"bodyFat":    map[string]any{"value": 27},
				"bone":       map[string]any{"value": 4.4},
				"muscleMass": map[string]any{"value": 60.7},
				"water":      map[string]any{"value": 47.7},
			},
			"composition": []any{
				map[string]any{"name": "Body fat", "percent": 27, "valueKg": 24.1},
				map[string]any{"name": "Muscle", "percent": 68.1, "valueKg": 60.7},
				map[string]any{"name": "Skeletal muscle", "valueKg": 37.2, "smi": 9.5},
				map[string]any{"name": "Body water", "percent": 53.5, "valueKg": 47.7},
				map[string]any{"name": "Protein", "percent": 14.6, "valueKg": 13},
			},
		},
	})
	if m.BodyFatPct != 27 || m.BodyFatKg != 24.1 || m.MuscleMassKg != 60.7 {
		t.Fatalf("composition = %+v", m)
	}
	if m.SkeletalMuscleKg != 37.2 || m.SMI != 9.5 || m.BodyWaterKg != 47.7 || m.ProteinKg != 13 {
		t.Fatalf("composition = %+v", m)
	}
	if m.BodyAge != 31 || m.BodyScore != 74 || m.BoneMassKg != 4.4 || m.IsWeightOnly {
		t.Fatalf("body = %+v", m)
	}
}

package fitdays

import "strings"

// ApplyAnalysis fills body-composition fields from the FitDays 2.0 server
// analysis. The weighted record itself usually carries weight only; the app
// displays the analysis payload instead.
func ApplyAnalysis(m *Measurement, data map[string]any) {
	if m == nil || data == nil {
		return
	}
	raw := mapValue(data["rawData"])
	if raw == nil {
		return
	}
	score := mapValue(raw["bodyScore"])
	if v, ok := Number(score["score"]); ok && v > 0 && m.BodyScore == 0 {
		m.BodyScore = v
	}
	dims := mapValue(raw["healthDimensions"])
	setMetric(dims, "bodyAge", "value", &m.BodyAge)
	setMetric(dims, "bodyFat", "value", &m.BodyFatPct)
	setMetric(dims, "bone", "value", &m.BoneMassKg)
	setMetric(dims, "muscleMass", "value", &m.MuscleMassKg)
	setMetric(dims, "water", "value", &m.BodyWaterKg)
	for _, item := range listValue(raw["composition"]) {
		row := mapValue(item)
		name := strings.ToLower(String(row["name"]))
		switch {
		case strings.Contains(name, "body fat"):
			setMetric(row, "percent", "", &m.BodyFatPct)
			setMetric(row, "valueKg", "", &m.BodyFatKg)
		case strings.Contains(name, "skeletal"):
			setMetric(row, "percent", "", &m.SkeletalMusclePct)
			setMetric(row, "valueKg", "", &m.SkeletalMuscleKg)
			setMetric(row, "smi", "", &m.SMI)
		case strings.Contains(name, "muscle"):
			setMetric(row, "percent", "", &m.MusclePct)
			setMetric(row, "valueKg", "", &m.MuscleMassKg)
		case strings.Contains(name, "water"):
			setMetric(row, "percent", "", &m.BodyWaterPct)
			setMetric(row, "valueKg", "", &m.BodyWaterKg)
		case strings.Contains(name, "protein"):
			setMetric(row, "percent", "", &m.ProteinPct)
			setMetric(row, "valueKg", "", &m.ProteinKg)
		}
	}
	if m.BodyFatPct > 0 || m.MuscleMassKg > 0 {
		m.IsWeightOnly = false
	}
}

func setMetric(m map[string]any, key, sub string, dst *float64) {
	v := any(nil)
	if sub != "" {
		v = mapValue(m[key])[sub]
	} else {
		v = m[key]
	}
	if n, ok := Number(v); ok && n > 0 && *dst == 0 {
		*dst = n
	}
}

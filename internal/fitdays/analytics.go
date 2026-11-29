package fitdays

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// Filter returns measurements inside the inclusive window.
func Filter(ms []Measurement, since, until time.Time, includeDeleted bool) []Measurement {
	out := make([]Measurement, 0, len(ms))
	for _, m := range ms {
		if m.Deleted && !includeDeleted {
			continue
		}
		if !since.IsZero() && m.MeasuredAt.Before(since) {
			continue
		}
		if !until.IsZero() && m.MeasuredAt.After(until) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// Latest returns the newest measurement inside the window.
func Latest(ms []Measurement, since, until time.Time, includeDeleted bool) *Measurement {
	filtered := Filter(ms, since, until, includeDeleted)
	if len(filtered) == 0 {
		return nil
	}
	best := filtered[0]
	for _, m := range filtered[1:] {
		if m.MeasuredAt.After(best.MeasuredAt) {
			best = m
		}
	}
	return &best
}

// TrendPoint is one bucket's last value.
type TrendPoint struct {
	Start time.Time `json:"start"`
	Value float64   `json:"value"`
	Count int       `json:"count"`
}

// Trend summarizes a metric over time.
type Trend struct {
	Metric       string       `json:"metric"`
	Points       []TrendPoint `json:"points"`
	Count        int          `json:"count"`
	First        *float64     `json:"first"`
	Last         *float64     `json:"last"`
	Change       *float64     `json:"change"`
	Min          *float64     `json:"min"`
	Max          *float64     `json:"max"`
	Avg          *float64     `json:"avg"`
	SlopePerWeek *float64     `json:"slope_per_week"`
}

// BuildTrend buckets the selected metric and computes summary statistics.
func BuildTrend(ms []Measurement, metric string, since, until time.Time, bucket string) Trend {
	return buildTrend(ms, metric, since, until, bucket, false)
}

// BuildTrendIncludingDeleted keeps tombstones for callers that opt in.
func BuildTrendIncludingDeleted(ms []Measurement, metric string, since, until time.Time, bucket string) Trend {
	return buildTrend(ms, metric, since, until, bucket, true)
}

func buildTrend(ms []Measurement, metric string, since, until time.Time, bucket string, includeDeleted bool) Trend {
	tr := Trend{Metric: metric, Points: []TrendPoint{}}
	sorted := sortedRange(ms, since, until)
	type sample struct {
		at time.Time
		v  float64
	}
	samples := make([]sample, 0, len(sorted))
	for _, m := range sorted {
		if m.Deleted && !includeDeleted {
			continue
		}
		v, ok := m.Metric(metric)
		if !ok {
			continue
		}
		samples = append(samples, sample{at: m.MeasuredAt.UTC(), v: v})
		start := bucketStart(m.MeasuredAt, bucket)
		if n := len(tr.Points); n > 0 && tr.Points[n-1].Start.Equal(start) {
			tr.Points[n-1].Value = v
			tr.Points[n-1].Count++
		} else {
			tr.Points = append(tr.Points, TrendPoint{Start: start, Value: v, Count: 1})
		}
	}
	tr.Count = len(samples)
	if len(samples) == 0 {
		return tr
	}
	values := make([]float64, len(samples))
	times := make([]time.Time, len(samples))
	for i, s := range samples {
		values[i] = s.v
		times[i] = s.at
	}
	first := values[0]
	last := values[len(values)-1]
	tr.First = &first
	tr.Last = &last
	tr.Min = minFloat(values)
	tr.Max = maxFloat(values)
	avg := average(values)
	tr.Avg = &avg
	if len(values) >= 2 {
		change := last - first
		tr.Change = &change
		tr.SlopePerWeek = slopePerWeek(times, values)
	}
	return tr
}

// GoalProgress is the distance from the window's first measurement to its target.
type GoalProgress struct {
	Target     *float64  `json:"target"`
	Start      *float64  `json:"start"`
	Current    *float64  `json:"current"`
	Remaining  *float64  `json:"remaining"`
	Percent    *float64  `json:"percent"`
	WeeklyRate *float64  `json:"weekly_rate"`
	ETAWeeks   *float64  `json:"eta_weeks"`
	Achieved   bool      `json:"achieved"`
	Direction  string    `json:"direction"`
	StartAt    time.Time `json:"start_at"`
	CurrentAt  time.Time `json:"current_at"`
}

// BuildGoal computes progress from the oldest to the newest measurement.
func BuildGoal(ms []Measurement, target float64, since, until time.Time) GoalProgress {
	g := GoalProgress{Target: &target}
	selected := Filter(ms, since, until, false)
	valid := make([]Measurement, 0, len(selected))
	for _, m := range selected {
		if m.WeightKg == 0 {
			continue
		}
		valid = append(valid, m)
	}
	if len(valid) == 0 {
		return g
	}
	sort.SliceStable(valid, func(i, j int) bool {
		return valid[i].MeasuredAt.Before(valid[j].MeasuredAt)
	})
	start := valid[0].WeightKg
	current := valid[len(valid)-1].WeightKg
	g.Start = &start
	g.Current = &current
	g.StartAt = valid[0].MeasuredAt.UTC()
	g.CurrentAt = valid[len(valid)-1].MeasuredAt.UTC()
	remaining := math.Abs(current - target)
	g.Remaining = &remaining

	switch {
	case start > target:
		g.Direction = "lose"
		g.Achieved = current <= target
	case start < target:
		g.Direction = "gain"
		g.Achieved = current >= target
	default:
		g.Direction = "maintain"
		g.Achieved = current == target
	}
	if len(valid) < 2 {
		return g
	}
	if start != target {
		percent := (start - current) / (start - target) * 100
		g.Percent = &percent
	}
	values := make([]float64, len(valid))
	times := make([]time.Time, len(valid))
	for i, m := range valid {
		values[i] = m.WeightKg
		times[i] = m.MeasuredAt.UTC()
	}
	g.WeeklyRate = slopePerWeek(times, values)
	if g.Achieved {
		zero := 0.0
		g.ETAWeeks = &zero
	} else if g.WeeklyRate != nil && *g.WeeklyRate != 0 {
		eta := (target - current) / *g.WeeklyRate
		if eta >= 0 {
			g.ETAWeeks = &eta
		}
	}
	return g
}

// Comparison is a pair of measurements and their per-metric delta.
type Comparison struct {
	From  Measurement        `json:"from"`
	To    Measurement        `json:"to"`
	Delta map[string]float64 `json:"delta"`
}

// Compare picks the last measurement at or before each bound.
func Compare(ms []Measurement, from, to time.Time) (Comparison, error) {
	sorted := make([]Measurement, 0, len(ms))
	for _, m := range ms {
		if m.Deleted {
			continue
		}
		sorted = append(sorted, m)
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].MeasuredAt.Before(sorted[j].MeasuredAt)
	})
	atOrBefore := func(bound time.Time) *Measurement {
		for i := len(sorted) - 1; i >= 0; i-- {
			if !sorted[i].MeasuredAt.After(bound) {
				m := sorted[i]
				return &m
			}
		}
		return nil
	}
	f := atOrBefore(from)
	if f == nil {
		return Comparison{}, fmt.Errorf("no measurement at or before %s", from.UTC().Format(time.RFC3339))
	}
	t := atOrBefore(to)
	if t == nil {
		return Comparison{}, fmt.Errorf("no measurement at or before %s", to.UTC().Format(time.RFC3339))
	}
	delta := map[string]float64{}
	for _, name := range comparisonMetrics {
		fv, ok := f.Metric(name)
		if !ok {
			continue
		}
		tv, ok := t.Metric(name)
		if !ok {
			continue
		}
		delta[name] = tv - fv
	}
	return Comparison{From: *f, To: *t, Delta: delta}, nil
}

var comparisonMetrics = []string{
	"weight_kg", "weight_lb", "bmi", "body_fat_pct", "body_fat_kg",
	"subcutaneous_fat_pct", "visceral_fat", "muscle_pct", "muscle_mass_kg",
	"skeletal_muscle_pct", "skeletal_muscle_kg", "bone_mass_kg", "body_water_pct",
	"body_water_kg", "protein_pct", "protein_kg", "bmr", "body_age", "heart_rate",
	"impedance",
}

func sortedRange(ms []Measurement, since, until time.Time) []Measurement {
	out := make([]Measurement, 0, len(ms))
	for _, m := range ms {
		if !since.IsZero() && m.MeasuredAt.Before(since) {
			continue
		}
		if !until.IsZero() && m.MeasuredAt.After(until) {
			continue
		}
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].MeasuredAt.Before(out[j].MeasuredAt)
	})
	return out
}

func bucketStart(t time.Time, bucket string) time.Time {
	u := t.UTC()
	switch bucket {
	case "day":
		return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
	case "month":
		return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
	default:
		back := (int(u.Weekday()) + 6) % 7
		return time.Date(u.Year(), u.Month(), u.Day()-back, 0, 0, 0, 0, time.UTC)
	}
}

func slopePerWeek(times []time.Time, values []float64) *float64 {
	if len(times) < 2 || len(times) != len(values) {
		return nil
	}
	start := times[0]
	x := make([]float64, len(times))
	var sumX, sumY float64
	for i := range times {
		x[i] = times[i].Sub(start).Hours() / 24 / 7
		sumX += x[i]
		sumY += values[i]
	}
	meanX := sumX / float64(len(x))
	meanY := sumY / float64(len(values))
	var num, den float64
	for i := range x {
		dx := x[i] - meanX
		num += dx * (values[i] - meanY)
		den += dx * dx
	}
	if den == 0 {
		return nil
	}
	slope := num / den
	return &slope
}

func average(values []float64) float64 {
	var sum float64
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

func minFloat(values []float64) *float64 {
	v := values[0]
	for _, x := range values[1:] {
		if x < v {
			v = x
		}
	}
	return &v
}

func maxFloat(values []float64) *float64 {
	v := values[0]
	for _, x := range values[1:] {
		if x > v {
			v = x
		}
	}
	return &v
}

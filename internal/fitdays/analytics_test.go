package fitdays

import (
	"math"
	"testing"
	"time"
)

func TestFilterAndLatest(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	ms := []Measurement{
		measurementAt(base, 80),
		measurementAt(base.Add(24*time.Hour), 79),
		measurementAt(base.Add(48*time.Hour), 78),
		measurementAt(base.Add(72*time.Hour), 77),
	}
	ms[1].Deleted = true

	got := Filter(ms, base, base.Add(48*time.Hour), false)
	if len(got) != 2 || got[1].WeightKg != 78 {
		t.Fatalf("filtered = %+v", got)
	}
	got = Filter(ms, base, base.Add(48*time.Hour), true)
	if len(got) != 3 {
		t.Fatalf("with deleted = %+v", got)
	}
	latest := Latest(ms, base, base.Add(24*time.Hour), false)
	if latest == nil || latest.WeightKg != 80 {
		t.Fatalf("latest = %+v", latest)
	}
}

func TestTrendWeekly(t *testing.T) {
	base := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC) // Thursday
	ms := []Measurement{
		measurementAt(base, 80),
		measurementAt(base.Add(7*24*time.Hour), 79),
	}
	tr := BuildTrend(ms, "weight_kg", time.Time{}, time.Time{}, "week")
	if len(tr.Points) != 2 {
		t.Fatalf("points = %+v", tr.Points)
	}
	if tr.Points[0].Value != 80 || tr.Points[1].Value != 79 {
		t.Fatalf("points = %+v", tr.Points)
	}
	if tr.Count != 2 || tr.First == nil || *tr.First != 80 || tr.Last == nil || *tr.Last != 79 {
		t.Fatalf("trend = %+v", tr)
	}
	if tr.Change == nil || *tr.Change != -1 {
		t.Fatalf("change = %v", tr.Change)
	}
	if tr.SlopePerWeek == nil || math.Abs(*tr.SlopePerWeek+1) > 1e-9 {
		t.Fatalf("slope = %v", tr.SlopePerWeek)
	}
}

func TestTrendBucketLastValue(t *testing.T) {
	base := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	ms := []Measurement{
		measurementAt(base, 80),
		measurementAt(base.Add(24*time.Hour), 79.5),
		measurementAt(base.Add(7*24*time.Hour), 78),
	}
	tr := BuildTrend(ms, "weight_kg", time.Time{}, time.Time{}, "week")
	if len(tr.Points) != 2 {
		t.Fatalf("points = %+v", tr.Points)
	}
	if tr.Points[0].Value != 79.5 || tr.Points[0].Count != 2 {
		t.Fatalf("first bucket = %+v", tr.Points[0])
	}
	if tr.Points[1].Value != 78 || tr.Points[1].Count != 1 {
		t.Fatalf("second bucket = %+v", tr.Points[1])
	}
}

func TestGoalProgress(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ms := []Measurement{
		measurementAt(base, 80),
		measurementAt(base.Add(35*24*time.Hour), 75),
	}
	g := BuildGoal(ms, 70, time.Time{}, time.Time{})
	for name, p := range map[string]*float64{
		"target": g.Target, "start": g.Start, "current": g.Current,
		"remaining": g.Remaining, "percent": g.Percent, "rate": g.WeeklyRate, "eta": g.ETAWeeks,
	} {
		if p == nil {
			t.Fatalf("%s is nil", name)
		}
	}
	if *g.Start != 80 || *g.Current != 75 || *g.Target != 70 || *g.Remaining != 5 {
		t.Fatalf("goal = %+v", g)
	}
	if *g.Percent != 50 || *g.WeeklyRate != -1 || *g.ETAWeeks != 5 {
		t.Fatalf("goal = %+v", g)
	}
	if g.Direction != "lose" || g.Achieved {
		t.Fatalf("goal = %+v", g)
	}
}

func TestGoalCrossed(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ms := []Measurement{
		measurementAt(base, 80),
		measurementAt(base.Add(35*24*time.Hour), 69.5),
	}
	g := BuildGoal(ms, 70, time.Time{}, time.Time{})
	if !g.Achieved || g.ETAWeeks == nil || *g.ETAWeeks != 0 {
		t.Fatalf("goal = %+v", g)
	}
}

func TestTrendExcludesDeleted(t *testing.T) {
	base := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	ms := []Measurement{
		measurementAt(base, 80),
		measurementAt(base.Add(24*time.Hour), 85),
		measurementAt(base.Add(7*24*time.Hour), 79),
	}
	ms[1].Deleted = true
	tr := BuildTrend(ms, "weight_kg", time.Time{}, time.Time{}, "week")
	if len(tr.Points) != 2 || tr.Points[0].Value != 80 || tr.Points[0].Count != 1 {
		t.Fatalf("points = %+v", tr.Points)
	}
	all := BuildTrendIncludingDeleted(ms, "weight_kg", time.Time{}, time.Time{}, "week")
	if len(all.Points) != 2 || all.Points[0].Value != 85 || all.Points[0].Count != 2 {
		t.Fatalf("all points = %+v", all.Points)
	}
}

func TestGoalIgnoresZeroWeight(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ms := []Measurement{
		measurementAt(base, 0),
		measurementAt(base.Add(24*time.Hour), 80),
		measurementAt(base.Add(36*24*time.Hour), 75),
	}
	g := BuildGoal(ms, 70, time.Time{}, time.Time{})
	if g.Start == nil || *g.Start != 80 || g.WeeklyRate == nil || *g.WeeklyRate != -1 {
		t.Fatalf("goal = %+v", g)
	}
}

func TestCompareExcludesDeleted(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ms := []Measurement{
		measurementAt(base, 80),
		measurementAt(base.Add(5*24*time.Hour), 85),
		measurementAt(base.Add(10*24*time.Hour), 78),
	}
	ms[1].Deleted = true
	c, err := Compare(ms, base.Add(7*24*time.Hour), base.Add(10*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if c.From.WeightKg != 80 || c.To.WeightKg != 78 || c.Delta["weight_kg"] != -2 {
		t.Fatalf("comparison = %+v", c)
	}
}

func TestGoalFewerThanTwo(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	g := BuildGoal([]Measurement{measurementAt(base, 80)}, 70, time.Time{}, time.Time{})
	if g.WeeklyRate != nil || g.ETAWeeks != nil || g.Percent != nil {
		t.Fatalf("goal = %+v", g)
	}
}

func TestGoalStartEqualsTarget(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ms := []Measurement{
		measurementAt(base, 70),
		measurementAt(base.Add(7*24*time.Hour), 69),
	}
	g := BuildGoal(ms, 70, time.Time{}, time.Time{})
	if g.Percent != nil {
		t.Fatalf("percent = %v", *g.Percent)
	}
}

func TestCompare(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ms := []Measurement{
		measurementAt(base, 80),
		measurementAt(base.Add(5*24*time.Hour), 79),
		measurementAt(base.Add(10*24*time.Hour), 78),
		measurementAt(base.Add(20*24*time.Hour), 77),
	}
	ms[1].BMI = 25
	ms[2].BMI = 24.5
	c, err := Compare(ms, base.Add(7*24*time.Hour), base.Add(15*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if c.From.WeightKg != 79 || c.To.WeightKg != 78 {
		t.Fatalf("comparison = %+v", c)
	}
	if c.Delta["weight_kg"] != -1 || c.Delta["bmi"] != -0.5 {
		t.Fatalf("delta = %+v", c.Delta)
	}
	if _, err := Compare(ms, base.Add(-24*time.Hour), base); err == nil {
		t.Fatal("expected missing-bound error")
	}
}

func measurementAt(t time.Time, kg float64) Measurement {
	return Measurement{MeasuredAt: t, MeasuredAtUnix: t.Unix(), WeightKg: kg}
}

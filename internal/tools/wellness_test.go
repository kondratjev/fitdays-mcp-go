package tools

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kondratjev/fitdays-mcp-go/internal/config"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestNutritionHistory(t *testing.T) {
	cs := wellnessTools(t)
	out := callJSON(t, cs, "get_nutrition_history", map[string]any{})
	items, _ := out["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("items = %v", out)
	}
	first := items[0].(map[string]any)
	if first["food_name"] != "Oats" || first["energy_kcal"] != float64(300) {
		t.Fatalf("first = %v", first)
	}
	totals, _ := out["totals"].(map[string]any)
	if totals["energy_kcal"] != float64(430) {
		t.Fatalf("totals = %v", totals)
	}
	if out["count"] != float64(2) {
		t.Fatalf("count = %v", out)
	}
	buckets, _ := out["buckets"].([]any)
	if len(buckets) != 2 {
		t.Fatalf("buckets = %v", out)
	}
	week := callJSON(t, cs, "get_nutrition_history", map[string]any{"bucket": "week"})
	weekBuckets, _ := week["buckets"].([]any)
	if len(weekBuckets) != 2 {
		t.Fatalf("week buckets = %v", week)
	}
}

func TestWaterHistory(t *testing.T) {
	cs := wellnessTools(t)
	out := callJSON(t, cs, "get_water_history", map[string]any{})
	if out["total_ml"] != float64(1250) {
		t.Fatalf("water = %v", out)
	}
	daily, _ := out["daily_ml"].(map[string]any)
	if len(daily) != 2 {
		t.Fatalf("daily = %v", daily)
	}
	if out["daily_goal_ml"] != float64(2000) {
		t.Fatalf("goal = %v", out)
	}
	days, _ := out["days"].([]any)
	if len(days) != 2 {
		t.Fatalf("days = %v", out)
	}
	first := days[0].(map[string]any)
	if first["progress_pct"] != float64(12.5) {
		t.Fatalf("progress = %v", first)
	}
}

func TestBodyCompositionDetail(t *testing.T) {
	cs := wellnessTools(t)
	out := callJSON(t, cs, "get_body_composition_detail", map[string]any{})
	m, _ := out["measurement"].(map[string]any)
	if m["body_fat_pct"] != float64(20) || m["body_score"] != float64(74) || m["heart_rate"] != float64(62) {
		t.Fatalf("measurement = %v", m)
	}
	seg, _ := out["segmental"].(map[string]any)
	if seg["left_arm_fat"] != float64(1.1) {
		t.Fatalf("segmental = %v", seg)
	}
	if _, ok := out["composition"].(map[string]any); !ok {
		t.Fatalf("composition = %v", out)
	}
	analysis, _ := out["analysis"].(map[string]any)
	if analysis["summary"] != "Good composition" {
		t.Fatalf("analysis = %v", out)
	}
}

func TestSummaryHydratesLatestAnalysis(t *testing.T) {
	cs := wellnessTools(t)
	out := callJSON(t, cs, "get_body_composition_summary", map[string]any{
		"since": "2025-01-01", "until": "2025-12-31",
	})
	latest, _ := out["latest"].(map[string]any)
	if latest["body_age"] != float64(31) || latest["muscle_mass_kg"] != float64(60.7) {
		t.Fatalf("latest = %v", latest)
	}
}

func TestLatestWeightHydratesAnalysis(t *testing.T) {
	cs := wellnessTools(t)
	latest := callJSON(t, cs, "get_latest_weight", map[string]any{})
	if latest["body_age"] != float64(31) || latest["muscle_mass_kg"] != float64(60.7) {
		t.Fatalf("latest = %v", latest)
	}
	if latest["body_fat_pct"] != float64(20) {
		t.Fatalf("row composition overwritten = %v", latest)
	}
}

func wellnessTools(t *testing.T) *mcp.ClientSession {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data map[string]any
		switch r.URL.Path {
		case "/api/app/account/getInfo":
			data = map[string]any{"accountId": "1", "activeAccountUserId": 7, "dailyWaterTarget": 2000}
		case "/api/app/account/user/getList":
			data = map[string]any{"list": []any{map[string]any{"accountUserId": 7}}}
		case "/api/app/device/getList":
			data = map[string]any{"list": []any{}}
		case "/api/app/module/weight/measureRecord/getList":
			data = map[string]any{"list": []any{map[string]any{
				"recordId": "w1", "accountUserId": 7, "measureTime": 1756000000000, "weight": 80,
				"bodyComposition": map[string]any{"bodyFat": 20, "fatMass": 16, "whr": 0.9},
				"segment":         map[string]any{"leftArmFat": 1.1, "rightArmFat": 1.2},
				"hrInfo":          map[string]any{"heartRate": 62},
			}}}
		case "/api/app/module/weight/measureRecord/analysis":
			data = map[string]any{"recordId": "w1", "summary": "Good composition", "rawData": map[string]any{
				"bodyScore": map[string]any{"score": 74},
				"healthDimensions": map[string]any{
					"bodyAge":    map[string]any{"value": 31},
					"muscleMass": map[string]any{"value": 60.7},
				},
			}}
		case "/api/app/module/nutrition/intakeRecord/getList":
			data = map[string]any{"list": []any{
				map[string]any{
					"accountUserId": 7, "dataAt": 1756000000000, "grams": 150, "mealType": 1,
					"foodInfo": map[string]any{"name": "Oats", "nutritionInfo": map[string]any{
						"energyKcal": 200, "protein": 10, "fat": 5, "carbohydrates": 30,
					}},
				},
				map[string]any{
					"accountUserId": 7, "dataAt": 1756086400000, "grams": 100, "mealType": 2,
					"foodInfo": map[string]any{"name": "Rice", "nutritionInfo": map[string]any{
						"energyKcal": 130, "protein": 3, "fat": 1, "carbohydrates": 28,
					}},
				},
				map[string]any{
					"accountUserId": 8, "dataAt": 1756000000000, "grams": 100,
					"foodInfo": map[string]any{"name": "Other", "nutritionInfo": map[string]any{"energyKcal": 999}},
				},
			}}
		case "/api/app/module/drinkWater/measureRecord/getList":
			data = map[string]any{"list": []any{
				map[string]any{"accountUserId": 7, "dataAt": 1756000000000, "water": 250},
				map[string]any{"accountUserId": 7, "dataAt": 1756086400000, "water": 1, "unit": "L"},
			}}
		default:
			data = map[string]any{"list": []any{}}
		}
		writeJSON(w, map[string]any{"code": 0, "data": data})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("FITDAYS_API_BASE", srv.URL)
	cfg, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.PutProfile("default", config.Profile{
		Email: "u@example.com", ResolvedBackend: "v2", Token: "tok", APIBase: srv.URL,
	})
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	_, cs, _, _ := testToolsWithConfig(t, cfg)
	return cs
}

func TestExportMeasurementsHydratesLatestAnalysis(t *testing.T) {
	cs := wellnessTools(t)
	out := callJSON(t, cs, "export_data", map[string]any{
		"dataset": "measurements", "format": "json", "since": "2025-01-01",
	})
	if out["count"] != float64(1) {
		t.Fatalf("export = %v", out)
	}
	content, _ := out["content"].(string)
	if !strings.Contains(content, `"body_score": 74`) {
		t.Fatalf("analysis not exported = %s", content)
	}
}

func TestExportNutritionAndWater(t *testing.T) {
	cs := wellnessTools(t)
	nutrition := callJSON(t, cs, "export_data", map[string]any{
		"dataset": "nutrition", "format": "json", "since": "2025-01-01T00:00:00Z",
	})
	if nutrition["count"] != float64(2) || nutrition["suid"] != float64(7) {
		t.Fatalf("nutrition export = %v", nutrition)
	}
	content, _ := nutrition["content"].(string)
	if !strings.Contains(content, `"food_name": "Oats"`) || !strings.Contains(content, `"energy_kcal": 300`) {
		t.Fatalf("nutrition json = %s", content)
	}
	water := callJSON(t, cs, "export_data", map[string]any{
		"dataset": "water", "since": "2025-01-01T00:00:00Z",
	})
	csv, _ := water["content"].(string)
	if water["count"] != float64(2) || !strings.HasPrefix(csv, "suid,measured_at,water_ml") || !strings.Contains(csv, ",1000") || !strings.Contains(csv, ",250") {
		t.Fatalf("water export = %v", water)
	}
}

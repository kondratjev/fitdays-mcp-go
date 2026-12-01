package tools

import (
	"context"
	"sort"
	"time"

	"github.com/kondratjev/fitdays-mcp-go/internal/api"
	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type nutritionInput struct {
	SUID   *int64 `json:"suid,omitempty" jsonschema:"Profile id; defaults to the active profile"`
	Since  string `json:"since,omitempty" jsonschema:"Earliest intake time (RFC3339 or date)"`
	Until  string `json:"until,omitempty" jsonschema:"Latest intake time (RFC3339 or date)"`
	Bucket string `json:"bucket,omitempty" jsonschema:"Aggregation bucket: day, week or month (default day)"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Maximum rows, default 100, max 1000"`
	Offset int    `json:"offset,omitempty" jsonschema:"Rows to skip"`
}

func handleNutritionHistory(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in nutritionInput) (*mcp.CallToolResult, any, error) {
	bucket := in.Bucket
	if bucket == "" {
		bucket = "day"
	}
	if bucket != "day" && bucket != "week" && bucket != "month" {
		return api.ErrorResult("invalid_bucket", "unknown bucket "+bucket, "Use day, week or month.")
	}
	since, until, err := parseWindow(in.Since, in.Until)
	if err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	if snapshot.Account.Backend != "v2" {
		return api.ErrorResult("backend_unsupported", "food diary requires the FitDays 2.0 backend", "Use setup_credentials with backend v2 after migrating in the app.")
	}
	suid := resolveSUID(snapshot, in.SUID)
	items := make([]map[string]any, 0)
	totals := nutritionTotals{}
	for _, row := range snapshot.Collections["nutrition"] {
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
		item := nutritionItem(row)
		items = append(items, item)
		totals.add(item)
	}
	buckets := nutritionBuckets(items, bucket)
	total := len(items)
	items = page(items, in.Limit, in.Offset)
	return api.ToolResult(map[string]any{
		"suid":      suid,
		"bucket":    bucket,
		"items":     items,
		"count":     len(items),
		"total":     total,
		"totals":    totals.mapValue(),
		"buckets":   buckets,
		"truncated": truncated(snapshot, since),
	}, false)
}

type nutritionBucket struct {
	Start  time.Time
	Count  int
	Totals nutritionTotals
}

func nutritionBuckets(items []map[string]any, bucket string) []map[string]any {
	byKey := map[string]*nutritionBucket{}
	for _, item := range items {
		at, ok := item["measured_at"].(time.Time)
		if !ok {
			continue
		}
		start := bucketStart(at.UTC(), bucket)
		key := start.Format("2006-01-02")
		b := byKey[key]
		if b == nil {
			b = &nutritionBucket{Start: start}
			byKey[key] = b
		}
		b.Count++
		b.Totals.add(item)
	}
	out := make([]map[string]any, 0, len(byKey))
	for _, b := range byKey {
		row := b.Totals.mapValue()
		row["start"] = b.Start.Format("2006-01-02")
		row["count"] = b.Count
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i]["start"].(string) < out[j]["start"].(string)
	})
	return out
}

func bucketStart(at time.Time, bucket string) time.Time {
	switch bucket {
	case "week":
		weekday := int(at.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		return time.Date(at.Year(), at.Month(), at.Day()-weekday+1, 0, 0, 0, 0, time.UTC)
	case "month":
		return time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC)
	default:
		return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC)
	}
}

type nutritionTotals struct {
	EnergyKcal float64
	ProteinG   float64
	FatG       float64
	CarbsG     float64
	FiberG     float64
	SugarG     float64
	SaturatedG float64
}

func (t *nutritionTotals) add(item map[string]any) {
	t.EnergyKcal += num(item["energy_kcal"])
	t.ProteinG += num(item["protein_g"])
	t.FatG += num(item["fat_g"])
	t.CarbsG += num(item["carbohydrates_g"])
	t.FiberG += num(item["dietary_fiber_g"])
	t.SugarG += num(item["sugars_g"])
	t.SaturatedG += num(item["saturated_fat_g"])
}

func (t nutritionTotals) mapValue() map[string]any {
	return map[string]any{
		"energy_kcal":     round1(t.EnergyKcal),
		"protein_g":       round1(t.ProteinG),
		"fat_g":           round1(t.FatG),
		"carbohydrates_g": round1(t.CarbsG),
		"dietary_fiber_g": round1(t.FiberG),
		"sugars_g":        round1(t.SugarG),
		"saturated_fat_g": round1(t.SaturatedG),
	}
}

func nutritionItem(row map[string]any) map[string]any {
	food := mapObject(row["foodInfo"])
	nutrition := mapObject(food["nutritionInfo"])
	grams := num(firstValue(row, "grams", "gram", "quantity", "weight"))
	scale := 1.0
	if grams > 0 {
		scale = grams / 100
	}
	energyPer100 := num(firstValue(nutrition, "energyKcal", "energy", "calories", "kcal"))
	item := map[string]any{
		"suid":                 firstIntValue(row, "accountUserId", "suid", "account_user_id"),
		"food_name":            firstStringValue(food, "name", "foodName"),
		"grams":                grams,
		"energy_kcal_per_100g": energyPer100,
	}
	if grams > 0 {
		item["energy_kcal"] = round1(energyPer100 * scale)
		item["protein_g"] = round1(num(firstValue(nutrition, "protein")) * scale)
		item["fat_g"] = round1(num(firstValue(nutrition, "fat")) * scale)
		item["carbohydrates_g"] = round1(num(firstValue(nutrition, "carbohydrates", "carbs")) * scale)
		item["dietary_fiber_g"] = round1(num(firstValue(nutrition, "dietaryFiber", "fiber")) * scale)
		item["sugars_g"] = round1(num(firstValue(nutrition, "sugars", "sugar")) * scale)
		item["saturated_fat_g"] = round1(num(firstValue(nutrition, "saturatedFat")) * scale)
	}
	if at, ok := rowTime(row); ok {
		item["measured_at"] = at.UTC()
	}
	if v := firstValue(row, "mealType", "meal_type"); v != nil {
		item["meal_type"] = v
	}
	if v := firstValue(row, "displayQuantity", "display_quantity"); v != nil {
		item["display_quantity"] = v
	}
	if v := firstValue(row, "displayUnit", "display_unit"); v != nil {
		item["display_unit"] = v
	}
	return item
}

func firstIntValue(m map[string]any, keys ...string) int64 {
	if v, ok := fitdays.Number(firstValue(m, keys...)); ok {
		return int64(v)
	}
	return 0
}

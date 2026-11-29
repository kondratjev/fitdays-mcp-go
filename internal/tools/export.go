package tools

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kondratjev/fitdays-mcp-go/internal/api"
	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type exportInput struct {
	Dataset string `json:"dataset" jsonschema:"Dataset: measurements, nutrition or water"`
	Format  string `json:"format,omitempty" jsonschema:"Output format: csv or json (default csv)"`
	SUID    *int64 `json:"suid,omitempty" jsonschema:"Profile id; defaults to the active profile"`
	Since   string `json:"since,omitempty" jsonschema:"Window start (RFC3339 or date)"`
	Until   string `json:"until,omitempty" jsonschema:"Window end (RFC3339 or date)"`
	Limit   int    `json:"limit,omitempty" jsonschema:"Maximum rows, default 5000, max 20000"`
}

var exportHeaders = map[string][]string{
	"measurements": {"suid", "measured_at", "weight_kg", "weight_lb", "bmi", "body_fat_pct", "muscle_pct", "body_water_pct", "bone_mass_kg", "bmr", "body_score", "heart_rate", "impedance"},
	"nutrition":    {"suid", "measured_at", "meal_type", "food_name", "grams", "energy_kcal", "protein_g", "fat_g", "carbohydrates_g", "dietary_fiber_g", "sugars_g"},
	"water":        {"suid", "measured_at", "water_ml"},
}

func registerExportTools(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "export_data",
		Description: "Read-only. Call check_auth_status first. Export measurements, FitDays 2.0 nutrition or water rows as CSV or JSON text, filtered by profile and time.",
		Annotations: readOnly(),
	}, bind(s, handleExport))
}

func handleExport(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in exportInput) (*mcp.CallToolResult, any, error) {
	dataset := strings.ToLower(strings.TrimSpace(in.Dataset))
	headers, ok := exportHeaders[dataset]
	if !ok {
		return api.ErrorResult("invalid_dataset", "unknown dataset "+in.Dataset, "Use measurements, nutrition or water.")
	}
	format := strings.ToLower(strings.TrimSpace(in.Format))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "json" {
		return api.ErrorResult("invalid_format", "unknown format "+in.Format, "Use csv or json.")
	}
	since, until, err := parseWindow(in.Since, in.Until)
	if err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	if in.Limit <= 0 {
		in.Limit = 5000
	}
	if in.Limit > 20000 {
		in.Limit = 20000
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	suid := resolveSUID(snapshot, in.SUID)
	var rows []map[string]any
	switch dataset {
	case "measurements":
		rows = exportMeasurements(s, ctx, snapshot, suid, since, until)
	case "nutrition", "water":
		if snapshot.Account.Backend != "v2" {
			return api.ErrorResult("backend_unsupported", dataset+" export requires the FitDays 2.0 backend", "Use setup_credentials with backend v2 after migrating in the app.")
		}
		rows = exportCollection(snapshot, dataset, suid, since, until)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return timeValue(rows[i]["measured_at"]).After(timeValue(rows[j]["measured_at"]))
	})
	total := len(rows)
	if len(rows) > in.Limit {
		rows = rows[:in.Limit]
	}
	var content string
	if format == "csv" {
		content, err = rowsCSV(headers, rows)
	} else {
		content, err = rowsJSON(rows)
	}
	if err != nil {
		return api.ErrorResult("export_failed", err.Error(), "Retry with fewer rows.")
	}
	return api.ToolResult(map[string]any{
		"dataset":   dataset,
		"format":    format,
		"suid":      suid,
		"count":     len(rows),
		"total":     total,
		"truncated": total > len(rows) || truncated(snapshot, since),
		"content":   content,
	}, false)
}

func exportMeasurements(s *api.Server, ctx context.Context, snapshot *fitdays.Snapshot, suid int64, since, until time.Time) []map[string]any {
	measurements := fitdays.Filter(filterSUID(snapshot.Measurements, suid), since, until, false)
	latest := -1
	for i := range measurements {
		if measurements[i].WeightKg <= 0 {
			continue
		}
		if latest < 0 || measurements[i].MeasuredAt.After(measurements[latest].MeasuredAt) {
			latest = i
		}
	}
	if latest >= 0 {
		if enriched := withAnalysis(s, ctx, snapshot, &measurements[latest]); enriched != nil {
			measurements[latest] = *enriched
		}
	}
	rows := make([]map[string]any, 0, len(measurements))
	for _, m := range measurements {
		if m.WeightKg <= 0 {
			continue
		}
		rows = append(rows, map[string]any{
			"suid": m.SUID, "measured_at": m.MeasuredAt.UTC(), "weight_kg": m.WeightKg,
			"weight_lb": m.WeightLb, "bmi": m.BMI, "body_fat_pct": m.BodyFatPct,
			"muscle_pct": m.MusclePct, "body_water_pct": m.BodyWaterPct,
			"bone_mass_kg": m.BoneMassKg, "bmr": m.BMR, "body_score": m.BodyScore,
			"heart_rate": m.HeartRate, "impedance": m.Impedance,
		})
	}
	return rows
}

func exportCollection(snapshot *fitdays.Snapshot, dataset string, suid int64, since, until time.Time) []map[string]any {
	key := "nutrition"
	if dataset == "water" {
		key = "drink_water"
	}
	rows := make([]map[string]any, 0)
	for _, row := range snapshot.Collections[key] {
		if rowSUID, ok := rowProfile(row); ok && rowSUID != suid {
			continue
		}
		at, hasTime := rowTime(row)
		if hasTime && (!since.IsZero() && at.Before(since) || !until.IsZero() && at.After(until)) {
			continue
		}
		if dataset == "nutrition" {
			item := nutritionItem(row)
			item["suid"] = suid
			rows = append(rows, item)
		} else {
			item := map[string]any{"suid": suid, "water_ml": waterML(row)}
			if hasTime {
				item["measured_at"] = at.UTC()
			}
			rows = append(rows, item)
		}
	}
	return rows
}

func rowsCSV(headers []string, rows []map[string]any) (string, error) {
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	if err := writer.Write(headers); err != nil {
		return "", err
	}
	record := make([]string, len(headers))
	for _, row := range rows {
		for i, key := range headers {
			record[i] = csvValue(row[key])
		}
		if err := writer.Write(record); err != nil {
			return "", err
		}
	}
	writer.Flush()
	return buf.String(), writer.Error()
}

func rowsJSON(rows []map[string]any) (string, error) {
	data, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func csvValue(v any) string {
	switch value := v.(type) {
	case nil:
		return ""
	case time.Time:
		return value.UTC().Format(time.RFC3339)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(value), 'f', -1, 32)
	default:
		return strings.TrimSpace(toString(value))
	}
}

func toString(v any) string {
	switch value := v.(type) {
	case string:
		return value
	case int:
		return strconv.Itoa(value)
	case int64:
		return strconv.FormatInt(value, 10)
	case json.Number:
		return value.String()
	default:
		data, _ := json.Marshal(value)
		return string(data)
	}
}

func timeValue(v any) time.Time {
	switch value := v.(type) {
	case time.Time:
		return value
	case string:
		if at, ok := fitdays.ParseTime(value); ok {
			return at
		}
	}
	return time.Time{}
}

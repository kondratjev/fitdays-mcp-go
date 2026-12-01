package tools

import (
	"context"

	"github.com/kondratjev/fitdays-mcp-go/internal/api"
	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type bodyDetailInput struct {
	SUID   *int64 `json:"suid,omitempty" jsonschema:"Profile id; defaults to the active profile"`
	DataID string `json:"data_id,omitempty" jsonschema:"Measurement id; defaults to the latest measurement"`
}

func handleBodyDetail(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in bodyDetailInput) (*mcp.CallToolResult, any, error) {
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	if snapshot.Account.Backend != "v2" {
		return api.ErrorResult("backend_unsupported", "detailed body composition requires the FitDays 2.0 backend", "Use setup_credentials with backend v2 after migrating in the app.")
	}
	suid := resolveSUID(snapshot, in.SUID)
	var found *fitdays.Measurement
	for i := range snapshot.Measurements {
		m := &snapshot.Measurements[i]
		if m.Deleted || m.SUID != suid {
			continue
		}
		if in.DataID != "" {
			if m.DataID == in.DataID {
				found = m
				break
			}
			continue
		}
		if found == nil || m.MeasuredAt.After(found.MeasuredAt) {
			found = m
		}
	}
	if found == nil {
		return api.ErrorResult("not_found", "no measurement found", "Sync a measurement first or check the data_id.")
	}
	composition := mapObject(firstValue(found.Raw, "bodyCompositionInfo", "bodyComposition"))
	hrInfo := mapObject(found.Raw["hrInfo"])
	result := map[string]any{
		"measurement": found,
		"segmental":   found.Segmental,
		"composition": api.Redact(composition),
		"heart":       api.Redact(hrInfo),
	}
	if found.DataID != "" {
		analysis, err := s.Analysis(ctx, found.DataID)
		if err != nil {
			result["analysis_error"] = err.Error()
		} else {
			copy := *found
			fitdays.ApplyAnalysis(&copy, analysis)
			result["measurement"] = &copy
			result["analysis"] = api.Redact(analysis)
		}
	}
	return api.ToolResult(result, false)
}

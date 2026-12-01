package tools

import (
	"github.com/kondratjev/fitdays-mcp-go/internal/api"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerWellnessTools(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_nutrition_history",
		Description: "Read-only. Call check_auth_status first. FitDays 2.0 food diary rows with calories and macros plus day/week/month totals; nutrients are scaled by the logged grams from per-100g food values.",
		Annotations: readOnly(),
	}, bind(s, handleNutritionHistory))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_water_history",
		Description: "Read-only. Call check_auth_status first. FitDays 2.0 water intake rows, daily totals and progress against the account daily water target.",
		Annotations: readOnly(),
	}, bind(s, handleWaterHistory))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_body_composition_detail",
		Description: "Read-only. Call check_auth_status first. FitDays 2.0 measurement with segmental arm/leg/trunk fat and muscle masses, body score, WHR, SMI, obesity degree and the server AI analysis for the latest record.",
		Annotations: readOnly(),
	}, bind(s, handleBodyDetail))
}

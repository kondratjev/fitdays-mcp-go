package tools

import (
	"context"
	"strings"

	"github.com/kondratjev/fitdays-mcp-go/internal/api"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type emptyInput struct{}

func readOnly() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}
}

func writeIdempotent() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: false, IdempotentHint: true}
}

func writeNonIdempotent() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: false, IdempotentHint: false}
}

// bind adapts a plain handler to the SDK handler signature.
func bind[In, Out any](s *api.Server, h func(*api.Server, context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error)) func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		return h(s, ctx, req, in)
	}
}

// RegisterAll registers every FitDays tool.
func RegisterAll(s *api.Server) {
	registerAuthTools(s)
	registerAccountTools(s)
	registerMeasurementTools(s)
	registerAnalyticsTools(s)
	registerAuxTools(s)
	registerWellnessTools(s)
	registerFamilyTools(s)
	registerExportTools(s)
}

func registerAuthTools(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "check_auth_status",
		Description: "Read-only. Call check_auth_status first. Reports local credentials, profile, token presence and cache age without network access.",
		Annotations: readOnly(),
	}, bind(s, handleCheckAuthStatus))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "setup_credentials",
		Description: "Validate FitDays email/password, store password digests and save the session. Never stores plaintext. Optional region/backend/profile.",
		Annotations: writeNonIdempotent(),
	}, bind(s, handleSetupCredentials))
}

func registerAccountTools(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "list_users",
		Description: "Read-only. Call check_auth_status first. List family profiles (users) for the account.",
		Annotations: readOnly(),
	}, bind(s, handleListUsers))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "list_devices",
		Description: "Read-only. Call check_auth_status first. List bound FitDays scales and devices.",
		Annotations: readOnly(),
	}, bind(s, handleListDevices))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_account",
		Description: "Read-only. Call check_auth_status first. Get account units and the active profile id.",
		Annotations: readOnly(),
	}, bind(s, handleGetAccount))
}

func snapshotError(err error) (*mcp.CallToolResult, any, error) {
	code := "sync_failed"
	if strings.Contains(err.Error(), "unknown profile") {
		code = "unknown_profile"
	}
	return api.ErrorResult(code, err.Error(), "Call setup_credentials or check the X-MCP-User profile name.")
}

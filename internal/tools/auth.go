package tools

import (
	"context"

	"github.com/kondratjev/fitdays-mcp-go/internal/api"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type setupCredentialsInput struct {
	Email    string `json:"email" jsonschema:"FitDays account email or phone"`
	Password string `json:"password" jsonschema:"FitDays account password (hashed locally, never stored plaintext)"`
	Region   string `json:"region,omitempty" jsonschema:"Region: eu, us, cn or global (default from config)"`
	Backend  string `json:"backend,omitempty" jsonschema:"Backend: auto, legacy, plus or v2 (default from config)"`
	Profile  string `json:"profile,omitempty" jsonschema:"Profile name (default: X-MCP-User, then default)"`
}

func handleCheckAuthStatus(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in emptyInput) (*mcp.CallToolResult, any, error) {
	return api.ToolResult(s.AuthStatus(ctx), false)
}

func handleSetupCredentials(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in setupCredentialsInput) (*mcp.CallToolResult, any, error) {
	name := in.Profile
	if name == "" {
		name = api.UserID(ctx)
	}
	if name == "" {
		name = "default"
	}
	p, err := s.Setup(ctx, name, api.SetupInput{
		Email: in.Email, Password: in.Password, Region: in.Region, Backend: in.Backend,
	})
	if err != nil {
		return api.ErrorResult("setup_failed", err.Error(), "Check email, password, region and backend.")
	}
	return api.ToolResult(map[string]any{
		"profile":     name,
		"backend":     p.ResolvedBackend,
		"config_path": s.ConfigPath(),
	}, false)
}

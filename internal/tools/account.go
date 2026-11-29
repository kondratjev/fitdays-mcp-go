package tools

import (
	"context"

	"github.com/kondratjev/fitdays-mcp-go/internal/api"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func handleListUsers(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in emptyInput) (*mcp.CallToolResult, any, error) {
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	return api.ToolResult(map[string]any{
		"active_suid": snapshot.Account.ActiveSUID,
		"users":       snapshot.Users,
	}, false)
}

func handleListDevices(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in emptyInput) (*mcp.CallToolResult, any, error) {
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	return api.ToolResult(map[string]any{"devices": snapshot.Devices}, false)
}

func handleGetAccount(s *api.Server, ctx context.Context, req *mcp.CallToolRequest, in emptyInput) (*mcp.CallToolResult, any, error) {
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	return api.ToolResult(map[string]any{
		"account":     snapshot.Account,
		"active_suid": snapshot.Account.ActiveSUID,
	}, false)
}

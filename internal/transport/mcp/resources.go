package mcp

import (
	"context"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func (h handlers) registerResources(s *server.MCPServer) {
	schemaRes := mcp.NewResource(
		"pg://schema/overview",
		"PostgreSQL Schema & Indexes Overview",
		mcp.WithResourceDescription("List of user tables, approximate row counts, and existing indexes."),
		mcp.WithMIMEType("application/json"),
	)

	s.AddResource(schemaRes, func(ctx context.Context, req mcp.ReadResourceRequest) ([]mcp.ResourceContents, error) {
		raw, err := h.call(ctx, "schema_overview", func(ctx context.Context) (any, error) { return h.svc.GetSchemaOverview(ctx) })
		if err != nil {
			return nil, err
		}

		return []mcp.ResourceContents{
			mcp.TextResourceContents{
				URI:      req.Params.URI,
				MIMEType: "application/json",
				Text:     raw,
			},
		}, nil
	})
}

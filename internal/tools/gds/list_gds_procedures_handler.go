// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package gds

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/neo4j/mcp/internal/database"
	"github.com/neo4j/mcp/internal/tools"
)

// gds.list() wraps SHOW PROCEDURES + SHOW FUNCTIONS but has no mode column, so
// discovery queries the two SHOW commands directly to get execution modes. They
// cannot be UNIONed: composable SHOW requires 2026.05+, AuraDB 5.26 LTS rejects it.
const listGdsProceduresQuery = `
SHOW PROCEDURES YIELD name, description, signature, mode
WHERE name STARTS WITH 'gds.'
RETURN name, description, signature, mode
ORDER BY name`

const listGdsFunctionsQuery = `
SHOW FUNCTIONS YIELD name, description, signature
WHERE name STARTS WITH 'gds.'
RETURN name, description, signature, null AS mode
ORDER BY name`

func ListGdsProceduresHandler(deps *tools.ToolDependencies) mcp.ToolHandlerFor[struct{}, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		return handleListGdsProcedures(ctx, deps)
	}
}

func handleListGdsProcedures(ctx context.Context, deps *tools.ToolDependencies) (*mcp.CallToolResult, any, error) {
	if deps.DBService == nil {
		errMessage := "Database service is not initialized"
		slog.Error(errMessage)
		return tools.NewToolErrorResult(errMessage), nil, nil
	}

	procRecords, err := deps.DBService.ExecuteReadQuery(ctx, listGdsProceduresQuery, nil)
	if err != nil {
		slog.Error("failed to list gds procedures", database.ErrorLogAttrs(err)...)
		return tools.NewToolErrorResult(fmt.Sprintf("failed to list GDS procedures: %v", err)), nil, nil
	}

	funcRecords, err := deps.DBService.ExecuteReadQuery(ctx, listGdsFunctionsQuery, nil)
	if err != nil {
		slog.Error("failed to list gds functions", database.ErrorLogAttrs(err)...)
		return tools.NewToolErrorResult(fmt.Sprintf("failed to list GDS functions: %v", err)), nil, nil
	}

	records := slices.Concat(procRecords, funcRecords)

	response, err := deps.DBService.Neo4jRecordsToJSON(records)
	if err != nil {
		slog.Error("failed to format list-gds-procedures results to JSON", "error", err)
		return tools.NewToolErrorResult(err.Error()), nil, nil
	}

	return tools.NewToolTextResult(response), nil, nil
}

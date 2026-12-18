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
const ListGdsProceduresQuery = `
SHOW PROCEDURES YIELD name, description, signature, mode, isDeprecated
WHERE name STARTS WITH 'gds.'
  AND NOT isDeprecated
  AND (name = 'gds.session.estimate' OR NOT any(s IN $deniedSuffixes WHERE name ENDS WITH s))
  AND NOT any(p IN $deniedPrefixes WHERE name STARTS WITH p)
  AND NOT name IN $deniedProcs
RETURN name, description, signature, mode
ORDER BY name`

const ListGdsFunctionsQuery = `
SHOW FUNCTIONS YIELD name, description, signature
WHERE name IN [
  'gds.graph.project',
  'gds.graph.sessionInfo',
  'gds.util.asNode'
]
RETURN name, description, signature, null AS mode
ORDER BY name`

// GdsProcSuffixDenyList excludes non-stream algorithm modes and estimates.
var GdsProcSuffixDenyList = []string{".stats", ".mutate", ".write", ".estimate"}

// GdsProcPrefixDenyList excludes internal and non-user-facing procedure families.
var GdsProcPrefixDenyList = []string{
	"gds.features.",
	"gds.internal.",
	"gds.test.",
	"gds.debug.",
	"gds.memory.",
	"gds.license.",
}

// GdsProcNameDenyList excludes remaining internal, maintenance and plugin-only procedures.
var GdsProcNameDenyList = []string{
	"gds.version",
	"gds.list",
	"gds.graph.export",
	"gds.graph.export.csv",
	"gds.backup",
	"gds.restore",
	"gds.splitRelationships",
	"gds.session.dbms.protocol.version",
	"gds.beta.graphSage.train",
	"gds.graph.nodeProperties.drop",
	"gds.graph.relationships.drop",
	"gds.graph.relationships.indexInverse",
	"gds.graph.relationships.toUndirected",
	"gds.graph.graphProperty.drop",
	"gds.triangles",
	"gds.config.defaults.list",
	"gds.config.defaults.set",
	"gds.config.limits.list",
	"gds.config.limits.set",
	"gds.systemMonitor",
	"gds.userLog",
}

// ProcDenyParams builds the query parameters for ListGdsProceduresQuery.
func ProcDenyParams() map[string]any {
	return map[string]any{
		"deniedSuffixes": GdsProcSuffixDenyList,
		"deniedPrefixes": GdsProcPrefixDenyList,
		"deniedProcs":    GdsProcNameDenyList,
	}
}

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

	procRecords, err := deps.DBService.ExecuteReadQuery(ctx, ListGdsProceduresQuery, ProcDenyParams())
	if err != nil {
		slog.Error("failed to list gds procedures", database.ErrorLogAttrs(err)...)
		return tools.NewToolErrorResult(fmt.Sprintf("failed to list GDS procedures: %v", err)), nil, nil
	}

	funcRecords, err := deps.DBService.ExecuteReadQuery(ctx, ListGdsFunctionsQuery, nil)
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

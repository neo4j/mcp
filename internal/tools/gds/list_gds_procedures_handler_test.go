// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package gds_test

import (
	"context"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	db "github.com/neo4j/mcp/internal/database/mocks"
	"github.com/neo4j/mcp/internal/tools"
	"github.com/neo4j/mcp/internal/tools/gds"
	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const wantProcsQuery = `
SHOW PROCEDURES YIELD name, description, signature, mode
WHERE name STARTS WITH 'gds.'
RETURN name, description, signature, mode
ORDER BY name`

const wantFuncsQuery = `
SHOW FUNCTIONS YIELD name, description, signature
WHERE name STARTS WITH 'gds.'
RETURN name, description, signature, null AS mode
ORDER BY name`

func TestListGdsProceduresHandler(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	t.Run("successful list-gds-procedures", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		procRecords := []*neo4j.Record{
			{
				Keys:   []string{"name", "description", "signature", "mode"},
				Values: []any{"gds.pageRank.stream", "PageRank", "gds.pageRank.stream(graphName :: STRING) :: ...", "READ"},
			},
			{
				Keys:   []string{"name", "description", "signature", "mode"},
				Values: []any{"gds.session.estimate", "Estimate", "gds.session.estimate(query :: STRING) :: ...", "READ"},
			},
		}
		funcRecords := []*neo4j.Record{
			{
				Keys:   []string{"name", "description", "signature", "mode"},
				Values: []any{"gds.version", "Returns the GDS version", "gds.version() :: STRING", nil},
			},
		}
		mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), wantProcsQuery, gomock.Nil()).Return(procRecords, nil)
		mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), wantFuncsQuery, gomock.Nil()).Return(funcRecords, nil)
		mockDB.EXPECT().Neo4jRecordsToJSON(gomock.Any()).DoAndReturn(func(records []*neo4j.Record) (string, error) {
			require.Len(t, records, 3)
			for _, record := range records {
				assert.Equal(t, []string{"name", "description", "signature", "mode"}, record.Keys)
			}
			assert.Nil(t, records[2].Values[3])
			return `[{"name":"gds.pageRank.stream"},{"name":"gds.session.estimate"},{"name":"gds.version"}]`, nil
		})

		deps := &tools.ToolDependencies{
			DBService: mockDB,
		}

		handler := gds.ListGdsProceduresHandler(deps)

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, struct{}{})

		require.NoError(t, err)
		require.NotNil(t, result)
		assert.False(t, result.IsError)
		assert.Contains(t, toolResultText(t, result), "gds.version")
	})

	t.Run("GDS not installed yields an empty success, not an error", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), wantProcsQuery, gomock.Nil()).Return([]*neo4j.Record{}, nil)
		mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), wantFuncsQuery, gomock.Nil()).Return([]*neo4j.Record{}, nil)
		mockDB.EXPECT().Neo4jRecordsToJSON(gomock.Any()).Return("[]", nil)

		deps := &tools.ToolDependencies{
			DBService: mockDB,
		}

		handler := gds.ListGdsProceduresHandler(deps)

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, struct{}{})

		require.NoError(t, err)
		require.NotNil(t, result)
		assert.False(t, result.IsError)
		assert.Equal(t, "[]", toolResultText(t, result))
	})

	t.Run("procedures query execution failure", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), wantProcsQuery, gomock.Nil()).Return(nil, errors.New("Invalid Cypher"))

		deps := &tools.ToolDependencies{
			DBService: mockDB,
		}

		handler := gds.ListGdsProceduresHandler(deps)

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, struct{}{})

		require.NoError(t, err)
		require.NotNil(t, result)
		assert.True(t, result.IsError)
		assert.Contains(t, toolResultText(t, result), "failed to list GDS procedures")
	})

	t.Run("functions query execution failure", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), wantProcsQuery, gomock.Nil()).Return([]*neo4j.Record{}, nil)
		mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), wantFuncsQuery, gomock.Nil()).Return(nil, errors.New("Invalid Cypher"))

		deps := &tools.ToolDependencies{
			DBService: mockDB,
		}

		handler := gds.ListGdsProceduresHandler(deps)

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, struct{}{})

		require.NoError(t, err)
		require.NotNil(t, result)
		assert.True(t, result.IsError)
		assert.Contains(t, toolResultText(t, result), "failed to list GDS functions")
	})

	t.Run("nil database service", func(t *testing.T) {
		deps := &tools.ToolDependencies{
			DBService: nil,
		}

		handler := gds.ListGdsProceduresHandler(deps)

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, struct{}{})

		require.NoError(t, err)
		require.NotNil(t, result)
		assert.True(t, result.IsError)
		assert.Contains(t, toolResultText(t, result), "Database service is not initialized")
	})

	t.Run("JSON formatting failure", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), wantProcsQuery, gomock.Nil()).Return([]*neo4j.Record{}, nil)
		mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), wantFuncsQuery, gomock.Nil()).Return([]*neo4j.Record{}, nil)
		mockDB.EXPECT().Neo4jRecordsToJSON(gomock.Any()).Return("", errors.New("JSON marshaling failed"))

		deps := &tools.ToolDependencies{
			DBService: mockDB,
		}

		handler := gds.ListGdsProceduresHandler(deps)

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, struct{}{})

		require.NoError(t, err)
		require.NotNil(t, result)
		assert.True(t, result.IsError)
		assert.Contains(t, toolResultText(t, result), "JSON marshaling failed")
	})
}

func toolResultText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	require.Len(t, result.Content, 1)
	text, ok := result.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	return text.Text
}

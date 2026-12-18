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
  AND (name STARTS WITH 'gds.session.' OR NOT name ENDS WITH '.estimate')
  AND (
    name STARTS WITH 'gds.session.'
    OR name STARTS WITH 'gds.model.'
    OR name STARTS WITH 'gds.beta.pipeline.nodeClassification.'
    OR name STARTS WITH 'gds.beta.pipeline.linkPrediction.'
    OR name STARTS WITH 'gds.alpha.pipeline.nodeRegression.'
    OR name ENDS WITH '.stream'
    OR name IN [
      'gds.graph.project',
      'gds.graph.list',
      'gds.graph.drop',
      'gds.graph.exists',
      'gds.graph.sample.rwr',
      'gds.graph.sample.cnarw',
      'gds.pipeline.list',
      'gds.pipeline.exists',
      'gds.pipeline.drop',
      'gds.alpha.pipeline.nodeClassification.addMLP',
      'gds.alpha.pipeline.nodeClassification.configureAutoTuning',
      'gds.alpha.pipeline.linkPrediction.addMLP',
      'gds.alpha.pipeline.linkPrediction.configureAutoTuning',
      'gds.graphSage.supervised.train',
      'gds.graphSage.unsupervised.train',
      'gds.listProgress'
    ]
  )
RETURN name, description, signature, mode
ORDER BY name`

const wantFuncsQuery = `
SHOW FUNCTIONS YIELD name, description, signature
WHERE name IN [
  'gds.graph.project',
  'gds.graph.sessionInfo',
  'gds.util.asNode'
]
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
				Values: []any{"gds.graph.project", "Project a graph", "gds.graph.project(graphName :: STRING) :: ...", "READ"},
			},
			{
				Keys:   []string{"name", "description", "signature", "mode"},
				Values: []any{"gds.listProgress", "List running jobs", "gds.listProgress() :: ...", "DEFAULT"},
			},
			{
				Keys:   []string{"name", "description", "signature", "mode"},
				Values: []any{"gds.pageRank.stream", "PageRank", "gds.pageRank.stream(graphName :: STRING) :: ...", "READ"},
			},
			{
				Keys:   []string{"name", "description", "signature", "mode"},
				Values: []any{"gds.session.estimate", "Estimate session size", "gds.session.estimate(query :: STRING) :: ...", "READ"},
			},
			{
				Keys:   []string{"name", "description", "signature", "mode"},
				Values: []any{"gds.session.getOrCreate", "Create a session", "gds.session.getOrCreate() :: ...", "READ"},
			},
		}
		funcRecords := []*neo4j.Record{
			{
				Keys:   []string{"name", "description", "signature", "mode"},
				Values: []any{"gds.graph.project", "Project a graph from Cypher", "gds.graph.project(...) :: GRAPH", nil},
			},
			{
				Keys:   []string{"name", "description", "signature", "mode"},
				Values: []any{"gds.graph.sessionInfo", "Session info", "gds.graph.sessionInfo(graphName :: STRING) :: MAP", nil},
			},
			{
				Keys:   []string{"name", "description", "signature", "mode"},
				Values: []any{"gds.util.asNode", "Resolve a node", "gds.util.asNode(nodeId :: INTEGER) :: NODE", nil},
			},
		}
		mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), wantProcsQuery, gomock.Nil()).Return(procRecords, nil)
		mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), wantFuncsQuery, gomock.Nil()).Return(funcRecords, nil)
		mockDB.EXPECT().Neo4jRecordsToJSON(gomock.Any()).DoAndReturn(func(records []*neo4j.Record) (string, error) {
			require.Len(t, records, 8)
			for _, record := range records {
				assert.Equal(t, []string{"name", "description", "signature", "mode"}, record.Keys)
			}
			for _, record := range records[:5] {
				assert.IsType(t, "", record.Values[3])
			}
			for _, record := range records[5:] {
				assert.Nil(t, record.Values[3])
			}
			return `[{"name":"gds.graph.project"},{"name":"gds.listProgress"},{"name":"gds.pageRank.stream"},{"name":"gds.session.estimate"},{"name":"gds.session.getOrCreate"},{"name":"gds.graph.project"},{"name":"gds.graph.sessionInfo"},{"name":"gds.util.asNode"}]`, nil
		})

		deps := &tools.ToolDependencies{
			DBService: mockDB,
		}

		handler := gds.ListGdsProceduresHandler(deps)

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, struct{}{})

		require.NoError(t, err)
		require.NotNil(t, result)
		assert.False(t, result.IsError)
		assert.Contains(t, toolResultText(t, result), "gds.session.getOrCreate")
		assert.Contains(t, toolResultText(t, result), "gds.util.asNode")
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

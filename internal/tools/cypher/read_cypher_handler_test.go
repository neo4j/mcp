// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package cypher_test

import (
	"context"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	analytics "github.com/neo4j/mcp/internal/analytics/mocks"
	db "github.com/neo4j/mcp/internal/database/mocks"
	"github.com/neo4j/mcp/internal/tools"
	"github.com/neo4j/mcp/internal/tools/cypher"
	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestReadCypherHandler(t *testing.T) {
	ctrl := gomock.NewController(t)
	analyticsService := analytics.NewMockService(ctrl)
	// Note: Handlers no longer emit events directly - events are emitted via hooks in server.go
	defer ctrl.Finish()

	t.Run("successful cypher execution with parameters", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		mockDB.EXPECT().
			ExecuteReadQuery(gomock.Any(), "MATCH (n:Person {name: $name}) RETURN n", map[string]any{"name": "Alice"}).
			Return([]*neo4j.Record{}, nil)
		mockDB.EXPECT().
			GetQueryType(gomock.Any(), "MATCH (n:Person {name: $name}) RETURN n", map[string]any{"name": "Alice"}).
			Return(neo4j.QueryTypeReadOnly, nil)
		mockDB.EXPECT().
			ContainsTerminateTransactions(gomock.Any(), "MATCH (n:Person {name: $name}) RETURN n", map[string]any{"name": "Alice"}).
			Return(false, nil)
		mockDB.EXPECT().
			Neo4jRecordsToJSON(gomock.Any()).
			Return(`[{"n": {"name": "Alice"}}]`, nil)

		deps := &tools.ToolDependencies{
			DBService:        mockDB,
			AnalyticsService: analyticsService,
		}

		handler := cypher.ReadCypherHandler(deps)
		input := cypher.ReadCypherInput{
			Query:  "MATCH (n:Person {name: $name}) RETURN n",
			Params: cypher.Params{"name": "Alice"},
		}

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, input)

		if err != nil {
			t.Errorf("Expected no error, got: %v", err)
		}
		if result == nil || result.IsError {
			t.Error("Expected success result")
		}
	})

	t.Run("successful cypher execution without parameters", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		mockDB.EXPECT().
			GetQueryType(gomock.Any(), "MATCH (n) RETURN count(n)", gomock.Nil()).
			Return(neo4j.QueryTypeReadOnly, nil)
		mockDB.EXPECT().
			ContainsTerminateTransactions(gomock.Any(), "MATCH (n) RETURN count(n)", gomock.Nil()).
			Return(false, nil)
		mockDB.EXPECT().
			ExecuteReadQuery(gomock.Any(), "MATCH (n) RETURN count(n)", gomock.Nil()).
			Return([]*neo4j.Record{}, nil)
		mockDB.EXPECT().
			Neo4jRecordsToJSON(gomock.Any()).
			Return(`[{"count(n)": 42}]`, nil)

		deps := &tools.ToolDependencies{
			DBService:        mockDB,
			AnalyticsService: analyticsService,
		}

		handler := cypher.ReadCypherHandler(deps)
		input := cypher.ReadCypherInput{
			Query: "MATCH (n) RETURN count(n)",
		}

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, input)

		if err != nil {
			t.Errorf("Expected no error, got: %v", err)
		}
		if result == nil || result.IsError {
			t.Error("Expected success result")
		}
	})

	t.Run("missing required arguments", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		// The handler should NOT call ExecuteReadQuery when query is empty
		// No expectations set for mockDB since it shouldn't be called

		deps := &tools.ToolDependencies{
			DBService:        mockDB,
			AnalyticsService: analyticsService,
		}

		handler := cypher.ReadCypherHandler(deps)
		input := cypher.ReadCypherInput{}

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, input)

		if err != nil {
			t.Errorf("Expected no error from handler, got: %v", err)
		}
		// Now the handler should return an error for empty query
		if result == nil || !result.IsError {
			t.Error("Expected error result for missing query parameter")
		}
	})

	t.Run("empty query parameter", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		// The handler should NOT call ExecuteReadQuery when query is empty
		// No expectations set for mockDB since it shouldn't be called

		deps := &tools.ToolDependencies{
			DBService:        mockDB,
			AnalyticsService: analyticsService,
		}

		handler := cypher.ReadCypherHandler(deps)
		input := cypher.ReadCypherInput{
			Query: "",
		}

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, input)

		if err != nil {
			t.Errorf("Expected no error from handler, got: %v", err)
		}
		// Handler should return an error for empty query
		if result == nil || !result.IsError {
			t.Error("Expected error result for empty query parameter")
		}
	})

	t.Run("nil database service", func(t *testing.T) {
		deps := &tools.ToolDependencies{
			DBService:        nil,
			AnalyticsService: analyticsService,
		}

		handler := cypher.ReadCypherHandler(deps)
		input := cypher.ReadCypherInput{
			Query: "MATCH (n) RETURN n",
		}

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, input)

		if err != nil {
			t.Errorf("Expected no error from handler, got: %v", err)
		}
		if result == nil || !result.IsError {
			t.Error("Expected error result for nil database service")
		}
	})
	t.Run("nil analytics service", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		deps := &tools.ToolDependencies{
			DBService:        mockDB,
			AnalyticsService: nil,
		}

		handler := cypher.ReadCypherHandler(deps)
		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, cypher.ReadCypherInput{})

		if err != nil {
			t.Errorf("Expected no error from handler, got: %v", err)
		}
		if result == nil || !result.IsError {
			t.Error("Expected error result for nil analytics service")
		}
	})

	t.Run("database query execution failure", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		mockDB.EXPECT().
			GetQueryType(gomock.Any(), "INVALID CYPHER", gomock.Nil()).
			Return(neo4j.QueryTypeReadOnly, nil)
		mockDB.EXPECT().
			ContainsTerminateTransactions(gomock.Any(), "INVALID CYPHER", gomock.Nil()).
			Return(false, nil)
		mockDB.EXPECT().
			ExecuteReadQuery(gomock.Any(), "INVALID CYPHER", gomock.Nil()).
			Return(nil, errors.New("syntax error"))

		deps := &tools.ToolDependencies{
			DBService:        mockDB,
			AnalyticsService: analyticsService,
		}

		handler := cypher.ReadCypherHandler(deps)
		input := cypher.ReadCypherInput{
			Query: "INVALID CYPHER",
		}

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, input)

		if err != nil {
			t.Errorf("Expected no error from handler, got: %v", err)
		}
		if result == nil || !result.IsError {
			t.Error("Expected error result for query execution failure")
		}
	})

	t.Run("JSON formatting failure", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		mockDB.EXPECT().
			GetQueryType(gomock.Any(), "MATCH (n) RETURN n", gomock.Nil()).
			Return(neo4j.QueryTypeReadOnly, nil)
		mockDB.EXPECT().
			ContainsTerminateTransactions(gomock.Any(), "MATCH (n) RETURN n", gomock.Nil()).
			Return(false, nil)
		mockDB.EXPECT().
			ExecuteReadQuery(gomock.Any(), "MATCH (n) RETURN n", gomock.Nil()).
			Return([]*neo4j.Record{}, nil)
		mockDB.EXPECT().
			Neo4jRecordsToJSON(gomock.Any()).
			Return("", errors.New("JSON marshaling failed"))

		deps := &tools.ToolDependencies{
			DBService:        mockDB,
			AnalyticsService: analyticsService,
		}

		handler := cypher.ReadCypherHandler(deps)
		input := cypher.ReadCypherInput{
			Query: "MATCH (n) RETURN n",
		}

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, input)

		if err != nil {
			t.Errorf("Expected no error from handler, got: %v", err)
		}
		if result == nil || !result.IsError {
			t.Error("Expected error result for JSON formatting failure")
		}
	})

	t.Run("non-read query type returns error", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		mockDB.EXPECT().
			GetQueryType(gomock.Any(), "CREATE (n:Test)", gomock.Nil()).
			Return(neo4j.QueryTypeWriteOnly, nil)

		deps := &tools.ToolDependencies{
			DBService:        mockDB,
			AnalyticsService: analyticsService,
		}

		handler := cypher.ReadCypherHandler(deps)
		input := cypher.ReadCypherInput{
			Query: "CREATE (n:Test)",
		}

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, input)
		if err != nil {
			t.Errorf("Expected no error from handler, got: %v", err)
		}
		if result == nil || !result.IsError {
			t.Error("Expected error result for non-read query type")
		}
	})

	t.Run("explain query failure", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		mockDB.EXPECT().
			GetQueryType(gomock.Any(), "MATCH (n) RETURN n", gomock.Nil()).
			Return(neo4j.QueryTypeUnknown, errors.New("driver error"))

		deps := &tools.ToolDependencies{
			DBService:        mockDB,
			AnalyticsService: analyticsService,
		}

		handler := cypher.ReadCypherHandler(deps)
		input := cypher.ReadCypherInput{
			Query: "MATCH (n) RETURN n",
		}

		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, input)
		if err != nil {
			t.Errorf("Expected no error from handler, got: %v", err)
		}
		if result == nil || !result.IsError {
			t.Error("Expected error result for explain failure")
		}
	})

	t.Run("TERMINATE TRANSACTIONS is rejected even though its query type is read", func(t *testing.T) {
		const query = "SHOW TRANSACTIONS YIELD transactionId TERMINATE TRANSACTIONS transactionId YIELD message RETURN message"
		mockDB := db.NewMockService(ctrl)
		mockDB.EXPECT().
			GetQueryType(gomock.Any(), query, gomock.Nil()).
			Return(neo4j.QueryTypeReadOnly, nil)
		mockDB.EXPECT().
			ContainsTerminateTransactions(gomock.Any(), query, gomock.Nil()).
			Return(true, nil)
		// ExecuteReadQuery must never be reached: no expectation set, so gomock fails the test if it is called.

		deps := &tools.ToolDependencies{
			DBService:        mockDB,
			AnalyticsService: analyticsService,
		}

		handler := cypher.ReadCypherHandler(deps)
		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, cypher.ReadCypherInput{Query: query})
		require.NoError(t, err)
		require.NotNil(t, result)
		assert.True(t, result.IsError, "expected error result for TERMINATE TRANSACTIONS")
		require.NotEmpty(t, result.Content)
		text, ok := result.Content[0].(*mcp.TextContent)
		require.True(t, ok)
		assert.Contains(t, text.Text, "TERMINATE TRANSACTIONS")
	})

	t.Run("plan inspection failure returns error and does not execute the query", func(t *testing.T) {
		mockDB := db.NewMockService(ctrl)
		mockDB.EXPECT().
			GetQueryType(gomock.Any(), "MATCH (n) RETURN n", gomock.Nil()).
			Return(neo4j.QueryTypeReadOnly, nil)
		mockDB.EXPECT().
			ContainsTerminateTransactions(gomock.Any(), "MATCH (n) RETURN n", gomock.Nil()).
			Return(false, errors.New("no plan returned"))
		// ExecuteReadQuery must never be reached (fail closed).

		deps := &tools.ToolDependencies{
			DBService:        mockDB,
			AnalyticsService: analyticsService,
		}

		handler := cypher.ReadCypherHandler(deps)
		result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, cypher.ReadCypherInput{Query: "MATCH (n) RETURN n"})
		require.NoError(t, err)
		require.NotNil(t, result)
		assert.True(t, result.IsError, "expected error result when the plan cannot be inspected")
	})
}

func TestReadCypherHandler_OmitEmbeddings(t *testing.T) {
	const query = "MATCH (m:Movie) RETURN m.embedding AS e"
	embedding := make([]any, 1536)
	for i := range embedding {
		embedding[i] = 0.25
	}

	tests := []struct {
		name           string
		omitEmbeddings bool
		want           any
	}{
		{name: "default leaves results unchanged", omitEmbeddings: false, want: embedding},
		{name: "omitEmbeddings replaces embeddings", omitEmbeddings: true, want: "<embedding: 1536 values omitted>"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			records := []*neo4j.Record{{Keys: []string{"e"}, Values: []any{embedding}}}

			mockDB := db.NewMockService(ctrl)
			mockDB.EXPECT().GetQueryType(gomock.Any(), query, gomock.Nil()).Return(neo4j.QueryTypeReadOnly, nil)
			mockDB.EXPECT().ContainsTerminateTransactions(gomock.Any(), query, gomock.Nil()).Return(false, nil)
			mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), query, gomock.Nil()).Return(records, nil)
			var formatted []*neo4j.Record
			mockDB.EXPECT().Neo4jRecordsToJSON(gomock.Any()).DoAndReturn(func(r []*neo4j.Record) (string, error) {
				formatted = r
				return "[]", nil
			})

			handler := cypher.ReadCypherHandler(&tools.ToolDependencies{DBService: mockDB, AnalyticsService: analytics.NewMockService(ctrl)})
			result, _, err := handler(context.Background(), &mcp.CallToolRequest{}, cypher.ReadCypherInput{Query: query, OmitEmbeddings: tt.omitEmbeddings})

			require.NoError(t, err)
			require.NotNil(t, result)
			require.False(t, result.IsError, "expected success, got %+v", result)
			require.Len(t, formatted, 1)
			if !tt.omitEmbeddings {
				assert.Same(t, records[0], formatted[0], "the driver records should be formatted as-is when omitEmbeddings is false")
			}
			assert.Equal(t, tt.want, formatted[0].Values[0])
		})
	}
}

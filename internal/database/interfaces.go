// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package database

//go:generate mockgen -destination=mocks/mock_database.go -package=database_mocks github.com/neo4j/mcp/internal/database Service,DriverRegistry

import (
	"context"

	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
)

// QueryExecutor defines the interface for executing Neo4j queries
type QueryExecutor interface {
	// ExecuteReadQuery executes a read-only Cypher query and returns raw records
	// Returns an error if the query is not read-only.
	ExecuteReadQuery(ctx context.Context, cypher string, params map[string]any) ([]*neo4j.Record, error)

	// ExecuteWriteQuery executes a write-only Cypher query and returns raw records
	ExecuteWriteQuery(ctx context.Context, cypher string, params map[string]any) ([]*neo4j.Record, error)

	// GetQueryType prefixes the provided query with EXPLAIN and returns the query type (e.g. 'r' for read, 'w' for write).
	// This allows read-only tools to determine if a query modifies database data.
	// Limitation: custom procedures or functions that are incorrectly classified as read-only by Neo4j
	// will pass this check. Correct query classification is the responsibility of the procedure/function maintainer.
	GetQueryType(ctx context.Context, cypher string, params map[string]any) (neo4j.QueryType, error)

	// ContainsTerminateTransactions prefixes the provided query with EXPLAIN and reports whether the plan contains a TerminateTransactions operator.
	// Neo4j classifies these commands as read-only ('r'), so GetQueryType cannot detect them.
	ContainsTerminateTransactions(ctx context.Context, cypher string, params map[string]any) (bool, error)
}

// RecordFormatter defines the interface for formatting Neo4j records
type RecordFormatter interface {
	// Neo4jRecordsToJSON converts Neo4j records to JSON string
	Neo4jRecordsToJSON(records []*neo4j.Record) (string, error)
}

// Service combines query execution and record formatting
type Service interface {
	QueryExecutor
	RecordFormatter
}

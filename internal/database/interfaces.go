// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package database

//go:generate mockgen -destination=mocks/mock_database.go -package=database_mocks github.com/neo4j/mcp/internal/database Service,DriverRegistry

import (
	"context"

	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
)

// QueryClassification is the result of classifying a query from its EXPLAIN output.
type QueryClassification struct {
	// Type is the Neo4j query type (e.g. 'r' for read, 'w' for write).
	Type neo4j.QueryType
	// TerminatesTransactions is true if the plan contains a TerminateTransactions operator.
	TerminatesTransactions bool
}

// QueryExecutor defines the interface for executing Neo4j queries
type QueryExecutor interface {
	// ExecuteReadQuery executes a read-only Cypher query and returns raw records
	// Returns an error if the query is not read-only.
	ExecuteReadQuery(ctx context.Context, cypher string, params map[string]any) ([]*neo4j.Record, error)

	// ExecuteWriteQuery executes a write-only Cypher query and returns raw records
	ExecuteWriteQuery(ctx context.Context, cypher string, params map[string]any) ([]*neo4j.Record, error)

	// ClassifyQuery prefixes the provided query with EXPLAIN and returns the query type (e.g. 'r' for read, 'w' for write)
	// and whether the plan contains a TerminateTransactions operator.
	// Limitation: custom procedures or functions that are incorrectly classified as read-only by Neo4j
	// will pass this check. Correct query classification is the responsibility of the procedure/function maintainer.
	ClassifyQuery(ctx context.Context, cypher string, params map[string]any) (QueryClassification, error)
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

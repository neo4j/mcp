// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package database

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/neo4j/mcp/internal/config"
	"github.com/neo4j/mcp/internal/mcpcontext"
	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
)

const appName string = "MCP4NEO4J"

// terminateTransactionsOperator is the EXPLAIN plan operator Neo4j emits for
// TERMINATE TRANSACTIONS, including the combined SHOW TRANSACTIONS ... TERMINATE TRANSACTIONS form.
const terminateTransactionsOperator = "TerminateTransactions"

// Neo4jService is the concrete implementation of DatabaseService
type Neo4jService struct {
	driver          neo4j.Driver
	database        string
	transportMode   config.TransportMode // Transport mode (stdio or http)
	neo4jMCPVersion string
}

// NewNeo4jService creates a new Neo4jService instance
func NewNeo4jService(driver neo4j.Driver, database string, transportMode config.TransportMode, neo4jMCPVersion string) (*Neo4jService, error) {
	if driver == nil && transportMode == config.TransportModeStdio {
		return nil, fmt.Errorf("driver cannot be nil for STDIO mode")
	}

	return &Neo4jService{
		driver:          driver,
		database:        database,
		transportMode:   transportMode,
		neo4jMCPVersion: neo4jMCPVersion,
	}, nil
}

// getDriver retrieves the appropriate Neo4j driver based on the transport mode
func (s *Neo4jService) getDriver(ctx context.Context) (neo4j.Driver, error) {
	if s.transportMode == config.TransportModeHTTP {
		val, ok := mcpcontext.GetDriver(ctx)
		if !ok {
			return nil, fmt.Errorf("Neo4j driver not available: X-Neo4j-MCP-URI header is required for database operations in HTTP mode")
		}
		driver, ok := val.(neo4j.Driver)
		if !ok {
			return nil, fmt.Errorf("Neo4j driver not available: unexpected type in context")
		}
		return driver, nil
	}
	return s.driver, nil
}

// buildQueryOptions builds Neo4j query options based on transport mode.
// For HTTP mode: database name must be present in context (set by dbNameMiddleware from URL path).
// Extracts credentials from context and uses impersonation.
// Supports both Bearer token auth (preferred for SSO/OAuth) and Basic Auth (fallback).
// For STDIO mode: uses driver's built-in credentials and configured database.
// The baseOptions parameter allows adding routing-specific options (readers/writers).
// TxMetadata is added to recognize queries coming from Neo4j MCP.
func (s *Neo4jService) buildQueryOptions(ctx context.Context, baseOptions ...neo4j.ExecuteQueryConfigurationOption) ([]neo4j.ExecuteQueryConfigurationOption, error) {
	txMetadata := neo4j.WithTxMetadata(map[string]any{"app": strings.Join([]string{appName, s.neo4jMCPVersion}, "/")})

	queryOptions := []neo4j.ExecuteQueryConfigurationOption{
		neo4j.ExecuteQueryWithTransactionConfig(txMetadata),
	}

	if s.transportMode == config.TransportModeHTTP {
		dbName, ok := mcpcontext.GetDatabaseName(ctx)
		if !ok {
			return nil, fmt.Errorf("database name is required in HTTP mode but was not found in context")
		}
		queryOptions = append(queryOptions, neo4j.ExecuteQueryWithDatabase(dbName))
	} else {
		// STDIO mode: always use configured database
		queryOptions = append(queryOptions, neo4j.ExecuteQueryWithDatabase(s.database))
	}

	// Add any base options (routing, etc.)
	queryOptions = append(queryOptions, baseOptions...)

	// For HTTP mode, extract credentials from context and use impersonation
	if s.transportMode == config.TransportModeHTTP {
		authToken := HTTPAuthToken(ctx)
		if authToken != nil {
			queryOptions = append(queryOptions, neo4j.ExecuteQueryWithAuthToken(*authToken))
		}
	}
	// For STDIO mode, driver's built-in credentials are used automatically (no auth token needed)
	return queryOptions, nil
}

// Collect HTTP Auth token from Context.
func HTTPAuthToken(ctx context.Context) *neo4j.AuthToken {
	if token, hasBearerToken := mcpcontext.GetBearerToken(ctx); hasBearerToken {
		authToken := neo4j.BearerAuth(token)
		return &authToken
	} else if username, password, hasBasicAuth := mcpcontext.GetBasicAuthCredentials(ctx); hasBasicAuth {
		// Fall back to basic auth
		authToken := neo4j.BasicAuth(username, password, "")
		return &authToken
	}
	return nil
}

// redactConnectivityError replaces connectivity errors with ErrConnectionFailed in HTTP mode so network details are only logged.
func (s *Neo4jService) redactConnectivityError(err error) error {
	if s.transportMode == config.TransportModeHTTP && isConnectionFailure(err) {
		return ErrConnectionFailed
	}
	return err
}

// ExecuteReadQuery executes a read-only Cypher query and returns raw records
func (s *Neo4jService) ExecuteReadQuery(ctx context.Context, cypher string, params map[string]any) ([]*neo4j.Record, error) {
	driver, err := s.getDriver(ctx)
	if err != nil {
		return nil, err
	}

	queryOptions, err := s.buildQueryOptions(ctx, neo4j.ExecuteQueryWithReadersRouting())
	if err != nil {
		return nil, err
	}

	res, err := neo4j.ExecuteQuery(ctx, driver, cypher, params, neo4j.EagerResultTransformer, queryOptions...)
	if err != nil {
		wrappedErr := fmt.Errorf("failed to execute read query: %w", err)
		slog.Error("Error in ExecuteReadQuery", ErrorLogAttrs(wrappedErr)...)

		return nil, s.redactConnectivityError(wrappedErr)
	}

	return res.Records, nil
}

// ExecuteWriteQuery executes a write-only Cypher query and returns raw records
func (s *Neo4jService) ExecuteWriteQuery(ctx context.Context, cypher string, params map[string]any) ([]*neo4j.Record, error) {
	driver, err := s.getDriver(ctx)
	if err != nil {
		return nil, err
	}

	queryOptions, err := s.buildQueryOptions(ctx, neo4j.ExecuteQueryWithWritersRouting())
	if err != nil {
		return nil, err
	}

	res, err := neo4j.ExecuteQuery(ctx, driver, cypher, params, neo4j.EagerResultTransformer, queryOptions...)
	if err != nil {
		wrappedErr := fmt.Errorf("failed to execute write query: %w", err)
		slog.Error("Error in ExecuteWriteQuery", ErrorLogAttrs(wrappedErr)...)
		return nil, s.redactConnectivityError(wrappedErr)
	}

	return res.Records, nil
}

// GetQueryType prefixes the provided query with EXPLAIN and returns the query type (e.g. 'r' for read, 'w' for write).
// This allows read-only tools to determine if a query modifies database data.
// Limitation: custom procedures or functions that are incorrectly classified as read-only by Neo4j
// will pass this check. Correct query classification is the responsibility of the procedure/function maintainer.
func (s *Neo4jService) GetQueryType(ctx context.Context, cypher string, params map[string]any) (neo4j.QueryType, error) {
	explainedQuery := strings.Join([]string{"EXPLAIN", cypher}, " ")

	driver, err := s.getDriver(ctx)
	if err != nil {
		return neo4j.QueryTypeUnknown, err
	}

	queryOptions, err := s.buildQueryOptions(ctx)
	if err != nil {
		return neo4j.QueryTypeUnknown, err
	}

	res, err := neo4j.ExecuteQuery(ctx, driver, explainedQuery, params, neo4j.EagerResultTransformer, queryOptions...)
	if err != nil {
		wrappedErr := fmt.Errorf("error during GetQueryType: %w", err)
		slog.Error("Error during GetQueryType", ErrorLogAttrs(wrappedErr)...)
		return neo4j.QueryTypeUnknown, s.redactConnectivityError(wrappedErr)
	}

	if res.Summary == nil {
		err := fmt.Errorf("error during GetQueryType: no summary returned for explained query")
		slog.Error("Error during GetQueryType", "error", err)
		return neo4j.QueryTypeUnknown, err
	}

	return res.Summary.QueryType(), nil

}

// Neo4jRecordsToJSON converts Neo4j records to JSON string
func (s *Neo4jService) Neo4jRecordsToJSON(records []*neo4j.Record) (string, error) {
	results := make([]map[string]any, 0)
	for _, record := range records {
		recordMap := record.AsMap()
		results = append(results, recordMap)
	}

	formattedResponse, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		wrappedErr := fmt.Errorf("failed to format records as JSON: %w", err)
		slog.Error("Error in Neo4jRecordsToJSON", "error", wrappedErr)
		return "", wrappedErr
	}

	return string(formattedResponse), nil
}

// ContainsTerminateTransactions reports whether the EXPLAIN plan of the query contains a TerminateTransactions operator.
func (s *Neo4jService) ContainsTerminateTransactions(ctx context.Context, cypher string, params map[string]any) (bool, error) {
	explainedQuery := strings.Join([]string{"EXPLAIN", cypher}, " ")

	driver, err := s.getDriver(ctx)
	if err != nil {
		return false, err
	}

	queryOptions, err := s.buildQueryOptions(ctx)
	if err != nil {
		return false, err
	}

	res, err := neo4j.ExecuteQuery(ctx, driver, explainedQuery, params, neo4j.EagerResultTransformer, queryOptions...)
	if err != nil {
		wrappedErr := fmt.Errorf("error during ContainsTerminateTransactions: %w", err)
		slog.Error("Error during ContainsTerminateTransactions", ErrorLogAttrs(wrappedErr)...)
		return false, s.redactConnectivityError(wrappedErr)
	}

	if res.Summary == nil || res.Summary.Plan() == nil {
		err := fmt.Errorf("error during ContainsTerminateTransactions: no plan returned for explained query")
		slog.Error("Error during ContainsTerminateTransactions", "error", err)
		return false, err
	}

	return planContainsOperator(res.Summary.Plan(), terminateTransactionsOperator), nil
}

// planContainsOperator reports whether any operator in the plan tree is named operatorName.
func planContainsOperator(plan neo4j.Plan, operatorName string) bool {
	if plan == nil {
		return false
	}

	name, _, _ := strings.Cut(plan.Operator(), "@")
	if strings.EqualFold(name, operatorName) {
		return true
	}

	for _, child := range plan.Children() {
		if planContainsOperator(child, operatorName) {
			return true
		}
	}

	return false
}

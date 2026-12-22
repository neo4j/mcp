// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package cypher

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/neo4j/mcp/internal/tools"
)

// GetSchemaInput holds the optional arguments of the get-schema tool.
type GetSchemaInput struct {
	SampleSize *int32 `json:"sampleSize,omitempty" jsonschema:"Optional number of nodes sampled per label when inferring the schema. Must be a positive integer; values above the cap are capped (the cap is 1000, or the server-configured sample size if that is larger). Defaults to the sample size configured on the server."`
}

func GetSchemaSpec() *mcp.Tool {
	return &mcp.Tool{
		Name: "get-schema",
		Description: `
		Retrieve the schema information from the Neo4j database, including node labels, relationship types, and property keys.
		If the database contains no data, no schema information is returned.`,
		Annotations: &mcp.ToolAnnotations{
			Title:           "Get Neo4j Schema",
			ReadOnlyHint:    true,
			DestructiveHint: tools.BoolPtr(false),
			IdempotentHint:  true,
			OpenWorldHint:   tools.BoolPtr(true),
		},
	}
}

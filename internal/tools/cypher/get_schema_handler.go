// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package cypher

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/neo4j/mcp/internal/database"
	"github.com/neo4j/mcp/internal/tools"
	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
)

const (
	// schemaQuery is the APOC query used to retrieve comprehensive schema information
	schemaQuery = `
        CALL apoc.meta.schema({sample: $sampleSize})
        YIELD value
        UNWIND keys(value) as key
        WITH key, value[key] as value
        RETURN key, value { .properties, .type, .relationships } as value
    `

	// bloomInternalPrefix marks labels and relationship types that Neo4j Bloom uses to store
	// its own metadata (e.g. _Bloom_Perspective_, _Bloom_Scene_, _Bloom_HAS_SCENE_).
	// They are not part of the user's data model, so they are excluded from the schema.
	bloomInternalPrefix = "_Bloom_"

	// MaxSampleSize caps the per-call sampleSize override of the get-schema tool.
	// An explicit request is never capped below the server-configured default (NEO4J_MCP_SCHEMA_SAMPLE_SIZE).
	MaxSampleSize int32 = 1000
)

// GetSchemaHandler returns a handler function for the get_schema tool
func GetSchemaHandler(deps *tools.ToolDependencies, schemaSampleSize int32) mcp.ToolHandlerFor[GetSchemaInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, args GetSchemaInput) (*mcp.CallToolResult, any, error) {
		sampleSize, err := resolveSampleSize(args.SampleSize, schemaSampleSize)
		if err != nil {
			slog.Warn("invalid sampleSize", "error", err)
			return tools.NewToolErrorResult(err.Error()), nil, nil
		}
		return handleGetSchema(ctx, deps, sampleSize)
	}
}

// resolveSampleSize resolves the sample size for the schema query.
// The server-configured fallback and any caller-supplied value must be positive.
// A caller-supplied value is capped at the larger of MaxSampleSize and the fallback.
func resolveSampleSize(requested *int32, fallback int32) (int32, error) {
	if requested == nil {
		if fallback <= 0 {
			return 0, fmt.Errorf("server-configured sample size must be positive, got %d", fallback)
		}
		return fallback, nil
	}
	if *requested <= 0 {
		return 0, fmt.Errorf("sampleSize must be a positive integer, got %d", *requested)
	}
	if upperBound := max(MaxSampleSize, fallback); *requested > upperBound {
		slog.Info("clamping requested sampleSize", "requested", *requested, "effective", upperBound)
		return upperBound, nil
	}
	return *requested, nil
}

// handleGetSchema retrieves Neo4j schema information using APOC
func handleGetSchema(ctx context.Context, deps *tools.ToolDependencies, schemaSampleSize int32) (*mcp.CallToolResult, any, error) {
	if deps.DBService == nil {
		errMessage := "database service is not initialized"
		slog.Error(errMessage)
		return tools.NewToolErrorResult(errMessage), nil, nil
	}

	slog.Info("retrieving schema from the database")

	// Execute the APOC schema query
	records, err := deps.DBService.ExecuteReadQuery(ctx, schemaQuery, map[string]any{
		"sampleSize": schemaSampleSize,
	})
	if err != nil {
		slog.Error("failed to execute schema query", database.ErrorLogAttrs(err)...)
		return tools.NewToolErrorResult(err.Error()), nil, nil
	}

	structuredOutput, err := processCypherSchema(records)
	if err != nil {
		slog.Error("failed to process get-schema Cypher Query", "error", err)
		return tools.NewToolErrorResult(err.Error()), nil, nil
	}
	if len(structuredOutput) == 0 {
		slog.Warn("schema is empty, no data in the database")
		return tools.NewToolTextResult("The get-schema tool executed successfully; however, since the Neo4j instance contains no data, no schema information was returned."), nil, nil
	}
	jsonData, err := json.Marshal(structuredOutput)
	if err != nil {
		slog.Error("failed to serialize structured schema", "error", err)
		return tools.NewToolErrorResult(err.Error()), nil, nil

	}
	return tools.NewToolTextResult(string(jsonData)), nil, nil
}

type SchemaItem struct {
	Key   string       `json:"key"`
	Value SchemaDetail `json:"value"`
}

type SchemaDetail struct {
	Type          string                  `json:"type"`
	Properties    map[string]string       `json:"properties,omitempty"`
	Relationships map[string]Relationship `json:"relationships,omitempty"`
}

type Relationship struct {
	Direction  string            `json:"direction"`
	Labels     []string          `json:"labels"` // List of target node labels
	Properties map[string]string `json:"properties,omitempty"`
}

// processCypherSchema is a func that transforms a list of Neo4j.Record in a JSON tagged struct,
// this allows us to maintain the same APOC query supported by multiple Neo4j versions while returning a tokens aware version of it.
// Properties are optimized to return directly the type and removing unnecessary information:
// From:
//
//	title: {
//	     unique: false,
//	     indexed: false,
//	     type: "STRING",
//	     existence: false
//	   }
//
// To:
// title: String
// Relationship,
// From:
//
//	 relationships:   {
//	    ALWAYS: {
//	      count: 16,
//	      direction: "out",
//	      labels: ["Something"],
//	      properties: {
//				releaseYear: {
//	      		unique: false,
//	      		indexed: false,
//	      		type: "STRING",
//	      		existence: false
//	    		}
//			 }
//	    }
//	  }
//
// To:
// { ALWAYS: { direction: "out", labels: ["ACTED_IN"], properties: { releaseYear: "DATE" } } }
// null values are stripped.
func processCypherSchema(records []*neo4j.Record) ([]SchemaItem, error) {
	simplifiedSchema := make([]SchemaItem, 0, len(records))

	for _, record := range records {
		// Extract "key" (e.g., "Movie", "ACTED_IN")
		keyRaw, ok := record.Get("key")
		if !ok {
			return nil, fmt.Errorf("missing 'key' column in record")
		}
		keyStr, ok := keyRaw.(string)
		if !ok {
			return nil, fmt.Errorf("invalid key returned")
		}
		if strings.HasPrefix(keyStr, bloomInternalPrefix) {
			continue
		}

		// Extract "value" (The map containing properties, type, relationships)
		valRaw, ok := record.Get("value")
		if !ok {
			return nil, fmt.Errorf("missing 'value' column in record")
		}

		// Cast the value to a map
		data, ok := valRaw.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("invalid value returned")
		}

		// Transformation logic.

		//  Extract Type ("node" or "relationship")
		itemType, ok := data["type"].(string)
		if !ok {
			return nil, fmt.Errorf("invalid type returned")
		}

		// Simplify Properties
		// Input:  { "name": { "type": "STRING", "indexed": ... } }
		// Output: { "name": "STRING" }
		cleanProps, ok := simplifyProperties(data["properties"])
		if !ok {
			return nil, fmt.Errorf("invalid properties returned")
		}

		// Simplify Relationships
		// Input:  { "CONNECTION": { "relationship": null, "direction": "out", "properties": {...} } }
		// Output: { "CONNECTION": { "direction": "out", "properties": {"dist": "FLOAT"} } }
		var cleanRels map[string]Relationship

		rawRels, relsExist := data["relationships"]
		// relationship can be nil
		if relsExist && rawRels != nil {
			if relsMap, ok := rawRels.(map[string]interface{}); ok && len(relsMap) > 0 {
				cleanRels = make(map[string]Relationship)
				for relName, rawRelDetails := range relsMap {
					relDetails, ok := rawRelDetails.(map[string]interface{})
					if !ok {
						return nil, fmt.Errorf("invalid relationship returned")
					}
					// Extract Direction
					direction, ok := relDetails["direction"].(string)
					if !ok {
						return nil, fmt.Errorf("invalid direction returned")
					}

					// Extract Target Labels
					var labels []string
					rawLabels, ok := relDetails["labels"].([]interface{})
					if !ok {
						return nil, fmt.Errorf("invalid relationship labels returned")
					}
					for _, l := range rawLabels {
						if lStr, ok := l.(string); ok {
							labels = append(labels, lStr)
						}
					}

					relProps, ok := simplifyProperties(relDetails["properties"])
					if !ok {
						return nil, fmt.Errorf("invalid relationship properties returned")
					}
					cleanRels[relName] = Relationship{
						Direction:  direction,
						Labels:     labels,
						Properties: relProps,
					}

				}
			}
		}

		simplifiedSchema = append(simplifiedSchema, SchemaItem{
			Key: keyStr,
			Value: SchemaDetail{
				Type:          itemType,
				Properties:    cleanProps,
				Relationships: cleanRels,
			},
		})
	}

	return simplifiedSchema, nil
}

// simplifyProperties removes all the not required information such as "existence", "indexed", "unique", and keep the type name.
func simplifyProperties(rawProps interface{}) (map[string]string, bool) {
	cleanProps := make(map[string]string)
	if props, ok := rawProps.(map[string]interface{}); ok {
		for propName, rawPropDetails := range props {
			if propDetails, ok := rawPropDetails.(map[string]interface{}); ok {
				if typeName, ok := propDetails["type"].(string); ok {
					cleanProps[propName] = typeName
				} else {
					return nil, false
				}
			}
		}
	} else {
		return nil, false
	}
	return cleanProps, true
}

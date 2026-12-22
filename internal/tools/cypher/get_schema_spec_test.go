// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package cypher_test

import (
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/neo4j/mcp/internal/tools/cypher"
)

func TestGetSchemaInputSchema(t *testing.T) {
	schema, err := jsonschema.For[cypher.GetSchemaInput](nil)
	if err != nil {
		t.Fatalf("failed to infer schema: %v", err)
	}
	if schema.Type != "object" {
		t.Errorf("expected type object, got %q", schema.Type)
	}
	prop, ok := schema.Properties["sampleSize"]
	if !ok {
		t.Fatal("expected sampleSize property in schema")
	}
	if !strings.Contains(prop.Description, "capped at 1000") {
		t.Errorf("expected description to document the cap, got %q", prop.Description)
	}
}

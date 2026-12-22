// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package cypher_test

import (
	"fmt"
	"slices"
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
	if schema.Properties == nil {
		t.Error("expected non-nil properties (OpenAI compatibility, issue #157)")
	}
	if !slices.Contains(append([]string{prop.Type}, prop.Types...), "integer") {
		t.Errorf("expected sampleSize to be an integer, got type=%q types=%v", prop.Type, prop.Types)
	}
	if !strings.Contains(prop.Description, fmt.Sprintf("capped at %d", cypher.MaxSampleSize)) {
		t.Errorf("expected description to document the cap, got %q", prop.Description)
	}
}

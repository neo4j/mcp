// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package cypher_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/neo4j/mcp/internal/tools"
	"github.com/neo4j/mcp/internal/tools/cypher"
)

// TestGetSchemaListedInputSchema checks the input schema advertised by tools/list for the registered tool.
func TestGetSchemaListedInputSchema(t *testing.T) {
	ctx := context.Background()
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	mcp.AddTool(server, cypher.GetSchemaSpec(), cypher.GetSchemaHandler(&tools.ToolDependencies{}, 100))

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect failed: %v", err)
	}
	defer func() { _ = serverSession.Close() }()
	client := mcp.NewClient(&mcp.Implementation{Name: "client", Version: "0"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect failed: %v", err)
	}
	defer func() { _ = clientSession.Close() }()

	res, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	var raw any
	for _, tool := range res.Tools {
		if tool.Name == "get-schema" {
			raw = tool.InputSchema
		}
	}
	if raw == nil {
		t.Fatal("get-schema not listed")
	}
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal schema: %v", err)
	}
	var schema struct {
		Type       string `json:"type"`
		Properties map[string]struct {
			Type        any    `json:"type"`
			Description string `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}
	if schema.Type != "object" {
		t.Errorf("expected type object, got %q", schema.Type)
	}
	// Non-nil properties are required for OpenAI compatibility (issue #157).
	prop, ok := schema.Properties["sampleSize"]
	if !ok {
		t.Fatalf("expected sampleSize property, got %s", data)
	}
	if !strings.Contains(fmt.Sprint(prop.Type), "integer") {
		t.Errorf("expected sampleSize to be an integer, got type %v", prop.Type)
	}
	if !strings.Contains(prop.Description, fmt.Sprintf("the cap is %d", cypher.MaxSampleSize)) {
		t.Errorf("expected description to document the cap, got %q", prop.Description)
	}
}

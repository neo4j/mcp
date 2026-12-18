// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/neo4j/mcp/internal/tools/gds"
	"github.com/neo4j/mcp/test/integration/helpers"
)

func TestListGdsProcedures(t *testing.T) {
	t.Parallel()

	tc := helpers.NewTestContext(t, dbs.GetDriver())

	listGds := gds.ListGdsProceduresHandler(tc.Deps)
	res := helpers.CallTool(tc, listGds, struct{}{})

	var entries []map[string]any
	tc.ParseJSONResponse(res, &entries)

	nameOf := func(entry map[string]any) string {
		name, _ := entry["name"].(string)
		return name
	}

	t.Run("should return some procedures", func(t *testing.T) {
		// Should have GDS procedures since we enabled the plugin
		if len(entries) == 0 {
			t.Fatal("Expected GDS procedures to be available, but got empty list")
		}
	})
	t.Run("should check the format returned", func(t *testing.T) {
		firstProc := entries[0]
		for _, key := range []string{"name", "description", "signature", "mode"} {
			if _, ok := firstProc[key]; !ok {
				t.Errorf("Expected %q field in procedure", key)
			}
		}
		if _, ok := firstProc["type"]; ok {
			t.Error("Expected legacy 'type' field to be absent")
		}
		if mode, ok := firstProc["mode"].(string); !ok || mode == "" {
			t.Errorf("Expected first row to be a procedure with non-empty string mode, got %v", firstProc["mode"])
		}
	})
	t.Run("all rows are gds.*", func(t *testing.T) {
		for _, entry := range entries {
			name, ok := entry["name"].(string)
			if !ok {
				t.Errorf("Expected name to be string, got %T", entry["name"])
				continue
			}
			if !strings.HasPrefix(name, "gds.") {
				t.Errorf("Expected all names to start with 'gds.', found: %s", name)
			}
		}
	})
	t.Run("includes non-streaming variants and estimates", func(t *testing.T) {
		names := make(map[string]bool, len(entries))
		for _, entry := range entries {
			names[nameOf(entry)] = true
		}
		expectedProcedures := []string{
			"gds.pageRank.stream",
			"gds.pageRank.stats",
			"gds.pageRank.mutate",
			"gds.pageRank.write",
			"gds.graph.project.estimate",
		}
		for _, expected := range expectedProcedures {
			if !names[expected] {
				t.Errorf("Expected %s to be listed", expected)
			}
		}
	})
	t.Run("includes functions with null mode", func(t *testing.T) {
		functions := make(map[string]bool)
		for _, entry := range entries {
			if mode, present := entry["mode"]; present && mode == nil {
				functions[nameOf(entry)] = true
			}
		}
		if len(functions) == 0 {
			t.Fatal("Expected at least one function row with null mode")
		}
		if !functions["gds.version"] && !functions["gds.util.asNode"] {
			t.Errorf("Expected gds.version or gds.util.asNode among functions, got %v", functions)
		}
	})
	t.Run("should check that some of the expected GDS procedures are returned", func(t *testing.T) {
		procNames := make(map[string]bool, len(entries))
		for _, entry := range entries {
			procNames[nameOf(entry)] = true
		}

		expectedProcedures := []string{
			"gds.betweenness.stream",
			"gds.degree.stream",
			"gds.pageRank.stream",
			"gds.eigenvector.stream",
			"gds.shortestPath.dijkstra.stream",
			"gds.graph.project",
			"gds.graph.drop",
		}

		for _, expected := range expectedProcedures {
			if !procNames[expected] {
				t.Errorf("Expected GDS procedure %s to be listed", expected)
			}
		}
	})
}

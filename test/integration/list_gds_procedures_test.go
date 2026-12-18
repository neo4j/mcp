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

	names := make(map[string]bool, len(entries))
	functions := make(map[string]bool)
	for _, entry := range entries {
		if name, ok := entry["name"].(string); ok {
			names[name] = true
			if mode, present := entry["mode"]; present && mode == nil {
				functions[name] = true
			}
		}
	}

	t.Run("should return some procedures and functions", func(t *testing.T) {
		if len(entries) == 0 {
			t.Fatal("Expected GDS procedures to be available, but got empty list")
		}
		if len(functions) == 0 {
			t.Fatal("Expected GDS functions to be available, but got none")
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
	t.Run("includes the curated procedure surface", func(t *testing.T) {
		expectedProcedures := []string{
			"gds.betweenness.stream",
			"gds.degree.stream",
			"gds.pageRank.stream",
			"gds.eigenvector.stream",
			"gds.shortestPath.dijkstra.stream",
			"gds.graph.project",
			"gds.graph.list",
			"gds.graph.drop",
			"gds.graph.exists",
			"gds.graph.sample.rwr",
			"gds.graph.sample.cnarw",
			"gds.model.list",
			"gds.model.exists",
			"gds.model.drop",
			"gds.model.delete",
			"gds.model.load",
			"gds.model.store",
			"gds.model.publish",
			"gds.pipeline.list",
			"gds.pipeline.exists",
			"gds.pipeline.drop",
			"gds.beta.pipeline.nodeClassification.create",
			"gds.beta.pipeline.linkPrediction.create",
			"gds.alpha.pipeline.nodeRegression.create",
			"gds.alpha.pipeline.nodeClassification.addMLP",
			"gds.alpha.pipeline.nodeClassification.configureAutoTuning",
			"gds.alpha.pipeline.linkPrediction.addMLP",
			"gds.alpha.pipeline.linkPrediction.configureAutoTuning",
			"gds.listProgress",
		}
		for _, expected := range expectedProcedures {
			if !names[expected] {
				t.Errorf("Expected GDS procedure %s to be listed", expected)
			}
		}
	})
	t.Run("includes curated functions with null mode", func(t *testing.T) {
		for _, expected := range []string{"gds.graph.project", "gds.util.asNode"} {
			if !functions[expected] {
				t.Errorf("Expected GDS function %s with null mode to be listed", expected)
			}
		}
		allowed := map[string]bool{
			"gds.graph.project":     true,
			"gds.graph.sessionInfo": true,
			"gds.util.asNode":       true,
		}
		for name := range functions {
			if !allowed[name] {
				t.Errorf("Unexpected GDS function %s in listing", name)
			}
		}
	})
	t.Run("excludes non-curated procedures", func(t *testing.T) {
		forbiddenExact := []string{
			"gds.pageRank.stats",
			"gds.pageRank.mutate",
			"gds.pageRank.write",
			"gds.pageRank.estimate",
			"gds.graph.project.estimate",
			"gds.graph.project.cypher",
			"gds.graph.project.cypher.estimate",
			"gds.graph.sample.cnarw.estimate",
			"gds.graph.sample.rwr.estimate",
			"gds.version",
			"gds.list",
			"gds.aura.api.credentials",
		}
		for _, name := range forbiddenExact {
			if names[name] {
				t.Errorf("Expected %s to be excluded from listing", name)
			}
		}
		for name := range names {
			if strings.HasSuffix(name, ".estimate") && !strings.HasPrefix(name, "gds.session.") {
				t.Errorf("Expected no estimate procedures, found: %s", name)
			}
			if strings.HasPrefix(name, "gds.graph.export") {
				t.Errorf("Expected no export procedures, found: %s", name)
			}
			for _, fragment := range []string{"sysInfo", "license", "backup", "restore", "splitRelationships"} {
				if strings.Contains(name, fragment) {
					t.Errorf("Expected no %s procedures, found: %s", fragment, name)
				}
			}
			if !strings.HasPrefix(name, "gds.beta.pipeline.nodeClassification.") &&
				!strings.HasPrefix(name, "gds.beta.pipeline.linkPrediction.") &&
				!strings.HasPrefix(name, "gds.alpha.pipeline.nodeRegression.") {
				for _, suffix := range []string{".stats", ".mutate", ".write"} {
					if strings.HasSuffix(name, suffix) {
						t.Errorf("Expected no %s algorithm procedures, found: %s", suffix, name)
					}
				}
			}
		}
	})
}

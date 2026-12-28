// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

//go:build integration

package integration

import (
	"context"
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
	t.Run("includes curated procedures and pipeline construction", func(t *testing.T) {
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
			"gds.graph.generate",
			"gds.graph.export",
			"gds.graph.export.csv",
			"gds.graph.sample.rwr",
			"gds.graph.sample.cnarw",
			"gds.graph.relationships.drop",
			"gds.graph.relationships.toUndirected",
			"gds.backup",
			"gds.restore",
			"gds.beta.graphSage.train",
			"gds.license.state",
			"gds.debug.sysInfo",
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
			"gds.beta.pipeline.nodeClassification.addNodeProperty",
			"gds.beta.pipeline.linkPrediction.create",
			"gds.beta.pipeline.linkPrediction.addFeature",
			"gds.alpha.pipeline.nodeRegression.create",
			"gds.alpha.pipeline.nodeRegression.addLinearRegression",
			"gds.alpha.pipeline.nodeClassification.addMLP",
			"gds.alpha.pipeline.nodeClassification.configureAutoTuning",
			"gds.alpha.pipeline.linkPrediction.addMLP",
			"gds.alpha.pipeline.linkPrediction.configureAutoTuning",
			"gds.listProgress",
			"gds.triangles",
		}
		for _, expected := range expectedProcedures {
			if !names[expected] {
				t.Errorf("Expected GDS procedure %s to be listed", expected)
			}
		}
		if !names["gds.graph.nodeProperties.drop"] && !names["gds.graph.graphProperty.drop"] {
			t.Error("Expected a node-properties drop procedure to be listed (nodeProperties.drop or graphProperty.drop)")
		}
	})
	t.Run("includes memory procedures when the surface exposes them", func(t *testing.T) {
		records, err := tc.Service.ExecuteReadQuery(
			context.Background(),
			"SHOW PROCEDURES YIELD name, isDeprecated WHERE name IN ['gds.memory.list', 'gds.memory.summary'] AND NOT isDeprecated RETURN name",
			nil,
		)
		if err != nil {
			t.Fatalf("failed to query surface procedures: %v", err)
		}
		for _, record := range records {
			name, ok := record.Values[0].(string)
			if ok && !names[name] {
				t.Errorf("Expected surface procedure %s to be listed", name)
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
	t.Run("excludes deprecated, denied and non-curated procedures", func(t *testing.T) {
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
			"gds.alpha.pipeline.nodeRegression.predict.mutate",
			"gds.beta.pipeline.linkPrediction.predict.mutate",
			"gds.beta.pipeline.nodeClassification.predict.mutate",
			"gds.beta.pipeline.nodeClassification.predict.write",
			"gds.aura.api.credentials",
			"gds.beta.listProgress",
			"gds.graph.deleteRelationships",
		}
		for _, name := range forbiddenExact {
			if names[name] {
				t.Errorf("Expected %s to be excluded from listing", name)
			}
		}
		deprecatedStreamNames := []string{
			"gds.alpha.allShortestPaths.stream",
			"gds.alpha.closeness.harmonic.stream",
			"gds.alpha.conductance.stream",
			"gds.alpha.knn.filtered.stream",
			"gds.alpha.maxkcut.stream",
			"gds.alpha.modularity.stream",
			"gds.alpha.nodeSimilarity.filtered.stream",
			"gds.alpha.scaleProperties.stream",
			"gds.alpha.scc.stream",
			"gds.alpha.sllpa.stream",
			"gds.beta.closeness.stream",
			"gds.beta.graph.relationships.stream",
			"gds.beta.hashgnn.stream",
			"gds.beta.k1coloring.stream",
			"gds.beta.kmeans.stream",
			"gds.beta.leiden.stream",
			"gds.beta.modularityOptimization.stream",
			"gds.beta.node2vec.stream",
			"gds.beta.spanningTree.stream",
			"gds.beta.steinerTree.stream",
		}
		for _, name := range deprecatedStreamNames {
			if names[name] {
				t.Errorf("Expected deprecated procedure %s to be excluded from listing", name)
			}
		}
		for _, denied := range gds.GdsProcNameDenyList {
			if names[denied] {
				t.Errorf("Expected denied procedure %s to be excluded from listing", denied)
			}
		}
		for name := range names {
			for _, suffix := range gds.GdsProcSuffixDenyList {
				if strings.HasSuffix(name, suffix) && name != "gds.session.estimate" {
					t.Errorf("Expected no %s procedures, found: %s", suffix, name)
				}
			}
			for _, prefix := range gds.GdsProcPrefixDenyList {
				if strings.HasPrefix(name, prefix) {
					t.Errorf("Expected no %s procedures, found: %s", prefix, name)
				}
			}
		}
	})
}

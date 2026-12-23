// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package gds

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/neo4j/mcp/internal/tools"
)

func ListGDSProceduresSpec() *mcp.Tool {
	return &mcp.Tool{
		Name: "list-gds-procedures",
		Description: "Use this tool to discover which graph data science (GDS) procedures and functions are available in the current Neo4j environment. " +
			"It returns a curated subset of the GDS surface — the procedures and functions for sessions, graph and model catalogs, pipelines, algorithm streaming, ML training, and job progress — describing each one: what it does, how to call it, the inputs it needs, and what kind of results it produces. " +
			"Do this before any reasoning, query generation, or analysis so you know what capabilities exist. " +
			"GDS helps you with centrality, community detection, similarity, path finding, and identifying dependencies between nodes. " +
			"Not being listed does not mean a procedure is unavailable: every algorithm also has .stats, .mutate and .write modes that are not included here; see https://neo4j.com/docs/graph-data-science/current/common-usage/running-algos/ for all execution modes and the full surface. " +
			"Each procedure reports its execution mode: use read-cypher for procedures with mode READ, and write-cypher for every other mode (WRITE, SCHEMA, DBMS, ADMIN, DEFAULT). " +
			"Functions can be used in any Cypher expression with either tool. " +
			"Use .mutate when chaining multiple algorithms: it writes results into the session or in-memory graph so the next algorithm can build on them (for example, run PageRank with mutate, then a node embedding algorithm). " +
			"Use .stream to read results directly, .write to persist them to the database, and .stats only when a statistical summary is needed; use gds.listProgress to inspect running jobs. " +
			"When GDS session procedures are available (gds.session.*), plan the work in this order: estimate memory with gds.session.estimate, create a session with gds.session.getOrCreate using the recommended size, project the graph, run all related algorithms in that one session (sessions bill per minute with a 10-minute minimum), write results back, then delete the session with gds.session.delete to free resources. " +
			"An empty response indicates that GDS is not installed and the user should be told to install it. " +
			"Remember to use unique names for graph data science projections to avoid collisions and to drop them afterwards to save memory. " +
			"You must always tell the user the procedure or function you will use.",
		Annotations: &mcp.ToolAnnotations{
			Title:           "List available Neo4j GDS procedures",
			ReadOnlyHint:    true,
			DestructiveHint: tools.BoolPtr(false),
			IdempotentHint:  true,
			OpenWorldHint:   tools.BoolPtr(true),
		},
		// Set explicitly rather than left nil otherwise "properties" is omitted entirely
		// which breaks OpenAI API compatibility (see issue #157).
		InputSchema: &jsonschema.Schema{
			Type:       "object",
			Properties: map[string]*jsonschema.Schema{},
		},
	}
}

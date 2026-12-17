# PRD: GDS Availability Check at `tools/list` Time

## Overview

The `list-gds-procedures` tool is advertised to MCP clients whenever it is enabled (by default, or
explicitly), regardless of whether the connected Neo4j instance actually has the Graph Data Science (GDS)
plugin installed. Today, `Neo4jMCPServer.verifyRequirements` (`internal/server/server.go`) checks GDS
availability once, during the `initialize` handshake (`onRequestInitialization` hook), but on failure it
only `slog.Info`s a warning and takes no further action — it never removes `list-gds-procedures` from the
tool set built at startup by `registerTools()` / `getTools()` (`internal/server/tools_register.go`). The
result: clients see `list-gds-procedures` in `tools/list` and only discover it's unusable when
`tools/call` fails against `gds.list()` inside `handleListGdsProcedures`
(`internal/tools/gds/list_gds_procedures_handler.go`).

This feature moves the GDS-availability check to `tools/list` time — the point where the mismatch between
"advertised" and "actually usable" is created — so clients get an accurate tool list (or a clear error)
instead of a late, confusing execution failure.

## Goals

- Ensure `tools/list` responses accurately reflect whether `list-gds-procedures` is actually usable
  against the connected Neo4j instance.
- Only pay the cost of a GDS-availability check when `list-gds-procedures` would otherwise be included in
  the response (explicitly requested or enabled by default) — never when it's excluded by existing
  filters.
- Give operators/clients who **explicitly** ask for `list-gds-procedures` (via `Config.Tools` /
  `NEO4J_MCP_TOOLS` / `--tools`, or the per-request `X-Neo4j-MCP-Tools` header) a loud, actionable failure
  when GDS is unavailable, rather than a silently omitted tool or a late `tools/call` error.
- Give operators who get `list-gds-procedures` only through the **default** tool set a clean `tools/list`
  response (tool silently omitted) when GDS is unavailable, since they never asked for it by name.
- Work identically across both transport modes, including HTTP's per-request/multi-tenant Neo4j targeting
  (`HeaderURIResolver` + `database.PerRequestDriverRegistry`), where a single process-wide "GDS installed"
  flag would be wrong across requests aimed at different Neo4j instances.

## Non-Goals

- Changing the hard-requirement checks in `verifyRequirements` (connectivity, APOC/`apoc.meta.schema`) —
  those continue to fail `initialize` outright, unchanged.
- Changing `tools/call` execution-time behavior of `list-gds-procedures` itself — it still calls
  `gds.list()` and returns a `ToolResultError` on failure; this PRD only fixes the discovery-time
  mismatch, not the execution path.
- Adding caching/TTL for the GDS-availability check across repeated `tools/list` calls. Each call
  re-checks fresh, consistent with the current no-cache design of `verifyRequirements`.
- Porting this fix to the `migrate-to-go-sdk` branch, which reimplements this same server on
  `github.com/modelcontextprotocol/go-sdk` and has the identical bug (its `verifyRequirements` /
  `toolsListMiddleware` in `internal/server/server.go` has the same "log and continue" gap). Tracked as a
  follow-up (see Open Questions).
- Any change to how GDS-related analytics events (`emitGDSEventsIfNeeded`) are emitted.

## Requirements

### Functional Requirements

- REQ-F-001: Extract the GDS-availability probe currently inlined in `verifyRequirements` (the
  `RETURN gds.version()` query and its interpretation) into a small, reusable function that can be called
  independently of the `initialize` handshake, using the same `ctx`-scoped `s.dbService.ExecuteReadQuery`
  call so it resolves the correct per-request Neo4j driver in HTTP mode (via `mcpcontext`/
  `neo4jDriverMiddleware`) and the fixed driver in stdio mode.
- REQ-F-002: In the `server.WithToolFilter` callback registered in `NewNeo4jMCPServer`
  (`internal/server/server.go`) — the hook that already runs on every `tools/list` request — determine
  whether `list-gds-procedures` would be included in the response for this request, using the existing
  `isToolEnabled(ctx, "list-gds-procedures")` logic (per-request header takes precedence, else falls back
  to `Config.Tools`).
- REQ-F-003: Only invoke the GDS-availability probe (REQ-F-001) when REQ-F-002 determines
  `list-gds-procedures` would otherwise be included. When it would already be excluded (e.g., a
  per-request `X-Neo4j-MCP-Tools` header that omits it), skip the probe entirely — no extra Neo4j
  round-trip.
- REQ-F-004: Add a way to distinguish, at the `Config` level, whether `Config.Tools` was **explicitly set**
  by the operator (non-empty `NEO4J_MCP_TOOLS` env var or `--tools` CLI flag) versus **defaulted** to
  `config.AvailableTools`. Today `LoadConfig` (`internal/config/config.go`) collapses both cases into the
  same `cfg.Tools` slice, so there is no way to tell "operator typed all four tool names" apart from
  "operator set nothing and got the default." Expose this as e.g. a `Config.ToolsExplicitlySet bool` field.
- REQ-F-005: Define "explicitly requested" (for the purpose of this feature) as either: (a) the
  per-request `X-Neo4j-MCP-Tools` header names `list-gds-procedures` (`mcpcontext.GetTools(ctx)` is
  non-nil and contains it), or (b) no per-request header is present and `Config.ToolsExplicitlySet` is
  true and `Config.Tools` contains `list-gds-procedures`. Any other case in which the tool would be
  included (i.e., `Config.ToolsExplicitlySet` is false, meaning it's present only via the default) counts
  as "enabled by default."
- REQ-F-006: When `list-gds-procedures` would be included **and is "explicitly requested"** (REQ-F-005)
  **and** the GDS-availability probe fails, the `tools/list` call fails with a clear, actionable error
  (naming the missing GDS plugin), instead of returning a tool list.
- REQ-F-007: When `list-gds-procedures` would be included **only via default enablement** and the
  GDS-availability probe fails, silently omit it from the `tools/list` response (no error) — the rest of
  the tool list is returned normally. This mirrors the existing omission behavior already used for
  read-only/tools-header filtering in the same `WithToolFilter` callback.
- REQ-F-008: Decide whether the now-redundant GDS probe inside `verifyRequirements`'s `initialize` path is
  removed (tools/list becomes the single source of truth) or retained purely for startup diagnostic
  logging with no gating effect. See Open Questions.

### Non-Functional Requirements

- REQ-NF-001: The added GDS-availability probe must add no more than one lightweight Cypher query per
  `tools/list` call, and zero additional queries when `list-gds-procedures` would not be returned anyway
  (REQ-F-003).
- REQ-NF-002: Behavior must be identical in stdio and HTTP transport modes, and in HTTP mode must reflect
  the Neo4j target of the *current* request (not a stale, process-wide flag computed once at `initialize`
  and reused across requests targeting different databases).
- REQ-NF-003: The error message returned per REQ-F-006 should be consistent in tone/wording with the
  existing execution-time error in `handleListGdsProcedures` ("Ensure that the Graph Data Science (GDS)
  library is installed and properly configured in your Neo4j database").

## Technical Considerations

- **Injection point**: `server.WithToolFilter(...)` in `NewNeo4jMCPServer` (`internal/server/server.go`)
  already runs per `tools/list` request and already has access to `ctx` (for `mcpcontext.GetTools` /
  `GetReadOnly`) — it's the natural place to add the gating logic. It does not currently have access to
  `s.dbService`, but since it's defined inline as a closure inside `NewNeo4jMCPServer`, it can close over
  `neo4jServer.dbService` directly, or the filter can be converted to a method on `*Neo4jMCPServer` for
  testability (consistent with how `isToolEnabled` is already a method).
- **Multi-tenancy correctness**: `database.Neo4jService.getDriver(ctx)` already resolves the correct
  per-request driver via `mcpcontext.GetDriver(ctx)` in HTTP mode (set by `neo4jDriverMiddleware`) and the
  fixed driver in stdio mode. As long as the extracted GDS probe (REQ-F-001) is called with the
  `tools/list` request's own `ctx` — the same pattern `verifyRequirements` already uses — no new
  multi-tenancy plumbing is needed; this "just works" because the check is naturally per-request rather
  than cached.
- **Config explicitness tracking (REQ-F-004)**: The cleanest approach is likely to change
  `LoadConfig` to check `toolsEnv != ""` (or the CLI override) before defaulting, and store that boolean
  on `Config` alongside `Tools`, mirroring how other defaulted fields are handled elsewhere in
  `config.go`. This is a small, self-contained change to `internal/config/config.go` and its tests.
  `mcpcontext.GetTools(ctx)` already gives an unambiguous per-request signal — REQ-F-004/005 are only
  needed to disambiguate the server-config-level case.
- **Duplicate check at `initialize`**: Once `tools/list` is authoritative, the existing GDS probe inside
  `verifyRequirements` becomes either redundant (if removed) or a second, non-gating Neo4j round-trip per
  connection handshake (if kept for logging only). See Open Questions.
- **Two branches, one bug**: This exact bug (registration/advertisement is blind to GDS availability;
  `verifyRequirements` only logs) exists identically in `2.x` (mark3labs/mcp-go, `WithToolFilter` +
  `WithToolHandlerMiddleware`) and in `migrate-to-go-sdk` (go-sdk, `AddReceivingMiddleware` +
  `toolsListMiddleware`). This PRD scopes the fix to `2.x`'s architecture; the equivalent change on
  `migrate-to-go-sdk` would land in `toolsListMiddleware` (`internal/server/server.go` on that branch)
  instead of `WithToolFilter`, using the same `isToolEnabled` helper that already exists there too.

## Acceptance Criteria

- [ ] `tools/list` omits `list-gds-procedures` (no error, rest of the list intact) when GDS is unavailable
      and `list-gds-procedures` is present only via the default `Config.Tools` value.
- [ ] `tools/list` fails with a clear, actionable error when GDS is unavailable and
      `list-gds-procedures` is explicitly named in `NEO4J_MCP_TOOLS` / `--tools`.
- [ ] `tools/list` fails with a clear, actionable error when GDS is unavailable and
      `list-gds-procedures` is explicitly named in the per-request `X-Neo4j-MCP-Tools` header, even when
      the operator's `Config.Tools` does not explicitly name it.
- [ ] `tools/list` performs no GDS-availability query when `list-gds-procedures` is excluded by the
      effective tools filter regardless of GDS availability (e.g., a per-request header naming other
      tools only).
- [ ] `tools/list` returns `list-gds-procedures` normally, with no extra latency beyond the one
      availability probe, when GDS is available.
- [ ] Behavior is covered by tests in both stdio and HTTP transport modes, including an HTTP case where
      the per-request Neo4j target (via `X-Neo4j-MCP-URI`/driver headers) differs from a prior request's
      target and the GDS check reflects the *current* request's target.
- [ ] `Config.Tools` explicit-vs-default tracking (REQ-F-004) is covered by `internal/config` unit tests.
- [ ] `tools/call` execution-time behavior of `list-gds-procedures` (`handleListGdsProcedures`) is
      unchanged and still covered by its existing tests.

## Out of Scope

- Backporting/forward-porting this fix to `migrate-to-go-sdk`.
- Any caching layer for GDS-availability results across requests.
- Changes to the APOC or connectivity checks in `verifyRequirements`.
- UI/CLI documentation updates beyond the new error message text.

## Open Questions

- Should the GDS probe inside `verifyRequirements`'s `initialize` path be removed now that `tools/list` is
  authoritative, or retained purely as non-gating startup diagnostic logging (REQ-F-008)?
- Should this fix be applied to `migrate-to-go-sdk` as a follow-up PRD/task, given it has the identical
  bug on a different SDK?
- Exact error message text for REQ-F-006 — should it be word-for-word identical to
  `handleListGdsProcedures`'s existing execution-time error, or tailored for the discovery-time context
  (e.g., naming which configuration source explicitly requested the tool)?

# PRD: Honour Inbound `X-Request-Id` in HTTP Mode

## Overview

In HTTP mode the server ignores any `X-Request-Id` a caller sends and generates its own UUID for every request.
Callers (Aura proxy, ingress, direct clients) therefore can't match their logs to the MCP server's logs.

- Where it happens today: `observabilityMiddleware` in `internal/server/middleware.go` calls
  `mcpcontext.WithRequestID(r.Context(), uuid.NewString())` unconditionally.
- Why the fix is small: `logger.AppendRequestInfo` (`internal/logger`) already reads the ID from the context and
  logs it as `request_id` on every request-scoped log line. Only the source of the ID changes.
- Base branch: `2.x`. `main` has no request ID handling at all, so a PR against `main` has nothing to change.
- Source of this PRD: `.plans/correlation-id.md`. It was checked against the code and expanded with decisions made
  during planning.

## Goals

- Use the inbound `X-Request-Id` as the `request_id` on every log line for that request.
- Fall back to a generated UUID when the header is missing or empty, so `request_id` is always set.
- Keep the existing `request_id` log field name so existing log searches keep working.

## Non-Goals

- Echoing the ID back in a response header. Decided: log only. Revisit as a follow-up.
- Honouring any header other than `X-Request-Id` (no `X-Correlation-Id` fallback).
- A new config flag, env var or CLI option. Honouring the header needs no switch.
- A second log field such as `client_request_id`.
- Validating or sanitising the inbound value (length or character checks). Decided: use it as sent.
- Request IDs for stdio mode. There is no HTTP request there, so nothing changes.
- Changing `/healthz`. It is routed before `chainMiddleware`, so it never had a request ID.
- Aura-side changes (proxy header forwarding, pin bump, docs). Listed under Out of Scope.

## Requirements

### Functional Requirements

- REQ-F-001: `observabilityMiddleware` reads the `X-Request-Id` request header and, if it is non-empty, stores it
  as sent with `mcpcontext.WithRequestID` instead of a generated UUID.
- REQ-F-002: A missing or empty header gets a generated UUID (`uuid.NewString()`).
- REQ-F-003: If the request has several `X-Request-Id` headers, use the first one (`Header.Get` behaviour).
- REQ-F-004: The existing `request_id` log field is reused. No new field is added.
- REQ-F-005: The ID is chosen once, in `observabilityMiddleware`, so every later log line for the request
  (`rejectRequest`, auth, tool calls, "request completed") carries the same value.
- REQ-F-006: The selection lives in a small helper (`requestIDFromHeader(r *http.Request) string`) so it can be
  unit tested without the middleware chain.

### Non-Functional Requirements

- REQ-NF-001: No new dependency. The standard library and the already-imported `uuid` package are enough.
- REQ-NF-002: The change does not alter response bodies, status codes or response headers.
- REQ-NF-003: Behaviour is identical for every route that goes through `chainMiddleware`, because
  `observabilityMiddleware` is the outermost handler.
- REQ-NF-004: Follows `CONTRIBUTING.md`: tests run with `go test ./... -cover`, and a changie fragment is added.

## Technical Considerations

- **Where the code goes**
  - `internal/server/middleware.go`: change line 84 in `observabilityMiddleware` to call the new helper.
  - Helper placement: `internal/server/middleware_helpers.go`, next to the other request helpers
    (`authTypeFromRequest`, `toolsFilterFromRequest`, `rejectRequest`).
  - Header name: add `RequestIDHeader = "X-Request-Id"` to `internal/server/headers.go`. That file holds the other
    header constants and says tests should reference them instead of repeating wire values.
- **Sketch** (illustrative, not final)

  ```go
  func requestIDFromHeader(r *http.Request) string {
      if id := r.Header.Get(RequestIDHeader); id != "" {
          return id
      }
      return uuid.NewString()
  }
  ```

- **The value is used as sent.** There is no length or character check, so whatever the client puts in
  `X-Request-Id` ends up in `request_id` on every log line for that request.
  - Size is bounded only by Go's HTTP server header limit (default `http.DefaultMaxHeaderBytes`, 1 MB, and this
    repo doesn't set `MaxHeaderBytes`). A client can still send a very long ID.
  - Control characters such as newlines should be refused by Go's HTTP server before the handler runs. Verify this
    with a test rather than assuming it.
  - slog escapes values in both JSON and text output, so log lines can't be forged by a value containing quotes.
  - Risk accepted by this design: oversized or odd IDs are logged as-is, and a caller can set `request_id` to
    anything, including another request's ID.
- **Why reuse `request_id`.** It is the name existing searches use, and it matches how other services treat the
  header. A second field would force everyone to search two names.
- **Uniqueness is not guaranteed.** A client can send the same ID on many requests. `request_id` becomes
  "caller's correlation ID" and not "unique per request". This is expected for correlation, but note it in the
  docs so nobody uses it as a unique key.
- **CORS.** No change, because nothing is echoed back. If a browser client wants to send `X-Request-Id`, it must
  be in `Access-Control-Allow-Headers`. `corsMiddleware` builds that list from `Content-Type`, `Authorization` and the
  `X-Neo4j-MCP-*` headers, and does not include `X-Request-Id`. Decide whether to add it (see Open Questions).
- **Existing tests.** `TestObservabilityMiddleware` in `internal/server/middleware_test.go` only checks status and
  body, so it won't catch a regression in ID handling. It needs a handler that reads `mcpcontext.GetRequestID`.
- **Docs.** The repo's README links to the external docs site for configuration and has no page on logging fields.
  Add a short note to `README.md`. The full docs live outside this repo.

## Acceptance Criteria

- [ ] A request with `X-Request-Id: abc-123` produces log lines with `request_id=abc-123`, including the
      "request completed" line.
- [ ] A request with no header gets a UUID `request_id`.
- [ ] A request with an empty header gets a UUID `request_id`.
- [ ] A request with a long header (for example 500 characters) is used as sent, with no truncation.
- [ ] With two `X-Request-Id` headers, the first is used.
- [ ] Rejected requests (401, 400, 404) log the same `request_id` as the one on the context, so `rejectRequest`
      lines are searchable by the caller's ID.
- [ ] Response status, body and headers are unchanged for all of the above.
- [ ] `TestObservabilityMiddleware` is extended to assert the context ID, and unit tests cover `requestIDFromHeader`
      and the helper.
- [ ] `go test ./... -cover` passes.
- [ ] A changie fragment is added under `.changes/unreleased/`.
- [ ] `README.md` has a short note on the header and the `request_id` field.

## Test Plan

- **Unit: `requestIDFromHeader`** (table test)
  - a short ID is returned unchanged
  - an ID with punctuation (`.` `_` `:` `-` `/`) is returned unchanged
  - a 500-character ID is returned unchanged
  - missing header returns a UUID
  - empty header returns a UUID
  - with two header values, the first is returned
  - generated values parse as UUIDs (`uuid.Parse`)
- **Middleware: `observabilityMiddleware`**
  - handler under test records `mcpcontext.GetRequestID(r.Context())`
  - inbound ID reaches the handler
  - two requests without a header get two different IDs
  - two requests with the same header get the same ID
  - response is unchanged (status, body)
- **Logging**
  - capture `slog` output with a test handler and assert `request_id` on the "request completed" line
  - assert an ID containing quotes is logged intact and does not break the line (JSON handler)
- **Through the full chain** (`chainMiddleware`)
  - one request that is rejected with 401 and carries `X-Request-Id`; assert the rejection log line has that ID

## Out of Scope

- Echoing the ID in a response header (and the matching CORS expose-headers change).
- Honouring `X-Correlation-Id` or any other header.
- A config flag for the header name or for turning the behaviour off.
- Request IDs in stdio mode.
- Changes to `/healthz` logging.
- Aura follow-ups, tracked in the Aura repo after this ships in a release:
  - Bump `NEO4J_DB_MCP_SERVER_VERSION` in `components/neo4j-db-mcp-server/devenv` (Renovate normally does it).
  - Set the header on the proxy's outbound request in `forward()` when the inbound header is missing, so every
    hop shares one ID. Today the proxy generates a UUID for its own logs and ingress but does not send it to the
    MCP server.
  - Update `docs/mcp-server-observability.md` and the proxy docs so the backend row says the ID is now honoured.
  - Verify in devvivien: call port 9999 with a known ID and confirm the container's `request_id` matches.

## Release

- Changie fragment: `changie new`, kind **Minor** (new behaviour, no breaking change). Maintainers make the final
  call on the kind.
- Suggested wording:
  - "In HTTP mode the server now uses the inbound `X-Request-Id` header as `request_id` in its logs. A missing or
    empty header falls back to a generated UUID."
- Checks before opening the PR: `go test ./... -cover`, the lint task from `CONTRIBUTING.md`, and `gofmt -l .`.

## Open Questions

- **No validation.** The plan originally capped IDs at 128 characters from a safe character set. Confirm that
  logging whatever a direct caller sends is acceptable, given that `request_id` is the field Aura searches on and a
  caller can reuse another request's ID. If this changes, a length cap is the cheapest first step.
- **CORS allow-list.** Should `X-Request-Id` be added to `Access-Control-Allow-Headers` so browser clients can send
  it, even though it isn't echoed back? Not needed for server-to-server callers.
- **Uniqueness.** Is it acceptable that `request_id` may repeat across requests when callers reuse an ID?
  Nothing in this repo uses it as a unique key today (only logging reads it), but confirm that no downstream
  Aura log pipeline assumes uniqueness.
- **Which branch gets the PR.** The plan says target `2.x`, and `2.x` is the branch currently checked out here.
  Confirm no backport to a 1.x line is wanted. `main` has no request ID code, so a backport would be a larger change.

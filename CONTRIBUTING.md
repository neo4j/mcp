# Contributing to Neo4j MCP

Thank you for your interest in contributing to the Neo4j MCP server! This document provides guidelines and information for contributors.

If you're an external contributor you must sign the [https://neo4j.com/developer/contributing-code/#sign-cla](https://neo4j.com/developer/contributing-code/#sign-cla)

## Code of conduct

Please read and follow these guidelines to ensure a welcoming environment for everyone.

## Install dependencies

```bash
# Install Go dependencies
go mod download

# Install mock generator (only if you will change interfaces, as the generated mocks depend on the interface definitions)
go install go.uber.org/mock/mockgen@latest
export PATH="$PATH:$(go env GOPATH)/bin"
```


## Build, test and Run

```bash
# Tests (coverage)
go test ./... -cover

# Verbose / single package
go test ./internal/tools -v

# Build binary
go build -C cmd/neo4j-mcp -o ../../bin/

# Run from source
go run ./cmd/neo4j-mcp

# Optional: install (should be run from repo root)
go install -C cmd/neo4j-mcp
```

## User-facing configuration naming (environment variables and CLI args)

When adding a user-facing configuration setting:

- Prefix environment variables with `NEO4J_MCP_` and use uppercase snake case, for example `NEO4J_MCP_SCHEMA_SAMPLE_SIZE`.
- Keep CLI flags short and use kebab case. Avoid redundant `neo4j-` or `mcp-` prefixes because the executable already provides that scope, for example `--schema-sample-size`.
- Keep the environment variable and CLI flag names aligned, and update their help text, tests, examples, and changelog together.

Note:
These conventions apply only to environment variables and CLI flags exposed as supported configuration for users of the Neo4j MCP server. Do not add the `MCP` scope to variables consumed by internal development, test, build, or CI helpers, because those variables configure the helper rather than the MCP server. 
Internal tooling may intentionally use organization-wide names such as `NEO4J_URI`, `NEO4J_USERNAME`, and `NEO4J_PASSWORD` for the Neo4j instance used in CI, alongside controls such as `NEO4J_IMAGE` and `USE_CONTAINER`. The unscoped connection variables are deprecated only when consumed as user-facing MCP server configuration.

## Mocks

We rely on interface-based dependency injection plus generated mocks (gomock) so tests run without a live Neo4j instance.

Regenerate mocks ONLY after changing interfaces (e.g. `internal/database/interfaces.go`):

```bash
cd internal/database && go generate
```

Minimal gomock example:

```go
func TestMyFunction(t *testing.T) {
    ctrl := gomock.NewController(t)
    defer ctrl.Finish()

    mockDB := mocks.NewMockDatabaseService(ctrl)
    mockDB.EXPECT().
        ExecuteReadQuery(gomock.Any(), "MATCH (n) RETURN n", gomock.Nil(), "neo4j").
        Return([]*neo4j.Record{}, nil)

    // Use mockDB in your test ...
}
```

See `internal/tools/cypher/get_schema_handler_test.go` for a fuller pattern.

## Testing using the @modelcontextprotocol/inspector:

The Neo4j MCP capabilities can be tested using the `@modelcontextprotocol/inspector`:

```bash
npx @modelcontextprotocol/inspector go run ./cmd/neo4j-mcp
```

## Testing HTTP mode

### Unit tests

HTTP mode has comprehensive unit tests:

```bash
# Test middleware (CORS, Basic Auth, logging)
go test ./internal/server -v -run ".*Middleware.*"

# Test HTTP server configuration
go test ./internal/server -v -run ".*HTTP.*"

# Test database service with transport modes
go test ./internal/database -v

# Run all tests with coverage
go test ./... -cover
```

## TLS/HTTPS configuration

This guide covers TLS/HTTPS configuration for contributors who are manually testing the Neo4j MCP server during development. It uses self-signed certificates which are not suitable for production deployments.

### Important certificate requirements

#### Certificate authority

**Self-Signed Certificates**: Self-signed certificates do not work out of the box with many MCP clients (e.g., VSCode Copilot, Claude Desktop). These clients require certificates signed by a trusted Certificate Authority (CA).

**Note**: Automated tests generate certificates dynamically.

**Security**: `.pem` files are in `.gitignore` and should never be committed.

### Quickstart

#### Generate a self-signed certificate

**Note**: The CN (Common Name) should match the hostname you'll use to connect.
For localhost testing, use `CN=localhost`. For a specific domain, use `CN=your-domain.com`.

```bash
# For localhost testing
openssl req -x509 -newkey rsa:4096 \
  -keyout key.pem \
  -out cert.pem \
  -days 365 -nodes \
  -subj "/CN=localhost"

# For a specific domain (with SANs for proper verification)
openssl req -x509 -newkey rsa:4096 \
  -keyout key.pem \
  -out cert.pem \
  -days 365 -nodes \
  -subj "/CN=your-domain.com" \
  -addext "subjectAltName=DNS:your-domain.com,DNS:www.your-domain.com"
```

#### Start the server with TLS

```bash
# Default port 443 when TLS is enabled
./bin/neo4j-mcp \
  --http-allowed-uris localhost:7687 \
  --transport-mode http \
  --http-tls-enabled true \
  --http-tls-cert-file cert.pem \
  --http-tls-key-file key.pem

# Or specify a custom port like 8443
./bin/neo4j-mcp \
  --http-allowed-uris localhost:7687 \
  --transport-mode http \
  --http-port 8443 \
  --http-tls-enabled true \
  --http-tls-cert-file cert.pem \
  --http-tls-key-file key.pem
```

#### Test the server

Use the test commands below to verify TLS setup and MCP functionality.

### Test commands

#### Basic tests

```bash
# Test root path (should return 404 - server only handles /db/{name}/mcp)
curl -k https://127.0.0.1:8443/

# Test endpoint without authentication (should return 401)
curl -k -X POST https://127.0.0.1:8443/db/neo4j/mcp

# Show TLS handshake details
curl -k -v https://127.0.0.1:8443/ 2>&1 | grep -E "SSL|TLS"

# Test certificate verification (should fail with self-signed cert)
curl -u neo4j:password https://127.0.0.1:8443/
```

#### MCP protocol tests

```bash
# Initialize MCP session
curl -k -u neo4j:password \
  -H "X-Neo4j-MCP-URI: bolt://localhost:7687" \
  -H "Content-Type: application/json" \
  -d '{
    "jsonrpc": "2.0",
    "method": "initialize",
    "params": {
      "protocolVersion": "2024-11-05",
      "capabilities": {},
      "clientInfo": {"name": "test", "version": "1.0"}
    },
    "id": 1
  }' \
  https://127.0.0.1:8443/db/neo4j/mcp

# List available tools
curl -k -u neo4j:password \
  -H "X-Neo4j-MCP-URI: bolt://localhost:7687" \
  -H "Content-Type: application/json" \
  -d '{
    "jsonrpc": "2.0",
    "method": "tools/list",
    "id": 1
  }' \
  https://127.0.0.1:8443/db/neo4j/mcp

# Call get-schema tool
curl -k -u neo4j:password \
  -H "X-Neo4j-MCP-URI: bolt://localhost:7687" \
  -H "Content-Type: application/json" \
  -d '{
    "jsonrpc": "2.0",
    "method": "tools/call",
    "params": {
      "name": "get-schema"
    },
    "id": 1
  }' \
  https://127.0.0.1:8443/db/neo4j/mcp
```

#### TLS verification

```bash
# Check TLS certificate details
openssl s_client -connect 127.0.0.1:8443 -showcerts </dev/null 2>/dev/null | openssl x509 -text -noout

# Verify TLS 1.3 support
openssl s_client -connect 127.0.0.1:8443 -tls1_3 </dev/null 2>/dev/null | grep "Protocol"

# Check cipher suites
openssl s_client -connect 127.0.0.1:8443 </dev/null 2>/dev/null | grep "Cipher"
```

### Notes

- **`-k` flag**: Skips certificate verification (needed for self-signed certificates)
- **Basic Auth**: All requests require `-u username:password`
- **Content-Type**: MCP requests need `Content-Type: application/json` header
- **Port**: Default port is 443 when TLS is enabled, 80 when TLS is disabled (configurable via `--http-port` or `NEO4J_MCP_HTTP_PORT`)

## MCP error handling

MCP error handling follows a specific pattern that differs from standard Go error handling. According to the [MCP specification](https://modelcontextprotocol.io/specification/2025-06-18/server/tools#error-handling), tool handlers should communicate errors through the tool result structure rather than returning Go errors directly.

### When to use MCP tool result errors vs direct Go errors:

- **Use MCP tool result errors** (`NewToolResultError`) for:

  - Business logic errors (invalid input, database constraints, etc.)
  - Operational errors that the client should handle gracefully
  - Any error that represents a meaningful response to the client

- **Return Go errors directly** for:
  - System-level failures (out of memory, network failures)
  - Programming errors that indicate bugs in the server implementation
  - Cases where the server cannot continue processing

### Recommended MCP Tool Handler error handling pattern:

When implementing MCP tool handlers, use the `tools.NewToolErrorResult`/`tools.NewToolTextResult` helpers
(defined in `internal/tools/util.go`) for cleaner error handling:

```go
func MyToolHandler(deps *ToolDependencies) mcp.ToolHandlerFor[MyToolInput, any] {
    return func(ctx context.Context, req *mcp.CallToolRequest, args MyToolInput) (*mcp.CallToolResult, any, error) {
        // args is already parsed and validated against MyToolInput's json/jsonschema
        // tags by the SDK before the handler runs — no manual binding step needed.

        // Business logic validation
        if args.SomeField == "" {
            return tools.NewToolErrorResult("SomeField is required"), nil, nil
        }

        // Execute operation
        result, err := someOperation(ctx, args)
        if err != nil {
            // Use MCP error for business/operational errors
            return tools.NewToolErrorResult("Operation failed"), nil, nil
        }

        // Success case
        return tools.NewToolTextResult(result), nil, nil
    }
}
```

**Note:** Always return `nil, nil` as the second and third parameters when using `NewToolErrorResult`/`NewToolTextResult`,
as the error information is embedded within the `CallToolResult` structure and none of our tools produce structured output.

## Adding new MCP tools

1. **Define tool specifications** in `internal/tools/`:

   ```go
   func MyToolSpec() *mcp.Tool {
       return &mcp.Tool{
           Name:        "my-tool",
           Description: "Tool description",
           Annotations: &mcp.ToolAnnotations{
               ReadOnlyHint: true, // used to filter tools for read-only mode
           },
           // InputSchema left nil — mcp.AddTool infers it from MyToolInput's json/jsonschema tags.
       }
   }
   ```

   **Note:** `ReadOnlyHint` is a plain `bool` on `ToolAnnotations` (default `false`) used for filtering.
   When set to `true`, the tool is considered read-only and included when selecting tools for read-only
   mode; otherwise it's treated as write-capable.

2. **Implement tool handler**:

   ```go
   func MyToolHandler(deps *ToolDependencies) mcp.ToolHandlerFor[MyToolInput, any] {
       return func(ctx context.Context, req *mcp.CallToolRequest, args MyToolInput) (*mcp.CallToolResult, any, error) {
           // Implementation
       }
   }
   ```

3. **Register in `internal/server/tools_register.go`, in the right section (cypher/GDS/etc...)**:

   ```go
   if toolName, ok := registerTool(s, cypher.GetSchemaSpec(), cypher.GetSchemaHandler(deps, s.config.SchemaSampleSize)); ok {
       registered = append(registered, toolName)
   }
   ```

4. **Write tests** with mocked dependencies

### Database interface extensions

When adding new database operations:

1. **Extend the interface** in `internal/database/interfaces.go`
2. **Implement in service** in `internal/database/service.go`
3. **Regenerate mocks**: `go generate ./...`
4. **Update tests** to use new mock methods

### Quick fixes

- Mock generation fails → ensure `mockgen` on PATH.
- Tests failing unexpectedly → regenerate mocks, verify env vars, rerun full test suite.
- Dependency/build issues → `go mod tidy`.

### Getting help

- Check existing [GitHub Issues](https://github.com/neo4j/mcp/issues)
- Ask questions in pull request discussions
- Reach out to maintainers for complex architectural questions

Thank you for contributing to making Neo4j MCP better!

## Documentation

If you would like to contribute to the Neo4j MCP documentation, checkout the [documentation source on GitHub](https://github.com/neo4j/docs-mcp).
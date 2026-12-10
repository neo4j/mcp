// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/neo4j/mcp/internal/config"
	"github.com/neo4j/mcp/internal/database"
	"github.com/neo4j/mcp/internal/logger"
	"github.com/neo4j/mcp/internal/mcpcontext"
	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
)

const (
	corsMaxAgeSeconds           = "86400" // 24 hours
	maxUnauthenticatedBodyBytes = 4 * 1024
)

var errRequestBodyTooLarge = errors.New("request body too large")

// chainMiddleware chains together all HTTP middleware for this server instance
// last added middleware will be executed first
func (s *Neo4jMCPServer) chainMiddleware(allowedOrigins []string, next http.Handler) http.Handler {
	if s == nil || s.config == nil {
		panic("chainMiddleware: server or config is nil")
	}

	handler := next

	var unauthMethods []string
	if s.config.AllowUnauthenticatedPing {
		unauthMethods = append(unauthMethods, "ping")
	}

	authOpts := authMiddlewareOptions{
		HeaderName:             s.config.AuthHeaderName,
		UnauthenticatedMethods: unauthMethods,
	}
	// Advertise OAuth discovery only when an authorization server is configured; without one
	// clients would follow the metadata to a dead end.
	if len(s.config.HTTPAuthorizationServers) > 0 {
		authOpts.ResourceMetadataURL = s.resourceMetadataURL
		authOpts.Scopes = s.config.HTTPOAuthScopes
	}

	if s.uriResolver != nil && s.driverRegistry != nil {
		handler = neo4jDriverMiddleware(s.uriResolver, s.driverRegistry, authOpts.challengeFunc())(handler)
	}

	handler = authMiddleware(authOpts)(handler)
	handler = corsMiddleware(allowedOrigins, s.config.AuthHeaderName)(handler)
	handler = dbNameMiddleware()(handler)
	handler = pathValidationMiddleware()(handler)
	handler = readOnlyMiddleware()(handler)
	handler = toolsMiddleware()(handler)
	handler = timeoutMiddleware(effectiveRequestTimeout(s.config))(handler)
	handler = observabilityMiddleware()(handler)

	return handler
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.wroteHeader = true
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if !r.wroteHeader {
		r.status = http.StatusOK
		r.wroteHeader = true
	}
	return r.ResponseWriter.Write(b)
}

// observabilityMiddleware assigns a request ID (inbound X-Request-Id, else generated) and logs request completion with status and duration.
func observabilityMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := mcpcontext.WithRequestID(r.Context(), requestIDFromHeader(r))
			r = r.WithContext(ctx)

			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

			next.ServeHTTP(rec, r)

			attrs := append(logger.AppendRequestInfo(ctx),
				"http_method", r.Method,
				"path", r.URL.Path,
				"http_status", rec.status,
				"duration_ms", time.Since(start).Milliseconds(),
				"auth_type", authTypeFromRequest(r),
			)
			if tools := toolsFilterFromRequest(r); tools != "" {
				attrs = append(attrs, "tools_filter", tools)
			}
			if readOnly, ok := readOnlyFromRequest(r); ok {
				attrs = append(attrs, "read_only", readOnly)
			}

			slog.Info("request completed", attrs...)
		})
	}
}

// neo4jDriverMiddleware resolves the Neo4j bolt URI from the header
func neo4jDriverMiddleware(resolver URIResolver, registry database.DriverRegistry, challenge authChallengeFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if raw := r.Header.Get(URIHeader); raw != "" {
				r = r.WithContext(mcpcontext.WithNeo4jTarget(r.Context(), logger.SafeBoltTarget(raw)))
			}

			uri, err := resolver.Resolve(r)
			if errors.Is(err, errURINotAllowed) {
				rejectRequest(w, r, http.StatusBadRequest, "uri_not_allowed", "Bad Request: the Neo4j URI is not allowed by this MCP server. If the URI is correct, contact the MCP server administrator.")
				return
			}
			if err != nil {
				rejectRequest(w, r, http.StatusBadRequest, uriRejectionReason(err), "Bad Request: "+err.Error())
				return
			}

			targetInfo, err := TargetInfoFromURI(uri)
			if err != nil {
				rejectRequest(w, r, http.StatusBadRequest, "invalid_uri", "Bad Request: invalid Neo4j URI")
				return
			}

			driver, err := registry.GetDriver(uri)
			if err != nil {
				slog.Error("Failed to create Neo4j driver for request", append(logger.AppendRequestInfo(r.Context()), "error", err)...)
				rejectRequest(w, r, http.StatusBadRequest, "driver_create_failed", "Bad Request: failed to connect to the specified Neo4j instance")
				return
			}

			defer func() {
				if closeErr := driver.Close(context.Background()); closeErr != nil {
					slog.Warn("Error closing per-request driver", append(logger.AppendRequestInfo(r.Context()), "error", closeErr)...)
				}
			}()

			// Verify the request credentials against Neo4j. A request only reaches this point without
			// credentials through the allowed unauthenticated methods (see authMiddleware), so it is not verified.
			if token := database.HTTPAuthToken(r.Context()); token != nil {
				if err := driver.VerifyAuthentication(r.Context(), token); err != nil {
					var invalidAuth *neo4j.InvalidAuthenticationError
					if !errors.As(err, &invalidAuth) {
						slog.Error("Credential verification failed", append(logger.AppendRequestInfo(r.Context()), database.ErrorLogAttrs(err)...)...)
						rejectRequest(w, r, http.StatusBadGateway, "credential_verification_failed", "Bad Gateway: unable to verify credentials with the Neo4j instance")
						return
					}

					scheme := "Basic"
					if _, isBearer := mcpcontext.GetBearerToken(r.Context()); isBearer {
						scheme = "Bearer"
					}
					if scheme == "Bearer" && challenge != nil {
						w.Header().Set("WWW-Authenticate", challenge(r))
					} else {
						w.Header().Set("WWW-Authenticate", scheme+` realm="Neo4j MCP Server"`)
					}
					rejectRequest(w, r, http.StatusUnauthorized, "invalid_credentials", "Unauthorized: invalid credentials")
					return
				}
			}

			ctx := mcpcontext.WithDriver(r.Context(), driver)
			if targetInfo.DBID != "" {
				ctx = mcpcontext.WithDBID(ctx, targetInfo.DBID)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func uriRejectionReason(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "missing required header"):
		return "missing_uri_header"
	case strings.Contains(msg, "scheme must be"):
		return "invalid_uri_scheme"
	default:
		return "invalid_uri"
	}
}

// authMiddlewareOptions configures HTTP authentication enforcement.
type authMiddlewareOptions struct {
	// HeaderName is the request header credentials are read from.
	HeaderName string
	// UnauthenticatedMethods is an optional list of JSON-RPC method names (e.g. "ping")
	// that are permitted without credentials.
	UnauthenticatedMethods []string
	// ResourceMetadataURL, when set, is advertised in the Bearer challenge as the RFC 9728
	// resource_metadata parameter so clients can discover the authorization server.
	ResourceMetadataURL func(*http.Request) string
	// Scopes, when set, is advertised in the Bearer challenge.
	Scopes []string
}

// challengeFunc returns the Bearer challenge builder when OAuth discovery is configured, or nil.
func (o authMiddlewareOptions) challengeFunc() authChallengeFunc {
	if o.ResourceMetadataURL == nil && len(o.Scopes) == 0 {
		return nil
	}

	return o.bearerChallenge
}

// authChallengeFunc builds the WWW-Authenticate value for a 401 response.
type authChallengeFunc func(*http.Request) string

// bearerChallenge builds the Bearer WWW-Authenticate value, including OAuth discovery
// parameters when they are configured.
func (o authMiddlewareOptions) bearerChallenge(r *http.Request) string {
	params := []string{`realm="Neo4j MCP Server"`}
	if o.ResourceMetadataURL != nil {
		if url := o.ResourceMetadataURL(r); url != "" {
			params = append(params, fmt.Sprintf("resource_metadata=%q", url))
		}
	}
	if len(o.Scopes) > 0 {
		params = append(params, fmt.Sprintf("scope=%q", strings.Join(o.Scopes, " ")))
	}

	return "Bearer " + strings.Join(params, ", ")
}

// authMiddleware enforces HTTP authentication (Bearer token or Basic Auth) for all requests in HTTP mode.
// Tries Bearer token first (from Authorization: Bearer header), then falls back to Basic Auth.
// Credentials are extracted and stored in the request context for tools to create
// per-request Neo4j driver connections, enabling multi-tenant scenarios.
// opts.UnauthenticatedMethods is an optional list of JSON-RPC method names (e.g. "ping")
// that are permitted without credentials.
// Returns 401 Unauthorized if credentials are missing or malformed.
// Invalid credentials are not checked here: that is delegated to neo4jDriverMiddleware.
func authMiddleware(opts authMiddlewareOptions) func(http.Handler) http.Handler {
	headerName := opts.HeaderName
	unauthenticatedMethods := opts.UnauthenticatedMethods
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

			if !strings.EqualFold(headerName, "Authorization") {
				val := r.Header.Get(headerName)
				if val != "" {
					r.Header.Set("Authorization", val)
				}
			}

			authHeader := r.Header.Get("Authorization")

			// Try the bearer token first
			if token, found := strings.CutPrefix(authHeader, "Bearer "); found {
				token = strings.TrimSpace(token)

				if token == "" {
					w.Header().Set("WWW-Authenticate", opts.bearerChallenge(r))
					rejectRequest(w, r, http.StatusUnauthorized, "empty_bearer", "Unauthorized: Bearer token is empty")
					return
				}

				// Bearer token provided - store in context
				ctx := mcpcontext.WithBearerToken(r.Context(), token)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			// Fall back to basic auth
			user, pass, ok := r.BasicAuth()
			if !ok {
				if len(unauthenticatedMethods) > 0 {
					// Wrap the body once to enforce a size limit for unauthenticated probes.
					r.Body = http.MaxBytesReader(w, r.Body, maxUnauthenticatedBodyBytes)

					for _, method := range unauthenticatedMethods {
						ok, err := isUnauthenticatedMethodRequest(r, method)
						if err != nil {
							if errors.Is(err, errRequestBodyTooLarge) {
								rejectRequest(w, r, http.StatusRequestEntityTooLarge, "body_too_large", err.Error())
								return
							}
							// For other read errors or JSON errors, fall through and require auth
							continue
						}
						if ok {
							next.ServeHTTP(w, r)
							return
						}
					}
				}

				// When OAuth discovery is configured, advertise the Bearer challenge first: clients
				// that only read the first challenge must still find the discovery parameters.
				if opts.challengeFunc() != nil {
					w.Header().Add("WWW-Authenticate", opts.bearerChallenge(r))
					w.Header().Add("WWW-Authenticate", `Basic realm="Neo4j MCP Server"`)
				} else {
					w.Header().Add("WWW-Authenticate", `Basic realm="Neo4j MCP Server"`)
					w.Header().Add("WWW-Authenticate", opts.bearerChallenge(r))
				}
				rejectRequest(w, r, http.StatusUnauthorized, "missing_auth", "Unauthorized: Basic or Bearer authentication required")
				return
			}

			// Validate credentials are not empty (consistent with bearer token validation)
			if user == "" || pass == "" {
				w.Header().Set("WWW-Authenticate", `Basic realm="Neo4j MCP Server"`)
				rejectRequest(w, r, http.StatusUnauthorized, "empty_basic_credentials", "Unauthorized: Username and password cannot be empty")
				return
			}

			// Basic auth credentials provided - store in context
			ctx := mcpcontext.WithBasicAuth(r.Context(), user, pass)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// corsMiddleware implements CORS (Cross-Origin Resource Sharing)
// If allowedOrigins is empty, CORS is disabled
// If allowedOrigins is "*", all origins are allowed
// Otherwise, allowedOrigins should be a comma-separated list of allowed origins
func corsMiddleware(allowedOrigins []string, authHeaderName string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip CORS if not configured
			if len(allowedOrigins) == 0 {
				next.ServeHTTP(w, r)
				return
			}

			origin := r.Header.Get("Origin")

			// Handle wildcard case
			if slices.Contains(allowedOrigins, "*") {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			} else if origin != "" && slices.Contains(allowedOrigins, origin) {
				// Check if the request origin is allowed
				w.Header().Set("Access-Control-Allow-Origin", origin)
			}

			// Build allowed headers list, always including the supported Neo4j MCP headers.
			allowedHeaders := []string{"Content-Type", "Authorization", URIHeader, ToolsHeader, ReadOnlyHeader, TimeoutHeader}
			// If a custom auth header is configured, and it's not the default, include it
			if authHeaderName != "" && !strings.EqualFold(authHeaderName, "Authorization") {
				allowedHeaders = append(allowedHeaders, authHeaderName)
			}

			w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", strings.Join(allowedHeaders, ", "))
			w.Header().Set("Access-Control-Max-Age", corsMaxAgeSeconds)

			// Handle preflight requests
			if r.Method == "OPTIONS" {
				w.WriteHeader(http.StatusNoContent)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// pathValidationMiddleware validates that requests are only sent to /db/{databaseName}/mcp paths
// and that the HTTP method is allowed. Returns 404 for all other paths to avoid
// hanging connections, and 405 for any method other than POST or OPTIONS since
// the MCP StreamableHTTP Transport spec requires all client messages to be POST
// requests. OPTIONS is permitted so that CORS preflight continues to work.
func pathValidationMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			if _, err := parseMCPPath(path); err != nil {
				rejectRequest(w, r, http.StatusNotFound, "invalid_path", "Not Found: This server only handles requests to /db/{databaseName}/mcp")
				return
			}
			// Only POST and OPTIONS are supported.
			if r.Method != http.MethodPost && r.Method != http.MethodOptions {
				w.Header().Set("Allow", "POST, OPTIONS")
				rejectRequest(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed: only POST and OPTIONS is supported on /db/{databaseName}/mcp")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// readOnlyMiddleware reads the "X-Neo4j-MCP-ReadOnly" request header and stores
// the resulting boolean in the request context. Accepted values are "true" and
// "false" (case-insensitive). Any other non-empty value yields a 400 Bad Request.
// When the header is absent it does not set the ReadOnly in the context.
func readOnlyMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// r.Header.Values is used to distinguish when the header is not set
			vals := r.Header.Values(ReadOnlyHeader)

			if len(vals) > 1 {
				rejectRequest(w, r, http.StatusBadRequest, "duplicate_readonly_header", "Bad Request: duplicate X-Neo4j-MCP-ReadOnly header found")
				return
			}
			if len(vals) == 1 {
				var readOnly bool
				switch strings.ToLower(vals[0]) {
				case "false":
					readOnly = false
				case "true":
					readOnly = true
				default:
					rejectRequest(w, r, http.StatusBadRequest, "invalid_readonly_value", `Bad Request: "X-Neo4j-MCP-ReadOnly" must be "true" or "false"`)
					return
				}
				ctx := mcpcontext.WithReadOnly(r.Context(), readOnly)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// toolsMiddleware reads the "X-Neo4j-MCP-Tools" request header and stores
// the resulting values in the request context. Accepted values are the tools
// supported by the Neo4j MCP Server such as: "read-cypher", "get-schema".
// Any other non-empty value yields a 400 Bad Request.
// When the header is absent it does not set the Tools in the context.
func toolsMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// r.Header.Values is used to distinguish when the header is not set
			vals := r.Header.Values(ToolsHeader)
			if len(vals) > 1 {
				rejectRequest(w, r, http.StatusBadRequest, "duplicate_tools_header", "Bad Request: duplicate X-Neo4j-MCP-Tools header found")
				return
			}
			if len(vals) == 1 {
				tools := parseCommaSeparatedString(vals[0])
				if len(tools) == 0 {
					rejectRequest(w, r, http.StatusBadRequest, "invalid_tool_name", fmt.Sprintf("tool %q is invalid. Available tools are: %s", vals[0], strings.Join(config.AvailableTools, ", ")))
					return
				}

				for _, toolName := range tools {
					if !slices.Contains(config.AvailableTools, toolName) {
						rejectRequest(w, r, http.StatusBadRequest, "invalid_tool_name", fmt.Sprintf("tool %q is invalid. Available tools are: %s", toolName, strings.Join(config.AvailableTools, ", ")))
						return
					}
				}
				ctx := mcpcontext.WithTools(r.Context(), tools)
				next.ServeHTTP(w, r.WithContext(ctx))
				return

			}
			next.ServeHTTP(w, r)
		})
	}
}

// timeoutMiddleware resolves the effective request timeout from HTTP headers.
func timeoutMiddleware(maxTimeout time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			effectiveTimeout, err := resolveRequestTimeout(maxTimeout, r.Header.Values(TimeoutHeader))
			if err != nil {
				http.Error(w, "Bad Request: "+err.Error(), http.StatusBadRequest)
				return
			}

			ctx := mcpcontext.WithRequestTimeout(r.Context(), effectiveTimeout)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// resolveRequestTimeout determines the effective request timeout from the server
// maximum and an optional per-request header value.
func resolveRequestTimeout(maxTimeout time.Duration, headerValues []string) (time.Duration, error) {
	if len(headerValues) > 1 {
		return 0, fmt.Errorf("duplicate %s header found", TimeoutHeader)
	}
	if len(headerValues) == 0 {
		return maxTimeout, nil
	}

	requested, err := time.ParseDuration(strings.TrimSpace(headerValues[0]))
	if err != nil {
		return 0, fmt.Errorf("%q must be a valid duration (e.g. \"30s\", \"2m\")", TimeoutHeader)
	}
	if requested <= 0 {
		return 0, fmt.Errorf("%q must be a positive duration", TimeoutHeader)
	}
	if requested > maxTimeout {
		return 0, fmt.Errorf("%q (%s) exceeds server maximum (%s)", TimeoutHeader, requested, maxTimeout)
	}

	return requested, nil
}

// dbNameMiddleware extracts and validates the database name from the URL path,
// storing it in the request context.
func dbNameMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			database, err := parseMCPPath(r.URL.Path)
			if err != nil {
				rejectRequest(w, r, http.StatusBadRequest, "invalid_database_name", "Bad Request: Invalid path")
				return
			}

			if !isValidDatabaseName(database) {
				rejectRequest(w, r, http.StatusBadRequest, "invalid_database_name", "Bad Request: Invalid database name")
				return
			}

			ctx := mcpcontext.WithDatabaseName(r.Context(), database)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// parseCommaSeparatedString parses a comma-separated string into a slice of strings.
// Ensures that whitespace, trailing and leading commas are ignored.
func parseCommaSeparatedString(value string) []string {
	parts := strings.Split(value, ",")
	n := 0
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			parts[n] = p
			n++
		}
	}
	return parts[:n]
}

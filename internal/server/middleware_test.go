// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package server

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	analytics_mocks "github.com/neo4j/mcp/internal/analytics/mocks"
	"github.com/neo4j/mcp/internal/config"
	db_mocks "github.com/neo4j/mcp/internal/database/mocks"
	"github.com/neo4j/mcp/internal/mcpcontext"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// mockNeo4jMCPServer creates a Neo4jMCPServer with mock dependencies for use in tests.
func mockNeo4jMCPServer(t *testing.T) *Neo4jMCPServer {
	t.Helper()
	ctrl := gomock.NewController(t)

	cfg := &config.Config{
		URI:           "bolt://localhost:7687",
		TransportMode: config.TransportModeHTTP,
		Telemetry:     false,
	}

	mockDBService := db_mocks.NewMockService(ctrl)
	mockAnalyticsService := analytics_mocks.NewMockService(ctrl)

	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "test-server", Version: "1.0.0"}, nil)

	return &Neo4jMCPServer{
		MCPServer: mcpServer,
		config:    cfg,
		dbService: mockDBService,
		anService: mockAnalyticsService,
		version:   "1.0.0",
	}
}

// mockHandler is a simple HTTP handler that always returns 200 OK.
func mockHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})
}

// authCheckHandler verifies if credentials are in context
func authCheckHandler(t *testing.T, expectAuth bool, expectedUser, expectedPass string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := mcpcontext.GetBasicAuthCredentials(r.Context())
		if expectAuth {
			if !ok {
				t.Error("Expected auth credentials in context, but none found")
			}
			if user != expectedUser {
				t.Errorf("Expected user %q, got %q", expectedUser, user)
			}
			if pass != expectedPass {
				t.Errorf("Expected pass %q, got %q", expectedPass, pass)
			}
		} else if ok {
			t.Error("Expected no auth credentials in context, but found some")
		}
		w.WriteHeader(http.StatusOK)
	})
}

// bearerTokenCheckHandler verifies if bearer token is in context
func bearerTokenCheckHandler(t *testing.T, expectToken bool, expectedToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := mcpcontext.GetBearerToken(r.Context())
		if expectToken {
			if !ok {
				t.Error("Expected bearer token in context, but none found")
			}
			if token != expectedToken {
				t.Errorf("Expected token %q, got %q", expectedToken, token)
			}
		} else if ok {
			t.Error("Expected no bearer token in context, but found some")
		}
		w.WriteHeader(http.StatusOK)
	})
}

func TestAuthMiddleware_WithValidBasicCredentials(t *testing.T) {
	handler := authMiddleware(authMiddlewareOptions{HeaderName: "Authorization"})(authCheckHandler(t, true, "testuser", "testpass"))

	req := httptest.NewRequest("GET", "/", nil)
	req.SetBasicAuth("testuser", "testpass")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}
}

func TestAuthMiddleware_WithoutCredentials(t *testing.T) {
	handler := authMiddleware(authMiddlewareOptions{HeaderName: "Authorization"})(mockHandler())

	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	// Should return 401 when no credentials provided
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", rec.Code)
	}

	// Should have WWW-Authenticate header
	if rec.Header().Get("WWW-Authenticate") == "" {
		t.Error("Expected WWW-Authenticate header to be set")
	}
}

func TestAuthMiddleware_WithEmptyBasicCredentials(t *testing.T) {
	testCases := []struct {
		name     string
		username string
		password string
	}{
		{"both empty", "", ""},
		{"empty username", "", "password"},
		{"empty password", "username", ""},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			handler := authMiddleware(authMiddlewareOptions{HeaderName: "Authorization"})(mockHandler())

			req := httptest.NewRequest("GET", "/", nil)
			req.SetBasicAuth(tc.username, tc.password)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			// Empty credentials should be rejected
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("Expected status 401, got %d", rec.Code)
			}

			// Should have WWW-Authenticate header
			if rec.Header().Get("WWW-Authenticate") == "" {
				t.Error("Expected WWW-Authenticate header to be set")
			}
		})
	}
}

func TestAuthMiddleware_WithValidBearerToken(t *testing.T) {
	handler := authMiddleware(authMiddlewareOptions{HeaderName: "Authorization"})(bearerTokenCheckHandler(t, true, "test-token-123"))

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer test-token-123")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}
}

func TestAuthMiddleware_WithBearerTokenAndExtraSpaces(t *testing.T) {
	handler := authMiddleware(authMiddlewareOptions{HeaderName: "Authorization"})(bearerTokenCheckHandler(t, true, "test-token-456"))

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer   test-token-456  ")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}
}

func TestAuthMiddleware_WithEmptyBearerToken(t *testing.T) {
	handler := authMiddleware(authMiddlewareOptions{HeaderName: "Authorization"})(mockHandler())

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer ")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", rec.Code)
	}

	if !strings.Contains(rec.Header().Get("WWW-Authenticate"), "Bearer") {
		t.Error("Expected WWW-Authenticate header to include Bearer")
	}
}

func TestAuthMiddleware_FallbackToBasicAuth(t *testing.T) {
	// When no bearer token, should fall back to basic auth
	handler := authMiddleware(authMiddlewareOptions{HeaderName: "Authorization"})(authCheckHandler(t, true, "testuser", "testpass"))

	req := httptest.NewRequest("GET", "/", nil)
	req.SetBasicAuth("testuser", "testpass")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}
}

func TestAuthMiddleware_WithCustomHeaderName(t *testing.T) {
	// Create a mock server with custom auth header name
	mock := mockNeo4jMCPServer(t)
	mock.config.AuthHeaderName = "X-Test-Auth"

	handler := mock.chainMiddleware([]string{}, bearerTokenCheckHandler(t, true, "custom-token-789"))

	req := httptest.NewRequest("POST", "/db/testdb/mcp", nil)
	req.Header.Set("X-Test-Auth", "Bearer custom-token-789")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}
}

func TestAuthMiddleware_CustomHeaderName_OverridesAuthHeader(t *testing.T) {
	// When both Authorization and custom header are present, custom header should take precedence
	mock := mockNeo4jMCPServer(t)
	mock.config.AuthHeaderName = "X-Test-Auth"

	handler := mock.chainMiddleware([]string{}, bearerTokenCheckHandler(t, true, "new-token-123"))

	req := httptest.NewRequest("POST", "/db/testdb/mcp", nil)
	// Existing Authorization header with an old token
	req.Header.Set("Authorization", "Bearer old-token-999")
	// Custom header with the token that should take precedence
	req.Header.Set("X-Test-Auth", "Bearer new-token-123")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("Expected status 200, got %d", rec.Code)
	}
}

func TestCORSMiddleware_NoConfiguration(t *testing.T) {
	handler := corsMiddleware([]string{}, "")(mockHandler())

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "http://example.com")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	// No CORS headers should be set
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("Expected no CORS headers when CORS is not configured")
	}
}

func TestCORSMiddleware_WildcardOrigin(t *testing.T) {
	handler := corsMiddleware([]string{"*"}, "")(mockHandler())

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "http://example.com")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("Expected Access-Control-Allow-Origin: *, got %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}

	// Browser clients must be able to read the 401 challenge to find the OAuth metadata.
	assert.Equal(t, "WWW-Authenticate", rec.Header().Get("Access-Control-Expose-Headers"))
}

func TestCORSMiddleware_SpecificOriginMatching(t *testing.T) {
	allowedOrigins := []string{"http://example.com", "http://localhost:3000"}
	handler := corsMiddleware(allowedOrigins, "")(mockHandler())

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "http://example.com")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	if rec.Header().Get("Access-Control-Allow-Origin") != "http://example.com" {
		t.Errorf("Expected Access-Control-Allow-Origin: http://example.com, got %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestCORSMiddleware_SpecificOriginNotMatching(t *testing.T) {
	allowedOrigins := []string{"http://example.com"}
	handler := corsMiddleware(allowedOrigins, "")(mockHandler())

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "http://evil.com")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	// Origin should not be set for non-matching origins
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("Expected no Access-Control-Allow-Origin header for non-matching origin")
	}

	// But other CORS headers should still be present
	if rec.Header().Get("Access-Control-Allow-Methods") == "" {
		t.Error("Expected Access-Control-Allow-Methods header to be set")
	}
}

func TestCORSMiddleware_MultipleOrigins(t *testing.T) {
	allowedOrigins := []string{"http://example.com", "http://localhost:3000", "http://test.com"}
	handler := corsMiddleware(allowedOrigins, "")(mockHandler())

	testCases := []struct {
		origin   string
		expected string
	}{
		{"http://example.com", "http://example.com"},
		{"http://localhost:3000", "http://localhost:3000"},
		{"http://test.com", "http://test.com"},
		{"http://notallowed.com", ""},
	}

	for _, tc := range testCases {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Origin", tc.origin)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("Expected status 200 for origin %s, got %d", tc.origin, rec.Code)
		}

		actual := rec.Header().Get("Access-Control-Allow-Origin")
		if actual != tc.expected {
			t.Errorf("For origin %s, expected Access-Control-Allow-Origin: %q, got %q", tc.origin, tc.expected, actual)
		}
	}
}

func TestCORSMiddleware_PreflightRequest(t *testing.T) {
	allowedOrigins := []string{"http://example.com"}
	handler := corsMiddleware(allowedOrigins, "X-Auth")(mockHandler())

	req := httptest.NewRequest("OPTIONS", "/", nil)
	req.Header.Set("Origin", "http://example.com")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Errorf("Expected status 204 for OPTIONS request, got %d", rec.Code)
	}

	if rec.Header().Get("Access-Control-Allow-Origin") != "http://example.com" {
		t.Errorf("Expected Access-Control-Allow-Origin: http://example.com, got %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}

	if rec.Header().Get("Access-Control-Allow-Methods") == "" {
		t.Error("Expected Access-Control-Allow-Methods header to be set")
	}

	expectedAllowedHeaders := strings.Join([]string{"Content-Type", "Authorization", URIHeader, ToolsHeader, ReadOnlyHeader, TimeoutHeader, "X-Auth"}, ", ")
	if rec.Header().Get("Access-Control-Allow-Headers") != expectedAllowedHeaders {
		t.Errorf("Expected Access-Control-Allow-Headers %q, got: %q", expectedAllowedHeaders, rec.Header().Get("Access-Control-Allow-Headers"))
	}

	if rec.Header().Get("Access-Control-Max-Age") != corsMaxAgeSeconds {
		t.Errorf("Expected Access-Control-Max-Age: %s, got %q", corsMaxAgeSeconds, rec.Header().Get("Access-Control-Max-Age"))
	}
}

func TestCORSMiddleware_MissingOriginHeader(t *testing.T) {
	allowedOrigins := []string{"http://example.com"}
	handler := corsMiddleware(allowedOrigins, "")(mockHandler())

	req := httptest.NewRequest("GET", "/", nil)
	// No Origin header set
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	// No origin header should be set when request has no Origin
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("Expected no Access-Control-Allow-Origin header when request has no Origin")
	}
}

func TestObservabilityMiddleware(t *testing.T) {
	handler := observabilityMiddleware()(mockHandler())

	req := httptest.NewRequest("GET", "/test?foo=bar", nil)
	req.Header.Set("User-Agent", "test-agent")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	// Observability middleware should not modify the response body
	if rec.Body.String() != "OK" {
		t.Errorf("Expected body 'OK', got %q", rec.Body.String())
	}
	assert.Empty(t, rec.Header(), "middleware must not set response headers")
}

func TestObservabilityMiddleware_RequestID(t *testing.T) {
	var got string

	handler := observabilityMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = mcpcontext.GetRequestID(r.Context())
		_, _ = w.Write([]byte("OK"))
	}))

	sendRequestWithID := func(id string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/test", nil)
		if id != "" {
			request.Header.Set(RequestIDHeader, id)
		}

		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)

		return recorder
	}

	t.Run("inbound ID reaches handler", func(t *testing.T) {
		rec := sendRequestWithID("abc-123")

		assert.Equal(t, "abc-123", got)
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "OK", rec.Body.String())
		assert.Empty(t, rec.Header().Get(RequestIDHeader))
	})

	t.Run("same inbound ID gives same ID", func(t *testing.T) {
		sendRequestWithID("same")
		first := got
		sendRequestWithID("same")

		assert.Equal(t, first, got)
	})

	t.Run("no header gives different generated IDs", func(t *testing.T) {
		sendRequestWithID("")
		first := got
		sendRequestWithID("")

		assert.NotEmpty(t, first)
		assert.NotEmpty(t, got)
		assert.NotEqual(t, first, got)
	})
}

func TestAuthTypeFromRequest(t *testing.T) {
	t.Run("bearer", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.Header.Set("Authorization", "Bearer token")
		if got := authTypeFromRequest(req); got != "bearer" {
			t.Fatalf("expected bearer, got %q", got)
		}
	})

	t.Run("basic", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.SetBasicAuth("user", "pass")
		if got := authTypeFromRequest(req); got != "basic" {
			t.Fatalf("expected basic, got %q", got)
		}
	})

	t.Run("none", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		if got := authTypeFromRequest(req); got != "none" {
			t.Fatalf("expected none, got %q", got)
		}
	})
}

func TestReadOnlyFromRequest(t *testing.T) {
	t.Run("true", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.Header.Set("X-Neo4j-MCP-ReadOnly", "true")
		got, ok := readOnlyFromRequest(req)
		if !ok || !got {
			t.Fatalf("expected true, got %v %v", got, ok)
		}
	})

	t.Run("absent", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		if _, ok := readOnlyFromRequest(req); ok {
			t.Fatal("expected header to be absent")
		}
	})
}

func TestAddMiddleware_FullChain(t *testing.T) {
	allowedOrigins := []string{"http://example.com"}
	mockServer := mockNeo4jMCPServer(t)
	handler := mockServer.chainMiddleware(allowedOrigins, authCheckHandler(t, true, "user", "pass"))

	req := httptest.NewRequest("POST", "/db/testdb/mcp", nil)
	req.Header.Set("Origin", "http://example.com")
	req.SetBasicAuth("user", "pass")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	// Verify CORS headers are set
	if rec.Header().Get("Access-Control-Allow-Origin") != "http://example.com" {
		t.Errorf("Expected CORS header to be set")
	}
}

func TestAddMiddleware_FullChain_NoAuth(t *testing.T) {
	allowedOrigins := []string{"http://example.com"}
	mockServer := mockNeo4jMCPServer(t)
	handler := mockServer.chainMiddleware(allowedOrigins, mockHandler())

	req := httptest.NewRequest("POST", "/db/testdb/mcp", nil)
	req.Header.Set("Origin", "http://example.com")
	// No auth credentials
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	// Should return 401 when no credentials provided
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", rec.Code)
	}
}

func TestPathValidationMiddleware_DisallowedMethodReturns405InFullChain(t *testing.T) {
	// Disallowed methods should be rejected by pathValidationMiddleware before auth runs
	disallowedMethods := []string{
		http.MethodGet,
		http.MethodDelete,
		http.MethodPut,
		http.MethodPatch,
		http.MethodHead,
	}

	for _, method := range disallowedMethods {
		t.Run(method, func(t *testing.T) {
			mockServer := mockNeo4jMCPServer(t)
			handler := mockServer.chainMiddleware([]string{}, mockHandler())

			req := httptest.NewRequest(method, "/db/testdb/mcp", nil)
			req.SetBasicAuth("user", "pass")
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("Expected status 405 for %s /db/testdb/mcp, got %d", method, rec.Code)
			}
		})
	}
}

func TestParseAllowedOrigins_Empty(t *testing.T) {
	result := parseAllowedOrigins("")
	if len(result) != 0 {
		t.Errorf("Expected empty slice, got %v", result)
	}
}

func TestParseAllowedOrigins_Wildcard(t *testing.T) {
	result := parseAllowedOrigins("*")
	if len(result) != 1 || result[0] != "*" {
		t.Errorf("Expected [*], got %v", result)
	}
}

func TestParseAllowedOrigins_SingleOrigin(t *testing.T) {
	result := parseAllowedOrigins("http://example.com")
	if len(result) != 1 || result[0] != "http://example.com" {
		t.Errorf("Expected [http://example.com], got %v", result)
	}
}

func TestParseAllowedOrigins_MultipleOrigins(t *testing.T) {
	result := parseAllowedOrigins("http://example.com,http://localhost:3000,http://test.com")
	expected := []string{"http://example.com", "http://localhost:3000", "http://test.com"}

	if len(result) != len(expected) {
		t.Errorf("Expected %d origins, got %d", len(expected), len(result))
	}

	for i, exp := range expected {
		if result[i] != exp {
			t.Errorf("Expected origin[%d] = %q, got %q", i, exp, result[i])
		}
	}
}

func TestParseAllowedOrigins_WithSpaces(t *testing.T) {
	result := parseAllowedOrigins("http://example.com , http://localhost:3000 , http://test.com")
	expected := []string{"http://example.com", "http://localhost:3000", "http://test.com"}

	if len(result) != len(expected) {
		t.Errorf("Expected %d origins, got %d", len(expected), len(result))
	}

	for i, exp := range expected {
		if result[i] != exp {
			t.Errorf("Expected origin[%d] = %q, got %q", i, exp, result[i])
		}
	}
}

func TestPathValidationMiddleware_ValidPath(t *testing.T) {
	validPaths := []string{"/db/mydb/mcp", "/db/mydb/mcp/"}

	for _, path := range validPaths {
		t.Run(path, func(t *testing.T) {
			handler := pathValidationMiddleware()(mockHandler())

			req := httptest.NewRequest("POST", path, nil)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Errorf("Expected status 200 for %s path, got %d", path, rec.Code)
			}
		})
	}
}

func TestPathValidationMiddleware_InvalidPaths(t *testing.T) {
	testCases := []struct {
		name string
		path string
	}{
		{"root path", "/"},
		{"other path", "/api"},
		{"mcp without db prefix", "/mcp"},
		{"mcp with trailing slash", "/mcp/"},
		{"similar path", "/mcpserver"},
		{"extra segments after db mcp", "/db/mydb/mcp/extra"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			handler := pathValidationMiddleware()(mockHandler())

			req := httptest.NewRequest("GET", tc.path, nil)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusNotFound {
				t.Errorf("Expected status 404 for path %s, got %d", tc.path, rec.Code)
			}

			expectedBody := "Not Found: This server only handles requests to /db/{databaseName}/mcp\n"
			if rec.Body.String() != expectedBody {
				t.Errorf("Expected body %q, got %q", expectedBody, rec.Body.String())
			}
		})
	}
}

func TestPathValidationMiddleware_InFullChain(t *testing.T) {
	// Test that path validation happens before auth check
	// Invalid paths should return 404 without requiring auth
	allowedOrigins := []string{}
	mockServer := mockNeo4jMCPServer(t)
	handler := mockServer.chainMiddleware(allowedOrigins, mockHandler())

	req := httptest.NewRequest("GET", "/", nil)
	// No auth credentials
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	// Should return 404 for invalid path, not 401 for missing auth
	// This proves path validation happens first in the middleware chain
	if rec.Code != http.StatusNotFound {
		t.Errorf("Expected status 404 for invalid path (before auth check), got %d", rec.Code)
	}
}

func TestPathValidationMiddleware_TrailingSlashAllowed(t *testing.T) {
	handler := pathValidationMiddleware()(mockHandler())

	req := httptest.NewRequest("POST", "/db/testdb/mcp/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 for /db/testdb/mcp/ path, got %d", rec.Code)
	}
}

func TestAuthMiddleware_AllowsUnauthenticatedPing(t *testing.T) {
	// Build middleware chain with no allowed origins and a simple handler
	mockServer := mockNeo4jMCPServer(t)
	mockServer.config.AllowUnauthenticatedPing = true
	callback := mockServer.chainMiddleware([]string{}, mockHandler())

	// Create a POST request to /mcp with JSON-RPC ping body and no auth header
	body := `{"jsonrpc":"2.0","method":"ping","params":null,"id":4}`
	req := httptest.NewRequest("POST", "/db/testdb/mcp", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	callback.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for unauthenticated ping, got %d", rec.Code)
	}
}

func TestAuthMiddleware_BlocksUnauthenticatedPingWhenDisabled(t *testing.T) {
	mockServer := mockNeo4jMCPServer(t)
	handler := mockServer.chainMiddleware([]string{}, mockHandler())

	body := `{"jsonrpc":"2.0","method":"ping","params":null,"id":4}`
	req := httptest.NewRequest("POST", "/db/testdb/mcp", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("Expected 401 when unauthenticated ping is disabled, got %d", rec.Code)
	}
}

func TestAuthMiddleware_InvalidBasicAuthHeader(t *testing.T) {
	handler := authMiddleware(authMiddlewareOptions{HeaderName: "Authorization"})(mockHandler())

	req := httptest.NewRequest("GET", "/", nil)
	// Invalid basic auth header
	req.Header.Set("Authorization", "Basic invalid-base64")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	// Should return 401 for invalid auth header
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", rec.Code)
	}

	// Should have WWW-Authenticate header
	if rec.Header().Get("WWW-Authenticate") == "" {
		t.Error("Expected WWW-Authenticate header to be set")
	}
}

func TestAuthMiddleware_RejectsTooLargeUnauthenticatedPing(t *testing.T) {
	// This test constructs a POST /mcp request whose body exceeds the
	// maxUnauthenticatedBodyBytes limit. We set ContentLength to -1 so the
	// middleware will actually read the body (and hit MaxBytesReader) instead
	// of short-circuiting on ContentLength.
	mockServer := mockNeo4jMCPServer(t)
	mockServer.config.AllowUnauthenticatedPing = true
	handler := mockServer.chainMiddleware([]string{}, mockHandler())

	// Build a JSON ping body and pad it to exceed the max allowed size
	pad := strings.Repeat("x", maxUnauthenticatedBodyBytes+10)
	body := `{"jsonrpc":"2.0","method":"ping","params":null,"id":4,"pad":"` + pad + `"}`

	req := httptest.NewRequest("POST", "/db/testdb/mcp", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	// Force the middleware to read from the body instead of using ContentLength
	req.ContentLength = -1

	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("Expected status 413 Payload Too Large for oversized unauthenticated ping, got %d", rec.Code)
	}
}

func TestDBNameMiddleware(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		wantCode int
		wantDB   string // expected database name in context; empty means not set
	}{
		{
			name:     "valid path with database name",
			path:     "/db/mydb/mcp",
			wantCode: http.StatusOK,
			wantDB:   "mydb",
		},
		{
			name:     "valid path with dash in database name",
			path:     "/db/my-db/mcp",
			wantCode: http.StatusOK,
			wantDB:   "my-db",
		},
		{
			name:     "valid path with trailing slash",
			path:     "/db/mydb/mcp/",
			wantCode: http.StatusOK,
			wantDB:   "mydb",
		},
		{
			name:     "invalid database name in path should return 400",
			path:     "/db/invalid$db/mcp",
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "too short database name",
			path:     "/db/ab/mcp",
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "reserved system prefix",
			path:     "/db/system123/mcp",
			wantCode: http.StatusBadRequest,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotDB string
			inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotDB, _ = mcpcontext.GetDatabaseName(r.Context())
				w.WriteHeader(http.StatusOK)
			})
			handler := dbNameMiddleware()(inner)

			body := `{"jsonrpc":"2.0","method":"tools/list","params":null,"id":1}`
			req := httptest.NewRequest("POST", tt.path, bytes.NewBufferString(body))
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			assert.Equal(t, tt.wantCode, rec.Code)
			assert.Equal(t, tt.wantDB, gotDB)
		})
	}
}

func TestNeo4jDriverMiddleware_ErrorPaths(t *testing.T) {
	tests := []struct {
		name          string
		resolver      URIResolver
		setupRegistry func(registry *db_mocks.MockDriverRegistry)
	}{
		{
			name:          "resolver error returns 400",
			resolver:      &stubURIResolver{err: fmt.Errorf("missing required header %s", URIHeader)},
			setupRegistry: func(_ *db_mocks.MockDriverRegistry) {},
		},
		{
			name:     "registry error returns 400",
			resolver: &stubURIResolver{uri: "bolt://localhost:7687"},
			setupRegistry: func(registry *db_mocks.MockDriverRegistry) {
				registry.EXPECT().GetDriver("bolt://localhost:7687").Return(nil, errors.New("failed to create Neo4j driver"))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			registry := db_mocks.NewMockDriverRegistry(gomock.NewController(t))
			tt.setupRegistry(registry)
			handler := neo4jDriverMiddleware(tt.resolver, registry, authMiddlewareOptions{})(mockHandler())
			req := httptest.NewRequest(http.MethodPost, "/db/neo4j/mcp", nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func TestNeo4jDriverMiddleware_URINotAllowed(t *testing.T) {
	allowed, err := config.ParseAllowedURIs("db.example.com")
	require.NoError(t, err)
	registry := db_mocks.NewMockDriverRegistry(gomock.NewController(t))
	handler := neo4jDriverMiddleware(&HeaderURIResolver{allowed: allowed}, registry, authMiddlewareOptions{})(mockHandler())
	req := httptest.NewRequest(http.MethodPost, "/db/neo4j/mcp", nil)
	req.Header.Set(URIHeader, "bolt://10.0.0.5:22")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Equal(t, "Bad Request: the Neo4j URI is not allowed by this MCP server. If the URI is correct, contact the MCP server administrator.\n", rec.Body.String())
}

func TestReadOnlyMiddleware(t *testing.T) {
	tests := []struct {
		name            string
		headerValue     string
		setHeader       bool
		wantCode        int
		wantReadOnly    bool
		wantReadOnlySet bool
	}{
		{
			name:            "header not sent should be not set in the context",
			setHeader:       false,
			wantCode:        http.StatusOK,
			wantReadOnlySet: false,
		},
		{
			name:            "empty string returns 400",
			setHeader:       true,
			headerValue:     "",
			wantCode:        http.StatusBadRequest,
			wantReadOnlySet: false,
		},
		{
			name:            "value '0' returns 400",
			setHeader:       true,
			headerValue:     "0",
			wantCode:        http.StatusBadRequest,
			wantReadOnlySet: false,
		},
		{
			name:            "value '1' returns 400",
			setHeader:       true,
			headerValue:     "1",
			wantCode:        http.StatusBadRequest,
			wantReadOnlySet: false,
		},
		{
			name:            "invalid string returns 400",
			setHeader:       true,
			headerValue:     "invalid-string",
			wantCode:        http.StatusBadRequest,
			wantReadOnlySet: false,
		},
		{
			name:            "lowercase 'true' sets readOnly=true",
			setHeader:       true,
			headerValue:     "true",
			wantCode:        http.StatusOK,
			wantReadOnly:    true,
			wantReadOnlySet: true,
		},
		{
			name:            "mixed-case 'True' sets readOnly=true",
			setHeader:       true,
			headerValue:     "True",
			wantCode:        http.StatusOK,
			wantReadOnly:    true,
			wantReadOnlySet: true,
		},
		{
			name:            "lowercase 'false' sets readOnly=false",
			setHeader:       true,
			headerValue:     "false",
			wantCode:        http.StatusOK,
			wantReadOnly:    false,
			wantReadOnlySet: true,
		},
		{
			name:            "uppercase 'FALSE' sets readOnly=false",
			setHeader:       true,
			headerValue:     "FALSE",
			wantCode:        http.StatusOK,
			wantReadOnly:    false,
			wantReadOnlySet: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotReadOnly *bool
			inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotReadOnly = mcpcontext.GetReadOnly(r.Context())
				w.WriteHeader(http.StatusOK)
			})

			handler := readOnlyMiddleware()(inner)

			req := httptest.NewRequest(http.MethodPost, "/db/testdb/mcp", nil)
			if tt.setHeader {
				req.Header.Set(ReadOnlyHeader, tt.headerValue)
			}
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			assert.Equal(t, tt.wantCode, rec.Code)

			if tt.wantReadOnlySet {
				assert.Equal(t, tt.wantReadOnly, *gotReadOnly)

			} else {
				assert.Nil(t, gotReadOnly)
			}

		})
	}
}

func TestToolsMiddleware(t *testing.T) {
	tests := []struct {
		name         string
		headerValues []string // multiple values simulate multiple header lines
		setHeader    bool
		wantCode     int
		wantTools    []string
		wantToolsSet bool
	}{
		{
			name:         "header not sent should not set tools in context",
			setHeader:    false,
			wantCode:     http.StatusOK,
			wantToolsSet: false,
		},
		{
			name:         "empty string returns 400",
			setHeader:    true,
			headerValues: []string{""},
			wantCode:     http.StatusBadRequest,
			wantToolsSet: false,
		},
		{
			name:         "invalid commas returns 400",
			setHeader:    true,
			headerValues: []string{",,,"},
			wantCode:     http.StatusBadRequest,
			wantToolsSet: false,
		},
		{
			name:         "invalid tool name returns 400",
			setHeader:    true,
			headerValues: []string{"invalid-tool"},
			wantCode:     http.StatusBadRequest,
			wantToolsSet: false,
		},
		{
			name:         "single valid tool sets tools in context",
			setHeader:    true,
			headerValues: []string{"read-cypher"},
			wantCode:     http.StatusOK,
			wantTools:    []string{"read-cypher"},
			wantToolsSet: true,
		},
		{
			name:         "multiple valid tools comma-separated sets tools in context",
			setHeader:    true,
			headerValues: []string{"read-cypher,write-cypher"},
			wantCode:     http.StatusOK,
			wantTools:    []string{"read-cypher", "write-cypher"},
			wantToolsSet: true,
		},
		{
			name:         "all available tools sets tools in context",
			setHeader:    true,
			headerValues: []string{"read-cypher,write-cypher,list-gds-procedures,get-schema"},
			wantCode:     http.StatusOK,
			wantTools:    []string{"read-cypher", "write-cypher", "list-gds-procedures", "get-schema"},
			wantToolsSet: true,
		},
		{
			name:         "valid tool with extra whitespace is trimmed",
			setHeader:    true,
			headerValues: []string{" read-cypher , get-schema "},
			wantCode:     http.StatusOK,
			wantTools:    []string{"read-cypher", "get-schema"},
			wantToolsSet: true,
		},
		{
			name:         "mix of valid and invalid tool returns 400",
			setHeader:    true,
			headerValues: []string{"read-cypher,unknown-tool"},
			wantCode:     http.StatusBadRequest,
			wantToolsSet: false,
		},
		{
			name:         "multiple header values returns 400",
			setHeader:    true,
			headerValues: []string{"read-cypher", "write-cypher"},
			wantCode:     http.StatusBadRequest,
			wantToolsSet: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotTools *[]string
			inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotTools = mcpcontext.GetTools(r.Context())
				w.WriteHeader(http.StatusOK)
			})

			handler := toolsMiddleware()(inner)

			req := httptest.NewRequest(http.MethodPost, "/db/testdb/mcp", nil)
			if tt.setHeader {
				for _, v := range tt.headerValues {
					req.Header.Add(ToolsHeader, v)
				}
			}
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			assert.Equal(t, tt.wantCode, rec.Code)

			if tt.wantToolsSet {
				assert.NotNil(t, gotTools)
				assert.Equal(t, tt.wantTools, *gotTools)
			} else {
				assert.Nil(t, gotTools)
			}
		})
	}
}

func TestResolveRequestTimeout(t *testing.T) {
	maxTimeout := 60 * time.Second

	tests := []struct {
		name        string
		header      []string
		want        time.Duration
		wantErr     bool
		errContains string
	}{
		{
			name:   "no header uses server maximum",
			header: nil,
			want:   maxTimeout,
		},
		{
			name:   "valid header below maximum",
			header: []string{"30s"},
			want:   30 * time.Second,
		},
		{
			name:        "duplicate header",
			header:      []string{"30s", "20s"},
			wantErr:     true,
			errContains: "duplicate",
		},
		{
			name:        "invalid duration",
			header:      []string{"not-a-duration"},
			wantErr:     true,
			errContains: "must be a valid duration",
		},
		{
			name:        "non-positive duration",
			header:      []string{"0s"},
			wantErr:     true,
			errContains: "positive duration",
		},
		{
			name:        "negative duration",
			header:      []string{"-1s"},
			wantErr:     true,
			errContains: "positive duration",
		},
		{
			name:        "exceeds server maximum",
			header:      []string{"90s"},
			wantErr:     true,
			errContains: "exceeds server maximum",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveRequestTimeout(maxTimeout, tt.header)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tt.errContains != "" && !strings.Contains(err.Error(), tt.errContains) {
					t.Fatalf("error %q does not contain %q", err.Error(), tt.errContains)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("resolveRequestTimeout() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTimeoutMiddleware(t *testing.T) {
	maxTimeout := 2 * time.Second

	t.Run("stores request timeout in context without deadline", func(t *testing.T) {
		handler := timeoutMiddleware(maxTimeout)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, ok := r.Context().Deadline(); ok {
				t.Fatal("expected request context to not have a deadline")
			}
			if got := mcpcontext.GetRequestTimeout(r.Context()); got != maxTimeout {
				t.Fatalf("GetRequestTimeout() = %v, want %v", got, maxTimeout)
			}
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest(http.MethodPost, "/", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}
	})

	t.Run("rejects timeout above server maximum", func(t *testing.T) {
		handler := timeoutMiddleware(maxTimeout)(mockHandler())

		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.Header.Set(TimeoutHeader, "5s")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected status 400, got %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "exceeds server maximum") {
			t.Fatalf("expected exceeds server maximum error, got %q", rec.Body.String())
		}
	})
}

type stubURIResolver struct {
	uri string
	err error
}

func (s *stubURIResolver) Resolve(_ *http.Request) (string, error) { return s.uri, s.err }

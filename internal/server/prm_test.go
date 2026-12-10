// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"github.com/neo4j/mcp/internal/config"
)

func newPRMTestServer(t *testing.T, cfg *config.Config) *Neo4jMCPServer {
	t.Helper()

	return &Neo4jMCPServer{config: cfg}
}

func decodeMetadata(t *testing.T, rr *httptest.ResponseRecorder) oauthex.ProtectedResourceMetadata {
	t.Helper()

	var metadata oauthex.ProtectedResourceMetadata
	if err := json.Unmarshal(rr.Body.Bytes(), &metadata); err != nil {
		t.Fatalf("decoding protected resource metadata: %v (body %q)", err, rr.Body.String())
	}

	return metadata
}

func TestProtectedResourceMetadataHandler_RootForm(t *testing.T) {
	srv := newPRMTestServer(t, &config.Config{
		HTTPPublicURL:            "https://mcp.example.com",
		HTTPAuthorizationServers: []string{"https://auth.example.com"},
		HTTPOAuthScopes:          []string{"neo4j.read"},
	})

	req := httptest.NewRequest(http.MethodGet, protectedResourceMetadataPath, nil)
	rr := httptest.NewRecorder()
	srv.newProtectedResourceMetadataHandler().ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body %q)", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type: expected application/json, got %q", ct)
	}
	if origin := rr.Header().Get("Access-Control-Allow-Origin"); origin != "*" {
		t.Errorf("Access-Control-Allow-Origin: expected *, got %q", origin)
	}

	metadata := decodeMetadata(t, rr)
	if metadata.Resource != "https://mcp.example.com" {
		t.Errorf("resource: expected %q, got %q", "https://mcp.example.com", metadata.Resource)
	}
	if len(metadata.AuthorizationServers) != 1 || metadata.AuthorizationServers[0] != "https://auth.example.com" {
		t.Errorf("authorization_servers: expected [https://auth.example.com], got %v", metadata.AuthorizationServers)
	}
	if len(metadata.ScopesSupported) != 1 || metadata.ScopesSupported[0] != "neo4j.read" {
		t.Errorf("scopes_supported: expected [neo4j.read], got %v", metadata.ScopesSupported)
	}
}

func TestProtectedResourceMetadataHandler_PathInsertedForm(t *testing.T) {
	srv := newPRMTestServer(t, &config.Config{
		HTTPPublicURL:            "https://mcp.example.com",
		HTTPAuthorizationServers: []string{"https://auth.example.com"},
	})

	req := httptest.NewRequest(http.MethodGet, protectedResourceMetadataPath+"/db/neo4j/mcp", nil)
	rr := httptest.NewRecorder()
	srv.newProtectedResourceMetadataHandler().ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body %q)", rr.Code, rr.Body.String())
	}

	metadata := decodeMetadata(t, rr)
	if expected := "https://mcp.example.com/db/neo4j/mcp"; metadata.Resource != expected {
		t.Errorf("resource: expected %q, got %q", expected, metadata.Resource)
	}
}

func TestProtectedResourceMetadataHandler_DerivesBaseURLFromRequest(t *testing.T) {
	srv := newPRMTestServer(t, &config.Config{
		HTTPAuthorizationServers: []string{"https://auth.example.com"},
	})

	req := httptest.NewRequest(http.MethodGet, protectedResourceMetadataPath+"/db/neo4j/mcp", nil)
	req.Host = "internal:8443"
	req.Header.Set("X-Forwarded-Proto", "https")
	rr := httptest.NewRecorder()
	srv.newProtectedResourceMetadataHandler().ServeHTTP(rr, req)

	metadata := decodeMetadata(t, rr)
	if expected := "https://internal:8443/db/neo4j/mcp"; metadata.Resource != expected {
		t.Errorf("resource: expected %q, got %q", expected, metadata.Resource)
	}
}

func TestProtectedResourceMetadataHandler_RejectsUnknownPaths(t *testing.T) {
	srv := newPRMTestServer(t, &config.Config{
		HTTPPublicURL:            "https://mcp.example.com",
		HTTPAuthorizationServers: []string{"https://auth.example.com"},
	})

	for _, path := range []string{
		protectedResourceMetadataPath + "/db/neo4j",
		protectedResourceMetadataPath + "/not-a-database-path",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rr := httptest.NewRecorder()
		srv.newProtectedResourceMetadataHandler().ServeHTTP(rr, req)

		if rr.Code != http.StatusNotFound {
			t.Errorf("%s: expected 404, got %d", path, rr.Code)
		}
	}
}

func TestProtectedResourceMetadataHandler_RejectsNonGet(t *testing.T) {
	srv := newPRMTestServer(t, &config.Config{
		HTTPPublicURL:            "https://mcp.example.com",
		HTTPAuthorizationServers: []string{"https://auth.example.com"},
	})

	req := httptest.NewRequest(http.MethodPost, protectedResourceMetadataPath, nil)
	rr := httptest.NewRecorder()
	srv.newProtectedResourceMetadataHandler().ServeHTTP(rr, req)

	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405, got %d", rr.Code)
	}
}

func TestResourceMetadataURL(t *testing.T) {
	tests := []struct {
		name     string
		public   string
		path     string
		expected string
	}{
		{
			name:     "MCP endpoint path",
			public:   "https://mcp.example.com",
			path:     "/db/neo4j/mcp",
			expected: "https://mcp.example.com/.well-known/oauth-protected-resource/db/neo4j/mcp",
		},
		{
			name:     "non-MCP path falls back to the root document",
			public:   "https://mcp.example.com",
			path:     "/healthz",
			expected: "https://mcp.example.com/.well-known/oauth-protected-resource",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newPRMTestServer(t, &config.Config{HTTPPublicURL: tt.public})
			req := httptest.NewRequest(http.MethodPost, tt.path, nil)

			if got := srv.resourceMetadataURL(req); got != tt.expected {
				t.Errorf("expected %q, got %q", tt.expected, got)
			}
		})
	}
}

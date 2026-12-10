// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// discoveryAuthOptions returns auth middleware options advertising OAuth discovery.
func discoveryAuthOptions(metadataURL string, scopes ...string) authMiddlewareOptions {
	return authMiddlewareOptions{
		HeaderName: "Authorization",
		ResourceMetadataURL: func(*http.Request) string {
			return metadataURL
		},
		Scopes: scopes,
	}
}

func TestAuthMiddleware_ChallengeWithoutDiscovery(t *testing.T) {
	handler := authMiddleware(authMiddlewareOptions{HeaderName: "Authorization"})(mockHandler())

	req := httptest.NewRequest(http.MethodPost, "/db/neo4j/mcp", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	challenges := rec.Header().Values("WWW-Authenticate")
	for _, challenge := range challenges {
		if strings.Contains(challenge, "resource_metadata") || strings.Contains(challenge, "scope=") {
			t.Errorf("expected no discovery parameters without an authorization server, got %q", challenge)
		}
	}
}

func TestAuthMiddleware_ChallengeIncludesResourceMetadataAndScope(t *testing.T) {
	metadataURL := "https://mcp.example.com/.well-known/oauth-protected-resource/db/neo4j/mcp"
	handler := authMiddleware(discoveryAuthOptions(metadataURL, "neo4j.read", "neo4j.write"))(mockHandler())

	req := httptest.NewRequest(http.MethodPost, "/db/neo4j/mcp", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	challenges := rec.Header().Values("WWW-Authenticate")
	if len(challenges) == 0 {
		t.Fatal("expected WWW-Authenticate header to be set")
	}

	var bearerChallenge string
	for _, challenge := range challenges {
		if strings.HasPrefix(challenge, "Bearer ") {
			bearerChallenge = challenge
		}
	}
	if bearerChallenge == "" {
		t.Fatalf("expected a Bearer challenge, got %v", challenges)
	}

	if !strings.Contains(bearerChallenge, `resource_metadata="`+metadataURL+`"`) {
		t.Errorf("expected resource_metadata=%q in challenge, got %q", metadataURL, bearerChallenge)
	}
	if !strings.Contains(bearerChallenge, `scope="neo4j.read neo4j.write"`) {
		t.Errorf("expected scope to be advertised in challenge, got %q", bearerChallenge)
	}
	if !strings.Contains(bearerChallenge, `realm="Neo4j MCP Server"`) {
		t.Errorf("expected realm to be preserved in challenge, got %q", bearerChallenge)
	}
}

func TestAuthMiddleware_EmptyBearerChallengeIncludesResourceMetadata(t *testing.T) {
	metadataURL := "https://mcp.example.com/.well-known/oauth-protected-resource"
	handler := authMiddleware(discoveryAuthOptions(metadataURL))(mockHandler())

	req := httptest.NewRequest(http.MethodPost, "/db/neo4j/mcp", nil)
	req.Header.Set("Authorization", "Bearer ")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	challenge := rec.Header().Get("WWW-Authenticate")
	if !strings.Contains(challenge, "resource_metadata=") {
		t.Errorf("expected resource_metadata in empty-bearer challenge, got %q", challenge)
	}
}

func TestAuthMiddleware_ChallengeOmitsEmptyResourceMetadataURL(t *testing.T) {
	opts := authMiddlewareOptions{
		HeaderName:          "Authorization",
		ResourceMetadataURL: func(*http.Request) string { return "" },
	}
	handler := authMiddleware(opts)(mockHandler())

	req := httptest.NewRequest(http.MethodPost, "/db/neo4j/mcp", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	for _, challenge := range rec.Header().Values("WWW-Authenticate") {
		if strings.Contains(challenge, "resource_metadata") {
			t.Errorf("expected resource_metadata to be omitted when the URL is empty, got %q", challenge)
		}
	}
}

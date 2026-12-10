// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	db_mocks "github.com/neo4j/mcp/internal/database/mocks"
	"github.com/neo4j/mcp/internal/mcpcontext"
	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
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

// rejectingDriverStub is a neo4j.Driver that rejects every credential, as Neo4j does for an
// expired or foreign token. Any other Driver method panics (nil embedded interface).
type rejectingDriverStub struct{ neo4j.Driver }

func (rejectingDriverStub) VerifyAuthentication(context.Context, *neo4j.AuthToken) error {
	return &neo4j.InvalidAuthenticationError{}
}
func (rejectingDriverStub) Close(context.Context) error { return nil }

func TestNeo4jDriverMiddleware_InvalidCredentialsChallenge(t *testing.T) {
	metadataURL := "https://mcp.example.com/.well-known/oauth-protected-resource/db/neo4j/mcp"
	tests := []struct {
		name          string
		authOpts      authMiddlewareOptions
		withAuth      func(context.Context) context.Context
		wantChallenge string
	}{
		{
			name:          "rejected bearer token with discovery advertises metadata and invalid_token",
			authOpts:      discoveryAuthOptions(metadataURL, "neo4j.read"),
			withAuth:      func(ctx context.Context) context.Context { return mcpcontext.WithBearerToken(ctx, "expired") },
			wantChallenge: `Bearer realm="Neo4j MCP Server", error="invalid_token", resource_metadata="` + metadataURL + `", scope="neo4j.read"`,
		},
		{
			name:          "rejected bearer token without discovery reports invalid_token only",
			authOpts:      authMiddlewareOptions{},
			withAuth:      func(ctx context.Context) context.Context { return mcpcontext.WithBearerToken(ctx, "expired") },
			wantChallenge: `Bearer realm="Neo4j MCP Server", error="invalid_token"`,
		},
		{
			name:          "rejected basic credentials keep the Basic challenge with discovery on",
			authOpts:      discoveryAuthOptions(metadataURL, "neo4j.read"),
			withAuth:      func(ctx context.Context) context.Context { return mcpcontext.WithBasicAuth(ctx, "user", "wrong") },
			wantChallenge: `Basic realm="Neo4j MCP Server"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			registry := db_mocks.NewMockDriverRegistry(gomock.NewController(t))
			registry.EXPECT().GetDriver("bolt://localhost:7687").Return(rejectingDriverStub{}, nil)
			handler := neo4jDriverMiddleware(&stubURIResolver{uri: "bolt://localhost:7687"}, registry, tt.authOpts)(mockHandler())

			req := httptest.NewRequest(http.MethodPost, "/db/neo4j/mcp", nil)
			req = req.WithContext(tt.withAuth(req.Context()))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			assert.Equal(t, http.StatusUnauthorized, rec.Code)
			assert.Equal(t, []string{tt.wantChallenge}, rec.Header().Values("WWW-Authenticate"))
		})
	}
}

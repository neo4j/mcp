// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package server

import (
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

// protectedResourceMetadataPath is the RFC 9728 well-known path for this server.
const protectedResourceMetadataPath = "/.well-known/oauth-protected-resource"

// newProtectedResourceMetadataHandler serves OAuth 2.0 Protected Resource Metadata (RFC 9728).
// It is mounted outside the authentication middleware chain because the document is public
// discovery data that clients must be able to read before they hold a token.
//
// Two document forms are served:
//   - the root form (/.well-known/oauth-protected-resource), describing the server as a whole;
//   - the path-inserted form clients derive from the MCP endpoint
//     (/.well-known/oauth-protected-resource/db/{databaseName}/mcp), describing that endpoint.
func (s *Neo4jMCPServer) newProtectedResourceMetadataHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resource, ok := s.resourceForMetadataPath(r)
		if !ok {
			rejectRequest(w, r, http.StatusNotFound, "invalid_path", "Not Found: unknown protected resource metadata path")
			return
		}

		metadata := &oauthex.ProtectedResourceMetadata{
			Resource:               resource,
			AuthorizationServers:   s.config.HTTPAuthorizationServers,
			ScopesSupported:        s.config.HTTPOAuthScopes,
			BearerMethodsSupported: []string{"header"},
		}

		auth.ProtectedResourceMetadataHandler(metadata).ServeHTTP(w, r)
	})
}

// resourceForMetadataPath maps a metadata request path to the resource identifier it describes.
// The boolean result is false when the path is not a metadata document this server serves.
func (s *Neo4jMCPServer) resourceForMetadataPath(r *http.Request) (string, bool) {
	base := s.publicBaseURL(r)
	suffix := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, protectedResourceMetadataPath), "/")
	if suffix == "" {
		return base, true
	}

	database, err := parseMCPPath(suffix)
	if err != nil {
		return "", false
	}

	return base + "/db/" + database + "/mcp", true
}

// resourceMetadataURL returns the path-inserted metadata URL for the MCP endpoint in the request,
// falling back to the root document when the request path is not an MCP endpoint.
func (s *Neo4jMCPServer) resourceMetadataURL(r *http.Request) string {
	base := s.publicBaseURL(r)
	if database, err := parseMCPPath(r.URL.Path); err == nil {
		return base + protectedResourceMetadataPath + "/db/" + database + "/mcp"
	}

	return base + protectedResourceMetadataPath
}

// publicBaseURL is the externally visible base URL of this server: the configured public URL when
// set, otherwise derived from the request (honouring X-Forwarded-Proto for reverse proxies).
func (s *Neo4jMCPServer) publicBaseURL(r *http.Request) string {
	if configured := strings.TrimRight(s.config.HTTPPublicURL, "/"); configured != "" {
		return configured
	}

	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if forwarded := r.Header.Get("X-Forwarded-Proto"); forwarded != "" {
		if idx := strings.Index(forwarded, ","); idx >= 0 {
			forwarded = forwarded[:idx]
		}
		switch proto := strings.ToLower(strings.TrimSpace(forwarded)); proto {
		case "http", "https":
			scheme = proto
		}
	}

	return scheme + "://" + r.Host
}

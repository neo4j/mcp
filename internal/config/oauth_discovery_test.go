// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeBaseURL(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
		wantErr  bool
	}{
		{name: "empty is allowed", input: "", expected: ""},
		{name: "https with trailing slash", input: "https://mcp.example.com/", expected: "https://mcp.example.com"},
		{name: "http with port", input: "http://localhost:8080", expected: "http://localhost:8080"},
		{name: "whitespace is trimmed", input: "  https://mcp.example.com  ", expected: "https://mcp.example.com"},
		{name: "missing scheme", input: "mcp.example.com", wantErr: true},
		{name: "unsupported scheme", input: "ftp://mcp.example.com", wantErr: true},
		{name: "missing host", input: "https://", wantErr: true},
		{name: "query rejected", input: "https://mcp.example.com/?a=b", wantErr: true},
		{name: "fragment rejected", input: "https://mcp.example.com/#frag", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizeBaseURL(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected an error for %q, got none", tt.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tt.input, err)
			}
			if got != tt.expected {
				t.Errorf("expected %q, got %q", tt.expected, got)
			}
		})
	}
}

func TestNormalizeAuthorizationServers(t *testing.T) {
	// Issuers are preserved verbatim: Auth0 publishes "https://<tenant>/" and RFC 8414 compares exactly.
	got, err := NormalizeAuthorizationServers([]string{" https://auth.example.com/ ", "https://login.example.com/tenant1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 || got[0] != "https://auth.example.com/" || got[1] != "https://login.example.com/tenant1" {
		t.Errorf("unexpected normalized issuers: %v", got)
	}

	if _, err := NormalizeAuthorizationServers([]string{"not-a-url"}); err == nil {
		t.Error("expected an error for an invalid issuer URL")
	}
}

func TestLoadConfig_OAuthDiscovery(t *testing.T) {
	t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "http")
	t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "localhost:7687")
	t.Setenv("NEO4J_MCP_HTTP_PUBLIC_URL", "https://mcp.example.com/")
	t.Setenv("NEO4J_MCP_HTTP_AUTHORIZATION_SERVERS", "https://auth.example.com/, https://login.example.com/tenant1")
	t.Setenv("NEO4J_MCP_HTTP_SCOPES", "neo4j.read,neo4j.write")

	cfg, err := LoadConfig(nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.HTTPPublicURL != "https://mcp.example.com" {
		t.Errorf("HTTPPublicURL: expected normalized URL, got %q", cfg.HTTPPublicURL)
	}
	if len(cfg.HTTPAuthorizationServers) != 2 || cfg.HTTPAuthorizationServers[0] != "https://auth.example.com/" {
		t.Errorf("HTTPAuthorizationServers: unexpected value %v", cfg.HTTPAuthorizationServers)
	}
	if len(cfg.HTTPOAuthScopes) != 2 || cfg.HTTPOAuthScopes[1] != "neo4j.write" {
		t.Errorf("HTTPOAuthScopes: unexpected value %v", cfg.HTTPOAuthScopes)
	}
}

func TestLoadConfig_OAuthDiscoveryCLIOverrides(t *testing.T) {
	t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "http")
	t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "localhost:7687")
	t.Setenv("NEO4J_MCP_HTTP_AUTHORIZATION_SERVERS", "https://env.example.com")

	cfg, err := LoadConfig(&CLIOverrides{
		PublicURL:            "https://cli.example.com",
		AuthorizationServers: "https://cli-auth.example.com",
		Scopes:               "neo4j.read",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.HTTPPublicURL != "https://cli.example.com" {
		t.Errorf("HTTPPublicURL: expected CLI override, got %q", cfg.HTTPPublicURL)
	}
	if len(cfg.HTTPAuthorizationServers) != 1 || cfg.HTTPAuthorizationServers[0] != "https://cli-auth.example.com" {
		t.Errorf("HTTPAuthorizationServers: expected CLI override, got %v", cfg.HTTPAuthorizationServers)
	}
	if len(cfg.HTTPOAuthScopes) != 1 || cfg.HTTPOAuthScopes[0] != "neo4j.read" {
		t.Errorf("HTTPOAuthScopes: expected CLI override, got %v", cfg.HTTPOAuthScopes)
	}
}

func TestLoadConfig_InvalidOAuthDiscoveryValues(t *testing.T) {
	t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "http")
	t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "localhost:7687")

	t.Run("invalid public URL", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_HTTP_PUBLIC_URL", "mcp.example.com")
		if _, err := LoadConfig(nil); err == nil {
			t.Error("expected an error for an invalid public URL")
		}
	})

	t.Run("invalid authorization server", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_HTTP_PUBLIC_URL", "")
		t.Setenv("NEO4J_MCP_HTTP_AUTHORIZATION_SERVERS", "auth.example.com")
		if _, err := LoadConfig(nil); err == nil {
			t.Error("expected an error for an invalid authorization server URL")
		}
	})
}

func TestLoadConfig_IncompleteOAuthDiscovery(t *testing.T) {
	tests := []struct {
		name      string
		env       map[string]string
		wantError string
	}{
		{
			name:      "authorization server without public URL",
			env:       map[string]string{"NEO4J_MCP_HTTP_AUTHORIZATION_SERVERS": "https://auth.example.com/"},
			wantError: "NEO4J_MCP_HTTP_PUBLIC_URL environment variable or --http-public-url flag is required when NEO4J_MCP_HTTP_AUTHORIZATION_SERVERS is set",
		},
		{
			name:      "public URL without authorization server",
			env:       map[string]string{"NEO4J_MCP_HTTP_PUBLIC_URL": "https://mcp.example.com"},
			wantError: "NEO4J_MCP_HTTP_PUBLIC_URL and NEO4J_MCP_HTTP_SCOPES only apply to OAuth discovery",
		},
		{
			name:      "scopes without authorization server",
			env:       map[string]string{"NEO4J_MCP_HTTP_SCOPES": "neo4j.read"},
			wantError: "NEO4J_MCP_HTTP_PUBLIC_URL and NEO4J_MCP_HTTP_SCOPES only apply to OAuth discovery",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "http")
			t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "localhost:7687")
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			_, err := LoadConfig(nil)
			require.Error(t, err)
			assert.ErrorContains(t, err, tt.wantError)
		})
	}
}

// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package config

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/neo4j/mcp/internal/testutil"
)

func TestConfig_Validate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     *Config
		wantErr bool
		errMsg  string
	}{
		{
			name: "valid config",
			cfg: &Config{
				Telemetry: true,
				ReadOnly:  false,
				URI:       "bolt://localhost:7687",
				Username:  "neo4j",
				Password:  "password",
				Database:  "neo4j",
			},
			wantErr: false,
		},
		{
			name:    "nil config",
			cfg:     nil,
			wantErr: true,
			errMsg:  "configuration is required but was nil",
		},
		{
			name: "empty URI",
			cfg: &Config{
				Telemetry: true,
				URI:       "",
				Username:  "neo4j",
				Password:  "password",
				Database:  "neo4j",
			},
			wantErr: true,
			errMsg:  "Neo4j URI is required for STDIO mode but was empty",
		},
		{
			name: "empty username",
			cfg: &Config{
				Telemetry: true,
				URI:       "bolt://localhost:7687",
				Username:  "",
				Password:  "password",
				Database:  "neo4j",
			},
			wantErr: true,
			errMsg:  "Neo4j username is required for STDIO mode",
		},
		{
			name: "empty password",
			cfg: &Config{
				Telemetry: true,
				URI:       "bolt://localhost:7687",
				Username:  "neo4j",
				Password:  "",
				Database:  "neo4j",
			},
			wantErr: true,
			errMsg:  "Neo4j password is required for STDIO mode",
		},
		{
			name: "empty database in STDIO mode should raise error",
			cfg: &Config{
				Telemetry: true,
				URI:       "bolt://localhost:7687",
				Username:  "neo4j",
				Password:  "password",
				Database:  "",
			},
			wantErr: true,
			errMsg:  "Neo4j database is required for STDIO mode",
		},
		{
			name: "URI set for HTTP mode should raise error",
			cfg: &Config{
				Telemetry:     true,
				URI:           "bolt://localhost:7687",
				TransportMode: TransportModeHTTP,
			},
			wantErr: true,
			errMsg:  "Neo4j URI should not be set for HTTP transport mode",
		},
		{
			name: "database set for HTTP mode should raise error",
			cfg: &Config{
				Telemetry:     true,
				Database:      "neo4j",
				TransportMode: TransportModeHTTP,
			},
			wantErr: true,
			errMsg:  "NEO4J_MCP_DATABASE environment variable or --database flag should not be set for HTTP transport mode; database is selected per-request via URL path (e.g., /db/{databaseName}/mcp)",
		},
		{
			name: "credentials set for HTTP mode should raise error",
			cfg: &Config{
				Telemetry:     true,
				Username:      "neo4j",
				Password:      "password",
				TransportMode: TransportModeHTTP,
			},
			wantErr: true,
			errMsg:  "Neo4j username and password should not be set for HTTP transport mode; credentials are provided per-request via Auth headers",
		},
		{
			name: "missing allowed URIs for HTTP mode should raise error",
			cfg: &Config{
				Telemetry:     true,
				TransportMode: TransportModeHTTP,
			},
			wantErr: true,
			errMsg:  "NEO4J_MCP_HTTP_ALLOWED_URIS environment variable or --http-allowed-uris flag is required for HTTP transport mode",
		},
		{
			name: "invalid tool should raise error",
			cfg: &Config{
				Telemetry: true,
				Username:  "neo4j",
				Password:  "password",
				URI:       "bolt://localhost:7687",
				Tools:     []string{"invalid-tool"},
				Database:  "neo4j",
			},
			wantErr: true,
			errMsg:  `tool "invalid-tool" is invalid. Available tools are: read-cypher, write-cypher, list-gds-procedures, get-schema`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()

			if tt.wantErr {
				if err == nil {
					t.Errorf("Validate() expected error but got none")
					return
				}
				if !strings.Contains(err.Error(), tt.errMsg) {
					t.Errorf("Validate() error = %v, want error containing %v", err, tt.errMsg)
				}
				return
			}

			if err != nil {
				t.Errorf("Validate() unexpected error = %v", err)
			}
		})
	}
}

func TestLoadConfig_ValidConfig(t *testing.T) {
	// Unit test: set required env variables and verify LoadConfig works
	t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
	t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
	t.Setenv("NEO4J_MCP_USERNAME", "testuser")
	t.Setenv("NEO4J_MCP_PASSWORD", "testpass")
	t.Setenv("NEO4J_MCP_DATABASE", "neo4j")

	cfg, err := LoadConfig(nil)
	if err != nil {
		t.Fatalf("LoadConfig() unexpected error: %v", err)
	}

	if cfg == nil {
		t.Fatal("LoadConfig() returned nil config")
	}

	if cfg.URI != "bolt://localhost:7687" {
		t.Errorf("LoadConfig() URI = %v, want bolt://localhost:7687", cfg.URI)
	}
	if cfg.Username != "testuser" {
		t.Errorf("LoadConfig() Username = %v, want testuser", cfg.Username)
	}
	if cfg.Password != "testpass" {
		t.Errorf("LoadConfig() Password = %v, want testpass", cfg.Password)
	}
	if cfg.Database != "neo4j" {
		t.Errorf("LoadConfig() Database = %v, want neo4j", cfg.Database)
	}
}

func TestLoadConfig_MissingRequiredEnvVars(t *testing.T) {
	// Unit test: verify LoadConfig returns error when required env vars are missing
	t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
	t.Setenv("NEO4J_MCP_URI", "")
	t.Setenv("NEO4J_MCP_USERNAME", "")
	t.Setenv("NEO4J_MCP_PASSWORD", "")

	cfg, err := LoadConfig(nil)

	// LoadConfig should return an error because validation fails
	if err == nil {
		t.Error("LoadConfig() expected error when required env vars are missing, got nil")
		return
	}

	// Config should be nil when there's an error
	if cfg != nil {
		t.Error("LoadConfig() expected nil config when validation fails, got config")
	}

	// Should contain an error about required fields
	if !strings.Contains(err.Error(), "required") {
		t.Errorf("LoadConfig() error = %v, want error containing 'required'", err)
	}
}

func TestLoadConfig_CLIOverrides(t *testing.T) {
	// Unit test: verify CLI overrides take precedence over environment variables
	t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
	t.Setenv("NEO4J_MCP_URI", "bolt://env-host:7687")
	t.Setenv("NEO4J_MCP_USERNAME", "env-user")
	t.Setenv("NEO4J_MCP_PASSWORD", "env-pass")
	t.Setenv("NEO4J_MCP_DATABASE", "env-db")

	overrides := &CLIOverrides{
		URI:      "bolt://cli-host:7687",
		Username: "cli-user",
		Password: "cli-pass",
		Database: "cli-db",
	}

	cfg, err := LoadConfig(overrides)
	if err != nil {
		t.Fatalf("LoadConfig() unexpected error: %v", err)
	}

	// Verify CLI values override env values
	if cfg.URI != "bolt://cli-host:7687" {
		t.Errorf("LoadConfig() URI = %v, want bolt://cli-host:7687", cfg.URI)
	}
	if cfg.Username != "cli-user" {
		t.Errorf("LoadConfig() Username = %v, want cli-user", cfg.Username)
	}
	if cfg.Password != "cli-pass" {
		t.Errorf("LoadConfig() Password = %v, want cli-pass", cfg.Password)
	}
	if cfg.Database != "cli-db" {
		t.Errorf("LoadConfig() Database = %v, want cli-db", cfg.Database)
	}
}

func TestLoadConfig_PartialCLIOverrides(t *testing.T) {
	// Unit test: verify partial CLI overrides work (some from CLI, some from env)
	t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
	t.Setenv("NEO4J_MCP_URI", "bolt://env-host:7687")
	t.Setenv("NEO4J_MCP_USERNAME", "env-user")
	t.Setenv("NEO4J_MCP_PASSWORD", "env-pass")
	t.Setenv("NEO4J_MCP_DATABASE", "env-db")

	// Only override URI and Username, leave Password and Database from env
	overrides := &CLIOverrides{
		URI:      "bolt://cli-host:7687",
		Username: "cli-user",
	}

	cfg, err := LoadConfig(overrides)
	if err != nil {
		t.Fatalf("LoadConfig() unexpected error: %v", err)
	}

	// Verify CLI values override env values where provided
	if cfg.URI != "bolt://cli-host:7687" {
		t.Errorf("LoadConfig() URI = %v, want bolt://cli-host:7687", cfg.URI)
	}
	if cfg.Username != "cli-user" {
		t.Errorf("LoadConfig() Username = %v, want cli-user", cfg.Username)
	}
	// Verify env values are used where CLI values are empty
	if cfg.Password != "env-pass" {
		t.Errorf("LoadConfig() Password = %v, want env-pass", cfg.Password)
	}
	if cfg.Database != "env-db" {
		t.Errorf("LoadConfig() Database = %v, want env-db", cfg.Database)
	}
}

func TestLoadConfig_InvalidBooleanValues(t *testing.T) {
	// Unit test: verify invalid boolean values fall back to defaults
	t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
	t.Setenv("NEO4J_MCP_DATABASE", "neo4j")
	t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
	t.Setenv("NEO4J_MCP_USERNAME", "testuser")
	t.Setenv("NEO4J_MCP_PASSWORD", "testpass")
	t.Setenv("NEO4J_MCP_TELEMETRY", "invalid-value")
	t.Setenv("NEO4J_MCP_READ_ONLY", "not-a-boolean")

	cfg, err := LoadConfig(nil)
	if err != nil {
		t.Fatalf("LoadConfig() unexpected error: %v", err)
	}

	// Invalid NEO4J_MCP_TELEMETRY should fall back to default (true)
	if cfg.Telemetry != true {
		t.Errorf("LoadConfig() Telemetry = %v, want true (default for invalid value)", cfg.Telemetry)
	}

	// Invalid NEO4J_MCP_READ_ONLY should fall back to default (false)
	if cfg.ReadOnly != false {
		t.Errorf("LoadConfig() ReadOnly = %v, want false (default for invalid value)", cfg.ReadOnly)
	}
}

func TestLoadConfig_ValidBooleanValues(t *testing.T) {
	// Unit test: verify valid boolean values are parsed correctly
	t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
	t.Setenv("NEO4J_MCP_DATABASE", "neo4j")
	t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
	t.Setenv("NEO4J_MCP_USERNAME", "testuser")
	t.Setenv("NEO4J_MCP_PASSWORD", "testpass")
	t.Setenv("NEO4J_MCP_TELEMETRY", "false")
	t.Setenv("NEO4J_MCP_READ_ONLY", "true")

	cfg, err := LoadConfig(nil)
	if err != nil {
		t.Fatalf("LoadConfig() unexpected error: %v", err)
	}

	// Verify telemetry is disabled
	if cfg.Telemetry != false {
		t.Errorf("LoadConfig() Telemetry = %v, want false", cfg.Telemetry)
	}

	// Verify read-only is enabled
	if cfg.ReadOnly != true {
		t.Errorf("LoadConfig() ReadOnly = %v, want true", cfg.ReadOnly)
	}
}

func TestLoadConfig_ValidIntValue(t *testing.T) {
	// Set required env variables for basic validation to pass
	t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
	t.Setenv("NEO4J_MCP_DATABASE", "neo4j")
	t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
	t.Setenv("NEO4J_MCP_USERNAME", "testuser")
	t.Setenv("NEO4J_MCP_PASSWORD", "testpass")

	t.Run("default value", func(t *testing.T) {
		// Unset the env var to test default
		t.Setenv("NEO4J_MCP_SCHEMA_SAMPLE_SIZE", "")

		cfg, err := LoadConfig(nil)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.SchemaSampleSize != 100 {
			t.Errorf("LoadConfig() SchemaSampleSize = %v, want 100", cfg.SchemaSampleSize)
		}
	})

	t.Run("value from env", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_SCHEMA_SAMPLE_SIZE", "500")

		cfg, err := LoadConfig(nil)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.SchemaSampleSize != 500 {
			t.Errorf("LoadConfig() SchemaSampleSize = %v, want 500", cfg.SchemaSampleSize)
		}
	})

	t.Run("CLI flag overrides env", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_SCHEMA_SAMPLE_SIZE", "500")

		cfg, err := LoadConfig(&CLIOverrides{SchemaSampleSize: "250"})
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.SchemaSampleSize != 250 {
			t.Errorf("LoadConfig() SchemaSampleSize = %v, want 250", cfg.SchemaSampleSize)
		}
	})

	t.Run("invalid value from env", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_SCHEMA_SAMPLE_SIZE", "invalid")

		cfg, err := LoadConfig(nil)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		// Should fall back to default
		if cfg.SchemaSampleSize != 100 {
			t.Errorf("LoadConfig() SchemaSampleSize = %v, want 100", cfg.SchemaSampleSize)
		}
	})
}

func captureOutput(fn func()) (stdout, stderr string) {
	rOut, wOut, _ := os.Pipe()
	rErr, wErr, _ := os.Pipe()

	oldStdout := os.Stdout
	oldStderr := os.Stderr
	os.Stdout = wOut
	os.Stderr = wErr

	fn()

	wOut.Close()
	wErr.Close()
	os.Stdout = oldStdout
	os.Stderr = oldStderr

	outBytes, _ := io.ReadAll(rOut)
	errBytes, _ := io.ReadAll(rErr)

	return string(outBytes), string(errBytes)
}

func TestLoadConfig_CanonicalEnvironmentVariables(t *testing.T) {
	t.Setenv("NEO4J_MCP_URI", "bolt://canonical-host:7687")
	t.Setenv("NEO4J_MCP_USERNAME", "canonical-user")
	t.Setenv("NEO4J_MCP_PASSWORD", "canonical-password")
	t.Setenv("NEO4J_MCP_DATABASE", "canonical-db")
	t.Setenv("NEO4J_MCP_READ_ONLY", "true")
	t.Setenv("NEO4J_MCP_TELEMETRY", "false")
	t.Setenv("NEO4J_MCP_SCHEMA_SAMPLE_SIZE", "55")
	t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
	t.Setenv("NEO4J_MCP_LOG_LEVEL", "debug")
	t.Setenv("NEO4J_MCP_LOG_FORMAT", "json")
	t.Setenv("NEO4J_MCP_HTTP_AUTH_HEADER_NAME", "X-Canonical-Auth")

	var cfg *Config
	var loadErr error
	_, stderr := captureOutput(func() {
		cfg, loadErr = LoadConfig(nil)
	})
	if loadErr != nil {
		t.Fatalf("LoadConfig() unexpected error: %v", loadErr)
	}
	if stderr != "" {
		t.Fatalf("LoadConfig() emitted unexpected warning: %q", stderr)
	}

	if cfg.URI != "bolt://canonical-host:7687" ||
		cfg.Username != "canonical-user" ||
		cfg.Password != "canonical-password" ||
		cfg.Database != "canonical-db" ||
		!cfg.ReadOnly ||
		cfg.Telemetry ||
		cfg.SchemaSampleSize != 55 ||
		cfg.TransportMode != TransportModeStdio ||
		cfg.LogLevel != "debug" ||
		cfg.LogFormat != "json" ||
		cfg.AuthHeaderName != "X-Canonical-Auth" {
		t.Fatalf("LoadConfig() did not load canonical environment variables: %+v", cfg)
	}
}

func TestLoadConfig_InvalidLogConfigurationFallsBackToDefaults(t *testing.T) {
	t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
	t.Setenv("NEO4J_MCP_USERNAME", "neo4j")
	t.Setenv("NEO4J_MCP_PASSWORD", "password")
	t.Setenv("NEO4J_MCP_DATABASE", "neo4j")
	t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
	t.Setenv("NEO4J_MCP_LOG_LEVEL", "DEBUG")
	t.Setenv("NEO4J_MCP_LOG_FORMAT", "JSON")

	var cfg *Config
	var loadErr error
	_, stderr := captureOutput(func() {
		cfg, loadErr = LoadConfig(nil)
	})
	if loadErr != nil {
		t.Fatalf("LoadConfig() unexpected error: %v", loadErr)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LoadConfig() LogLevel = %q, want default %q", cfg.LogLevel, "info")
	}
	if cfg.LogFormat != "text" {
		t.Errorf("LoadConfig() LogFormat = %q, want default %q", cfg.LogFormat, "text")
	}
	if !strings.Contains(stderr, "invalid NEO4J_MCP_LOG_LEVEL 'DEBUG'") {
		t.Errorf("stderr = %q, want invalid log level warning", stderr)
	}
	if !strings.Contains(stderr, "invalid NEO4J_MCP_LOG_FORMAT 'JSON'") {
		t.Errorf("stderr = %q, want invalid log format warning", stderr)
	}
}

func TestConfig_Validate_TLS(t *testing.T) {
	// Generate test certificates once for all test cases
	certPath, keyPath := testutil.GenerateTestTLSCertificate(t)

	tests := []struct {
		name    string
		cfg     *Config
		wantErr bool
		errMsg  string
	}{
		{
			name: "HTTP mode with TLS enabled and both cert files provided",
			cfg: &Config{
				TransportMode:   TransportModeHTTP,
				HTTPAllowedURIs: AllowedURIs{{host: "localhost", port: "7687"}},
				HTTPTLSEnabled:  true,
				HTTPTLSCertFile: certPath,
				HTTPTLSKeyFile:  keyPath,
			},
			wantErr: false,
		},
		{
			name: "HTTP mode with TLS enabled but missing cert file",
			cfg: &Config{
				TransportMode:   TransportModeHTTP,
				HTTPAllowedURIs: AllowedURIs{{host: "localhost", port: "7687"}},
				HTTPTLSEnabled:  true,
				HTTPTLSCertFile: "",
				HTTPTLSKeyFile:  "/path/to/key.pem",
			},
			wantErr: true,
			errMsg:  "TLS certificate file is required when TLS is enabled",
		},
		{
			name: "HTTP mode with TLS enabled but missing key file",
			cfg: &Config{
				TransportMode:   TransportModeHTTP,
				HTTPAllowedURIs: AllowedURIs{{host: "localhost", port: "7687"}},
				HTTPTLSEnabled:  true,
				HTTPTLSCertFile: "/path/to/cert.pem",
				HTTPTLSKeyFile:  "",
			},
			wantErr: true,
			errMsg:  "TLS key file is required when TLS is enabled",
		},
		{
			name: "HTTP mode with TLS disabled and no cert files",
			cfg: &Config{
				TransportMode:   TransportModeHTTP,
				HTTPAllowedURIs: AllowedURIs{{host: "localhost", port: "7687"}},
				HTTPTLSEnabled:  false,
				HTTPTLSCertFile: "",
				HTTPTLSKeyFile:  "",
			},
			wantErr: false,
		},
		{
			name: "STDIO mode with TLS enabled (should be ignored)",
			cfg: &Config{
				URI:             "bolt://localhost:7687",
				Username:        "neo4j",
				Password:        "password",
				Database:        "neo4j",
				TransportMode:   TransportModeStdio,
				HTTPTLSEnabled:  true,
				HTTPTLSCertFile: "",
				HTTPTLSKeyFile:  "",
			},
			wantErr: false, // TLS validation only applies to HTTP mode
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()

			if tt.wantErr {
				if err == nil {
					t.Errorf("Validate() expected error but got none")
					return
				}
				if !strings.Contains(err.Error(), tt.errMsg) {
					t.Errorf("Validate() error = %v, want error containing %v", err, tt.errMsg)
				}
				return
			}

			if err != nil {
				t.Errorf("Validate() unexpected error = %v", err)
			}
		})
	}
}

func TestLoadConfig_TLS(t *testing.T) {
	t.Run("TLS enabled via environment variables", func(t *testing.T) {
		// Generate test certificates dynamically
		certPath, keyPath := testutil.GenerateTestTLSCertificate(t)

		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "http")
		t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "localhost")
		t.Setenv("NEO4J_MCP_HTTP_TLS_ENABLED", "true")
		t.Setenv("NEO4J_MCP_HTTP_TLS_CERT_FILE", certPath)
		t.Setenv("NEO4J_MCP_HTTP_TLS_KEY_FILE", keyPath)

		cfg, err := LoadConfig(nil)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if !cfg.HTTPTLSEnabled {
			t.Errorf("LoadConfig() HTTPTLSEnabled = %v, want true", cfg.HTTPTLSEnabled)
		}
		if cfg.HTTPTLSCertFile != certPath {
			t.Errorf("LoadConfig() HTTPTLSCertFile = %v, want %v", cfg.HTTPTLSCertFile, certPath)
		}
		if cfg.HTTPTLSKeyFile != keyPath {
			t.Errorf("LoadConfig() HTTPTLSKeyFile = %v, want %v", cfg.HTTPTLSKeyFile, keyPath)
		}
	})

	t.Run("TLS disabled by default", func(t *testing.T) {
		// TODO this test does not make sense, TLS of course is disabled in STDIO
		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
		t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
		t.Setenv("NEO4J_MCP_USERNAME", "neo4j")
		t.Setenv("NEO4J_MCP_PASSWORD", "password")
		t.Setenv("NEO4J_MCP_DATABASE", "neo4j")

		cfg, err := LoadConfig(nil)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.HTTPTLSEnabled {
			t.Errorf("LoadConfig() HTTPTLSEnabled = %v, want false (default)", cfg.HTTPTLSEnabled)
		}
	})

	t.Run("TLS CLI overrides environment", func(t *testing.T) {
		// Generate test certificates dynamically
		certPath, keyPath := testutil.GenerateTestTLSCertificate(t)

		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "http")
		t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "localhost")
		t.Setenv("NEO4J_MCP_HTTP_TLS_ENABLED", "false")
		t.Setenv("NEO4J_MCP_HTTP_TLS_CERT_FILE", certPath)
		t.Setenv("NEO4J_MCP_HTTP_TLS_KEY_FILE", keyPath)

		overrides := &CLIOverrides{TLSEnabled: "true"}

		cfg, err := LoadConfig(overrides)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if !cfg.HTTPTLSEnabled {
			t.Errorf("LoadConfig() HTTPTLSEnabled = %v, want true (from CLI)", cfg.HTTPTLSEnabled)
		}
		if cfg.HTTPTLSCertFile != certPath {
			t.Errorf("LoadConfig() HTTPTLSCertFile = %v, want %v (from env)", cfg.HTTPTLSCertFile, certPath)
		}
		if cfg.HTTPTLSKeyFile != keyPath {
			t.Errorf("LoadConfig() HTTPTLSKeyFile = %v, want %v (from env)", cfg.HTTPTLSKeyFile, keyPath)
		}
	})

	t.Run("TLS validation error when missing cert file", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "http")
		t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "localhost")
		t.Setenv("NEO4J_MCP_HTTP_TLS_ENABLED", "true")
		t.Setenv("NEO4J_MCP_HTTP_TLS_KEY_FILE", "/path/to/key.pem")

		cfg, err := LoadConfig(nil)
		if err == nil {
			t.Error("LoadConfig() expected error when TLS cert file is missing, got nil")
			return
		}
		if cfg != nil {
			t.Error("LoadConfig() expected nil config when validation fails, got config")
		}
		if !strings.Contains(err.Error(), "TLS certificate file is required") {
			t.Errorf("LoadConfig() error = %v, want error containing 'TLS certificate file is required'", err)
		}
	})

	t.Run("TLS validation error with invalid cert/key files", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "http")
		t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "localhost")
		t.Setenv("NEO4J_MCP_HTTP_TLS_ENABLED", "true")
		t.Setenv("NEO4J_MCP_HTTP_TLS_CERT_FILE", "/nonexistent/cert.pem")
		t.Setenv("NEO4J_MCP_HTTP_TLS_KEY_FILE", "/nonexistent/key.pem")

		cfg, err := LoadConfig(nil)
		if err == nil {
			t.Error("LoadConfig() expected error with nonexistent cert/key files, got nil")
			return
		}
		if cfg != nil {
			t.Error("LoadConfig() expected nil config when validation fails, got config")
		}
		if !strings.Contains(err.Error(), "failed to load TLS certificate and key") {
			t.Errorf("LoadConfig() error = %v, want error containing 'failed to load TLS certificate and key'", err)
		}
	})
}

func TestLoadConfig_DefaultHTTPPort(t *testing.T) {
	t.Run("Default port 80 when TLS disabled", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "http")
		t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "localhost")
		// NEO4J_MCP_HTTP_TLS_ENABLED is not set (defaults to false)

		cfg, err := LoadConfig(nil)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.HTTPPort != "80" {
			t.Errorf("LoadConfig() HTTPPort = %v, want '80' (default for HTTP)", cfg.HTTPPort)
		}
	})

	t.Run("Default port 443 when TLS enabled", func(t *testing.T) {
		certPath, keyPath := testutil.GenerateTestTLSCertificate(t)

		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "http")
		t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "localhost")
		t.Setenv("NEO4J_MCP_HTTP_TLS_ENABLED", "true")
		t.Setenv("NEO4J_MCP_HTTP_TLS_CERT_FILE", certPath)
		t.Setenv("NEO4J_MCP_HTTP_TLS_KEY_FILE", keyPath)
		// NEO4J_MCP_HTTP_PORT is not set (should default to 443)

		cfg, err := LoadConfig(nil)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.HTTPPort != "443" {
			t.Errorf("LoadConfig() HTTPPort = %v, want '443' (default for HTTPS)", cfg.HTTPPort)
		}
	})

	t.Run("Explicit port overrides default", func(t *testing.T) {
		certPath, keyPath := testutil.GenerateTestTLSCertificate(t)

		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "http")
		t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "localhost")
		t.Setenv("NEO4J_MCP_HTTP_TLS_ENABLED", "true")
		t.Setenv("NEO4J_MCP_HTTP_TLS_CERT_FILE", certPath)
		t.Setenv("NEO4J_MCP_HTTP_TLS_KEY_FILE", keyPath)
		t.Setenv("NEO4J_MCP_HTTP_PORT", "8443")

		cfg, err := LoadConfig(nil)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.HTTPPort != "8443" {
			t.Errorf("LoadConfig() HTTPPort = %v, want '8443' (explicitly configured)", cfg.HTTPPort)
		}
	})

	t.Run("CLI override for port takes precedence", func(t *testing.T) {
		certPath, keyPath := testutil.GenerateTestTLSCertificate(t)

		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "http")
		t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "localhost")
		t.Setenv("NEO4J_MCP_HTTP_TLS_ENABLED", "true")
		t.Setenv("NEO4J_MCP_HTTP_TLS_CERT_FILE", certPath)
		t.Setenv("NEO4J_MCP_HTTP_TLS_KEY_FILE", keyPath)
		// Don't set NEO4J_MCP_HTTP_PORT in environment

		overrides := &CLIOverrides{Port: "9443"}

		cfg, err := LoadConfig(overrides)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.HTTPPort != "9443" {
			t.Errorf("LoadConfig() HTTPPort = %v, want '9443' (from CLI override)", cfg.HTTPPort)
		}
	})

	t.Run("CLI TLS enable changes default port", func(t *testing.T) {
		certPath, keyPath := testutil.GenerateTestTLSCertificate(t)

		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "http")
		t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "localhost")
		t.Setenv("NEO4J_MCP_HTTP_TLS_ENABLED", "false")
		t.Setenv("NEO4J_MCP_HTTP_TLS_CERT_FILE", certPath)
		t.Setenv("NEO4J_MCP_HTTP_TLS_KEY_FILE", keyPath)
		// Don't set NEO4J_MCP_HTTP_PORT

		overrides := &CLIOverrides{TLSEnabled: "true"}

		cfg, err := LoadConfig(overrides)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.HTTPPort != "443" {
			t.Errorf("LoadConfig() HTTPPort = %v, want '443' (default for HTTPS after CLI override)", cfg.HTTPPort)
		}
	})
}

func TestLoadConfig_HTTPAllowedOrigins(t *testing.T) {
	t.Run("HTTPAllowedOrigins from environment variable", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
		t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
		t.Setenv("NEO4J_MCP_USERNAME", "neo4j")
		t.Setenv("NEO4J_MCP_PASSWORD", "password")
		t.Setenv("NEO4J_MCP_DATABASE", "neo4j")
		t.Setenv("NEO4J_MCP_HTTP_ALLOWED_ORIGINS", "https://example.com,https://example2.com")

		cfg, err := LoadConfig(nil)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.HTTPAllowedOrigins != "https://example.com,https://example2.com" {
			t.Errorf("LoadConfig() HTTPAllowedOrigins = %v, want 'https://example.com,https://example2.com'", cfg.HTTPAllowedOrigins)
		}
	})

	t.Run("HTTPAllowedOrigins with wildcard from environment variable", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
		t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
		t.Setenv("NEO4J_MCP_USERNAME", "neo4j")
		t.Setenv("NEO4J_MCP_PASSWORD", "password")
		t.Setenv("NEO4J_MCP_DATABASE", "neo4j")
		t.Setenv("NEO4J_MCP_HTTP_ALLOWED_ORIGINS", "*")

		cfg, err := LoadConfig(nil)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.HTTPAllowedOrigins != "*" {
			t.Errorf("LoadConfig() HTTPAllowedOrigins = %v, want '*'", cfg.HTTPAllowedOrigins)
		}
	})

	t.Run("HTTPAllowedOrigins empty by default", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
		t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
		t.Setenv("NEO4J_MCP_USERNAME", "neo4j")
		t.Setenv("NEO4J_MCP_PASSWORD", "password")
		t.Setenv("NEO4J_MCP_DATABASE", "neo4j")
		t.Setenv("NEO4J_MCP_DATABASE", "neo4j")
		// Don't set NEO4J_MCP_HTTP_ALLOWED_ORIGINS

		cfg, err := LoadConfig(nil)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.HTTPAllowedOrigins != "" {
			t.Errorf("LoadConfig() HTTPAllowedOrigins = %v, want '' (empty by default)", cfg.HTTPAllowedOrigins)
		}
	})

	t.Run("HTTPAllowedOrigins CLI override takes precedence over environment", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
		t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
		t.Setenv("NEO4J_MCP_USERNAME", "neo4j")
		t.Setenv("NEO4J_MCP_PASSWORD", "password")
		t.Setenv("NEO4J_MCP_DATABASE", "neo4j")
		t.Setenv("NEO4J_MCP_HTTP_ALLOWED_ORIGINS", "https://env-example.com")

		overrides := &CLIOverrides{AllowedOrigins: "https://cli-example.com"}

		cfg, err := LoadConfig(overrides)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.HTTPAllowedOrigins != "https://cli-example.com" {
			t.Errorf("LoadConfig() HTTPAllowedOrigins = %v, want 'https://cli-example.com' (from CLI)", cfg.HTTPAllowedOrigins)
		}
	})
}

func TestLoadConfig_AuthHeaderName(t *testing.T) {
	// Default header name when not set
	t.Run("default header name", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
		t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
		t.Setenv("NEO4J_MCP_USERNAME", "neo4j")
		t.Setenv("NEO4J_MCP_PASSWORD", "password")
		t.Setenv("NEO4J_MCP_DATABASE", "neo4j")

		cfg, err := LoadConfig(nil)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.AuthHeaderName != "Authorization" {
			t.Errorf("LoadConfig() AuthHeaderName = %v, want 'Authorization' (default)", cfg.AuthHeaderName)
		}
	})

	// Custom header name from environment variable
	t.Run("custom header from env", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
		t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
		t.Setenv("NEO4J_MCP_USERNAME", "neo4j")
		t.Setenv("NEO4J_MCP_PASSWORD", "password")
		t.Setenv("NEO4J_MCP_HTTP_AUTH_HEADER_NAME", "X-Test-Auth")
		t.Setenv("NEO4J_MCP_DATABASE", "neo4j")

		cfg, err := LoadConfig(nil)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.AuthHeaderName != "X-Test-Auth" {
			t.Errorf("LoadConfig() AuthHeaderName = %v, want 'X-Test-Auth' (from env)", cfg.AuthHeaderName)
		}
	})

	// CLI override should take precedence over environment variable
	t.Run("cli override takes precedence", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
		t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
		t.Setenv("NEO4J_MCP_USERNAME", "neo4j")
		t.Setenv("NEO4J_MCP_PASSWORD", "password")
		t.Setenv("NEO4J_MCP_HTTP_AUTH_HEADER_NAME", "X-Env-Auth")
		t.Setenv("NEO4J_MCP_DATABASE", "neo4j")

		overrides := &CLIOverrides{AuthHeaderName: "X-CLI-Auth"}

		cfg, err := LoadConfig(overrides)
		if err != nil {
			t.Fatalf("LoadConfig() unexpected error: %v", err)
		}

		if cfg.AuthHeaderName != "X-CLI-Auth" {
			t.Errorf("LoadConfig() AuthHeaderName = %v, want 'X-CLI-Auth' (from CLI)", cfg.AuthHeaderName)
		}
	})

	// Whitespace-only CLI override should be rejected (validation)
	t.Run("whitespace-only cli override invalid", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
		t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
		t.Setenv("NEO4J_MCP_USERNAME", "neo4j")
		t.Setenv("NEO4J_MCP_PASSWORD", "password")
		t.Setenv("NEO4J_MCP_DATABASE", "neo4j")

		overrides := &CLIOverrides{AuthHeaderName: "   "} // non-empty but only whitespace -> should be trimmed to empty and cause an error

		cfg, err := LoadConfig(overrides)
		if err == nil {
			t.Error("LoadConfig() expected error for whitespace-only auth header CLI override, got nil")
			_ = cfg
			return
		}

		if !strings.Contains(err.Error(), "invalid auth header name") {
			t.Errorf("LoadConfig() error = %v, want error containing 'invalid auth header name'", err)
		}
	})
}

func TestLoadConfig_HTTPModeDatabase(t *testing.T) {
	tests := []struct {
		name         string
		transport    string
		databaseEnv  string
		cliOverrides *CLIOverrides
		wantErr      string
		wantDatabase string
	}{
		{
			name:        "HTTP mode: NEO4J_MCP_DATABASE env var should raise error",
			transport:   "http",
			databaseEnv: "neo4j",
			wantErr:     "NEO4J_MCP_DATABASE environment variable",
		},
		{
			name:         "--database flag in HTTP mode should raise error",
			transport:    "http",
			cliOverrides: &CLIOverrides{Database: "custom-db"},
			wantErr:      "--database flag",
		},
		{
			name:      "HTTP mode without NEO4J_MCP_DATABASE should have empty database",
			transport: "http",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NEO4J_MCP_TRANSPORT_MODE", tt.transport)
			t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "localhost")
			if tt.databaseEnv != "" {
				t.Setenv("NEO4J_MCP_DATABASE", tt.databaseEnv)
			}

			cfg, err := LoadConfig(tt.cliOverrides)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantDatabase, cfg.Database)
		})
	}
}

func TestLoadConfig_HTTPAllowedURIs(t *testing.T) {
	tests := []struct {
		name         string
		transport    string
		allowedEnv   string
		cliOverrides *CLIOverrides
		wantErr      string
		want         AllowedURIs
	}{
		{
			name:      "HTTP mode without NEO4J_MCP_HTTP_ALLOWED_URIS should raise error",
			transport: "http",
			wantErr:   "NEO4J_MCP_HTTP_ALLOWED_URIS environment variable or --http-allowed-uris flag is required",
		},
		{
			name:       "HTTP mode with only empty entries should raise error",
			transport:  "http",
			allowedEnv: " , ",
			wantErr:    "NEO4J_MCP_HTTP_ALLOWED_URIS environment variable or --http-allowed-uris flag is required",
		},
		{
			name:       "HTTP mode with invalid entry should raise error",
			transport:  "http",
			allowedEnv: "bolt://db.example.com",
			wantErr:    `invalid NEO4J_MCP_HTTP_ALLOWED_URIS: invalid entry "bolt://db.example.com"`,
		},
		{
			name:       "HTTP mode parses env var",
			transport:  "http",
			allowedEnv: "db.example.com,*.databases.neo4j.io",
			want:       AllowedURIs{{host: "db.example.com", port: "7687"}, {host: ".databases.neo4j.io", port: "7687", wildcard: true}},
		},
		{
			name:         "CLI flag overrides env var",
			transport:    "http",
			allowedEnv:   "env.example.com",
			cliOverrides: &CLIOverrides{AllowedURIs: "cli.example.com:7473"},
			want:         AllowedURIs{{host: "cli.example.com", port: "7473"}},
		},
		{
			name:       "Malformed NEO4J_MCP_HTTP_ALLOWED_URIS should raise error regardless of transport mode (STDIO)",
			transport:  "stdio",
			allowedEnv: "bolt://db.example.com",
			wantErr:    `invalid NEO4J_MCP_HTTP_ALLOWED_URIS: invalid entry "bolt://db.example.com"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NEO4J_MCP_TRANSPORT_MODE", tt.transport)
			t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", tt.allowedEnv)
			if tt.transport == "stdio" {
				t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
				t.Setenv("NEO4J_MCP_USERNAME", "neo4j")
				t.Setenv("NEO4J_MCP_PASSWORD", "password")
				t.Setenv("NEO4J_MCP_DATABASE", "neo4j")
			}

			cfg, err := LoadConfig(tt.cliOverrides)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.HTTPAllowedURIs)
		})
	}
}

func TestLoadConfig_Neo4jMCPToolsEnvVar(t *testing.T) {
	tests := []struct {
		name             string
		toolsEnv         *string
		expectedTools    []string
		expectedExplicit bool
		wantErr          string
	}{
		{
			name:             "When tool list is not provided, default tool list should be used",
			expectedTools:    AvailableTools,
			expectedExplicit: false,
		},
		{
			name:             "When tool list is provided, it should replace default tool list",
			toolsEnv:         newStringPtr("read-cypher,get-schema"),
			expectedTools:    []string{"read-cypher", "get-schema"},
			expectedExplicit: true,
		},
		{
			name:     "When tool name is invalid, should raise error",
			toolsEnv: newStringPtr("invalid-tool"),
			wantErr:  `tool "invalid-tool" is invalid. Available tools are: read-cypher, write-cypher, list-gds-procedures, get-schema`,
		},
		{
			name:             "When tool name has surrounding whitespace, it should be trimmed",
			toolsEnv:         newStringPtr("write-cypher ,read-cypher"),
			expectedTools:    []string{"write-cypher", "read-cypher"},
			expectedExplicit: true,
		},
		{
			name:             "When tool list contains only commas, no tools should be selected",
			toolsEnv:         newStringPtr(",,"),
			expectedTools:    []string{},
			expectedExplicit: true,
		},
		{
			name:             "When tool list contains a leading comma, it should be ignored",
			toolsEnv:         newStringPtr(",read-cypher,write-cypher"),
			expectedTools:    []string{"read-cypher", "write-cypher"},
			expectedExplicit: true,
		},
		{
			name:             "When tool list contains a trailing comma, it should be ignored",
			toolsEnv:         newStringPtr("read-cypher,write-cypher,"),
			expectedTools:    []string{"read-cypher", "write-cypher"},
			expectedExplicit: true,
		},
		{
			name:     "When tool list is provided as empty string, should raise error",
			toolsEnv: newStringPtr(""),
			wantErr:  "NEO4J_MCP_TOOLS is set but empty",
		},
		{
			name:             "When tool list is unset, all tools should be enabled",
			toolsEnv:         nil,
			expectedTools:    AvailableTools,
			expectedExplicit: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
			t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
			t.Setenv("NEO4J_MCP_USERNAME", "neo4j")
			t.Setenv("NEO4J_MCP_PASSWORD", "password")
			t.Setenv("NEO4J_MCP_DATABASE", "neo4j")
			if tt.toolsEnv != nil {
				t.Setenv("NEO4J_MCP_TOOLS", *tt.toolsEnv)
			}

			cfg, err := LoadConfig(nil)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.expectedTools, cfg.Tools)
			assert.Equal(t, tt.expectedExplicit, cfg.ToolsExplicitlySet)
		})
	}
}

func TestLoadConfig_Neo4jMCPToolsCLIOverride(t *testing.T) {
	tests := []struct {
		name             string
		toolsEnv         string
		cliTools         *string
		expectedTools    []string
		expectedExplicit bool
		wantErr          string
	}{
		{
			name:             "When tool list is provided, it should replace default tool list",
			cliTools:         newStringPtr("write-cypher"),
			expectedTools:    []string{"write-cypher"},
			expectedExplicit: true,
		},
		{
			name:             "When tool list is provided in both CLI and env var, CLI should take precedence",
			toolsEnv:         "read-cypher,get-schema",
			cliTools:         newStringPtr("write-cypher"),
			expectedTools:    []string{"write-cypher"},
			expectedExplicit: true,
		},
		{
			name:     "When tool name is invalid, should raise error",
			cliTools: newStringPtr("invalid-tool"),
			wantErr:  `tool "invalid-tool" is invalid. Available tools are: read-cypher, write-cypher, list-gds-procedures, get-schema`,
		},
		{
			name:             "When tool name has surrounding whitespace, it should be trimmed",
			cliTools:         newStringPtr("write-cypher ,read-cypher"),
			expectedTools:    []string{"write-cypher", "read-cypher"},
			expectedExplicit: true,
		},
		{
			name:             "When tool list contains only commas, no tools should be selected",
			cliTools:         newStringPtr(",,"),
			expectedTools:    []string{},
			expectedExplicit: true,
		},
		{
			name:             "When tool list contains a leading comma, it should be ignored",
			cliTools:         newStringPtr(",read-cypher,write-cypher"),
			expectedTools:    []string{"read-cypher", "write-cypher"},
			expectedExplicit: true,
		},
		{
			name:             "When tool list contains a trailing comma, it should be ignored",
			cliTools:         newStringPtr("read-cypher,write-cypher,"),
			expectedTools:    []string{"read-cypher", "write-cypher"},
			expectedExplicit: true,
		},
		{
			name:             "When tool list is unset, all tools should be enabled",
			cliTools:         nil,
			expectedTools:    AvailableTools,
			expectedExplicit: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
			t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
			t.Setenv("NEO4J_MCP_USERNAME", "neo4j")
			t.Setenv("NEO4J_MCP_PASSWORD", "password")
			t.Setenv("NEO4J_MCP_DATABASE", "neo4j")
			if tt.toolsEnv != "" {
				t.Setenv("NEO4J_MCP_TOOLS", tt.toolsEnv)
			}

			overrides := &CLIOverrides{}
			if tt.cliTools != nil {
				overrides.Tools = tt.cliTools
			}
			cfg, err := LoadConfig(overrides)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.expectedTools, cfg.Tools)
			assert.Equal(t, tt.expectedExplicit, cfg.ToolsExplicitlySet)
		})
	}
}

// newStringPtr returns a new pointer to a string
func newStringPtr(s string) *string {
	return &s
}

func TestLoadConfig_RequestTimeout(t *testing.T) {
	t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
	t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
	t.Setenv("NEO4J_MCP_USERNAME", "testuser")
	t.Setenv("NEO4J_MCP_PASSWORD", "testpass")
	t.Setenv("NEO4J_MCP_DATABASE", "neo4j")

	t.Run("default value", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_REQUEST_TIMEOUT", "")

		cfg, err := LoadConfig(nil)
		require.NoError(t, err)
		assert.Equal(t, DefaultRequestTimeout, cfg.RequestTimeout)
	})

	t.Run("value from env", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_REQUEST_TIMEOUT", "45s")

		cfg, err := LoadConfig(nil)
		require.NoError(t, err)
		assert.Equal(t, 45*time.Second, cfg.RequestTimeout)
	})

	t.Run("invalid env value", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_REQUEST_TIMEOUT", "invalid")

		_, err := LoadConfig(nil)
		require.ErrorContains(t, err, "invalid NEO4J_MCP_REQUEST_TIMEOUT")
	})

	t.Run("non-positive env value", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_REQUEST_TIMEOUT", "0s")

		_, err := LoadConfig(nil)
		require.ErrorContains(t, err, "invalid NEO4J_MCP_REQUEST_TIMEOUT")
	})

	t.Run("cli override", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_REQUEST_TIMEOUT", "45s")

		overrides := &CLIOverrides{RequestTimeout: "20s"}
		cfg, err := LoadConfig(overrides)
		require.NoError(t, err)
		assert.Equal(t, 20*time.Second, cfg.RequestTimeout)
	})

	t.Run("at the maximum is accepted", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_REQUEST_TIMEOUT", MaxRequestTimeout.String())

		cfg, err := LoadConfig(nil)
		require.NoError(t, err)
		assert.Equal(t, MaxRequestTimeout, cfg.RequestTimeout)
	})

	t.Run("above the maximum is rejected from env", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_REQUEST_TIMEOUT", (MaxRequestTimeout + time.Second).String())

		_, err := LoadConfig(nil)
		require.ErrorContains(t, err, "must not exceed 30m0s")
	})

	t.Run("above the maximum is rejected from the CLI flag", func(t *testing.T) {
		t.Setenv("NEO4J_MCP_REQUEST_TIMEOUT", "")

		overrides := &CLIOverrides{RequestTimeout: "100h"}
		_, err := LoadConfig(overrides)
		require.ErrorContains(t, err, "must not exceed 30m0s")
	})
}

func TestLoadConfig_SchemaSampleSizeMustBePositive(t *testing.T) {
	tests := []struct {
		name      string
		env       string
		overrides *CLIOverrides
		wantErr   string
	}{
		{name: "zero from env", env: "0", wantErr: "invalid schema sample size 0: must be positive"},
		{name: "negative from env", env: "-5", wantErr: "invalid schema sample size -5: must be positive"},
		{name: "negative from CLI flag", env: "100", overrides: &CLIOverrides{SchemaSampleSize: "-5"}, wantErr: "invalid schema sample size -5: must be positive"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "stdio")
			t.Setenv("NEO4J_MCP_URI", "bolt://localhost:7687")
			t.Setenv("NEO4J_MCP_USERNAME", "testuser")
			t.Setenv("NEO4J_MCP_PASSWORD", "testpass")
			t.Setenv("NEO4J_MCP_DATABASE", "neo4j")
			t.Setenv("NEO4J_MCP_SCHEMA_SAMPLE_SIZE", tt.env)

			_, err := LoadConfig(tt.overrides)
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

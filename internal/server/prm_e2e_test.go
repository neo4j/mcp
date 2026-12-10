// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	analytics "github.com/neo4j/mcp/internal/analytics/mocks"
	"github.com/neo4j/mcp/internal/config"
	db "github.com/neo4j/mcp/internal/database/mocks"
	server "github.com/neo4j/mcp/internal/server"
	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// TestOAuthDiscoveryEndToEnd walks the full OAuth discovery flow a remote MCP client performs,
// in the order a client performs it, against a stub authorization server that implements
// Client ID Metadata Documents (CIMD) the way a real one does: it is handed a URL as the
// client_id and fetches the metadata document from that URL itself.
//
// The test is a conformance guard for the server side of the flow:
//   - an unauthenticated request is answered with a 401 that points at the metadata document;
//   - the metadata document is readable without credentials and names the configured issuer;
//   - the issuer it names matches the issuer's own published metadata exactly, so clients that
//     compare the two (RFC 8414) accept it;
//   - the token the client obtains from that flow is the token the server passes to the database.
//
// It does not cover token verification: the server forwards tokens to Neo4j, which rejects them.
func TestOAuthDiscoveryEndToEnd(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	as := newStubAuthorizationServer(t)
	defer as.Close()

	// Configure the server the way a deployer does: copy the issuer out of the
	// authorization server's published metadata.
	publishedIssuer, ok := getJSON(t, as.URL+"/.well-known/oauth-authorization-server")["issuer"].(string)
	require.True(t, ok, "authorization server must publish an issuer")
	require.Equal(t, as.issuer(), publishedIssuer)

	port, err := getFreePort()
	require.NoError(t, err)
	publicURL := "http://127.0.0.1:" + strconv.Itoa(port)

	// Configure through the real environment path, as a deployment does.
	t.Setenv("NEO4J_MCP_TRANSPORT_MODE", "http")
	t.Setenv("NEO4J_MCP_HTTP_HOST", "127.0.0.1")
	t.Setenv("NEO4J_MCP_HTTP_PORT", strconv.Itoa(port))
	t.Setenv("NEO4J_MCP_HTTP_ALLOWED_URIS", "test-host,instance-a,instance-b")
	t.Setenv("NEO4J_MCP_HTTP_PUBLIC_URL", publicURL)
	t.Setenv("NEO4J_MCP_HTTP_AUTHORIZATION_SERVERS", publishedIssuer)
	t.Setenv("NEO4J_MCP_HTTP_SCOPES", "neo4j.read,neo4j.write")

	cfg, err := config.LoadConfig(nil)
	require.NoError(t, err)
	require.Equal(t, []string{publishedIssuer}, cfg.HTTPAuthorizationServers,
		"the configured issuer must survive configuration unchanged")

	mcpEndpoint := publicURL + "/db/neo4j/mcp"

	analyticsService := analytics.NewMockService(ctrl)
	analyticsService.EXPECT().EmitEvent(gomock.Any()).AnyTimes()
	analyticsService.EXPECT().NewStartupEvent(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	analyticsService.EXPECT().IsEnabled().AnyTimes().Return(true)
	analyticsService.EXPECT().NewConnectionInitializedEvent(gomock.Any()).AnyTimes()

	mockDB := db.NewMockService(ctrl)
	// The first initialize after authentication triggers the database handshake.
	mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), "RETURN 1 as first", gomock.Any()).AnyTimes().Return(singleRecord("first", int64(1)), nil)
	mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), "SHOW PROCEDURES YIELD name WHERE name = 'apoc.meta.schema' RETURN count(name) > 0 AS apocMetaSchemaAvailable", gomock.Any()).AnyTimes().Return(singleRecord("apocMetaSchemaAvailable", true), nil)
	mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), "CALL dbms.components()", gomock.Any()).AnyTimes()
	mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), "RETURN gds.version() as gdsVersion", gomock.Any()).AnyTimes().Return(singleRecord("gdsVersion", "2.22.0"), nil)

	s, errChan := createHTTPServer(t, cfg, mockDB, analyticsService)

	// Step 1: an unauthenticated client is told where the metadata document lives.
	challenge := unauthenticatedChallenge(t, mcpEndpoint)
	metadataURL, ok := challengeParameter(challenge, "resource_metadata")
	require.True(t, ok, "401 challenge must advertise resource_metadata, got %q", challenge)
	assert.Equal(t, publicURL+"/.well-known/oauth-protected-resource/db/neo4j/mcp", metadataURL)
	assert.Contains(t, challenge, `scope="neo4j.read neo4j.write"`)

	// Step 2: the metadata document is public and describes this endpoint.
	prm := getJSON(t, metadataURL)
	assert.Equal(t, mcpEndpoint, prm["resource"])
	assert.Equal(t, []any{publishedIssuer}, prm["authorization_servers"],
		"the configured issuer must be advertised unchanged")
	assert.Equal(t, []any{"neo4j.read", "neo4j.write"}, prm["scopes_supported"])
	assert.Equal(t, []any{"header"}, prm["bearer_methods_supported"])

	// The root form describes the server as a whole and must agree on the issuer.
	rootPRM := getJSON(t, publicURL+"/.well-known/oauth-protected-resource")
	assert.Equal(t, publicURL, rootPRM["resource"])
	assert.Equal(t, prm["authorization_servers"], rootPRM["authorization_servers"])

	// Step 3: the issuer we advertise matches what the authorization server publishes.
	// RFC 8414 makes clients compare these exactly, so a normalisation mismatch fails here.
	asMetadata := getJSON(t, strings.TrimSuffix(as.issuer(), "/")+"/.well-known/oauth-authorization-server")
	assert.Equal(t, asMetadata["issuer"], prm["authorization_servers"].([]any)[0],
		"advertised issuer must equal the published issuer")
	assert.Equal(t, true, asMetadata["client_id_metadata_document_supported"])
	assert.Contains(t, asMetadata["token_endpoint_auth_methods_supported"], "none")

	// Step 4: the client registers by URL (CIMD), not through a registration endpoint:
	// the authorization server fetches the client's metadata document itself.
	token := as.exchangeCode(t, as.clientMetadataURL(), "neo4j.read")

	// Step 5: the token from that flow is accepted by the server and forwarded to the database.
	headers := map[string]string{
		"Authorization":  "Bearer " + token,
		server.URIHeader: "bolt://test-host:7687",
	}
	session, err := createStreamableHTTPClient(context.Background(), mcpEndpoint, headers)
	require.NoError(t, err, "initialize with the discovered token must succeed")
	defer session.Close()

	tools, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	assert.NotEmpty(t, tools.Tools)

	assert.Equal(t, 1, as.clientDocumentFetches(), "the authorization server must have fetched the client metadata document")
	assert.Equal(t, 0, as.registrationCalls(), "CIMD clients must not fall back to dynamic client registration")

	assertNoCloseOrStopError(t, s, errChan)
}

// TestOAuthDiscoveryDisabledLeavesServerUnchanged pins the opt-in contract: without a configured
// authorization server the server advertises no discovery metadata and keeps its plain challenge.
func TestOAuthDiscoveryDisabledLeavesServerUnchanged(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	port, err := getFreePort()
	require.NoError(t, err)
	publicURL := "http://127.0.0.1:" + strconv.Itoa(port)

	cfg := &config.Config{
		URI:             "bolt://test-host:7687",
		Database:        "neo4j",
		TransportMode:   config.TransportModeHTTP,
		Tools:           config.AvailableTools,
		HTTPHost:        "127.0.0.1",
		HTTPPort:        strconv.Itoa(port),
		HTTPAllowedURIs: testAllowedURIs(t),
		HTTPPublicURL:   publicURL,
	}

	analyticsService := analytics.NewMockService(ctrl)
	analyticsService.EXPECT().EmitEvent(gomock.Any()).AnyTimes()
	analyticsService.EXPECT().NewStartupEvent(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	analyticsService.EXPECT().IsEnabled().AnyTimes().Return(true)

	mockDB := db.NewMockService(ctrl)
	// The first initialize after authentication triggers the database handshake.
	mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), "RETURN 1 as first", gomock.Any()).AnyTimes().Return(singleRecord("first", int64(1)), nil)
	mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), "SHOW PROCEDURES YIELD name WHERE name = 'apoc.meta.schema' RETURN count(name) > 0 AS apocMetaSchemaAvailable", gomock.Any()).AnyTimes().Return(singleRecord("apocMetaSchemaAvailable", true), nil)
	mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), "CALL dbms.components()", gomock.Any()).AnyTimes()
	mockDB.EXPECT().ExecuteReadQuery(gomock.Any(), "RETURN gds.version() as gdsVersion", gomock.Any()).AnyTimes().Return(singleRecord("gdsVersion", "2.22.0"), nil)

	s, errChan := createHTTPServer(t, cfg, mockDB, analyticsService)

	challenges := unauthenticatedChallenges(t, publicURL+"/db/neo4j/mcp")
	assert.Equal(t, []string{`Basic realm="Neo4j MCP Server"`, `Bearer realm="Neo4j MCP Server"`}, challenges,
		"without discovery the legacy challenge order is unchanged")

	resp, err := http.Get(publicURL + "/.well-known/oauth-protected-resource")
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)

	assertNoCloseOrStopError(t, s, errChan)
}

// singleRecord builds the one-row result the handshake queries expect.
func singleRecord(key string, value any) []*neo4j.Record {
	return []*neo4j.Record{{Keys: []string{key}, Values: []any{value}}}
}

// unauthenticatedChallenge sends an initialize request without credentials and returns the first
// WWW-Authenticate value of the 401 response.
func unauthenticatedChallenge(t *testing.T, endpoint string) string {
	t.Helper()
	return unauthenticatedChallenges(t, endpoint)[0]
}

// unauthenticatedChallenges sends an initialize request without credentials and returns every
// WWW-Authenticate value of the 401 response, in order.
func unauthenticatedChallenges(t *testing.T, endpoint string) []string {
	t.Helper()

	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"conformance","version":"1.0.0"}}}`
	resp, err := http.Post(endpoint, "application/json", strings.NewReader(body)) //nolint:gosec // test server URL
	require.NoError(t, err)
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	challenges := resp.Header.Values("WWW-Authenticate")
	require.NotEmpty(t, challenges, "401 response must carry a challenge")
	return challenges
}

// challengeParameter extracts a quoted parameter from a WWW-Authenticate header value.
func challengeParameter(challenge, name string) (string, bool) {
	for _, part := range strings.Split(strings.TrimPrefix(challenge, "Bearer "), ",") {
		key, value, found := strings.Cut(strings.TrimSpace(part), "=")
		if !found || key != name {
			continue
		}
		return strings.Trim(value, `"`), true
	}
	return "", false
}

// getJSON fetches a URL and decodes the JSON object it returns.
func getJSON(t *testing.T, rawURL string) map[string]any {
	t.Helper()

	resp, err := http.Get(rawURL) //nolint:gosec // test server URL
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode, "GET %s", rawURL)

	payload, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	var decoded map[string]any
	require.NoError(t, json.Unmarshal(payload, &decoded), "body: %s", payload)
	return decoded
}

// stubAuthorizationServer is a minimal authorization server that supports Client ID Metadata
// Documents: it treats a client_id that is a URL as the location of the client's metadata
// document, fetches that document when a token is requested, and issues a bearer token.
type stubAuthorizationServer struct {
	*httptest.Server
	t *testing.T

	mu                 sync.Mutex
	documentFetches    int
	registrationHits   int
	issuedAccessTokens map[string]bool
}

func newStubAuthorizationServer(t *testing.T) *stubAuthorizationServer {
	t.Helper()

	as := &stubAuthorizationServer{t: t, issuedAccessTokens: map[string]bool{}}
	mux := http.NewServeMux()

	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"issuer":                                         as.issuer(),
			"authorization_endpoint":                         as.URL + "/oauth/authorize",
			"token_endpoint":                                 as.URL + "/oauth/token",
			"registration_endpoint":                          as.URL + "/oidc/register",
			"client_id_metadata_document_supported":          true,
			"token_endpoint_auth_methods_supported":          []string{"none"},
			"response_types_supported":                       []string{"code"},
			"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
			"code_challenge_methods_supported":               []string{"S256"},
			"scopes_supported":                               []string{"neo4j.read", "neo4j.write", "offline_access"},
			"authorization_response_iss_parameter_supported": true,
		})
	})

	mux.HandleFunc("/client.json", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"client_id":                  as.clientMetadataURL(),
			"client_name":                "conformance-client",
			"redirect_uris":              []string{"http://127.0.0.1:6274/callback"},
			"token_endpoint_auth_method": "none",
			"grant_types":                []string{"authorization_code", "refresh_token"},
			"response_types":             []string{"code"},
		})
	})

	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		require.NoError(as.t, r.ParseForm())
		clientID := r.PostFormValue("client_id")

		// CIMD: the client_id is the location of the client's metadata document.
		document, err := as.fetchClientDocument(clientID)
		if err != nil {
			writeJSONStatus(w, http.StatusBadRequest, map[string]any{"error": "invalid_client", "error_description": err.Error()})
			return
		}
		if document["client_id"] != clientID {
			writeJSONStatus(w, http.StatusBadRequest, map[string]any{"error": "invalid_client", "error_description": "client_id mismatch in metadata document"})
			return
		}
		if document["token_endpoint_auth_method"] != "none" {
			writeJSONStatus(w, http.StatusBadRequest, map[string]any{"error": "invalid_client", "error_description": "unsupported token endpoint auth method"})
			return
		}

		token := "stub-access-token"
		as.mu.Lock()
		as.issuedAccessTokens[token] = true
		as.mu.Unlock()

		writeJSON(w, map[string]any{
			"access_token": token,
			"token_type":   "Bearer",
			"expires_in":   3600,
			"scope":        "neo4j.read",
		})
	})

	mux.HandleFunc("/oidc/register", func(w http.ResponseWriter, _ *http.Request) {
		as.mu.Lock()
		as.registrationHits++
		as.mu.Unlock()
		writeJSONStatus(w, http.StatusBadRequest, map[string]any{"error": "registration_not_supported_in_this_test"})
	})

	as.Server = httptest.NewServer(mux)
	return as
}

// issuer returns the issuer identifier with the trailing slash real issuers publish.
func (a *stubAuthorizationServer) issuer() string { return a.URL + "/" }

func (a *stubAuthorizationServer) clientMetadataURL() string { return a.URL + "/client.json" }

// exchangeCode performs the token request a client makes after the authorization code redirect.
func (a *stubAuthorizationServer) exchangeCode(t *testing.T, clientID, scope string) string {
	t.Helper()

	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {"stub-authorization-code"},
		"client_id":     {clientID},
		"redirect_uri":  {"http://127.0.0.1:6274/callback"},
		"code_verifier": {"stub-code-verifier"},
		"scope":         {scope},
	}
	resp, err := http.PostForm(a.URL+"/oauth/token", form)
	require.NoError(t, err)
	defer resp.Body.Close()

	payload, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode, "token endpoint: %s", payload)

	var tokenResponse map[string]any
	require.NoError(t, json.Unmarshal(payload, &tokenResponse))
	accessToken, ok := tokenResponse["access_token"].(string)
	require.True(t, ok, "token response: %s", payload)
	return accessToken
}

// fetchClientDocument performs the metadata document fetch a CIMD authorization server does.
func (a *stubAuthorizationServer) fetchClientDocument(clientID string) (map[string]any, error) {
	parsed, err := url.Parse(clientID)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("client_id %q is not a metadata document URL", clientID)
	}

	resp, err := http.Get(clientID) //nolint:gosec // the client_id is the metadata document URL, fetched by design
	if err != nil {
		return nil, fmt.Errorf("fetching client metadata document: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("client metadata document returned %d", resp.StatusCode)
	}

	a.mu.Lock()
	a.documentFetches++
	a.mu.Unlock()

	var document map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&document); err != nil {
		return nil, fmt.Errorf("decoding client metadata document: %w", err)
	}
	return document, nil
}

func (a *stubAuthorizationServer) clientDocumentFetches() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.documentFetches
}

func (a *stubAuthorizationServer) registrationCalls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.registrationHits
}

func writeJSON(w http.ResponseWriter, payload map[string]any) {
	writeJSONStatus(w, http.StatusOK, payload)
}

func writeJSONStatus(w http.ResponseWriter, status int, payload map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

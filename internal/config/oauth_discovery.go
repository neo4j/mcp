// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package config

import (
	"fmt"
	"net/url"
	"strings"
)

// NormalizeBaseURL validates that raw is an absolute http(s) URL with a host and no query or
// fragment, and returns it without a trailing slash. An empty raw value returns "" and no error.
func NormalizeBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}

	if err := validateAbsoluteURL(trimmed); err != nil {
		return "", err
	}

	return strings.TrimRight(trimmed, "/"), nil
}

// validateAbsoluteURL checks that raw is an absolute http(s) URL with a host and no query or fragment.
func validateAbsoluteURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%q is not a valid URL: %w", raw, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("%q must use the http or https scheme", raw)
	}
	if parsed.Host == "" {
		return fmt.Errorf("%q must include a host", raw)
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("%q must not include a query or fragment", raw)
	}

	return nil
}

// NormalizeAuthorizationServers validates a list of OAuth authorization server issuer identifiers.
// Issuers are returned verbatim apart from surrounding whitespace: RFC 8414 requires clients to
// compare the issuer against the published value exactly, and real issuers (Auth0 among them)
// publish a trailing slash that must be preserved. An empty list is valid and returns nil.
func NormalizeAuthorizationServers(issuers []string) ([]string, error) {
	if len(issuers) == 0 {
		return nil, nil
	}

	normalized := make([]string, 0, len(issuers))
	for _, issuer := range issuers {
		trimmed := strings.TrimSpace(issuer)
		if err := validateAbsoluteURL(trimmed); err != nil {
			return nil, fmt.Errorf("invalid entry %q: %w", issuer, err)
		}
		normalized = append(normalized, trimmed)
	}

	return normalized, nil
}

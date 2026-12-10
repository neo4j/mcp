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

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%q is not a valid URL: %w", trimmed, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("%q must use the http or https scheme", trimmed)
	}
	if parsed.Host == "" {
		return "", fmt.Errorf("%q must include a host", trimmed)
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("%q must not include a query or fragment", trimmed)
	}

	return strings.TrimRight(trimmed, "/"), nil
}

// NormalizeAuthorizationServers validates a list of OAuth authorization server issuer identifiers
// and returns them without trailing slashes. An empty list is valid and returns nil.
func NormalizeAuthorizationServers(issuers []string) ([]string, error) {
	if len(issuers) == 0 {
		return nil, nil
	}

	normalized := make([]string, 0, len(issuers))
	for _, issuer := range issuers {
		value, err := NormalizeBaseURL(issuer)
		if err != nil {
			return nil, fmt.Errorf("invalid entry %q: %w", issuer, err)
		}
		normalized = append(normalized, value)
	}

	return normalized, nil
}

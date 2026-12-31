// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
)

var (
	pfURLTokenPattern      = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s"'<>` + "`" + `\\]+`)
	pfCredentialURLPattern = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^/\s:@]+:[^/\s@]+@`)
	pfPEMPrivateKeyPattern = regexp.MustCompile(`(?i)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
	pfAWSAccessKeyPattern  = regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)
	pfGitHubTokenPattern   = regexp.MustCompile(`\b(?:(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9_]{20,}|github_pat_[A-Za-z0-9_]{20,})\b`)
	pfGitLabTokenPattern   = regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`)
	pfBearerTokenPattern   = regexp.MustCompile(`(?i)\bBearer\s+([^\s"']+)`)
)

var pfPlaceholderRootDomains = []string{
	"example.test",
	"example.com",
	"example.org",
	"example.net",
}

func validateProducerShareSafety(decoded any, enforcePlaceholderHosts bool) error {
	scrubbed := scrubClaimFencingToken(decoded)
	if err := sdkcollector.ValidateShareSafeKeys(scrubbed); err != nil {
		return fmt.Errorf("producer fixture share-safety check failed: %w", err)
	}
	return scanStringsForLeaks(decoded, "", enforcePlaceholderHosts)
}

func scrubClaimFencingToken(decoded any) any {
	root, ok := decoded.(map[string]any)
	if !ok {
		return decoded
	}
	rootCopy := make(map[string]any, len(root))
	for k, v := range root {
		rootCopy[k] = v
	}
	if claim, ok := rootCopy["claim"].(map[string]any); ok {
		claimCopy := make(map[string]any, len(claim))
		for k, v := range claim {
			if k != "fencing_token" {
				claimCopy[k] = v
			}
		}
		rootCopy["claim"] = claimCopy
	}
	return rootCopy
}

func scanStringsForLeaks(value any, path string, enforceHosts bool) error {
	switch typed := value.(type) {
	case string:
		return checkStringShareSafety(typed, path, enforceHosts)
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for k := range typed {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			nextPath := k
			if path != "" {
				nextPath = path + "." + k
			}
			if err := scanStringsForLeaks(typed[k], nextPath, enforceHosts); err != nil {
				return err
			}
		}
	case []any:
		for i, elem := range typed {
			if err := scanStringsForLeaks(elem, fmt.Sprintf("%s[%d]", path, i), enforceHosts); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkStringShareSafety(text, path string, enforceHosts bool) error {
	switch {
	case pfPEMPrivateKeyPattern.MatchString(text):
		return fmt.Errorf("producer fixture contains a PEM private key indicator at %q", path)
	case pfAWSAccessKeyPattern.MatchString(text):
		return fmt.Errorf("producer fixture contains an AWS access key indicator at %q", path)
	case pfGitHubTokenPattern.MatchString(text):
		return fmt.Errorf("producer fixture contains a GitHub token indicator at %q", path)
	case pfGitLabTokenPattern.MatchString(text):
		return fmt.Errorf("producer fixture contains a GitLab token indicator at %q", path)
	case pfHasNonRedactedBearerToken(text):
		return fmt.Errorf("producer fixture contains a non-redacted Bearer token at %q", path)
	case pfCredentialURLPattern.MatchString(text):
		return fmt.Errorf("producer fixture contains a credential-bearing URL at %q", path)
	}
	for _, token := range pfURLTokenPattern.FindAllString(text, -1) {
		trimmed := strings.TrimRight(token, ".,;)}")
		if strings.HasSuffix(trimmed, "]") && !strings.Contains(trimmed, "[") {
			trimmed = strings.TrimRight(trimmed, "]")
		}
		if err := checkURLShareSafety(trimmed, path, enforceHosts); err != nil {
			return err
		}
	}
	return nil
}

func pfHasNonRedactedBearerToken(text string) bool {
	for _, match := range pfBearerTokenPattern.FindAllStringSubmatch(text, -1) {
		if len(match) < 2 {
			continue
		}
		cleaned := strings.TrimRight(match[1], ".,;)")
		lower := strings.ToLower(cleaned)
		if lower == "redacted" || lower == "[redacted]" || lower == "<redacted>" || strings.HasPrefix(lower, "redacted:") {
			continue
		}
		if cleaned != "" && strings.Trim(cleaned, "*") == "" {
			continue
		}
		return true
	}
	return false
}

func checkURLShareSafety(rawURL, path string, enforceHosts bool) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		lower := strings.ToLower(rawURL)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			return fmt.Errorf("producer fixture contains a malformed HTTP(S) URL at %q", path)
		}
		return nil
	}
	if parsed.User != nil {
		return fmt.Errorf("producer fixture contains a credential-bearing URL at %q", path)
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(parsed.Hostname())), ".")
	if isLoopbackOrUnspecified(host) {
		return fmt.Errorf("producer fixture contains a loopback or unspecified host URL (%s) at %q", host, path)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if enforceHosts && (scheme == "http" || scheme == "https") {
		if host == "" || !isPlaceholderHost(host) {
			return fmt.Errorf("producer fixture contains disallowed URL host %q at %q", host, path)
		}
	}
	return nil
}

func isLoopbackOrUnspecified(host string) bool {
	if host == "" {
		return false
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	unmapped := addr.Unmap()
	return unmapped.IsLoopback() || unmapped.IsUnspecified()
}

func isPlaceholderHost(host string) bool {
	for _, root := range pfPlaceholderRootDomains {
		if host == root || strings.HasSuffix(host, "."+root) {
			return true
		}
	}
	return false
}

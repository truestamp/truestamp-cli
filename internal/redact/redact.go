// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

// Package redact is the single source of truth for stripping
// Truestamp-specific secrets out of strings before they reach disk,
// stderr, error chains, or anywhere else an attacker could read them.
//
// The CLI's slog handler ([internal/logging.RedactingHandler]) flows every
// observable string through [String], and the JSON:API client runs a raw
// error body through it, so a future contributor can't accidentally leak a key by
// adding a `slog.String("url", urlWithKey)` call. Treat that handler as
// a safety net, not as license, call sites should still avoid putting
// secrets in attributes.
package redact

import "regexp"

// REDACTED is the sentinel that replaces matched secret values. Tests in
// this package and downstream packages assert "the secret is gone" by
// asserting "REDACTED is present", keep the constant exported so those
// assertions don't drift.
const REDACTED = "REDACTED"

var (
	// apiKeyRe matches an `api_key=…` query-string fragment, which a
	// logger of request URLs or an echoed request could surface.
	// Stops at the next URL delimiter, quote, or whitespace so adjacent
	// query params (`&vsn=2.0.0`) survive.
	apiKeyRe = regexp.MustCompile(`api_key=[^&"\s]*`)

	// bearerRe matches `Bearer <token>` in error chains and any
	// hypothetical request-header dump. Case-insensitive (`(?i)`)
	// because some HTTP clients normalize header values to title-case
	// and others don't. Stops at the next whitespace or quote so a
	// surrounding error message stays readable.
	bearerRe = regexp.MustCompile(`(?i)Bearer\s+[^"\s]+`)

	// oauthQueryRe matches the OAuth-flow secrets that can appear in a
	// query string or form body echoed by an HTTP error (the access /
	// refresh token, the PKCE verifier, an authorization code, or a
	// client secret). Stops at the next delimiter so neighbouring params
	// survive.
	oauthQueryRe = regexp.MustCompile(`(?i)(access_token|refresh_token|code_verifier|client_secret|\bcode)=[^&"'\s]*`)

	// oauthJSONRe matches the same secrets as JSON string values
	// (`"refresh_token":"…"`), the shape of a token-endpoint response body
	// that a RetrieveError may surface. `code` is intentionally excluded
	// here, as a JSON key it is too often an innocuous error/status code.
	oauthJSONRe = regexp.MustCompile(`(?i)("(?:access_token|refresh_token|code_verifier|client_secret)"\s*:\s*")[^"]*(")`)
)

// String applies every redaction pattern to s and returns the cleaned
// copy. Safe for arbitrary input, no panics, no allocations beyond
// what regexp.ReplaceAllString needs. Returns s unchanged when no
// pattern matches, so the common "clean string" path is cheap.
func String(s string) string {
	if s == "" {
		return s
	}
	s = apiKeyRe.ReplaceAllString(s, "api_key="+REDACTED)
	s = bearerRe.ReplaceAllString(s, "Bearer "+REDACTED)
	s = oauthQueryRe.ReplaceAllString(s, "${1}="+REDACTED)
	s = oauthJSONRe.ReplaceAllString(s, "${1}"+REDACTED+"${2}")
	return s
}

// Error returns err.Error() with redaction applied. Convenience wrapper
// for the common `slog.String("err", redact.Error(err))` pattern. nil
// returns the empty string, matching err.Error()'s panic-on-nil
// behavior in spirit but without the panic.
func Error(err error) string {
	if err == nil {
		return ""
	}
	return String(err.Error())
}

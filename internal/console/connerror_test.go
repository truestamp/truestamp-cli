// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package console

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/truestamp/truestamp-cli/internal/auth"
	"github.com/truestamp/truestamp-cli/internal/jsonapi"
	"github.com/truestamp/truestamp-cli/internal/sse"
)

// TestClassifyConnError covers the server's refusals, classed by their
// status, and the transport failures, classed by the stable fragments of
// net/http's and crypto/tls's errors. Mutants killed: a refusal classed
// by its text; a 429 classed as a server error; the not-an-event-stream
// answer classed as unknown; a dead session classed as a network error.
func TestClassifyConnError(t *testing.T) {
	t.Parallel()

	refusal := func(status int) error { return &jsonapi.APIError{Status: status, Detail: "x"} }
	cases := []struct {
		name string
		err  error
		want connErrorKind
	}{
		{"DNS failure", errors.New(`Get "https://nope.example.com/api/events": dial tcp: lookup nope.example.com: no such host`), connErrorDNS},
		{"connection refused", errors.New(`Get "http://localhost:4010/api/events": dial tcp [::1]:4010: connect: connection refused`), connErrorRefused},
		{"i/o timeout", errors.New(`Get "https://slow.example.com/api/events": dial tcp 1.2.3.4:443: i/o timeout`), connErrorTimeout},
		{"deadline", fmt.Errorf("reading the event stream's welcome: %w", context.DeadlineExceeded), connErrorTimeout},
		{"TLS verify", errors.New(`Get "https://x/api/events": tls: failed to verify certificate: x509: certificate signed by unknown authority`), connErrorTLS},
		{"401", refusal(http.StatusUnauthorized), connErrorAuth},
		{"403", refusal(http.StatusForbidden), connErrorAuth},
		{"404", refusal(http.StatusNotFound), connErrorNotFound},
		{"429", refusal(http.StatusTooManyRequests), connErrorRateLimited},
		{"502", refusal(http.StatusBadGateway), connErrorServerError},
		{"400", refusal(http.StatusBadRequest), connErrorProtocol},
		{"not an event stream", fmt.Errorf("%w (content-type %q)", sse.ErrNotEventStream, "text/html"), connErrorProtocol},
		{"dead session", fmt.Errorf("authorizing the event stream: %w", auth.ErrSessionExpired), connErrorAuth},
		{"bad URL", errors.New(`building the event stream request: parse "://broken": missing protocol scheme`), connErrorBadURL},
		{"decode welcome", errors.New(`decode welcome: invalid character '<' looking for beginning of value`), connErrorDecodeWelcome},
		{"unknown shape falls through", errors.New(`something completely unexpected`), connErrorUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := classifyConnError(tc.err); got != tc.want {
				t.Errorf("classifyConnError(%v) = %d, want %d", tc.err, got, tc.want)
			}
		})
	}
}

// TestConnErrorKindHasUserFacingText guards the contract that every
// kind has non-empty short status / title / hints, empty strings
// would leave a blank header pill or an empty pane section in
// production.
func TestConnErrorKindHasUserFacingText(t *testing.T) {
	t.Parallel()

	for k := connErrorUnknown; k <= connErrorRateLimited; k++ {
		if got := k.shortStatus(); got == "" {
			t.Errorf("kind %d: shortStatus() is empty", k)
		}
		if got := k.title(); got == "" {
			t.Errorf("kind %d: title() is empty", k)
		}
		if hints := k.hints(); len(hints) == 0 {
			t.Errorf("kind %d: hints() is empty", k)
		}
	}
}

// TestClassifyConnErrorNil ensures the classifier doesn't panic on
// a nil error, it shouldn't be called that way but defensive cheap.
func TestClassifyConnErrorNil(t *testing.T) {
	t.Parallel()
	if got := classifyConnError(nil); got != connErrorUnknown {
		t.Errorf("classifyConnError(nil) = %d, want connErrorUnknown", got)
	}
}

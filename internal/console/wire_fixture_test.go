// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package console

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/truestamp/truestamp-cli/internal/console/events"
	"github.com/truestamp/truestamp-cli/internal/jsonapi"
	"github.com/truestamp/truestamp-cli/internal/sse"
)

// The server's own wire, shared with truestamp-v2 (see
// internal/sse/wire_fixture_test.go): a transcript and one response per
// refusal of GET /api/events.
const (
	serverTranscript = "../sse/testdata/events_stream.sse"
	serverRefusals   = "../sse/testdata/events_refusals"
)

const fixtureItem = "018f0000-0000-7000-8000-0000000000c3"

// The console reads the server's transcript as the server meant it: the
// welcome's scope, catalog and server version; a block event, an item's
// lifecycle event (which the New Item pane logs for the item it
// watches) and a burst, each projected to its Monitor row with the
// record's whole id. Mutants killed: the server version read from
// another member; a catalog entry's scope dropped; a burst row without
// its count; the item's transition not logged.
func TestTheServersTranscriptDecodes(t *testing.T) {
	raw, err := os.ReadFile(serverTranscript)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	client, err := sse.New(sse.Options{URL: srv.URL + "/api/events", Authorizer: authForTests()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	welcomeRaw, err := client.Connect(ctx, sse.Subscription{Streams: []string{"blocks", "items." + fixtureItem}})
	if err != nil {
		t.Fatal(err)
	}

	w, err := decodeWelcome(welcomeRaw)
	if err != nil {
		t.Fatal(err)
	}
	wantScope := ScopeSummary{UserID: "018f0000-0000-7000-8000-0000000000a1", TeamID: "018f0000-0000-7000-8000-0000000000b2", Plan: "free"}
	if w.Scope != wantScope || w.ServerVersion != "1.2.3" {
		t.Errorf("welcome scope %+v, version %q", w.Scope, w.ServerVersion)
	}
	var ids []string
	for _, s := range w.Streams {
		if s.Scope == "" || s.Title == "" {
			t.Errorf("catalog entry %+v", s)
		}
		ids = append(ids, s.ID)
	}
	if want := []string{"blocks", "blocks.healing", "beacons", "commitments.subjects", "commitments.blocks",
		"entropy.nist", "entropy.stellar", "entropy.bitcoin", "entropy.drand", "items.team"}; !slices.Equal(ids, want) {
		t.Errorf("catalog %q", ids)
	}

	watching := newNewItemModel(nil, "", &activeScope{})
	watching.state = formWatching
	watching.created = &createdItem{ID: fixtureItem}

	for _, want := range []struct {
		kind, id string
		severity events.Severity
	}{
		{"block", "018f0000-0000-7000-8000-0000000000e5", events.SeverityNormal},
		{"item.processing", fixtureItem, events.SeverityNormal},
		{"block.burst", "3", events.SeverityBurst},
	} {
		msg := nextPush(t, client)
		var p events.Push
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			t.Fatal(err)
		}
		row := events.Project(time.Now(), p)
		if row.Kind != want.kind || row.ID != want.id || row.Severity != want.severity || row.When.Year() != 2026 {
			t.Errorf("row %+v, want kind %s id %s", row, want.kind, want.id)
		}
		watching.handlePush(msg)
	}
	if len(watching.transitions) != 1 || watching.transitions[0].state != "processing" {
		t.Errorf("transitions %+v", watching.transitions)
	}
}

// readServerRefusal returns one of the server's refusals as the client
// reads it.
func readServerRefusal(t *testing.T, name string) *jsonapi.APIError {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(serverRefusals, name))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return jsonapi.ErrorFromResponse(resp, body)
}

// Each refusal the server sends gets its diagnostic on the Connection
// pane: a refused credential or scope is an authentication failure, a
// rate limit or a full set of streams is rate limited, and a refusal of
// the request itself (an unknown stream, an Accept without an event
// stream) is a protocol mismatch, whose hint is to upgrade. Mutant
// killed: a 429 too_many_streams shown as a server error.
func TestTheServersRefusalsAreDiagnosed(t *testing.T) {
	want := map[string]connErrorKind{
		"400_unknown_stream.http":     connErrorProtocol,
		"401_unauthorized.http":       connErrorAuth,
		"403_forbidden_tenant.http":   connErrorAuth,
		"403_forbidden_watch.http":    connErrorAuth,
		"403_insufficient_scope.http": connErrorAuth,
		"406_not_acceptable.http":     connErrorProtocol,
		"429_rate_limited.http":       connErrorRateLimited,
		"429_too_many_streams.http":   connErrorRateLimited,
	}
	entries, err := os.ReadDir(serverRefusals)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if keys := slices.Sorted(maps.Keys(want)); !slices.Equal(names, keys) {
		t.Fatalf("fixtures %q, want %q", names, keys)
	}
	for _, name := range names {
		if got := classifyConnError(readServerRefusal(t, name)); got != want[name] {
			t.Errorf("%s classed %v, want %v", name, got, want[name])
		}
	}
}

// When a reopen is refused because of a watched item (the server's 403
// that names no header, as for an item deleted while the stream was
// down), the console reopens the stream without its item watches and the
// New Item pane says why its item stopped updating; a 403 with no watch
// in the set is still a hard failure. Mutant killed: a deleted watched
// item ending the console at the next reconnect.
func TestModel_ARefusedWatchIsDroppedOnReopen(t *testing.T) {
	refusal := readServerRefusal(t, "403_forbidden_watch.http")
	srv := startStreamServer(t)
	client, w := connectClient(t, srv, teamA)
	m := newModel(client, Options{EventsURL: srv.eventsURL(), APIURL: srv.apiURL()}, slog.New(slog.DiscardHandler))
	m.Update(welcomeMsg{Welcome: w})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.Update(ctx, func(s sse.Subscription) sse.Subscription {
		return s.With("blocks").With("items." + fixtureItem)
	}); err != nil {
		t.Fatal(err)
	}
	m.newItem.state = formWatching
	m.newItem.created = &createdItem{ID: fixtureItem}

	m.Update(refusedMsg{Err: refusal})
	if m.state == connFailed {
		t.Fatalf("a refused watch failed the console: %v", m.connErr)
	}
	msg := dropWatchesCmd(client, refusal)()
	dropped, ok := msg.(watchesDroppedMsg)
	if !ok {
		t.Fatalf("message %+v", msg)
	}
	m.Update(dropped)
	if s := client.Subscription(); s.Tenant != teamA || !slices.Equal(s.Streams, []string{"blocks"}) {
		t.Errorf("subscription %+v", s)
	}
	if m.state != connConnected || !strings.Contains(m.newItem.watchErr, refusal.Detail) {
		t.Errorf("state %v, watchErr %q", m.state, m.newItem.watchErr)
	}

	scope := readServerRefusal(t, "403_insufficient_scope.http")
	m.Update(refusedMsg{Err: scope})
	if m.state != connFailed || !errors.Is(m.connErr, scope) || classifyConnError(m.connErr) != connErrorAuth {
		t.Errorf("state %v, err %v", m.state, m.connErr)
	}
}

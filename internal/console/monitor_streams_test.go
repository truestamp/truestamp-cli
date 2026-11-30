// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package console

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/truestamp/truestamp-cli/internal/auth"
	"github.com/truestamp/truestamp-cli/internal/jsonapi"
	"github.com/truestamp/truestamp-cli/internal/sse"
)

// TestMain installs an API key as the process credential, which the
// JSON:API client (the New Item pane's create) requires, and which every
// request of these tests sends to a loopback server only.
func TestMain(m *testing.M) {
	auth.SetDefault(auth.APIKeyAuthorizer("test-key"))
	os.Exit(m.Run())
}

// lobbyCatalog is the stream catalog the server's welcome envelope
// carries for a signed-in scope with a team, in the server's order: the
// base streams of TruestampWeb.ConsoleStreams (@base_streams, in
// lib/truestamp_web/channels/console_streams.ex of truestamp-v2) and then
// items.team (catalog_for/1). Their scopes are the atoms the server
// serializes as strings.
var lobbyCatalog = []StreamMeta{
	{ID: "blocks", Scope: "global", Title: "Block lifecycle (created, committed)"},
	{ID: "blocks.healing", Scope: "global", Title: "Block healing transitions (forward / reverse)"},
	{ID: "beacons", Scope: "global", Title: "Beacons (public projection of new blocks)"},
	{ID: "commitments.subjects", Scope: "global_and_team", Title: "Commitments into blocks: every entropy observation's and the current team's items'"},
	{ID: "commitments.blocks", Scope: "global", Title: "Commitments of blocks into epochs on public chains (Stellar, Bitcoin)"},
	{ID: "entropy.nist", Scope: "global", Title: "NIST beacon entropy observations"},
	{ID: "entropy.stellar", Scope: "global", Title: "Stellar entropy observations"},
	{ID: "entropy.bitcoin", Scope: "global", Title: "Bitcoin entropy observations"},
	{ID: "entropy.drand", Scope: "global", Title: "drand entropy observations"},
	{ID: "items.team", Scope: "team", Title: "Items in current team"},
}

// streamServer is a loopback stand-in for the server's event stream,
// GET /api/events, and the JSON:API item create, POST /api/json/items. A
// stream is answered with the welcome (scope, the catalog, the server's
// version) and then held open, events written to the newest stream by
// push; refuse, when set, answers a stream request with a JSON:API error
// instead. Every stream request's streams and tenant are recorded.
type streamServer struct {
	srv *httptest.Server

	mu      sync.Mutex
	opened  []streamRequest
	frames  []chan string
	refuse  func(streams []string, tenant string) (status int, body string)
	create  func(w http.ResponseWriter, r *http.Request)
	creates int
}

type streamRequest struct {
	streams []string
	tenant  string
	done    <-chan struct{}
}

func startStreamServer(t *testing.T) *streamServer {
	t.Helper()
	s := &streamServer{}
	s.srv = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *streamServer) eventsURL() string { return s.srv.URL + "/api/events" }
func (s *streamServer) apiURL() string    { return s.srv.URL + "/api/json" }

func (s *streamServer) handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/json/items" {
		s.mu.Lock()
		s.creates++
		create := s.create
		s.mu.Unlock()
		create(w, r)
		return
	}
	var streams []string
	if q := r.URL.Query().Get("streams"); q != "" {
		streams = strings.Split(q, ",")
	}
	tenant := r.Header.Get("tenant")
	s.mu.Lock()
	refuse := s.refuse
	s.opened = append(s.opened, streamRequest{streams: streams, tenant: tenant, done: r.Context().Done()})
	s.mu.Unlock()
	if refuse != nil {
		if status, body := refuse(streams, tenant); status != 0 {
			w.Header().Set("Content-Type", "application/vnd.api+json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
			return
		}
	}
	team := tenant
	if team == "" {
		team = "019a3f2c-4e00-7a00-8b00-0000000000c3"
	}
	welcome, _ := json.Marshal(map[string]any{
		"scope":          map[string]any{"user_id": "019a3f2c-4e00-7a00-8b00-0000000000a1", "team_id": team, "plan": "free"},
		"streams":        lobbyCatalog,
		"active":         streams,
		"server_version": "0.1.0",
	}, json.Deterministic(true))
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "event: welcome\ndata: %s\n\n", welcome)
	w.(http.Flusher).Flush()
	frames := make(chan string)
	s.mu.Lock()
	s.frames = append(s.frames, frames)
	s.mu.Unlock()
	for {
		select {
		case <-r.Context().Done():
			return
		case f := <-frames:
			_, _ = io.WriteString(w, f)
			w.(http.Flusher).Flush()
		}
	}
}

// pushAtLayout is the server's "at" format: RFC 3339 in UTC with
// microseconds.
const pushAtLayout = "2006-01-02T15:04:05.000000Z"

// push writes a stream event to the newest stream as the server sends
// one: event "stream", an id derived from the record, and data {stream,
// kind, at, data}, with at the given time in the server's format.
func (s *streamServer) push(t *testing.T, stream, kind string, at time.Time, data map[string]any) {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"stream": stream, "kind": kind, "at": at.UTC().Format(pushAtLayout), "data": data}, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	frames := s.frames[len(s.frames)-1]
	s.mu.Unlock()
	select {
	case frames <- fmt.Sprintf("event: stream\nid: %s:%v:%s\ndata: %s\n\n", kind, data["id"], at.UTC().Format(pushAtLayout), payload):
	case <-time.After(5 * time.Second):
		t.Fatal("the newest stream is not open")
	}
}

func (s *streamServer) setRefuse(fn func(streams []string, tenant string) (int, string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refuse = fn
}

func (s *streamServer) setCreate(fn func(w http.ResponseWriter, r *http.Request)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.create = fn
}

// authForTests is the credential these tests' stream clients send.
func authForTests() auth.Authorizer { return auth.APIKeyAuthorizer("test-key") }

func (s *streamServer) requests() []streamRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.opened)
}

func (s *streamServer) createCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.creates
}

// connectClient opens a stream client on srv for team, as the console's
// first connect does (no streams), and returns it with the welcome.
func connectClient(t *testing.T, srv *streamServer, team string) (*sse.Client, Welcome) {
	t.Helper()
	client, err := sse.New(sse.Options{URL: srv.eventsURL(), Authorizer: authForTests()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := client.Connect(ctx, sse.Subscription{Tenant: team})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	w, err := decodeWelcome(raw)
	if err != nil {
		t.Fatalf("welcome: %v", err)
	}
	return client, w
}

// nextPush returns the client's next server event as the model gets it.
func nextPush(t *testing.T, client *sse.Client) pushMsg {
	t.Helper()
	select {
	case ev := <-client.Events():
		msg, ok := eventMsg(ev).(pushMsg)
		if !ok {
			t.Fatalf("event %+v is not a push", ev)
		}
		return msg
	case <-time.After(5 * time.Second):
		t.Fatal("no push within 5s")
	}
	return pushMsg{}
}

// commitmentRow is a commitment row as the server's console projection
// sends it (TruestampWeb.ConsoleProjector.project/1, in
// lib/truestamp_web/channels/console_projector.ex of truestamp-v2): one
// shape for the three kinds, the links a kind does not have null.
func commitmentRow(id, subjectKind string) map[string]any {
	row := map[string]any{
		"id": id, "subject_kind": subjectKind, "tree_kind": "block", "chain": nil,
		"item_id": nil, "entropy_observation_id": nil, "subject_block_id": nil,
		"tree_block_id": nil, "epoch_id": nil, "inserted_at": "2026-10-27T16:00:00.000000Z",
	}
	switch subjectKind {
	case "item":
		row["item_id"], row["tree_block_id"] = "019a3f2c-6a00-7c11-8e22-0f1e2d3c4b5a", "019a3f2c-5f00-7a00-8b00-000000000001"
	case "observation":
		row["entropy_observation_id"], row["tree_block_id"] = "019a3f2c-6900-7b22-9c33-1a2b3c4d5e6f", "019a3f2c-5f00-7a00-8b00-000000000001"
	case "block":
		row["tree_kind"], row["chain"] = "epoch", "bitcoin"
		row["subject_block_id"], row["epoch_id"] = "019a3f2c-5f00-7a00-8b00-000000000001", "019a3f2c-7000-7d44-8a55-6b7c8d9e0f12"
	}
	return row
}

// The Monitor asks for every stream of the server's catalog, the two
// commitment streams among them, by opening a stream for the whole
// catalog, and renders the one commitment event both emit,
// commitment.created, as a row naming its subject_kind: an item and an
// observation on commitments.subjects, a block on commitments.blocks
// (TruestampWeb.ConsoleStreams.classify/3). Each row is stamped one
// minute before the current time, inside the Monitor's retention, and a
// first event stamped an hour beyond the retention ages out. Mutants
// killed: subscribeAllStreams leaving any one catalog stream out (here
// commitments.subjects or commitments.blocks); compactKind without its
// commitment branch (all three rows "commitment"); evictAged with a
// cutoff that drops every event (no rows) or keeps every event (the aged
// event rendered as a fourth row).
func TestMonitor_FollowsTheServersCommitmentStreams(t *testing.T) {
	srv := startStreamServer(t)
	client, w := connectClient(t, srv, "")

	m := newMonitorModel(client, slog.New(slog.NewTextHandler(io.Discard, nil)))
	m.applyWelcome(w)
	cmd := m.subscribeAllStreams()
	if cmd == nil {
		t.Fatal("no stream was opened for the catalog")
	}
	m.Update(cmd())

	want := make([]string, 0, len(lobbyCatalog))
	for _, s := range lobbyCatalog {
		want = append(want, s.ID)
	}
	got := srv.requests()
	if len(got) != 2 || len(got[0].streams) != 0 || !slices.Equal(got[1].streams, want) {
		t.Fatalf("streams opened %+v; want an empty one, then one naming %q", got, want)
	}
	for _, id := range want {
		if !m.active[id] || m.pending[id] {
			t.Errorf("stream %s is not active, or still pending, once its stream opened", id)
		}
	}

	rows := []struct{ stream, id, subjectKind, wantKind string }{
		{"commitments.subjects", "019a3f2c-6b1e-7d40-9a51-3c2b1d0e4f61", "item", "commitment.item"},
		{"commitments.subjects", "019a3f2c-6b1e-7d40-9a51-3c2b1d0e4f62", "observation", "commitment.observation"},
		{"commitments.blocks", "019a3f2c-6b1e-7d40-9a51-3c2b1d0e4f63", "block", "commitment.block"},
	}
	deliver := func(stream, subjectKind, id string, at time.Time) {
		t.Helper()
		srv.push(t, stream, "commitment.created", at, commitmentRow(id, subjectKind))
		m.handlePush(nextPush(t, client))
	}
	deliver("commitments.subjects", "item", "019a3f2c-6b1e-7d40-9a51-3c2b1d0e4f60", time.Now().Add(-eventRetention-time.Hour))
	for _, r := range rows {
		deliver(r.stream, r.subjectKind, r.id, time.Now().Add(-time.Minute))
	}
	if len(m.events) != len(rows) {
		t.Fatalf("%d rows rendered; want %d", len(m.events), len(rows))
	}
	for i, r := range rows {
		e := m.events[i]
		if e.Kind != r.wantKind || e.RawKind != "commitment.created" || e.Stream != r.stream || e.ID != r.id {
			t.Errorf("row %d: kind %q, raw kind %q, stream %q, id %q; want %q, commitment.created, %q, %q",
				i, e.Kind, e.RawKind, e.Stream, e.ID, r.wantKind, r.stream, r.id)
		}
	}
}

// Toggling a stream off opens a stream for the set without it, the new
// one replacing the old once open; a toggle the server refuses rolls the
// checkbox back and keeps the stream that was open. Mutants killed: the
// toggle sending the stream it should remove; the rollback missing (the
// box shows a set the stream is not open for).
func TestMonitor_ToggleOpensTheNewStreamSet(t *testing.T) {
	srv := startStreamServer(t)
	client, w := connectClient(t, srv, "")
	m := newMonitorModel(client, slog.New(slog.NewTextHandler(io.Discard, nil)))
	m.applyWelcome(w)
	m.Update(m.subscribeAllStreams()())

	m.cursor = 0 // blocks
	m.Update(m.toggleCursor()())
	got := srv.requests()
	last := got[len(got)-1]
	if slices.Contains(last.streams, "blocks") || len(last.streams) != len(lobbyCatalog)-1 || m.active["blocks"] {
		t.Fatalf("toggle off opened %q, active %v", last.streams, m.active["blocks"])
	}
	select {
	case <-got[1].done:
	case <-time.After(5 * time.Second):
		t.Fatal("the replaced stream was not closed")
	}

	srv.setRefuse(func([]string, string) (int, string) {
		return http.StatusTooManyRequests, `{"errors":[{"status":"429","code":"rate_limited","detail":"too many streams"}]}`
	})
	m.Update(m.toggleCursor()())
	if m.active["blocks"] || m.pending["blocks"] {
		t.Errorf("a refused toggle left blocks active %v, pending %v", m.active["blocks"], m.pending["blocks"])
	}
	if s := client.Subscription().Streams; slices.Contains(s, "blocks") {
		t.Errorf("the client's subscription %q holds the refused stream", s)
	}
}

// The Detail Panel lists a commitment row's fields in the server's
// order of meaning: the kinds and the chain first, then the subject's
// and the tree's links, then the time. Mutant killed: orderedPayloadKeys
// without subject_kind, tree_kind and chain in its priority list (they
// sort last, alphabetically, among the links).
func TestOrderedPayloadKeys_CommitmentRow(t *testing.T) {
	t.Parallel()

	got := orderedPayloadKeys(commitmentRow("019a3f2c-6b1e-7d40-9a51-3c2b1d0e4f63", "block"), map[string]bool{"id": true})
	want := []string{
		"subject_kind", "tree_kind", "chain",
		"item_id", "entropy_observation_id", "subject_block_id", "tree_block_id", "epoch_id",
		"inserted_at",
	}
	if !slices.Equal(got, want) {
		t.Errorf("keys %q; want %q", got, want)
	}
}

// A Monitor toggle made while the New Item card watches an item the
// server now refuses (deleted, or no longer readable: a 403 that names no
// header) goes ahead without the watch, and the card says why its item
// stopped updating, whichever pane is active. A 403 naming the tenant is
// not taken for a watch refusal. Mutants killed: the refused toggle
// rolled back with the watch kept (every later toggle refused too); the
// retry keeping the watch; the reply reaching the Monitor only while it
// is the active pane.
func TestMonitor_AToggleDropsAWatchTheServerRefuses(t *testing.T) {
	const watched = "019a0000-0000-7000-8000-000000000001"
	refusal := readServerRefusal(t, "403_forbidden_watch.http")
	srv := startStreamServer(t)
	client, w := connectClient(t, srv, teamA)
	m := newModel(client, Options{EventsURL: srv.eventsURL(), APIURL: srv.apiURL()}, slog.New(slog.DiscardHandler))
	m.Update(welcomeMsg{Welcome: w})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.Update(ctx, func(s sse.Subscription) sse.Subscription {
		return s.With("blocks").With("items." + watched)
	}); err != nil {
		t.Fatal(err)
	}
	m.newItem.state = formWatching
	m.newItem.created = &createdItem{ID: watched}
	m.active = paneNewItem

	srv.setRefuse(func(streams []string, _ string) (int, string) {
		if slices.ContainsFunc(streams, isItemWatch) {
			return http.StatusForbidden, refusalBody(t, refusal)
		}
		return 0, ""
	})
	m.monitor.active["beacons"] = true
	m.monitor.pending["beacons"] = true
	m.Update(m.monitor.changeStreams(true, []string{"beacons"})())

	if s := client.Subscription().Streams; !slices.Equal(s, []string{"blocks", "beacons"}) {
		t.Errorf("subscription %q, want the toggle made without the watch", s)
	}
	if !m.monitor.active["beacons"] || m.monitor.pending["beacons"] {
		t.Errorf("toggle active %v, pending %v", m.monitor.active["beacons"], m.monitor.pending["beacons"])
	}
	if !strings.Contains(m.newItem.watchErr, refusal.Detail) {
		t.Errorf("watchErr %q", m.newItem.watchErr)
	}

	// A refused team is no watch refusal: the toggle is rolled back.
	srv.setRefuse(func([]string, string) (int, string) {
		return http.StatusForbidden, `{"errors":[{"status":"403","code":"forbidden","detail":"Invalid or unauthorized tenant specified","source":{"header":"tenant"}}]}`
	})
	m.monitor.active["entropy.nist"] = true
	m.monitor.pending["entropy.nist"] = true
	reply := m.monitor.changeStreams(true, []string{"entropy.nist"})().(subscribeReplyMsg)
	if reply.err == nil || reply.dropped != nil {
		t.Errorf("reply %+v", reply)
	}
}

// refusalBody is a refusal's JSON:API error document, as the server sends
// it.
func refusalBody(t *testing.T, e *jsonapi.APIError) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"errors": []map[string]any{{"status": "403", "code": e.Code, "detail": e.Detail}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

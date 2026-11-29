// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package console

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/truestamp/truestamp-cli/internal/jsonapi"
	"github.com/truestamp/truestamp-cli/internal/sse"
)

const (
	teamA = "019a3f2c-4e00-7a00-8b00-0000000000b2"
	teamB = "019a3f2c-4e00-7a00-8b00-0000000000b3"
)

// New Item creates the item over the JSON:API, with the claims text in
// the request byte for byte and the stream's team as the tenant header,
// shows what the server answered, and then adds the item's own stream to
// the event stream. Mutants killed: the create sent without the tenant
// header (the item lands in the server's default team); the claims
// re-encoded; the item's stream not added (no lifecycle); the answer's
// description or item code dropped.
func TestNewItem_CreatesOverTheJSONAPIAndWatches(t *testing.T) {
	srv := startStreamServer(t)
	client, _ := connectClient(t, srv, teamA)
	claims := buildClaimsText(formModeExternal, "Doc", "a description", strings.Repeat("ab", 32), "sha256")
	srv.setCreate(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.Header.Get("tenant") != teamA || r.Header.Get("Authorization") != "Bearer test-key" ||
			string(body) != `{"data":{"type":"item","attributes":{"claims":`+string(claims)+`}}}` {
			t.Errorf("create %s tenant %q auth %q body %s", r.Method, r.Header.Get("tenant"), r.Header.Get("Authorization"), body)
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"data":{"id":"019a0000-0000-7000-8000-000000000001","type":"item","attributes":{`+
			`"state":"created","display_name":"Doc","claims":{"name":"Doc","description":"a description","hash":"`+strings.Repeat("ab", 32)+`","hash_type":"sha256"},`+
			`"claims_hash":"ch","claims_jcs":"{\"name\":\"Doc\"}","item_hash":"ih","item_code":"WX495M26THGQBJ68"}}}`)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	reply := createAndWatch(ctx, client, srv.apiURL(), teamA, claims)
	if reply.err != nil || reply.watchErr != "" {
		t.Fatalf("reply %+v", reply)
	}
	want := createdItem{ID: "019a0000-0000-7000-8000-000000000001", State: "created", Name: "Doc", Description: "a description",
		Hash: strings.Repeat("ab", 32), HashType: "sha256", ClaimsHash: "ch", ItemHash: "ih", ItemCode: "WX495M26THGQBJ68", ClaimsJCS: `{"name":"Doc"}`}
	if *reply.item != want {
		t.Errorf("item %+v\nwant %+v", *reply.item, want)
	}
	got := srv.requests()
	if last := got[len(got)-1]; !slices.Equal(last.streams, []string{"items." + want.ID}) || last.tenant != teamA {
		t.Errorf("watch opened %q for %q", last.streams, last.tenant)
	}

	// The item's lifecycle arrives on its stream and is logged by the pane.
	m := newNewItemModel(client, srv.apiURL(), &activeScope{TeamID: teamA})
	m.Update(reply)
	srv.push(t, "items."+want.ID, "item.updated", time.Now(), map[string]any{"id": want.ID, "state": "committed"})
	m.handlePush(nextPush(t, client))
	if len(m.transitions) != 2 || m.transitions[1].state != "committed" {
		t.Errorf("transitions %+v", m.transitions)
	}

	// Starting a fresh form stops following the item.
	if cmd := m.unwatchCmd(want.ID); cmd == nil || cmd() != nil {
		t.Fatal("no unwatch")
	}
	got = srv.requests()
	if last := got[len(got)-1]; len(last.streams) != 0 {
		t.Errorf("after the unwatch the stream asks for %q", last.streams)
	}
}

// The claims are checked as `truestamp items create` checks them before
// anything is sent: the strict reader refuses an integer in J5's gap and
// a repeated member name, and the service's number-length limit is held.
// Mutants killed: the strict read skipped; items.CheckNumberLengths
// skipped; either check made after the request.
func TestNewItem_ChecksTheClaimsBeforeSending(t *testing.T) {
	srv := startStreamServer(t)
	srv.setCreate(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	for _, claims := range []string{
		`{"name":"Doc","n":9007199254740993}`,
		`{"name":"Doc","name":"Other"}`,
		`{"name":"Doc","n":1` + strings.Repeat("0", 1100) + `}`,
	} {
		reply := createAndWatch(context.Background(), nil, srv.apiURL(), teamA, []byte(claims))
		if reply.err == nil {
			t.Errorf("claims %.60s… were not refused", claims)
		}
	}
	if n := srv.createCount(); n != 0 {
		t.Errorf("%d creates sent", n)
	}
}

// A created item whose stream cannot be added is still shown, with why
// its transitions will not arrive. Mutant killed: a failed watch taken
// for a failed create.
func TestNewItem_AFailedWatchKeepsTheItem(t *testing.T) {
	srv := startStreamServer(t)
	client, _ := connectClient(t, srv, teamA)
	srv.setCreate(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"data":{"id":"019a0000-0000-7000-8000-000000000002","type":"item","attributes":{"state":"created","display_name":"Doc"}}}`)
	})
	srv.setRefuse(func(streams []string, _ string) (int, string) {
		return http.StatusForbidden, `{"errors":[{"status":"403","code":"forbidden","detail":"cannot watch that item"}]}`
	})
	reply := createAndWatch(context.Background(), client, srv.apiURL(), teamA, []byte(`{"name":"Doc"}`))
	if reply.err != nil || reply.item == nil || !strings.Contains(reply.watchErr, "cannot watch that item") {
		t.Fatalf("reply %+v", reply)
	}
	m := newNewItemModel(client, srv.apiURL(), &activeScope{})
	m.Update(reply)
	if view := m.View(200, 60); !strings.Contains(view, "Live updates for this item are unavailable") {
		t.Errorf("view:\n%s", view)
	}
}

// A team switch opens the stream for the new team, with the stream set
// kept, and persists the team only once that stream opened; a refusal is
// told with the server's code and detail and persists nothing. Mutants
// killed: the team persisted before (or without) the stream opening; the
// tenant header not sent; the refusal's code dropped.
func TestTeams_SwitchReopensTheStreamForTheTeam(t *testing.T) {
	var persisted []string
	saved := persistTeamSelection
	persistTeamSelection = func(id string) error { persisted = append(persisted, id); return nil }
	t.Cleanup(func() { persistTeamSelection = saved })

	srv := startStreamServer(t)
	client, _ := connectClient(t, srv, teamA)
	if _, err := client.Update(context.Background(), func(s sse.Subscription) sse.Subscription { return s.With("blocks") }); err != nil {
		t.Fatal(err)
	}
	pane := newTeamModel(srv.apiURL(), &activeScope{TeamID: teamA}, client)

	msg := pane.switchCmd(teamRow{TeamID: teamB, Name: "Engineering"})()
	switched, ok := msg.(teamSwitchedMsg)
	if !ok || switched.Welcome.Scope.TeamID != teamB || switched.Notice != "Switched to Engineering" {
		t.Fatalf("message %+v", msg)
	}
	got := srv.requests()
	if last := got[len(got)-1]; last.tenant != teamB || !slices.Equal(last.streams, []string{"blocks"}) {
		t.Errorf("switch opened %q for %q", last.streams, last.tenant)
	}
	if !slices.Equal(persisted, []string{teamB}) {
		t.Errorf("persisted %q", persisted)
	}

	srv.setRefuse(func(_ []string, tenant string) (int, string) {
		if tenant == teamA {
			return http.StatusForbidden, `{"errors":[{"status":"403","code":"forbidden","detail":"not a member","source":{"header":"tenant"}}]}`
		}
		return 0, ""
	})
	msg = pane.switchCmd(teamRow{TeamID: teamA, Name: "Old"})()
	if failed, ok := msg.(teamSwitchFailedMsg); !ok || failed.Code != "forbidden" || failed.Message != "not a member" {
		t.Fatalf("message %+v", msg)
	}
	if len(persisted) != 1 || client.Subscription().Tenant != teamB {
		t.Errorf("a refused switch persisted %q, subscription %+v", persisted, client.Subscription())
	}
}

// When the server refuses the new team's stream for an item watch, not
// for the team, the switch goes ahead without the item watches, and the
// New Item card says why its item no longer updates. Mutants killed: the
// watch kept (the switch refused); the refusal not passed on (the card
// silent).
func TestTeams_SwitchDropsItemWatchesTheNewTeamRefuses(t *testing.T) {
	saved := persistTeamSelection
	persistTeamSelection = func(string) error { return nil }
	t.Cleanup(func() { persistTeamSelection = saved })

	srv := startStreamServer(t)
	client, _ := connectClient(t, srv, teamA)
	if _, err := client.Update(context.Background(), func(s sse.Subscription) sse.Subscription {
		return s.With("items.team").With("items.019a0000-0000-7000-8000-000000000001")
	}); err != nil {
		t.Fatal(err)
	}
	srv.setRefuse(func(streams []string, tenant string) (int, string) {
		if tenant == teamB && slices.ContainsFunc(streams, isItemWatch) {
			return http.StatusForbidden, `{"errors":[{"status":"403","code":"forbidden","detail":"cannot watch that item"}]}`
		}
		return 0, ""
	})
	m := newModel(client, Options{EventsURL: srv.eventsURL(), APIURL: srv.apiURL()}, slog.New(slog.DiscardHandler))
	m.newItem.state = formWatching
	m.newItem.created = &createdItem{ID: "019a0000-0000-7000-8000-000000000001"}
	msg := m.team.switchCmd(teamRow{TeamID: teamB})()
	switched, ok := msg.(teamSwitchedMsg)
	if !ok || switched.WatchesDropped == nil {
		t.Fatalf("message %+v", msg)
	}
	if s := client.Subscription(); s.Tenant != teamB || !slices.Equal(s.Streams, []string{"items.team"}) {
		t.Errorf("subscription %+v", s)
	}
	m.Update(switched)
	if !strings.Contains(m.newItem.watchErr, "cannot watch that item") {
		t.Errorf("watchErr %q", m.newItem.watchErr)
	}

	// A switch whose watches the new team accepts tells the card nothing.
	srv.setRefuse(nil)
	if _, err := client.Update(context.Background(), func(s sse.Subscription) sse.Subscription {
		return s.With("items.019a0000-0000-7000-8000-000000000001")
	}); err != nil {
		t.Fatal(err)
	}
	if switched, ok := m.team.switchCmd(teamRow{TeamID: teamA})().(teamSwitchedMsg); !ok || switched.WatchesDropped != nil {
		t.Errorf("message %+v", switched)
	}
}

// When the server refuses to reopen the stream for the team (the
// membership was lost), the root model reopens it for the default team
// and the Teams pane says why. Mutant killed: the tenant refusal taken
// as a hard failure.
func TestModel_ALostTeamFallsBackToTheDefaultTeam(t *testing.T) {
	srv := startStreamServer(t)
	client, w := connectClient(t, srv, teamA)
	m := newModel(client, Options{EventsURL: srv.eventsURL(), APIURL: srv.apiURL()}, slog.New(slog.DiscardHandler))
	m.Update(welcomeMsg{Welcome: w})
	if m.scope.TeamID != teamA {
		t.Fatalf("scope %+v", m.scope)
	}

	refusal := &jsonapi.APIError{Status: http.StatusForbidden, Code: "forbidden", Detail: "not a member", Header: "tenant"}
	m.Update(refusedMsg{Err: refusal})
	if m.state == connFailed || m.active != paneTeam {
		t.Fatalf("state %v, pane %v", m.state, m.active)
	}
	msg := m.team.dropTenantCmd(teamA, refusal)()
	switched, ok := msg.(teamSwitchedMsg)
	if !ok || !switched.NoticeError || !strings.Contains(switched.Notice, teamA) {
		t.Fatalf("message %+v", msg)
	}
	m.Update(switched)
	if m.scope.TeamID == teamA || m.scope.TeamID == "" || m.state != connConnected || client.Subscription().Tenant != "" {
		t.Errorf("scope %+v, state %v, subscription %+v", m.scope, m.state, client.Subscription())
	}

	// Any other refusal is a hard failure with its diagnostic.
	m.Update(refusedMsg{Err: &jsonapi.APIError{Status: http.StatusBadRequest, Detail: "unknown stream"}})
	if m.state != connFailed || m.active != paneConnection || classifyConnError(m.connErr) != connErrorProtocol {
		t.Errorf("state %v, pane %v, kind %v", m.state, m.active, classifyConnError(m.connErr))
	}
}

// The first connect opens the stream for the configured team, and falls
// back to the default team, with the refusal told on the Teams pane, when
// the server refuses that team. Mutant killed: a refused team ending the
// console.
func TestConnect_FallsBackWhenTheTeamIsRefused(t *testing.T) {
	srv := startStreamServer(t)
	srv.setRefuse(func(_ []string, tenant string) (int, string) {
		if tenant == teamA {
			return http.StatusForbidden, `{"errors":[{"status":"403","code":"forbidden","detail":"not a member","source":{"header":"tenant"}}]}`
		}
		return 0, ""
	})
	client, err := sse.New(sse.Options{URL: srv.eventsURL(), Authorizer: authForTests()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	msgs := connect(context.Background(), client, teamA, slog.New(slog.DiscardHandler))
	if len(msgs) != 2 {
		t.Fatalf("messages %+v", msgs)
	}
	if failed, ok := msgs[0].(teamSwitchFailedMsg); !ok || failed.TeamID != teamA || failed.Code != "forbidden" {
		t.Errorf("first message %+v", msgs[0])
	}
	if _, ok := msgs[1].(welcomeMsg); !ok {
		t.Errorf("second message %+v", msgs[1])
	}
}

// The client's events map onto the model's messages. Mutants killed: a
// sentinel passed through as a push; the reconnect attempt not decoded.
func TestEventMsg(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		ev   sse.Event
		want any
	}{
		{sse.Event{Name: sse.ReconnectedEvent}, rejoinedMsg{}},
		{sse.Event{Name: sse.ReconnectingEvent, Data: []byte(`{"attempt":3,"next_attempt_at":"2026-11-28T10:00:00Z"}`)}, reconnectingMsg{Attempt: 3, NextAttemptAt: at}},
		{sse.Event{Name: sse.TokenRefreshEvent}, tokenRefreshingMsg{}},
		{sse.Event{Name: sse.AuthFailedEvent, Data: []byte(`{"reason":"revoked"}`)}, authFailedMsg{Reason: "revoked"}},
	}
	for _, tc := range cases {
		got := eventMsg(tc.ev)
		if r, ok := got.(reconnectingMsg); ok {
			if want := tc.want.(reconnectingMsg); r.Attempt != want.Attempt || !r.NextAttemptAt.Equal(want.NextAttemptAt) {
				t.Errorf("%s: %+v", tc.ev.Name, got)
			}
			continue
		}
		if got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.ev.Name, got, tc.want)
		}
	}
	refusal := errors.New("refused")
	if got, ok := eventMsg(sse.Event{Name: sse.RefusedEvent, Err: refusal}).(refusedMsg); !ok || got.Err != refusal {
		t.Errorf("refused: %+v", got)
	}
	if got, ok := eventMsg(sse.Event{Name: sse.StreamEvent, Data: []byte(`{}`)}).(pushMsg); !ok || got.Event != "stream" {
		t.Errorf("stream: %+v", got)
	}
}

// Every auth_failed reason is an authentication failure on the
// Connection pane, and the header clock is the server's time once a
// stream has opened. Mutants killed: an auth failure classed as unknown;
// the clock shown before any stream opened.
func TestModel_AuthFailureAndClock(t *testing.T) {
	for _, reason := range []string{"session_expired", "unauthorized", "revoked"} {
		if k := classifyConnError(authFailure(reason)); k != connErrorAuth {
			t.Errorf("%s: kind %v", reason, k)
		}
	}

	client, err := sse.New(sse.Options{URL: "http://127.0.0.1:1/api/events", Authorizer: authForTests()})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	m := newModel(client, Options{}, slog.New(slog.DiscardHandler))
	if got := m.clockText(); got != "" {
		t.Errorf("clock %q before any stream opened", got)
	}
	srv := startStreamServer(t)
	connected, _ := connectClient(t, srv, "")
	m.client = connected
	if got := m.clockText(); len(got) != len("2006-01-02T15:04:05Z") || !strings.HasSuffix(got, "Z") {
		t.Errorf("clock %q", got)
	}
}

// The Connection pane counts each push under the kind its waterfall row
// shows, and a push the Monitor cannot read is not counted. Mutants
// killed: every push counted under the stream's event name ("stream");
// the server's raw kind counted in place of the shown one; an unreadable
// push counted.
func TestModel_CountsPushesByKind(t *testing.T) {
	t.Parallel()

	client, err := sse.New(sse.Options{URL: "http://127.0.0.1:1/api/events", Authorizer: authForTests()})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	m := newModel(client, Options{}, slog.New(slog.DiscardHandler))

	push := func(stream, kind, data string) pushMsg {
		return pushMsg{Event: sse.StreamEvent, Payload: []byte(
			`{"stream":"` + stream + `","kind":"` + kind + `","at":"2026-11-29T15:00:00Z","data":` + data + `}`)}
	}
	block := push("blocks", "block.created",
		`{"id":"019dd4a0-6a10-7c3e-9b2f-5d8e1a7c4b30","state":"finalized","block_hash":"f4b30a22"}`)
	stellar := push("entropy.stellar", "entropy.created",
		`{"id":"019dd4a0-6d48-7f63-8ae5-2a8b4dbf7c39","source":"entropy_stellar","state":"created","observation_hash":"812c6486"}`)
	unreadable := pushMsg{Event: sse.StreamEvent, Payload: []byte(`not json`)}
	for _, msg := range []pushMsg{block, stellar, block, unreadable} {
		m.Update(msg)
	}

	if want := map[string]int{"block.finalized": 2, "entropy.stellar": 1}; !maps.Equal(m.connection.pushCounts, want) {
		t.Errorf("push counts %v, want %v", m.connection.pushCounts, want)
	}
	if out := stripANSI(m.connection.renderPushCountsSection()); !strings.Contains(out, "Push counts by kind") {
		t.Errorf("push counts section:\n%s", out)
	}
}

// The watched item's deletion is logged, removes the item's stream from
// the event stream (the server would refuse the watch on the next open)
// and says so on the card (which also keeps a fresh form from sending a
// second unwatch). Mutants killed: the watch kept after the deletion; the deletion
// not shown on the card.
func TestNewItem_ADeletedItemIsUnwatched(t *testing.T) {
	const id = "019a0000-0000-7000-8000-000000000001"
	srv := startStreamServer(t)
	client, _ := connectClient(t, srv, teamA)
	if _, err := client.Update(context.Background(), func(s sse.Subscription) sse.Subscription {
		return s.With("blocks").With(itemStream(id))
	}); err != nil {
		t.Fatal(err)
	}
	m := newNewItemModel(client, srv.apiURL(), &activeScope{TeamID: teamA})
	m.state = formWatching
	m.created = &createdItem{ID: id}

	srv.push(t, itemStream(id), "item.deleted", time.Now(), map[string]any{"id": id})
	cmd := m.handlePush(nextPush(t, client))
	if cmd == nil || m.watchErr != "the item was deleted" || len(m.transitions) != 1 || m.transitions[0].kind != "item.deleted" {
		t.Fatalf("cmd %v, watchErr %q, transitions %+v", cmd != nil, m.watchErr, m.transitions)
	}
	cmd()
	if s := client.Subscription().Streams; !slices.Equal(s, []string{"blocks"}) {
		t.Errorf("subscription %q after the deletion", s)
	}
}

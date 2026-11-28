// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package sse

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/truestamp/truestamp-cli/internal/auth"
	"github.com/truestamp/truestamp-cli/internal/jsonapi"
)

// welcomeData is a welcome as the server sends it.
const welcomeData = `{"scope":{"user_id":"u1","team_id":"t1","plan":"free"},"streams":[{"id":"blocks","scope":"global","title":"Blocks"}],"active":[],"server_version":"0.1.0"}`

// fakeAuth is an auth.Authorizer whose token is "tok-<refreshes>".
type fakeAuth struct {
	mode auth.Mode

	mu         sync.Mutex
	refreshes  int
	expiry     time.Time
	dead       bool // ForceRefresh and Authorize answer ErrSessionExpired
	afterFresh time.Duration
}

func (a *fakeAuth) Mode() auth.Mode { return a.mode }

func (a *fakeAuth) Authorize(_ context.Context, req *http.Request) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.dead {
		return auth.ErrSessionExpired
	}
	req.Header.Set("Authorization", fmt.Sprintf("Bearer tok-%d", a.refreshes))
	return nil
}

func (a *fakeAuth) ForceRefresh(context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.dead {
		return auth.ErrSessionExpired
	}
	a.refreshes++
	a.expiry = time.Now().Add(a.afterFresh)
	return nil
}

func (a *fakeAuth) AccessTokenExpiry() time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.expiry
}

func (a *fakeAuth) refreshCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.refreshes
}

// request is what the test server saw of one stream request.
type request struct {
	header http.Header
	query  string
	done   <-chan struct{}
}

// testServer is a loopback event stream server. serve answers request n
// (from 0); returning from it ends the response.
type testServer struct {
	srv   *httptest.Server
	serve func(n int, w *writer, r *http.Request)

	mu   sync.Mutex
	reqs []request
	seen chan int
}

func startServer(t *testing.T, serve func(n int, w *writer, r *http.Request)) *testServer {
	t.Helper()
	s := &testServer{serve: serve, seen: make(chan int, 64)}
	s.srv = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		n := len(s.reqs)
		s.reqs = append(s.reqs, request{header: r.Header.Clone(), query: r.URL.Query().Get("streams"), done: r.Context().Done()})
		s.mu.Unlock()
		s.seen <- n
		s.serve(n, &writer{rw: rw}, r)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *testServer) url() string { return s.srv.URL + "/api/events" }

func (s *testServer) request(n int) request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reqs[n]
}

func (s *testServer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.reqs)
}

// waitRequest waits for request n to arrive.
func (s *testServer) waitRequest(t *testing.T, n int) request {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for s.count() <= n {
		select {
		case <-s.seen:
		case <-deadline:
			t.Fatalf("request %d never arrived", n)
		}
	}
	return s.request(n)
}

// writer writes the event stream format.
type writer struct{ rw http.ResponseWriter }

func (w *writer) open() {
	w.rw.Header().Set("Content-Type", "text/event-stream")
	w.rw.Header().Set("Cache-Control", "no-store")
	w.rw.WriteHeader(http.StatusOK)
	w.flush()
}

func (w *writer) raw(text string) {
	_, _ = w.rw.Write([]byte(text))
	w.flush()
}

func (w *writer) event(name, id, data string) {
	text := "event: " + name + "\n"
	if id != "" {
		text += "id: " + id + "\n"
	}
	w.raw(text + "data: " + data + "\n\n")
}

func (w *writer) welcome() {
	w.open()
	w.event("welcome", "", welcomeData)
}

func (w *writer) flush() {
	if f, ok := w.rw.(http.Flusher); ok {
		f.Flush()
	}
}

// refuse answers with a JSON:API error document.
func (w *writer) refuse(status int, code, detail, header string) {
	source := ""
	if header != "" {
		source = `,"source":{"header":"` + header + `"}`
	}
	w.rw.Header().Set("Content-Type", "application/vnd.api+json")
	w.rw.WriteHeader(status)
	_, _ = fmt.Fprintf(w.rw, `{"errors":[{"status":"%d","code":"%s","detail":"%s"%s}]}`, status, code, detail, source)
}

// hold keeps the response open until the client goes away.
func hold(r *http.Request) { <-r.Context().Done() }

// fastOptions are options with short waits, for tests.
func fastOptions(url string, azr auth.Authorizer) Options {
	return Options{
		URL:         url,
		Authorizer:  azr,
		Backoff:     []time.Duration{10 * time.Millisecond, 20 * time.Millisecond},
		IdleTimeout: 5 * time.Second,
		OpenTimeout: 2 * time.Second,
	}
}

func newClient(t *testing.T, opts Options) *Client {
	t.Helper()
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func apiKey() *fakeAuth { return &fakeAuth{mode: auth.ModeAPIKey} }

// next returns the client's next event.
func next(t *testing.T, c *Client) Event {
	t.Helper()
	select {
	case ev := <-c.Events():
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("no event within 5s")
	}
	return Event{}
}

// nextNot returns the next event not named skip.
func nextNot(t *testing.T, c *Client, skip string) Event {
	t.Helper()
	for {
		if ev := next(t, c); ev.Name != skip {
			return ev
		}
	}
}

func connect(t *testing.T, c *Client, sub Subscription) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	w, err := c.Connect(ctx, sub)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	return w
}

// The request carries the credential as a Bearer header, the team as the
// tenant header, the streams as one comma-separated query parameter and
// asks for an event stream; Connect returns the welcome, and the clock
// offset is read from the response's Date header. An empty stream set
// sends no streams parameter. Mutants killed: the tenant header not sent;
// the streams joined some other way; the credential sent in the URL; the
// Date header ignored.
func TestConnectSendsTheRequestAndReturnsTheWelcome(t *testing.T) {
	t.Parallel()

	ahead := time.Hour
	srv := startServer(t, func(_ int, w *writer, r *http.Request) {
		w.rw.Header().Set("Date", time.Now().Add(ahead).UTC().Format(http.TimeFormat))
		w.welcome()
		hold(r)
	})
	c := newClient(t, fastOptions(srv.url(), apiKey()))
	got := connect(t, c, Subscription{Streams: []string{"blocks", "items.team"}, Tenant: "team-1"})
	if string(got) != welcomeData {
		t.Errorf("welcome %s", got)
	}
	req := srv.request(0)
	if req.header.Get("Authorization") != "Bearer tok-0" || req.header.Get("tenant") != "team-1" ||
		req.header.Get("Accept") != "text/event-stream" || req.query != "blocks,items.team" {
		t.Errorf("request headers %v, streams %q", req.header, req.query)
	}
	offset, ok := c.ClockOffset()
	if !ok || offset < ahead-2*time.Second || offset > ahead+2*time.Second {
		t.Errorf("clock offset %v %v, want about %v", offset, ok, ahead)
	}

	// Every stream of a client names it with one Console-Session value, of
	// the 16 to 64 [A-Za-z0-9_-] characters the server takes; another
	// client's differs. Mutants killed: the header dropped, or made anew
	// per stream.
	session := req.header.Get("Console-Session")
	if !regexp.MustCompile(`\A[0-9a-f]{32}\z`).MatchString(session) {
		t.Errorf("Console-Session %q, want 32 hex digits", session)
	}
	if _, err := c.Update(context.Background(), func(s Subscription) Subscription { return s.Without("blocks") }); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got := srv.waitRequest(t, 1).header.Get("Console-Session"); got != session {
		t.Errorf("second stream's Console-Session %q, want the first's %q", got, session)
	}

	srv2 := startServer(t, func(_ int, w *writer, r *http.Request) {
		if _, ok := r.URL.Query()["streams"]; ok {
			w.refuse(http.StatusBadRequest, "invalid", "empty streams", "")
			return
		}
		w.welcome()
		hold(r)
	})
	c2 := newClient(t, fastOptions(srv2.url(), apiKey()))
	connect(t, c2, Subscription{})
	if h := srv2.request(0).header.Get("tenant"); h != "" {
		t.Errorf("tenant header %q sent for no team", h)
	}
	if h := srv2.request(0).header.Get("Console-Session"); h == session {
		t.Errorf("another client sent the same Console-Session %q", h)
	}
}

// Server events are delivered in order with their ids, an event whose id
// was seen before is dropped, comments are not events, and an event
// without an id is never taken for a repeat. Mutants killed: the dedupe
// removed (the repeat delivered); ids compared on the empty id (the
// second id-less event dropped).
func TestEventsAreDeliveredOnceByID(t *testing.T) {
	t.Parallel()

	srv := startServer(t, func(_ int, w *writer, r *http.Request) {
		w.welcome()
		w.raw(": ping\n\n")
		w.event("stream", "a", `{"n":1}`)
		w.event("stream", "a", `{"n":1}`)
		w.event("stream", "", `{"n":2}`)
		w.event("stream", "", `{"n":3}`)
		w.event("stream", "b", `{"n":4}`)
		hold(r)
	})
	c := newClient(t, fastOptions(srv.url(), apiKey()))
	connect(t, c, Subscription{})
	for _, want := range []string{`{"n":1}`, `{"n":2}`, `{"n":3}`, `{"n":4}`} {
		if ev := next(t, c); ev.Name != StreamEvent || string(ev.Data) != want {
			t.Fatalf("event %+v, want data %s", ev, want)
		}
	}
}

// A stream that ends is reopened for the same subscription after the
// backoff: a reconnecting event names the attempt and when it is made,
// and a rejoined event carrying the new welcome comes before the new
// stream's events. Mutants killed: the subscription not kept across the
// reconnect; rejoined sent after the new stream's first event; no
// reconnecting event.
func TestAStreamThatEndsIsReopened(t *testing.T) {
	t.Parallel()

	srv := startServer(t, func(n int, w *writer, r *http.Request) {
		w.welcome()
		if n == 0 {
			return
		}
		w.event("stream", "x", `{"after":true}`)
		hold(r)
	})
	c := newClient(t, fastOptions(srv.url(), apiKey()))
	connect(t, c, Subscription{Streams: []string{"blocks"}, Tenant: "team-1"})

	ev := next(t, c)
	if ev.Name != ReconnectingEvent {
		t.Fatalf("event %+v, want reconnecting", ev)
	}
	var r struct {
		Attempt       int    `json:"attempt"`
		NextAttemptAt string `json:"next_attempt_at"`
	}
	if err := json.Unmarshal(ev.Data, &r); err != nil || r.Attempt != 1 || r.NextAttemptAt == "" {
		t.Errorf("reconnecting data %s: %v", ev.Data, err)
	}
	if ev := next(t, c); ev.Name != ReconnectedEvent || string(ev.Data) != welcomeData {
		t.Fatalf("event %+v, want rejoined with the welcome", ev)
	}
	if ev := next(t, c); ev.Name != StreamEvent || string(ev.Data) != `{"after":true}` {
		t.Fatalf("event %+v, want the new stream's event", ev)
	}
	if req := srv.request(1); req.query != "blocks" || req.header.Get("tenant") != "team-1" {
		t.Errorf("reopened for streams %q tenant %q", req.query, req.header.Get("tenant"))
	}
}

// A stream that sends nothing, not even a ping, for the idle timeout is
// ended and reopened. Mutant killed: the idle timer never armed (the
// silent stream is held forever).
func TestASilentStreamIsReopened(t *testing.T) {
	t.Parallel()

	srv := startServer(t, func(_ int, w *writer, r *http.Request) {
		w.welcome()
		hold(r)
	})
	opts := fastOptions(srv.url(), apiKey())
	opts.IdleTimeout = 150 * time.Millisecond
	c := newClient(t, opts)
	connect(t, c, Subscription{})
	req0 := srv.request(0)
	srv.waitRequest(t, 1)
	select {
	case <-req0.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the silent stream was not closed")
	}
	if ev := next(t, c); ev.Name != ReconnectingEvent {
		t.Fatalf("event %+v, want reconnecting", ev)
	}
}

// Pings keep a stream open past the idle timeout. Mutant killed: the
// idle timer not reset by bytes read.
func TestPingsKeepAStreamOpen(t *testing.T) {
	t.Parallel()

	srv := startServer(t, func(_ int, w *writer, r *http.Request) {
		w.welcome()
		tick := time.NewTicker(40 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-tick.C:
				w.raw(": ping\n\n")
			}
		}
	})
	opts := fastOptions(srv.url(), apiKey())
	opts.IdleTimeout = 150 * time.Millisecond
	c := newClient(t, opts)
	connect(t, c, Subscription{})
	time.Sleep(500 * time.Millisecond)
	if n := srv.count(); n != 1 {
		t.Errorf("%d requests; the pinged stream was reopened", n)
	}
}

// A 401 to an OAuth credential is answered by one forced refresh and a
// second request with the new token; a 401 to an API key is not retried.
// Mutants killed: no refresh on a 401; the refresh retried without limit;
// an API key retried.
func TestA401RefreshesTheOAuthTokenOnce(t *testing.T) {
	t.Parallel()

	srv := startServer(t, func(_ int, w *writer, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-1" {
			w.refuse(http.StatusUnauthorized, "unauthorized", "expired token", "")
			return
		}
		w.welcome()
		hold(r)
	})
	oauth := &fakeAuth{mode: auth.ModeOAuth, afterFresh: time.Hour}
	c := newClient(t, fastOptions(srv.url(), oauth))
	connect(t, c, Subscription{})
	if n, r := srv.count(), oauth.refreshCount(); n != 2 || r != 1 {
		t.Errorf("%d requests, %d refreshes; want 2 and 1", n, r)
	}

	keySrv := startServer(t, func(_ int, w *writer, _ *http.Request) {
		w.refuse(http.StatusUnauthorized, "unauthorized", "bad key", "")
	})
	kc := newClient(t, fastOptions(keySrv.url(), apiKey()))
	_, err := kc.Connect(context.Background(), Subscription{})
	var apiErr *jsonapi.APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusUnauthorized || apiErr.Detail != "bad key" || keySrv.count() != 1 {
		t.Errorf("Connect: %v after %d requests", err, keySrv.count())
	}
}

// When the credential can no longer open a stream the client sends
// auth_failed with the reason and stops: a dead OAuth session, a
// credential the server refuses on a reopen, and a revocation the server
// announces on the stream. Mutants killed: a dead session retried; a 401
// on a reopen retried; the revoked event ignored.
func TestAuthFailedStopsReconnecting(t *testing.T) {
	t.Parallel()

	reason := func(t *testing.T, ev Event) string {
		t.Helper()
		var d struct {
			Reason string `json:"reason"`
		}
		if ev.Name != AuthFailedEvent || json.Unmarshal(ev.Data, &d) != nil {
			t.Fatalf("event %+v, want auth_failed", ev)
		}
		return d.Reason
	}

	t.Run("dead session", func(t *testing.T) {
		t.Parallel()
		oauth := &fakeAuth{mode: auth.ModeOAuth, afterFresh: time.Hour}
		srv := startServer(t, func(n int, w *writer, r *http.Request) {
			w.welcome()
			oauth.mu.Lock()
			oauth.dead = true
			oauth.mu.Unlock()
		})
		c := newClient(t, fastOptions(srv.url(), oauth))
		connect(t, c, Subscription{})
		if got := reason(t, nextNot(t, c, ReconnectingEvent)); got != "session_expired" {
			t.Errorf("reason %q", got)
		}
	})

	t.Run("refused on reopen", func(t *testing.T) {
		t.Parallel()
		srv := startServer(t, func(n int, w *writer, r *http.Request) {
			if n > 0 {
				w.refuse(http.StatusUnauthorized, "unauthorized", "key revoked", "")
				return
			}
			w.welcome()
		})
		c := newClient(t, fastOptions(srv.url(), apiKey()))
		connect(t, c, Subscription{})
		if got := reason(t, nextNot(t, c, ReconnectingEvent)); got != "unauthorized" {
			t.Errorf("reason %q", got)
		}
		time.Sleep(100 * time.Millisecond)
		if n := srv.count(); n != 2 {
			t.Errorf("%d requests, want 2: reconnect did not stop", n)
		}
	})

	t.Run("revoked", func(t *testing.T) {
		t.Parallel()
		srv := startServer(t, func(n int, w *writer, r *http.Request) {
			w.welcome()
			w.raw("event: revoked\n\n")
			hold(r)
		})
		c := newClient(t, fastOptions(srv.url(), apiKey()))
		connect(t, c, Subscription{})
		if got := reason(t, next(t, c)); got != "revoked" {
			t.Errorf("reason %q", got)
		}
		time.Sleep(100 * time.Millisecond)
		if n := srv.count(); n != 1 {
			t.Errorf("%d requests after a revocation, want 1", n)
		}
	})
}

// A token_expired event makes the client refresh the OAuth token and
// reopen the stream with the new one. Mutants killed: token_expired
// reopened with the expired token; no token_refreshing event.
func TestTokenExpiredRefreshesAndReopens(t *testing.T) {
	t.Parallel()

	srv := startServer(t, func(n int, w *writer, r *http.Request) {
		w.welcome()
		if n == 0 {
			w.raw("event: token_expired\ndata:\n\n")
		}
		hold(r)
	})
	oauth := &fakeAuth{mode: auth.ModeOAuth, afterFresh: time.Hour}
	c := newClient(t, fastOptions(srv.url(), oauth))
	connect(t, c, Subscription{})
	if ev := next(t, c); ev.Name != TokenRefreshEvent {
		t.Fatalf("event %+v, want token_refreshing", ev)
	}
	if ev := nextNot(t, c, ReconnectingEvent); ev.Name != ReconnectedEvent {
		t.Fatalf("event %+v, want rejoined", ev)
	}
	if got := srv.request(1).header.Get("Authorization"); got != "Bearer tok-1" {
		t.Errorf("reopened with %q", got)
	}
}

// An API key's expiry is not an OAuth token's: the client sends no
// token_refreshing event, and the server's refusal of the reopen ends the
// reconnect as unauthorized. Mutant killed: every token_expired announced
// as an OAuth refresh.
func TestAPIKeyExpiryIsNotARefresh(t *testing.T) {
	t.Parallel()

	srv := startServer(t, func(n int, w *writer, r *http.Request) {
		if n > 0 {
			w.refuse(http.StatusUnauthorized, "unauthorized", "key expired", "")
			return
		}
		w.welcome()
		w.raw("event: token_expired\ndata:\n\n")
		hold(r)
	})
	c := newClient(t, fastOptions(srv.url(), apiKey()))
	connect(t, c, Subscription{})
	ev := nextNot(t, c, ReconnectingEvent)
	var d struct {
		Reason string `json:"reason"`
	}
	if ev.Name != AuthFailedEvent || json.Unmarshal(ev.Data, &d) != nil || d.Reason != "unauthorized" {
		t.Fatalf("event %+v, want auth_failed unauthorized", ev)
	}
}

// Shortly before an OAuth access token expires the client refreshes it
// and opens the replacement stream before it closes the old one. Mutant
// killed: the refresh loop not started (one request only).
func TestTheTokenIsRefreshedBeforeItExpires(t *testing.T) {
	t.Parallel()

	srv := startServer(t, func(_ int, w *writer, r *http.Request) {
		w.welcome()
		hold(r)
	})
	oauth := &fakeAuth{mode: auth.ModeOAuth, expiry: time.Now().Add(30 * time.Second), afterFresh: time.Hour}
	opts := fastOptions(srv.url(), oauth)
	opts.RefreshPoll = 20 * time.Millisecond
	c := newClient(t, opts)
	connect(t, c, Subscription{})
	req0 := srv.request(0)
	req1 := srv.waitRequest(t, 1)
	if got := req1.header.Get("Authorization"); got != "Bearer tok-1" {
		t.Errorf("replacement sent %q", got)
	}
	select {
	case <-req0.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the old stream was not closed")
	}
	if ev := receivedWithin(c, 100*time.Millisecond); ev != nil {
		t.Errorf("a planned swap sent %+v", *ev)
	}
}

func receivedWithin(c *Client, d time.Duration) *Event {
	select {
	case ev := <-c.Events():
		return &ev
	case <-time.After(d):
		return nil
	}
}

// Update opens the new stream before it closes the old one: an event the
// old stream sends while the new one is still opening is delivered, the
// old stream closes once the new one's welcome has arrived, and an event
// both streams carry is delivered once. Mutants killed: the old stream
// closed before the new one opened (the in-between event lost); the old
// stream left open; the dedupe removed (the shared event twice).
func TestUpdateSwapsWithoutLossOrRepeat(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	goNew := make(chan struct{})
	srv := startServer(t, func(n int, w *writer, r *http.Request) {
		w.open()
		if n == 0 {
			w.event("welcome", "", welcomeData)
			<-release // wait until the new stream is being opened
			w.event("stream", "shared", `{"from":"old"}`)
			hold(r)
			return
		}
		<-goNew // wait until the client has the old stream's event
		w.event("welcome", "", welcomeData)
		w.event("stream", "shared", `{"from":"new"}`)
		w.event("stream", "fresh", `{"from":"new"}`)
		hold(r)
	})
	c := newClient(t, fastOptions(srv.url(), apiKey()))
	connect(t, c, Subscription{Streams: []string{"blocks"}})

	done := make(chan error, 1)
	go func() {
		_, err := c.Update(context.Background(), func(s Subscription) Subscription { return s.With("items.019a") })
		done <- err
	}()
	srv.waitRequest(t, 1)
	close(release)
	if ev := next(t, c); string(ev.Data) != `{"from":"old"}` || ev.ID != "shared" {
		t.Fatalf("event %+v, want the old stream's", ev)
	}
	close(goNew)
	if err := <-done; err != nil {
		t.Fatalf("Update: %v", err)
	}
	if ev := next(t, c); ev.ID != "fresh" {
		t.Fatalf("event %+v, want only the new stream's fresh event", ev)
	}
	select {
	case <-srv.request(0).done:
	case <-time.After(5 * time.Second):
		t.Fatal("the old stream was not closed")
	}
	if got := srv.request(1).query; got != "blocks,items.019a" {
		t.Errorf("new stream asked for %q", got)
	}
	if got := c.Subscription().Streams; strings.Join(got, ",") != "blocks,items.019a" {
		t.Errorf("subscription %q", got)
	}
}

// A refused Update returns the server's error and leaves the current
// stream and subscription as they were. Mutant killed: the subscription
// changed although its stream did not open.
func TestARefusedUpdateKeepsTheCurrentStream(t *testing.T) {
	t.Parallel()

	more := make(chan struct{})
	srv := startServer(t, func(n int, w *writer, r *http.Request) {
		if n == 1 {
			w.refuse(http.StatusForbidden, "forbidden", "cannot watch that item", "")
			return
		}
		w.welcome()
		<-more
		w.event("stream", "after", `{}`)
		hold(r)
	})
	c := newClient(t, fastOptions(srv.url(), apiKey()))
	connect(t, c, Subscription{Streams: []string{"blocks"}})
	_, err := c.Update(context.Background(), func(s Subscription) Subscription { return s.With("items.x") })
	var apiErr *jsonapi.APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden || apiErr.Code != "forbidden" {
		t.Fatalf("Update: %v", err)
	}
	if got := c.Subscription().Streams; strings.Join(got, ",") != "blocks" {
		t.Errorf("subscription %q", got)
	}
	close(more)
	if ev := next(t, c); ev.ID != "after" {
		t.Errorf("event %+v, want the old stream's", ev)
	}
}

// A refusal on a reopen that waiting will not change, here the loss of
// the team, ends reconnecting with a refused event carrying the server's
// error; a rate limit is waited out and retried. Mutants killed: the 403
// retried forever; the 429 taken as final.
func TestReopenRefusals(t *testing.T) {
	t.Parallel()

	srv := startServer(t, func(n int, w *writer, r *http.Request) {
		switch n {
		case 0:
			w.welcome()
		case 1:
			w.refuse(http.StatusTooManyRequests, "rate_limited", "too many streams", "")
		default:
			w.refuse(http.StatusForbidden, "forbidden", "not a member", "tenant")
		}
	})
	c := newClient(t, fastOptions(srv.url(), apiKey()))
	connect(t, c, Subscription{Tenant: "team-1"})
	ev := nextNot(t, c, ReconnectingEvent)
	var apiErr *jsonapi.APIError
	if ev.Name != RefusedEvent || !errors.As(ev.Err, &apiErr) || apiErr.Header != "tenant" {
		t.Fatalf("event %+v, want refused naming the tenant", ev)
	}
	time.Sleep(100 * time.Millisecond)
	if n := srv.count(); n != 3 {
		t.Errorf("%d requests, want 3", n)
	}
}

// A 200 that is not an event stream is refused. Mutant killed: the
// content type not checked.
func TestAnAnswerThatIsNotAnEventStreamIsRefused(t *testing.T) {
	t.Parallel()

	srv := startServer(t, func(_ int, w *writer, _ *http.Request) {
		w.rw.Header().Set("Content-Type", "text/html")
		_, _ = w.rw.Write([]byte("<html></html>"))
	})
	c := newClient(t, fastOptions(srv.url(), apiKey()))
	if _, err := c.Connect(context.Background(), Subscription{}); !errors.Is(err, ErrNotEventStream) {
		t.Errorf("Connect: %v", err)
	}
}

// A stream must begin with its welcome, and the wait for it is bounded by
// the caller's context. Mutants killed: any first event taken as the
// welcome; the wait unbounded.
func TestTheWelcomeIsRequired(t *testing.T) {
	t.Parallel()

	srv := startServer(t, func(n int, w *writer, r *http.Request) {
		w.open()
		if n == 0 {
			w.event("stream", "a", `{}`)
		}
		hold(r)
	})
	c := newClient(t, fastOptions(srv.url(), apiKey()))
	if _, err := c.Connect(context.Background(), Subscription{}); err == nil || !strings.Contains(err.Error(), `began with "stream"`) {
		t.Errorf("Connect: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := c.Connect(ctx, Subscription{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Connect: %v, want the deadline", err)
	}
}

// Subscription's With and Without leave the receiver's slice as it was.
// Mutant killed: With appending into a shared backing array.
func TestSubscriptionWithAndWithout(t *testing.T) {
	t.Parallel()

	base := Subscription{Streams: make([]string, 1, 4)}
	base.Streams[0] = "blocks"
	a, b := base.With("x"), base.With("y")
	if strings.Join(a.Streams, ",") != "blocks,x" || strings.Join(b.Streams, ",") != "blocks,y" {
		t.Errorf("With: %q %q", a.Streams, b.Streams)
	}
	if got := a.With("x").Streams; len(got) != 2 {
		t.Errorf("With a present id: %q", got)
	}
	if got := a.Without("blocks").Streams; strings.Join(got, ",") != "x" || strings.Join(a.Streams, ",") != "blocks,x" {
		t.Errorf("Without: %q, receiver %q", got, a.Streams)
	}
}

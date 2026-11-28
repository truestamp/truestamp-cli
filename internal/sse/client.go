// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

// Package sse is the client of the console's event stream, GET
// {base}/api/events: one push-only text/event-stream response that carries
// the events of a set of streams for one team. It sends nothing after the
// request. Changing the stream set or the team opens a new stream, and the
// new one replaces the old only once its welcome has arrived, so a planned
// change loses no event; an event both carry is delivered once, by its id.
//
// The credential is the process's auth.Authorizer, sent as the
// Authorization header of an ordinary request through the shared HTTP
// client (internal/httpclient), so it never rides a URL.
//
// Every stream a client opens carries the same Console-Session header, a
// random value made once per client. The server ends a client's earlier
// streams a few seconds after a later one's welcome and leaves them out of
// its per-user cap, since it learns that a closed stream is gone only when
// a write to it fails.
package sse

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/truestamp/truestamp-cli/internal/auth"
	"github.com/truestamp/truestamp-cli/internal/httpclient"
	"github.com/truestamp/truestamp-cli/internal/jsonapi"
)

// Synthetic event names the client puts on [Client.Events] beside the
// server's stream events. The server sends none of them.
const (
	// ReconnectingEvent is sent before each attempt to reopen a stream that
	// ended, with data {"attempt": n, "next_attempt_at": RFC 3339}.
	ReconnectingEvent = "reconnecting"
	// ReconnectedEvent is sent once a stream that ended is open again,
	// with the new stream's welcome as its data.
	ReconnectedEvent = "rejoined"
	// TokenRefreshEvent is sent when the server ended the stream at the
	// OAuth access token's expiry and the client is refreshing the token
	// before it reopens the stream.
	TokenRefreshEvent = "token_refreshing"
	// AuthFailedEvent is sent when the credential can no longer open a
	// stream, with data {"reason": ...}: "session_expired" (the OAuth
	// session is dead), "unauthorized" (the server refused the credential)
	// or "revoked" (the server ended the stream because the credential was
	// revoked). The client stops reopening the stream.
	AuthFailedEvent = "auth_failed"
	// RefusedEvent is sent when the server refused to reopen a stream for
	// a reason that waiting will not change, such as the loss of the team
	// the stream was opened for. Its Err is the refusal, a
	// *jsonapi.APIError. The client stops reopening the stream.
	RefusedEvent = "refused"
)

// StreamEvent is the server's event that carries one console push, with
// data {"stream", "kind", "at", "data"}.
const StreamEvent = "stream"

// Events the server sends that the client consumes itself.
const (
	welcomeEvent      = "welcome"
	tokenExpiredEvent = "token_expired"
	revokedEvent      = "revoked"
)

// ErrNotEventStream is the error of a 200 answer that is not a
// text/event-stream, which a proxy or a server without the route gives.
var ErrNotEventStream = errors.New("the server did not open an event stream")

var (
	errTokenExpired = errors.New("the server ended the stream at the access token's expiry")
	errRevoked      = errors.New("the server ended the stream because the credential was revoked")
	errIdle         = errors.New("no bytes from the event stream within the idle timeout")
)

// Subscription is what a stream is opened for: the stream ids, sent as the
// streams query parameter, and the team, sent as the tenant header the
// JSON:API reads (empty for the server's default team).
type Subscription struct {
	Streams []string
	Tenant  string
}

// With returns s with id added, if it is not there already.
func (s Subscription) With(id string) Subscription {
	if slices.Contains(s.Streams, id) {
		return s
	}
	s.Streams = append(slices.Clone(s.Streams), id)
	return s
}

// Without returns s with id removed.
func (s Subscription) Without(id string) Subscription {
	s.Streams = slices.DeleteFunc(slices.Clone(s.Streams), func(x string) bool { return x == id })
	return s
}

// Event is one event on [Client.Events]: a server stream event (Name
// [StreamEvent], its id and its data, a JSON text) or one of the
// synthetic events, whose data, when they have any, is JSON too.
type Event struct {
	Name string
	ID   string
	Data []byte
	Err  error
}

// Options configures a [Client]. URL and Authorizer are required; every
// other field has a default and is set only by tests.
type Options struct {
	// URL is the event stream's URL, {base}/api/events.
	URL string
	// Authorizer supplies the credential of every request.
	Authorizer auth.Authorizer
	Logger     *slog.Logger

	// BufferSize is the capacity of the Events channel (256). A server
	// event that finds it full is dropped and logged.
	BufferSize int
	// IdleTimeout ends a stream that has sent no byte for this long (45s);
	// the server sends a comment every 15s.
	IdleTimeout time.Duration
	// OpenTimeout bounds one attempt to reopen a stream, up to its welcome
	// (15s).
	OpenTimeout time.Duration
	// Backoff is the wait before each reopen attempt, the last repeating
	// (1, 2, 5, 10, 30s).
	Backoff []time.Duration
	// RefreshLead and RefreshPoll set when an OAuth access token is
	// refreshed and the stream reopened with it: within RefreshLead of its
	// expiry (60s), checked every RefreshPoll (15s).
	RefreshLead time.Duration
	RefreshPoll time.Duration
	// SeenIDs is how many event ids are remembered to drop repeats (1024).
	SeenIDs int
}

var defaultBackoff = []time.Duration{time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second, 30 * time.Second}

// Client holds one live event stream at a time and reopens it when it
// ends. It is safe for concurrent use.
type Client struct {
	opts    Options
	session string
	log     *slog.Logger
	events  chan Event
	ctx     context.Context
	cancel  context.CancelFunc

	// opMu serializes opening and installing a stream, so a change of the
	// stream set, a token swap and a reconnect never interleave.
	opMu sync.Mutex

	mu           sync.Mutex
	sub          Subscription
	cur          *stream
	welcome      []byte
	offset       time.Duration
	hasOffset    bool
	reconnecting bool
	seen         idRing
}

// stream is one open response.
type stream struct {
	cancel context.CancelFunc
	body   io.ReadCloser
	p      *parser
	idle   *time.Timer
	timed  atomic.Bool
}

// New returns a client; nothing is sent until [Client.Connect].
func New(opts Options) (*Client, error) {
	if opts.URL == "" {
		return nil, errors.New("sse: URL is required")
	}
	if opts.Authorizer == nil {
		return nil, errors.New("sse: Authorizer is required")
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	if opts.BufferSize <= 0 {
		opts.BufferSize = 256
	}
	if opts.IdleTimeout <= 0 {
		opts.IdleTimeout = 45 * time.Second
	}
	if opts.OpenTimeout <= 0 {
		opts.OpenTimeout = 15 * time.Second
	}
	if len(opts.Backoff) == 0 {
		opts.Backoff = defaultBackoff
	}
	if opts.RefreshLead <= 0 {
		opts.RefreshLead = 60 * time.Second
	}
	if opts.RefreshPoll <= 0 {
		opts.RefreshPoll = 15 * time.Second
	}
	if opts.SeenIDs <= 0 {
		opts.SeenIDs = 1024
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{
		opts:    opts,
		session: newSession(),
		log:     opts.Logger,
		events:  make(chan Event, opts.BufferSize),
		ctx:     ctx,
		cancel:  cancel,
		seen:    newIDRing(opts.SeenIDs),
	}
	if opts.Authorizer.Mode() == auth.ModeOAuth {
		go c.refreshLoop()
	}
	return c, nil
}

// Events is the channel of server stream events and synthetic events. It
// is never closed; [Client.Done] is closed by [Client.Close].
func (c *Client) Events() <-chan Event { return c.events }

// Done is closed once the client is closed.
func (c *Client) Done() <-chan struct{} { return c.ctx.Done() }

// Close ends the stream and every goroutine of the client.
func (c *Client) Close() {
	c.cancel()
}

// Subscription returns what the current stream was opened for.
func (c *Client) Subscription() Subscription {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sub
}

// ClockOffset returns the server's clock minus the local clock, read from
// the Date header of the last stream opened, and false before one opened.
// The header has whole seconds, so the offset is good to about half a
// second.
func (c *Client) ClockOffset() (time.Duration, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.offset, c.hasOffset
}

// Connect opens the first stream for sub and returns its welcome. ctx
// bounds the wait for the welcome, not the stream. A refusal is a
// *jsonapi.APIError.
func (c *Client) Connect(ctx context.Context, sub Subscription) ([]byte, error) {
	return c.Update(ctx, func(Subscription) Subscription { return sub })
}

// Update opens a stream for fn applied to the current subscription and,
// once its welcome has arrived, makes it the current stream and closes
// the one it replaces. On an error the current stream is left as it was.
// It returns the new stream's welcome.
func (c *Client) Update(ctx context.Context, fn func(Subscription) Subscription) ([]byte, error) {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	next := fn(c.sub)
	c.mu.Unlock()
	st, welcome, err := c.open(ctx, next)
	if err != nil {
		return nil, err
	}
	c.install(st, next, welcome, nil)
	return welcome, nil
}

// install makes st the current stream, sends announce (if any) before any
// of st's events, starts reading st and closes the stream it replaces.
func (c *Client) install(st *stream, sub Subscription, welcome []byte, announce *Event) {
	c.mu.Lock()
	old := c.cur
	c.cur, c.sub, c.welcome = st, sub, welcome
	c.mu.Unlock()
	if announce != nil {
		c.emitControl(*announce)
	}
	go c.read(st)
	if old != nil {
		old.cancel()
	}
}

// open sends the request for sub and reads up to the stream's welcome.
// The stream lives until the client closes or the stream is cancelled;
// ctx bounds only the wait for the welcome.
func (c *Client) open(ctx context.Context, sub Subscription) (*stream, []byte, error) {
	sctx, scancel := context.WithCancel(c.ctx)
	stopWatch := context.AfterFunc(ctx, scancel)
	resp, err := c.send(sctx, sub)
	if err != nil {
		stopWatch()
		scancel()
		if ctx.Err() != nil {
			return nil, nil, fmt.Errorf("opening the event stream: %w", ctx.Err())
		}
		return nil, nil, err
	}
	st := &stream{cancel: scancel, body: resp.Body}
	st.idle = time.AfterFunc(c.opts.IdleTimeout, func() {
		st.timed.Store(true)
		scancel()
	})
	st.p = newParser(idleReader{r: resp.Body, st: st, d: c.opts.IdleTimeout})
	ev, err := st.p.next()
	if err == nil && ev.name != welcomeEvent {
		err = fmt.Errorf("the event stream began with %q, not a welcome", ev.name)
	}
	if !stopWatch() || (err != nil && ctx.Err() != nil) {
		err = ctx.Err()
	}
	if err != nil {
		st.close()
		return nil, nil, fmt.Errorf("reading the event stream's welcome: %w", err)
	}
	if date, derr := http.ParseTime(resp.Header.Get("Date")); derr == nil {
		c.mu.Lock()
		c.offset = time.Until(date.Add(500 * time.Millisecond))
		c.hasOffset = true
		c.mu.Unlock()
	}
	c.log.Info("event stream opened", "url", c.opts.URL, "streams", len(sub.Streams), "tenant", sub.Tenant)
	return st, ev.data, nil
}

// send sends the stream request. A 401 to an OAuth credential is answered
// once by a forced refresh and a second request; a dead session there is
// auth.ErrSessionExpired. Any status but 200, and a 200 that is not an
// event stream, is an error, the former a *jsonapi.APIError.
func (c *Client) send(ctx context.Context, sub Subscription) (*http.Response, error) {
	target := c.opts.URL
	if len(sub.Streams) > 0 {
		target += "?" + url.Values{"streams": {strings.Join(sub.Streams, ",")}}.Encode()
	}
	azr := c.opts.Authorizer
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(httpclient.Unbounded(ctx), http.MethodGet, target, nil)
		if err != nil {
			return nil, fmt.Errorf("building the event stream request: %w", err)
		}
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("Console-Session", c.session)
		if sub.Tenant != "" {
			req.Header.Set("tenant", sub.Tenant)
		}
		if err := azr.Authorize(ctx, req); err != nil {
			return nil, fmt.Errorf("authorizing the event stream: %w", err)
		}
		resp, err := httpclient.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 && azr.Mode() == auth.ModeOAuth {
			drain(resp)
			if err := azr.ForceRefresh(ctx); err != nil {
				return nil, fmt.Errorf("refreshing the access token the server refused: %w", err)
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			_ = resp.Body.Close()
			return nil, jsonapi.ErrorFromResponse(resp, body)
		}
		ct := resp.Header.Get("Content-Type")
		if mt, _, _ := mime.ParseMediaType(ct); mt != "text/event-stream" {
			drain(resp)
			return nil, fmt.Errorf("%w (content-type %q)", ErrNotEventStream, ct)
		}
		return resp, nil
	}
}

// read delivers st's events until it ends.
func (c *Client) read(st *stream) {
	defer st.close()
	for {
		ev, err := st.p.next()
		if err != nil {
			if st.timed.Load() {
				err = errIdle
			}
			c.ended(st, err)
			return
		}
		switch ev.name {
		case StreamEvent:
			if ev.id != "" && c.repeated(ev.id) {
				continue
			}
			c.emitStream(Event{Name: StreamEvent, ID: ev.id, Data: ev.data})
		case tokenExpiredEvent:
			c.ended(st, errTokenExpired)
			return
		case revokedEvent:
			c.ended(st, errRevoked)
			return
		}
	}
}

// ended handles the end of st. A stream that was replaced, or one of a
// closed client, ends silently; the current one is reopened.
func (c *Client) ended(st *stream, why error) {
	c.mu.Lock()
	if c.cur != st || c.ctx.Err() != nil {
		c.mu.Unlock()
		return
	}
	c.cur = nil
	start := !c.reconnecting
	c.reconnecting = true
	c.mu.Unlock()
	c.log.Info("event stream ended", "err", why.Error())
	if errors.Is(why, errRevoked) {
		c.stopReconnecting()
		c.authFailed("revoked")
		return
	}
	if start {
		go c.reconnect(errors.Is(why, errTokenExpired))
	}
}

// reconnect reopens the stream with the current subscription, waiting by
// the backoff before each attempt, until a stream opens, the client
// closes, or a refusal says waiting will not help.
func (c *Client) reconnect(tokenExpired bool) {
	defer c.stopReconnecting()
	// Only an OAuth access token is refreshed. An API key past its
	// expires_at is reopened as it is, and the server's 401 ends the
	// reconnect as unauthorized.
	if tokenExpired && c.opts.Authorizer.Mode() == auth.ModeOAuth {
		c.emitControl(Event{Name: TokenRefreshEvent})
		rctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
		err := c.opts.Authorizer.ForceRefresh(rctx)
		cancel()
		if errors.Is(err, auth.ErrSessionExpired) {
			c.authFailed("session_expired")
			return
		}
	}
	var wait time.Duration
	for attempt := 1; ; attempt++ {
		delay := c.opts.Backoff[min(attempt, len(c.opts.Backoff))-1]
		delay = max(delay, wait)
		data, _ := json.Marshal(map[string]any{"attempt": attempt, "next_attempt_at": time.Now().Add(delay).UTC().Format(time.RFC3339Nano)})
		c.emitControl(Event{Name: ReconnectingEvent, Data: data})
		select {
		case <-c.ctx.Done():
			return
		case <-time.After(delay):
		}
		done, err := c.reopen()
		if done {
			return
		}
		c.log.Info("event stream reopen failed", "attempt", attempt, "err", err.Error())
		var apiErr *jsonapi.APIError
		switch {
		case errors.Is(err, auth.ErrSessionExpired):
			c.authFailed("session_expired")
			return
		case errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized:
			c.authFailed("unauthorized")
			return
		case errors.As(err, &apiErr) && apiErr.Status == http.StatusTooManyRequests:
			wait, _ = apiErr.RetryAfterDelay()
			wait = min(wait, 5*time.Minute)
		case errors.As(err, &apiErr) && apiErr.Status >= 400 && apiErr.Status < 500 && apiErr.Status != http.StatusRequestTimeout:
			c.log.Warn("event stream refused; reconnect stopped", "err", err.Error())
			c.emitControl(Event{Name: RefusedEvent, Err: err})
			return
		default:
			wait = 0
		}
	}
}

// reopen makes one reopen attempt. done is true when the stream is open
// again, by this attempt or by an Update made meanwhile, or the client
// closed.
func (c *Client) reopen() (done bool, err error) {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	cur, sub, welcome := c.cur, c.sub, c.welcome
	c.mu.Unlock()
	if c.ctx.Err() != nil {
		return true, nil
	}
	if cur != nil {
		c.emitControl(Event{Name: ReconnectedEvent, Data: welcome})
		return true, nil
	}
	octx, cancel := context.WithTimeout(c.ctx, c.opts.OpenTimeout)
	defer cancel()
	st, welcome, err := c.open(octx, sub)
	if err != nil {
		return false, err
	}
	c.install(st, sub, welcome, &Event{Name: ReconnectedEvent, Data: welcome})
	return true, nil
}

func (c *Client) stopReconnecting() {
	c.mu.Lock()
	c.reconnecting = false
	c.mu.Unlock()
}

// refreshLoop refreshes an OAuth access token shortly before it expires
// and reopens the stream with the new one, the replacement opened before
// the old stream closes. A failure is left to the server's token_expired,
// which the reconnect path answers.
func (c *Client) refreshLoop() {
	t := time.NewTicker(c.opts.RefreshPoll)
	defer t.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-t.C:
		}
		exp := c.opts.Authorizer.AccessTokenExpiry()
		c.mu.Lock()
		live := c.cur != nil
		c.mu.Unlock()
		if exp.IsZero() || !live || time.Until(exp) > c.opts.RefreshLead {
			continue
		}
		rctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
		if err := c.opts.Authorizer.ForceRefresh(rctx); err != nil {
			c.log.Warn("access token refresh before expiry failed", "err", err.Error())
		} else if _, err := c.Update(rctx, func(s Subscription) Subscription { return s }); err != nil {
			c.log.Warn("reopening the event stream with the refreshed token failed", "err", err.Error())
		} else {
			c.log.Info("event stream reopened with a refreshed access token")
		}
		cancel()
	}
}

func (c *Client) authFailed(reason string) {
	c.log.Warn("event stream credential refused; reconnect stopped", "reason", reason)
	data, _ := json.Marshal(map[string]string{"reason": reason})
	c.emitControl(Event{Name: AuthFailedEvent, Data: data})
}

// emitStream delivers a server event, dropping it when the consumer has
// fallen BufferSize events behind, so a slow consumer never stalls the
// reader and with it the idle timer.
func (c *Client) emitStream(ev Event) {
	select {
	case c.events <- ev:
	default:
		c.log.Warn("dropped event (consumer slow)", "id", ev.ID)
	}
}

// emitControl delivers a synthetic event, waiting for room: a lost
// reconnect or auth notice would leave the consumer's state wrong.
func (c *Client) emitControl(ev Event) {
	select {
	case c.events <- ev:
	case <-c.ctx.Done():
	}
}

// repeated records id and reports whether it was seen before.
func (c *Client) repeated(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seen.add(id)
}

func (st *stream) close() {
	st.cancel()
	if st.idle != nil {
		st.idle.Stop()
	}
	_ = st.body.Close()
}

// idleReader restarts its stream's idle timer on every read that returns
// bytes.
type idleReader struct {
	r  io.Reader
	st *stream
	d  time.Duration
}

func (r idleReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.st.idle.Reset(r.d)
	}
	return n, err
}

// newSession returns the client's Console-Session value: 32 hex digits of
// 16 random bytes.
func newSession() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand.Read never returns an error
	return hex.EncodeToString(b)
}

func drain(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
}

// idRing remembers the last n event ids.
type idRing struct {
	set  map[string]struct{}
	ring []string
	next int
}

func newIDRing(n int) idRing {
	return idRing{set: make(map[string]struct{}, n), ring: make([]string, n)}
}

// add records id and reports whether it was already held.
func (r *idRing) add(id string) bool {
	if _, ok := r.set[id]; ok {
		return true
	}
	if old := r.ring[r.next]; old != "" {
		delete(r.set, old)
	}
	r.ring[r.next] = id
	r.set[id] = struct{}{}
	r.next = (r.next + 1) % len(r.ring)
	return false
}

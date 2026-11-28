// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package sse

import (
	"bufio"
	"bytes"
	"encoding/json/v2"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/truestamp/truestamp-cli/internal/jsonapi"
)

// The files under testdata/ are what the server sends, copied byte for
// byte from truestamp-v2's test/support/fixtures/, where
// TruestampWeb.EventStreamWireFixtureTest renders them with the server's
// own frame functions and refusals and fails when the wire changes. Each
// JSON text there is in one canonical form (members sorted), since the
// wire fixes no member order; the frame lines are as the server writes
// them.

// transcriptPath is a fixed stream: a welcome, two stream events, a
// burst, a ping and revoked.
const transcriptPath = "testdata/events_stream.sse"

// The events of the transcript, by name and id.
var transcriptEvents = []struct{ name, id string }{
	{"welcome", ""},
	{"stream", "block.created:018f0000-0000-7000-8000-0000000000e5:2026-11-28T10:15:00.000000Z"},
	{"stream", "item.updated:018f0000-0000-7000-8000-0000000000c3:2026-11-28T10:15:01.250000Z"},
	{"stream", "blocks:burst:2026-11-28T10:15:02.410000Z"},
	{"revoked", ""},
}

func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// dataLines returns the value of each "data: " line of the transcript
// that holds a JSON text, in order.
func dataLines(raw []byte) []string {
	var out []string
	for line := range strings.SplitSeq(string(raw), "\n") {
		if v, ok := strings.CutPrefix(line, "data: "); ok && v != "" {
			out = append(out, v)
		}
	}
	return out
}

// The parser reads the server's transcript as the server meant it: five
// events, the ping skipped, each id as written, each data the whole JSON
// text of its line, and revoked with empty data. Mutants killed: a ping
// read as an event; an id dropped or carried over; data cut at a colon
// inside the JSON.
func TestTheServersTranscriptParses(t *testing.T) {
	t.Parallel()
	raw := readFixture(t, transcriptPath)
	got, err := parseAll(string(raw))
	if !errors.Is(err, io.EOF) {
		t.Fatalf("parse ended with %v", err)
	}
	if len(got) != len(transcriptEvents) {
		t.Fatalf("%d events, want %d: %+v", len(got), len(transcriptEvents), got)
	}
	data := dataLines(raw)
	for i, want := range transcriptEvents {
		if got[i].name != want.name || got[i].id != want.id {
			t.Errorf("event %d is %q id %q, want %q id %q", i, got[i].name, got[i].id, want.name, want.id)
		}
		if i < len(data) && string(got[i].data) != data[i] {
			t.Errorf("event %d data %s, want %s", i, got[i].data, data[i])
		}
	}
	if len(got[4].data) != 0 {
		t.Errorf("revoked data %q", got[4].data)
	}

	var push struct {
		Stream string         `json:"stream"`
		Kind   string         `json:"kind"`
		At     string         `json:"at"`
		Data   map[string]any `json:"data"`
	}
	for i, want := range []struct{ stream, kind string }{
		{"blocks", "block.created"},
		{"items.018f0000-0000-7000-8000-0000000000c3", "item.updated"},
		{"blocks", "block.burst"},
	} {
		if err := json.Unmarshal(got[i+1].data, &push); err != nil {
			t.Fatalf("stream event %d: %v", i, err)
		}
		if push.Stream != want.stream || push.Kind != want.kind || push.At == "" || len(push.Data) == 0 {
			t.Errorf("stream event %d: %+v", i, push)
		}
	}
}

// The client, reading the transcript from a server, returns the welcome
// from Connect, delivers the three stream events with their ids, skips
// the ping, and on revoked sends auth_failed and does not reopen the
// stream. Mutants killed: revoked reopened; the welcome delivered as a
// stream event.
func TestTheServersTranscriptThroughTheClient(t *testing.T) {
	t.Parallel()
	raw := readFixture(t, transcriptPath)
	srv := startServer(t, func(_ int, w *writer, r *http.Request) {
		w.open()
		w.raw(string(raw))
		hold(r)
	})
	c := newClient(t, fastOptions(srv.url(), apiKey()))
	welcome := connect(t, c, Subscription{Streams: []string{"blocks", "items.018f0000-0000-7000-8000-0000000000c3"}})
	data := dataLines(raw)
	if string(welcome) != data[0] {
		t.Errorf("welcome %s", welcome)
	}
	for i, want := range transcriptEvents[1:4] {
		ev := next(t, c)
		if ev.Name != StreamEvent || ev.ID != want.id || string(ev.Data) != data[i+1] {
			t.Errorf("event %+v, want stream %s", ev, want.id)
		}
	}
	ev := next(t, c)
	var d struct {
		Reason string `json:"reason"`
	}
	if ev.Name != AuthFailedEvent || json.Unmarshal(ev.Data, &d) != nil || d.Reason != "revoked" {
		t.Fatalf("event %+v, want auth_failed revoked", ev)
	}
	time.Sleep(100 * time.Millisecond)
	if n := srv.count(); n != 1 {
		t.Errorf("%d requests after revoked, want 1", n)
	}
}

// refusalsDir holds one response per refusal of GET /api/events the CLI
// tells apart, named <status>_<name>.http.
const refusalsDir = "testdata/events_refusals"

// What the client makes of each refusal: the APIError it reads, the wait
// a 429 names, and what a reopen refused with it ends in (auth_failed,
// refused, or a retry that opens the stream: rejoined).
var refusalWant = map[string]struct {
	code, header string
	wait         time.Duration
	reopen       string
}{
	"400_unknown_stream.http":     {code: "unknown_stream", reopen: RefusedEvent},
	"401_unauthorized.http":       {code: "unauthorized", reopen: AuthFailedEvent},
	"403_forbidden_tenant.http":   {code: "forbidden", header: "tenant", reopen: RefusedEvent},
	"403_forbidden_watch.http":    {code: "forbidden", reopen: RefusedEvent},
	"403_insufficient_scope.http": {code: "insufficient_scope", reopen: RefusedEvent},
	"406_not_acceptable.http":     {code: "not_acceptable", reopen: RefusedEvent},
	"429_rate_limited.http":       {code: "rate_limited", wait: time.Second, reopen: ReconnectedEvent},
	"429_too_many_streams.http":   {code: "too_many_streams", reopen: ReconnectedEvent},
}

// refusal is one fixture response.
type refusal struct {
	status int
	header http.Header
	body   []byte
}

func readRefusal(t *testing.T, name string) refusal {
	t.Helper()
	raw := readFixture(t, filepath.Join(refusalsDir, name))
	resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), nil)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	status, _, _ := strings.Cut(name, "_")
	if strconv.Itoa(resp.StatusCode) != status {
		t.Fatalf("%s has status %d", name, resp.StatusCode)
	}
	return refusal{status: resp.StatusCode, header: resp.Header, body: body}
}

func (rf refusal) write(w *writer) {
	maps.Copy(w.rw.Header(), rf.header)
	w.rw.WriteHeader(rf.status)
	_, _ = w.rw.Write(rf.body)
}

// Every refusal the server sends is read as the server meant it, and on
// a reopen ends in what its class calls for: a refused credential stops
// with auth_failed, a rate limit or a full set of slots is waited out and
// retried, and any other refusal stops with refused. Each file under
// testdata/events_refusals has an entry here, so a refusal the server
// adds is not missed. Mutants killed: source.header not read; the
// Retry-After header ignored; a 429 taken as final; a 403 retried.
func TestTheServersRefusals(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir(refusalsDir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := slices.Sorted(maps.Keys(refusalWant)); !slices.Equal(names, want) {
		t.Fatalf("fixtures %q, want %q", names, want)
	}

	for _, name := range names {
		want := refusalWant[name]
		rf := readRefusal(t, name)
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			srv := startServer(t, func(_ int, w *writer, _ *http.Request) { rf.write(w) })
			c := newClient(t, fastOptions(srv.url(), apiKey()))
			_, err := c.Connect(t.Context(), Subscription{Streams: []string{"blocks"}})
			var apiErr *jsonapi.APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("Connect: %v, want an APIError", err)
			}
			if apiErr.Status != rf.status || apiErr.Code != want.code || apiErr.Header != want.header || apiErr.Detail == "" {
				t.Errorf("APIError %+v", apiErr)
			}
			if wait, ok := apiErr.RetryAfterDelay(); wait != want.wait || ok != (want.wait > 0) {
				t.Errorf("wait %v %v, want %v", wait, ok, want.wait)
			}

			reopen := startServer(t, func(n int, w *writer, r *http.Request) {
				switch n {
				case 0:
					w.welcome()
				case 1:
					rf.write(w)
				default:
					w.welcome()
					hold(r)
				}
			})
			rc := newClient(t, fastOptions(reopen.url(), apiKey()))
			connect(t, rc, Subscription{Streams: []string{"blocks"}})
			ev := nextNot(t, rc, ReconnectingEvent)
			if ev.Name != want.reopen {
				t.Fatalf("reopen ended in %+v, want %s", ev, want.reopen)
			}
			if ev.Name == RefusedEvent && !errors.As(ev.Err, &apiErr) {
				t.Errorf("refused carries %v", ev.Err)
			}
		})
	}
}

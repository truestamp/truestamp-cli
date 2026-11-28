// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package sse

import (
	"errors"
	"io"
	"strings"
	"testing"
)

// parseAll reads every event of text, and the error that ended it.
func parseAll(text string) ([]rawEvent, error) {
	p := newParser(strings.NewReader(text))
	var out []rawEvent
	for {
		ev, err := p.next()
		if err != nil {
			return out, err
		}
		out = append(out, ev)
	}
}

// The parser reads the text/event-stream format as WHATWG writes it:
// LF, CRLF and lone CR line ends; comments; one leading space of a value
// dropped and a second kept; data lines joined by LF; a field with no
// colon read as an empty value; an id holding NUL ignored; a leading BOM
// dropped; an event without a blank line at the end of the stream
// discarded; and an event that names itself without data dispatched.
// Mutants killed: a CR left in the line (CRLF); the CR not ending a line;
// every leading space stripped; data lines joined without LF; the
// trailing LF of the data kept; an id carried over to the next event; a
// comment read as a field; a named event without data dropped.
func TestParser(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		text string
		want []rawEvent
	}{
		{"LF", "event: stream\nid: a\ndata: {\"x\":1}\n\n", []rawEvent{{"stream", "a", []byte(`{"x":1}`)}}},
		{"CRLF", "event: stream\r\nid: a\r\ndata: {}\r\n\r\n", []rawEvent{{"stream", "a", []byte(`{}`)}}},
		{"CR", "event: stream\rdata: {}\r\r", []rawEvent{{"stream", "", []byte(`{}`)}}},
		{"multi-line data", "data: one\ndata:two\ndata:  three\n\n", []rawEvent{{"message", "", []byte("one\ntwo\n three")}}},
		{"comments and pings", ": ping\n\n: hello\nevent: stream\n: in between\ndata: x\n\n", []rawEvent{{"stream", "", []byte("x")}}},
		{"field without colon", "data\n\n", []rawEvent{{"message", "", []byte("")}}},
		{"id with NUL ignored", "id: a\x00b\ndata: x\n\n", []rawEvent{{"message", "", []byte("x")}}},
		{"id belongs to its event", "id: a\ndata: x\n\ndata: y\n\n", []rawEvent{{"message", "a", []byte("x")}, {"message", "", []byte("y")}}},
		{"BOM", "\xEF\xBB\xBFevent: welcome\ndata: {}\n\n", []rawEvent{{"welcome", "", []byte("{}")}}},
		{"named event without data", "event: token_expired\n\n", []rawEvent{{"token_expired", "", nil}}},
		{"blank lines alone", "\n\n\n", nil},
		{"unknown and retry fields ignored", "retry: 10\nfoo: bar\ndata: x\n\n", []rawEvent{{"message", "", []byte("x")}}},
		{"unterminated event discarded", "data: x\n\ndata: y\n", []rawEvent{{"message", "", []byte("x")}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseAll(tc.text)
			if !errors.Is(err, io.EOF) {
				t.Fatalf("ended with %v, want EOF", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("events %+v, want %+v", got, tc.want)
			}
			for i := range got {
				if got[i].name != tc.want[i].name || got[i].id != tc.want[i].id || string(got[i].data) != string(tc.want[i].data) {
					t.Errorf("event %d: %+v, want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

// A line or an event's data over its bound ends the stream with an error
// instead of growing the buffer. Mutants killed: either bound removed.
func TestParserBounds(t *testing.T) {
	t.Parallel()

	if _, err := parseAll("data: " + strings.Repeat("x", maxLine) + "\n\n"); !errors.Is(err, errLineTooLong) {
		t.Errorf("long line: %v", err)
	}
	line := "data: " + strings.Repeat("x", maxLine/4) + "\n"
	if _, err := parseAll(strings.Repeat(line, 5) + "\n"); !errors.Is(err, errDataTooLong) {
		t.Errorf("long data: %v", err)
	}
}

// FuzzParse holds the parser to its bounds on any input: it never panics,
// and no event it returns holds more data than maxData.
func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		"event: welcome\ndata: {}\n\n",
		"event: stream\r\nid: item.updated:1:2\r\ndata: {\"stream\":\"blocks\"}\r\n\r\n",
		": ping\r\r\n\n",
		"\xEF\xBB\xBFdata\n\ndata:\n",
		"id: \x00\nevent\n\n",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		events, _ := parseAll(string(in))
		for _, ev := range events {
			if len(ev.data) > maxData {
				t.Fatalf("event data of %d octets", len(ev.data))
			}
		}
	})
}

// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package sse

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

// maxLine and maxData bound what one line and one event's data may hold,
// so a broken or hostile server cannot make the reader hold an unbounded
// buffer. An event the server sends is a few kilobytes at most.
const (
	maxLine = 1 << 20
	maxData = 1 << 20
)

var (
	errLineTooLong = errors.New("event stream line exceeds 1 MiB")
	errDataTooLong = errors.New("event stream event exceeds 1 MiB of data")
)

// rawEvent is one event as the stream carried it: its name ("message" when
// the server named none), the id given in the event itself ("" when none),
// and its data lines joined by LF.
type rawEvent struct {
	name string
	id   string
	data []byte
}

// parser reads the WHATWG text/event-stream format: lines ended by CRLF,
// LF or CR; a line starting with a colon is a comment (the server's
// ": ping"); "field: value" lines, one leading space of the value
// dropped; a blank line ends an event. Only the event, data and id fields
// are read; retry is ignored, since the client keeps its own backoff.
//
// Two choices differ from a browser's EventSource, both narrower: an id
// belongs only to the event that carries it (no last-event-id carried
// over, since the client never asks for a replay), and an event that
// names itself but has no data line is still dispatched, with empty data,
// so a bare "event: token_expired" is seen.
type parser struct {
	r      *bufio.Reader
	buf    []byte
	skipLF bool
	begun  bool
}

func newParser(r io.Reader) *parser {
	return &parser{r: bufio.NewReader(r)}
}

// next returns the next event, or the error that ended the stream. A line
// cut off by the end of the stream is discarded, as is an event not yet
// ended by a blank line.
func (p *parser) next() (rawEvent, error) {
	var (
		ev      rawEvent
		data    []byte
		hasData bool
	)
	for {
		line, err := p.readLine()
		if err != nil {
			return rawEvent{}, err
		}
		if len(line) == 0 {
			if !hasData && ev.name == "" {
				ev = rawEvent{}
				continue
			}
			if hasData {
				data = data[:len(data)-1]
			}
			ev.data = data
			if ev.name == "" {
				ev.name = "message"
			}
			return ev, nil
		}
		if line[0] == ':' {
			continue
		}
		field, value, found := bytes.Cut(line, []byte{':'})
		if found && len(value) > 0 && value[0] == ' ' {
			value = value[1:]
		}
		switch string(field) {
		case "event":
			ev.name = string(value)
		case "data":
			if len(data)+len(value)+1 > maxData {
				return rawEvent{}, errDataTooLong
			}
			data = append(data, value...)
			data = append(data, '\n')
			hasData = true
		case "id":
			if bytes.IndexByte(value, 0) < 0 {
				ev.id = string(value)
			}
		}
	}
}

// readLine returns the next line without its terminator. The returned
// slice is reused by the next call. A CR ends a line at once, and an LF
// right after it is skipped when the next line is read, so a lone CR at
// the end of what has arrived never waits for the byte after it.
func (p *parser) readLine() ([]byte, error) {
	p.buf = p.buf[:0]
	for {
		b, err := p.r.ReadByte()
		if err != nil {
			return nil, err
		}
		if p.skipLF {
			p.skipLF = false
			if b == '\n' {
				continue
			}
		}
		switch b {
		case '\n':
			return p.line(), nil
		case '\r':
			p.skipLF = true
			return p.line(), nil
		}
		p.buf = append(p.buf, b)
		if len(p.buf) > maxLine {
			return nil, errLineTooLong
		}
	}
}

// line returns the buffered line, with a UTF-8 byte order mark dropped
// from the first line of the stream.
func (p *parser) line() []byte {
	if !p.begun {
		p.begun = true
		return bytes.TrimPrefix(p.buf, []byte("\xEF\xBB\xBF"))
	}
	return p.buf
}

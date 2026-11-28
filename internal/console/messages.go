// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

// Package console implements the interactive `truestamp console` TUI: a
// multi-pane Bubble Tea application that follows the Truestamp event
// stream (internal/sse) and lets the user observe live events, create
// timestamped items, switch teams, and inspect connection diagnostics.
package console

import (
	"encoding/json/v2"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/truestamp/truestamp-cli/internal/sse"
	"github.com/truestamp/truestamp-cli/internal/teams"
)

// pushMsg wraps one server stream event as a tea.Msg.
type pushMsg struct {
	Event   string
	Payload []byte
}

// clockTickMsg re-renders the header clock once a second.
type clockTickMsg struct{}

// closedMsg is dispatched once the stream client has been closed.
type closedMsg struct{}

// rejoinedMsg fires when a stream that ended is open again.
type rejoinedMsg struct{}

// reconnectingMsg fires before every reopen attempt while the stream is
// down. Drives the header countdown ("reconnecting in 7s…") and is the
// trigger for the periodic outage markers in the Monitor pane.
type reconnectingMsg struct {
	Attempt       int
	NextAttemptAt time.Time
}

// reconnectTickMsg fires once per second while the session is down. It
// drives the countdown re-render and decides whether enough time has
// passed since the last outage marker to inject a fresh one.
type reconnectTickMsg struct{}

// tokenRefreshingMsg fires when the server ended the stream at the OAuth
// access token's expiry and the client is refreshing the token before it
// reopens the stream. Informational; the reconnect messages carry the
// visible status.
type tokenRefreshingMsg struct{}

// authFailedMsg fires when the credential can no longer open a stream (a
// dead OAuth session, a refused or revoked credential) and the client has
// stopped reopening it. The user must re-authenticate.
type authFailedMsg struct {
	Reason string
}

// refusedMsg fires when the server refused to reopen the stream for a
// reason waiting will not change, and the client stopped trying.
type refusedMsg struct {
	Err error
}

// watchesDroppedMsg fires once the stream is open again without its item
// watches, after the server refused to reopen it with them. Why is that
// refusal.
type watchesDroppedMsg struct {
	Welcome Welcome
	Why     error
}

// welcomeMsg is dispatched after the first stream opened, with its
// welcome (scope summary, stream catalog, server version).
type welcomeMsg struct {
	Welcome Welcome
}

// connectFailedMsg is dispatched if the first stream could not be opened.
type connectFailedMsg struct {
	Err error
}

// healthCheckResultMsg carries one completed health-check result up
// to the model. The connection pane batches these into its result
// table; ordering is preserved by the embedded Index field so the
// renderer can update rows in place rather than re-sorting on every
// arrival (rendering sort happens at View time).
type healthCheckResultMsg struct {
	Index  int
	Result healthResult
}

// healthCheckTickMsg drives the healthCheckPollInterval poll loop while the
// Connection pane is the active pane. The pane re-arms the next
// tick on each fire; tabbing away cancels the loop because the
// pane stops returning the tick command.
type healthCheckTickMsg struct{}

// teamMembershipsMsg carries the result of an asynchronous
// `GET /memberships` fetch from the Teams pane. Sent both at console
// startup (to populate the membership list) and on manual refresh.
// On error, Memberships is nil and Err is non-nil.
type teamMembershipsMsg struct {
	Memberships []teamRow
	Err         error
}

// teamAccessMsg carries the on-startup access check for the
// configured team: did the user lose membership, and if not, what's
// the role + team name to display? Empty TeamID means no team was
// configured (i.e. the check didn't run).
type teamAccessMsg struct {
	TeamID   string
	Found    bool
	Name     string
	Role     string
	Personal bool
	Err      error
}

// teamSwitchedMsg fires once a stream opened for another team: the
// Teams pane's switch, or the fall back to the default team when the
// configured one was refused. Welcome is the new stream's; Notice, when
// set, is the pane's one-line status for it. WatchesDropped, when set, is
// the server's refusal of the item watches, which the new stream opened
// without.
type teamSwitchedMsg struct {
	Welcome        Welcome
	Notice         string
	NoticeError    bool
	WatchesDropped error
}

// teamSwitchFailedMsg fires when the server refused a stream for a team.
// The pane renders the error code + message in red without persisting
// the change to config.
type teamSwitchFailedMsg struct {
	TeamID  string
	Code    string
	Message string
}

// teamCreatedMsg fires after a successful POST /teams. Carries the created
// team so the pane can confirm and refresh the membership list.
type teamCreatedMsg struct{ Team *teams.Team }

// teamCreateFailedMsg fires when POST /teams fails. The modal surfaces the
// (friendly-mapped) error and lets the user retry or cancel.
type teamCreateFailedMsg struct{ Err error }

// teamRow is the in-pane projection of a membership: just the
// fields rendered in the table. Decouples the pane from the
// internal/teams package's wire shape so test fixtures stay tight.
type teamRow struct {
	TeamID   string
	Name     string
	Role     string
	Personal bool
}

// Welcome is the event stream's first event: the scope the stream was
// opened for, the stream catalog of that scope, and the server's version.
type Welcome struct {
	Scope         ScopeSummary `json:"scope"`
	Streams       []StreamMeta `json:"streams"`
	ServerVersion string       `json:"server_version"`
}

// ScopeSummary mirrors the `scope` map in the welcome envelope.
type ScopeSummary struct {
	UserID string `json:"user_id"`
	TeamID string `json:"team_id"`
	Plan   string `json:"plan"`
}

// StreamMeta is one entry in the stream catalog.
type StreamMeta struct {
	ID    string `json:"id"`
	Scope string `json:"scope"`
	Title string `json:"title"`
}

// decodeWelcome reads a welcome's data.
func decodeWelcome(raw []byte) (Welcome, error) {
	var w Welcome
	err := json.Unmarshal(raw, &w)
	return w, err
}

// waitForPush is the bridge from the stream client to the Tea Update
// loop: each call yields one tea.Msg per event, and returning the next
// call from Update forms an unbounded queue. Once the client is closed it
// yields closedMsg.
func waitForPush(client *sse.Client) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-client.Done():
			return closedMsg{}
		case ev := <-client.Events():
			return eventMsg(ev)
		}
	}
}

// eventMsg turns one client event into the message the model handles.
func eventMsg(ev sse.Event) tea.Msg {
	switch ev.Name {
	case sse.ReconnectedEvent:
		return rejoinedMsg{}
	case sse.ReconnectingEvent:
		var s struct {
			Attempt       int    `json:"attempt"`
			NextAttemptAt string `json:"next_attempt_at"`
		}
		_ = json.Unmarshal(ev.Data, &s)
		at, _ := time.Parse(time.RFC3339Nano, s.NextAttemptAt)
		return reconnectingMsg{Attempt: s.Attempt, NextAttemptAt: at}
	case sse.TokenRefreshEvent:
		return tokenRefreshingMsg{}
	case sse.AuthFailedEvent:
		var s struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(ev.Data, &s)
		return authFailedMsg{Reason: s.Reason}
	case sse.RefusedEvent:
		return refusedMsg{Err: ev.Err}
	}
	return pushMsg{Event: ev.Name, Payload: ev.Data}
}

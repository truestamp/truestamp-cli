// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package console

// activeScope is the canonical source of truth for "what team is the
// console currently scoped to" inside the TUI. Every pane that needs
// to render the active team, the chrome header label, the
// Connection pane's scope rows, the Teams pane's ★ marker and active-
// team card, reads from this single struct on the root model
// instead of carrying its own copy.
//
// Update points are explicit and centralized in app.go's Update:
//
//   - welcomeMsg and teamSwitchedMsg → model.applyWelcomeToScope sets
//     UserID / Plan / TeamID from the stream's welcome (and clears
//     AccessLost), then fires fetchActiveDetailsCmd (REST) for the
//     team's name and role.
//   - teamAccessMsg → applies Name / Role / Personal for the team
//     id we're scoped to; flips AccessLost on a 403/404.
//
// Panes never mutate this struct directly, they read it during their
// View() to render the right thing.
type activeScope struct {
	// UserID + Plan come from the stream's welcome.
	UserID string
	Plan   string

	// TeamID is the team the event stream is open for: the welcome's
	// scope.team_id, which is the team the stream's tenant header named
	// (the configured team at launch, the Teams pane's choice after a
	// switch), or the server's default team when none was named.
	TeamID string

	// Name / Personal / Role come from the REST follow-up for TeamID.
	// Empty until it completes; renderers fall back gracefully.
	Name     string
	Personal bool
	Role     string

	// AccessLost is true when the configured TeamID is no longer
	// readable by this credential (membership revoked mid-session). The
	// Teams pane auto-activates and shows a corrective banner; the
	// Connection pane colors the team row red.
	AccessLost bool
}

// HeaderLabel returns a short label suitable for the chrome header's
// faint "active team" hint. Personal team gets a stable label; named
// teams use their server-side name. Empty when we don't yet have a
// resolved name (welcome hasn't arrived, or the scope follow-up
// hasn't completed).
func (s *activeScope) HeaderLabel() string {
	if s == nil {
		return ""
	}
	if s.Personal {
		return "Personal"
	}
	return s.Name
}

// applyTeamAccess copies the relevant fields out of a teamAccessMsg
// when the message refers to the team we're currently scoped to.
// Older messages for stale team ids (e.g. the active id was switched
// while a fetch was in flight) are ignored.
func (s *activeScope) applyTeamAccess(msg teamAccessMsg) {
	if msg.TeamID == "" || msg.TeamID != s.TeamID {
		return
	}
	if !msg.Found {
		s.AccessLost = true
		return
	}
	s.AccessLost = false
	s.Name = msg.Name
	s.Personal = msg.Personal
	s.Role = msg.Role
}

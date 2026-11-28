// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package console

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	ltable "charm.land/lipgloss/v2/table"
	"github.com/truestamp/truestamp-cli/internal/config"
	"github.com/truestamp/truestamp-cli/internal/jsonapi"
	"github.com/truestamp/truestamp-cli/internal/sse"
	"github.com/truestamp/truestamp-cli/internal/teams"
	"github.com/truestamp/truestamp-cli/internal/ui"
)

// init wires the on-disk persistence helper. Test packages can
// reassign persistTeamSelection before constructing a teamModel to
// avoid touching the user's real config file.
func init() {
	persistTeamSelection = config.SetTeam
}

// teamPaneState enumerates the pane's render branches.
type teamPaneState int

const (
	teamPaneLoading teamPaneState = iota
	teamPaneReady
	teamPaneError
)

// teamModel renders the membership list and the currently-active
// team card. `enter` switches the console to the cursor's team: it opens
// the event stream for that team (the tenant header), which replaces the
// current one once its welcome arrives, and persists the new active team
// to config.toml when it does.
//
// The active team lives on the shared activeScope the pane reads through
// m.scope (see scope.go): scope.TeamID is the team the event stream is
// open for, from the stream's welcome. It is the value rendered in the
// "Active team" card and marked with ★ in the membership table, so it
// tracks server reality. The stream opens for the configured team at
// launch, so the console starts where the user left off.
type teamModel struct {
	apiURL string
	client streamUpdater

	// scope points at the root model's activeScope so the pane
	// always renders against the canonical state, no local copies
	// of the active team's id / name / role.
	scope *activeScope

	state         teamPaneState
	memberships   []teamRow
	listErr       error
	listFetchedAt time.Time

	// Cursor-driven row selection. Index into memberships.
	cursor int

	// notice: a transient one-line status (success/failure of the
	// last switch, etc). Cleared on the next user input.
	notice      string
	noticeError bool

	// create is the open create-team modal (nil when closed). While
	// non-nil the pane renders the modal instead of the membership list
	// and routes input to it.
	create *teamCreateModel
}

func newTeamModel(apiURL string, scope *activeScope, client streamUpdater) *teamModel {
	return &teamModel{
		apiURL: apiURL,
		scope:  scope,
		client: client,
		state:  teamPaneLoading,
	}
}

// fetchActiveDetailsCmd loads the active team's name + role for the
// shared scope state. Used by the root model after a welcome arrives
// and by the Teams pane on `r` refresh. The resulting teamAccessMsg flows through the root
// Update, which mutates m.scope; this pane just reads from it.
func (m *teamModel) fetchActiveDetailsCmd(teamID string) tea.Cmd {
	if teamID == "" {
		return func() tea.Msg { return teamAccessMsg{TeamID: "", Found: true} }
	}
	apiURL := m.apiURL
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cfg := teams.Config{APIURL: apiURL, Team: teamID}
		t, err := teams.GetTeam(ctx, cfg, teamID)
		if err != nil {
			return teamAccessMsg{TeamID: teamID, Found: false, Err: err}
		}
		role, _ := teams.GetMyRoleOnTeam(ctx, cfg, teamID)
		return teamAccessMsg{
			TeamID:   teamID,
			Found:    true,
			Name:     t.Name,
			Role:     role,
			Personal: t.Personal,
		}
	}
}

// fetchMembershipsCmd is the tea.Cmd run on init / refresh, over the
// JSON:API. Errors flow back through teamMembershipsMsg.
func (m *teamModel) fetchMembershipsCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		ms, err := teams.ListMyMemberships(ctx, teams.Config{
			APIURL: m.apiURL, Team: m.scope.TeamID,
		})
		if err != nil {
			return teamMembershipsMsg{Err: err}
		}
		rows := make([]teamRow, 0, len(ms))
		for _, mem := range ms {
			r := teamRow{TeamID: mem.TeamID, Role: mem.Role}
			if mem.Team != nil {
				r.Name = mem.Team.Name
				r.Personal = mem.Team.Personal
			}
			rows = append(rows, r)
		}
		// Personal team first (exactly one per user), then privilege
		// rank Owner → Admin → Member → Viewer, then alphabetical
		// within each rank. Matches the order in `truestamp teams
		// list` so the user sees a uniform layout across the CLI
		// and console.
		sort.SliceStable(rows, func(i, j int) bool {
			if rows[i].Personal != rows[j].Personal {
				return rows[i].Personal
			}
			ri, rj := teams.PrivilegeRank(rows[i].Role), teams.PrivilegeRank(rows[j].Role)
			if ri != rj {
				return ri < rj
			}
			return rows[i].Name < rows[j].Name
		})
		return teamMembershipsMsg{Memberships: rows}
	}
}

// Init kicks off the membership-list fetch. The active-team
// details fetch is fired by the root model after the welcome
// envelope arrives, see model.applyWelcomeToScope in app.go.
func (m *teamModel) Init() tea.Cmd {
	return m.fetchMembershipsCmd()
}

// Update handles tea messages routed to the team pane. The shared
// scope state (m.scope) is mutated by the root model in app.go; this
// pane only mutates pane-local state (cursor, notice, memberships,
// state machine).
func (m *teamModel) Update(msg tea.Msg) (*teamModel, tea.Cmd) {
	// Create-modal sub-loop: while the modal is open it owns keyboard +
	// cursor-blink input. Create-lifecycle and membership messages are
	// still handled there so the list underneath is fresh when it closes.
	if m.create != nil {
		return m.updateCreating(msg)
	}

	switch msg := msg.(type) {
	case teamMembershipsMsg:
		if msg.Err != nil {
			m.state = teamPaneError
			m.listErr = msg.Err
			return m, nil
		}
		m.memberships = msg.Memberships
		m.state = teamPaneReady
		m.listErr = nil
		m.listFetchedAt = time.Now()
		// Position the cursor on the active row when present.
		m.cursor = 0
		for i, r := range m.memberships {
			if r.TeamID == m.scope.TeamID {
				m.cursor = i
				break
			}
		}
		return m, nil

	case teamSwitchedMsg:
		if msg.Notice != "" {
			m.notice = msg.Notice
			m.noticeError = msg.NoticeError
		}
		// Refresh the membership list so any name updates pulled
		// in from the new scope are reflected.
		return m, m.fetchMembershipsCmd()

	case teamSwitchFailedMsg:
		m.notice = fmt.Sprintf("%s: %s", msg.Code, msg.Message)
		m.noticeError = true
		return m, nil

	case teamCreatedMsg:
		// Reaches the top level only when the modal is already closed (an
		// open modal handles this in updateCreating). Honors the
		// "create completes even if you tab away" contract: confirm +
		// refresh the membership list.
		m.notice = "Created " + teamCreatedName(msg.Team) + "."
		m.noticeError = false
		return m, m.fetchMembershipsCmd()

	case teamCreateFailedMsg:
		m.notice = "Create failed: " + friendlyCreateError(msg.Err)
		m.noticeError = true
		return m, nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m *teamModel) handleKey(msg tea.KeyPressMsg) (*teamModel, tea.Cmd) {
	switch s := msg.String(); s {
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
		m.notice = ""
		return m, nil
	case "down", "j":
		if m.cursor < len(m.memberships)-1 {
			m.cursor++
		}
		m.notice = ""
		return m, nil
	case "r":
		m.notice = ""
		m.state = teamPaneLoading
		// Refresh: re-pull memberships and re-fetch active team
		// details. The stream's scope itself doesn't change here.
		return m, tea.Batch(m.fetchMembershipsCmd(), m.fetchActiveDetailsCmd(m.scope.TeamID))
	case "enter":
		return m.handleSetActive()
	case "c":
		m.notice = ""
		return m, m.openCreate()
	}
	return m, nil
}

func (m *teamModel) handleSetActive() (*teamModel, tea.Cmd) {
	if m.cursor < 0 || m.cursor >= len(m.memberships) {
		return m, nil
	}
	row := m.memberships[m.cursor]
	if row.TeamID == m.scope.TeamID {
		m.notice = "Already the active team."
		m.noticeError = false
		return m, nil
	}
	// Fire immediately on `enter`. The cursor lives on the row the user
	// is intentionally looking at, so a single press is unambiguous,
	// no confirmation step.
	m.notice = "Switching to " + teamRowDisplayName(row) + "…"
	m.noticeError = false
	return m, m.switchCmd(row)
}

// switchCmd opens the event stream for row's team and, once it has
// opened, persists the team with config.SetTeam (only then: a team the
// stream is not open for is never written).
func (m *teamModel) switchCmd(row teamRow) tea.Cmd {
	client := m.client
	if client == nil {
		return func() tea.Msg {
			return teamSwitchFailedMsg{TeamID: row.TeamID, Code: "internal", Message: "no event stream client"}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), streamChangeTimeout)
		defer cancel()
		w, dropped, err := openForTeam(ctx, client, row.TeamID)
		if err != nil {
			return switchFailure(row.TeamID, err)
		}
		// A failed write is a degraded success: the session is on the new
		// team, and the next launch opens on the config file's team.
		_ = persistTeamSelection(row.TeamID)
		return teamSwitchedMsg{Welcome: w, Notice: "Switched to " + teamRowDisplayName(row), WatchesDropped: dropped}
	}
}

// dropTenantCmd reopens the event stream for the server's default team
// after the server refused the stream for team lost, as it does once the
// user is no longer a member. config.toml is left as it is.
func (m *teamModel) dropTenantCmd(lost string, why error) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), streamChangeTimeout)
		defer cancel()
		w, dropped, err := openForTeam(ctx, client, "")
		if err != nil {
			return connectFailedMsg{Err: err}
		}
		return teamSwitchedMsg{
			Welcome:        w,
			Notice:         fmt.Sprintf("Team %s refused the console (%s); now on your default team.", lost, why.Error()),
			NoticeError:    true,
			WatchesDropped: dropped,
		}
	}
}

// openForTeam opens the event stream for team ("" for the server's
// default), with the current stream set. When the server refuses that set
// for a reason other than the team, the item watches are dropped and the
// catalog streams alone asked for: an item of the old team may not be
// readable in the new one. dropped is that refusal, nil when the watches
// were kept.
func openForTeam(ctx context.Context, client streamUpdater, team string) (w Welcome, dropped, err error) {
	raw, err := client.Update(ctx, func(s sse.Subscription) sse.Subscription {
		s.Tenant = team
		return s
	})
	var apiErr *jsonapi.APIError
	if errors.As(err, &apiErr) && apiErr.Header != "tenant" {
		dropped = err
		raw, err = client.Update(ctx, func(s sse.Subscription) sse.Subscription {
			s.Tenant = team
			s.Streams = slices.DeleteFunc(slices.Clone(s.Streams), isItemWatch)
			return s
		})
	}
	if err != nil {
		return Welcome{}, nil, err
	}
	w, err = decodeWelcome(raw)
	if err != nil {
		return Welcome{}, nil, fmt.Errorf("decode welcome: %w", err)
	}
	return w, dropped, nil
}

// isItemWatch reports whether a stream id is one item's own stream,
// items.<ref>, rather than a catalog stream such as items.team.
func isItemWatch(id string) bool {
	return strings.HasPrefix(id, "items.") && id != "items.team"
}

// isWatchRefusal reports whether err is the server's refusal of a stream
// set for one of its item watches (the item was deleted, or can no longer
// be read): a 403 that names no header, where a refused team names
// tenant.
func isWatchRefusal(err error) bool {
	var apiErr *jsonapi.APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusForbidden && apiErr.Header == ""
}

// switchFailure tells why the stream for team did not open: the server's
// code and detail for a refusal, or the transport's error.
func switchFailure(team string, err error) teamSwitchFailedMsg {
	var apiErr *jsonapi.APIError
	if errors.As(err, &apiErr) {
		code := apiErr.Code
		if code == "" {
			code = fmt.Sprintf("HTTP %d", apiErr.Status)
		}
		return teamSwitchFailedMsg{TeamID: team, Code: code, Message: apiErr.Detail}
	}
	return teamSwitchFailedMsg{TeamID: team, Code: "transport", Message: err.Error()}
}

func teamRowDisplayName(r teamRow) string {
	name := r.Name
	if name == "" {
		name = r.TeamID
	}
	if r.Personal {
		name += " (personal)"
	}
	return name
}

// persistTeamSelection is a function variable so the test suite can
// stub out the on-disk write. Defaults to the real `config.SetTeam`
// at runtime; assigned in the package init below.
var persistTeamSelection func(string) error

// View renders the active pane to the body area: the create modal when
// open, otherwise the active-team card, an optional access-loss banner and
// notice, the "+ New team" hint, and the memberships table.
func (m *teamModel) View(width, height int) string {
	if m.create != nil {
		return paneStyle(width, height).Render(m.create.render(width))
	}

	var sections []string
	sections = append(sections, m.renderActiveSection())
	if m.scope.AccessLost && m.scope.TeamID != "" {
		sections = append(sections, m.renderAccessLoss())
	}
	if m.notice != "" {
		sections = append(sections, m.renderNotice())
	}
	sections = append(sections, m.renderCreateHint())
	switch m.state {
	case teamPaneLoading:
		sections = append(sections, m.renderLoading())
	case teamPaneError:
		sections = append(sections, m.renderListError())
	case teamPaneReady:
		sections = append(sections, m.renderMemberships())
	}
	return paneStyle(width, height).Render(strings.Join(sections, "\n\n"))
}

// renderCreateHint shows the "+ New team" affordance and its `c` mnemonic.
func (m *teamModel) renderCreateHint() string {
	return teamCreateBtn.Render("+ New team") +
		teamFaintStyle.Render("  press c to create a new team")
}

// activeMembership returns the current row for the active team id, if
// any. Used to drive the active-team card.
func (m *teamModel) activeMembership() *teamRow {
	if m.scope.TeamID == "" {
		return nil
	}
	for i := range m.memberships {
		if m.memberships[i].TeamID == m.scope.TeamID {
			return &m.memberships[i]
		}
	}
	return nil
}

func (m *teamModel) renderActiveSection() string {
	title := teamSectionTitle.Render("Active team")
	if m.scope.TeamID == "" {
		body := teamFaintStyle.Render(
			"  No team is configured. Pick one below with `enter`, or run\n  `truestamp teams use` outside the console.")
		return title + "\n" + body
	}

	rows := [][]string{
		{"id", m.scope.TeamID},
	}
	// Prefer the shared scope's name/role since they update from
	// switch replies and access checks. Fall back to the membership
	// list's row when the scope hasn't been populated yet.
	if m.scope.Name != "" {
		display := m.scope.Name
		if m.scope.Personal {
			display += " (personal)"
		}
		rows = append(rows, []string{"name", display})
	} else if row := m.activeMembership(); row != nil {
		rows = append(rows, []string{"name", teamRowDisplayName(*row)})
	}
	if m.scope.Role != "" {
		rows = append(rows, []string{"role", teams.FormatRole(m.scope.Role)})
	} else if row := m.activeMembership(); row != nil && row.Role != "" {
		rows = append(rows, []string{"role", teams.FormatRole(row.Role)})
	}
	tbl := teamKVTable(rows)
	return title + "\n" + tbl.Render()
}

func (m *teamModel) renderAccessLoss() string {
	body := strings.Builder{}
	body.WriteString(teamErrTitle.Render("Membership lost"))
	body.WriteString("\n\n  ")
	body.WriteString(teamErrHeadline.Render(
		"You no longer have access to team " + m.scope.TeamID + "."))
	body.WriteString("\n  ")
	body.WriteString(teamFaintStyle.Render(
		"Press `enter` on a team below to switch, or quit and run `truestamp teams use --clear`."))
	return body.String()
}

func (m *teamModel) renderNotice() string {
	style := teamNoticeOK
	if m.noticeError {
		style = teamNoticeBad
	}
	return "  " + style.Render(m.notice)
}

func (m *teamModel) renderLoading() string {
	return teamSectionTitle.Render("Memberships") + "\n  " +
		teamFaintStyle.Render("· loading your teams…")
}

func (m *teamModel) renderListError() string {
	body := teamSectionTitle.Render("Memberships") + "\n  " +
		teamFailStyle.Render("Could not load memberships.")
	if m.listErr != nil {
		body += "\n  " + teamFaintStyle.Render(m.listErr.Error())
	}
	body += "\n  " + teamFaintStyle.Render("Press `r` to retry.")
	return body
}

func (m *teamModel) renderMemberships() string {
	if len(m.memberships) == 0 {
		return teamSectionTitle.Render("Memberships") + "\n  " +
			teamFaintStyle.Render("No teams yet, press c to create one.")
	}

	// Two leading one-cell marker columns keep rows from shifting:
	// column 0 = cursor (▸), column 1 = active-team star (★).
	rows := make([][]string, 0, len(m.memberships)+1)
	rows = append(rows, []string{"", "", "NAME", "ROLE", "TEAM ID"})
	for i, r := range m.memberships {
		cursor := " "
		if i == m.cursor {
			cursor = "▸"
		}
		star := " "
		if r.TeamID == m.scope.TeamID {
			star = "★"
		}
		name := r.Name
		if name == "" {
			name = r.TeamID
		}
		if r.Personal {
			name += " (personal)"
		}
		rows = append(rows, []string{cursor, star, name, teams.FormatRole(r.Role), r.TeamID})
	}

	tbl := ui.CompactTable().
		StyleFunc(func(row, col int) lipgloss.Style {
			base := lipgloss.NewStyle().PaddingLeft(2).PaddingRight(1)
			if row == 0 {
				return base.Foreground(ui.Label).Bold(true)
			}
			if row-1 == m.cursor {
				return base.Foreground(ui.Accent).Bold(col == 0)
			}
			return base.Foreground(ui.Value)
		}).
		Rows(rows...)

	return teamSectionTitle.Render("Memberships") + "\n" + tbl.Render()
}

// teamKVTable mirrors connection.go's keyValueTable but stays
// pane-local so the team pane can evolve its styling without
// touching the connection pane.
func teamKVTable(rows [][]string) *ltable.Table {
	return ltable.New().
		Border(lipgloss.HiddenBorder()).
		BorderTop(false).
		BorderBottom(false).
		BorderLeft(false).
		BorderRight(false).
		BorderColumn(false).
		BorderRow(false).
		BorderHeader(false).
		Rows(rows...).
		StyleFunc(func(_, col int) lipgloss.Style {
			switch col {
			case 0:
				return teamKeyStyle.PaddingLeft(2).PaddingRight(2)
			case 1:
				return teamValueStyle
			}
			return lipgloss.NewStyle()
		})
}

var (
	teamSectionTitle = lipgloss.NewStyle().Bold(true).Foreground(ui.Accent)
	teamKeyStyle     = lipgloss.NewStyle().Foreground(ui.Label)
	teamValueStyle   = lipgloss.NewStyle().Foreground(ui.Value)
	teamFaintStyle   = lipgloss.NewStyle().Foreground(ui.Dim)
	teamFailStyle    = lipgloss.NewStyle().Foreground(ui.Red)
	teamErrTitle     = lipgloss.NewStyle().Bold(true).Foreground(ui.Red)
	teamErrHeadline  = lipgloss.NewStyle().Foreground(ui.Red)
	teamNoticeOK     = lipgloss.NewStyle().Foreground(ui.Green)
	teamNoticeBad    = lipgloss.NewStyle().Foreground(ui.Red)
)

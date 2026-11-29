// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package console

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/truestamp/truestamp-cli/internal/auth"
	"github.com/truestamp/truestamp-cli/internal/console/chrome"
	"github.com/truestamp/truestamp-cli/internal/console/keys"
	"github.com/truestamp/truestamp-cli/internal/jsonapi"
	"github.com/truestamp/truestamp-cli/internal/logging"
	"github.com/truestamp/truestamp-cli/internal/sse"
)

// connectTimeout bounds opening the first stream, up to its welcome.
const connectTimeout = 15 * time.Second

// Run launches the interactive console TUI. Blocks until the user quits.
func Run(ctx context.Context, opts Options) error {
	logger := opts.Logger
	if logger == nil {
		logger = logging.Discard()
	}
	azr := opts.Authorizer
	if azr == nil {
		azr = auth.Default()
	}

	client, err := sse.New(sse.Options{URL: opts.EventsURL, Authorizer: azr, Logger: logger})
	if err != nil {
		return fmt.Errorf("sse.New: %w", err)
	}

	mdl := newModel(client, opts, logger)

	// Mouse capture is intentionally OFF (model.View leaves
	// MouseMode at the zero value, MouseModeNone). With capture on,
	// the terminal sends mouse events to the program and disables
	// native click-drag text selection, defeating the Detail
	// Panel's purpose of letting operators copy full untruncated
	// hashes / IDs out of the TUI. Keyboard scroll (↑/↓/j/k/PgUp
	// /PgDn/g/G) handles the waterfall fine without a trackpad.
	p := tea.NewProgram(mdl, tea.WithContext(ctx))

	// Open the first stream in a goroutine after the program has started,
	// so the initial render can show "connecting…" immediately.
	go func() {
		connectCtx, cancel := context.WithTimeout(ctx, connectTimeout)
		defer cancel()
		msgs := connect(connectCtx, client, opts.ActiveTeamID, logger)
		for _, msg := range msgs {
			p.Send(msg)
		}
	}()

	_, runErr := p.Run()
	client.Close()
	return runErr
}

// connect opens the first stream, for the configured team. When the
// server refuses that team, the stream is opened for the server's default
// team instead and the refusal is told on the Teams pane. The stream set
// is empty: the catalog is in the welcome, and the Monitor then asks for
// all of it.
func connect(ctx context.Context, client *sse.Client, team string, logger *slog.Logger) []tea.Msg {
	var msgs []tea.Msg
	raw, err := client.Connect(ctx, sse.Subscription{Tenant: team})
	var apiErr *jsonapi.APIError
	if team != "" && errors.As(err, &apiErr) && apiErr.Header == "tenant" {
		msgs = append(msgs, switchFailure(team, err))
		raw, err = client.Connect(ctx, sse.Subscription{})
	}
	if err != nil {
		logger.Warn("console connect failed", "err", err.Error())
		return append(msgs, connectFailedMsg{Err: err})
	}
	w, err := decodeWelcome(raw)
	if err != nil {
		return append(msgs, connectFailedMsg{Err: fmt.Errorf("decode welcome: %w", err)})
	}
	logger.Info("console connected")
	return append(msgs, welcomeMsg{Welcome: w})
}

// Options carries the runtime configuration into the TUI.
type Options struct {
	// EventsURL is the event stream's URL, {base}/api/events.
	EventsURL string

	// Authorizer supplies the credential of the event stream and of every
	// JSON:API call (OAuth or API key, as the Authorization header).
	// Defaults to auth.Default().
	Authorizer auth.Authorizer

	// APIURL is the base JSON:API URL (e.g. https://www.truestamp.com/api/json).
	// Threaded into the Teams and New Item panes so they can call the
	// JSON:API without re-importing the top-level config package.
	APIURL string

	// ActiveTeamID is the team id currently stored in config.toml: the
	// first stream is opened for it. May be empty when no team has been
	// configured yet.
	ActiveTeamID string

	// Logger receives diagnostic / postmortem entries from the
	// stream client and from the TUI itself. May be nil, the
	// TUI substitutes a discard logger so panes can call Log methods
	// unconditionally.
	Logger *slog.Logger

	// LogFilePath is shown on the Connection pane so the user can
	// `tail -f` it if they need to debug something.
	LogFilePath string

	// ConfigFilePath is the path to the user's TOML settings file
	// (e.g. ~/.config/truestamp/config.toml on macOS/Linux). Surfaced
	// on the Connection pane so a user who can't sign in can find
	// the file and edit it directly without knowing CLI internals.
	// May be empty when the platform's home directory can't be
	// resolved; the pane suppresses the line in that case.
	ConfigFilePath string

	// HealthTargets is the list of services the Connection pane
	// probes for liveness. Populated by cmd/console.go from the
	// active configuration, so a user-overridden base_url flows
	// through to the derived health / keyring URLs. Empty disables
	// the section entirely.
	HealthTargets []HealthTarget
}

// pane identifies the active pane.
type pane int

const (
	paneMonitor pane = iota
	paneNewItem
	paneTeam
	paneConnection
)

// numPanes is the count of registered panes, used for cyclic
// next/prev navigation in Update. Adding a new pane requires
// updating this constant alongside the enum and the title() switch.
const numPanes = 4

func (p pane) title() string {
	switch p {
	case paneMonitor:
		return "Monitor"
	case paneNewItem:
		return "New Item"
	case paneTeam:
		return "Teams"
	case paneConnection:
		return "Connection"
	default:
		return "?"
	}
}

// model is the root Bubble Tea model.
type model struct {
	client *sse.Client
	opts   Options
	log    *slog.Logger

	// Connection state.
	state   connState
	welcome Welcome
	connErr error

	// Reconnect bookkeeping. Populated by reconnectingMsg events from
	// the stream client and consumed by the header countdown and the
	// Monitor pane's outage markers.
	reconnectAttempt int
	nextAttemptAt    time.Time
	disconnectedAt   time.Time
	lastOutageMark   time.Time

	// Active pane.
	active pane

	// Window size.
	width, height int

	// Page chrome, owns header/footer rendering and theme. Built
	// once at startup; pane Views render into the body area.
	theme               *chrome.Theme
	footer              chrome.Footer
	appKeys             keys.AppKeys
	monitorKeys         keys.MonitorKeys
	newItemKeys         keys.NewItemKeys
	newItemWatchingKeys keys.NewItemWatchingKeys
	teamKeys            keys.TeamKeys
	teamCreateKeys      keys.TeamCreateKeys
	connKeys            keys.ConnectionKeys

	// confirmingQuit is true while the "Really quit? y/n" prompt is
	// up. Set by q (when the active pane isn't accepting text input)
	// or by ctrl+c. y/Y/enter confirms; any other key cancels;
	// double-ctrl+c hard-quits without further confirmation.
	confirmingQuit bool

	// scope is the canonical "what team am I on" state, shared across
	// the chrome header, the Connection pane's scope rows, and the
	// Teams pane's renderer. Mutated only inside Update, via
	// model.applyWelcomeToScope and activeScope.applyTeamAccess. Panes
	// read from it in their View().
	scope activeScope

	// Pane-specific state.
	monitor    *monitorModel
	newItem    *newItemModel
	team       *teamModel
	connection *connectionModel
}

type connState int

const (
	connConnecting connState = iota
	connConnected
	connReconnecting
	connClosed
	connFailed
)

func newModel(client *sse.Client, opts Options, log *slog.Logger) *model {
	theme := chrome.NewTheme()
	appKeys := keys.NewAppKeys()
	m := &model{
		client:              client,
		opts:                opts,
		log:                 log,
		state:               connConnecting,
		active:              paneMonitor,
		theme:               theme,
		footer:              chrome.NewFooter(theme),
		appKeys:             appKeys,
		monitorKeys:         keys.NewMonitorKeys(appKeys),
		newItemKeys:         keys.NewNewItemKeys(appKeys),
		newItemWatchingKeys: keys.NewNewItemWatchingKeys(appKeys),
		teamKeys:            keys.NewTeamKeys(appKeys),
		teamCreateKeys:      keys.NewTeamCreateKeys(appKeys),
		connKeys:            keys.NewConnectionKeys(appKeys),
	}
	// The stream's welcome fills in the shared active-team state.
	m.monitor = newMonitorModel(client, log)
	m.newItem = newNewItemModel(client, opts.APIURL, &m.scope)
	m.team = newTeamModel(opts.APIURL, &m.scope, client)
	m.connection = newConnectionModel(opts.LogFilePath, opts.ConfigFilePath, opts.HealthTargets, &m.scope)
	return m
}

func (m *model) Init() tea.Cmd {
	// huh.Form needs its Init() called before it can produce output.
	// Batching the form's Init at the root keeps the New Item pane
	// in a renderable state from the first frame. The Teams pane
	// also kicks off its initial GET /memberships + access-check
	// fetches so the membership table populates while the stream
	// opens in parallel. The clock tick re-renders the header clock.
	return tea.Batch(m.newItem.form.Init(), m.team.Init(), clockTickCmd())
}

// clockTickCmd schedules the next header clock re-render.
func clockTickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return clockTickMsg{} })
}

// outageMarkerInterval gates how often we drop a synthetic "server
// down" line into the Monitor's waterfall while the session is in
// reconnect. The first marker fires immediately when we lose the
// connection; subsequent ones fire every interval. A short interval
// keeps the gap visually obvious in the scrollback without flooding
// the buffer.
const outageMarkerInterval = 10 * time.Second

// reconnectTickCmd schedules a reconnectTickMsg one second from now.
// Update returns it back into the chain while the session is in the
// reconnecting state, then lets the chain die when state flips to
// connected.
func reconnectTickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg {
		return reconnectTickMsg{}
	})
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case tea.KeyPressMsg:
		// Quit-confirmation prompt has the highest precedence, it
		// pre-empts every other binding so the user can answer
		// without being misinterpreted by pane handlers.
		if m.confirmingQuit {
			switch msg.String() {
			case "y", "Y", "enter":
				return m, tea.Quit
			case "ctrl+c":
				// Double-ctrl+c bypasses confirmation as a panic
				// quit.
				return m, tea.Quit
			default:
				m.confirmingQuit = false
				return m, nil
			}
		}

		// Global bindings handled at the root. Plain `tab` is
		// deliberately NOT handled here, it falls through to the
		// active pane (the New Item form needs it for field
		// navigation). Pane switching uses `]` / `[` / `1` / `2` / `3` / `4`.
		//
		// `q` and `ctrl+c` both raise the quit-confirmation prompt.
		// `q` is only consumed when the active pane isn't expecting
		// typed text, otherwise the user couldn't type "q" into a
		// form field. `ctrl+c` is always consumed.
		switch keyStr := msg.String(); keyStr {
		case "ctrl+c":
			m.confirmingQuit = true
			return m, nil
		case "q":
			if !m.activePaneAcceptsTextInput() {
				m.confirmingQuit = true
				return m, nil
			}
		}

		// Pane navigation + help toggle. While the create-team modal is
		// open it is fully modal, it captures every key (except ctrl+c)
		// so the plain-key pane bindings (1-4, [, ], ?) land in the name
		// field instead of switching panes (a team named "Q3" must be
		// typable). ctrl+tab / ctrl+shift+tab still switch panes.
		modalOpen := m.teamModalOpen()
		switch {
		case key.Matches(msg, m.appKeys.NextPane) && (!modalOpen || msg.String() == "ctrl+tab"):
			return m, m.activatePane((m.active + 1) % numPanes)
		case key.Matches(msg, m.appKeys.PrevPane) && (!modalOpen || msg.String() == "ctrl+shift+tab"):
			return m, m.activatePane((m.active + numPanes - 1) % numPanes)
		case !modalOpen && key.Matches(msg, m.appKeys.GoMonitor):
			return m, m.activatePane(paneMonitor)
		case !modalOpen && key.Matches(msg, m.appKeys.GoNewItem):
			return m, m.activatePane(paneNewItem)
		case !modalOpen && key.Matches(msg, m.appKeys.GoTeam):
			return m, m.activatePane(paneTeam)
		case !modalOpen && key.Matches(msg, m.appKeys.GoConnection):
			return m, m.activatePane(paneConnection)
		case !modalOpen && key.Matches(msg, m.appKeys.ToggleHelp):
			m.footer.SetShowAll(!m.footer.ShowAll())
			return m, nil
		}

		// Connection-pane-specific keys (only when that pane is
		// active). Refresh triggers an immediate health-check
		// re-poll, throttled by canRunManualHealthCheck so a held
		// key can't hammer external services.
		if m.active == paneConnection && key.Matches(msg, m.connKeys.Refresh) {
			if m.connection.canRunManualHealthCheck() {
				return m, m.connection.dispatchAllChecks(context.Background())
			}
			return m, nil
		}

	case welcomeMsg:
		m.state = connConnected
		m.welcome = msg.Welcome
		m.monitor.applyWelcome(msg.Welcome)
		m.connection.applyWelcome(msg.Welcome)
		return m, tea.Batch(
			m.monitor.subscribeAllStreams(),
			m.applyWelcomeToScope(msg.Welcome),
			waitForPush(m.client),
		)

	case connectFailedMsg:
		m.state = connFailed
		m.connErr = msg.Err
		m.connection.setConnError(msg.Err, m.opts.EventsURL)
		// Surface the diagnostic pane so the user sees the friendly
		// error explanation immediately, not a cryptic header banner.
		// They can still tab back to Monitor / New Item if they want
		// to read the empty-state placeholders. activatePane also
		// arms the health-check poll loop so the user sees right
		// away whether their internet or just the Truestamp service
		// is the problem.
		return m, m.activatePane(paneConnection)

	case healthCheckTickMsg:
		// Tick fired while the user is on the Connection pane: kick
		// off another wave and re-arm. tickHealthChecks returns nil
		// if the user has tabbed away in the meantime, breaking
		// the chain.
		return m, m.connection.tickHealthChecks(context.Background())

	case healthCheckResultMsg:
		m.connection.applyHealthResult(msg)
		return m, nil

	case closedMsg:
		m.state = connClosed
		return m, nil

	case clockTickMsg:
		return m, clockTickCmd()

	case rejoinedMsg:
		// The stream that ended is open again, for the same streams and
		// team, so nothing needs replaying.
		m.closeOutage()
		return m, waitForPush(m.client)

	case reconnectingMsg:
		if m.disconnectedAt.IsZero() {
			m.disconnectedAt = time.Now()
		}
		m.state = connReconnecting
		m.reconnectAttempt = msg.Attempt
		m.nextAttemptAt = msg.NextAttemptAt
		// Drop a marker immediately so the gap is visible the moment
		// we lose the connection, not 10s later.
		if m.lastOutageMark.IsZero() {
			m.monitor.appendOutageMarker(m.disconnectedAt, time.Now(), false)
			m.lastOutageMark = time.Now()
		}
		return m, tea.Batch(reconnectTickCmd(), waitForPush(m.client))

	case reconnectTickMsg:
		if m.state != connReconnecting {
			// Reconnect succeeded between ticks, stop the ticker chain.
			return m, nil
		}
		// Once we've been down for the full marker interval since the
		// last marker, drop another one into the waterfall.
		now := time.Now()
		if now.Sub(m.lastOutageMark) >= outageMarkerInterval {
			m.monitor.appendOutageMarker(m.disconnectedAt, now, false)
			m.lastOutageMark = now
		}
		return m, reconnectTickCmd()

	case tokenRefreshingMsg:
		// The server ended the stream at the OAuth access token's expiry;
		// the client is refreshing the token and reopening the stream.
		// The reconnect events that follow drive the visible header
		// status, just keep pumping.
		m.log.Info("oauth access token expired; refreshing and reopening the stream")
		return m, waitForPush(m.client)

	case authFailedMsg:
		// The credential can no longer open a stream; the client stopped
		// reconnecting. Surface a clear re-login prompt on the
		// Connection pane.
		m.state = connFailed
		m.connErr = authFailure(msg.Reason)
		m.connection.setConnError(m.connErr, m.opts.EventsURL)
		m.log.Warn("credential refused; reconnect stopped", "reason", msg.Reason)
		return m, tea.Batch(m.activatePane(paneConnection), waitForPush(m.client))

	case refusedMsg:
		// The server refused to reopen the stream. A refusal of the team
		// (the user lost the membership the stream was open for) falls
		// back to the default team; a 403 that names no header, while the
		// set holds item watches, is the refusal of a watch (the item was
		// deleted, or can no longer be read), and the stream is reopened
		// without them; anything else is a hard failure.
		var apiErr *jsonapi.APIError
		if errors.As(msg.Err, &apiErr) && apiErr.Header == "tenant" && m.scope.TeamID != "" {
			return m, tea.Batch(m.activatePane(paneTeam), m.team.dropTenantCmd(m.scope.TeamID, apiErr), waitForPush(m.client))
		}
		if isWatchRefusal(msg.Err) && m.client != nil && slices.ContainsFunc(m.client.Subscription().Streams, isItemWatch) {
			return m, tea.Batch(dropWatchesCmd(m.client, msg.Err), waitForPush(m.client))
		}
		m.state = connFailed
		m.connErr = msg.Err
		m.connection.setConnError(msg.Err, m.opts.EventsURL)
		return m, tea.Batch(m.activatePane(paneConnection), waitForPush(m.client))

	case pushMsg:
		// Counted by the kind the waterfall shows: the stream's own
		// event name is "stream" for every push.
		if row, ok := m.monitor.handlePush(msg); ok {
			m.connection.recordPush(row.Kind)
		}
		return m, tea.Batch(m.newItem.handlePush(msg), waitForPush(m.client))

	case subscribeReplyMsg:
		// The Monitor's change of the stream set finished, on whichever
		// pane the user is now. A change made without the item watches
		// tells the New Item pane why its item no longer updates.
		if msg.dropped != nil {
			m.newItem.watchLost(msg.dropped)
		}
		var cmd tea.Cmd
		m.monitor, cmd = m.monitor.Update(msg)
		return m, cmd

	case teamMembershipsMsg:
		// Teams pane owns the membership list lifecycle.
		var cmd tea.Cmd
		m.team, cmd = m.team.Update(msg)
		return m, cmd

	case teamAccessMsg:
		// Source of truth: update m.scope. Auto-focus the Teams pane
		// on access loss so the user lands on the corrective UI.
		m.scope.applyTeamAccess(msg)
		if msg.TeamID != "" && !msg.Found {
			return m, m.activatePane(paneTeam)
		}
		return m, nil

	case teamSwitchedMsg:
		// The stream is open for another team. Its welcome is the source
		// of truth for the scope and the catalog; the Teams pane shows
		// the notice and refreshes its membership list, and the New Item
		// pane says why its item no longer updates when the new team
		// refused the item watches.
		m.closeOutage()
		m.welcome = msg.Welcome
		m.monitor.applyWelcome(msg.Welcome)
		m.connection.applyWelcome(msg.Welcome)
		if msg.WatchesDropped != nil {
			m.newItem.watchLost(msg.WatchesDropped)
		}
		scopeCmd := m.applyWelcomeToScope(msg.Welcome)
		var teamCmd tea.Cmd
		m.team, teamCmd = m.team.Update(msg)
		return m, tea.Batch(scopeCmd, teamCmd)

	case watchesDroppedMsg:
		// The stream is open again, without its item watches. The New
		// Item pane says why its item no longer updates.
		m.closeOutage()
		m.welcome = msg.Welcome
		m.monitor.applyWelcome(msg.Welcome)
		m.connection.applyWelcome(msg.Welcome)
		m.newItem.watchLost(msg.Why)
		return m, m.applyWelcomeToScope(msg.Welcome)

	case teamSwitchFailedMsg:
		var cmd tea.Cmd
		m.team, cmd = m.team.Update(msg)
		return m, cmd

	case teamCreatedMsg, teamCreateFailedMsg:
		// Create-team lifecycle. Routed unconditionally to the Teams pane
		// (not just when active) so an in-flight create still completes if
		// the user tabs away.
		var cmd tea.Cmd
		m.team, cmd = m.team.Update(msg)
		return m, cmd
	}

	// Forward other messages (e.g. form keystrokes) to the active pane.
	var cmd tea.Cmd
	switch m.active {
	case paneMonitor:
		m.monitor, cmd = m.monitor.Update(msg)
	case paneNewItem:
		m.newItem, cmd = m.newItem.Update(msg)
	case paneTeam:
		m.team, cmd = m.team.Update(msg)
	case paneConnection:
		m.connection, cmd = m.connection.Update(msg)
	}
	return m, cmd
}

func (m *model) View() tea.View {
	// Render header + footer first so we know their actual heights.
	// Footer height varies: the help component is one row when
	// short, multiple rows when expanded via `?`. Computing the body
	// area from real heights (rather than fixed Theme constants)
	// means the help-toggle grows downward into the body instead of
	// pushing rows off the bottom of the screen.
	header := m.renderHeader()
	footer := m.renderFooter()

	page := chrome.Page{Width: m.width, Height: m.height, Theme: m.theme}
	bodyW, bodyH := page.BodyArea(header, footer)

	// Connection pane mirrors the Monitor's subscription count so the
	// number appears alongside the rest of the scope info. The Monitor
	// is the source of truth for active subscriptions; the Connection
	// pane is read-only.
	m.connection.setActiveStreams(len(m.monitor.activeStreams()))

	var body string
	switch m.active {
	case paneMonitor:
		body = m.monitor.View(bodyW, bodyH)
	case paneNewItem:
		body = m.newItem.View(bodyW, bodyH)
	case paneTeam:
		body = m.team.View(bodyW, bodyH)
	case paneConnection:
		body = m.connection.View(bodyW, bodyH)
	}

	content := page.Render(header, body, footer)

	v := tea.NewView(content)
	v.AltScreen = true
	// MouseMode left at MouseModeNone so the terminal handles click-drag
	// text selection natively. See the comment on tea.NewProgram above for
	// the rationale.
	return v
}

// applyWelcomeToScope sets the shared activeScope from a stream's
// welcome and fetches the team's name and role over REST.
//
// AccessLost is reset on each welcome: a stream open for the team
// re-establishes the scope, and any prior access-loss banner is no
// longer relevant until proven again.
func (m *model) applyWelcomeToScope(w Welcome) tea.Cmd {
	if m.scope.TeamID != w.Scope.TeamID {
		// Active id changed, clear stale name/role so the renderers
		// don't flash the wrong label until the follow-up arrives.
		m.scope.Name = ""
		m.scope.Personal = false
		m.scope.Role = ""
	}
	m.scope.UserID = w.Scope.UserID
	m.scope.Plan = w.Scope.Plan
	m.scope.TeamID = w.Scope.TeamID
	m.scope.AccessLost = false
	return m.team.fetchActiveDetailsCmd(w.Scope.TeamID)
}

// closeOutage ends a reconnect cycle when one is in progress: a closing
// marker in the waterfall, the cycle tallied on the Connection pane, and
// the header back to connected.
func (m *model) closeOutage() {
	if !m.disconnectedAt.IsZero() {
		downtime := time.Since(m.disconnectedAt)
		m.monitor.appendOutageMarker(m.disconnectedAt, time.Now(), true)
		m.connection.recordReconnect(downtime)
		m.log.Info("reconnect succeeded",
			"downtime", downtime.String(),
			"attempts", m.reconnectAttempt)
	}
	m.state = connConnected
	m.connErr = nil
	m.connection.setConnError(nil, "")
	m.reconnectAttempt = 0
	m.nextAttemptAt = time.Time{}
	m.disconnectedAt = time.Time{}
	m.lastOutageMark = time.Time{}
}

// dropWatchesCmd reopens the event stream without its item watches,
// after the server refused to reopen it with them.
func dropWatchesCmd(client streamUpdater, why error) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), streamChangeTimeout)
		defer cancel()
		raw, err := client.Update(ctx, func(s sse.Subscription) sse.Subscription {
			s.Streams = slices.DeleteFunc(slices.Clone(s.Streams), isItemWatch)
			return s
		})
		if err != nil {
			return connectFailedMsg{Err: err}
		}
		w, err := decodeWelcome(raw)
		if err != nil {
			return connectFailedMsg{Err: fmt.Errorf("decode welcome: %w", err)}
		}
		return watchesDroppedMsg{Welcome: w, Why: why}
	}
}

// errCredentialRefused classes the console's own credential failures as
// authentication failures for the Connection pane's diagnostic.
var errCredentialRefused = errors.New("credential refused")

// authFailure is the error the Connection pane shows for an auth_failed
// reason.
func authFailure(reason string) error {
	switch reason {
	case "revoked":
		return fmt.Errorf("the credential this console uses was revoked, run `truestamp auth login` (or set a new API key), then reopen the console: %w", errCredentialRefused)
	case "unauthorized":
		return fmt.Errorf("the server refused the credential, run `truestamp auth login` (or check the API key), then reopen the console: %w", errCredentialRefused)
	}
	return fmt.Errorf("OAuth session expired, run `truestamp auth login`, then reopen the console: %w", errCredentialRefused)
}

// activatePane switches the active pane and starts/stops side-effect
// loops that should only run while a particular pane is visible.
//
// Today the only side-effect is the Connection pane's health-check poll
// (every healthCheckPollInterval): we start it on entry and stop it on exit so we
// don't hammer third-party services while the user is on the
// Monitor or New Item pane. Returns the tea.Cmd to fire the first
// poll wave (nil for non-Connection panes).
func (m *model) activatePane(p pane) tea.Cmd {
	if m.active == paneConnection && p != paneConnection {
		m.connection.stopHealthPolling()
	}
	m.active = p
	if p == paneConnection {
		return m.connection.startHealthPolling(context.Background())
	}
	return nil
}

// activeKeyMap returns the help.KeyMap for the currently-focused pane.
// Drives the footer's auto-rendered help row. Some panes have
// state-dependent keymaps (e.g. the New Item pane swaps between
// form-entry bindings and a watch-mode "n: new item" binding once
// the item has been submitted) so this function inspects pane state,
// not just the active pane id.
func (m *model) activeKeyMap() help.KeyMap {
	switch m.active {
	case paneMonitor:
		return m.monitorKeys
	case paneNewItem:
		if m.newItem.state == formWatching {
			return m.newItemWatchingKeys
		}
		return m.newItemKeys
	case paneTeam:
		if m.team.create != nil {
			return m.teamCreateKeys
		}
		return m.teamKeys
	case paneConnection:
		return m.connKeys
	}
	return chrome.EmptyKeyMap{}
}

// teamModalOpen reports whether the create-team modal is open on the Teams
// pane, the one fully-modal state, which captures every key (except ctrl+c)
// so pane-nav digits / brackets reach the name field instead of switching panes.
func (m *model) teamModalOpen() bool {
	return m.active == paneTeam && m.team.create != nil
}

// activePaneAcceptsTextInput reports whether the active pane is in a
// state where typed characters become field values. Used to gate the
// `q` quit-confirmation so users can still type "q" into form fields
// without raising a confirm prompt.
func (m *model) activePaneAcceptsTextInput() bool {
	if m.active == paneNewItem && m.newItem.state == formEntering {
		return true
	}
	return m.teamModalOpen()
}

// renderFooter returns the footer row(s). Default path delegates to
// the bubbles/help-driven Footer component; the quit-confirmation
// prompt overrides it with a single bold row so the user's eye lands
// on the question rather than the (now irrelevant) keybinding list.
func (m *model) renderFooter() string {
	if m.confirmingQuit {
		return m.renderQuitConfirmFooter()
	}
	return m.footer.Render(m.width, m.activeKeyMap())
}

// renderQuitConfirmFooter draws the quit-confirmation prompt over
// the footer area. Single row, theme-themed warning color, padded to
// page width so the chrome alignment doesn't shift when the prompt
// appears.
func (m *model) renderQuitConfirmFooter() string {
	prompt := lipgloss.NewStyle().
		Bold(true).
		Foreground(m.theme.WarnFg).
		Render("Really quit?")

	options := lipgloss.NewStyle().
		Foreground(m.theme.MutedFg).
		Render("y / enter: confirm   any other key: cancel")

	row := prompt + "  " + options
	return lipgloss.NewStyle().
		Padding(0, 1).
		Width(m.width).
		Render(row)
}

func (m *model) renderHeader() string {
	tabs := make([]chrome.TabItem, 0, numPanes)
	for _, p := range []pane{paneMonitor, paneNewItem, paneTeam, paneConnection} {
		tabs = append(tabs, chrome.TabItem{
			Number: int(p) + 1,
			Title:  p.title(),
			Active: p == m.active,
		})
	}

	status, kind := m.statusText()

	return chrome.Render(chrome.HeaderInput{
		Width: m.width,
		Tabs:  tabs,
		// Active team label comes from the shared scope. Empty
		// until welcome arrives, the header just shows the status
		// pill in that case.
		Team:       m.scope.HeaderLabel(),
		Status:     status,
		StatusKind: kind,
		Clock:      m.clockText(),
		Theme:      m.theme,
	})
}

// reconnectingText renders the header status while a reconnect is in
// flight: "reconnecting in 3s (attempt 4)", countdown plus attempt
// number, both kept fresh by the per-second reconnectTickMsg loop.
func (m *model) reconnectingText() string {
	if m.nextAttemptAt.IsZero() {
		return "reconnecting"
	}
	remaining := time.Until(m.nextAttemptAt).Round(time.Second)
	if remaining <= 0 {
		return fmt.Sprintf("reconnecting now (attempt %d)", m.reconnectAttempt)
	}
	return fmt.Sprintf("reconnecting in %s (attempt %d)", remaining, m.reconnectAttempt)
}

// clockText renders the server's time as RFC 3339 in UTC, to the second:
// the local clock corrected by the offset of the server's Date header on
// the last stream opened. Empty until a stream has opened, so the header
// never shows an uncorrected local guess.
func (m *model) clockText() string {
	if m.client == nil {
		return ""
	}
	offset, ok := m.client.ClockOffset()
	if !ok {
		return ""
	}
	return time.Now().Add(offset).UTC().Format("2006-01-02T15:04:05Z")
}

// statusText returns the header's status string and a StatusKind
// so the chrome can color the right-side pill appropriately. The
// header carries only liveness state, plan tier and the active
// stream count belong on the Connection pane where the user can
// look them up deliberately, not in every-frame ambient chrome.
func (m *model) statusText() (string, chrome.StatusKind) {
	switch m.state {
	case connConnecting:
		return "connecting…", chrome.StatusKindWarn
	case connConnected:
		return "connected", chrome.StatusKindOK
	case connReconnecting:
		return m.reconnectingText(), chrome.StatusKindErr
	case connClosed:
		return "disconnected", chrome.StatusKindErr
	case connFailed:
		return classifyConnError(m.connErr).shortStatus(), chrome.StatusKindErr
	}
	return "", chrome.StatusKindNeutral
}

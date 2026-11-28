// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package console

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/truestamp/truestamp-cli/internal/console/events"
	"github.com/truestamp/truestamp-cli/internal/items"
	"github.com/truestamp/truestamp-cli/internal/jsonapi"
	"github.com/truestamp/truestamp-cli/internal/sse"
	"github.com/truestamp/truestamp-cli/internal/strictjson"
	"github.com/truestamp/truestamp-cli/internal/ui"
)

// hashTypeOption describes one supported `hash_type` value the
// server accepts on an item's claims. Mirrors lib/truestamp/hash.ex's
// @hash_types map on the v2 backend, Display matches the server's
// `name` field exactly so the same canonical string ("SHA-256",
// "BLAKE2b", "MD5", …) appears everywhere this hash type is shown:
// the form's algorithm picker, the watching-screen summary, and any
// future surfaces. Keep in sync with the server if names change.
//
// Ordering: secure-modern first (recommended defaults at the top),
// then secure-legacy SHA-3 + BLAKE families, then insecure legacy
// algorithms at the bottom. The user picks via huh.NewSelect; the
// list order is what they see in the dropdown.
type hashTypeOption struct {
	Value   string // wire value sent to the server (e.g. "sha256")
	Display string // canonical display name (e.g. "SHA-256")
	HexLen  int    // exact length the hash field must match (2 × byte size)
	Secure  bool   // false flags md5 / sha1
	Note    string // optional dropdown suffix ("recommended", "legacy / insecure")
}

var hashTypeOptions = []hashTypeOption{
	{Value: "sha256", Display: "SHA-256", HexLen: 64, Secure: true, Note: "recommended"},
	{Value: "sha512", Display: "SHA-512", HexLen: 128, Secure: true},
	{Value: "sha384", Display: "SHA-384", HexLen: 96, Secure: true},
	{Value: "sha224", Display: "SHA-224", HexLen: 56, Secure: true},
	{Value: "sha3_256", Display: "SHA3-256", HexLen: 64, Secure: true},
	{Value: "sha3_512", Display: "SHA3-512", HexLen: 128, Secure: true},
	{Value: "sha3_384", Display: "SHA3-384", HexLen: 96, Secure: true},
	{Value: "sha3_224", Display: "SHA3-224", HexLen: 56, Secure: true},
	{Value: "blake2b", Display: "BLAKE2b", HexLen: 128, Secure: true},
	{Value: "blake2s", Display: "BLAKE2s", HexLen: 64, Secure: true},
	{Value: "sha1", Display: "SHA-1", HexLen: 40, Secure: false, Note: "legacy / insecure"},
	{Value: "md5", Display: "MD5", HexLen: 32, Secure: false, Note: "legacy / insecure"},
}

// selectLabel renders the dropdown label for the form's Select
// widget: canonical Display name + the expected hex length + an
// optional Note ("recommended" / "legacy / insecure"). Derives
// from the canonical Display so the form picker and the watching
// screen agree on the same name with no possibility of drift.
func (h hashTypeOption) selectLabel() string {
	label := fmt.Sprintf("%s (%d hex chars)", h.Display, h.HexLen)
	if h.Note != "" {
		label += ", " + h.Note
	}
	return label
}

// displayHashType returns the canonical Display name for a wire
// value. Falls back to the wire value verbatim for unknown types
// , the lookup is best-effort so older items whose hash_type was recorded before
// our table still render something rather than blanking the field.
func displayHashType(value string) string {
	if entry := lookupHashType(value); entry != nil {
		return entry.Display
	}
	return value
}

// lookupHashType resolves a wire value to its canonical option.
// Returns nil for unknown types so the caller can decide whether
// to fail or fall through.
func lookupHashType(value string) *hashTypeOption {
	for i := range hashTypeOptions {
		if hashTypeOptions[i].Value == value {
			return &hashTypeOptions[i]
		}
	}
	return nil
}

// Submission-mode values for the form: external-hash mode sends
// claims.hash and claims.hash_type; claims-only mode omits both and
// timestamps the claims content itself.
const (
	formModeExternal   = "external"
	formModeClaimsOnly = "claims_only"
)

// claimsOnlyMinDescription is the server's minimum description length,
// in code points of the text as typed, for claims-only submissions. The
// form checks it as the user types; the server's check is the one that
// counts.
const claimsOnlyMinDescription = 32

// newItemModel implements the form pane. The form fields are owned by
// a huh.Form so tab/shift-tab navigation, validators, and field
// chrome are all standard charm widgets, no hand-rolled textinput
// management.
//
// Submit creates the item over the JSON:API, by the code `truestamp items
// create` uses (items.CreateItemCtx), and then adds the item's own stream,
// items.<id>, to the event stream. The pane then switches into "watching"
// mode and surfaces lifecycle pushes (item.created → item.updated →
// item.committed) for the just-created item.
type newItemModel struct {
	client streamUpdater
	apiURL string
	// scope is the root model's activeScope: an item is created in the
	// team the event stream is open for.
	scope *activeScope

	state newItemState
	form  *huh.Form

	// Form values bound to the huh.Form fields. Filled by the form's
	// own bindings (Value(&...)).
	formMode        string // formModeExternal | formModeClaimsOnly
	formName        string
	formDescription string
	formHash        string
	formHashType    string

	// Created item state.
	created     *createdItem
	transitions []itemTransition
	// watchErr is why the item's stream could not be added, when it
	// could not: the item was created, but its transitions will not show.
	watchErr string

	formError string
	// formReasons is the last refusal's claims_reasons, each shown with
	// its pointer under formError.
	formReasons []items.ClaimsReason
}

type newItemState int

const (
	formEntering newItemState = iota
	formSubmitting
	formWatching
)

// createdItem is what the watching card shows of a created item, from
// the server's answer to the create.
type createdItem struct {
	ID          string
	State       string
	Name        string
	Description string
	Hash        string
	HashType    string
	ClaimsHash  string
	ItemHash    string
	// ItemCode is the item code the server issued the item (SPEC.md
	// section 3.9 (The item code)): a name for the item, shown beside
	// ItemHash and never in its place.
	ItemCode string
	// ClaimsJCS is the server's claims_jcs: the claims in canonical form
	// (RFC 8785), exactly as the server keeps them and ClaimsHash covers.
	ClaimsJCS string
}

type itemTransition struct {
	when  time.Time
	kind  string
	state string
}

// itemCreateReplyMsg is dispatched after the create and the watch.
// reasons holds a claims refusal's reasons, beside err; watchErr is set
// when the item was created but its stream could not be added.
type itemCreateReplyMsg struct {
	item     *createdItem
	err      error
	reasons  []items.ClaimsReason
	watchErr string
}

// resetFormMsg requests resetting the pane back to a blank form.
type resetFormMsg struct{}

func newNewItemModel(client streamUpdater, apiURL string, scope *activeScope) *newItemModel {
	if scope == nil {
		scope = &activeScope{}
	}
	m := &newItemModel{
		client:   client,
		apiURL:   apiURL,
		scope:    scope,
		state:    formEntering,
		formMode: formModeExternal,
	}
	m.form = m.makeForm()
	return m
}

// makeForm constructs a fresh huh.Form bound to the model's value
// fields. Validators are attached so huh renders error text inline
// at the offending field and keeps focus there until it's resolved
// , that's the bubbles/huh native UX.
//
// The form is split into two huh groups so the hash fields can be
// hidden in claims-as-source-of-truth mode:
//
//   - Group A (always shown): Submission mode, Name, Description.
//   - Group B (only when external-hash mode is selected): Hash type,
//     Hash. WithHideFunc skips the whole group when the user picks
//     "Claims content as source" on the mode field, so the user
//     never has to fill or skip past hash inputs in that mode.
//
// Field order within Group B matters. The cross-field dependency
// (Hash length depends on Hash type) is resolved by putting Hash type
// BEFORE Hash: the user picks an algorithm first, then provides a
// digest for it. Prev navigation is never blocked by huh, only
// Next/Submit is, so the form never deadlocks if they change their
// mind.
func (m *newItemModel) makeForm() *huh.Form {
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Submission mode").
				Description("External hash timestamps a hash of a file you keep locally. "+
					"Claims content timestamps the claims object itself (no external file).").
				Options(
					huh.NewOption("External hash", formModeExternal),
					huh.NewOption("Claims content as source of truth", formModeClaimsOnly),
				).
				Value(&m.formMode),

			huh.NewInput().
				Title("Name").
				Description("Required. At most 64 characters.").
				CharLimit(64).
				Validate(requiredString("name")).
				Value(&m.formName),

			huh.NewText().
				Title("Description").
				DescriptionFunc(descriptionFieldHint(&m.formMode), &m.formMode).
				CharLimit(256).
				Validate(validateDescription(&m.formMode)).
				Value(&m.formDescription),
		),
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Hash type").
				Description("Selects which algorithm produced the hash; sets the expected hex length.").
				Options(hashTypeSelectOptions()...).
				Validate(requiredString("hash type")).
				Value(&m.formHashType),

			huh.NewInput().
				Title("Hash").
				Description("Hex digest of the data being timestamped. Must be even-length hex of the size matching the chosen Hash type.").
				CharLimit(128).
				Validate(validateHash(&m.formHashType)).
				Value(&m.formHash),
		).WithHideFunc(func() bool {
			// Skip the hash group entirely in claims-only mode.
			return m.formMode != formModeExternal
		}),
	).
		WithShowHelp(false). // we render help in the page footer
		WithShowErrors(true)
	return form
}

// descriptionFieldHint returns a dynamic description for the
// Description field. In external-hash mode it stays optional; in
// claims-as-source-of-truth mode it surfaces the 32-char rule so the
// user sees it before they hit submit.
func descriptionFieldHint(mode *string) func() string {
	return func() string {
		if mode != nil && *mode == formModeClaimsOnly {
			return fmt.Sprintf(
				"In claims-content mode the description IS the data being timestamped. "+
					"Required: at least %d characters.",
				claimsOnlyMinDescription)
		}
		return "Optional context for the item."
	}
}

// validateDescription enforces the meaningful-content rule for
// claims-only mode locally so users see the error inline instead of
// after a network round-trip, counting the characters (code points) of
// the text as typed, which is what is sent and what the server counts.
// In external-hash mode the description is unconditionally optional.
func validateDescription(mode *string) func(string) error {
	return func(s string) error {
		if mode == nil || *mode != formModeClaimsOnly {
			return nil
		}
		if n := utf8.RuneCountInString(s); n < claimsOnlyMinDescription {
			return fmt.Errorf(
				"description must be at least %d characters in claims-content mode (got %d)",
				claimsOnlyMinDescription, n)
		}
		return nil
	}
}

// hashTypeSelectOptions converts the canonical hashTypeOptions slice
// into huh.Option values for the Select field, after a first option
// whose value is empty, so that no hash type is chosen until the user
// picks one. Labels are derived from the canonical Display name via
// selectLabel so the picker and the watching-screen summary stay in
// lockstep.
func hashTypeSelectOptions() []huh.Option[string] {
	opts := make([]huh.Option[string], 0, len(hashTypeOptions)+1)
	opts = append(opts, huh.NewOption("Choose a hash type", ""))
	for _, h := range hashTypeOptions {
		opts = append(opts, huh.NewOption(h.selectLabel(), h.Value))
	}
	return opts
}

func requiredString(name string) func(string) error {
	return func(s string) error {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("%s is required", name)
		}
		return nil
	}
}

// hexHash matches a non-empty lowercase hex string of EVEN length, the
// form the server accepts. The pair match (`{2}+`) implicitly rejects
// single-char inputs and odd-length strings (which can't represent a
// whole-byte digest) even when the hashType is unknown, defense in
// depth, since downstream table-driven length checking is skipped for
// unknown algorithms.
var hexHash = regexp.MustCompile(`^([0-9a-f]{2})+$`)

// validateHash enforces three invariants on the hash exactly as typed,
// which is what is sent. All three are mandatory; none is skipped on
// any input path.
//
//  1. non-empty
//  2. lowercase hex AND even length (one or more `[0-9a-f]{2}` pairs)
//  3. exact byte length matching the chosen hash type's HexLen
//
// hashType is always one of hashTypeOptions when the form is driven
// through the UI Select. An empty or unknown hashType is rejected
// loudly rather than skipped, defense in depth against any future
// caller that bypasses the Select. There is no "soft-fail" path:
// if any of the three checks fails, the validator returns an error.
func validateHash(hashType *string) func(string) error {
	return func(s string) error {
		if s == "" {
			return fmt.Errorf("hash is required")
		}
		if !hexHash.MatchString(s) {
			return fmt.Errorf("hash must be an even-length lowercase hex string")
		}
		if hashType == nil || *hashType == "" {
			return fmt.Errorf("hash type is required")
		}
		entry := lookupHashType(*hashType)
		if entry == nil {
			return fmt.Errorf("unknown hash type %q", *hashType)
		}
		if len(s) != entry.HexLen {
			return fmt.Errorf("%s hash must be %d hex characters (got %d)",
				entry.Value, entry.HexLen, len(s))
		}
		return nil
	}
}

func (m *newItemModel) Update(msg tea.Msg) (*newItemModel, tea.Cmd) {
	switch tmsg := msg.(type) {
	case itemCreateReplyMsg:
		if tmsg.err != nil {
			m.state = formEntering
			m.formError = tmsg.err.Error()
			m.formReasons = tmsg.reasons
			m.form = m.makeForm()
			return m, m.form.Init()
		}
		m.formReasons = nil
		m.state = formWatching
		m.created = tmsg.item
		m.watchErr = tmsg.watchErr
		m.transitions = []itemTransition{
			{when: time.Now(), kind: "item.created", state: tmsg.item.State},
		}
		return m, nil

	case resetFormMsg:
		// Stop following the item the pane was watching, so watches do not
		// pile up in the stream set across many created items.
		var unwatch tea.Cmd
		if m.created != nil && m.watchErr == "" {
			unwatch = m.unwatchCmd(m.created.ID)
		}
		m.created = nil
		m.watchErr = ""
		m.transitions = nil
		m.formMode = formModeExternal
		m.formName = ""
		m.formDescription = ""
		m.formHash = ""
		m.formHashType = ""
		m.formError = ""
		m.formReasons = nil
		m.state = formEntering
		m.form = m.makeForm()
		return m, tea.Batch(m.form.Init(), unwatch)

	case tea.KeyPressMsg:
		// Watching mode: `n` or `esc` both return to a fresh form.
		// `n` is the discoverable mnemonic surfaced in the help
		// keymap; `esc` mirrors the form-mode "esc clears" semantics
		// so the user has one muscle-memory key for "go back / start
		// over" no matter which sub-state of the pane they're in.
		if m.state == formWatching {
			switch tmsg.String() {
			case "n", "esc":
				return m, func() tea.Msg { return resetFormMsg{} }
			}
		}
		// Entering mode: esc clears the form. We intercept before
		// huh sees the key, huh's Quit binding (ctrl+c) sets
		// StateAborted internally, but esc is otherwise a no-op
		// inside huh which made the previously-advertised "esc:
		// clear" footer hint a lie. Convert it into a real reset.
		if m.state == formEntering && tmsg.String() == "esc" {
			return m, func() tea.Msg { return resetFormMsg{} }
		}
	}

	if m.state != formEntering {
		return m, nil
	}

	// Delegate everything else to the huh.Form. It handles
	// tab/shift-tab between fields, enter to submit, esc to abort,
	// validators, and inline error rendering.
	form, cmd := m.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		m.form = f
	}

	if m.form.State == huh.StateCompleted {
		// huh's per-field validators ran on every Next/Submit. If we
		// reach StateCompleted, every field passed its own validator
		//, no model-level re-run needed.
		m.formError = ""
		m.state = formSubmitting
		return m, m.submit()
	}

	return m, cmd
}

// buildClaimsText builds the claims the form states as one JSON text, each
// value exactly as typed. Nothing is trimmed or case-folded, and nothing
// is filled in: a field left empty is omitted, as the server refuses an
// empty optional string, and a hash with no hash type chosen is sent
// without one. In claims-only mode the hash fields are left out. Each
// value is written by items.ClaimsJSONString, the writer `truestamp items
// create` uses for the claims it builds from flags.
func buildClaimsText(mode, name, description, hash, hashType string) []byte {
	type member struct{ name, value string }
	members := []member{{"name", name}}
	if description != "" {
		members = append(members, member{"description", description})
	}
	if mode == formModeExternal {
		if hash != "" {
			members = append(members, member{"hash", hash})
		}
		if hashType != "" {
			members = append(members, member{"hash_type", hashType})
		}
	}

	var text strings.Builder
	text.WriteByte('{')
	for i, mb := range members {
		if i > 0 {
			text.WriteByte(',')
		}
		text.Write(items.ClaimsJSONString(mb.name))
		text.WriteByte(':')
		text.Write(items.ClaimsJSONString(mb.value))
	}
	text.WriteByte('}')
	return []byte(text.String())
}

// itemStream is the stream id of one item's own events.
func itemStream(id string) string { return "items." + id }

func (m *newItemModel) submit() tea.Cmd {
	client := m.client
	apiURL := m.apiURL
	team := m.scope.TeamID
	claims := buildClaimsText(m.formMode, m.formName, m.formDescription, m.formHash, m.formHashType)

	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return createAndWatch(ctx, client, apiURL, team, claims)
	}
}

// createAndWatch checks claims as `truestamp items create` checks the
// claims it sends (the strict reader, J5 among its rules, and the
// service's number-length limit), creates the item in team over the
// JSON:API, and adds the item's stream to the event stream.
func createAndWatch(ctx context.Context, client streamUpdater, apiURL, team string, claims []byte) itemCreateReplyMsg {
	if _, err := strictjson.Parse(claims); err != nil {
		return itemCreateReplyMsg{err: fmt.Errorf("the claims are not valid JSON: %w", err)}
	}
	if err := items.CheckNumberLengths(claims); err != nil {
		return itemCreateReplyMsg{err: err}
	}
	resp, err := items.CreateItemCtx(ctx, apiURL, team, claims, "", nil)
	if err != nil {
		return createFailure(err)
	}
	reply := itemCreateReplyMsg{item: &createdItem{
		ID:          resp.ID,
		State:       resp.State,
		Name:        resp.Name,
		Description: resp.Description,
		Hash:        resp.Hash,
		HashType:    resp.HashType,
		ClaimsHash:  resp.ClaimsHash,
		ItemHash:    resp.ItemHash,
		ItemCode:    resp.ItemCode,
		ClaimsJCS:   resp.ClaimsJCS,
	}}
	if client != nil {
		if _, err := client.Update(ctx, func(s sse.Subscription) sse.Subscription { return s.With(itemStream(resp.ID)) }); err != nil {
			reply.watchErr = err.Error()
		}
	}
	return reply
}

// createFailure tells a refused create: the server's refusal of the
// claims with each reason and its pointer, the retryable item code
// refusal, or the server's own answer.
func createFailure(err error) itemCreateReplyMsg {
	var refused *items.ClaimsRefusedError
	if errors.As(err, &refused) {
		msg := fmt.Sprintf("the server refused the claims (HTTP %d)", refused.Status)
		for _, o := range refused.Others {
			msg += "; " + o
		}
		return itemCreateReplyMsg{err: errors.New(msg), reasons: refused.Reasons}
	}
	var apiErr *jsonapi.APIError
	if errors.As(err, &apiErr) {
		if errors.Is(err, items.ErrItemCodeUnavailable) {
			return itemCreateReplyMsg{err: fmt.Errorf("%s: %s Nothing was created; submit again", items.CodeItemCodeUnavailable, apiErr.Detail)}
		}
		return itemCreateReplyMsg{err: apiErr}
	}
	return itemCreateReplyMsg{err: err}
}

// watchLost records that the item's stream was dropped from the event
// stream because the server refused it when the stream was opened again,
// so the card says why the item no longer updates.
func (m *newItemModel) watchLost(why error) {
	if m.created != nil && m.watchErr == "" {
		m.watchErr = "the server refused the item's stream: " + why.Error()
	}
}

// unwatchCmd removes an item's stream from the event stream.
func (m *newItemModel) unwatchCmd(id string) tea.Cmd {
	client := m.client
	if client == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), streamChangeTimeout)
		defer cancel()
		_, _ = client.Update(ctx, func(s sse.Subscription) sse.Subscription { return s.Without(itemStream(id)) })
		return nil
	}
}

// handlePush logs a push of the watched item. Its deletion also removes
// the item's stream from the event stream, since the server would refuse
// the watch on the next open, and says so on the card.
func (m *newItemModel) handlePush(msg pushMsg) tea.Cmd {
	if m.state != formWatching || m.created == nil {
		return nil
	}
	if msg.Event != "stream" {
		return nil
	}
	var p events.Push
	if err := json.Unmarshal(msg.Payload, &p); err != nil {
		return nil
	}
	if !strings.HasPrefix(p.Kind, "item.") {
		return nil
	}
	var d struct {
		ID    string `json:"id"`
		State string `json:"state"`
	}
	_ = json.Unmarshal(p.Data, &d)
	if d.ID != m.created.ID {
		return nil
	}
	m.transitions = append(m.transitions, itemTransition{
		when:  time.Now(),
		kind:  p.Kind,
		state: d.State,
	})
	if len(m.transitions) > maxTransitions {
		m.transitions = m.transitions[len(m.transitions)-maxTransitions:]
	}
	if p.Kind == "item.deleted" && m.watchErr == "" {
		m.watchErr = "the item was deleted"
		return m.unwatchCmd(m.created.ID)
	}
	return nil
}

// maxTransitions caps the lifecycle log for a watched item so a long
// session followed by repeated `item.updated` events (e.g. tag edits)
// can't grow without bound. Real lifecycles are 3-5 entries.
const maxTransitions = 100

// =====================================================================
// Rendering
// =====================================================================

var (
	formTitleStyle  = lipgloss.NewStyle().Bold(true).Foreground(ui.Accent)
	formErrorStyle  = lipgloss.NewStyle().Foreground(ui.Red)
	transitionStyle = lipgloss.NewStyle().Foreground(ui.Yellow)
	stateStyle      = lipgloss.NewStyle().Bold(true).Foreground(ui.Blue)
)

func (m *newItemModel) View(width, height int) string {
	switch m.state {
	case formEntering, formSubmitting:
		return m.renderForm(width, height)
	case formWatching:
		return m.renderWatching(width, height)
	}
	return ""
}

func (m *newItemModel) renderForm(width, height int) string {
	var sb strings.Builder
	sb.WriteString(formTitleStyle.Render("Create a new timestamped item") + "\n\n")

	// huh's own rendering owns the field chrome, labels, focus,
	// inline errors, prev/next field affordances. We just give it a
	// width hint and place its output beneath the page-level title.
	m.form.WithWidth(min(width-4, 80))
	sb.WriteString(m.form.View())

	if m.formError != "" {
		sb.WriteString("\n")
		sb.WriteString(formErrorStyle.Render("✗ " + m.formError))
		sb.WriteString("\n")
		for _, r := range m.formReasons {
			sb.WriteString(formErrorStyle.Render(fmt.Sprintf("  pointer %s, %s: %s", strconv.Quote(r.Pointer), r.Code, r.Message)))
			sb.WriteString("\n")
		}
	}

	if m.state == formSubmitting {
		sb.WriteString("\n" + lipgloss.NewStyle().Bold(true).Render("submitting…"))
	}

	return paneStyle(width, height).Render(sb.String())
}

func (m *newItemModel) renderWatching(width, height int) string {
	if m.created == nil {
		return paneStyle(width, height).Render("(no item yet)")
	}

	currentState := m.created.State
	if len(m.transitions) > 0 {
		currentState = m.transitions[len(m.transitions)-1].state
	}

	// Title carries the item name inline so the user doesn't have
	// to scan into the field list to know what they just submitted.
	// Green checkmark prefix communicates success at a glance.
	title := lipgloss.NewStyle().
		Bold(true).
		Foreground(ui.Green).
		Render("✓ Submitted")
	if name := strings.TrimSpace(m.created.Name); name != "" {
		title += "  " + lipgloss.NewStyle().Bold(true).Render(name)
	}

	// Wrap width for prose fields (Description). Hashes and IDs are
	// rendered single-line, wrapping a hex digest at character
	// boundaries breaks copy-paste and produces ugly mid-line
	// continuations, and the terminal's own soft-wrap handles
	// edge cases at narrow widths.
	const labelCol = 14
	descWrapWidth := width - labelCol - 4
	if descWrapWidth < 20 {
		descWrapWidth = 20
	}
	if descWrapWidth > 100 {
		descWrapWidth = 100
	}

	fields := []cardField{
		{label: "ID", value: m.created.ID},
		{label: "Name", value: m.created.Name},
	}
	if desc := strings.TrimSpace(m.created.Description); desc != "" {
		fields = append(fields, cardField{
			label: "Description",
			value: desc,
			wrap:  descWrapWidth,
		})
	}
	fields = append(fields, cardField{label: "State", value: stateStyle.Render(currentState)})
	// Hash type and Hash are only meaningful in external-hash mode. For
	// claims-as-source-of-truth items the server returns no hash, so
	// rendering empty rows would be misleading, omit them entirely.
	if h := strings.TrimSpace(m.created.Hash); h != "" {
		fields = append(fields,
			cardField{label: "Hash type", value: displayHashType(m.created.HashType)},
			cardField{label: "Hash", value: h},
		)
	}
	fields = append(fields, cardField{label: "Item hash", value: m.created.ItemHash})
	if m.created.ItemCode != "" {
		fields = append(fields, cardField{label: "Item code", value: m.created.ItemCode})
	}
	fields = append(fields,
		cardField{label: "Claims JCS", value: m.created.ClaimsJCS},
		cardField{label: "Claims hash", value: m.created.ClaimsHash},
	)

	var sb strings.Builder
	sb.WriteString(title + "\n\n")
	sb.WriteString(renderCardFields(fields, labelCol))
	sb.WriteString("\n\n")

	sb.WriteString(formTitleStyle.Render("Lifecycle (live)") + "\n\n")
	for _, t := range m.transitions {
		fmt.Fprintf(&sb, "  %s  %s  %s\n",
			t.when.Format("15:04:05.000"),
			transitionStyle.Render(t.kind),
			t.state)
	}
	if m.watchErr != "" {
		sb.WriteString("\n  ")
		sb.WriteString(formErrorStyle.Render("Live updates for this item are unavailable: " + m.watchErr))
	} else if len(m.transitions) == 1 {
		sb.WriteString("\n  ")
		sb.WriteString(lipgloss.NewStyle().Faint(true).Render(
			"waiting for state transitions… (will arrive when the item is committed to a block)"))
	}

	return paneStyle(width, height).Render(sb.String())
}

// cardField is a single labelled row in the watching-mode field list.
//
// `wrap` is the value-column wrap width in characters; zero means
// "render single-line, let the terminal handle any soft wrap". Used
// only for prose fields (Description) where breaking at word
// boundaries is helpful. Hash / ID values stay single-line so
// copy-paste yields the literal string the server sent.
type cardField struct {
	label string
	value string
	wrap  int
}

// renderCardFields lays out a labelled-value list with consistent
// label column alignment. No card border, no per-field indent,
// the label column itself provides the visual rhythm.
//
// For wrapped fields, continuation lines are aligned under the
// value column so the layout reads as columns rather than blocks.
func renderCardFields(fields []cardField, labelCol int) string {
	labelFmt := fmt.Sprintf("%%-%ds  ", labelCol)
	indentFmt := fmt.Sprintf("%%-%ds  ", labelCol) // same width, blank label
	var sb strings.Builder
	for i, f := range fields {
		value := f.value
		var lines []string
		if f.wrap > 0 {
			value = lipgloss.NewStyle().Width(f.wrap).Render(value)
			lines = strings.Split(value, "\n")
		} else {
			lines = []string{value}
		}
		fmt.Fprintf(&sb, labelFmt, f.label)
		sb.WriteString(lines[0])
		for _, cont := range lines[1:] {
			sb.WriteByte('\n')
			fmt.Fprintf(&sb, indentFmt, "")
			sb.WriteString(cont)
		}
		if i < len(fields)-1 {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

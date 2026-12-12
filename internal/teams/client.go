// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

// Package teams is a thin client for the Truestamp Teams + Memberships
// JSON:API surfaces (GET /api/json/teams, /api/json/memberships/mine). It
// exposes the small subset of operations the CLI needs to discover a
// user's team memberships and validate that a configured team is
// accessible.
//
// `GET /api/json/memberships/mine` is the server's `:mine` read, which
// filters to the actor's own memberships, so `ListMyMemberships` returns
// "the teams I'm a member of", with the actor's own role in each. See
// truestamp-v2/lib/truestamp/teams/membership.ex.
package teams

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/truestamp/truestamp-cli/internal/jsonapi"
)

// Team is the subset of a JSON:API team resource the CLI consumes.
type Team struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Personal       bool   `json:"personal"`
	OwnershipModel string `json:"ownership_model"`
	CreatedAt      string `json:"inserted_at,omitzero"`
}

// Membership pairs the actor's role with the team it applies to. Team
// is filled from the row's own team_name, team_personal and
// team_ownership_model; a membership row carries no team inserted_at, so
// Team.CreatedAt is empty here. CanSubmit says whether the role may
// submit items in the team, and WebDefault whether it is the actor's
// default team in the web app. JSON tags are snake_case to match the
// shape of every other --json surface in the CLI; without explicit tags
// the Go field names ("ID", "TeamID") would leak.
type Membership struct {
	ID         string `json:"id"`
	TeamID     string `json:"team_id"`
	Role       string `json:"role"` // "team_owner" | "team_admin" | "team_member" | "team_viewer"
	CanSubmit  bool   `json:"can_submit"`
	WebDefault bool   `json:"web_default"`
	Team       *Team  `json:"team,omitzero"`
}

// Errors surfaced by the client. CLI layers may errors.Is these to pick
// an exit code and user-facing message.
//
// ErrUnauthorized covers 401 (the credential was rejected, a dead or
// expired OAuth session, or an invalid API key).
// ErrForbidden covers 403, auth was accepted but the actor isn't allowed
// to read this resource (typically: the tenant header points to a team
// the actor isn't a member of). Distinguishing the two matters because
// the user-facing remediation is completely different: 401 → run `auth
// login`; 403 → check the team id, ask for membership.
// The transport, the class sentinels and APIError live in
// internal/jsonapi; these aliases keep this client's surface stable for
// the commands that errors.Is its classes.
type (
	Config   = jsonapi.Config
	APIError = jsonapi.APIError
)

var (
	ErrUnauthorized = jsonapi.ErrUnauthorized
	ErrForbidden    = jsonapi.ErrForbidden
	ErrNotFound     = jsonapi.ErrNotFound
	ErrBadRequest   = jsonapi.ErrBadRequest
	ErrRateLimited  = jsonapi.ErrRateLimited
	ErrServer       = jsonapi.ErrServer
)

var (
	// ErrTeamLimitReached is returned by CreateTeam when the actor's plan
	// team quota is exhausted (a distinct, user-actionable case: upgrade the
	// plan). Identified structurally, not by error code: the server mints
	// none for :create, so a pointer-less 4xx whose detail names the team
	// limit marks this case (see mapCreateError / mentionsTeamLimit).
	ErrTeamLimitReached = errors.New("team limit reached")
	// ErrOwnershipNotEntitled is returned by CreateTeam when the requested
	// ownership_model (e.g. team_retains) requires a plan entitlement the
	// actor lacks, distinct from the team-count limit.
	ErrOwnershipNotEntitled = errors.New("ownership model not entitled")
)

// myMembershipsPath is the server's `:mine` read on Membership: the
// actor's own memberships, one per team, each carrying its team's name,
// personal flag and ownership model, the actor's role, can_submit and
// web_default. The route is filtered to the actor's own rows whatever
// policies would admit, so other members' rows of a shared team never
// reach the CLI.
const myMembershipsPath = "/memberships/mine"

// ListMyMemberships returns the authenticated actor's own memberships,
// one per team, in the server's order (the personal team first, then by
// team name). Each row carries the actor's role and the team's name,
// personal flag and ownership model. The route is unpaginated; a
// `links.next`, if the server ever sends one, is walked.
func ListMyMemberships(ctx context.Context, cfg Config) ([]Membership, error) {
	out := make([]Membership, 0)
	if err := walkPages(ctx, cfg, myMembershipsPath, func(body []byte) (string, error) {
		batch, next, err := parseMembershipsPage(body)
		if err != nil {
			return "", err
		}
		out = append(out, batch...)
		return next, nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// walkPages drives a paginated GET loop. Each fetched page is handed
// to onPage which returns the URL of the next page (relative or
// absolute) or "" when the walk is done. Capped at maxPages so a
// runaway server doesn't loop forever; 50 pages × 200 rows = 10k
// rows, more than enough for any realistic CLI use.
const maxPages = 50

func walkPages(ctx context.Context, cfg Config, firstPath string, onPage func([]byte) (string, error)) error {
	path := firstPath
	for page := 0; page < maxPages; page++ {
		body, err := jsonapi.Get(ctx, cfg, path)
		if err != nil {
			return err
		}
		next, err := onPage(body)
		if err != nil {
			return err
		}
		if next == "" {
			return nil
		}
		// links.next from JSON:API is a full URL. Strip the base so
		// doGet can re-attach it.
		path = stripAPIBase(cfg.APIURL, next)
	}
	return nil
}

// stripAPIBase converts a full URL from `links.next` back into a path
// relative to cfg.APIURL so doGet can compose it. If `full` doesn't
// share the cfg.APIURL prefix (unexpected, would only happen if the
// server returns a different host), we return the URL as-is and let
// doGet handle it.
func stripAPIBase(apiURL, full string) string {
	if strings.HasPrefix(full, apiURL) {
		return strings.TrimPrefix(full, apiURL)
	}
	return full
}

// parseMembershipsPage decodes one page of `GET /memberships/mine` plus
// the `links.next` cursor. The team's attributes come from the row's own
// calculations (team_name, team_personal, team_ownership_model), so no
// second read and no `include` is needed.
func parseMembershipsPage(body []byte) ([]Membership, string, error) {
	var doc struct {
		Data  []jsonAPIResource `json:"data"`
		Links jsonAPILinks      `json:"links"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, "", fmt.Errorf("parsing memberships page: %w", err)
	}
	out := make([]Membership, 0, len(doc.Data))
	for i := range doc.Data {
		r := &doc.Data[i]
		if r.Type != "membership" {
			continue
		}
		role, _ := decodeStringAttr(r.Attributes, "role")
		teamID, _ := decodeStringAttr(r.Attributes, "team_id")
		if teamID == "" {
			if rel, ok := r.Relationships["team"]; ok && rel.Data != nil {
				teamID = rel.Data.ID
			}
		}
		name, _ := decodeStringAttr(r.Attributes, "team_name")
		ownership, _ := decodeStringAttr(r.Attributes, "team_ownership_model")
		out = append(out, Membership{
			ID:         r.ID,
			TeamID:     teamID,
			Role:       role,
			CanSubmit:  decodeBoolAttr(r.Attributes, "can_submit"),
			WebDefault: decodeBoolAttr(r.Attributes, "web_default"),
			Team: &Team{
				ID:             teamID,
				Name:           name,
				Personal:       decodeBoolAttr(r.Attributes, "team_personal"),
				OwnershipModel: ownership,
			},
		})
	}
	return out, doc.Links.Next, nil
}

// jsonAPILinks captures the subset of the JSON:API top-level `links`
// object the CLI uses for pagination. `next` is `null` when there
// are no more pages, UnmarshalJSON on the wrapper type coerces it
// to an empty string so the walk loop can use a single `next == ""`
// terminator.
type jsonAPILinks struct {
	Next string
}

func (l *jsonAPILinks) UnmarshalJSON(data []byte) error {
	var raw struct {
		Next *string `json:"next"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Next != nil {
		l.Next = *raw.Next
	}
	return nil
}

// GetTeam fetches a single team by id. Useful for `truestamp teams use
// <id>` validation: a 2xx confirms the user can read it (which by
// policy means they have a membership), 4xx surfaces the JSON:API
// detail string.
func GetTeam(ctx context.Context, cfg Config, id string) (*Team, error) {
	if id == "" {
		return nil, fmt.Errorf("team id is empty")
	}
	path := "/teams/" + url.PathEscape(id) +
		"?fields[team]=name,personal,ownership_model,inserted_at"
	body, err := jsonapi.Get(ctx, cfg, path)
	if err != nil {
		return nil, err
	}
	return parseTeam(body)
}

// GetMyRoleOnTeam returns the role string for the authenticated actor
// on the given team, or the empty string if the actor has no membership
// (without distinguishing the "no membership" case from "lookup
// failed"). Callers that need the failure distinction should call
// ListMyMemberships and search the slice.
func GetMyRoleOnTeam(ctx context.Context, cfg Config, teamID string) (string, error) {
	memberships, err := ListMyMemberships(ctx, cfg)
	if err != nil {
		return "", err
	}
	for _, m := range memberships {
		if m.TeamID == teamID {
			return m.Role, nil
		}
	}
	return "", nil
}

// --- Team creation (JSON:API) ------------------------------------------
//
// The server exposes a single `:create` action over POST /api/json/teams and,
// by design, mints NO bespoke error codes for it. The two create-time policy
// rejections are discriminated structurally from the JSON:API error: an
// ownership_model source.pointer marks the entitlement rejection, and a
// pointer-less 4xx whose detail names the team limit marks the plan-limit
// rejection. See internal/teams/create_test.go for the shapes.

const createTeamPath = "/teams"

// ownershipModelPointer is the JSON:API errors[].source.pointer the server
// sets on the ownership-entitlement validation error, the stable structural
// discriminator separating it from the (pointer-less) plan-limit error.
const ownershipModelPointer = "/data/attributes/ownership_model"

// Ownership models accepted by [CreateTeam]. creator_retains is the
// free-tier-compatible default; team_retains requires a plan entitlement
// (the team, not the creator, retains ownership across membership changes).
const (
	OwnershipCreatorRetains = "creator_retains"
	OwnershipTeamRetains    = "team_retains"
)

// OwnershipLabel returns a short, title-cased label for an ownership model,
// suitable for selects and cards. Unknown values pass through unchanged.
func OwnershipLabel(model string) string {
	switch model {
	case OwnershipCreatorRetains:
		return "Creator-retained"
	case OwnershipTeamRetains:
		return "Team-retained"
	}
	return model
}

// OwnershipDescription returns a one-line explanation of an ownership model
// for help text and form field descriptions.
func OwnershipDescription(model string) string {
	switch model {
	case OwnershipCreatorRetains:
		return "Items you create stay yours, you keep them if you leave the team."
	case OwnershipTeamRetains:
		return "Items you create belong to the team, they stay if you leave or are removed."
	}
	return ""
}

// OwnershipModels returns the ownership models a client may offer, in display
// order. Both surfaces (the `teams create` subcommand and the console modal)
// build their pickers from this single source so a future model is added once.
func OwnershipModels() []string {
	return []string{OwnershipCreatorRetains, OwnershipTeamRetains}
}

// CreateTeam creates a new (non-personal) team owned by the authenticated
// actor. ownershipModel is [OwnershipCreatorRetains] or
// [OwnershipTeamRetains] (the latter requires a plan entitlement); an empty
// string lets the server apply its default. The server derives the creator
// from the actor and auto-creates the owner Membership, so neither is sent.
//
// The tenant header is cleared because creating a team is an account-level
// action, not an operation within an existing team context. On a plan-limit
// rejection the error satisfies errors.Is(err, [ErrTeamLimitReached]); on an
// ownership-entitlement rejection, errors.Is(err, [ErrOwnershipNotEntitled]).
func CreateTeam(ctx context.Context, cfg Config, name, ownershipModel string) (*Team, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("team name is required")
	}
	cfg.Team = ""

	attrs := map[string]any{"name": name}
	if ownershipModel != "" {
		attrs["ownership_model"] = ownershipModel
	}
	payload := map[string]any{
		"data": map[string]any{
			"type":       "team",
			"attributes": attrs,
		},
	}

	body, err := jsonapi.Post(ctx, cfg, createTeamPath, payload)
	if err != nil {
		return nil, mapCreateError(err)
	}
	return parseTeam(body)
}

// mapCreateError upgrades a generic *APIError from POST /teams into a specific
// sentinel using the server's structural discriminators (it mints no bespoke
// error codes for :create): an ownership_model source.pointer marks the
// entitlement rejection, while a pointer-less 4xx whose detail names the team
// limit marks the plan-limit rejection. The original detail is preserved.
func mapCreateError(err error) error {
	var ae *APIError
	if !errors.As(err, &ae) {
		return err
	}
	switch {
	case ae.Pointer == ownershipModelPointer:
		ae.Sentinel = ErrOwnershipNotEntitled
	case ae.Status >= 400 && ae.Status < 500 && mentionsTeamLimit(ae.Detail):
		ae.Sentinel = ErrTeamLimitReached
	}
	return ae
}

// mentionsTeamLimit reports whether a server error detail describes the plan
// team-count limit, the documented signal for the (structurally unmarked)
// plan-limit rejection.
func mentionsTeamLimit(detail string) bool {
	return strings.Contains(strings.ToLower(detail), "team limit")
}

type jsonAPISingle struct {
	Data jsonAPIResource `json:"data"`
}

type jsonAPIResource struct {
	Type          string                            `json:"type"`
	ID            string                            `json:"id"`
	Attributes    map[string]jsontext.Value         `json:"attributes"`
	Relationships map[string]jsonAPIRelationshipObj `json:"relationships"`
}

type jsonAPIRelationshipObj struct {
	Data *jsonAPIResourceID `json:"data"`
}

type jsonAPIResourceID struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

func parseTeam(body []byte) (*Team, error) {
	var single jsonAPISingle
	if err := json.Unmarshal(body, &single); err != nil {
		return nil, fmt.Errorf("parsing team response: %w", err)
	}
	if single.Data.ID == "" {
		return nil, fmt.Errorf("malformed team response: missing data.id")
	}
	return teamFromResource(&single.Data)
}

func teamFromResource(r *jsonAPIResource) (*Team, error) {
	name, _ := decodeStringAttr(r.Attributes, "name")
	createdAt, _ := decodeStringAttr(r.Attributes, "inserted_at")
	ownership, _ := decodeStringAttr(r.Attributes, "ownership_model")

	return &Team{
		ID:             r.ID,
		Name:           name,
		Personal:       decodeBoolAttr(r.Attributes, "personal"),
		OwnershipModel: ownership,
		CreatedAt:      createdAt,
	}, nil
}

// decodeBoolAttr reads a boolean attribute, tolerating a missing key,
// null or a non-boolean value, each of which reads as false.
func decodeBoolAttr(m map[string]jsontext.Value, key string) bool {
	var b bool
	if raw, ok := m[key]; ok {
		_ = json.Unmarshal(raw, &b)
	}
	return b
}

func decodeStringAttr(m map[string]jsontext.Value, key string) (string, error) {
	raw, ok := m[key]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("attribute %q is not a string: %w", key, err)
	}
	return s, nil
}

// FormatRole returns a human-friendly title-cased role label suitable
// for table cells: "team_owner" -> "Owner", "team_admin" -> "Admin",
// "team_member" -> "Member", "team_viewer" -> "Viewer". Unknown
// inputs pass through unchanged so a future server-side role addition
// shows up verbatim instead of being silently dropped.
func FormatRole(role string) string {
	switch role {
	case "team_owner":
		return "Owner"
	case "team_admin":
		return "Admin"
	case "team_member":
		return "Member"
	case "team_viewer":
		return "Viewer"
	}
	return role
}

// PrivilegeRank returns a sort key for the given role. Lower values
// rank higher (Owner = 0, Viewer = 3). Unknown roles sort last so a
// future server-side addition isn't silently grouped with viewers.
func PrivilegeRank(role string) int {
	switch role {
	case "team_owner":
		return 0
	case "team_admin":
		return 1
	case "team_member":
		return 2
	case "team_viewer":
		return 3
	}
	return 4
}

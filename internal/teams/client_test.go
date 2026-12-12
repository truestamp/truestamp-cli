// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package teams

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/truestamp/truestamp-cli/internal/auth"
)

// TestMain installs an api-key Authorizer for the whole package so the
// JSON:API client authorizes outbound requests (the teams client
// 401s when auth.Default().Mode() == auth.ModeNone). The key matches
// the "Bearer test-key" header these tests assert.
func TestMain(m *testing.M) {
	auth.SetDefault(auth.APIKeyAuthorizer("test-key"))
	code := m.Run()
	auth.SetDefault(nil)
	os.Exit(code)
}

const (
	personalTeamID = "019db702-b08c-73dc-a7cd-2c5e011f1dad"
	otherTeamID    = "019db702-c08c-73dc-a7cd-2c5e011f1dae"
	personalMID    = "019db702-d000-73dc-a7cd-2c5e011f1d00"
	otherMID       = "019db702-d000-73dc-a7cd-2c5e011f1d01"

	memberRoleOwner = "team_owner"
	memberRoleAdmin = "team_admin"
)

// jsonAPIMyMembershipsBody mirrors the server's `GET /memberships/mine`
// response: the actor's own rows only, personal team first, each with its
// team's name, personal flag and ownership model and the actor's
// can_submit and web_default as attributes (the route's default_fields).
const jsonAPIMyMembershipsBody = `{
  "data": [
    {
      "type": "membership",
      "id": "` + personalMID + `",
      "attributes": {"role": "team_owner", "team_id": "` + personalTeamID + `", "team_name": "Personal", "team_personal": true, "team_ownership_model": "creator_retains", "can_submit": true, "web_default": false}
    },
    {
      "type": "membership",
      "id": "` + otherMID + `",
      "attributes": {"role": "team_admin", "team_id": "` + otherTeamID + `", "team_name": "Engineering", "team_personal": false, "team_ownership_model": "team_retains", "can_submit": true, "web_default": true}
    }
  ],
  "links": {"self": "..."}
}`

const jsonAPISingleTeamBody = `{
  "data": {
    "type": "team",
    "id": "` + otherTeamID + `",
    "attributes": {"name": "Engineering", "personal": false, "ownership_model": "creator_retains", "inserted_at": "2026-04-30T01:02:03Z"}
  }
}`

func newServer(t *testing.T, fn http.HandlerFunc) (Config, func()) {
	t.Helper()
	srv := httptest.NewServer(fn)
	return Config{APIURL: srv.URL}, srv.Close
}

// myMembershipsServer serves `/memberships/mine` with body and fails the
// test on any other path: the listing is one read, with no join against
// `/teams` or `/memberships`.
func myMembershipsServer(t *testing.T, body string) (Config, func()) {
	t.Helper()
	return newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/memberships/mine" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("missing Bearer header: %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("Accept") != "application/vnd.api+json" {
			t.Errorf("wrong Accept header: %q", r.Header.Get("Accept"))
		}
		if strings.Contains(r.URL.RawQuery, "include=") {
			t.Errorf("the listing needs no include; got %q", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(body))
	})
}

func TestListMyMemberships_HappyPath(t *testing.T) {
	cfg, stop := myMembershipsServer(t, jsonAPIMyMembershipsBody)
	defer stop()

	got, err := ListMyMemberships(context.Background(), cfg)
	if err != nil {
		t.Fatalf("ListMyMemberships: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 memberships, got %d", len(got))
	}

	personal := got[0]
	if personal.ID != personalMID || personal.TeamID != personalTeamID {
		t.Errorf("personal ids = %q / %q", personal.ID, personal.TeamID)
	}
	if personal.Role != memberRoleOwner {
		t.Errorf("personal role = %q, want %q", personal.Role, memberRoleOwner)
	}
	if !personal.CanSubmit || personal.WebDefault {
		t.Errorf("personal can_submit / web_default = %v / %v, want true / false", personal.CanSubmit, personal.WebDefault)
	}
	if personal.Team == nil {
		t.Fatal("personal team not filled from the row")
	}
	if personal.Team.ID != personalTeamID || personal.Team.Name != "Personal" || !personal.Team.Personal || personal.Team.OwnershipModel != "creator_retains" {
		t.Errorf("personal team attrs wrong: %+v", personal.Team)
	}

	other := got[1]
	if other.Role != memberRoleAdmin {
		t.Errorf("other role = %q, want %q", other.Role, memberRoleAdmin)
	}
	if !other.WebDefault {
		t.Error("other team should be the web default")
	}
	if other.Team == nil || other.Team.Name != "Engineering" || other.Team.Personal || other.Team.OwnershipModel != "team_retains" {
		t.Errorf("other team attrs wrong: %+v", other.Team)
	}
}

// TestListMyMemberships_SharedTeamShowsOwnRole pins the fix for the wrong
// role in shared teams. `/memberships` returns every member's row of the
// actor's teams, and the old client joined it against `/teams` taking the
// first row per team, so in a shared team it could show a teammate's role.
// This server answers the old pair as a server would, a teammate's viewer
// row first, and `/memberships/mine` with the actor's own admin row; the
// listing reads only the latter and gives one row per team with the
// actor's role.
func TestListMyMemberships_SharedTeamShowsOwnRole(t *testing.T) {
	const teammateMID = "019db702-d000-73dc-a7cd-2c5e011f1d02"
	allRows := `{
	  "data": [
	    {"type":"membership","id":"` + teammateMID + `","attributes":{"role":"team_viewer","team_id":"` + otherTeamID + `","user_id":"u-2"}},
	    {"type":"membership","id":"` + otherMID + `","attributes":{"role":"team_admin","team_id":"` + otherTeamID + `","user_id":"u-1"}},
	    {"type":"membership","id":"` + personalMID + `","attributes":{"role":"team_owner","team_id":"` + personalTeamID + `","user_id":"u-1"}}
	  ],
	  "links": {"next": null}
	}`
	teamsBody := `{
	  "data": [
	    {"type":"team","id":"` + personalTeamID + `","attributes":{"name":"Personal","personal":true,"ownership_model":"creator_retains"}},
	    {"type":"team","id":"` + otherTeamID + `","attributes":{"name":"Engineering","personal":false,"ownership_model":"team_retains"}}
	  ],
	  "links": {"next": null}
	}`
	var oldReads []string
	mux := http.NewServeMux()
	mux.HandleFunc("/memberships", func(w http.ResponseWriter, r *http.Request) {
		oldReads = append(oldReads, r.URL.Path)
		_, _ = w.Write([]byte(allRows))
	})
	mux.HandleFunc("/teams", func(w http.ResponseWriter, r *http.Request) {
		oldReads = append(oldReads, r.URL.Path)
		_, _ = w.Write([]byte(teamsBody))
	})
	mux.HandleFunc("/memberships/mine", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(jsonAPIMyMembershipsBody))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cfg := Config{APIURL: srv.URL}

	got, err := ListMyMemberships(context.Background(), cfg)
	if err != nil {
		t.Fatalf("ListMyMemberships: %v", err)
	}
	perTeam := map[string]int{}
	for _, m := range got {
		perTeam[m.TeamID]++
	}
	if len(got) != 2 || perTeam[personalTeamID] != 1 || perTeam[otherTeamID] != 1 {
		t.Fatalf("want one membership per team, got %+v", got)
	}
	for _, m := range got {
		if m.TeamID == otherTeamID && (m.Role != memberRoleAdmin || m.ID != otherMID) {
			t.Errorf("shared team row = %q (%s), want the actor's own %q (%s)", m.Role, m.ID, memberRoleAdmin, otherMID)
		}
	}
	if len(oldReads) != 0 {
		t.Errorf("the listing must read only /memberships/mine, also read %v", oldReads)
	}

	role, err := GetMyRoleOnTeam(context.Background(), cfg, otherTeamID)
	if err != nil {
		t.Fatalf("GetMyRoleOnTeam: %v", err)
	}
	if role != memberRoleAdmin {
		t.Errorf("GetMyRoleOnTeam = %q, want %q", role, memberRoleAdmin)
	}
}

// TestListMyMemberships_ServerErrorIsAnError: a failed read is an error,
// never a silently empty or role-less list.
func TestListMyMemberships_ServerErrorIsAnError(t *testing.T) {
	cfg, stop := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"errors":[{"status":"500","detail":"db down"}]}`))
	})
	defer stop()

	got, err := ListMyMemberships(context.Background(), cfg)
	if err == nil {
		t.Fatalf("expected an error when /memberships/mine 500s, got %+v", got)
	}
	if !errors.Is(err, ErrServer) {
		t.Errorf("err should wrap ErrServer, got %v", err)
	}
	if got != nil {
		t.Errorf("no rows on error, got %+v", got)
	}
}

// TestListMyMemberships_EmptyListIsEmptyNotNil: no memberships is an
// empty slice, so `teams list --json` prints [] rather than null.
func TestListMyMemberships_EmptyListIsEmptyNotNil(t *testing.T) {
	cfg, stop := myMembershipsServer(t, `{"data":[]}`)
	defer stop()

	got, err := ListMyMemberships(context.Background(), cfg)
	if err != nil {
		t.Fatalf("ListMyMemberships: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("want an empty non-nil slice, got %#v", got)
	}
}

// TestListMyMemberships_PaginationWalksLinksNext: the route is unpaginated
// today, but a `links.next` the server sends is followed and the pages
// combined in order.
func TestListMyMemberships_PaginationWalksLinksNext(t *testing.T) {
	cfg, stop := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/memberships/mine" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if !strings.Contains(r.URL.RawQuery, "page[after]") {
			_, _ = w.Write([]byte(`{
			  "data": [{"type":"membership","id":"m-1","attributes":{"role":"team_owner","team_id":"` + personalTeamID + `","team_name":"Personal","team_personal":true}}],
			  "links": {"next": "` + serverURL(r) + `/memberships/mine?page[after]=cursor1"}
			}`))
			return
		}
		_, _ = w.Write([]byte(`{
		  "data": [{"type":"membership","id":"m-2","attributes":{"role":"team_admin","team_id":"` + otherTeamID + `","team_name":"Engineering","team_personal":false}}],
		  "links": {"next": null}
		}`))
	})
	defer stop()

	got, err := ListMyMemberships(context.Background(), cfg)
	if err != nil {
		t.Fatalf("ListMyMemberships: %v", err)
	}
	if len(got) != 2 || got[0].ID != "m-1" || got[1].ID != "m-2" {
		t.Fatalf("want m-1 then m-2 across 2 pages, got %+v", got)
	}
}

// serverURL returns the http-scheme self URL for a request against
// httptest.Server. Useful when emitting next-page cursors.
func serverURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func TestListMyMemberships_TenantHeaderForwarded(t *testing.T) {
	cfg, stop := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("tenant") != personalTeamID {
			t.Errorf("expected tenant header %q, got %q", personalTeamID, r.Header.Get("tenant"))
		}
		_, _ = w.Write([]byte(`{"data":[]}`))
	})
	defer stop()
	cfg.Team = personalTeamID

	if _, err := ListMyMemberships(context.Background(), cfg); err != nil {
		t.Fatalf("ListMyMemberships: %v", err)
	}
}

func TestGetTeam_HappyPath(t *testing.T) {
	cfg, stop := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/teams/"+otherTeamID {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(jsonAPISingleTeamBody))
	})
	defer stop()

	team, err := GetTeam(context.Background(), cfg, otherTeamID)
	if err != nil {
		t.Fatalf("GetTeam: %v", err)
	}
	if team.ID != otherTeamID || team.Name != "Engineering" {
		t.Errorf("team attrs wrong: %+v", team)
	}
	if team.Personal {
		t.Errorf("Engineering should not be personal")
	}
}

func TestGetTeam_EmptyIDRejectedClientSide(t *testing.T) {
	cfg, stop := newServer(t, func(_ http.ResponseWriter, _ *http.Request) {
		t.Fatal("server should not be called for empty id")
	})
	defer stop()

	if _, err := GetTeam(context.Background(), cfg, ""); err == nil {
		t.Fatal("expected error for empty id")
	}
}

func TestDoGet_NoAPIKeyShortCircuit(t *testing.T) {
	cfg, stop := newServer(t, func(_ http.ResponseWriter, _ *http.Request) {
		t.Fatal("server should not be called when no credential is configured")
	})
	defer stop()

	// With no Authorizer (ModeNone), the client must short-circuit
	// with ErrUnauthorized before touching the network. Restore the
	// package-wide api-key authorizer afterward.
	auth.SetDefault(nil)
	t.Cleanup(func() { auth.SetDefault(auth.APIKeyAuthorizer("test-key")) })

	_, err := ListMyMemberships(context.Background(), cfg)
	if err == nil {
		t.Fatal("expected error when no credential is configured")
	}
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("err should wrap ErrUnauthorized, got %v", err)
	}
}

// TestDoGet_403WrapsErrForbidden pins the 401-vs-403 split that
// the CLI's user-facing error rendering depends on. 401 means the
// API key is bad; 403 means the key is valid but the actor isn't
// allowed to read this resource (typically: tenant header points to
// a non-member team). Conflating them was a real bug, see the
// note on ErrForbidden in client.go.
func TestDoGet_403WrapsErrForbidden(t *testing.T) {
	cfg, stop := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"errors":[{"status":"403","code":"forbidden","title":"Forbidden","detail":"Invalid or unauthorized tenant specified"}]}`))
	})
	defer stop()

	_, err := GetTeam(context.Background(), cfg, otherTeamID)
	if err == nil {
		t.Fatal("expected error for 403")
	}
	if !errors.Is(err, ErrForbidden) {
		t.Errorf("403 should wrap ErrForbidden, got %v", err)
	}
	if errors.Is(err, ErrUnauthorized) {
		t.Errorf("403 must NOT wrap ErrUnauthorized; that's reserved for 401")
	}
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("err type = %T, want *APIError", err)
	}
	if !strings.Contains(apiErr.Detail, "tenant") {
		t.Errorf("detail should contain tenant, got %q", apiErr.Detail)
	}
}

// TestDoGet_401WrapsErrUnauthorized confirms 401 still maps to the
// auth-failure sentinel.
func TestDoGet_401WrapsErrUnauthorized(t *testing.T) {
	cfg, stop := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"status":"401","code":"unauthorized","detail":"bad api key"}]}`))
	})
	defer stop()

	_, err := GetTeam(context.Background(), cfg, otherTeamID)
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("401 should wrap ErrUnauthorized, got %v", err)
	}
	if errors.Is(err, ErrForbidden) {
		t.Errorf("401 must NOT wrap ErrForbidden")
	}
}

func TestDoGet_404NotFound(t *testing.T) {
	cfg, stop := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"errors":[{"status":"404","code":"not_found","title":"Not Found"}]}`))
	})
	defer stop()

	_, err := GetTeam(context.Background(), cfg, otherTeamID)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("err should wrap ErrNotFound, got %v", err)
	}
}

func TestDoGet_429RateLimitPropagated(t *testing.T) {
	// ListMyMemberships makes one read, so the rate-limit response on it
	// propagates through. The refusal is
	// the contract's request-rate-plug shape; its Retry-After is over the
	// retry cap so the transport surfaces it after one attempt instead of
	// sleeping.
	var calls int
	cfg, stop := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Retry-After", "3600")
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"errors":[{"id":"9c1f0a2e-5b6d-4e7f-8a9b-0c1d2e3f4a5b","status":"429","code":"rate_limited","title":"Too Many Requests","detail":"API rate limit exceeded. Slow down and retry shortly.","meta":{"retry_after_ms":3600000,"limit":120}}]}`))
	})
	defer stop()

	_, err := ListMyMemberships(context.Background(), cfg)
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("err type = %T, want *APIError", err)
	}
	if apiErr.RetryAfter != "3600" {
		t.Errorf("Retry-After = %q, want 3600", apiErr.RetryAfter)
	}
	if apiErr.Code != "rate_limited" || apiErr.RetryAfterMS != 3600000 || apiErr.Limit != 120 {
		t.Errorf("rate-limit meta not carried: %+v", apiErr)
	}
	if !errors.Is(err, ErrRateLimited) {
		t.Errorf("err should wrap ErrRateLimited, got %v", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1: a wait over the cap is surfaced, not slept", calls)
	}
}

func TestParseAPIError_HTMLFallback(t *testing.T) {
	cfg, stop := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`<html><body>500 Internal Server Error</body></html>`))
	})
	defer stop()

	_, err := ListMyMemberships(context.Background(), cfg)
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("err type = %T, want *APIError", err)
	}
	if !strings.Contains(apiErr.Detail, "HTML") {
		t.Errorf("detail should mention HTML, got %q", apiErr.Detail)
	}
}

func TestGetMyRoleOnTeam_FoundAndMissing(t *testing.T) {
	cfg, stop := myMembershipsServer(t, jsonAPIMyMembershipsBody)
	defer stop()

	role, err := GetMyRoleOnTeam(context.Background(), cfg, otherTeamID)
	if err != nil {
		t.Fatalf("GetMyRoleOnTeam: %v", err)
	}
	if role != memberRoleAdmin {
		t.Errorf("role = %q, want %q", role, memberRoleAdmin)
	}

	// Unknown team id → empty role, no error.
	role, err = GetMyRoleOnTeam(context.Background(), cfg, "ffffffff-0000-7000-8000-ffffffffffff")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if role != "" {
		t.Errorf("role for unknown team = %q, want empty", role)
	}
}

func TestFormatRole(t *testing.T) {
	cases := map[string]string{
		"team_owner":  "Owner",
		"team_admin":  "Admin",
		"team_member": "Member",
		"team_viewer": "Viewer",
		"unknown":     "unknown",
		"":            "",
	}
	for in, want := range cases {
		if got := FormatRole(in); got != want {
			t.Errorf("FormatRole(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseMembershipsPage_RelationshipFallbackForTeamID(t *testing.T) {
	// A row without a team_id attribute takes the team's id from
	// relationships.team; null or missing calculations read as empty
	// and false.
	body := `{
	  "data": [
	    {
	      "type": "membership",
	      "id": "` + personalMID + `",
	      "attributes": {"role": "team_member", "team_name": null, "can_submit": null},
	      "relationships": {"team": {"data": {"type": "team", "id": "` + personalTeamID + `"}}}
	    }
	  ]
	}`
	got, next, err := parseMembershipsPage([]byte(body))
	if err != nil {
		t.Fatalf("parseMembershipsPage: %v", err)
	}
	if next != "" {
		t.Errorf("next = %q, want empty", next)
	}
	if len(got) != 1 || got[0].TeamID != personalTeamID || got[0].Team == nil || got[0].Team.ID != personalTeamID {
		t.Fatalf("expected relationship-form team_id=%q, got %+v", personalTeamID, got)
	}
	if got[0].CanSubmit || got[0].WebDefault || got[0].Team.Name != "" || got[0].Team.Personal {
		t.Errorf("null or missing attributes should read as zero values, got %+v / %+v", got[0], got[0].Team)
	}
}

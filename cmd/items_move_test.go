// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/truestamp/truestamp-cli/internal/items"
)

const (
	// moveToTeam is the destination of the moves below; moveScopeTeam is
	// the root --team, the team in scope, which is never the destination.
	moveToTeam    = "019dbd00-0000-7000-8000-000000000002"
	moveScopeTeam = "019dbd00-0000-7000-8000-000000000001"
	// moveFields is the fields[item] the item routes are asked for: the
	// attributes the card renders, the three absent from the resource's
	// default fields included.
	moveFields = "claims,claims_hash,item_hash,item_code,visibility,state,tags,team_id,display_name,inserted_at,updated_at,expires_at"
)

// moveSeen is one request the stand-in for the app's item routes saw.
type moveSeen struct {
	method, path, tenant, body string
	query                      url.Values
}

func (r moveSeen) String() string { return r.method + " " + r.path + " tenant=" + r.tenant }

// moveServer is a loopback stand-in for the app's item routes. GET
// /api/json/items/<ref> answers the sound item for its UUIDv7, its item
// code and its item_hash, and 404 for any other ref. PATCH
// /api/json/items/<uuidv7>/move answers with patch, by default the sound
// item in the team the request's tenant names, and a PATCH by any other
// ref 404, as the app's move route, which reads only a UUIDv7 among the
// caller's own items, does. Every request is recorded, in order.
func moveServer(t *testing.T, patch func(w http.ResponseWriter, r *http.Request)) (string, func() []moveSeen) {
	t.Helper()
	var mu sync.Mutex
	var seen []moveSeen
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, moveSeen{method: r.Method, path: r.URL.Path, tenant: r.Header.Get("tenant"), body: string(body), query: r.URL.Query()})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/vnd.api+json")
		ref, _ := strings.CutPrefix(r.URL.Path, "/api/json/items/")
		switch {
		case r.Method == http.MethodGet && (ref == testItemID || ref == soundItemCode || ref == soundItemHash):
			_, _ = w.Write([]byte(soundItemDoc(testItemID, soundItemCode, soundItemHash)))
		case r.Method == http.MethodPatch && ref == testItemID+"/move" && patch != nil:
			patch(w, r)
		case r.Method == http.MethodPatch && ref == testItemID+"/move":
			_, _ = w.Write([]byte(movedItemDoc(r.Header.Get("tenant"))))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errors":[{"code":"not_found","status":"404","detail":"not found"}]}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []moveSeen { mu.Lock(); defer mu.Unlock(); return slices.Clone(seen) }
}

// movedItemDoc is the sound item as the move answers it, in team.
func movedItemDoc(team string) string {
	return `{"data":{"type":"item","id":"` + testItemID + `","attributes":{"state":"committed","visibility":"private",` +
		`"item_hash":"` + soundItemHash + `","item_code":"` + soundItemCode + `","team_id":"` + team + `","display_name":"Contract"}}}`
}

// refusal answers a PATCH with status and one JSON:API error object.
func refusal(status int, object string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"errors":[` + object + `]}`))
	}
}

func moveArgs(baseURL string, args ...string) []string {
	return append([]string{"--base-url", baseURL, "--api-key", "k"}, args...)
}

// assertMovePatch checks that r is the move's PATCH of the sound item:
// its path, its tenant the destination, fields[item] the card's fields
// and nothing else in the query, and a body whose data names the item by
// its UUIDv7 with exactly one attribute, team_id, the destination.
func assertMovePatch(t *testing.T, r moveSeen) {
	t.Helper()
	if r.method != http.MethodPatch || r.path != "/api/json/items/"+testItemID+"/move" {
		t.Errorf("request %s; want PATCH /api/json/items/%s/move", r, testItemID)
	}
	if r.tenant != moveToTeam {
		t.Errorf("PATCH tenant %q; want the destination %q", r.tenant, moveToTeam)
	}
	if got := r.query.Get("fields[item]"); got != moveFields || len(r.query) != 1 {
		t.Errorf("PATCH query %v; want fields[item]=%s alone", r.query, moveFields)
	}
	var sent struct {
		Data struct {
			Type       string                    `json:"type"`
			ID         string                    `json:"id"`
			Attributes map[string]jsontext.Value `json:"attributes"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &sent); err != nil {
		t.Fatalf("PATCH body is not JSON: %v (%s)", err, r.body)
	}
	if sent.Data.Type != "item" || sent.Data.ID != testItemID ||
		len(sent.Data.Attributes) != 1 || string(sent.Data.Attributes["team_id"]) != `"`+moveToTeam+`"` {
		t.Errorf("PATCH body %s; want data {type item, id %s, attributes exactly {\"team_id\": %q}}", r.body, testItemID, moveToTeam)
	}
}

// By its UUIDv7, in either case, an item moves with one PATCH and no GET,
// the tenant the destination whatever the root --team is, and the card
// renders the item the move answered. Mutants killed: the tenant taken
// from the root --team; a GET before the PATCH; the update route PATCHed;
// team_id left out of the body or another attribute sent.
func TestCLI_ItemsMove_ByUUIDv7SendsOnePatchToTheDestination(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"no root --team", []string{"items", "move", testItemID, "--to-team", moveToTeam}},
		{"a root --team", []string{"--team", moveScopeTeam, "items", "move", testItemIDUpper, "--to-team", moveToTeam}},
		{"an uppercase --to-team", []string{"--team", moveScopeTeam, "items", "move", testItemID, "--to-team", strings.ToUpper(moveToTeam)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseURL, seen := moveServer(t, nil)
			stdout, stderr, exit := runCLI(t, moveArgs(baseURL, tc.args...)...)
			if exit != 0 {
				t.Fatalf("exit %d\n%s%s", exit, stdout, stderr)
			}
			reqs := seen()
			if len(reqs) != 1 {
				t.Fatalf("requests %v; want the PATCH alone", reqs)
			}
			assertMovePatch(t, reqs[0])
			if !strings.Contains(stdout, "Item code") || !strings.Contains(stdout, soundItemCode) || !strings.Contains(stdout, moveToTeam) {
				t.Errorf("the card should give the moved item, its code and its team:\n%s", stdout)
			}
		})
	}
}

// By an item code or an item_hash, the item is first read with one GET by
// that reference in its canonical form, in the team in scope (the root
// --team), and then moved by the UUIDv7 that item gives, with the
// destination as the PATCH's tenant. Under --json the moved item is
// emitted. Mutants killed: the GET sent in the destination team; the
// PATCH sent by the code or the hash; the GET left out.
func TestCLI_ItemsMove_ByCodeOrHashReadsInTheTeamInScopeFirst(t *testing.T) {
	for _, tc := range []struct{ typed, sent string }{
		{"1tq3-a92m-2rm1-4m4g", soundItemCode},
		{strings.ToUpper(soundItemHash), soundItemHash},
	} {
		t.Run(tc.sent, func(t *testing.T) {
			baseURL, seen := moveServer(t, nil)
			stdout, stderr, exit := runCLI(t, moveArgs(baseURL, "--team", moveScopeTeam, "items", "move", tc.typed, "--to-team", moveToTeam, "--json")...)
			if exit != 0 {
				t.Fatalf("exit %d\n%s%s", exit, stdout, stderr)
			}
			reqs := seen()
			if len(reqs) != 2 {
				t.Fatalf("requests %v; want one GET then the PATCH", reqs)
			}
			if get := reqs[0]; get.method != http.MethodGet || get.path != "/api/json/items/"+tc.sent || get.tenant != moveScopeTeam {
				t.Errorf("first request %s; want GET /api/json/items/%s in the team in scope %s", get, tc.sent, moveScopeTeam)
			}
			assertMovePatch(t, reqs[1])
			var got items.Item
			if err := json.Unmarshal([]byte(stdout), &got); err != nil || got.ID != testItemID || got.TeamID != moveToTeam || got.ItemCode != soundItemCode {
				t.Errorf("--json %s: %v; want the moved item", stdout, err)
			}
		})
	}
}

// A code or an item_hash the team in scope does not hold is a 404 on the
// GET, answered with the hint that names the team in scope, --team and
// the UUIDv7 id, and no PATCH is sent; under --json it is not_found.
// Mutant killed: the GET's 404 rendered as a bare "item not found".
func TestCLI_ItemsMove_ACodeNotInTheTeamInScopeSaysWhereToLook(t *testing.T) {
	const missing = "HN56SH5HC26EZ9R4"
	baseURL, seen := moveServer(t, nil)
	stdout, stderr, exit := runCLI(t, moveArgs(baseURL, "items", "move", missing, "--to-team", moveToTeam)...)
	if exit != 1 || stdout != "" || stderr != moveRefNotFound+"\n" {
		t.Errorf("exit %d, stdout %q, stderr %q; want exit 1 and the hint", exit, stdout, stderr)
	}
	for _, want := range []string{"team in scope", "--team", "UUIDv7 id"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("the hint lacks %q: %q", want, stderr)
		}
	}
	stdout, _, exit = runCLI(t, moveArgs(baseURL, "items", "move", missing, "--to-team", moveToTeam, "--json")...)
	rec := failureObject(t, stdout)
	if exit != 1 || rec["code"] != codeNotFound || rec["message"] != moveRefNotFound || rec["http_status"] != float64(404) {
		t.Errorf("--json: exit %d, %v; want not_found with the hint and http_status 404", exit, rec)
	}
	for _, r := range seen() {
		if r.method != http.MethodGet {
			t.Errorf("a %s was sent after the GET's 404: %v", r.method, seen())
		}
	}
}

// --to-team missing, empty or not a UUIDv7 is refused before any request.
// Mutants killed: --to-team optional (a PATCH with an empty team); the
// value sent unchecked.
func TestCLI_ItemsMove_ToTeamIsCheckedBeforeAnyRequest(t *testing.T) {
	baseURL, seen := moveServer(t, nil)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"items", "move", testItemID}, "items move needs --to-team"},
		{[]string{"items", "move", soundItemCode}, "items move needs --to-team"},
		{[]string{"items", "move", testItemID, "--to-team", ""}, `"" is no team id: --to-team takes a team's UUIDv7 id`},
		{[]string{"items", "move", soundItemCode, "--to-team", "not a team"}, `"not a team" is no team id: --to-team takes a team's UUIDv7 id`},
		{[]string{"items", "move", testItemID, "--to-team", "019dbd000000700080000000000000002"}, "is no team id"},
		{[]string{"items", "move", testItemID, "--to-team", "019dbd00-0000-4000-8000-000000000002"}, "is no team id"},
	} {
		stdout, stderr, exit := runCLI(t, moveArgs(baseURL, tc.args...)...)
		if exit != 1 || stdout != "" || !strings.Contains(stderr, tc.want) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want exit 1 and %q", tc.args, exit, stdout, stderr, tc.want)
		}
	}
	if reqs := seen(); len(reqs) != 0 {
		t.Errorf("a refused --to-team reached the server: %v", reqs)
	}
}

// The PATCH's refusals: a refused tenant names --to-team, the team the
// move runs in, never the root --team (team_not_accessible); any other
// 403 says what write access a move needs (forbidden); a 404 says the
// item is not the caller's to move (not_found). Mutants killed: the
// tenant refusal rendered by failTeamRefused (it names the root --team);
// the 403s told apart by status alone; the 404 rendered as "item not
// found".
func TestCLI_ItemsMove_RefusalsOfThePatch(t *testing.T) {
	for _, tc := range []struct {
		name, object string
		status       int
		code, want   string
	}{
		{"tenant refused by header", `{"code":"forbidden","detail":"Invalid or unauthorized tenant specified","source":{"header":"tenant"}}`, 403,
			codeTeamNotAccessible, "The server refused team " + moveToTeam + ": you are not a member of it, or the id is wrong."},
		{"tenant refused by detail", `{"code":"forbidden","detail":"Invalid or unauthorized tenant specified"}`, 403,
			codeTeamNotAccessible, "The server refused team " + moveToTeam + ": you are not a member of it, or the id is wrong."},
		{"another 403", `{"code":"forbidden","detail":"forbidden"}`, 403,
			codeForbidden, "You cannot move this item to that team: you need write access in the team it is in and in the team you move it to."},
		{"404", `{"code":"not_found","detail":"not found"}`, 404,
			codeNotFound, "item not found, or not yours to move: only an item's owner can move it, and never an item a team owns."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseURL, seen := moveServer(t, refusal(tc.status, tc.object))
			args := moveArgs(baseURL, "--team", moveScopeTeam, "items", "move", testItemID, "--to-team", moveToTeam)
			stdout, stderr, exit := runCLI(t, args...)
			if exit != 1 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Errorf("exit %d, stdout %q, stderr %q; want exit 1 and %q", exit, stdout, stderr, tc.want)
			}
			if strings.Contains(stderr, moveScopeTeam) {
				t.Errorf("the refusal names the root --team %s, which the move does not run in: %q", moveScopeTeam, stderr)
			}
			stdout, stderr, exit = runCLI(t, append(args, "--json")...)
			rec := failureObject(t, stdout)
			if exit != 1 || stderr != "" || rec["code"] != tc.code || rec["message"] != tc.want || rec["http_status"] != float64(tc.status) {
				t.Errorf("--json: exit %d, stderr %q, %v; want %s, %q, http_status %d", exit, stderr, rec, tc.code, tc.want, tc.status)
			}
			if n := len(seen()); n != 2 {
				t.Errorf("%d requests; want one PATCH a run", n)
			}
		})
	}
}

// A 400 or a 409 whose code begins item_move_ prints the server's detail,
// "Nothing was moved." and the server's code and status on stderr, and
// exits 1; under --json it is the one object item_move_refused, with
// server_code the server's code, retryable true only for
// item_move_conflict and http_status; under --silent nothing is printed.
// Mutants killed: the refusal rendered as request_refused (no
// server_code); retryable true for every item_move_ code; the server's
// code left off stderr.
func TestCLI_ItemsMove_ServerRefusalsSayNothingWasMoved(t *testing.T) {
	for _, tc := range []struct {
		code, detail, pointer string
		status                int
		retryable             bool
	}{
		{"item_move_team_retains", "The item cannot move into or out of a team that keeps ownership of its items.", "/data/attributes/team_id", 400, false},
		{"item_move_conflict", "The item changed while it was being moved. Load it again and retry.", "", 409, true},
		{"item_move_same_team", "The item is already in that team.", "/data/attributes/team_id", 400, false},
		{"item_move_state", "Only a committed or redacted item can move to another team.", "", 400, false},
	} {
		t.Run(tc.code, func(t *testing.T) {
			src := ""
			if tc.pointer != "" {
				src = `,"source":{"pointer":"` + tc.pointer + `"}`
			}
			baseURL, _ := moveServer(t, refusal(tc.status, `{"code":"`+tc.code+`","detail":"`+tc.detail+`"`+src+`}`))
			args := moveArgs(baseURL, "items", "move", testItemID, "--to-team", moveToTeam)
			stdout, stderr, exit := runCLI(t, args...)
			if exit != 1 || stdout != "" {
				t.Errorf("exit %d, stdout %q; want exit 1 and nothing on stdout", exit, stdout)
			}
			for _, want := range []string{tc.detail, "Nothing was moved.", "The server said " + tc.code + " (HTTP " + strconv.Itoa(tc.status) + ")."} {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr lacks %q:\n%s", want, stderr)
				}
			}
			stdout, stderr, exit = runCLI(t, append(args, "--json")...)
			rec := failureObject(t, stdout)
			if exit != 1 || stderr != "" || rec["code"] != codeItemMoveRefused || rec["server_code"] != tc.code ||
				rec["retryable"] != tc.retryable || rec["http_status"] != float64(tc.status) || rec["message"] != tc.detail {
				t.Errorf("--json: exit %d, stderr %q, %v; want item_move_refused, server_code %s, retryable %v, http_status %d",
					exit, stderr, rec, tc.code, tc.retryable, tc.status)
			}
			stdout, stderr, exit = runCLI(t, append(args, "--silent")...)
			if exit != 1 || stdout != "" || stderr != "" {
				t.Errorf("--silent: exit %d, stdout %q, stderr %q; want exit 1 and no output", exit, stdout, stderr)
			}
		})
	}
}

// A 400 or a 409 whose code does not begin item_move_ is no move refusal:
// it is rendered as any other refusal, without "Nothing was moved.", and
// under --json it is request_refused with no server_code and no
// retryable. Mutant killed: every 400 and 409 of the move route rendered
// as item_move_refused.
func TestCLI_ItemsMove_OtherRefusalsAreNotMoveRefusals(t *testing.T) {
	for _, tc := range []struct {
		object string
		status int
	}{
		{`{"code":"invalid_body","detail":"Invalid body"}`, 400},
		{`{"code":"conflict","detail":"conflict"}`, 409},
	} {
		t.Run(strconv.Itoa(tc.status), func(t *testing.T) {
			baseURL, _ := moveServer(t, refusal(tc.status, tc.object))
			args := moveArgs(baseURL, "items", "move", testItemID, "--to-team", moveToTeam)
			stdout, stderr, exit := runCLI(t, args...)
			if exit != 1 || stdout != "" || strings.Contains(stderr, "Nothing was moved.") {
				t.Errorf("exit %d, stdout %q, stderr %q; want exit 1, nothing on stdout and no \"Nothing was moved.\"", exit, stdout, stderr)
			}
			stdout, stderr, exit = runCLI(t, append(args, "--json")...)
			rec := failureObject(t, stdout)
			if exit != 1 || stderr != "" || rec["code"] != codeRequestRefused || rec["http_status"] != float64(tc.status) {
				t.Errorf("--json: exit %d, stderr %q, %v; want request_refused, http_status %d", exit, stderr, rec, tc.status)
			}
			for _, key := range []string{"server_code", "retryable"} {
				if _, ok := rec[key]; ok {
					t.Errorf("--json carries %s: %v", key, rec)
				}
			}
		})
	}
}

// A move that succeeds under --silent prints nothing and exits 0.
func TestCLI_ItemsMove_SilentPrintsNothing(t *testing.T) {
	baseURL, seen := moveServer(t, nil)
	stdout, stderr, exit := runCLI(t, moveArgs(baseURL, "items", "move", testItemID, "--to-team", moveToTeam, "--silent")...)
	if exit != 0 || stdout != "" || stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q; want exit 0 and no output", exit, stdout, stderr)
	}
	if reqs := seen(); len(reqs) != 1 {
		t.Errorf("requests %v; want the PATCH alone", reqs)
	}
}

// failureObject reads the one --json failure object on stdout.
func failureObject(t *testing.T, stdout string) map[string]any {
	t.Helper()
	var rec map[string]any
	if err := json.Unmarshal([]byte(stdout), &rec); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, stdout)
	}
	return rec
}

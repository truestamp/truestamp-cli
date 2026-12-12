// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package items

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/truestamp/truestamp-cli/internal/jsonapi"
)

const (
	moveItemID = "01a0db66-c2e0-78a4-b8cc-12b11bc97493"
	moveTeamID = "019dbd00-0000-7000-8000-000000000002"
)

// moveRequest is what the stand-in server saw of one request.
type moveRequest struct {
	method, path, tenant, contentType, accept string
	query                                     url.Values
	body                                      string
}

func serveMove(t *testing.T, status int, answer string) (string, func() []moveRequest) {
	t.Helper()
	var mu sync.Mutex
	var seen []moveRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, moveRequest{
			method: r.Method, path: r.URL.Path, tenant: r.Header.Get("tenant"),
			contentType: r.Header.Get("Content-Type"), accept: r.Header.Get("Accept"),
			query: r.URL.Query(), body: string(body),
		})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []moveRequest { mu.Lock(); defer mu.Unlock(); return append([]moveRequest(nil), seen...) }
}

// Move sends one PATCH to /items/<id>/move, asking for the fields the
// card renders, with the DESTINATION team as its tenant and a body whose
// data names the item by its id and carries exactly one attribute,
// team_id, the destination again. The answered item is parsed. Mutants
// killed: the tenant left empty or set to anything but the destination;
// the route without /move (the update route); fields[item] left out;
// another attribute sent; the body's id left out.
func TestMove_SendsThePatchWithTheDestinationAsTenant(t *testing.T) {
	answer := `{"data":{"type":"item","id":"` + moveItemID + `","attributes":{"state":"committed",` +
		`"visibility":"private","team_id":"` + moveTeamID + `","item_code":"1TQ3A92M2RM14M4G"}}}`
	apiURL, requests := serveMove(t, http.StatusOK, answer)
	it, err := Move(context.Background(), apiURL, moveItemID, moveTeamID)
	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	reqs := requests()
	if len(reqs) != 1 {
		t.Fatalf("%d requests, want 1", len(reqs))
	}
	r := reqs[0]
	if r.method != http.MethodPatch || r.path != "/items/"+moveItemID+"/move" {
		t.Errorf("request %s %s; want PATCH /items/%s/move", r.method, r.path, moveItemID)
	}
	if r.tenant != moveTeamID {
		t.Errorf("tenant header %q; want the destination %q", r.tenant, moveTeamID)
	}
	if r.contentType != "application/vnd.api+json" || r.accept != "application/vnd.api+json" {
		t.Errorf("Content-Type %q, Accept %q; want application/vnd.api+json for both", r.contentType, r.accept)
	}
	if got := r.query.Get("fields[item]"); got != requestFields || len(r.query) != 1 {
		t.Errorf("query %v; want fields[item]=%s alone", r.query, requestFields)
	}
	var sent struct {
		Data struct {
			Type       string                    `json:"type"`
			ID         string                    `json:"id"`
			Attributes map[string]jsontext.Value `json:"attributes"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &sent); err != nil {
		t.Fatalf("body is not JSON: %v (%s)", err, r.body)
	}
	if sent.Data.Type != "item" || sent.Data.ID != moveItemID {
		t.Errorf("data type %q, id %q; want item and %q", sent.Data.Type, sent.Data.ID, moveItemID)
	}
	if len(sent.Data.Attributes) != 1 || string(sent.Data.Attributes["team_id"]) != `"`+moveTeamID+`"` {
		t.Errorf("attributes %s; want exactly {\"team_id\": %q}", r.body, moveTeamID)
	}
	if it.ID != moveItemID || it.TeamID != moveTeamID || it.ItemCode != "1TQ3A92M2RM14M4G" || it.State != "committed" {
		t.Errorf("parsed item %+v", it)
	}
}

// A refusal comes back as the *jsonapi.APIError the server's envelope
// gives, its status, code, detail and pointer kept, so the command can
// explain an item_move_ code. Mutant killed: the error replaced by one
// that drops the server's code.
func TestMove_KeepsTheServersRefusal(t *testing.T) {
	for _, tc := range []struct {
		status        int
		code, pointer string
		sentinel      error
	}{
		{http.StatusBadRequest, "item_move_team_retains", "/data/attributes/team_id", jsonapi.ErrBadRequest},
		{http.StatusConflict, CodeItemMoveConflict, "", jsonapi.ErrBadRequest},
		{http.StatusNotFound, "not_found", "", jsonapi.ErrNotFound},
	} {
		src := ""
		if tc.pointer != "" {
			src = `,"source":{"pointer":"` + tc.pointer + `"}`
		}
		apiURL, _ := serveMove(t, tc.status, `{"errors":[{"code":"`+tc.code+`","detail":"refused"`+src+`}]}`)
		_, err := Move(context.Background(), apiURL, moveItemID, moveTeamID)
		var apiErr *jsonapi.APIError
		if !errors.As(err, &apiErr) || apiErr.Status != tc.status || apiErr.Code != tc.code ||
			apiErr.Pointer != tc.pointer || apiErr.Detail != "refused" || !errors.Is(err, tc.sentinel) {
			t.Errorf("HTTP %d %s: %#v", tc.status, tc.code, err)
		}
	}
}

// An answer that is not an item is an error, not an empty item.
func TestMove_RefusesAnAnswerThatIsNoItem(t *testing.T) {
	apiURL, _ := serveMove(t, http.StatusOK, `{"data":null}`)
	if it, err := Move(context.Background(), apiURL, moveItemID, moveTeamID); err == nil {
		t.Errorf("Move answered %+v; want an error", it)
	}
}

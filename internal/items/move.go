// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package items

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"

	"github.com/truestamp/truestamp-cli/internal/jsonapi"
)

// MoveRefusedCodePrefix begins the code of every refusal of a move the
// server explains: item_move_state, item_move_same_team,
// item_move_team_retains and item_move_conflict. Each says nothing was
// moved.
const MoveRefusedCodePrefix = "item_move_"

// CodeItemMoveConflict is the move refusal that may be retried: the item
// changed between the server's read and its write.
const CodeItemMoveConflict = "item_move_conflict"

// Move moves the item id names to the team toTeam, through the app's move
// route (PATCH /items/:id/move, the :move_to_team action, which finds the
// item among the caller's own items in any of their teams through
// :read_own_for_move). id is the item's UUIDv7 id. The request's tenant is
// the DESTINATION, toTeam, and the body names it again as team_id: the
// server answers with the item read in its tenant, so the two must be the
// same team. The answer is the moved item.
func Move(ctx context.Context, apiURL, id, toTeam string) (*Item, error) {
	payload := map[string]any{
		"data": map[string]any{
			"type":       "item",
			"id":         id,
			"attributes": map[string]any{"team_id": toTeam},
		},
	}
	raw, err := json.Marshal(payload, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("encoding request: %w", err)
	}
	q := url.Values{}
	q.Set("fields[item]", requestFields)
	body, err := jsonapi.Do(ctx, jsonapi.Config{APIURL: apiURL, Team: toTeam}, http.MethodPatch,
		"/items/"+url.PathEscape(id)+"/move?"+q.Encode(), raw)
	if err != nil {
		return nil, err
	}
	return parseOne(body)
}

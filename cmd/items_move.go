// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/truestamp/truestamp-cli/internal/ids"
	"github.com/truestamp/truestamp-cli/internal/items"
	"github.com/truestamp/truestamp-cli/internal/jsonapi"
	"github.com/truestamp/truestamp-cli/internal/proof"
)

var itemsMoveCmd = &cobra.Command{
	Use:   "move <id-code-or-hash>",
	Short: "Move an item you own to another of your teams",
	Long: `Move an item you own to another team, named by --to-team.

The item is named by its UUIDv7 id, its item code (e.g. 9WBPKNV7SCP87VZW)
or its item_hash (64 hex characters), read as 'items get' reads them.
The server moves an item only by its UUIDv7 id, and a UUIDv7 is sent as
it is. A code or an item_hash is first read with one GET, whose item
must carry that code or that whole item_hash, and the server looks an
item up by code or hash only in the team the request names: the root
--team, or your default team. So that team must be the one the item is
in now; otherwise name the item by its UUIDv7 id.

--to-team is the team the item moves to, by its UUIDv7 id. The move runs
in that team: it is the request's tenant, and the item comes back as it
reads there. The root --team never names the destination.

Only the item's owner moves it, with write access in the team it is in
and in the team it moves to, and an item a team owns does not move. The
server refuses a move of an item that is not committed or redacted, a
move to the team the item is in, and a move into or out of a team that
keeps ownership of its items. Nothing is moved then.

The item's claims, hashes, item code and proof stay as they are. Who can
read it changes: the admins and owners of the team it moves to can read
it, a private item too, and moving it back does not undo what they saw.

Examples:
  truestamp items move 01a0db66-c2e0-78a4-b8cc-12b11bc97493 --to-team 019dbd00-0000-7000-8000-000000000000
  truestamp items move 9WBPKNV7SCP87VZW --team 019dbd00-0000-7000-8000-000000000001 --to-team 019dbd00-0000-7000-8000-000000000000`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireAuth(cmd); err != nil {
			return err
		}
		shape, ref, err := itemRefArg("move", args[0])
		if err != nil {
			return err
		}
		// Checked before any request, as teams get and teams use check a
		// team id.
		if !cmd.Flags().Changed("to-team") {
			return errors.New("items move needs --to-team: the UUIDv7 id of the team to move the item to (e.g. 019dbd00-0000-7000-8000-000000000000)")
		}
		toTeam, _ := cmd.Flags().GetString("to-team")
		if !ids.IsUUIDv7Text(toTeam) {
			return fmt.Errorf("%q is no team id: --to-team takes a team's UUIDv7 id (e.g. 019dbd00-0000-7000-8000-000000000000)", toTeam)
		}
		// One spelling, as the item's reference has: the tenant and the
		// body's team_id name the same team.
		toTeam = strings.ToLower(toTeam)
		id := ref
		if shape != proof.IDTypeUUIDv7 {
			named, err := getItemToMove(cmd, shape, ref)
			if err != nil {
				return err
			}
			id = strings.ToLower(named.ID)
		}
		it, err := items.Move(cmd.Context(), appConfig.APIURL, id, toTeam)
		if err != nil {
			return explainMoveError(cmd, err, toTeam)
		}
		return renderItem(cmd, it)
	},
}

// moveRefNotFound is items move's answer to a 404 on the GET of an item
// code or an item_hash: the server reads an item by either only in the
// request's tenant, so the item may well exist in another team.
const moveRefNotFound = "item not found in the team in scope: an item code or item_hash is looked up only in the team --team names (or your default team). " +
	"Pass --team with the team the item is in now, or name the item by its UUIDv7 id."

// getItemToMove reads the item an item code or an item_hash names, in the
// team in scope, as getItemByRef does, but answers a 404 with
// moveRefNotFound.
func getItemToMove(cmd *cobra.Command, shape proof.IDType, ref string) (*items.Item, error) {
	it, err := items.Get(cmd.Context(), appConfig.APIURL, appConfig.Team, ref)
	if errors.Is(err, jsonapi.ErrNotFound) {
		return nil, plainFailure(cmd, &cliError{code: codeNotFound, message: moveRefNotFound, status: 404, cause: err})
	}
	if err != nil {
		return nil, renderAPIError(cmd, err, "item")
	}
	return checkItemRef(shape, ref, it)
}

// plainFailure is a failure printed as one line, the way renderAPIError
// prints a 404: nothing under --silent, e itself otherwise, which Execute
// writes as its message on stderr or as the one object under --json.
func plainFailure(cmd *cobra.Command, e *cliError) error {
	if _, silent := outputMode(cmd); silent {
		return errSilentFail
	}
	return e
}

// explainMoveError renders the refusals of a move's PATCH the CLI knows
// how to explain, and every other failure through renderAPIError, so a
// rejected credential and a rate limit read as they do in every other
// group.
//
// The PATCH runs in the destination team, toTeam, so a refused tenant
// names that team rather than the root --team (which failTeamRefused
// names). A 404 means the server's move read, which finds only the
// caller's own items, did not find it. A 400 or a 409 whose code begins
// item_move_ is a refusal for the item's or the teams' state: nothing was
// moved, and under --json it is item_move_refused with the server's code
// as server_code and retryable true only for item_move_conflict.
func explainMoveError(cmd *cobra.Command, err error, toTeam string) error {
	var apiErr *jsonapi.APIError
	if !errors.As(err, &apiErr) {
		return renderAPIError(cmd, err, "item")
	}
	switch {
	case apiErr.Status == 403 && (apiErr.Header == "tenant" || apiErr.Detail == tenantRefusalDetail):
		msg := "The server refused team " + toTeam + ": you are not a member of it, or the id is wrong."
		return failWith(cmd, &cliError{code: codeTeamNotAccessible, message: msg, status: 403, cause: err},
			"Access denied", msg,
			"Run 'truestamp teams list' to see your teams; --to-team takes one of their ids.")
	case apiErr.Status == 403:
		msg := "You cannot move this item to that team: you need write access in the team it is in and in the team you move it to."
		return failWith(cmd, &cliError{code: codeForbidden, message: msg, status: 403, cause: err},
			"Access denied", msg)
	case apiErr.Status == 404:
		return plainFailure(cmd, &cliError{
			code:    codeNotFound,
			message: "item not found, or not yours to move: only an item's owner can move it, and never an item a team owns.",
			status:  404,
			cause:   err,
		})
	case (apiErr.Status == 400 || apiErr.Status == 409) && strings.HasPrefix(apiErr.Code, items.MoveRefusedCodePrefix):
		detail := apiErr.Detail
		if detail == "" {
			detail = "The server refused the move."
		}
		return failWith(cmd, &cliError{
			code:    codeItemMoveRefused,
			message: detail,
			status:  apiErr.Status,
			extra: map[string]any{
				"server_code": apiErr.Code,
				"retryable":   apiErr.Code == items.CodeItemMoveConflict,
			},
			cause: err,
		}, "Item not moved",
			detail,
			"Nothing was moved.",
			"The server said "+apiErr.Code+" (HTTP "+strconv.Itoa(apiErr.Status)+").")
	}
	return renderAPIError(cmd, err, "item")
}

func init() {
	mf := itemsMoveCmd.Flags()
	mf.String("to-team", "", "The team to move the item to, by its UUIDv7 id (required; the move's tenant, unlike the root --team)")
	addRecordOutputFlags(itemsMoveCmd)
	itemsCmd.AddCommand(itemsMoveCmd)
}

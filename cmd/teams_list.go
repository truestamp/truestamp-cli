// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"fmt"
	"io"
	"sort"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/spf13/cobra"
	"github.com/truestamp/truestamp-cli/internal/teams"
	"github.com/truestamp/truestamp-cli/internal/ui"
)

var teamsListCmd = &cobra.Command{
	Use:   "list",
	Short: "Show all teams you're a member of",
	Long: `List the teams you're a member of, with your role in each. The active
team (the one stored under 'team' in config.toml) is marked with a star.
With --json, each membership also carries can_submit (whether your role
may submit items in the team) and web_default (whether it is your
default team in the web app).

Examples:
  truestamp teams list
  truestamp teams list --json | jq -r '.[].team_id'`,
	Args: cobra.NoArgs,
	RunE: runTeamList,
}

func runTeamList(cmd *cobra.Command, _ []string) error {
	jsonOut, silent := outputMode(cmd)

	cfg, err := teamConfig(cmd)
	if err != nil {
		return err
	}

	memberships, err := fetchMyMembershipsCtx(cmd.Context(), cfg)
	if err != nil {
		return teamRenderError(cmd, err, silent)
	}

	// Personal team always goes first (there's exactly one per user
	// and it's the one most users want at a glance). Everything else
	// sorts by privilege rank, Owner → Admin → Member → Viewer,
	// then alphabetical by name within each rank. Stable order so
	// pipes and screenshots are reproducible across runs.
	sort.SliceStable(memberships, func(i, j int) bool {
		ip := memberships[i].Team != nil && memberships[i].Team.Personal
		jp := memberships[j].Team != nil && memberships[j].Team.Personal
		if ip != jp {
			return ip
		}
		ri, rj := teams.PrivilegeRank(memberships[i].Role), teams.PrivilegeRank(memberships[j].Role)
		if ri != rj {
			return ri < rj
		}
		return teamDisplayName(memberships[i]) < teamDisplayName(memberships[j])
	})

	if silent {
		// An empty list is no failure, as in text and --json.
		return nil
	}

	if jsonOut {
		return emitJSON(cmd.OutOrStdout(), memberships)
	}

	if len(memberships) == 0 {
		renderEmptyTeamList(cmd.OutOrStdout(), appConfig.APIURL)
		return nil
	}

	renderTeamList(cmd.OutOrStdout(), memberships, appConfig.Team)

	{
		hint := "Hint: 'truestamp teams use <id>' switches the active team."
		if appConfig.Team == "" {
			hint += "  No active team is currently set."
		} else {
			hint += "  ★ marks the current selection."
		}
		hintBlock(cmd.ErrOrStderr(), hint)
	}
	return nil
}

// teamDisplayName returns the team's name, or the team id when the
// membership row carried no team name.
func teamDisplayName(m teams.Membership) string {
	if m.Team != nil && m.Team.Name != "" {
		return m.Team.Name
	}
	return m.TeamID
}

func renderEmptyTeamList(w io.Writer, apiURL string) {
	header := ui.AccentBoldStyle().Render("  Teams")
	body := []string{
		header,
		"",
		"  " + ui.HintStyle().Render("No teams found for your account."),
	}
	if url := ui.TeamCreateURL(apiURL); url != "" {
		body = append(body,
			"  "+ui.HintStyle().Render("Visit "+url+" in your browser to create one."),
		)
	}
	ui.Fprintln(w, strings.Join(body, "\n"))
}

// renderTeamList prints a four-column table: active marker, Name,
// Role, Team ID. Name + Role lead because they're the fields users
// actually scan; the id is the precise selector you copy-paste into
// `truestamp teams use <id>` and lives at the right where it doesn't
// crowd the readable columns.
func renderTeamList(w io.Writer, memberships []teams.Membership, activeTeamID string) {
	heading := fmt.Sprintf("  Teams (%d)", len(memberships))
	header := ui.AccentBoldStyle().Render(heading)

	rows := make([][]string, 0, len(memberships)+1)
	rows = append(rows, []string{"", "NAME", "ROLE", "TEAM ID"})
	for _, m := range memberships {
		marker := " "
		if m.TeamID == activeTeamID && activeTeamID != "" {
			marker = "★"
		}
		name := teamDisplayName(m)
		if m.Team != nil && m.Team.Personal {
			name += " (personal)"
		}
		rows = append(rows, []string{marker, name, teams.FormatRole(m.Role), m.TeamID})
	}

	tbl := ui.CompactTable().
		StyleFunc(func(row, col int) lipgloss.Style {
			base := lipgloss.NewStyle().PaddingLeft(2).PaddingRight(1)
			if row == 0 {
				return base.Foreground(ui.Label).Bold(true)
			}
			// Highlight the active row in the accent color so the eye
			// lands on it even on a long list.
			if col == 0 && row > 0 && rows[row][0] == "★" {
				return base.Foreground(ui.Accent).Bold(true)
			}
			return base.Foreground(ui.Value)
		}).
		Rows(rows...)

	ui.Fprintln(w, strings.Join([]string{header, "", tbl.String()}, "\n"))
}

func init() {
	addRecordOutputFlags(teamsListCmd)
	teamsCmd.AddCommand(teamsListCmd)
}

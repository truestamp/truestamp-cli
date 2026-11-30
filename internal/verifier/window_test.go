// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package verifier

import (
	"encoding/json/v2"
	"testing"
)

// WINDOW under a closed gate (SPEC.md section 11.3): the run read nothing,
// so it draws no edge from a read; its one row, part null, is skip
// prior_failure when a row failed and otherwise info
// window_not_established, and its values give one candidate for each drand
// row of DERIVE that passed, the item's drand witness's, the submitted-after
// edge it gives, drawn offline too (section 11.2), and for the absent
// submitted-before edge the part and code of each row that could have given
// a candidate: the top-level entries' CHAIN rows only, never a
// /signing_key_event entry, a genesis.bitcoin or KEY_EVENT_COMMITMENT
// (section 11.1); a block proof, which carries no entropy object, has both
// edges absent, the submitted-after edge with an empty list. Mutants
// killed: Window giving window_not_established after a failure (the
// failed run's row); absentReasons taking every CHAIN row (the signing key
// event's entries and the genesis row are listed); absentReasons leaving
// the submitted-after list null for a block proof (it is written null, not
// []); windowClosed drawing no edge (the item's submitted-after edge is
// missing).
func TestWindow_ClosedGate(t *testing.T) {
	proofs := positiveProofs(t)
	const drandHead = `{"assumption":"fewer than a threshold of drand's nodes collude to sign a round before its time","basis":"drand_round_signed","cached":false,`
	const drandTail = `"fetched_at":null,"instant":"2026-09-26T01:45:09Z","part":"/witnesses/entropy_drand/payload/signature","source":null,"sources":[]}`
	drandEdge, drandCandidate := drandHead+drandTail, drandHead+`"edge":"submitted_after",`+drandTail
	for _, c := range []struct {
		proof  string
		failed bool
		row    string
		values string
	}{
		{"item", false, "[window_not_established null info WINDOW]",
			`{"absent":{"submitted_before":[{"code":"offline","part":"/commitments/bitcoin"},{"code":"offline","part":"/commitments/stellar"}]},` +
				`"candidates":[` + drandCandidate + `],"edges":{"submitted_after":` + drandEdge + `}}`},
		{"item", true, "[prior_failure null skip WINDOW]",
			`{"absent":{"submitted_before":[{"code":"prior_failure","part":"/commitments/bitcoin"},{"code":"prior_failure","part":"/commitments/stellar"}]},` +
				`"candidates":[` + drandCandidate + `],"edges":{"submitted_after":` + drandEdge + `}}`},
		{"block", false, "[window_not_established null info WINDOW]",
			`{"absent":{"submitted_after":[],"submitted_before":[{"code":"offline","part":"/commitments/bitcoin"},{"code":"offline","part":"/commitments/stellar"}]},"candidates":[],"edges":{}}`},
	} {
		var extra []Row
		if c.failed {
			extra = []Row{policyFailure}
		}
		run := throughDerive(proofs[c.proof], false, extra...)
		Chain(run)
		Sources(run)
		Window(run)
		row := run.Rows[len(run.Rows)-1]
		values, err := json.Marshal(row.Values, json.Deterministic(true))
		if got := rowSummary([]Row{row}); got != c.row || err != nil || string(values) != c.values {
			t.Errorf("%s, failed %v: %s, values %s, %v\nwant %s, %s", c.proof, c.failed, got, values, err, c.row, c.values)
		}
	}
}

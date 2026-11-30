// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

// The drand cases of SPEC.md section 13.3 through the runner, under the
// signature method of section 6.5, beyond TestCases_ThroughEveryStep's
// rows, label, edges and model of DERIVE.

package vectorcases_test

import (
	"strings"
	"testing"

	"github.com/truestamp/truestamp-cli/internal/strictjson"
	"github.com/truestamp/truestamp-cli/internal/vectorcases"
	"github.com/truestamp/truestamp-cli/internal/verifier"
)

// drandRefusalSteps are the step of DrandVerify that refuses each refusal
// of the drand-<refusal>-<position> cases, as vectors/corpus/drand.json
// gives the same refusals.
var drandRefusalSteps = map[string]int{
	"flipped_bit": 5, "round_plus_one": 7, "round_minus_one": 7, "other_round_signature": 7,
	"mainnet_round": 7, "identity": 2, "compression_cleared": 2, "infinity_with_x": 2,
	"x_plus_p": 3, "no_square_root": 4, "sign_flipped": 7, "torsion": 5,
}

// drandPositions are where each drand-* case puts its drand object, by the
// last word of its id.
var drandPositions = map[string]string{
	"subject": "/subject/entropy", "witness": "/witnesses/entropy_drand", "observation": "/observations/entropy_drand/entropy",
}

// The 36 drand-<refusal>-<position> cases, one for each of 12 refusals at
// each of the three positions a drand object takes: each fails DERIVE at
// one row alone, drand_signature_invalid at its object's signature, whose
// values give the declared signature, the step of DrandVerify the corpus
// gives that refusal and the hash of the pinned chain, testnet's; SOURCES
// gives its object no row; and the case has an expected_read, the read
// method's rows, which the CLI never compares with. Every other drand row
// of the cases passes with a candidate of the basis drand_round_signed.
// Mutants killed: the drand check passing every signature (no drand-* case
// fails); the infinity flag's check left out (drand-identity-* fails at a
// later step); DERIVE reading the key of the object's network
// (drand-mainnet_round-* passes, its network set to testnet but its round
// mainnet's).
func TestCases_TheDrandSignatureCases(t *testing.T) {
	cases, err := vectorcases.Load()
	if err != nil {
		t.Fatal(err)
	}
	chains, err := modelDrandChains()
	if err != nil {
		t.Fatal(err)
	}
	seen, passing := 0, 0
	for _, c := range cases {
		if !carriesDrand(t, c) || c.Expected.Bare() {
			continue
		}
		got := run(t, c)
		if got.ended {
			continue
		}
		refusal, position, isDrand := drandCaseOf(c.ID)
		var failing []verifier.Row
		for _, row := range got.run.Rows {
			if row.Step == "SOURCES" && row.Part != nil && strings.Contains(*row.Part, "entropy_drand") {
				t.Errorf("%s: a SOURCES row %s for a drand object", c.ID, *row.Part)
			}
			if !isDrandRow(row) {
				continue
			}
			if row.Values["chain_hash"] != chains[c.Config.Networks.Entropy["drand"]].ChainHash {
				t.Errorf("%s: chain_hash %v", c.ID, row.Values["chain_hash"])
			}
			if row.Status == verifier.StatusPass {
				passing++
				if candidate, _ := row.Values["candidate"].(map[string]any); candidate["basis"] != "drand_round_signed" {
					t.Errorf("%s: a passing drand row's candidate %v", c.ID, candidate)
				}
				continue
			}
			failing = append(failing, row)
		}
		if !isDrand {
			if len(failing) != 0 {
				t.Errorf("%s: failing drand rows %+v", c.ID, failing)
			}
			continue
		}
		seen++
		part := drandPositions[position] + "/payload/signature"
		if len(failing) != 1 || *failing[0].Part != part || failing[0].Code != "drand_signature_invalid" ||
			failing[0].Values["step"] != strictjson.Number(float64(drandRefusalSteps[refusal])) ||
			failing[0].Values["declared"] != get(proofOf(t, c), part) {
			t.Errorf("%s: failing drand rows %+v, want one at %s refused at step %d", c.ID, failing, part, drandRefusalSteps[refusal])
		}
		if derive := failingDerive(got.run); len(derive) != 1 {
			t.Errorf("%s: failing DERIVE rows %q, want the drand row alone", c.ID, derivePartsOf(derive))
		}
		if c.ExpectedRead == nil || c.ExpectedRead.Label == verifier.LabelFailed {
			t.Errorf("%s: expected_read %+v, want the read method's report, which fails nothing offline", c.ID, c.ExpectedRead)
		}
	}
	if seen != 36 || passing == 0 {
		t.Fatalf("%d drand-* cases, want 36; %d passing drand rows", seen, passing)
	}
}

// drandCaseOf reads a drand-<refusal>-<position> case's id: its refusal
// and its position, and whether it is one.
func drandCaseOf(id string) (refusal, position string, ok bool) {
	rest, isDrand := strings.CutPrefix(id, "drand-")
	cut := strings.LastIndex(rest, "-")
	if !isDrand || cut < 0 {
		return "", "", false
	}
	refusal, position = rest[:cut], rest[cut+1:]
	_, known := drandRefusalSteps[refusal]
	_, at := drandPositions[position]
	return refusal, position, known && at
}

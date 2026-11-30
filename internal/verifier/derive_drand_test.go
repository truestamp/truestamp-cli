// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package verifier

import (
	"errors"
	"strings"
	"testing"

	"github.com/truestamp/truestamp-cli/internal/specdata"
	"github.com/truestamp/truestamp-cli/internal/strictjson"
	"github.com/truestamp/truestamp-cli/internal/verifier/drand"
)

// The drand signatures of DERIVE (SPEC.md section 10.2, step 9 (f)), and
// the drand pins CONFIGURATION loads (section 6.5, "Loading the pins"),
// beside the vectors' drand-* cases in internal/vectorcases' runner.

// drandSignatureAt is where each positive proof that carries a drand
// object holds its signature.
var drandSignatureAt = map[string]Pointer{
	"entropy_drand":         {Name("subject"), Name("entropy"), Name("payload"), Name("signature")},
	"item":                  {Name("witnesses"), Name("entropy_drand"), Name("payload"), Name("signature")},
	"item-rotation-witness": {Name("witnesses"), Name("entropy_drand"), Name("payload"), Name("signature")},
	"beacon":                {Name("observations"), Name("entropy_drand"), Name("entropy"), Name("payload"), Name("signature")},
}

// Each positive proof that carries a drand object passes its drand row,
// untraced, at the object's signature, under the constructions row drand,
// with the pinned chain's hash and its candidate among its values; the run
// keeps that candidate, which rests on no source; and a proof without one
// has no drand row. Mutants killed: the drand row traced (a trace row at a
// PREIMAGE part); its candidate not kept (the run has none).
func TestDerive_EachDrandObjectIsCheckedUnderThePinnedKey(t *testing.T) {
	proofs := positiveProofs(t)
	for _, name := range sortedProofs(proofs) {
		run := derived(proofs[name])
		var rows []Row
		for _, row := range deriveRows(run) {
			if row.Values["construction"] == drandRow {
				rows = append(rows, row)
			}
		}
		at, carries := drandSignatureAt[name]
		if !carries {
			if len(rows) != 0 || len(run.Candidates) != 0 {
				t.Errorf("%s: drand rows %s, candidates %s", name, rowSummary(rows), candidateText(run))
			}
			continue
		}
		candidate, _ := rows[0].Values["candidate"].(map[string]any)
		if len(rows) != 1 || *rows[0].Part != at.Encode() || rows[0].Status != StatusPass ||
			rows[0].Values["chain_hash"] != vectorDrand.ChainHash || candidate["basis"] != drandSignedBasis {
			t.Errorf("%s: drand rows %s, values %v", name, rowSummary(rows), rows[0].Values)
		}
		if len(traceAt(run, at.Encode())) != 0 {
			t.Errorf("%s: a trace row at %s", name, at.Encode())
		}
		if len(run.Candidates) != 1 || run.Candidates[0].Part != at.Encode() || len(run.Candidates[0].Counted) != 0 ||
			run.Candidates[0].Signer != "testnet" {
			t.Errorf("%s: candidates %+v", name, run.Candidates)
		}
	}
}

// The key is the pin's, never the object's network: under drand mainnet's
// chain a real testnet round fails at step 7, though POLICY alone would
// say so, and the failing row holds the declared signature, the step and
// the chain's hash, and keeps no candidate. Mutants killed: drandCheck
// reading the key of the object's network (the row passes); the failing
// row without its step.
func TestDerive_ADrandSignatureUnderAnotherChainsKeyFails(t *testing.T) {
	mainnet, err := drand.Load("mainnet", specdata.DrandChains()["mainnet"])
	if err != nil {
		t.Fatal(err)
	}
	proof := positiveProofs(t)["entropy_drand"]
	run := deriveRun(proof, deriveAttribution)
	run.Drand = mainnet
	Derive(run)
	at := drandSignatureAt["entropy_drand"]
	row := rowAtStep(run, deriveStep, at.Encode())
	if got := failing(run); len(got) != 1 || got[0] != "drand_signature_invalid "+at.Encode() {
		t.Fatalf("failing %q", got)
	}
	if row.Values["step"] != strictjson.Number(7) || row.Values["declared"] != valueAt(proof, at) ||
		row.Values["chain_hash"] != mainnet.ChainHash || row.Values["candidate"] != nil || len(run.Candidates) != 0 {
		t.Errorf("values %v, candidates %+v", row.Values, run.Candidates)
	}
	if !strings.Contains(row.Message, "step 7 of DrandVerify") || !strings.Contains(row.Message, "drand mainnet") {
		t.Errorf("message %q", row.Message)
	}
}

// A drand object whose round or signature is not of the class SHAPE holds
// it to is a fault of the verifier: internal_error, part null, and the
// run ends. Mutant killed: drandCheck verifying round 0.
func TestDerive_ADrandObjectOffItsClassesIsAFault(t *testing.T) {
	proof := positiveProofs(t)["entropy_drand"]
	round := Pointer{Name("subject"), Name("entropy"), Name("payload"), Name("round")}
	for name, changed := range map[string]map[string]any{
		"round 0":           put(proof, round, strictjson.Number(0)),
		"a string round":    put(proof, round, "1"),
		"a number for hex":  put(proof, drandSignatureAt["entropy_drand"], strictjson.Number(1)),
		"no payload at all": put(proof, Pointer{Name("subject"), Name("entropy"), Name("payload")}, nil),
	} {
		run := derived(changed)
		if got := failing(run); len(got) != 1 || got[0] != "internal_error null" || !run.Ended {
			t.Errorf("%s: failing %q, ended %v", name, got, run.Ended)
		}
	}
}

// CONFIGURATION loads the drand pins of every network through the load
// checks of SPEC.md section 6.5, whichever network the run pins: a pin of
// another network that fails one is configuration_error, a bare rejection;
// and the run keeps the chain of its own pin. Mutants killed: Configure
// loading only the pinned network's chain (the mistyped mainnet pin passes
// a run pinned to testnet); the run keeping another network's chain.
func TestConfigure_LoadsEveryDrandPin(t *testing.T) {
	cfg, err := NewConfig("test")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Keyring = KeyringSource{Kind: SourceKeyless}
	run, rejection, err := Configure(cfg)
	if err != nil || rejection != nil || run.Drand == nil || run.Drand.Network != "testnet" ||
		run.Drand.ChainHash != specdata.DrandChains()["testnet"].ChainHash {
		t.Fatalf("Configure: %+v, %v, %v", run, rejection, err)
	}
	mistyped := specdata.DrandChains()
	mainnet := mistyped["mainnet"]
	mainnet.GenesisTime++
	mistyped["mainnet"] = mainnet
	useDrandPins(t, mistyped)
	_, rejection, err = Configure(cfg)
	if err != nil || rejection == nil || rejection.Code != specdata.ReasonConfigurationError ||
		!strings.Contains(rejection.Message, "drand mainnet") || !strings.Contains(rejection.Message, drand.CheckChainHash) {
		t.Fatalf("a mistyped mainnet pin: %v, %v", rejection, err)
	}
	useDrandPins(t, map[string]specdata.DrandChain{"mainnet": specdata.DrandChains()["mainnet"]})
	if _, rejection, err := Configure(cfg); err != nil || rejection == nil || rejection.Code != specdata.ReasonConfigurationError {
		t.Fatalf("no chain for the pin: %v, %v", rejection, err)
	}
	var failure *drand.LoadFailure
	if _, err := drand.Load("testnet", specdata.DrandChain{}); !errors.As(err, &failure) || failure.Check != drand.CheckScheme {
		t.Fatalf("empty pins: %v", err)
	}
}

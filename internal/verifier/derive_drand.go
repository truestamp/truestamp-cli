// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

// This file makes the drand signatures of DERIVE (SPEC.md section 10.2,
// step 9 (f)), under the signature method of section 6.5, which the CLI
// uses in every run: for each drand entropy object E that P carries, at
// /subject/entropy, /witnesses/entropy_drand or
// /observations/entropy_drand/entropy (layout.go's entropyObjects),
// whether or not its entropy_hash or LINK_WITNESS row passed, one check:
//
//	| Check                                                              | Part                | Code                    | Row of 7.3 | Traced |
//	|--------------------------------------------------------------------|---------------------|-------------------------|------------|--------|
//	| DrandVerify(K_d, E/payload/round, E/payload/signature) passes      | E/payload/signature | drand_signature_invalid | drand      | no     |
//
// K_d is the public key of the chain the run's drand entropy pin names
// ([Run.Drand], loaded at CONFIGURATION), whatever E/network says: POLICY
// compares that network with the pin, and a mismatch there never selects
// another key. DrandVerify is internal/verifier/drand's [drand.Chain.Verify].
//
// The row's values hold construction and the chain's hash, and when it
// passes its candidate, {basis, instant}, the basis drand_round_signed and
// the round time of E/payload/round as the instant (sections 6.5 and
// 11.2), and when it fails the declared signature and the step of
// DrandVerify that refused it. Its part is a PREIMAGE value, so it gives no
// trace row (section 10.6). Its place among DERIVE's rows is its part's in
// document order: it shares its part with no other check.
//
// A row that passes gives the run a candidate for the submitted-after edge
// ([Run.Candidates]), resting on no read, offline as online (section
// 11.2). SHAPE has held round to INT from 1 and signature to DRANDSIG, so
// a value outside those classes, or a round time a TIME cannot write, is a
// fault of the verifier, returned as an error, which [Derive] reports as
// internal_error.

package verifier

import (
	"fmt"

	"github.com/truestamp/truestamp-cli/internal/specdata"
	"github.com/truestamp/truestamp-cli/internal/verifier/drand"
)

// drandRow is the row of the constructions text the drand check names.
const drandRow = "drand"

// drandSignedBasis is the basis of a drand row's candidate (SPEC.md
// sections 11.2 and 11.5).
const drandSignedBasis = "drand_round_signed"

// drandChecks are the checks of (f) for each drand entropy object P
// carries, in the layout's order, each under chain, the chain of the run's
// drand entropy pin.
func drandChecks(proof map[string]any, chain *drand.Chain) ([]deriveCheck, error) {
	var out []deriveCheck
	for _, object := range entropyObjects(proof) {
		if object.name != SourceDrand {
			continue
		}
		c, err := drandCheck(object, chain)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// drandCheck is the check of one drand entropy object (see the file's
// doc).
func drandCheck(object layoutNode, chain *drand.Chain) (deriveCheck, error) {
	part := under(object.at, "payload", "signature")
	payload, _ := object.node["payload"].(map[string]any)
	round, isRound := intField(payload, "round")
	signature, isSignature := payload["signature"].(string)
	if !isRound || round < 1 || !isSignature {
		return deriveCheck{}, fmt.Errorf("the drand entropy object at %s has no round and signature in their classes", object.at.Encode())
	}
	n := uint64(round) // #nosec G115 -- round is at least 1, checked above
	inputs := []Pointer{under(object.at, "payload", "round"), part}
	what := fmt.Sprintf("the pinned key of drand %s, whose chain hash is %s", chain.Network, chain.ChainHash)
	c := newCheck(part, drandRow, inputs, signature, nil, "")
	c.chainHash = chain.ChainHash
	c.uncompared = true
	if refusal := chain.Verify(n, signature); refusal != nil {
		c.code = specdata.ReasonDrandSignatureInvalid
		c.step = refusal.Step
		c.message = fmt.Sprintf("The drand signature at %s does not verify for round %d under %s: step %d of DrandVerify refuses it, since %s.",
			part.Encode(), round, what, refusal.Step, refusal.Reason)
		return c, nil
	}
	instant, ok := chain.RoundTime(n)
	written, isTime := FormatTime(ClassTIME, instant)
	if !ok || !isTime {
		return deriveCheck{}, fmt.Errorf("the round time of drand %s round %d is no TIME", chain.Network, round)
	}
	c.candidate = &Candidate{Basis: drandSignedBasis, Class: ClassTIME, Instant: instant}
	c.message = fmt.Sprintf("The drand signature at %s verifies for round %d under %s, so drand's nodes signed it no earlier than its round time, %s.",
		part.Encode(), round, what, written)
	return c, nil
}

// drandCandidates are the candidates of the drand checks that passed, in
// the document order of their parts, which is their rows' order: each
// rests on the signature this run verified, and on no read.
func drandCandidates(checks []deriveCheck, chain *drand.Chain) []RowCandidate {
	ordered := append([]deriveCheck(nil), checks...)
	SortBy(ordered, func(c deriveCheck) Pointer { return c.part })
	var out []RowCandidate
	for _, c := range ordered {
		if c.code == "" && c.candidate != nil {
			out = append(out, RowCandidate{Step: deriveStep, Part: c.part.Encode(), Candidate: *c.candidate, Signer: chain.Network})
		}
	}
	return out
}

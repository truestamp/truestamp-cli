// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

// This file holds the drand entropy source's pins (SPEC.md sections 6.5
// and 9). The CLI checks drand entropy objects by the signature method of
// section 6.5 in every run: DERIVE verifies each drand signature under the
// key of the chain its drand entropy pin names (derive_drand.go), SOURCES
// makes no drand read and reports no row for a drand object, and a drand
// row of DERIVE that passes gives its round time as a candidate for the
// submitted-after edge, offline too (section 11.2, window.go). No drand
// relay is read, so no source, option or address of one exists.
//
// CONFIGURATION (section 10.2, step 0) loads the drand pins of every
// network of spec/drand-chains.json through the load checks of section
// 6.5 (internal/verifier/drand's Load), whichever network the run pins: a
// pin that fails one is configuration_error. The run keeps the chain of
// its drand entropy pin, [Config.Networks]' Drand, the only chain whose
// key DERIVE reads; nothing in the document names a chain, a key or a
// time.

package verifier

import (
	"fmt"
	"slices"

	"github.com/truestamp/truestamp-cli/internal/specdata"
	"github.com/truestamp/truestamp-cli/internal/verifier/drand"
)

// SourceDrand is the name of the drand entropy source (SPEC.md section
// 3.5).
const SourceDrand = "drand"

// drandPins gives the drand chain pins CONFIGURATION loads: specdata's
// transcription of spec/drand-chains.json in every build. The package's
// tests replace it, through export_test.go, with pins that fail a load
// check.
var drandPins = specdata.DrandChains

// loadDrandChain makes the load checks of SPEC.md section 6.5 on the drand
// pins of every network, in the order of their names, and gives the chain
// of network, the run's drand entropy pin; or configuration_error for the
// first pin that fails a check, or for a pin with no chain, which
// [Config.Validate] makes impossible.
func loadDrandChain(network string) (*drand.Chain, *Rejection) {
	pins := drandPins()
	names := make([]string, 0, len(pins))
	for name := range pins {
		names = append(names, name)
	}
	slices.Sort(names)
	var pinned *drand.Chain
	for _, name := range names {
		chain, err := drand.Load(name, pins[name])
		if err != nil {
			return nil, ConfigurationError(fmt.Sprintf("The drand chain pins fail their load checks (SPEC.md section 6.5): %v.", err))
		}
		if name == network {
			pinned = chain
		}
	}
	if pinned == nil {
		return nil, ConfigurationError(fmt.Sprintf("The drand entropy pin %q names no pinned drand chain.", network))
	}
	return pinned, nil
}

// readObjects are the entropy objects SOURCES gives a row: every one P
// carries but a drand object, which under the signature method DERIVE has
// checked and SOURCES neither reads nor reports (SPEC.md sections 6.5 and
// 10.2, step 11), in the layout's order.
func readObjects(proof map[string]any) []layoutNode {
	objects := entropyObjects(proof)
	return slices.DeleteFunc(objects, func(o layoutNode) bool { return o.name == SourceDrand })
}

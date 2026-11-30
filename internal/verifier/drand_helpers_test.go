// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package verifier

import (
	"testing"

	"github.com/truestamp/truestamp-cli/internal/specdata"
	"github.com/truestamp/truestamp-cli/internal/verifier/drand"
)

// vectorDrand is the drand chain the vectors' proofs carry rounds of,
// drand testnet (quicknet-t), loaded through the load checks of SPEC.md
// section 6.5: the chain a run under the test environment's default pins
// holds, which a test that builds its run by hand gives it.
var vectorDrand = func() *drand.Chain {
	chain, err := drand.Load("testnet", specdata.DrandChains()["testnet"])
	if err != nil {
		panic(err)
	}
	return chain
}()

// useDrandPins replaces the drand chain pins CONFIGURATION loads with pins
// until the test ends. A test that calls it must not run in parallel.
func useDrandPins(t *testing.T, pins map[string]specdata.DrandChain) {
	t.Helper()
	saved := drandPins
	drandPins = func() map[string]specdata.DrandChain { return pins }
	t.Cleanup(func() { drandPins = saved })
}

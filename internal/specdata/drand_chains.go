// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

// This file holds, as a compiled table, spec/drand-chains.json (SPEC.md
// sections 6.5 and 9): the drand chain of each drand network, which the
// verifier's drand entropy pin selects. It is transcribed from the file and
// held equal to it by TestAgreement_DrandChains. The load checks of SPEC.md
// section 6.5 ("Loading the pins") are internal/verifier/drand's, which
// CONFIGURATION makes on every network of this table (section 10.2, step
// 0). No document names a chain, a key or a time.

package specdata

import "maps"

// DrandChain is one network's chain of spec/drand-chains.json, each member
// the file's member of that name: BeaconID and Scheme as ASCII strings,
// GenesisTime and Period as integers, and ChainHash, GenesisSeed and
// PublicKey as the lowercase hex the file writes, of 32, 32 and 96 bytes.
type DrandChain struct {
	BeaconID    string
	ChainHash   string
	GenesisSeed string
	GenesisTime int64
	Period      int64
	PublicKey   string
	Scheme      string
}

// drandChains is spec/drand-chains.json, by network.
var drandChains = map[string]DrandChain{
	"mainnet": {
		BeaconID:    "quicknet",
		ChainHash:   "52db9ba70e0cc0f6eaf7803dd07447a1f5477735fd3f661792ba94600c84e971",
		GenesisSeed: "f477d5c89f21a17c863a7f937c6a6d15859414d2be09cd448d4279af331c5d3e",
		GenesisTime: 1692803367,
		Period:      3,
		PublicKey:   "83cf0f2896adee7eb8b5f01fcad3912212c437e0073e911fb90022d3e760183c8c4b450b6a0a6c3ac6a5776a2d1064510d1fec758c921cc22b0e17e63aaf4bcb5ed66304de9cf809bd274ca73bab4af5a6e9c76a4bc09e76eae8991ef5ece45a",
		Scheme:      "bls-unchained-g1-rfc9380",
	},
	"testnet": {
		BeaconID:    "quicknet-t",
		ChainHash:   "cc9c398442737cbd141526600919edd69f1d6f9b4adb67e4d912fbc64341a9a5",
		GenesisSeed: "40d49d910472d4adb1d67f65db8332f11b4284eecf05c05c5eacd5eef7d40e2d",
		GenesisTime: 1689232296,
		Period:      3,
		PublicKey:   "b15b65b46fb29104f6a4b5d1e11a8da6344463973d423661bb0804846a0ecd1ef93c25057f1c0baab2ac53e56c662b66072f6d84ee791a3382bfb055afab1e6a375538d8ffc451104ac971d2dc9b168e2d3246b0be2015969cbaac298f6502da",
		Scheme:      "bls-unchained-g1-rfc9380",
	},
}

// DrandChains returns the drand chain of each drand network, by network, as
// spec/drand-chains.json gives them. Each call returns a new map.
func DrandChains() map[string]DrandChain {
	return maps.Clone(drandChains)
}

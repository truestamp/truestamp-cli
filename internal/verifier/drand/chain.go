// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

// This file holds the load checks of SPEC.md section 6.5 ("Loading the
// pins"), which a verifier makes on the drand pins of each network in
// spec/drand-chains.json at CONFIGURATION (section 10.2, step 0), and the
// round time of a pinned chain (section 6.5, "The round time"):
//
//	| Check                                                                          | Refusal        |
//	|--------------------------------------------------------------------------------|----------------|
//	| scheme is bls-unchained-g1-rfc9380                                             | [CheckScheme]  |
//	| period is at least 1, and below 2^32, so uint32_be writes it                   | [CheckPeriod]  |
//	| chain_hash = SHA-256(uint32_be(period) || int64_be(genesis_time) || public_key || genesis_seed || beacon_id) | [CheckChainHash] |
//	| public_key decodes as a compressed point of G2 by steps 2 to 5 of DrandVerify  | [CheckPublicKey] |
//
// The hex members are lowercase hex of their lengths: chain_hash and
// genesis_seed 32 bytes, public_key 96. A pin that fails a check is
// configuration_error (section 10.2, step 0), which the caller gives.

package drand

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"

	"github.com/drand/kyber"

	"github.com/truestamp/truestamp-cli/internal/specdata"
)

// The load checks of a chain's pins, by what each checks (see the file's
// doc).
const (
	CheckScheme    = "scheme"
	CheckPeriod    = "period"
	CheckChainHash = "chain_hash"
	CheckPublicKey = "public_key"
)

// hashOctets is the size of a chain's hash and of its genesis seed.
const hashOctets = 32

// LoadFailure is a load check a network's pins failed: the network, the
// check, and why.
type LoadFailure struct {
	Network string
	Check   string
	Reason  string
}

func (f *LoadFailure) Error() string {
	return fmt.Sprintf("the drand %s chain's pins fail the %s check: %s", f.Network, f.Check, f.Reason)
}

// Chain is one drand network's chain, its pins loaded: the network, its
// hash as lowercase hex, its genesis time in Unix seconds and its period
// in seconds, and K_d, its public key decoded, which only [Chain.Verify]
// reads.
type Chain struct {
	Network     string
	ChainHash   string
	GenesisTime int64
	Period      int64
	key         kyber.Point
}

// Load makes the load checks of SPEC.md section 6.5 on pins, the chain of
// network in spec/drand-chains.json, and gives the chain, or the
// [*LoadFailure] of the first check that fails, in the file's order.
func Load(network string, pins specdata.DrandChain) (*Chain, error) {
	fail := func(check, reason string) (*Chain, error) {
		return nil, &LoadFailure{Network: network, Check: check, Reason: reason}
	}
	if pins.Scheme != Scheme {
		return fail(CheckScheme, fmt.Sprintf("the scheme %q is not %s", pins.Scheme, Scheme))
	}
	if pins.Period < 1 || pins.Period > math.MaxUint32 {
		return fail(CheckPeriod, fmt.Sprintf("the period %d is not from 1 to 2^32 - 1", pins.Period))
	}
	key, okKey := lowerHex(pins.PublicKey, keyOctets)
	seed, okSeed := lowerHex(pins.GenesisSeed, hashOctets)
	declared, okHash := lowerHex(pins.ChainHash, hashOctets)
	if !okKey || !okSeed || !okHash {
		return fail(CheckChainHash, "public_key, genesis_seed or chain_hash is not lowercase hex of its length")
	}
	if recomputed := chainHash(uint32(pins.Period), pins.GenesisTime, key, seed, pins.BeaconID); recomputed != [hashOctets]byte(declared) {
		return fail(CheckChainHash, fmt.Sprintf("the pins hash to %s, not to the chain_hash %s", hex.EncodeToString(recomputed[:]), pins.ChainHash))
	}
	point, refusal := decodeKey(key)
	if refusal != nil {
		return fail(CheckPublicKey, refusal.Reason)
	}
	return &Chain{Network: network, ChainHash: pins.ChainHash, GenesisTime: pins.GenesisTime, Period: pins.Period, key: point}, nil
}

// chainHash is a chain's hash as drand constructs it (SPEC.md section 6.5):
// SHA-256 of uint32_be(period) || int64_be(genesisTime) || the 96 bytes of
// key || the 32 bytes of seed || the ASCII bytes of beaconID.
func chainHash(period uint32, genesisTime int64, key, seed []byte, beaconID string) [hashOctets]byte {
	data := binary.BigEndian.AppendUint32(nil, period)
	data = binary.BigEndian.AppendUint64(data, uint64(genesisTime)) // #nosec G115 -- int64_be(n) is n's two's complement, as section 2.2 defines it
	data = append(data, key...)
	data = append(data, seed...)
	data = append(data, beaconID...)
	return sha256.Sum256(data)
}

// decodeKey decodes key, 96 bytes, as a compressed point of G2 by steps 2
// to 5 of DrandVerify over the twist (SPEC.md section 6.5, "Loading the
// pins"): the flags of its first byte, each of x_1 and x_0, written in that
// order, below p, the point on the twist, and in G2. Steps 2 and 3 are made
// here; the library's decoding makes the curve and the subgroup checks.
func decodeKey(key []byte) (kyber.Point, *Refusal) {
	half := keyOctets / 2
	if refusal := compressedX(key[0], key[1:half], 2); refusal != nil {
		return nil, refusal
	}
	if !belowP(key[half:]) {
		return nil, &Refusal{Step: 3, Reason: "x_0 is not below p"}
	}
	point := suite.G2().Point()
	if err := point.UnmarshalBinary(key); err != nil {
		return nil, &Refusal{Step: 4, Reason: "the key is not a point of G2: " + err.Error()}
	}
	if !inSubgroup(point) {
		return nil, &Refusal{Step: 5, Reason: "the key is not in G2"}
	}
	return point, nil
}

// lowerHex is the bytes text spells as lowercase hex, and whether it
// spells exactly octets of them that way.
func lowerHex(text string, octets int) ([]byte, bool) {
	data, err := hex.DecodeString(text)
	return data, err == nil && len(data) == octets && hex.EncodeToString(data) == text
}

// RoundTime is T(n) = genesis_time + (n - 1) x period, the round time of
// round n of the chain in Unix seconds (SPEC.md section 6.5, "The round
// time"), and whether it is one: n is at least 1, and the time, from a
// genesis time no earlier than the Unix epoch, fits an int64.
func (c *Chain) RoundTime(round uint64) (int64, bool) {
	if round < 1 || c.GenesisTime < 0 || round-1 > uint64(math.MaxInt64/c.Period) {
		return 0, false
	}
	offset := int64(round-1) * c.Period // #nosec G115 -- round - 1 is at most MaxInt64 / period, checked above
	if offset > math.MaxInt64-c.GenesisTime {
		return 0, false
	}
	return c.GenesisTime + offset, true
}

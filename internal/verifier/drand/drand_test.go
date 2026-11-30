// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package drand

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/truestamp/truestamp-cli/internal/specdata"
	"github.com/truestamp/truestamp-cli/internal/vectorcases"
)

// corpusCase is one case of vectors/corpus/drand.json (SPEC.md section
// 13.2): DrandVerify under the chain of network, and its verdict, with the
// first step that refuses a signature that fails.
type corpusCase struct {
	About     string `json:"about"`
	ID        string `json:"id"`
	Network   string `json:"network"`
	Round     uint64 `json:"round"`
	Signature string `json:"signature"`
	Step      int    `json:"step"`
	Verify    string `json:"verify"`
}

// corpus reads vectors/corpus/drand.json.
func corpus(t *testing.T) []corpusCase {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(vectorcases.Dir(), "corpus", "drand.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []corpusCase
	if err := json.Unmarshal(data, &cases, json.RejectUnknownMembers(true)); err != nil {
		t.Fatalf("drand.json: %v", err)
	}
	return cases
}

// pinned loads every chain of the compiled table, failing the test on a
// load check.
func pinned(t *testing.T) map[string]*Chain {
	t.Helper()
	out := map[string]*Chain{}
	for network, pins := range specdata.DrandChains() {
		chain, err := Load(network, pins)
		if err != nil {
			t.Fatalf("Load(%s): %v", network, err)
		}
		out[network] = chain
	}
	return out
}

// Every case of vectors/corpus/drand.json: each real round of both chains
// passes, and each refusal fails at the step the case names, the first that
// refuses it. The corpus holds every refusal SPEC.md section 13.3 lists: a
// flipped bit, the next and the previous round, another round's signature,
// a round of the other chain, the identity, the compression flag cleared,
// the infinity flag beside a nonzero x, x + p, an x with no square root,
// the sign flag inverted and the order-3 torsion forgery.
func TestVerify_TheCorpus(t *testing.T) {
	chains := pinned(t)
	cases := corpus(t)
	steps := map[int]int{}
	passes := map[string]int{}
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			chain, ok := chains[c.Network]
			if !ok {
				t.Fatalf("no pinned chain %q", c.Network)
			}
			refusal := chain.Verify(c.Round, c.Signature)
			switch c.Verify {
			case "pass":
				if refusal != nil {
					t.Fatalf("%s: %v, want a pass", c.About, refusal)
				}
				passes[c.Network]++
			case "fail":
				if refusal == nil || refusal.Step != c.Step {
					t.Fatalf("%s: %v, want a refusal at step %d", c.About, refusal, c.Step)
				}
				steps[c.Step]++
			default:
				t.Fatalf("verify %q is neither pass nor fail", c.Verify)
			}
		})
	}
	if passes["mainnet"] == 0 || passes["testnet"] == 0 {
		t.Errorf("real rounds that pass, by chain: %v, want some of each", passes)
	}
	if got := slices.Sorted(maps.Keys(steps)); !slices.Equal(got, []int{2, 3, 4, 5, 7}) {
		t.Errorf("the corpus refuses at steps %v, want each of 2, 3, 4, 5 and 7", got)
	}
}

// A signature that is not 96 lowercase hex digits is refused at step 1,
// which SHAPE's DRANDSIG makes impossible in a run; and round 0, which the
// schema refuses, has no signature, so a real signature fails under it.
func TestVerify_StepOneAndRoundZero(t *testing.T) {
	chain := pinned(t)["testnet"]
	real := realSignature(t, "testnet")
	for name, signature := range map[string]string{
		"a capital":           capitalFirstLetter(real.Signature),
		"95 digits":           real.Signature[:95],
		"97 digits":           real.Signature + "0",
		"not hex":             "zz" + real.Signature[2:],
		"an uncompressed G1":  strings.Repeat(real.Signature, 2),
		"the empty signature": "",
	} {
		if refusal := chain.Verify(real.Round, signature); refusal == nil || refusal.Step != 1 {
			t.Errorf("%s: %v, want a refusal at step 1", name, refusal)
		}
	}
	if refusal := chain.Verify(0, real.Signature); refusal == nil || refusal.Step != 7 {
		t.Errorf("round 0: %v, want a refusal at step 7", refusal)
	}
	if refusal := chain.Verify(real.Round, real.Signature); refusal != nil {
		t.Fatalf("the real round: %v, want a pass", refusal)
	}
	if !strings.Contains((&Refusal{Step: 3, Reason: "x is not below p"}).Error(), "step 3 of DrandVerify") {
		t.Error("a Refusal's error does not name its step")
	}
}

// capitalFirstLetter is text with its first of a to f in uppercase.
func capitalFirstLetter(text string) string {
	i := strings.IndexAny(text, "abcdef")
	return text[:i] + strings.ToUpper(text[i:i+1]) + text[i+1:]
}

// realSignature is a real round of network from the corpus.
func realSignature(t *testing.T, network string) corpusCase {
	t.Helper()
	for _, c := range corpus(t) {
		if c.Network == network && c.Verify == "pass" {
			return c
		}
	}
	t.Fatalf("the corpus has no real round of %s", network)
	return corpusCase{}
}

// The library reads the identity's one encoding, c0 and 47 zero bytes, as
// the identity, so DrandVerify's step 2 is this package's own: without it,
// the identity would reach the pairing. Mutant killed: Verify without the
// infinity flag's check (the identity is then refused at a later step, or
// not at all).
func TestVerify_TheIdentityIsRefusedHereNotByTheLibrary(t *testing.T) {
	identity := append([]byte{compressionFlag | infinityFlag}, make([]byte, signatureOctets-1)...)
	point := suite.G1().Point()
	if err := point.UnmarshalBinary(identity); err != nil {
		t.Fatalf("the library refuses the identity itself (%v): this package's step 2 is then a second check, so say so in its doc", err)
	}
	if !point.Equal(suite.G1().Point().Null()) {
		t.Fatal("the library reads c0 and 47 zero bytes as a point other than the identity")
	}
	refusal := pinned(t)["testnet"].Verify(1, hex.EncodeToString(identity))
	if refusal == nil || refusal.Step != 2 {
		t.Fatalf("the identity: %v, want a refusal at step 2", refusal)
	}
}

// The message of a round is SHA-256 of its 8 big-endian bytes, with no
// prefix (SPEC.md section 6.5, step 6).
func TestRoundMessage(t *testing.T) {
	for _, round := range []uint64{1, 1000, 33718272, 1<<53 - 1} {
		var be [8]byte
		binary.BigEndian.PutUint64(be[:], round)
		if got, want := roundMessage(round), sha256.Sum256(be[:]); got != want {
			t.Errorf("roundMessage(%d) = %x, want %x", round, got, want)
		}
	}
	if got := hex.EncodeToString(func() []byte { m := roundMessage(1); return m[:] }()); got != "cd2662154e6d76b2b2b92e70c0cac3ccf534f9b74eb5b89819ec509083d00a50" {
		t.Errorf("roundMessage(1) = %s, want SHA-256 of 0000000000000001", got)
	}
}

// The round times SPEC.md section 6.5 defines, T(n) = genesis_time + (n -
// 1) x period, for the rounds of the vectors: testnet round 33718272 is
// observation D0's, at 2026-09-26T01:45:09Z, and round 1 is the genesis
// time itself.
func TestRoundTime(t *testing.T) {
	chains := pinned(t)
	for _, c := range []struct {
		network string
		round   uint64
		want    string
	}{
		{"testnet", 1, "2023-07-13T07:11:36Z"},
		{"testnet", 33718272, "2026-09-26T01:45:09Z"},
		{"testnet", 33718389, "2026-09-26T01:51:00Z"},
		{"mainnet", 1, "2023-08-23T15:09:27Z"},
	} {
		got, ok := chains[c.network].RoundTime(c.round)
		if !ok || time.Unix(got, 0).UTC().Format(time.RFC3339) != c.want {
			t.Errorf("RoundTime(%s, %d) = %d, %v, want %s", c.network, c.round, got, ok, c.want)
		}
	}
	chain := chains["mainnet"]
	if _, ok := chain.RoundTime(0); ok {
		t.Error("RoundTime(0) is a time, want none: round 0 has no signature")
	}
	if got, ok := chain.RoundTime(1<<53 - 1); !ok || got != chain.GenesisTime+(1<<53-2)*chain.Period {
		t.Errorf("RoundTime(MAX_INTEGER) = %d, %v", got, ok)
	}
	if _, ok := chain.RoundTime(1 << 63); ok {
		t.Error("RoundTime(2^63) is a time, want none: it does not fit an int64")
	}
	late := *chain
	late.GenesisTime = 1<<63 - 10
	if _, ok := late.RoundTime(5); ok {
		t.Error("a round time past the int64 range is a time")
	}
}

// The load checks of SPEC.md section 6.5, on the compiled copy of
// spec/drand-chains.json: every network's pins pass them, and a pin
// mistyped fails the check that catches it, the first of the file's order.
// This is the test of its own that section asks of the compiled copy.
func TestLoad_TheCompiledPinsPassAndEachMistypedPinFails(t *testing.T) {
	chains := pinned(t)
	if got := slices.Sorted(maps.Keys(chains)); !slices.Equal(got, []string{"mainnet", "testnet"}) {
		t.Fatalf("the pinned chains are %q, want mainnet and testnet", got)
	}
	for network, chain := range chains {
		pins := specdata.DrandChains()[network]
		if chain.Network != network || chain.ChainHash != pins.ChainHash || chain.GenesisTime != pins.GenesisTime || chain.Period != pins.Period {
			t.Errorf("Load(%s) = %+v, want the pins' values", network, chain)
		}
	}

	flip := func(hexText string, at int) string {
		b, _ := hex.DecodeString(hexText)
		b[at] ^= 1
		return hex.EncodeToString(b)
	}
	base := specdata.DrandChains()["testnet"]
	for name, c := range map[string]struct {
		edit  func(*specdata.DrandChain)
		check string
	}{
		"another scheme":            {func(p *specdata.DrandChain) { p.Scheme = "pedersen-bls-chained" }, CheckScheme},
		"a period of 0":             {func(p *specdata.DrandChain) { p.Period = 0 }, CheckPeriod},
		"a period of 2^32":          {func(p *specdata.DrandChain) { p.Period = 1 << 32 }, CheckPeriod},
		"a period of 30":            {func(p *specdata.DrandChain) { p.Period = 30 }, CheckChainHash},
		"a genesis time one later":  {func(p *specdata.DrandChain) { p.GenesisTime++ }, CheckChainHash},
		"another genesis seed":      {func(p *specdata.DrandChain) { p.GenesisSeed = flip(p.GenesisSeed, 0) }, CheckChainHash},
		"another beacon id":         {func(p *specdata.DrandChain) { p.BeaconID = "quicknet" }, CheckChainHash},
		"the default beacon id":     {func(p *specdata.DrandChain) { p.BeaconID = "default" }, CheckChainHash},
		"a chain hash one bit off":  {func(p *specdata.DrandChain) { p.ChainHash = flip(p.ChainHash, 31) }, CheckChainHash},
		"an uppercase chain hash":   {func(p *specdata.DrandChain) { p.ChainHash = strings.ToUpper(p.ChainHash) }, CheckChainHash},
		"a key one byte short":      {func(p *specdata.DrandChain) { p.PublicKey = p.PublicKey[:190] }, CheckChainHash},
		"mainnet's key":             {func(p *specdata.DrandChain) { p.PublicKey = specdata.DrandChains()["mainnet"].PublicKey }, CheckChainHash},
		"a seed that is not hex":    {func(p *specdata.DrandChain) { p.GenesisSeed = "zz" + p.GenesisSeed[2:] }, CheckChainHash},
		"a key one bit off, hashed": {func(p *specdata.DrandChain) { p.PublicKey = flip(p.PublicKey, 95) }, CheckChainHash},
	} {
		pins := base
		c.edit(&pins)
		_, err := Load("testnet", pins)
		var failure *LoadFailure
		if !errors.As(err, &failure) || failure.Check != c.check || failure.Network != "testnet" {
			t.Errorf("%s: %v, want the %s check to fail", name, err, c.check)
		}
		if err != nil && !strings.Contains(err.Error(), "drand testnet") {
			t.Errorf("%s: the error %q does not name the network", name, err)
		}
	}
}

// A key that hashes to its chain_hash but is no point of G2 fails the
// public_key check: each of steps 2 to 5 over the twist refuses its own
// spelling of a key. Each pin is made consistent first, its chain_hash
// recomputed, so only the key's decoding can refuse it.
func TestLoad_AKeyThatIsNoPointOfG2Fails(t *testing.T) {
	base := specdata.DrandChains()["testnet"]
	key, _ := hex.DecodeString(base.PublicKey)
	seed, _ := hex.DecodeString(base.GenesisSeed)
	rehash := func(k []byte) specdata.DrandChain {
		pins := base
		pins.PublicKey = hex.EncodeToString(k)
		sum := chainHash(uint32(pins.Period), pins.GenesisTime, k, seed, pins.BeaconID)
		pins.ChainHash = hex.EncodeToString(sum[:])
		return pins
	}
	edited := func(edit func([]byte)) []byte {
		k := slices.Clone(key)
		edit(k)
		return k
	}
	pNear := p.Bytes() // 48 bytes: the top byte 0x1a fits under the flags
	for name, c := range map[string]struct {
		key  []byte
		step int
	}{
		"the compression flag cleared": {edited(func(k []byte) { k[0] &^= compressionFlag }), 2},
		"the infinity flag set":        {edited(func(k []byte) { k[0] |= infinityFlag }), 2},
		"the identity": {func() []byte {
			k := make([]byte, keyOctets)
			k[0] = compressionFlag | infinityFlag
			return k
		}(), 2},
		"x_1 = p":         {edited(func(k []byte) { k[0] = compressionFlag | (k[0] & signFlag) | pNear[0]; copy(k[1:48], pNear[1:]) }), 3},
		"x_0 = p":         {edited(func(k []byte) { copy(k[48:], pNear) }), 3},
		"x_0 one bit off": {edited(func(k []byte) { k[95] ^= 1 }), 0},
	} {
		_, err := Load("testnet", rehash(c.key))
		var failure *LoadFailure
		if !errors.As(err, &failure) || failure.Check != CheckPublicKey {
			t.Errorf("%s: %v, want the public_key check to fail", name, err)
			continue
		}
		if c.step != 0 {
			point, refusal := decodeKey(c.key)
			if point != nil || refusal == nil || refusal.Step != c.step {
				t.Errorf("%s: decodeKey = %v, %v, want a refusal at step %d", name, point, refusal, c.step)
			}
		}
	}
	if _, err := Load("testnet", rehash(key)); err != nil {
		t.Fatalf("the real key, rehashed: %v", err)
	}
}

// Under the key of the pin, never of the object's own network: a real
// round of mainnet fails under testnet's key at step 7, and passes under
// mainnet's.
func TestVerify_TheKeyIsThePins(t *testing.T) {
	chains := pinned(t)
	round := realSignature(t, "mainnet")
	if refusal := chains["mainnet"].Verify(round.Round, round.Signature); refusal != nil {
		t.Fatalf("mainnet's round under mainnet's key: %v", refusal)
	}
	if refusal := chains["testnet"].Verify(round.Round, round.Signature); refusal == nil || refusal.Step != 7 {
		t.Fatalf("mainnet's round under testnet's key: %v, want a refusal at step 7", refusal)
	}
}

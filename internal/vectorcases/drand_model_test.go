// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

// An independent model of DERIVE's drand signatures (SPEC.md section
// 10.2, step 9 (f)), under the signature method of section 6.5, for the
// runner's model of DERIVE (derive_model_test.go). It shares no code with
// internal/verifier, internal/verifier/drand or drand's own library: it
// reads each chain's pins from spec/drand-chains.json with
// encoding/json/v2, makes steps 2 to 4 of DrandVerify with math/big from
// p as SPEC.md section 6.5 writes it, and checks step 5 and the pairing
// of steps 6 and 7 with Cloudflare's BLS12-381 (github.com/cloudflare/circl),
// a second implementation of the curve, whose BLS scheme with keys on G2
// and signatures on G1 hashes to G1 under the domain separation tag
// BLS_SIG_BLS12381G1_XMD:SHA-256_SSWU_RO_NUL_, so a defect in the
// verifier's decoding or its library cannot hide in the values it is
// compared with.

package vectorcases_test

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json/v2"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/cloudflare/circl/ecc/bls12381"
	"github.com/cloudflare/circl/sign/bls"

	"github.com/truestamp/truestamp-cli/internal/strictjson"
	"github.com/truestamp/truestamp-cli/internal/vectorcases"
)

// modelDrandChain is one network's chain of spec/drand-chains.json, as the
// model reads it.
type modelDrandChain struct {
	BeaconID    string `json:"beacon_id"`
	ChainHash   string `json:"chain_hash"`
	GenesisSeed string `json:"genesis_seed"`
	GenesisTime int64  `json:"genesis_time"`
	Period      int64  `json:"period"`
	PublicKey   string `json:"public_key"`
	Scheme      string `json:"scheme"`
}

// modelDrandChains are the chains of spec/drand-chains.json, by network.
var modelDrandChains = sync.OnceValues(func() (map[string]modelDrandChain, error) {
	data, err := os.ReadFile(filepath.Join(vectorcases.Dir(), "..", "spec", "drand-chains.json"))
	if err != nil {
		return nil, err
	}
	var chains map[string]modelDrandChain
	err = json.Unmarshal(data, &chains, json.RejectUnknownMembers(true))
	return chains, err
})

// modelP is p of BLS12-381, as SPEC.md section 6.5 writes it.
var modelP, _ = new(big.Int).SetString("1a0111ea397fe69a4b1ba7b6434bacd764774b84f38512bf6730d2a0f6b0f6241eabfffeb153ffffb9feffffffffaaab", 16)

// modelDrandVerify is DrandVerify(K_d, n, s) of SPEC.md section 6.5 under
// the chain of network: 0 when the signature passes, and otherwise the
// first step that refuses it.
func modelDrandVerify(t *testing.T, network string, round uint64, signature string) int {
	t.Helper()
	chains, err := modelDrandChains()
	if err != nil {
		t.Fatal(err)
	}
	chain, ok := chains[network]
	if !ok {
		t.Fatalf("spec/drand-chains.json has no chain %q", network)
	}
	s, err := hex.DecodeString(signature)
	if err != nil || len(s) != 48 {
		return 1
	}
	compressed, infinity := s[0]>>7&1 == 1, s[0]>>6&1 == 1
	if !compressed || infinity {
		return 2
	}
	x := new(big.Int).SetBytes(append([]byte{s[0] & 0x1f}, s[1:]...))
	if x.Cmp(modelP) >= 0 {
		return 3
	}
	rhs := new(big.Int).Exp(x, big.NewInt(3), modelP)
	rhs.Add(rhs, big.NewInt(4)).Mod(rhs, modelP)
	euler := new(big.Int).Exp(rhs, new(big.Int).Rsh(new(big.Int).Sub(modelP, big.NewInt(1)), 1), modelP)
	if euler.Cmp(big.NewInt(1)) != 0 && rhs.Sign() != 0 {
		return 4
	}
	var point bls12381.G1
	if err := point.SetBytes(s); err != nil || !point.IsOnG1() {
		return 5
	}
	key, err := hex.DecodeString(chain.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	var public bls.PublicKey[bls.KeyG2SigG1]
	if err := public.UnmarshalBinary(key); err != nil || !public.Validate() {
		t.Fatalf("the %s key does not decode as a point of G2: %v", network, err)
	}
	message := sha256.Sum256(binary.BigEndian.AppendUint64(nil, round))
	if round == 0 || !bls.Verify(&public, message[:], s) {
		return 7
	}
	return 0
}

// modelDrand is the model's check of (f) for each drand entropy object P
// carries, under network, the case's drand entropy pin, whatever the
// object's network: at E/payload/signature, under the constructions row
// drand, untraced, with the chain's hash among its values, and when it
// passes its candidate, the basis drand_round_signed at the round time
// genesis_time + (round - 1) x period, or when it fails
// drand_signature_invalid with the declared signature and the step that
// refused it.
func modelDrand(t *testing.T, proof map[string]any, network string) []modelCheck {
	t.Helper()
	chains, err := modelDrandChains()
	if err != nil {
		t.Fatal(err)
	}
	var out []modelCheck
	for _, e := range modelEntropyObjects(proof) {
		if e.source != "drand" {
			continue
		}
		part := e.at + "/payload/signature"
		signature, _ := get(proof, part).(string)
		round, _ := get(proof, e.at+"/payload/round").(strictjson.Number)
		m := modelCheck{
			part: part, construction: "drand", inputs: sortedPointers(e.at+"/payload/round", part),
			declared: signature, status: "pass", uncompared: true, chainHash: chains[network].ChainHash,
		}
		if step := modelDrandVerify(t, network, uint64(round), signature); step != 0 {
			m.status, m.code, m.step = "fail", "drand_signature_invalid", step
		} else {
			chain := chains[network]
			instant := time.Unix(chain.GenesisTime+(int64(round)-1)*chain.Period, 0).UTC().Format(time.RFC3339)
			m.candidate = map[string]any{"basis": "drand_round_signed", "instant": instant}
		}
		out = append(out, m)
	}
	return out
}

// The model's DrandVerify on every case of vectors/corpus/drand.json:
// each real round passes and each refusal fails at the step its case
// names, so the model is a second, independent oracle of the corpus.
func TestModelDrand_TheCorpus(t *testing.T) {
	data, err := os.ReadFile(vectorcases.Path("corpus/drand.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		ID        string `json:"id"`
		Network   string `json:"network"`
		Round     uint64 `json:"round"`
		Signature string `json:"signature"`
		Step      int    `json:"step"`
		Verify    string `json:"verify"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 22 {
		t.Fatalf("%d corpus cases, want 22", len(cases))
	}
	for _, c := range cases {
		want := c.Step
		if c.Verify == "pass" {
			want = 0
		}
		if got := modelDrandVerify(t, c.Network, c.Round, c.Signature); got != want {
			t.Errorf("%s: the model refuses at step %d, want %d", c.ID, got, want)
		}
	}
}

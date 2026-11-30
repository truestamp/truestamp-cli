// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

// Package drand is the signature method of SPEC.md section 6.5 (drand
// signatures): the load checks of the drand chain pins and DrandVerify, the
// check DERIVE makes of a drand entropy object's signature (section 10.2,
// step 9 (f)), and the round time of section 6.5, a drand round's candidate
// for the submitted-after edge (section 11.2). It reads no relay: the
// verifier uses the signature method in every run, so it makes no drand
// read (section 6.5, "Two methods").
//
// The curve arithmetic is drand's own Go library, the one drand verifies
// its beacons of the scheme bls-unchained-g1-rfc9380 with:
// github.com/drand/kyber-bls12381's BLS12-381 suite under the domain
// separation tag BLS_SIG_BLS12381G1_XMD:SHA-256_SSWU_RO_NUL_, and
// github.com/drand/kyber/sign/tbls's scheme on G1, whose VerifyRecovered
// is drand's VerifyBeacon. The suite's points are those of
// github.com/kilic/bls12-381, which decodes a compressed point as the
// appendix C of draft-irtf-cfrg-pairing-friendly-curves-11 does, with a
// coordinate refused unless it is below p, and refuses a point outside the
// subgroup of order r. It reads the identity's one encoding as the
// identity, which DrandVerify refuses; so the steps that decide whether a
// signature is canonical, 2 to 4, are made here first, with math/big, and
// the library's decoding then makes step 5 and its verification steps 6
// and 7:
//
//	| Step of DrandVerify                                                  | Made by                            |
//	|----------------------------------------------------------------------|------------------------------------|
//	| 1. s is 48 bytes that matched DRANDSIG                               | [Chain.Verify], from the hex        |
//	| 2. the compression flag is 1 and the infinity flag 0                 | [Chain.Verify]                      |
//	| 3. x, s with its three flags cleared, is below p                     | [Chain.Verify], math/big            |
//	| 4. x^3 + 4 is a square mod p                                         | [Chain.Verify], math/big            |
//	| 5. S, the point of x and the sign flag, is in G1                     | kyber-bls12381's decoding           |
//	| 6. H = hash_to_curve(SHA-256(uint64_be(round))) under the G1 DST     | tbls's VerifyRecovered              |
//	| 7. e(S, g2) = e(H, K_d)                                              | tbls's VerifyRecovered              |
//
// The message of step 6, SHA-256(uint64_be(round)) with no prefix, and a
// chain's hash, which [Load] recomputes, are the two hashes this package
// makes; SPEC.md section 4.1 puts both outside the registry, among the
// hashes an outside protocol fixes.
package drand

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/big"

	"github.com/drand/kyber"
	bls "github.com/drand/kyber-bls12381"
	"github.com/drand/kyber/pairing"
	"github.com/drand/kyber/sign/tbls"
)

// Scheme is the one scheme a pinned chain may have (SPEC.md section 6.5).
const Scheme = "bls-unchained-g1-rfc9380"

// The domain separation tags of the scheme's suite: G1's is the hash to G1
// of step 6 (RFC 9380 section 8.8.1, with the ciphersuite of
// draft-irtf-cfrg-bls-signature-05); G2's, the suite's other tag, which no
// check here uses, is the one drand gives it.
const (
	dstG1 = "BLS_SIG_BLS12381G1_XMD:SHA-256_SSWU_RO_NUL_"
	dstG2 = "BLS_SIG_BLS12381G2_XMD:SHA-256_SSWU_RO_NUL_"
)

// The sizes of a compressed point of G1, a signature, and of G2, a key.
const (
	signatureOctets = 48
	keyOctets       = 96
)

// The flags of a compressed point's first byte, its three most significant
// bits (SPEC.md section 6.5, step 2).
const (
	compressionFlag = 1 << 7
	infinityFlag    = 1 << 6
	signFlag        = 1 << 5
)

// p is the field prime of BLS12-381 (draft-irtf-cfrg-pairing-friendly-curves-11
// section 4.2.1), as SPEC.md section 6.5 writes it.
var p = func() *big.Int {
	n, ok := new(big.Int).SetString("1a0111ea397fe69a4b1ba7b6434bacd764774b84f38512bf6730d2a0f6b0f6241eabfffeb153ffffb9feffffffffaaab", 16)
	if !ok {
		panic("drand: p does not parse")
	}
	return n
}()

// suite is the BLS12-381 suite of the scheme, and scheme its signatures on
// G1 under keys on G2, as drand's own scheme bls-unchained-g1-rfc9380
// builds them.
var (
	suite  pairing.Suite = bls.NewBLS12381SuiteWithDST([]byte(dstG1), []byte(dstG2))
	scheme               = tbls.NewThresholdSchemeOnG1(suite)
)

// Refusal is the step of DrandVerify (SPEC.md section 6.5) that refused a
// signature, 1 to 5 or 7 (step 6 cannot refuse), and what that step found.
type Refusal struct {
	Step   int
	Reason string
}

func (r *Refusal) Error() string { return fmt.Sprintf("step %d of DrandVerify: %s", r.Step, r.Reason) }

// Verify is DrandVerify(K_d, n, s) of SPEC.md section 6.5, with K_d the
// chain's key, n round and s the 48 bytes signature spells as lowercase
// hex: nil when the signature passes, and otherwise the [Refusal] of the
// first step that fails. It reads nothing but its arguments and the
// chain's pinned key, so the object's own network never selects the key.
// The schema keeps round from 1 to MAX_INTEGER (section 3.5), inside
// drand's range; round 0, drand's genesis, has no signature, so no
// signature passes under it.
func (c *Chain) Verify(round uint64, signature string) *Refusal {
	s, err := hex.DecodeString(signature)
	if err != nil || len(s) != signatureOctets || hex.EncodeToString(s) != signature {
		return &Refusal{Step: 1, Reason: "the signature is not 96 lowercase hex digits"}
	}
	if refusal := compressedX(s[0], s[1:], 2); refusal != nil {
		return refusal
	}
	x := xOf(s)
	rhs := new(big.Int).Exp(x, big.NewInt(3), p)
	rhs.Add(rhs, big.NewInt(4)).Mod(rhs, p)
	if new(big.Int).ModSqrt(rhs, p) == nil {
		return &Refusal{Step: 4, Reason: "x^3 + 4 is not a square mod p, so x is no point's"}
	}
	point := suite.G1().Point()
	if err := point.UnmarshalBinary(s); err != nil {
		return &Refusal{Step: 5, Reason: "the point is not in G1: " + err.Error()}
	}
	if !inSubgroup(point) {
		return &Refusal{Step: 5, Reason: "the point is not in G1"}
	}
	if round == 0 {
		return &Refusal{Step: 7, Reason: "round 0, drand's genesis, has no signature"}
	}
	message := roundMessage(round)
	if err := scheme.VerifyRecovered(c.key, message[:], s); err != nil {
		return &Refusal{Step: 7, Reason: "e(S, g2) differs from e(H, K_d): " + err.Error()}
	}
	return nil
}

// compressedX makes steps 2 and 3 of DrandVerify over a compressed point
// whose first byte is first and whose other bytes of its first coordinate
// are rest: the compression flag set and the infinity flag clear, else a
// refusal at step flagStep, and the coordinate, its three flags cleared,
// below p, else one at flagStep + 1. A key of G2 makes the same checks of
// its first coordinate, x_1 (section 6.5, "Loading the pins").
func compressedX(first byte, rest []byte, flagStep int) *Refusal {
	switch {
	case first&compressionFlag == 0:
		return &Refusal{Step: flagStep, Reason: "the compression flag is not set"}
	case first&infinityFlag != 0:
		return &Refusal{Step: flagStep, Reason: "the infinity flag is set, and the identity is never accepted"}
	}
	if !belowP(cleared(first, rest)) {
		return &Refusal{Step: flagStep + 1, Reason: "x is not below p"}
	}
	return nil
}

// cleared is the coordinate whose first byte is first, with its three
// flags cleared, and whose other bytes are rest.
func cleared(first byte, rest []byte) []byte {
	return append([]byte{first &^ (compressionFlag | infinityFlag | signFlag)}, rest...)
}

// belowP reports whether the integer coordinate spells, big-endian, is
// below p.
func belowP(coordinate []byte) bool {
	return new(big.Int).SetBytes(coordinate).Cmp(p) < 0
}

// xOf is x, the integer the 48 bytes s spell, big-endian, with its three
// flags cleared.
func xOf(s []byte) *big.Int {
	return new(big.Int).SetBytes(cleared(s[0], s[1:]))
}

// inSubgroup reports whether point, a point of G1 or G2 of the suite, is in
// the subgroup of order r, as the suite's own check says. The decoding has
// made that check already; this one keeps it explicit.
func inSubgroup(point kyber.Point) bool {
	checked, ok := point.(interface{ IsInCorrectGroup() bool })
	return ok && checked.IsInCorrectGroup()
}

// roundMessage is m = SHA-256(uint64_be(round)), the 32 bytes drand signs
// for a round of an unchained chain (SPEC.md section 6.5, step 6).
func roundMessage(round uint64) [hashOctets]byte {
	return sha256.Sum256(binary.BigEndian.AppendUint64(nil, round))
}

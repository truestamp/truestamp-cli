// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/truestamp/truestamp-cli/internal/strictjson"
	"github.com/truestamp/truestamp-cli/internal/vectorcases"
)

// genesisText is the digest of the genesis constructions text, the earlier
// text SPEC.md section 7.3 names, under which Truestamp issued every proof
// before drand became an entropy source. drandText is the digest of the
// drand text, the earlier text Truestamp issued proofs under from when drand
// became an entropy source until the current text replaced it. currentText
// is the digest of the current text, which the sound vectors carry.
const (
	genesisText = "c0d70826d7501d5089184d1947bad3dcc33c3172269d425f16fc0025ed07df49"
	drandText   = "cc0cc252b89ae7bceb9c8a69b42544b828e4f0171ffe2868641d1e0e09bef377"
	currentText = "032062aec02be55f4fdf00a6fe9d07c4dbef8dcf472f13981220f85549b159f5"
)

// underGenesisText is the sound proof vectors/positive/<name> carrying
// constructions instead of the current text, signed again by VECTOR_KEY,
// written with JCS to a file of the test's; it gives the file's path.
func underGenesisText(t *testing.T, name string, constructions any) string {
	t.Helper()
	raw, err := os.ReadFile(vectorcases.Path("positive/" + name))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := strictjson.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	document := parsed.(map[string]any)
	proof := object(t, document, "proof")
	proof["constructions"] = constructions
	proofHash, err := hex.DecodeString(recordHash(t, 0x50, proof))
	if err != nil {
		t.Fatal(err)
	}
	object(t, document, "signature")["value"] = base64.RawURLEncoding.EncodeToString(ed25519.Sign(ed25519.NewKeyFromSeed(vectorSeed[:]), proofHash))
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, mustEncode(t, document), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A proof Truestamp issued under the genesis text, which carries it in full
// or names it by reference, verifies as the same proof under the current
// text does (SPEC.md sections 7.2 and 7.3): CONSTRUCTIONS_ACCEPTED holds
// every text ever issued, and a text is never removed from it. This is the
// regression of v0.20.0, whose accepted set held the current text alone, so
// that `truestamp verify --offline --environment test --keyring
// vectors/keyring.test.json` failed every such proof construction_mismatch
// at SHAPE. Each run, of the proof built here from the sound
// item-genesis-witness vector and of the spec's own
// sameness-{text,reference}_c0d70826-item-genesis-witness vectors, and of
// the drand text's sameness-{text,reference}_cc0cc252-item-genesis-witness
// vectors, is
// supplied-keyring, exit 6, with no failing row, and its rows are the
// sound proof's but for the digest SHAPE names in full mode.
func TestVerify_AProofUnderTheGenesisTextVerifies(t *testing.T) {
	const name = "item-genesis-witness.proof.json"
	textPath := filepath.Join(vectorcases.Dir(), "..", "spec", "constructions", genesisText+".json")
	data, err := os.ReadFile(textPath)
	if err != nil {
		t.Fatal(err)
	}
	text, err := strictjson.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(mustEncode(t, text)); hex.EncodeToString(sum[:]) != genesisText {
		t.Fatalf("%s is not the genesis text's JCS", textPath)
	}
	reference := "https://www.truestamp.com/.well-known/constructions-" + genesisText + ".json"

	stdout, stderr, code := verifyCLI(t, binaryPath, nil, nil, append([]string{vectorcases.Path("positive/" + name)}, append(underTest(), "--json")...)...)
	if code != 6 {
		t.Fatalf("the sound proof: exit %d, want 6\n%s\n%s", code, stdout, stderr)
	}
	sound := parseReport(t, stdout)

	for _, c := range []struct {
		name, path, mode, digest string
	}{
		{"in full, rebuilt", underGenesisText(t, name, text), "full", genesisText},
		{"by reference, rebuilt", underGenesisText(t, name, reference), "reference", ""},
		{"in full, the vector", vectorcases.Path("negative/sameness-text_c0d70826-" + name), "full", genesisText},
		{"by reference, the vector", vectorcases.Path("negative/sameness-reference_c0d70826-" + name), "reference", ""},
		{"the drand text in full, the vector", vectorcases.Path("negative/sameness-text_cc0cc252-" + name), "full", drandText},
		{"the drand text by reference, the vector", vectorcases.Path("negative/sameness-reference_cc0cc252-" + name), "reference", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			stdout, stderr, code := verifyCLI(t, binaryPath, nil, nil, append([]string{c.path}, append(underTest(), "--json")...)...)
			if code != 6 {
				t.Fatalf("exit %d, want 6 (supplied-keyring)\n%s\n%s", code, stdout, stderr)
			}
			report := parseReport(t, stdout)
			if report.Label != "supplied-keyring" || report.Code != nil {
				t.Fatalf("label %q, code %v, want supplied-keyring and no code", report.Label, report.Code)
			}
			if len(report.Rows) != len(sound.Rows) {
				t.Fatalf("%d rows, the sound proof's %d", len(report.Rows), len(sound.Rows))
			}
			for i, row := range report.Rows {
				if row.Status == "fail" {
					t.Errorf("row %d fails: %s", i, row)
				}
				if row.String() != sound.Rows[i].String() {
					t.Errorf("row %d is %s, the sound proof's %s", i, row, sound.Rows[i])
				}
				if row.Step != "SHAPE" {
					continue
				}
				want := map[string]any{"constructions": c.mode}
				if c.digest != "" {
					want["constructions_digest"] = c.digest
				}
				if !reflect.DeepEqual(row.Values, want) {
					t.Errorf("SHAPE values %v, want %v", row.Values, want)
				}
				if got := sound.Rows[i].Values["constructions_digest"]; got != currentText {
					t.Errorf("the sound proof's SHAPE digest %v, want the current text's", got)
				}
			}
		})
	}
}

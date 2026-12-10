// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCLI_Encode_StdinToHex covers the default encode path (stdin → hex).
func TestCLI_Encode_StdinToHex(t *testing.T) {
	cmd := exec.Command(binaryPath, "encode")
	cmd.Stdin = strings.NewReader("hello")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(out)) != "68656c6c6f" {
		t.Errorf("got %q, want 68656c6c6f", out)
	}
}

// TestCLI_Encode_ToBase64 covers explicit --to base64.
func TestCLI_Encode_ToBase64(t *testing.T) {
	cmd := exec.Command(binaryPath, "encode", "--to", "base64")
	cmd.Stdin = strings.NewReader("foobar")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(out)) != "Zm9vYmFy" {
		t.Errorf("got %q", out)
	}
}

// TestCLI_Decode_Base64 covers the default decode path (base64 → binary).
// The fact that the stdout binary matches the plaintext confirms
// end-to-end behaviour.
func TestCLI_Decode_Base64(t *testing.T) {
	cmd := exec.Command(binaryPath, "decode", "--from", "base64")
	cmd.Stdin = strings.NewReader("Zm9vYmFy")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "foobar" {
		t.Errorf("got %q, want %q", out, "foobar")
	}
}

// TestCLI_EncodeDecode_RoundTrip pipes a binary fixture through encode and
// decode to confirm bytes-identical recovery. Fixture bytes include the
// full 0x00–0xff range to surface any sign-extension or text-mode bugs.
func TestCLI_EncodeDecode_RoundTrip(t *testing.T) {
	var fixture [256]byte
	for i := range fixture {
		fixture[i] = byte(i)
	}
	path := filepath.Join(t.TempDir(), "all-bytes.bin")
	if err := os.WriteFile(path, fixture[:], 0644); err != nil {
		t.Fatal(err)
	}

	// encode --to base64url.
	enc := exec.Command(binaryPath, "encode", "--to", "base64url", path)
	encoded, err := enc.Output()
	if err != nil {
		t.Fatal(err)
	}
	// decode --from base64url.
	dec := exec.Command(binaryPath, "decode", "--from", "base64url")
	dec.Stdin = bytes.NewReader(encoded)
	decoded, err := dec.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decoded, fixture[:]) {
		t.Errorf("round-trip mismatch: first 8 bytes: %x vs %x", decoded[:8], fixture[:8])
	}
}

// TestCLI_Encode_TextToText covers the cross-encoding path
// (hex → base64) without an intermediate binary write.
func TestCLI_Encode_TextToText(t *testing.T) {
	cmd := exec.Command(binaryPath, "encode", "--from", "hex", "--to", "base64")
	cmd.Stdin = strings.NewReader("68656c6c6f")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(out)) != "aGVsbG8=" {
		t.Errorf("got %q, want aGVsbG8=", out)
	}
}

// TestCLI_JCS_CanonicalizesJSON tests that RFC 8785 sorts keys.
func TestCLI_JCS_CanonicalizesJSON(t *testing.T) {
	cmd := exec.Command(binaryPath, "jcs")
	cmd.Stdin = strings.NewReader(`{"b":2,"a":1,"c":[3,1,2]}`)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"a":1,"b":2,"c":[3,1,2]}` {
		t.Errorf("got %q", out)
	}
}

// TestCLI_JCS_HashEquivalence confirms that 'jcs | hash' produces the
// same digest as 'hash --jcs', the primary design invariant for the
// flagship "recompute a claims hash" use case.
func TestCLI_JCS_HashEquivalence(t *testing.T) {
	input := `{"b":2,"a":1}`
	// jcs | hash
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no POSIX sh available")
	}
	pipedCmd := exec.Command(sh, "-c", binaryPath+" jcs | "+binaryPath+
		" hash -a sha256 --style bare")
	pipedCmd.Stdin = strings.NewReader(input)
	piped, err := pipedCmd.Output()
	if err != nil {
		t.Fatal(err)
	}

	// hash --jcs (built-in shortcut)
	direct := exec.Command(binaryPath, "hash", "--jcs",
		"-a", "sha256", "--style", "bare", "--no-filename")
	direct.Stdin = strings.NewReader(input)
	directOut, err := direct.Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(piped)) != strings.TrimSpace(string(directOut)) {
		t.Errorf("JCS paths disagree:\n  piped:  %q\n  direct: %q", piped, directOut)
	}
}

// --- Integers past MAX_INTEGER (SPEC.md section 10.1, rule J5) -------------

// jcsRun runs `truestamp jcs` with args over stdin in and gives its
// stdout, stderr and exit code.
func jcsRun(t *testing.T, in string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(binaryPath, append([]string{"jcs"}, args...)...)
	cmd.Stdin = strings.NewReader(in)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("%s: %v", in, err)
		}
		code = exitErr.ExitCode()
	}
	return stdout.String(), stderr.String(), code
}

// `truestamp jcs` refuses an integer of magnitude above MAX_INTEGER and
// below 10^21 as rule J5 does, in each of J5's spellings and with --json
// and --silent too: exit 1, and nothing on stdout with stderr naming
// malformed_json (number); under --json the one failure object on stdout,
// code malformed_json and sub_reason number, with nothing on stderr; and
// under --silent nothing on either.
// MAX_INTEGER itself, 1e21 and 1.5 are written.
// Mutant killed: runJCS canonicalizing with jsontext's Value.Canonicalize
// alone (9007199254740992 is written, exit 0).
func TestCLI_JCS_RefusesAnIntegerPastMaxInteger(t *testing.T) {
	for _, in := range []string{`{"n":9007199254740992}`, `{"n":9007199254740992.0}`, `{"n":1e16}`, `[-9007199254740993]`} {
		for _, args := range [][]string{nil, {"--json"}, {"--silent"}} {
			stdout, stderr, code := jcsRun(t, in, args...)
			silent := len(args) == 1 && args[0] == "--silent"
			if len(args) == 1 && args[0] == "--json" {
				obj := oneFailureObject(t, stdout)
				if code != 1 || stderr != "" || obj["code"] != "malformed_json" || obj["sub_reason"] != "number" {
					t.Errorf("%s %v: exit %d, stdout %q, stderr %q", in, args, code, stdout, stderr)
				}
				continue
			}
			if code != 1 || stdout != "" || (silent && stderr != "") || (!silent && !strings.Contains(stderr, "malformed_json (number)")) {
				t.Errorf("%s %v: exit %d, stdout %q, stderr %q", in, args, code, stdout, stderr)
			}
		}
	}
	for in, want := range map[string]string{`{"n":9007199254740991}`: `{"n":9007199254740991}`, `{"n":1e21}`: `{"n":1e+21}`, `{"n":1.5}`: `{"n":1.5}`} {
		if stdout, stderr, code := jcsRun(t, in); code != 0 || stdout != want || stderr != "" {
			t.Errorf("%s: exit %d, %q, stderr %q; want %s", in, code, stdout, stderr, want)
		}
	}
}

// A number is written as its nearest double is, so 1 followed by 800
// zeros and e-800 is written 1, and --json's envelope holds exactly
// input_bytes, output_bytes and output. Mutant killed: the strict reader
// placing a number's point by its first 800 digits, as strconv.ParseFloat's
// decimal fallback does (the spelling is written [0.1]).
func TestCLI_JCS_ANumberIsItsNearestDouble(t *testing.T) {
	in := "[1" + strings.Repeat("0", 800) + "e-800]"
	if stdout, stderr, code := jcsRun(t, in); code != 0 || stdout != "[1]" || stderr != "" {
		t.Errorf("exit %d, %q, stderr %q; want [1]", code, stdout, stderr)
	}
	stdout, _, code := jcsRun(t, in, "--json")
	var envelope map[string]any
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil || code != 0 || len(envelope) != 3 ||
		envelope["output"] != "[1]" || envelope["output_bytes"] != float64(3) || envelope["input_bytes"] != float64(len(in)) {
		t.Errorf("--json: exit %d, %v, %s", code, err, stdout)
	}
}

// TestCLI_Encode_JSON_Shape confirms the --json envelope for encode.
func TestCLI_Encode_JSON_Shape(t *testing.T) {
	cmd := exec.Command(binaryPath, "encode", "--to", "hex", "--json")
	cmd.Stdin = strings.NewReader("abc")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("unmarshal: %v\nraw: %s", err, out)
	}
	if m["from"] != "binary" {
		t.Errorf("from: got %v, want binary", m["from"])
	}
	if m["to"] != "hex" {
		t.Errorf("to: got %v, want hex", m["to"])
	}
	if m["output"] != "616263" {
		t.Errorf("output: got %v, want 616263", m["output"])
	}
}

// TestCLI_Decode_RejectsCrossEncoding confirms that decode validates the
// input matches the declared --from (no silent mislabel acceptance).
func TestCLI_Decode_RejectsCrossEncoding(t *testing.T) {
	// "Zm9_" uses a base64url-specific '_' char; rejecting it on
	// --from base64 guarantees the two encodings stay distinct.
	cmd := exec.Command(binaryPath, "decode", "--from", "base64")
	cmd.Stdin = strings.NewReader("Zm9_YmFy")
	if err := cmd.Run(); err == nil {
		t.Fatal("expected error for URL-safe chars under --from base64")
	}
}

<!--
Copyright (c) 2019-2026 Truestamp, Inc.
SPDX-License-Identifier: Apache-2.0
-->

# JCS Handling

Canonicalization is the standard library's: `encoding/json/v2` marshals a value and `encoding/json/jsontext`'s `Value.Canonicalize` writes it as RFC 8785 says. It goes through **`internal/jcs`**, never through `Value.Canonicalize` directly, because that function does not read text as SPEC.md section 10.1 does: it writes `9007199254740993` as `9007199254740992` and `-0` as `0`, and copies a noncharacter through. `internal/jcs` hands it only what the strict reader gave or its own profile check passed, and is the only package that calls it; a grep keeps it that way:

```bash
grep -rn 'Canonicalize(' --include='*.go' . | grep -v internal/jcs   # only test files may appear
```

`internal/jcs.Encode(value)` writes JCS of a value as `internal/strictjson` reads it under the parsing rules of SPEC.md section 10.1, and `internal/jcs.Transform(raw)` is that reader and `Encode` over bytes. `truestamp jcs` and `truestamp hash --jcs` canonicalize through `Transform`, so they read their input as a verifier reads a proof: a repeated member name, invalid UTF-8, a lone surrogate, a noncharacter (U+FDD0 to U+FDEF, or U+FFFE or U+FFFF of any plane, raw or escaped), nesting deeper than MAX_DEPTH or anything after the value is refused, and a number is read as its nearest binary64 value (rule J5), so `1` followed by 800 zeros and `e-800` is written `1`. A number whose nearest value is -0 (`-0`, `-0.0`, `-1e-400`) is refused, since RFC 8785 would write it as `0`; `0.0` and `1e-400` are written `0`.

`Encode` itself refuses only what no parse gives: a Go type outside the value profile, invalid UTF-8, a value that is not finite, and an integer in J5's gap, which the library would write as digits J5 refuses. It writes -0 as `0`, as RFC 8785's number serialization does; writes a noncharacter as it is, where I-JSON (which RFC 8785 requires) forbids one and the reference verifier's encoder refuses it; and does not check depth. Every value it is given comes from the reader, which refuses all three, or is a report the CLI builds, whose strings can carry a source's error text. Strings are written with the short escapes `\b`, `\t`, `\n`, `\f` and `\r`, `\"` and `\\`, every other control character as `\u00xx` in lowercase hex, and everything else (`/`, DEL, U+2028 and U+2029 among it) as its UTF-8; member names are sorted by their UTF-16 code units, so a name beginning above U+FFFF sorts before one beginning at U+E000 to U+FFFF.

## One bound

SPEC.md section 9's MAX_INTEGER, 2^53 - 1, is the one safe-integer bound in every path. Rule J5 refuses an integer of magnitude above it and below 10^21 however it is written (`9007199254740992`, `9007199254740992.0`, `1e16`), and `jcs` and `hash --jcs` refuse it as J5 does: `malformed_json (number)`, exit 1, nothing written.

## What `truestamp items create` reads before it sends

`items create` sends claims exactly as given, and the server commits their canonical form (`claims_jcs`); the CLI neither canonicalizes nor rewrites them. It reads every claims text it sends with the strict reader, so J5 and the other rules of SPEC.md section 10.1 refuse such a text there, before anything is sent: a claims file (`strictjson.ReadFile`, at most MAX_READ_OCTETS), claims on stdin (`strictjson.Read`), the `--metadata` value and each `--location` number (`strictjson.Decode`) (`cmd/items_create.go`). A refusal names its rule and, for a repeated member name, a number outside the bound or nesting deeper than MAX_DEPTH, what to do. The CLI also refuses a number literal longer than 1,024 octets in any claims (`items.LongNumber`, `items.MaxNumberOctets`): that is a limit of the service's request reader, which reads no request holding one (`TruestampWeb.RequestJSON`, `JSONNumbers.max_octets`), not a rule about the value. It checks `--timestamp` against the grammar the service checks `claims.timestamp` against (`Truestamp.Items.Claims` in truestamp-v2), `YYYY`, `YYYY-MM`, `YYYY-MM-DD`, or `YYYY-MM-DDThh:mm` with optional `:ss`, a fraction of 1 to 9 digits after the seconds, and an optional `Z`, `+hh:mm` or `-hh:mm` offset whose colon may be left out (`+hhmm`), a time following only a whole date, hours (the offset's too) `00` to `23`, minutes and seconds `00` to `59`, `T` and `Z` uppercase; and that a day it names exists; then sends it as typed (`checkTimestamp`, `claimedTimestamp`). Every other claims rule is the server's, reported with its code and its JSON pointer into the claims.

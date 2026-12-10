// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

// This file holds JCS(x), the JSON Canonicalization Scheme of RFC 8785
// (SPEC.md sections 2.2 and 2.5), of a value the strict reader
// (internal/strictjson, SPEC.md section 10.1) gives. JCS is injective over
// the value profile of section 10.1, and for every value v in it JCS(v)
// parses back to v, so JCS of the parsed proof is the M its signature
// covers (section 6.1).
//
// The value is marshaled with encoding/json/v2 and canonicalized with
// encoding/json/jsontext's Value.Canonicalize, the standard library's RFC
// 8785. What this file adds is the profile check before it, inProfile,
// which refuses what the library would write but no parse gives.

package jcs

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"

	"github.com/truestamp/truestamp-cli/internal/strictjson"
)

// ErrOutsideProfile marks a value [Encode] or [CanonicalForm] refuses: one
// that is not a value the strict reader can give.
var ErrOutsideProfile = errors.New("jcs: the value is not within the value profile")

// Encode returns JCS(v), the RFC 8785 canonical form of v: no whitespace,
// object members sorted by the UTF-16 code units of their names, strings
// escaped as RFC 8785 section 3.2.2.2 says, and numbers written as
// ECMAScript's Number.prototype.toString writes them (section 3.2.2.3).
//
// v is a value as [strictjson.Parse] gives it: nil, a bool, a
// [strictjson.Number], a string, a []any or a map[string]any of such
// values. Encode refuses, with [ErrOutsideProfile], any other Go type, a
// string or member name that is not UTF-8, a Number that is not finite, and
// a Number that is integral, of magnitude above MAX_INTEGER and below 10^21.
// It checks nothing else of the profile: a Number of -0 is written "0", as
// RFC 8785 writes it, a string or member name that holds a noncharacter is
// written as it is, and the depth of a value is not checked. The strict
// reader refuses -0 and noncharacters (J5 and J3), so no parsed value holds
// one. No parsed value is refused, so a value that is comes from a defect
// in the caller.
func Encode(v any) ([]byte, error) {
	return canonicalize(v)
}

// canonicalize checks v with inProfile, marshals it and canonicalizes the
// text, with opts applied after Canonicalize's own options. The library
// refuses a string that is not UTF-8 and a number that is not finite, and
// its refusal is wrapped in ErrOutsideProfile.
func canonicalize(v any, opts ...jsontext.Options) ([]byte, error) {
	if err := inProfile(v); err != nil {
		return nil, err
	}
	text, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrOutsideProfile, err)
	}
	value := jsontext.Value(text)
	if err := value.Canonicalize(opts...); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrOutsideProfile, err)
	}
	return value, nil
}

// inProfile refuses, with ErrOutsideProfile, what the library would write
// but no parse gives: a Go type outside the value profile, such as an int64
// above MAX_INTEGER, which Canonicalize would round to its nearest binary64
// value; and a Number that is integral, of magnitude above MAX_INTEGER and
// below 10^21, which RFC 8785 writes as digits that rule J5 refuses.
func inProfile(v any) error {
	switch t := v.(type) {
	case nil, bool, string:
		return nil
	case strictjson.Number:
		if strictjson.InIntegerGap(float64(t)) {
			return fmt.Errorf("%w: an integer of magnitude above MAX_INTEGER and below 10^21", ErrOutsideProfile)
		}
		return nil
	case []any:
		for _, element := range t {
			if err := inProfile(element); err != nil {
				return err
			}
		}
		return nil
	case map[string]any:
		for _, member := range t {
			if err := inProfile(member); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("%w: a %T", ErrOutsideProfile, v)
	}
}

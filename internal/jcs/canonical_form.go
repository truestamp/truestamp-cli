// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

// This file holds the canonical form of a data file of SPEC.md section 9,
// the form of every file under spec/ but the constructions texts, of
// cases.json and of the trace files under vectors/positive/ (section 13.2),
// in which a run's trace is written (section 10.6).
//
// It is JCS (encode.go) in Canonicalize's multiline layout, so the form
// refuses exactly what Encode refuses.

package jcs

import "encoding/json/jsontext"

// CanonicalForm returns v in the canonical form of SPEC.md section 9, with
// its final newline: members in JCS order, two-space indentation and LF line
// ends. A member is its name, a colon, one space and its value; an object or
// array that is not empty puts each member or element on a line of its own,
// one level deeper and followed by a comma unless it is the last, and closes
// on a line of its own at the indentation of the line that opens it, while
// an empty one is {} or []; and every name and scalar is written as [Encode]
// writes it.
//
// v is a value as [Encode] takes it, and CanonicalForm refuses what Encode
// refuses, with [ErrOutsideProfile].
func CanonicalForm(v any) ([]byte, error) {
	text, err := canonicalize(v, jsontext.WithIndent("  "), jsontext.SpaceAfterColon(true))
	if err != nil {
		return nil, err
	}
	return append(text, '\n'), nil
}

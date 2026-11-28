// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"errors"
	"testing"

	"charm.land/huh/v2"
)

// ctrl+c, huh's only quit key, is the picker's cancel, which the console
// answers by quitting; any other form error is a failure, never a
// silent cancel. Mutants killed: ctrl+c taken as a pick (the console
// opens); a form failure taken as a cancel.
func TestPickerError(t *testing.T) {
	if err := pickerError(huh.ErrUserAborted); !errors.Is(err, errPickerAborted) {
		t.Errorf("ctrl+c gave %v, want errPickerAborted", err)
	}
	failed := errors.New("could not open TTY")
	err := pickerError(failed)
	if errors.Is(err, errPickerAborted) || !errors.Is(err, failed) {
		t.Errorf("a form failure gave %v", err)
	}
}

// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package gate_test

import (
	"strings"
	"testing"
)

func TestGateRejectsEmptyPasscodeLocally(t *testing.T) {
	s, l := open(t, true)
	says(t, s, "CashFlux is locked")
	s.Press("button", "Unlock")
	s.WaitFor("empty passcode prompt", func() bool { return strings.Contains(s.Text(), "Enter your passcode.") })
	if len(l.tried) != 0 {
		t.Fatalf("Gate.Unlock should not be called on empty passcode, got %v", l.tried)
	}
}

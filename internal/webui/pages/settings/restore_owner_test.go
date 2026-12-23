// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/web/device"
)

// A file that changes household roles says before anything is replaced that an owner is needed, and
// offers no button to replace.
func TestRestoreSaysWhenAnOwnerIsNeeded(t *testing.T) {
	s, _ := open(t, "/settings?view=data&open=restore")
	s.WaitFor("the place for a file", func() bool { return len(s.QueryAll(`input[type="file"]`)) > 0 })
	s.QueryAll(`input[type="file"]`)[0].SelectFiles(device.NewMemoryFile("owner.json", "application/json", []byte("{}")))
	s.WaitFor("the notice", has(s, "This file changes who may do what in this household. Ask an owner to open it."))
	if has(s, "Replace my data")() || has(s, "Bring it in")() {
		t.Errorf("an accept button is offered when an owner is needed:\n%s", s.Text())
	}
}

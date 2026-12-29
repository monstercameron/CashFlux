// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"strings"
	"testing"
)

// On a wide screen "Update balance", "Edit" and "Transactions" fill a line of a drawer as well, and More had the next
// one for itself.
func TestMoreStaysWithTheLastActionAtEveryWidth(t *testing.T) {
	for _, entry := range withMoreStyle.Sheet().StyleEntries() {
		if strings.Contains(entry.CSS, "contents") {
			t.Errorf("the last action and More can be on two lines: %s", entry.CSS)
		}
	}
}

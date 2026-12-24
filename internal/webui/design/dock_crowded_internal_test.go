// SPDX-License-Identifier: MIT

package design

import "testing"

func TestDockCrowded(t *testing.T) {
	// 100 % text on a 360x740 phone: 60 px header + 56 px bottom bar leave ~622 px; a 110 px dock keeps its words.
	if dockCrowded(55, 55, 60, 56, 740) {
		t.Error("expected dock to keep words at 100 % text")
	}
	// 200 % text on a 360x740 phone: 183 px header + 112 px bottom bar leave ~443 px; a 196 px dock goes compact.
	if !dockCrowded(98, 98, 183, 112, 740) {
		t.Error("expected dock to turn compact at 200 % text")
	}
	// No screen height reported yet: do not collapse prematurely.
	if dockCrowded(98, 98, 183, 112, 0) {
		t.Error("expected dock not to collapse when screen height is 0")
	}
	// When header and bottom bar leave no room at all, the dock must go compact.
	if !dockCrowded(10, 10, 400, 400, 740) {
		t.Error("expected dock to turn compact when remaining room is <= 0")
	}
}

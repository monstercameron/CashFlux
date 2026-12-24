// SPDX-License-Identifier: MIT

package design

import (
	"strings"
	"testing"
)

// What is open makes as much room as the messages take, and none while there are none.
func TestRoomForMessages(t *testing.T) {
	if got := messageRoom(0, 0, 0); got != "" {
		t.Errorf("without a message and a dock the document says %q", got)
	}
	got := messageRoom(83.5, 0, 0)
	if !strings.Contains(got, "--message-room") || !strings.Contains(got, "83.5px") || strings.Contains(got, "--dock-room") {
		t.Errorf("a message without a dock: %q", got)
	}
	if got := messageRoom(0, 48, 0); strings.Contains(got, "--message-room") || !strings.Contains(got, "--dock-room") {
		t.Errorf("a dock without a message: %q", got)
	}
	// With large text the header has two lines on a phone, and what scrolls into sight stays below both.
	if got := messageRoom(0, 0, 217); !strings.Contains(got, "--bar-height:calc(217.0px + var(--fw-border-width))") {
		t.Errorf("a header of two lines: %q", got)
	}
}

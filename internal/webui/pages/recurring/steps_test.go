// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"strings"
	"testing"
)

// TestTheListComesAfterThePicture shows that the page can be used before the list is drawn, so that a tap
// does not wait for all of it, and that nothing is missing at the end.
func TestTheListComesAfterThePicture(t *testing.T) {
	const beside = "Each month"
	s := open(t, household(t, 2_380_00, bills()...), "/recurring")
	s.WaitFor("what is beside the list", has(s, beside))
	want := s.Text()

	app := household(t, 2_380_00, bills()...)
	app.InSteps = true
	s = open(t, app, "/recurring")
	s.WaitFor("the answer and the tools", has(s, "1 bill is late", "Calendar"))
	if strings.Contains(s.Text(), beside) {
		t.Fatalf("everything was drawn at once:\n%s", s.Text())
	}
	s.Rest()
	s.WaitFor("the same page as without steps", func() bool { return s.Text() == want })
}

// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"testing"

	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
)

// The account picker portals its open list to <body>. A fixture that renders the
// screen inside Body(...) gives the portal that target, so a test can open the
// list and click an option the way a person would.

// acctPickerOptionLabels opens the account picker whose trigger carries testID and
// returns the labels of its options, in order.
func acctPickerOptionLabels(t *testing.T, f *render.Fixture, testID string) []string {
	t.Helper()
	trigger := byTestID(f, "button", testID)
	if trigger == nil {
		t.Fatalf("account picker %q is missing: %s", testID, f.Text())
	}
	id := trigger.Attr("id")
	trigger.Dispatch("onkeydown", render.Event{Key: "ArrowDown"})
	f.Stabilize()
	var labels []string
	for i := 0; ; i++ {
		opt := f.ByID(fmt.Sprintf("%s-option-%d", id, i))
		if !opt.Exists() {
			return labels
		}
		labels = append(labels, opt.Text())
	}
}

// acctPickerChoose opens the account picker whose trigger carries testID and
// clicks the option labelled label.
func acctPickerChoose(t *testing.T, f *render.Fixture, testID, label string) {
	t.Helper()
	labels := acctPickerOptionLabels(t, f, testID)
	id := byTestID(f, "button", testID).Attr("id")
	for i, l := range labels {
		if l == label {
			f.ByID(fmt.Sprintf("%s-option-%d", id, i)).Dispatch("onclick", render.Event{})
			f.Stabilize()
			return
		}
	}
	t.Fatalf("account picker %q has no option %q; it offers %q", testID, label, labels)
}

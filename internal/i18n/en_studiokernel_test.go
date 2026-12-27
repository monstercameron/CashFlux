// SPDX-License-Identifier: MIT

package i18n

import "testing"

// The number of places can be one, so no noun may depend on it.
func TestFigureInUseReadsWellForOnePlace(t *testing.T) {
	want := "Places that still use this figure: 1. Take it out there first."
	if got := DefaultBundle().T(English, "studio.problem.used", 1); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

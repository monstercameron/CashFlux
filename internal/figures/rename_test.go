// SPDX-License-Identifier: MIT

package figures

import (
	"strings"
	"testing"
)

// TestRenameChangesOnlyNames checks that a formula keeps everything else it was typed with, that a
// function is no figure, and that a formula which cannot be read stays as it is.
func TestRenameChangesOnlyNames(t *testing.T) {
	to := func(name string) string {
		if name == "net_worth" || name == "max" {
			return name + "_yours"
		}
		return name
	}
	for source, want := range map[string]string{
		"net_worth":                          "net_worth_yours",
		" max( net_worth,income )/net_worth": " max( net_worth_yours,income )/net_worth_yours",
		`if(net_worth>1,"net_worth","é")`:    `if(net_worth_yours>1,"net_worth","é")`,
		"net_worth_x + max":                  "net_worth_x + max_yours",
		"1200.50":                            "1200.50",
		"net_worth + €":                      "net_worth + €",
		"":                                   "",
	} {
		if got := Rename(source, to); got != want {
			t.Errorf("%q became %q, want %q", source, got, want)
		}
		if got := Rename(source, strings.Clone); got != source {
			t.Errorf("%q did not stay as it is: %q", source, got)
		}
	}
}

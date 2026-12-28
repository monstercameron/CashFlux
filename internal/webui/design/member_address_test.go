// SPDX-License-Identifier: MIT

package design

import "testing"

// A page that cannot show one member is not asked to.
func TestForMember(t *testing.T) {
	for to, want := range map[string]string{
		"/":                          "/?member=ana+b",
		"/goals":                     "/goals?member=ana+b",
		"/goals?open=aside":          "/goals?open=aside&member=ana+b",
		"/networth":                  "/networth?member=ana+b",
		"/debt?view=credit":          "/debt?view=credit&member=ana+b",
		"/debt":                      "/debt",
		"/recurring":                 "/recurring",
		"/recurring?pay=x":           "/recurring?pay=x",
		"/planning":                  "/planning",
		"/settings?view=currencies":  "/settings?view=currencies",
		"/investments?account=broke": "/investments?account=broke",
	} {
		if got := ForMember(to, "ana b"); got != want {
			t.Errorf("%s leads to %s, want %s", to, got, want)
		}
		if got := ForMember(to, ""); got != to {
			t.Errorf("%s for everyone leads to %s", to, got)
		}
		if ShowsMember(to) != (want != to) {
			t.Errorf("%s: %v", to, ShowsMember(to))
		}
	}
}

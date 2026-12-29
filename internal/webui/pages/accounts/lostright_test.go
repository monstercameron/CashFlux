// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Another device takes away somebody's right to change things while they have a form open, and the app has heard of that
// or not yet. Pressing the button saves nothing and says why, and what was typed is still there.
func TestARightThatGoesWhileAFormIsOpen(t *testing.T) {
	for _, form := range forms {
		for _, heard := range []bool{false, true} {
			t.Run(map[bool]string{false: "not heard", true: "heard"}[heard]+" "+form.address+" "+form.press, func(t *testing.T) {
				app, api := household(t, old(checking()), savings(), old(sapphire()))
				s := open(t, app, api, "/accounts"+form.address)
				for _, typed := range form.fill {
					enter(s, typed[0], typed[1])
				}
				s.WaitFor("the button "+form.press, has(s, form.press))
				s.Rest()
				app.Identity.Become(domain.RoleViewer)
				if heard {
					kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "member-viewer", Name: "Kim", Role: domain.RoleViewer})
					s.Rest()
				}
				before := app.Store.Dump()
				inDrawer(s, form.press)
				s.WaitFor("why nothing is saved", has(s, "You can look at this household's records, but not change them."))
				if !reflect.DeepEqual(before, app.Store.Dump()) {
					t.Error("something was saved")
				}
				for _, typed := range form.fill { // for whoever gets the right back
					if got := s.Field(typed[0]).Value(); got != typed[1] {
						t.Errorf("%q has %q, and %q was typed", typed[0], got, typed[1])
					}
				}
			})
		}
	}
}

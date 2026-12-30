// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// forms are the drawers that save something with one press, and what is typed into them first.
var forms = []struct {
	address, press, does string
	fill                 [][2]string
}{
	{"?open=new&kind=checking", "Add account", "accounts.add", [][2]string{{"Name", "Nest"}, {"How much is in it now?", "50"}}},
	{"?edit=savings", "Save changes", "accounts.edit", [][2]string{{"Name", "Nest"}}},
	{"?open=transfer&account=checking&to=savings", "Move money", "accounts.transfer", [][2]string{{"Amount", "5"}}},
	{"?confirm=savings", "Save", "accounts.set-balance", [][2]string{{"Balance of Rainy Day Savings", "77"}}},
	{"?open=confirm", "Save", "accounts.set-balance", [][2]string{{"Rainy Day Savings", "77"}}},
	{"?open=confirm", "All are still right", "accounts.confirm-balances", nil},
	{"?open=groups&group=new", "Add group", "accounts.add-group", [][2]string{{"Name", "Mine"}}},
	{"?open=banks&bank=new", "Add bank", "accounts.add-institution", [][2]string{{"Name", "Mine"}}},
}

// Whoever presses again while it saves gets one account, one transfer and one correction.
func TestPressingSaveAgainSavesOnce(t *testing.T) {
	for _, form := range forms {
		t.Run(form.address+" "+form.press, func(t *testing.T) {
			app, api := household(t, old(checking()), savings(), old(sapphire()))
			s := open(t, app, api, "/accounts"+form.address)
			for _, typed := range form.fill {
				enter(s, typed[0], typed[1])
			}
			var save *testkit.TestEl
			s.WaitFor("the button "+form.press, func() bool {
				buttons := s.QueryAll(`[role="dialog"] button`)
				i := slices.IndexFunc(buttons, func(b *testkit.TestEl) bool { return strings.TrimSpace(b.Text()) == form.press })
				if i >= 0 {
					save = buttons[i]
				}
				return i >= 0
			})
			for range 3 {
				save.Click()
			}
			done := func() []auditlog.Entry { return kerneltest.All(t, app.Fixture, kernel.History) }
			s.WaitFor("it to be saved", func() bool { return len(done()) > 0 })
			s.Rest()
			if all := done(); len(all) != 1 || all[0].Command != form.does {
				t.Errorf("it was saved as %+v", all)
			}
		})
	}
}

func TestAViewerGetsNoForm(t *testing.T) {
	for _, form := range append(forms[:len(forms):len(forms)], []struct {
		address, press, does string
		fill                 [][2]string
	}{{address: "?match=savings"}, {address: "?attach=savings"}, {address: "?open=spare&rule=new"}}...) {
		t.Run(form.address, func(t *testing.T) {
			app, api := household(t, old(checking()), savings(), old(sapphire()))
			app.Identity.Become(domain.RoleViewer)
			s := open(t, app, api, "/accounts"+form.address)
			s.WaitFor("why there is no form", has(s, "You can look at this page, but not change it."))
			if fields := s.QueryAll(`[role="dialog"] input, [role="dialog"] select, [role="dialog"] textarea`); len(fields) > 0 {
				t.Errorf("there are %d fields", len(fields))
			}
		})
	}
}

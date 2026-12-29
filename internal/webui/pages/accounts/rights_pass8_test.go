// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
)

// Every Accounts deep link that opens a form or mutation drawer must refuse edits for a viewer
// without showing any save/add/move/delete action and without mutating the store.
func TestViewerDeepLinksKeyboardAndUndoToast(t *testing.T) {
	t.Run("every form deep link is view-only for a viewer", func(t *testing.T) {
		links := []string{
			"/accounts?open=new",
			"/accounts?open=new&kind=loan",
			"/accounts?edit=checking",
			"/accounts?open=confirm",
			"/accounts?confirm=checking",
			"/accounts?match=checking",
			"/accounts?attach=checking",
			"/accounts?open=transfer&account=checking&to=savings&amount=100",
			"/accounts?open=groups&group=new",
			"/accounts?open=groups&group=family",
			"/accounts?open=banks&bank=new",
			"/accounts?open=banks&bank=north",
			"/accounts?open=spare&rule=new",
		}
		for _, address := range links {
			t.Run(address, func(t *testing.T) {
				app, api := household(t, old(checking()), savings(), sapphire())
				kerneltest.Seed(t, app.Fixture, kernel.AccountGroups, domain.AccountGroup{ID: "family", Name: "Family", AccountIDs: []string{"savings"}})
				kerneltest.Seed(t, app.Fixture, kernel.Institutions, domain.Institution{ID: "north", Name: "Northern Bank"})
				app.Identity.Become(domain.RoleViewer)
				before := app.Store.Dump()

				s := open(t, app, api, address)
				s.WaitFor("view-only drawer message", has(s, "You can look at this page, but not change it."))
				for _, forbidden := range []string{"Save changes", "Add account", "Move money", "Attach document", "Add group", "Add bank", "Add rule", "Delete"} {
					for _, btn := range s.QueryAll(`[role="dialog"] button`) {
						if strings.Contains(btn.Text(), forbidden) {
							t.Errorf("%s showed button %q to a viewer", address, btn.Text())
						}
					}
				}
				if !reflect.DeepEqual(before, app.Store.Dump()) {
					t.Errorf("%s mutated store for a viewer", address)
				}
			})
		}
	})

	t.Run("keyboard shortcut KeyAdd does nothing for a viewer", func(t *testing.T) {
		app, api := household(t, old(checking()), savings())
		app.Identity.Become(domain.RoleViewer)
		s := open(t, app, api, "/accounts")
		s.WaitFor("page loaded", has(s, "Everyday Checking"))
		before := app.Store.Dump()

		s.DispatchDocumentEventData("keydown", testkit.EventData{Key: design.KeyAdd})
		s.Rest()
		if !closed(s)() {
			t.Errorf("pressing %q as viewer opened a drawer: %s", design.KeyAdd, s.Text())
		}
		if !reflect.DeepEqual(before, app.Store.Dump()) {
			t.Error("keyboard shortcut mutated store for a viewer")
		}
	})

	t.Run("Undo toast hides Undo once rights loss is heard and refuses in the race before", func(t *testing.T) {
		t.Run("heard", func(t *testing.T) {
			app, api := household(t, checking())
			s := open(t, app, api, "/accounts?open=new")
			enter(s, "Name", "Added Before Demotion")
			enter(s, "How much is in it now?", "50")
			inDrawer(s, "Add account")
			s.WaitFor("undo toast", has(s, "Account added", "Undo"))

			// Person switches to viewer / loses rights; app hears via commit notification.
			app.Identity.Become(domain.RoleViewer)
			app.Tell(t.Context(), "household.use")
			s.WaitFor("Undo disappears from toast", lacks(s, "Undo"))
			if len(kerneltest.All(t, app.Fixture, kernel.Accounts)) != 2 {
				t.Fatal("account count changed when Undo vanished")
			}
		})

		t.Run("race before heard", func(t *testing.T) {
			app, api := household(t, checking())
			s := open(t, app, api, "/accounts?open=new")
			enter(s, "Name", "Added Before Race")
			enter(s, "How much is in it now?", "50")
			inDrawer(s, "Add account")
			s.WaitFor("undo toast", has(s, "Account added", "Undo"))

			// Rights lost before UI hears -> clicking Undo must be refused cleanly, store untouched.
			app.Identity.Become(domain.RoleViewer)
			before := app.Store.Dump()
			s.Press("button", "Undo")
			s.WaitFor("refusal message", has(s, "You can look at this household's records, but not change them."))
			if !reflect.DeepEqual(before, app.Store.Dump()) {
				t.Fatal("viewer Undo mutated store in race window")
			}
		})
	})

	t.Run("every open form switches to view-only once rights loss is heard", func(t *testing.T) {
		addresses := []string{
			"/accounts?open=new",
			"/accounts?edit=checking",
			"/accounts?open=confirm",
			"/accounts?confirm=checking",
			"/accounts?match=checking",
			"/accounts?attach=checking",
			"/accounts?open=transfer&account=checking&to=savings",
			"/accounts?open=groups&group=new",
			"/accounts?open=banks&bank=new",
			"/accounts?open=spare&rule=new",
		}
		for _, address := range addresses {
			t.Run(address, func(t *testing.T) {
				app, api := household(t, old(checking()), savings(), sapphire())
				s := open(t, app, api, address)
				s.WaitFor("drawer opened", func() bool { return !closed(s)() })
				app.Identity.Become(domain.RoleViewer)
				app.Tell(t.Context(), "household.use")
				s.WaitFor("drawer switches to view-only", has(s, "You can look at this page, but not change it."))
			})
		}

		// Settle drawer also switches to view-only and drops offer buttons + confirm dialog.
		t.Run("/accounts?settle=card", func(t *testing.T) {
			app, _, s := debts(t, "/accounts?settle=card", page.Device{Copies: &shelf{}}, nil, fee())
			s.WaitFor("offer button", has(s, "Count them as written: $505 owed"))
			s.Press("button", "Count them as written: $505 owed")
			s.WaitFor("confirm dialog", has(s, "Settle this debt"))

			app.Identity.Become(domain.RoleViewer)
			app.Tell(t.Context(), "household.use")
			s.WaitFor("viewer settle notice", has(s, "Somebody who can change records has to decide this."))
			if got := offers(s); len(got) != 0 {
				t.Errorf("settle drawer kept offer buttons after rights loss: %v", got)
			}
			if has(s, "Settle this debt")() {
				t.Error("settle confirm dialog stayed open after rights loss")
			}
		})
	})
}

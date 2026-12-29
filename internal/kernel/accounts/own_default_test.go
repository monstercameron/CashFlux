// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// The account that somebody's own new transactions start with is their own choice: a person who could only look had
// none, although it changes nothing of the household, and an owner could choose for somebody else.
func TestEverybodyChoosesTheirOwnDefault(t *testing.T) {
	for _, role := range []domain.MemberRole{domain.RoleOwner, domain.RoleAdmin, domain.RoleViewer} {
		t.Run(string(role), func(t *testing.T) {
			f, api := household(t)
			seedActors(t, f)
			f.Identity.Become(role)
			before := f.Store.Dump()
			details := func() accounts.Details {
				got, err := api.Details(t.Context(), "savings", 1)
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			if d := details(); !d.CanBeMine() || d.CanBeEveryones() != (role != domain.RoleViewer) {
				t.Errorf("for me %v, for everybody %v", d.CanBeMine(), d.CanBeEveryones())
			}
			receipt, err := api.SetMemberDefault(t.Context(), "savings")
			if err != nil || !details().Mine {
				t.Fatalf("it is not mine: %v", err)
			}
			members, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Member, error) {
				return kernel.List(r, kernel.Members)
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range members {
				if (m.Prefs.DefaultAccountID != "") != (m.ID == f.Actor().MemberID) {
					t.Errorf("%s starts with %q", m.Name, m.Prefs.DefaultAccountID)
				}
			}
			if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("Undo does not restore everything: %v", err)
			}
		})
	}
}

// Somebody who is no member of the household was offered a choice that could only fail.
func TestOnlyAMemberIsOfferedAnOwnDefault(t *testing.T) {
	_, api := household(t)
	got, err := api.Details(t.Context(), "savings", 1)
	if err != nil || got.CanBeMine() || !got.CanBeEveryones() {
		t.Errorf("for me %v, for everybody %v, %v", got.CanBeMine(), got.CanBeEveryones(), err)
	}
}

// Nothing is paid from a house. An earlier version let people choose one all the same, and they can end that.
func TestAHouseIsNoAccountToStartWithButCanStopBeingOne(t *testing.T) {
	f, api := household(t)
	seedActors(t, f)
	f.Identity.Become(domain.RoleOwner)
	kerneltest.Seed(t, f, kernel.Accounts, asset("house", "House", domain.TypeProperty))
	offered := func() bool {
		got, err := api.Details(t.Context(), "house", 1)
		if err != nil {
			t.Fatal(err)
		}
		return got.CanBeMine()
	}
	if offered() {
		t.Error("new transactions can start with a house")
	}
	me := record(t, f, kernel.Members, f.Actor().MemberID)
	me.Prefs.DefaultAccountID = "house"
	kerneltest.Seed(t, f, kernel.Members, me)
	if !offered() {
		t.Error("the choice of a house cannot be ended")
	}
}

// The message of a change stays when somebody else takes over the device. Who can only look does not take back in it what
// another member chose for themselves, as in Activity.
func TestTheMessageOfSomebodyElsesChoiceNeedsTheRightToEdit(t *testing.T) {
	f, api := household(t)
	seedActors(t, f)
	receipt, err := api.SetMemberDefault(t.Context(), "savings")
	if err != nil {
		t.Fatal(err)
	}
	f.Identity.Become(domain.RoleViewer)
	before := f.Store.Dump()
	if err := f.Undoable(t.Context(), receipt); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("the message still offers it: %v", err)
	}
	if _, err := f.Undo(t.Context(), receipt); !errors.Is(err, kernel.ErrForbidden) || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("taken back: %v", err)
	}
	f.Identity.Become(domain.RoleOwner)
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Errorf("their own: %v", err)
	}
}

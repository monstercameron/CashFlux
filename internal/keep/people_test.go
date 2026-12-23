// SPDX-License-Identifier: MIT

package keep_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
)

// Chosen member and PINs stored through device.NewPeople(place) survive a reload, fail closed while
// locked, refuse writes before Open, and are removed by Erase.
func TestPeoplePersistOnPlace(t *testing.T) {
	d := newDisk()
	ctx := t.Context()

	// Before Open, writes are refused with keep.ErrClosed.
	before := closed(t, d)
	if err := device.NewPeople(before.place).Choose("ana"); !errors.Is(err, keep.ErrClosed) {
		t.Fatalf("Choose before Open: %v", err)
	}

	w := open(t, d)
	ok(t, w.app.PutMember(domain.Member{ID: "ana", Name: "Ana", Role: domain.RoleOwner, IsDefault: true}))
	ok(t, w.app.PutMember(domain.Member{ID: "ben", Name: "Ben", Role: domain.RoleAdmin}))
	host, err := apphost.New(w.app, apphost.Options{Settings: w.home, Device: device.NewPeople(w.place)})
	ok(t, err)
	ok(t, host.Household.Use(ctx, "ana", ""))
	ok(t, host.Household.SetPIN(ctx, "ana", "", "2580"))
	ok(t, host.Household.Use(ctx, "ben", ""))
	w.Committed(ctx, kernel.Receipt{Command: "household.add"})
	ok(t, w.Save(ctx))

	// A new window on the same disk keeps who was chosen and Ana's PIN.
	next := open(t, d)
	reloaded, err := apphost.New(next.app, apphost.Options{Settings: next.home, Device: device.NewPeople(next.place)})
	ok(t, err)
	using, err := reloaded.Household.Using(ctx)
	ok(t, err)
	if using.PersonID != "ben" {
		t.Fatalf("chosen after reload = %q, want ben", using.PersonID)
	}
	if err := reloaded.Household.Use(ctx, "ana", "9999"); err == nil {
		t.Fatal("wrong PIN let Ana in after reload")
	} else {
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) == 0 || invalid.Problems[0].Code != household.ProblemPINWrong {
			t.Fatalf("wrong PIN err = %v, want %s", err, household.ProblemPINWrong)
		}
	}
	ok(t, reloaded.Household.Use(ctx, "ana", "2580"))

	// While locked, Acting fails closed as a viewer with Unread set.
	d.unread = keep.ErrLocked
	actor := apphost.Acting(next.app, device.NewPeople(next.place))
	if actor.Role != domain.RoleViewer || !actor.Unread {
		t.Errorf("locked actor = %+v, want unread viewer", actor)
	}
	d.unread = nil

	// Erase removes active-identity and member-pins from the disk.
	books, err := next.home.Books(ctx)
	ok(t, err)
	_, err = next.home.Erase(ctx, books.List[0].Name)
	ok(t, err)
	for _, key := range []string{"cashflux:active-identity", "cashflux:member-pins"} {
		if got := d.values[key]; got != "" {
			t.Errorf("%s left after Erase: %q", key, got)
		}
	}
}

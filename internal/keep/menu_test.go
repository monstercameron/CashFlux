// SPDX-License-Identifier: MIT

package keep_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/menu"
)

func arrangeMenu(t *testing.T, host *apphost.Host, member string, hide, move menu.Place, moveTo string, draft menu.Draft, fav menu.Place) menu.Menu {
	t.Helper()
	ctx := t.Context()
	ok(t, host.Household.Use(ctx, member, ""))
	_, err := host.Menu.Hide(ctx, hide, true)
	ok(t, err)
	_, err = host.Menu.Move(ctx, move, moveTo)
	ok(t, err)
	_, err = host.Menu.AddGroup(ctx, draft)
	ok(t, err)
	_, err = host.Menu.Favourite(ctx, fav, true)
	ok(t, err)
	got, err := host.Menu.Menu(ctx)
	ok(t, err)
	if !got.Arranged {
		t.Fatalf("%s menu should be arranged", member)
	}
	return got
}

func checkMenu(t *testing.T, host *apphost.Host, member string, want menu.Menu) {
	t.Helper()
	ctx := t.Context()
	ok(t, host.Household.Use(ctx, member, ""))
	got, err := host.Menu.Menu(ctx)
	ok(t, err)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s menu after reload mismatch:\n got %+v\nwant %+v", member, got, want)
	}
}

// Menus arranged by different members survive a save and reload alongside who was chosen. A member
// who resets sees the standard menu again, and nothing is left stored for them.
func TestMenusPersistOnPlace(t *testing.T) {
	d := newDisk()
	ctx := t.Context()

	w := open(t, d)
	ok(t, w.app.PutMember(domain.Member{ID: "ana", Name: "Ana", Role: domain.RoleOwner, IsDefault: true}))
	ok(t, w.app.PutMember(domain.Member{ID: "ben", Name: "Ben", Role: domain.RoleAdmin}))
	ok(t, w.app.PutMember(domain.Member{ID: "cam", Name: "Cam", Role: domain.RoleAdmin}))
	host, err := apphost.New(w.app, apphost.Options{
		Observers: []kernel.Observer{w.Keeper},
		Settings:  w.home,
		Device:    device.NewPeople(w.place),
	})
	ok(t, err)

	anaWant := arrangeMenu(t, host, "ana",
		menu.Place{Group: "plan", Entry: "debt"},
		menu.Place{Group: "plan", Entry: "events"}, "goals",
		menu.Draft{ID: "g-ana", Name: "Friday", Layout: menu.Tiles, Entries: []menu.DraftEntry{
			{ID: "budgets"}, {ID: "x-ana", Name: "My bank", Address: "bank.example/login"},
		}},
		menu.Place{Group: "plan", Entry: "goals"},
	)
	benWant := arrangeMenu(t, host, "ben",
		menu.Place{Group: "understand", Entry: "reports"},
		menu.Place{Group: "daily", Entry: "todo"}, "accounts",
		menu.Draft{ID: "g-ben", Name: "Weekend", Layout: menu.List, Entries: []menu.DraftEntry{
			{ID: "goals"}, {ID: "x-ben", Name: "Rates", Address: "rates.example"},
		}},
		menu.Place{Group: "setup", Entry: "about"},
	)
	if reflect.DeepEqual(anaWant, benWant) {
		t.Fatal("ben menu should differ from ana")
	}

	// Cam changes the menu and then resets it.
	ok(t, host.Household.Use(ctx, "cam", ""))
	_, err = host.Menu.Hide(ctx, menu.Place{Group: "plan"}, true)
	ok(t, err)
	changed, err := host.Menu.Menu(ctx)
	ok(t, err)
	if !changed.Arranged {
		t.Fatal("cam menu should be arranged before Reset")
	}
	_, err = host.Menu.Reset(ctx)
	ok(t, err)
	camWant, err := host.Menu.Menu(ctx)
	ok(t, err)
	if camWant.Arranged || camWant.Hidden != 0 || len(camWant.Favourites) != 0 {
		t.Fatalf("cam menu after Reset: arranged=%v hidden=%d favs=%d", camWant.Arranged, camWant.Hidden, len(camWant.Favourites))
	}

	ok(t, host.Household.Use(ctx, "ana", ""))
	ok(t, w.Save(ctx))

	// A new window on the same disk keeps the chosen member and each member's menu.
	next := open(t, d)
	reloaded, err := apphost.New(next.app, apphost.Options{
		Observers: []kernel.Observer{next.Keeper},
		Settings:  next.home,
		Device:    device.NewPeople(next.place),
	})
	ok(t, err)

	using, err := reloaded.Household.Using(ctx)
	ok(t, err)
	if using.PersonID != "ana" {
		t.Fatalf("chosen after reload = %q, want ana", using.PersonID)
	}
	checkMenu(t, reloaded, "ana", anaWant)
	checkMenu(t, reloaded, "ben", benWant)
	checkMenu(t, reloaded, "cam", camWant)
	withoutOwn := slices.DeleteFunc(slices.Clone(camWant.Groups), func(g menu.Group) bool { return g.ID == "own" })
	if !reflect.DeepEqual(withoutOwn, menu.Standard()) {
		t.Errorf("cam groups after Reset mismatch standard:\n got %+v\nwant %+v", withoutOwn, menu.Standard())
	}
	if _, found := next.app.GetKV("cashflux:nav-menu:cam"); found {
		t.Error("cam menu key remained after Reset and reload")
	}
}

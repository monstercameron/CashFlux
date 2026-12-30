// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package shell_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// frame opens a small page inside the shell, for a household of these people.
func frame(t *testing.T, own []domain.CustomPage, people ...domain.Member) (*webuitest.Screen, household.API) {
	t.Helper()
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, people...)
	kerneltest.Seed(t, app.Fixture, kernel.CustomPages, own...)
	area := household.New(app.Kernel, new(household.Memory), app.Tell)
	layout := shell.Frame(shell.Areas{Household: area, Pages: pages.New(app.Kernel)})
	page := func(ctx context.Context, rc *router.Context) h.Node {
		return layout(ctx, rc, h.Main(h.H1(h.T("A page"))))
	}
	return app.Open(t, "/", "/", page, shell.Copy), area
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func using(t *testing.T, area household.API) household.Using {
	t.Helper()
	now, err := area.Using(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return now
}

var (
	ana = domain.Member{ID: "ana", Name: "Ana", Role: domain.RoleOwner, IsDefault: true}
	ben = domain.Member{ID: "ben", Name: "Ben", Role: domain.RoleAdmin}
)

func TestSomebodyElseTakesOver(t *testing.T) {
	s, area := frame(t, nil, ana, ben)
	if err := area.Use(t.Context(), "ana", ""); err != nil {
		t.Fatal(err)
	}
	s.Press("button", "Ana is using CashFlux")
	s.WaitFor("who it is", has(s, "Using it now"))
	s.Press("button", "This is me: Ben")
	s.WaitFor("the message", has(s, "Ben is using CashFlux"))
	s.WaitFor("the drawer to close", func() bool { return !has(s, "This is me")() })
	s.Find("button", "Ben is using CashFlux")
	if now := using(t, area).PersonID; now != "ben" {
		t.Errorf("%q is using the app", now)
	}
}

// A row keeps standing when its person gets another name, so its button has to say the new one.
func TestARenamedPersonIsCalledByTheNewName(t *testing.T) {
	s, area := frame(t, nil, ana, ben)
	if err := area.Use(t.Context(), "ana", ""); err != nil {
		t.Fatal(err)
	}
	s.Press("button", "Ana is using CashFlux")
	s.WaitFor("the people", has(s, "Using it now"))
	s.Find("button", "This is me: Ben")
	form, err := area.PersonForm(t.Context(), "ben")
	if err != nil {
		t.Fatal(err)
	}
	form.Edit.Name = "Benjamin"
	if _, err := area.EditPerson(t.Context(), form.Edit); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the new name", has(s, "Benjamin"))
	s.Find("button", "This is me: Benjamin")
}

func TestAPINIsAskedFor(t *testing.T) {
	s, area := frame(t, nil, ana, ben)
	for _, err := range []error{area.Use(t.Context(), "ana", ""), area.SetPIN(t.Context(), "ana", "", "2580"), area.Use(t.Context(), "ben", "")} {
		if err != nil {
			t.Fatal(err)
		}
	}
	s.Press("button", "Ben is using CashFlux")
	s.Press("button", "This is me: Ana")
	s.WaitFor("whose PIN it is", has(s, "PIN of Ana"))
	s.WaitFor("the caret in the PIN", focusOn(s, "PIN"))
	s.Press("button", "Back")
	s.WaitFor("the focus on the people", focusOn(s, "This is me: Ana"))
	s.Press("button", "This is me: Ana")
	s.WaitFor("the PIN again", has(s, "PIN of Ana"))
	s.Fill("PIN", "1111")
	s.Press("button", "This is me")
	s.WaitFor("the refusal", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	if now := using(t, area).PersonID; now != "ben" {
		t.Errorf("a wrong PIN let %q in", now)
	}
	s.Fill("PIN", "2580")
	s.Press("button", "This is me")
	s.WaitFor("the message", has(s, "Ana is using CashFlux"))
	if now := using(t, area).PersonID; now != "ana" {
		t.Errorf("%q is using the app", now)
	}
}

// Nobody was chosen and an owner has a PIN: the question comes by itself, once.
func TestLockedAsksWhoItIs(t *testing.T) {
	s, area := frame(t, nil, ana, ben)
	if err := area.SetPIN(t.Context(), "ana", "", "2580"); err != nil {
		t.Fatal(err)
	}
	if !using(t, area).Locked {
		t.Fatal("not locked")
	}
	s.WaitFor("the question", has(s, "Say who you are to add or change something."))
}

func TestAHouseholdOfOneIsNotAsked(t *testing.T) {
	s, _ := frame(t, nil, ana)
	s.WaitFor("the pages", func() bool { return len(s.QueryAll(`a[href="/transactions"]`)) > 0 })
	if has(s, "using CashFlux")() {
		t.Error("somebody who is alone is asked who they are")
	}
}

func TestYourPagesAreInTheMenu(t *testing.T) {
	s, _ := frame(t, []domain.CustomPage{{ID: "shop", Name: "Shop", Slug: "shop"}, {ID: "trip", Name: "Trip", Slug: "trip", Order: 1, Hidden: true}}, ana)
	s.Press("button", "All pages")
	s.WaitFor("the page Shop in the menu", func() bool { return len(s.QueryAll(`a[href="/p/shop"]`)) == 1 })
	if !has(s, "Your pages")() || has(s, "Trip")() {
		t.Error("the menu has to show the pages that are not hidden, under their own heading")
	}
	s, _ = frame(t, nil, ana)
	s.Press("button", "All pages")
	s.WaitFor("the menu", func() bool { return len(s.QueryAll(`a[href="/accounts"]`)) > 0 })
	if has(s, "Your pages")() {
		t.Error("an empty group is shown")
	}
}

func TestQuestionMarkShowsTheKeys(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, ana)
	layout := shell.Frame(shell.Areas{Household: household.New(app.Kernel, new(household.Memory), app.Tell), Pages: pages.New(app.Kernel)})
	var at atomic.Pointer[router.Context] // going somewhere draws the page from another goroutine
	s := app.Open(t, "/{page...}", "/", func(ctx context.Context, rc *router.Context) h.Node {
		at.Store(rc)
		return layout(ctx, rc, h.Main())
	}, shell.Copy)
	s.WaitFor("the pages", func() bool { return len(s.QueryAll(`a[href="/transactions"]`)) > 0 })
	s.DispatchDocumentEventData("keydown", testkit.EventData{Key: "?"})
	s.WaitFor("the keys", func() bool {
		now := at.Load().Location(rx.Untracked())
		return now.Path == "/help" && now.RawQuery == "view=keys"
	})
}

type countingHousehold struct {
	household.API
	usings atomic.Int64
}

func (c *countingHousehold) Using(ctx context.Context) (household.Using, error) {
	c.usings.Add(1)
	return c.API.Using(ctx)
}

type countingSettings struct {
	settings.API
	appearances atomic.Int64
	calendars   atomic.Int64
}

func (c *countingSettings) Appearance(ctx context.Context) (settings.Appearance, error) {
	c.appearances.Add(1)
	return c.API.Appearance(ctx)
}

func (c *countingSettings) Calendar(ctx context.Context) (settings.Calendar, error) {
	c.calendars.Add(1)
	return c.API.Calendar(ctx)
}

func TestShellReusesLookSpeakAndPersonReadsAcrossPageChanges(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, ana, ben)
	who := &countingHousehold{API: household.New(app.Kernel, new(household.Memory), app.Tell)}
	prefs := &countingSettings{API: settings.NewWithHost(app.Kernel, device{})}
	layout := shell.Frame(shell.Areas{Household: who, Pages: pages.New(app.Kernel), Settings: prefs})
	var at atomic.Pointer[router.Context]
	s := app.Open(t, "/{page...}", "/", func(ctx context.Context, rc *router.Context) h.Node {
		at.Store(rc)
		return h.Key(rc.Path, func(ctx context.Context, path string) h.Node {
			return layout(ctx, rc, h.Main(h.H1(h.T("Page "+path))))
		})
	}, shell.Copy)
	s.WaitFor("initial reads", func() bool {
		return who.usings.Load() >= 1 && prefs.appearances.Load() >= 1 && prefs.calendars.Load() >= 1
	})
	baseUsing, baseLook, baseCal := who.usings.Load(), prefs.appearances.Load(), prefs.calendars.Load()

	// Page changes without commits must not re-run Using, Appearance or Calendar.
	for _, next := range []string{"/accounts", "/budgets", "/"} {
		at.Load().Navigate(next)
		s.WaitFor("page "+next, has(s, "Page "+next))
	}
	if got := who.usings.Load(); got != baseUsing {
		t.Errorf("Using after page changes = %d, want %d", got, baseUsing)
	}
	if got := prefs.appearances.Load(); got != baseLook {
		t.Errorf("Appearance after page changes = %d, want %d", got, baseLook)
	}
	if got := prefs.calendars.Load(); got != baseCal {
		t.Errorf("Calendar after page changes = %d, want %d", got, baseCal)
	}

	// Opening the people drawer mounts its portal on demand.
	before := len(s.QueryAll(`[role="dialog"]`))
	s.Press("button", "Who is using CashFlux?")
	s.WaitFor("people drawer", has(s, "This is me"))
	if got := len(s.QueryAll(`[role="dialog"]`)); got != before+1 {
		t.Errorf("drawers after opening the one with people = %d, want %d", got, before+1)
	}

	// A settings commit refreshes Appearance and Calendar, and switching person refreshes Using.
	if _, err := prefs.SetLook(t.Context(), settings.Look{Corners: settings.CornersRound}); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("refreshed look", func() bool { return prefs.appearances.Load() == baseLook+1 && prefs.calendars.Load() == baseCal+1 })
	if err := who.Use(t.Context(), "ben", ""); err != nil {
		t.Fatal(err)
	}
	s.Find("button", "Ben is using CashFlux")
}

type lockDevice struct {
	settings.Host
	on     bool
	locked atomic.Int32
}

func (l *lockDevice) LockStatus(context.Context) (settings.LockStatus, error) {
	return settings.LockStatus{On: l.on}, nil
}

func (l *lockDevice) Unlock(context.Context, string) error { return nil }

func (l *lockDevice) LockNow(context.Context) error {
	l.locked.Add(1)
	return nil
}

// Lock now is offered in the person menu only while a lock is on, and asks before dropping unsaved input.
func TestLockNowInThePersonMenu(t *testing.T) {
	open := func(t *testing.T, on, unsaved bool, people ...domain.Member) (*webuitest.Screen, *lockDevice, *rx.Signal[bool]) {
		t.Helper()
		app := webuitest.New(t)
		kerneltest.Seed(t, app.Fixture, kernel.Members, people...)
		dev := &lockDevice{on: on}
		draft := rx.New(unsaved)
		area := household.New(app.Kernel, new(household.Memory), app.Tell)
		if err := area.Use(t.Context(), people[0].ID, ""); err != nil {
			t.Fatal(err)
		}
		layout := shell.Frame(shell.Areas{
			Household: area,
			Pages:     pages.New(app.Kernel),
			Settings:  settings.NewWithHost(app.Kernel, dev),
			Gate:      dev,
		})
		s := app.Open(t, "/", "/", func(ctx context.Context, rc *router.Context) h.Node {
			return layout(ctx, rc, h.If(func(*rx.Track) bool { return true }, func(ctx context.Context) h.Node {
				design.GuardDirty(ctx, draft.Get)
				return h.Main(h.H1(h.T("A page")))
			}))
		}, shell.Copy)
		s.WaitFor("the page", has(s, "A page"))
		return s, dev, draft
	}

	t.Run("no lock", func(t *testing.T) {
		s, _, _ := open(t, false, false, ana, ben)
		s.Press("button", "Ana is using CashFlux")
		s.WaitFor("who it is", has(s, "Using it now"))
		if has(s, "Lock now")() {
			t.Error("Lock now is offered without a lock")
		}
	})

	t.Run("locks at once when nothing is unsaved", func(t *testing.T) {
		s, dev, _ := open(t, true, false, ana, ben)
		s.Press("button", "Ana is using CashFlux")
		s.WaitFor("lock now", has(s, "Lock now"))
		s.Press("button", "Lock now")
		s.WaitFor("locked", func() bool { return dev.locked.Load() == 1 })
	})

	t.Run("asks first when a form has unsaved text", func(t *testing.T) {
		s, dev, _ := open(t, true, true, ana, ben)
		s.Press("button", "Ana is using CashFlux")
		s.WaitFor("lock now", has(s, "Lock now"))
		s.Press("button", "Lock now")
		s.WaitFor("the question", has(s, "Lock without saving what you typed?"))
		if dev.locked.Load() != 0 {
			t.Fatal("it locked without asking")
		}
		s.Press("button", "Stay open")
		s.WaitFor("question closed", func() bool { return !has(s, "Lock without saving what you typed?")() })
		if dev.locked.Load() != 0 {
			t.Fatal("it locked after Stay open")
		}
		s.Press("button", "Ana is using CashFlux")
		s.WaitFor("lock now again", has(s, "Lock now"))
		s.Press("button", "Lock now")
		s.WaitFor("the question again", has(s, "Lock without saving what you typed?"))
		s.Press("button", "Lock without saving")
		s.WaitFor("locked after confirming", func() bool { return dev.locked.Load() == 1 })
	})

	t.Run("available for a household of one when a lock is on", func(t *testing.T) {
		s, dev, _ := open(t, true, false, ana)
		s.WaitFor("the person button", func() bool { return len(s.QueryAll(`#person`)) == 1 })
		s.Press("button", "Ana is using CashFlux")
		s.WaitFor("lock now", has(s, "Lock now"))
		if has(s, "This is me")() {
			t.Error("a household of one is asked to switch people")
		}
		s.Press("button", "Lock now")
		s.WaitFor("locked", func() bool { return dev.locked.Load() == 1 })
	})
}

func TestPersonRowsKeepStatusAndActionInline(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, ana, ben)
	dev := &lockDevice{on: true}
	area := household.New(app.Kernel, new(household.Memory), app.Tell)
	if err := area.Use(t.Context(), "ana", ""); err != nil {
		t.Fatal(err)
	}
	layout := shell.Frame(shell.Areas{
		Household: area,
		Pages:     pages.New(app.Kernel),
		Settings:  settings.NewWithHost(app.Kernel, dev),
		Gate:      dev,
	})
	s := app.Open(t, "/", "/", func(ctx context.Context, rc *router.Context) h.Node {
		return layout(ctx, rc, h.Main(h.H1(h.T("A page"))))
	}, shell.Copy)
	s.Press("button", "Ana is using CashFlux")
	s.WaitFor("people list", func() bool { return len(s.QueryAll(`li[data-person]`)) == 2 })
	if got := len(s.QueryAll(`[data-under-title]`)); got != 0 {
		t.Errorf("person rows placed action under title (%d elements)", got)
	}
	if got := len(s.QueryAll(`li[data-person="ana"] [data-tone="success"]`)); got != 1 {
		t.Errorf("active person row success chip count = %d, want 1", got)
	}
	if got := len(s.QueryAll(`li[data-person="ben"] button`)); got != 1 {
		t.Errorf("inactive person row button count = %d, want 1", got)
	}
	if got := len(s.QueryAll(`[data-divided="true"] #lock-now`)); got != 1 {
		t.Errorf("divided lock row count = %d, want 1", got)
	}
}

// Who is using the app is read after the bar is drawn, and a name is as wide as it is. To the right of
// Search it pushed that away while somebody reached for it.
func TestTheNameOfThePersonMovesNoOtherButton(t *testing.T) {
	s, _ := frame(t, nil, ana, ben)
	s.WaitFor("the person", func() bool { return len(s.QueryAll("#person")) == 1 })
	if html := s.HTML(); strings.Index(html, `id="person"`) > strings.Index(html, `id="find"`) {
		t.Error("the button with the person stands after Search")
	}
}

// Below the rail breakpoint, "All pages" shares the top bar, so the person button stays icon-only
// like Search; otherwise a long Spanish label wraps the bar onto two lines at 768 px.
func TestPersonButtonIsIconOnlyBesideAllPages(t *testing.T) {
	s, _ := frame(t, nil, ana, ben)
	s.WaitFor("the person and all-pages buttons", func() bool {
		return len(s.QueryAll("#person")) == 1 && len(s.QueryAll("#all-pages")) == 1
	})
	btn := s.QueryAll("#person")[0]
	if got := strings.TrimSpace(btn.Text()); got != "" {
		t.Errorf("person button beside All pages shows label %q, want icon-only with aria-label", got)
	}
	if label, ok := btn.Attr("aria-label"); !ok || label != "Who is using CashFlux?" {
		t.Errorf("person button aria-label = %q (%v), want %q", label, ok, "Who is using CashFlux?")
	}
}

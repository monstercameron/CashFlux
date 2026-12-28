// SPDX-License-Identifier: MIT

package menu_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/menu"
)

type home struct {
	*kerneltest.Fixture
	menu.API
	t *testing.T
}

func open(t *testing.T) home {
	t.Helper()
	f := kerneltest.New(t)
	f.Identity.Become(domain.RoleAdmin)
	return home{f, menu.New(f.Kernel), t}
}

func (h home) now() menu.Menu {
	h.t.Helper()
	m, err := h.Menu(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	return m
}

func (h home) must(_ kernel.Receipt, err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h home) group(id string) menu.Group {
	h.t.Helper()
	all := h.now().Groups
	at := slices.IndexFunc(all, func(g menu.Group) bool { return g.ID == id })
	if at < 0 {
		h.t.Fatalf("no group %q", id)
	}
	return all[at]
}

func groups(m menu.Menu) string {
	var out []string
	for _, g := range m.Groups {
		out = append(out, g.ID)
	}
	return strings.Join(out, " ")
}

func entries(all []menu.Entry) string {
	var out []string
	for _, e := range all {
		id := e.ID
		if e.Hidden {
			id = "(" + id + ")"
		}
		out = append(out, id)
	}
	return strings.Join(out, " ")
}

const plan = "budgets goals allocate debt plan planning events"

func TestTheMenuBeginsAsCashFluxHasIt(t *testing.T) {
	h := open(t)
	m := h.now()
	if groups(m) != "daily plan understand own organize setup" || m.Arranged || m.Hidden != 0 || !m.CanEdit || len(m.Favourites) != 0 {
		t.Errorf("%s, %+v", groups(m), m)
	}
	if got := entries(m.Groups[1].Entries); got != plan {
		t.Error(got)
	}
}

// The menu that is drawn before a household is read is the one that comes after it.
func TestTheStandardMenuIsTheOneThatIsRead(t *testing.T) {
	read := open(t).now().Groups
	if got := menu.Standard(); !reflect.DeepEqual(got, read) {
		t.Errorf("got %+v, want %+v", got, read)
	}
}

func TestHidingAnEntryAndAGroup(t *testing.T) {
	h := open(t)
	h.must(h.Hide(t.Context(), menu.Place{Group: "plan", Entry: "debt"}, true))
	if got := entries(h.group("plan").Entries); got != "budgets goals allocate (debt) plan planning events" {
		t.Error(got)
	}
	h.must(h.Hide(t.Context(), menu.Place{Group: "understand"}, true))
	if m := h.now(); m.Hidden != 6 || !m.Groups[2].Hidden || !m.Arranged {
		t.Errorf("%d hidden, %+v", m.Hidden, m.Groups[2])
	}
	h.must(h.ShowAll(t.Context(), "understand"))
	if m := h.now(); m.Hidden != 1 || m.Groups[2].Hidden {
		t.Errorf("%d hidden after one group", m.Hidden)
	}
	h.must(h.Hide(t.Context(), menu.Place{Group: "daily"}, true))
	h.must(h.ShowAll(t.Context(), ""))
	if m := h.now(); m.Hidden != 0 || m.Arranged {
		t.Errorf("%d hidden after all, arranged %v", m.Hidden, m.Arranged)
	}
	if len(h.Store.Dump()["appkv"]) != 0 {
		t.Error("a menu as CashFlux has it is stored")
	}
}

func TestFavourites(t *testing.T) {
	h := open(t)
	goals, about := menu.Place{Group: "plan", Entry: "goals"}, menu.Place{Group: "setup", Entry: "about"}
	h.must(h.Favourite(t.Context(), about, true))
	h.must(h.Favourite(t.Context(), goals, true))
	h.must(h.Favourite(t.Context(), goals, true))
	h.must(h.Favourite(t.Context(), menu.Place{Group: "setup"}, true))
	m := h.now()
	if entries(m.Favourites) != "about goals" || groups(m) != "setup daily plan understand own organize" || !m.Groups[0].Favourite {
		t.Errorf("%s in %s", entries(m.Favourites), groups(m))
	}
	h.must(h.Favourite(t.Context(), about, false))
	h.must(h.Favourite(t.Context(), menu.Place{Group: "setup"}, false))
	if m := h.now(); entries(m.Favourites) != "goals" || groups(m) != "daily plan understand own organize setup" {
		t.Errorf("%s in %s", entries(m.Favourites), groups(m))
	}
}

func TestMoving(t *testing.T) {
	h := open(t)
	h.must(h.Move(t.Context(), menu.Place{Group: "plan", Entry: "events"}, "goals"))
	h.must(h.Move(t.Context(), menu.Place{Group: "plan", Entry: "budgets"}, "events"))
	if got := entries(h.group("plan").Entries); got != "events budgets goals allocate debt plan planning" {
		t.Error(got)
	}
	h.must(h.Favourite(t.Context(), menu.Place{Group: "setup"}, true))
	h.must(h.Move(t.Context(), menu.Place{Group: "understand"}, "daily"))
	if got := groups(h.now()); got != "setup understand daily plan own organize" {
		t.Error(got)
	}
	h.must(h.Arrange(t.Context(), "plan", menu.Tiles))
	if h.group("plan").Layout != menu.Tiles {
		t.Error("the layout is not kept")
	}
	h.must(h.Reset(t.Context()))
	if m := h.now(); m.Arranged || groups(m) != "daily plan understand own organize setup" {
		t.Error("the menu is not as CashFlux has it")
	}
}

func TestMovingFavourites(t *testing.T) {
	h := open(t)
	h.must(h.Favourite(t.Context(), menu.Place{Group: "daily", Entry: "dashboard"}, true))
	h.must(h.Favourite(t.Context(), menu.Place{Group: "plan", Entry: "budgets"}, true))
	h.must(h.Favourite(t.Context(), menu.Place{Group: "plan", Entry: "goals"}, true))
	favs := func() string { return entries(h.now().Favourites) }
	if got := favs(); got != "dashboard budgets goals" {
		t.Fatalf("start = %q", got)
	}
	before := h.Store.Dump()
	receipt, err := h.Move(t.Context(), menu.Place{Group: "favourites", Entry: "plan.goals"}, "daily.dashboard")
	if err != nil {
		t.Fatal(err)
	}
	if got := favs(); got != "goals dashboard budgets" {
		t.Fatalf("after move up = %q", got)
	}
	if _, err := h.Undo(t.Context(), receipt); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if got := favs(); got != "dashboard budgets goals" {
		t.Errorf("after Undo = %q", got)
	}
	if !reflect.DeepEqual(h.Store.Dump(), before) {
		t.Error("Undo did not restore the store exactly")
	}
	h.must(h.Move(t.Context(), menu.Place{Group: "favourites", Entry: "daily.dashboard"}, "plan.goals"))
	if got := favs(); got != "budgets goals dashboard" {
		t.Errorf("after move down = %q", got)
	}
	if _, err := h.Move(t.Context(), menu.Place{Group: "favourites", Entry: "daily.dashboard"}, "plan.missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("missing neighbour = %v, want ErrNotFound", err)
	}
}

var mine = menu.Draft{ID: "g1", Name: " Fri\x00day\n", Layout: menu.Tiles, Entries: []menu.DraftEntry{
	{ID: "budgets"}, {ID: "x1", Name: "My\nbank", Address: " bank.example/login"}, {ID: "x2", Name: "Late bills", Address: "/recurring?view=late"}, {ID: "budgets"},
}}

func TestAGroupOfOnesOwn(t *testing.T) {
	h := open(t)
	h.must(h.AddGroup(t.Context(), mine))
	g := h.group("g1")
	if m := h.now(); groups(m) != "g1 daily plan understand own organize setup" || !g.Own || g.Name != "Friday" || g.Layout != menu.Tiles || entries(g.Entries) != "budgets x1 x2" {
		t.Errorf("%s %+v", groups(m), g)
	}
	if e := g.Entries[1]; e.Page || e.Address != "https://bank.example/login" || e.Name != "My bank" || g.Entries[0].Address != "/budgets" {
		t.Errorf("%+v", g.Entries)
	}
	if got := entries(h.group("plan").Entries); got != plan {
		t.Errorf("a page left its place: %s", got)
	}
	h.must(h.Hide(t.Context(), menu.Place{Group: "g1", Entry: "x1"}, true))
	h.must(h.Favourite(t.Context(), menu.Place{Group: "g1", Entry: "x2"}, true))
	changed := mine
	changed.Name, changed.Entries = "Weekend", []menu.DraftEntry{mine.Entries[1], {ID: "goals"}}
	h.must(h.EditGroup(t.Context(), changed))
	if m := h.now(); h.group("g1").Name != "Weekend" || entries(h.group("g1").Entries) != "(x1) goals" || len(m.Favourites) != 0 {
		t.Errorf("%+v", h.group("g1"))
	}
	h.must(h.Favourite(t.Context(), menu.Place{Group: "g1", Entry: "goals"}, true))
	h.must(h.RemoveGroup(t.Context(), "g1"))
	if m := h.now(); m.Arranged {
		t.Errorf("something is left: %+v", m)
	}
}

func TestWhatAGroupCannotBe(t *testing.T) {
	h := open(t)
	h.must(h.AddGroup(t.Context(), mine))
	one := []menu.DraftEntry{{ID: "goals"}}
	link := func(name, address string) []menu.DraftEntry {
		return []menu.DraftEntry{{ID: "x", Name: name, Address: address}}
	}
	var many []menu.DraftEntry
	for range 41 {
		many = append(many, menu.DraftEntry{ID: kernel.NewID(), Name: "A", Address: "/a"})
	}
	for name, c := range map[string]struct {
		draft       menu.Draft
		field, code string
	}{
		"no name":       {menu.Draft{Entries: one}, "name", menu.ProblemName},
		"unseen":        {menu.Draft{Name: "\u200b", Entries: one}, "name", menu.ProblemName},
		"unseen link":   {menu.Draft{Name: "A", Entries: link("\u200b", "/goals")}, "entries.0.name", menu.ProblemName},
		"a taken name":  {menu.Draft{Name: "friday", Entries: one}, "name", menu.ProblemName},
		"a long name":   {menu.Draft{Name: strings.Repeat("ä", 41), Entries: one}, "name", menu.ProblemLong},
		"empty":         {menu.Draft{Name: "A"}, "entries", menu.ProblemEmpty},
		"too many":      {menu.Draft{Name: "A", Entries: many}, "entries", menu.ProblemMany},
		"no layout":     {menu.Draft{Name: "A", Entries: one, Layout: "spiral"}, "layout", menu.ProblemLayout},
		"nameless link": {menu.Draft{Name: "A", Entries: link(" ", "/goals")}, "entries.0.name", menu.ProblemName},
		"long link":     {menu.Draft{Name: "A", Entries: link(strings.Repeat("a", 41), "/goals")}, "entries.0.name", menu.ProblemLong},
		"long address":  {menu.Draft{Name: "A", Entries: link("A", "/"+strings.Repeat("a", 500))}, "entries.0.address", menu.ProblemLong},
		"script":        {menu.Draft{Name: "A", Entries: link("A", "javascript:alert(1)")}, "entries.0.address", menu.ProblemAddress},
		"data":          {menu.Draft{Name: "A", Entries: link("A", "data:text/html,x")}, "entries.0.address", menu.ProblemAddress},
		"plain http":    {menu.Draft{Name: "A", Entries: link("A", "http://bank.example")}, "entries.0.address", menu.ProblemAddress},
		"another site":  {menu.Draft{Name: "A", Entries: link("A", "//bank.example")}, "entries.0.address", menu.ProblemAddress},
		"a backslash":   {menu.Draft{Name: "A", Entries: link("A", `/\bank.example`)}, "entries.0.address", menu.ProblemAddress},
		"a password":    {menu.Draft{Name: "A", Entries: link("A", "https://me:secret@bank.example")}, "entries.0.address", menu.ProblemAddress},
		"words":         {menu.Draft{Name: "A", Entries: link("A", "my bank")}, "entries.0.address", menu.ProblemAddress},
	} {
		c.draft.ID = "g2"
		_, err := h.AddGroup(t.Context(), c.draft)
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Field != c.field || invalid.Problems[0].Code != c.code {
			t.Errorf("%s: %v", name, err)
		}
	}
	for i := range 19 {
		h.must(h.AddGroup(t.Context(), menu.Draft{ID: kernel.NewID(), Name: strings.Repeat("a", i+1), Entries: one}))
	}
	if _, err := h.AddGroup(t.Context(), menu.Draft{ID: "g2", Name: "One more", Entries: one}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("a group too many: %v", err)
	}
	h.must(h.EditGroup(t.Context(), mine))
	if _, err := h.Arrange(t.Context(), "plan", "spiral"); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("a layout that is none: %v", err)
	}
}

func TestWhatIsNotThere(t *testing.T) {
	h := open(t)
	for name, do := range map[string]func(context.Context) (kernel.Receipt, error){
		"hide a group": func(ctx context.Context) (kernel.Receipt, error) { return h.Hide(ctx, menu.Place{Group: "x"}, true) },
		"hide an entry": func(ctx context.Context) (kernel.Receipt, error) {
			return h.Hide(ctx, menu.Place{Group: "plan", Entry: "about"}, true)
		},
		"in no group": func(ctx context.Context) (kernel.Receipt, error) {
			return h.Hide(ctx, menu.Place{Group: "x", Entry: "about"}, true)
		},
		"show":         func(ctx context.Context) (kernel.Receipt, error) { return h.ShowAll(ctx, "x") },
		"move a group": func(ctx context.Context) (kernel.Receipt, error) { return h.Move(ctx, menu.Place{Group: "x"}, "plan") },
		"move nowhere": func(ctx context.Context) (kernel.Receipt, error) { return h.Move(ctx, menu.Place{Group: "plan"}, "x") },
		"arrange":      func(ctx context.Context) (kernel.Receipt, error) { return h.Arrange(ctx, "x", menu.Tiles) },
		"edit":         func(ctx context.Context) (kernel.Receipt, error) { return h.EditGroup(ctx, mine) },
		"edit ours":    func(ctx context.Context) (kernel.Receipt, error) { return h.EditGroup(ctx, menu.Draft{ID: "plan"}) },
		"remove ours":  func(ctx context.Context) (kernel.Receipt, error) { return h.RemoveGroup(ctx, "plan") },
	} {
		if _, err := do(t.Context()); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := h.AddGroup(t.Context(), menu.Draft{Name: "A"}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("without an ID: %v", err)
	}
	h.must(h.AddGroup(t.Context(), mine))
	if _, err := h.AddGroup(t.Context(), mine); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("twice: %v", err)
	}
}

func TestEachMemberHasAMenu(t *testing.T) {
	h := open(t)
	h.must(h.Hide(t.Context(), menu.Place{Group: "plan"}, true))
	h.Identity.Become(domain.RoleOwner)
	if h.now().Arranged {
		t.Error("somebody else's menu changed")
	}
	h.Identity.BecomeUnread()
	if m := h.now(); m.CanEdit || len(m.Groups) == 0 {
		t.Errorf("without a member: %+v", m)
	}
	if _, err := h.Reset(t.Context()); err == nil {
		t.Error("nobody can change the menu")
	}
}

// What is stored follows the pages there are: a page that is gone leaves, and one that is new comes last.
func TestTheMenuFollowsThePages(t *testing.T) {
	h := open(t)
	kerneltest.Seed(t, h.Fixture, kernel.CustomPages, domain.CustomPage{ID: "p", Slug: "side", Name: "Side"}, domain.CustomPage{ID: "q", Slug: "gone", Name: "Gone", Hidden: true})
	if own := h.group("own"); len(own.Entries) != 1 || own.Entries[0].Address != "/p/side" || own.Entries[0].Name != "Side" || !own.Entries[0].Made {
		t.Errorf("%+v", own)
	}
	member := h.Kernel.Actor().MemberID
	h.Store.Write(t, "appkv", "cashflux:nav-menu:"+member, `{"groups":[`+
		`{"id":"plan","entries":[{"id":"goals"},{"id":"budgets"},{"id":"lost"},{"id":"goals"},{"id":"about"}]},{"id":"plan"},{"id":"old"},`+
		`{"id":"g","own":true,"name":"G","entries":[{"id":"lost"},{"id":"about"},{"id":"own-p"},{"id":"x","name":"X","address":"/x"}]}],`+
		`"favourites":[{"Group":"g","Entry":"lost"},{"Group":"g","Entry":"own-p"}]}`)
	m := h.now()
	if groups(m) != "daily plan g understand own organize setup" || entries(m.Groups[1].Entries) != "goals budgets allocate debt plan planning events" ||
		entries(m.Groups[2].Entries) != "about own-p x" || entries(m.Favourites) != "own-p" {
		t.Errorf("%s: %s, %s, %s", groups(m), entries(m.Groups[1].Entries), entries(m.Groups[2].Entries), entries(m.Favourites))
	}
	h.Store.Write(t, "appkv", "cashflux:nav-menu:"+member, `{"groups":7}`)
	// Without any page in the menu nobody could go anywhere. It is as CashFlux arranged it.
	if m, err := h.Menu(t.Context()); err != nil || len(m.Groups) == 0 {
		t.Errorf("a menu that nobody can read leaves none: %+v, %v", m, err)
	}
}

// Somebody arranged the menu before CashFlux moved pages to other groups. Every page is still in it once, what
// was hidden is hidden, what was marked is marked, and a new group stands where CashFlux has it.
func TestAnArrangedMenuKeepsPagesThatMoved(t *testing.T) {
	h := open(t)
	h.Store.Write(t, "appkv", "cashflux:nav-menu:"+h.Kernel.Actor().MemberID, `{"groups":[`+
		`{"id":"daily","entries":[{"id":"dashboard"},{"id":"transactions"},{"id":"accounts"},{"id":"recurring"},{"id":"todo"},{"id":"household"}]},`+
		`{"id":"understand","hidden":true,"entries":[{"id":"reports"},{"id":"networth"},{"id":"investments"},{"id":"health"},{"id":"plan"},{"id":"assistant"}]},`+
		`{"id":"plan","entries":[{"id":"events"},{"id":"budgets"},{"id":"goals"},{"id":"allocate"},{"id":"debt"},{"id":"planning"}]},{"id":"own"},`+
		`{"id":"setup","entries":[{"id":"categories"},{"id":"rules","hidden":true},{"id":"documents"},{"id":"artifacts"},{"id":"studio"},{"id":"activity"},{"id":"settings"},{"id":"help"},{"id":"about","hidden":true}]}],`+
		`"favourites":[{"Group":"setup","Entry":"documents"},{"Group":"plan","Entry":"goals"}]}`)
	check := func(when string) {
		t.Helper()
		m := h.now()
		if got := groups(m); got != "daily understand plan own organize setup" {
			t.Errorf("%s: %s", when, got)
		}
		for id, want := range map[string]string{
			"plan": "events budgets goals allocate debt planning (plan)", "understand": "reports networth investments health assistant",
			"organize": "documents categories (rules) artifacts activity", "setup": "studio settings help (about)",
		} {
			if got := entries(h.group(id).Entries); got != want {
				t.Errorf("%s: %s has %s, want %s", when, id, got, want)
			}
		}
		if got := entries(m.Favourites); got != "documents goals" {
			t.Errorf("%s: marked are %s", when, got)
		}
	}
	check("as it was stored")
	h.must(h.Hide(t.Context(), menu.Place{Group: "daily", Entry: "todo"}, true))
	check("after a change")
}

// SPDX-License-Identifier: MIT

package household_test

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func (h *home) using(t *testing.T) household.Using {
	t.Helper()
	u, err := h.Using(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// asking lists who needs a PIN.
func asking(u household.Using) string {
	var out []string
	for _, p := range u.People {
		if p.AsksPIN {
			out = append(out, p.ID)
		}
	}
	return strings.Join(out, " ")
}

func (h *home) must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestChoosingWhoUsesTheApp(t *testing.T) {
	h := open(t)
	ctx := t.Context()
	u := h.using(t)
	if u.PersonID != "" || u.Locked || len(u.People) != 3 || u.People[2].Role != domain.RoleViewer {
		t.Fatalf("at first %+v", u)
	}
	h.must(t, h.Use(ctx, "ana", ""))
	h.must(t, h.SetPIN(ctx, "ana", "", "4711"))
	h.must(t, h.SetPIN(ctx, "ben", "", "9034"))
	same(t, "an owner asks for nobody's PIN", asking(h.using(t)), "")
	h.must(t, h.Use(ctx, "ben", ""))
	same(t, "ben", h.using(t).PersonID, "ben")
	same(t, "from ben", asking(h.using(t)), "ana")
	refused(t, h.Use(ctx, "ana", ""), "pin pinWrong")
	refused(t, h.Use(ctx, "ana", "9034"), "pin pinWrong")
	same(t, "still ben", h.using(t).PersonID, "ben")
	h.must(t, h.Use(ctx, "cleo", ""))
	h.must(t, h.Use(ctx, "ana", "4711"))
	same(t, "changes", h.changes, []string{"household.use", "household.setPIN", "household.setPIN", "household.use", "household.use", "household.use"})
	if err := h.Use(ctx, "eve", ""); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a stranger: %v", err)
	}
}

// Leaving the choice open is no way around an owner's PIN.
func TestNobodyChosen(t *testing.T) {
	h := open(t)
	ctx := t.Context()
	h.must(t, h.SetPIN(ctx, "cleo", "", "9034"))
	same(t, "a PIN of somebody else locks nothing", h.using(t).Locked, false)
	refused(t, h.ClearPIN(ctx, "cleo", ""), "present pinWrong")
	h.must(t, h.SetPIN(ctx, "ana", "", "4711"))
	if u := h.using(t); !u.Locked || asking(u) != "ana cleo" {
		t.Errorf("locked %+v", u)
	}
	for _, err := range []error{h.SetPIN(ctx, "ben", "", "4711"), h.ClearPIN(ctx, "ana", "4711")} {
		if !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("nobody may do that: %v", err)
		}
	}
}

// Of a PIN only its fingerprint is kept, with how it was made and a salt, and nothing beside them. Looking for the
// digits of the PIN in it would fail by chance: a fingerprint can hold any four digits.
var (
	keptPIN  = regexp.MustCompile(`^argon2id\$2\$19456\$1\$[0-9a-f]{64}$`)
	keptSalt = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

func TestPINs(t *testing.T) {
	h := open(t)
	ctx := t.Context()
	h.must(t, h.Use(ctx, "ana", ""))
	refused(t, h.SetPIN(ctx, "ana", "", "471"), "pin pinShort")
	refused(t, h.SetPIN(ctx, "ana", "", "1234"), "pin pinSimple")
	h.must(t, h.SetPIN(ctx, "ana", "", "4711"))
	pins, _ := h.device.PINs()
	if kept := pins["ana"]; !keptPIN.MatchString(kept.Hash) || !keptSalt.MatchString(kept.Salt) {
		t.Errorf("kept %+v", kept)
	}
	details := func(id string) household.PersonDetails {
		d, err := h.Open(ctx, id)
		h.must(t, err)
		return *d.Person
	}
	if p := details("ana"); !p.HasPIN || !p.CanSetPIN || !p.AsksPIN {
		t.Errorf("ana %v %v %v", p.HasPIN, p.CanSetPIN, p.AsksPIN)
	}
	refused(t, h.SetPIN(ctx, "ana", "", "9034"), "present pinWrong")
	refused(t, h.ClearPIN(ctx, "ana", "9034"), "present pinWrong")
	h.must(t, h.SetPIN(ctx, "ana", "4711", "9034"))

	// Ben sets his own and nobody else's. When he forgets it, Ana replaces it.
	h.must(t, h.Use(ctx, "ben", ""))
	h.must(t, h.SetPIN(ctx, "ben", "", "5820"))
	if p := details("ana"); !p.HasPIN || p.CanSetPIN || p.AsksPIN {
		t.Errorf("ana from ben %v %v %v", p.HasPIN, p.CanSetPIN, p.AsksPIN)
	}
	if err := h.SetPIN(ctx, "ana", "9034", "4711"); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("somebody else's: %v", err)
	}
	h.must(t, h.Use(ctx, "ana", "9034"))
	if p := details("ben"); !p.HasPIN || !p.CanSetPIN || p.AsksPIN {
		t.Errorf("ben from ana %v %v %v", p.HasPIN, p.CanSetPIN, p.AsksPIN)
	}
	h.must(t, h.SetPIN(ctx, "ben", "", "6931"))
	h.must(t, h.ClearPIN(ctx, "ana", "9034"))
	same(t, "ana has none", details("ana").HasPIN, false)
	if err := h.SetPIN(ctx, "eve", "", "4711"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a stranger: %v", err)
	}
}

// Five wrong tries are free. After that each one costs time, whichever way it was made.
func TestTooManyWrongPINs(t *testing.T) {
	h := open(t)
	ctx := t.Context()
	h.must(t, h.Use(ctx, "ana", ""))
	h.must(t, h.SetPIN(ctx, "ana", "", "4711"))
	h.must(t, h.SetPIN(ctx, "ben", "", "9034"))
	h.must(t, h.Use(ctx, "ben", ""))
	waits := func(err error, minutes int) {
		t.Helper()
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || invalid.Problems[0].Code != household.ProblemPINWait || invalid.Problems[0].Args[0] != minutes {
			t.Fatalf("got %v, want %d minutes", err, minutes)
		}
	}
	wrong := func() { t.Helper(); refused(t, h.Use(ctx, "ana", "0815"), "pin pinWrong") }
	later := func(d time.Duration) { h.Clock.Set(h.Clock.Now().Add(d)) }
	for range 5 {
		refused(t, h.Use(ctx, "ana", ""), "pin pinWrong")
		wrong()
	}
	waits(h.Use(ctx, "ana", "4711"), 1)
	h.must(t, h.SetPIN(ctx, "ben", "9034", "5820")) // Another PIN has tries of its own.
	later(59 * time.Second)
	waits(h.Use(ctx, "ana", "4711"), 1)
	later(time.Second)
	for _, minutes := range []int{2, 4, 8, 16, 32, 60, 60} {
		wrong()
		waits(h.Use(ctx, "ana", "4711"), minutes)
		later(time.Duration(minutes) * time.Minute)
	}
	h.must(t, h.Use(ctx, "ana", "4711"))
	pins, _ := h.device.PINs()
	if kept := pins["ana"]; kept.Wrong != 0 || !kept.LastWrong.IsZero() {
		t.Errorf("the right PIN starts anew: %+v", kept)
	}

	for range 5 {
		refused(t, h.ClearPIN(ctx, "ana", "0815"), "present pinWrong")
	}
	waits(h.SetPIN(ctx, "ana", "4711", "2580"), 1)
	h.Clock.Set(h.Clock.Now().AddDate(-1, 0, 0)) // The clock was wrong before.
	h.must(t, h.ClearPIN(ctx, "ana", "4711"))
	h.must(t, h.SetPIN(ctx, "ana", "", "4711"))
	h.device.keep = errors.New("full")
	if err := h.ClearPIN(ctx, "ana", "0815"); !errors.Is(err, h.device.keep) {
		t.Errorf("a try that cannot be counted: %v", err)
	}
}

// A PIN from an older version works, and is kept the way it is done today from then on.
func TestAnOldPIN(t *testing.T) {
	h := open(t)
	h.must(t, h.device.Memory.KeepPINs(map[string]household.PIN{"ana": {Hash: applock.HashPasscodePBKDF2("4711", "salt"), Salt: "salt"}}))
	h.device.keep = errors.New("full")
	if err := h.Use(t.Context(), "ana", "4711"); !errors.Is(err, h.device.keep) {
		t.Errorf("not kept: %v", err)
	}
	h.device.keep = nil
	h.must(t, h.Use(t.Context(), "ana", "4711"))
	pins, _ := h.device.PINs()
	if !strings.HasPrefix(pins["ana"].Hash, "argon2") {
		t.Errorf("kept %+v", pins["ana"])
	}
	h.must(t, h.device.Memory.KeepPINs(map[string]household.PIN{"ana": {Hash: "?", Salt: "salt"}}))
	h.must(t, h.device.Memory.Choose("ben"))
	var invalid *kernel.InvalidError
	if err := h.Use(t.Context(), "ana", "4711"); err == nil || errors.As(err, &invalid) {
		t.Errorf("a PIN that cannot be read: %v", err)
	}
}

// PINs that cannot be read are never taken for no PINs.
func TestADeviceThatFails(t *testing.T) {
	broken := errors.New("broken")
	for name, breaks := range map[string]func(*device){
		"pins": func(d *device) { d.pins = broken }, "chosen": func(d *device) { d.chosen = broken },
	} {
		h := open(t)
		breaks(h.device)
		_, using := h.Using(t.Context())
		_, open := h.Open(t.Context(), "ana")
		for what, err := range map[string]error{"using": using, "open": open, "use": h.Use(t.Context(), "ana", ""), "set": h.SetPIN(t.Context(), "ana", "", "4711")} {
			if !errors.Is(err, broken) {
				t.Errorf("%s: %s: %v", name, what, err)
			}
		}
	}
	h := open(t)
	h.device.choose, h.device.keep = broken, broken
	for _, err := range []error{h.Use(t.Context(), "ana", ""), h.SetPIN(t.Context(), "ana", "", "4711")} {
		if !errors.Is(err, broken) {
			t.Errorf("not kept: %v", err)
		}
	}
	same(t, "nobody is told", h.changes, nil)
}

func TestWhoMayDoWhat(t *testing.T) {
	h := open(t)
	h.split(t, cost("c", usd(100), "ana", "ana", "ben"))
	ctx := t.Context()
	debt := h.page(t).Payments[0].ID
	drop := func(_ kernel.Receipt, err error) error { return err }
	records := func() map[string]error {
		return map[string]error{
			"split": drop(h.Split(ctx, household.CostDraft{})), "edit": drop(h.EditCost(ctx, household.CostEdit{})), "pay": drop(h.Pay(ctx, household.PaymentDraft{DebtID: debt, Amount: ptr(usd(0))})),
			"remove": drop(h.RemoveEntry(ctx, "none")), "new": drop(h.UseForNew(ctx, "none")),
		}
	}
	people := func() map[string]error {
		return map[string]error{
			"add": drop(h.AddPerson(ctx, household.PersonDraft{})), "edit": drop(h.EditPerson(ctx, household.PersonEdit{})), "remove": drop(h.RemovePerson(ctx, "none", "")),
		}
	}
	for _, test := range []struct {
		role            domain.MemberRole
		records, people bool
	}{{domain.RoleOwner, true, true}, {domain.RoleAdmin, true, false}, {domain.RoleViewer, false, false}} {
		h.Identity.Become(test.role)
		page := h.page(t)
		same(t, string(test.role), []bool{page.CanEdit, page.CanManage, page.CanSplit}, []bool{test.records, test.people, test.records})
		for what, err := range records() {
			if errors.Is(err, kernel.ErrForbidden) == test.records {
				t.Errorf("%s: %s: %v", test.role, what, err)
			}
		}
		for what, err := range people() {
			if errors.Is(err, kernel.ErrForbidden) == test.people {
				t.Errorf("%s: %s person: %v", test.role, what, err)
			}
		}
	}
	one := empty(t)
	kerneltest.Seed(t, one.Fixture, kernel.Members, domain.Member{ID: "ana", Name: "Ana"})
	if page := one.page(t); page.CanSplit || !page.CanEdit {
		t.Errorf("one person cannot split: %+v", page)
	}
	same(t, "the only person is using it", one.using(t).PersonID, "ana")
}

// A record that cannot be read stops every query and command, and nothing is saved.
func TestUnreadableRecords(t *testing.T) {
	drop := func(_ kernel.Receipt, err error) error { return err }
	ask := map[string]func(*home) error{
		"page":        func(h *home) error { _, err := h.Page(t.Context(), household.View{}); return err },
		"open":        func(h *home) error { _, err := h.Open(t.Context(), "ben"); return err },
		"cost form":   func(h *home) error { _, err := h.CostForm(t.Context(), ""); return err },
		"parts":       func(h *home) error { _, err := h.Parts(t.Context(), cost("x", usd(100), "ana", "ben")); return err },
		"split":       func(h *home) error { return drop(h.Split(t.Context(), cost("x", usd(100), "ana", "ben"))) },
		"pay":         func(h *home) error { return drop(h.Pay(t.Context(), household.PaymentDraft{DebtID: "x"})) },
		"export":      func(h *home) error { _, err := h.Export(t.Context()); return err },
		"person form": func(h *home) error { _, err := h.PersonForm(t.Context(), ""); return err },
		"add":         func(h *home) error { return drop(h.AddPerson(t.Context(), person("x", "X", domain.RoleAdmin))) },
		"leaving":     func(h *home) error { _, err := h.Leaving(t.Context(), "ben"); return err },
		"remove":      func(h *home) error { return drop(h.RemovePerson(t.Context(), "ben", "")) },
		"using":       func(h *home) error { _, err := h.Using(t.Context()); return err },
		"use":         func(h *home) error { return h.Use(t.Context(), "ben", "") },
		"use for new": func(h *home) error { return drop(h.UseForNew(t.Context(), "ben")) },
	}
	core := "page, open, cost form, parts, split, pay, export, person form, add, leaving, remove, use for new"
	theirs := "open, leaving, remove"
	for table, stops := range map[string]string{
		"members": core + ", using, use", "settings": core, "sharedexpenses": core, "settlements": core,
		"accounts": "page, cost form, parts, split, person form, " + theirs, "transactions": "page, " + theirs, "budgets": theirs, "goals": theirs,
		"tasks": theirs, "rules": theirs, "documents": theirs, "customfielddefs": "open, person form, add",
	} {
		stopped := strings.Split(stops, ", ")
		for name, run := range ask {
			h := open(t)
			h.Unreadable("a damaged record in " + table)
			id := "damaged"
			if table == "settings" {
				id = "app"
			}
			h.Store.Write(t, table, id, 7)
			before := h.Store.Dump()
			err := run(h)
			var invalid *kernel.InvalidError
			if got := err != nil && !errors.As(err, &invalid); got != slices.Contains(stopped, name) {
				t.Errorf("%s: %s: %v", table, name, err)
			}
			if err != nil {
				same(t, table+": "+name, h.Store.Dump(), before)
			}
		}
	}
}

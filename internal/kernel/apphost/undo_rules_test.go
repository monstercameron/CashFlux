// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// undoing is a household in which an older change is undone from Activity while later ones stay.
type undoing struct {
	t   *testing.T
	ctx context.Context
	app *appstate.App
	h   *Host
	now time.Time
}

func newUndoing(t *testing.T) *undoing {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	u := &undoing{t: t, ctx: t.Context(), app: app, now: time.Date(2026, time.April, 15, 18, 0, 0, 0, time.FixedZone("EDT", -4*3600))}
	app.SetClock(func() time.Time { return u.now })
	who := new(household.Memory)
	u.h, err = New(app, Options{Device: who, Settings: device.New(app, device.Options{})})
	u.ok(err)
	_, err = u.h.Household.AddPerson(u.ctx, household.PersonDraft{ID: "m1", Name: "Alice", Role: domain.RoleOwner})
	u.ok(err)
	u.ok(who.Choose("m1"))
	u.category("c-food", "Food", categories.Spending)
	u.category("c-pay", "Salary", categories.Income)
	u.account("a", "Checking", domain.TypeChecking, 5000_00)
	return u
}

func (u *undoing) ok(err error) {
	u.t.Helper()
	if err != nil {
		u.t.Fatal(err)
	}
}

// done checks a command and lets a minute pass, so that the next one is later in the history.
func (u *undoing) done(r kernel.Receipt, err error) kernel.Receipt {
	u.t.Helper()
	u.ok(err)
	u.now = u.now.Add(time.Minute)
	return r
}

func (u *undoing) category(id, name string, kind categories.Kind) {
	u.t.Helper()
	u.done(u.h.Categories.Add(u.ctx, categories.Draft{ID: id, Name: name, Kind: kind}))
}

func (u *undoing) editCategory(id string, change func(*categories.Draft)) (kernel.Receipt, error) {
	u.t.Helper()
	f, err := u.h.Categories.Form(u.ctx, id, "")
	u.ok(err)
	change(&f.Draft)
	return u.h.Categories.Edit(u.ctx, f.Draft)
}

func (u *undoing) account(id, name string, kind domain.AccountType, opening int64) {
	u.t.Helper()
	d := accounts.Draft{ID: id, Details: accountedit.Details{Name: name, Type: kind, Currency: "USD", OwnerID: domain.GroupOwnerID}}
	if opening != 0 {
		d.Start = &accounts.Start{Amount: dollars(opening), Owed: kind.IsLiability()}
	}
	u.done(u.h.Accounts.Add(u.ctx, d))
}

func (u *undoing) spend(id, categoryID string, minor int64) kernel.Receipt {
	u.t.Helper()
	amount := dollars(minor)
	return u.done(u.h.Transactions.Add(u.ctx, transactions.Draft{ID: id, AccountID: "a", CategoryID: categoryID, Payee: id, Amount: &amount, Day: aprilDay(10)}))
}

func (u *undoing) budget(id, name, categoryID string) kernel.Receipt {
	u.t.Helper()
	added, err := u.h.Budgets.Add(u.ctx, budgets.Draft{ID: id, Name: name, OwnerID: domain.GroupOwnerID, CategoryIDs: []string{categoryID}, Period: budgets.Monthly, Amount: dollars(500_00), Day: aprilDay(15)})
	return u.done(added.Receipt, err)
}

func aprilDay(day int) time.Time { return time.Date(2026, time.April, day, 0, 0, 0, 0, time.UTC) }

func dollars(minor int64) money.Money { return money.New(minor, "USD") }

// undo undoes an entry on the Activity page. When the page says that a rule stands in the way it returns
// the code, and the household is as it was.
func (u *undoing) undo(entryID string) string {
	u.t.Helper()
	u.now = u.now.Add(time.Minute)
	plan, err := u.h.Activity.Plan(u.ctx, entryID)
	u.ok(err)
	entries := func() int {
		trail, err := u.app.AuditTrail()
		u.ok(err)
		return len(trail)
	}
	before := entries()
	_, err = u.h.Activity.Undo(u.ctx, entryID, plan.Stamp)
	if plan.Blocked == activity.NotBlocked {
		u.ok(err)
		return ""
	}
	var invalid *kernel.InvalidError
	if plan.Blocked != activity.BreaksRule || !errors.As(err, &invalid) || invalid.Problems[0].Code != plan.Broken.Code || entries() != before {
		u.t.Fatalf("the page says %q %+v, and undoing gives %v", plan.Blocked, plan.Broken, err)
	}
	return plan.Broken.Code
}

// refused checks that an entry can't be undone because of a rule.
func (u *undoing) refused(entryID, code string) {
	u.t.Helper()
	if got := u.undo(entryID); got != code {
		u.t.Errorf("undone, or refused for %q, want %q", got, code)
	}
}

// thereAndBack undoes the newest change and puts it back: both always work.
func (u *undoing) thereAndBack(r kernel.Receipt) {
	u.t.Helper()
	back, err := u.h.Kernel.Undo(u.ctx, r)
	u.done(back, err)
	u.done(u.h.Kernel.Undo(u.ctx, back))
	if got := u.undo(r.EntryID); got != "" {
		u.t.Errorf("the newest change can't be undone: %q", got)
	}
}

// "One" was a part of "Two" and was taken out, then "Two" became a part of "One".
func TestUndoMakesNoCircleOfCategories(t *testing.T) {
	u := newUndoing(t)
	partOf := func(id, above string) (kernel.Receipt, error) {
		return u.editCategory(id, func(d *categories.Draft) { d.PartOfID = above })
	}
	u.category("c-1", "One", categories.Spending)
	u.category("c-2", "Two", categories.Spending)
	u.budget("b", "Two", "c-2")
	u.done(partOf("c-1", "c-2"))
	out := u.done(partOf("c-1", ""))
	u.spend("t1", "c-1", 30_00)
	u.spend("t2", "c-2", 7_00)
	under := u.done(partOf("c-2", "c-1"))
	if _, err := partOf("c-1", "c-2"); err == nil {
		t.Fatal("the form lets the circle in")
	}
	u.refused(out.EntryID, categories.RuleCircle)
	u.thereAndBack(under)
	if got := u.undo(out.EntryID); got != "" {
		t.Errorf("nothing stands in the way any more, and still %q", got)
	}
}

// Books that an earlier version left with a circle show and offer all of their categories, and stay usable.
func TestOldBooksWithACircleOfCategories(t *testing.T) {
	u := newUndoing(t)
	u.category("c-1", "One", categories.Spending)
	u.category("c-2", "Two", categories.Spending)
	for id, above := range map[string]string{"c-1": "c-2", "c-2": "c-1"} {
		c, _, err := u.app.Store().GetCategory(id)
		u.ok(err)
		c.ParentID = above
		u.ok(u.app.Store().PutCategory(c))
	}
	u.spend("t1", "c-1", 30_00)
	form, err := u.h.Transactions.Form(u.ctx, "", transactions.Seed{})
	u.ok(err)
	page, err := u.h.Categories.Page(u.ctx, categories.View{})
	u.ok(err)
	for what, shown := range map[string]any{"the form of a payment": form.Spending, "the page": page} {
		raw, err := json.Marshal(shown)
		u.ok(err)
		for _, id := range []string{`"c-1"`, `"c-2"`} {
			if !strings.Contains(string(raw), id) {
				t.Errorf("%s leaves %s out", what, id)
			}
		}
	}
	u.done(u.editCategory("c-1", func(d *categories.Draft) { d.PartOfID = "" }))
}

// Another category took the name in the meantime.
func TestUndoGivesNoNameToTwoCategories(t *testing.T) {
	u := newUndoing(t)
	named := func(id, name string) kernel.Receipt {
		return u.done(u.editCategory(id, func(d *categories.Draft) { d.Name = name }))
	}
	u.category("c-1", "One", categories.Spending)
	u.category("c-2", "Two", categories.Spending)
	freed := named("c-1", "Three")
	taken := named("c-2", "One")
	u.refused(freed.EntryID, categories.RuleName)
	u.thereAndBack(taken)
}

// A category was turned to spending, and something spends from it now.
func TestUndoLeavesNoSpendingInAnIncomeCategory(t *testing.T) {
	for _, test := range []struct {
		name, code string
		use        func(*undoing) kernel.Receipt
	}{
		{"a bill", categories.RuleSpends, func(u *undoing) kernel.Receipt {
			return u.done(u.h.Recurring.Add(u.ctx, recurring.Draft{ID: "r", Name: "Gym", Amount: dollars(-45_00), Cadence: domain.CadenceMonthly, NextDue: aprilDay(20), AccountID: "a", CategoryID: "c-y"}))
		}},
		{"a payment", categories.RuleSpent, func(u *undoing) kernel.Receipt { return u.spend("t", "c-y", 45_00) }},
		{"a budget", categories.RuleSpends, func(u *undoing) kernel.Receipt {
			return u.budget("b", "Gym", "c-y")
		}},
		{"a category below it", categories.RuleKind, func(u *undoing) kernel.Receipt {
			return u.done(u.h.Categories.Add(u.ctx, categories.Draft{ID: "c-z", Name: "Gym", Kind: categories.Spending, PartOfID: "c-y"}))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			u := newUndoing(t)
			u.category("c-y", "Other", categories.Income)
			turned := u.done(u.editCategory("c-y", func(d *categories.Draft) { d.Kind = categories.Spending }))
			used := test.use(u)
			// The form would turn a category below it along with it.
			if test.code != categories.RuleKind {
				if _, err := u.editCategory("c-y", func(d *categories.Draft) { d.Kind = categories.Income }); err == nil {
					t.Fatal("the form turns it back")
				}
			}
			u.refused(turned.EntryID, test.code)
			u.thereAndBack(used)
			if got := u.undo(turned.EntryID); got != "" {
				t.Errorf("nothing spends from it any more, and still %q", got)
			}
		})
	}
}

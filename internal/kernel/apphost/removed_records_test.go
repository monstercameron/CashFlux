// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// Removing a bill or a budget keeps the record for the months that are over. For people it is gone all the same, and an
// Undo brings it back to the letter.

// says returns the way to the place where a value has a text, in a field, a list, a map or behind a pointer.
func says(v reflect.Value, text string, deep int) (path string, found bool) {
	if deep > 14 || !v.IsValid() {
		return "", false
	}
	switch v.Kind() {
	case reflect.String:
		return "", strings.Contains(strings.ToLower(v.String()), text)
	case reflect.Pointer, reflect.Interface:
		return says(v.Elem(), text, deep+1)
	case reflect.Struct:
		for i := range v.NumField() {
			if path, ok := says(v.Field(i), text, deep+1); ok {
				return "." + v.Type().Field(i).Name + path, true
			}
		}
	case reflect.Slice, reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 && v.Kind() == reflect.Slice {
			return "", strings.Contains(strings.ToLower(string(v.Bytes())), text)
		}
		for i := range v.Len() {
			if path, ok := says(v.Index(i), text, deep+1); ok {
				return fmt.Sprintf("[%d]%s", i, path), true
			}
		}
	case reflect.Map:
		for _, key := range v.MapKeys() {
			if _, ok := says(key, text, deep+1); ok {
				return fmt.Sprintf("{%v}", key), true
			}
			if path, ok := says(v.MapIndex(key), text, deep+1); ok {
				return fmt.Sprintf("{%v}%s", key, path), true
			}
		}
	}
	return "", false
}

// asks reports whether a method only answers a question.
func asks(method reflect.Type) bool {
	if method.IsVariadic() || method.NumOut() != 2 || method.NumIn() == 0 || method.In(0) != reflect.TypeFor[context.Context]() {
		return false
	}
	out, receipt := method.Out(0), reflect.TypeFor[kernel.Receipt]()
	if out.Kind() == reflect.Struct {
		if f, ok := out.FieldByName("Receipt"); ok && f.Type == receipt {
			return false
		}
	}
	return out != receipt
}

// namedBy asks every question of every area with empty words, and returns which answers have a text. Activity tells what
// was done, and Admin is about the server.
func (u *undoing) namedBy(text string) map[string]string {
	u.t.Helper()
	out := map[string]string{}
	host := reflect.ValueOf(u.h).Elem()
	for i := range host.NumField() {
		area, name := host.Field(i), host.Type().Field(i).Name
		if area.Kind() != reflect.Interface || area.IsNil() || name == "Activity" || name == "Admin" {
			continue
		}
		for j := range area.NumMethod() {
			method, called := area.Method(j), area.Type().Method(j).Name
			if name == "Settings" && called != "Assumed" || !asks(method.Type()) {
				continue
			}
			in := []reflect.Value{reflect.ValueOf(u.ctx)}
			for k := 1; k < method.Type().NumIn(); k++ {
				in = append(in, reflect.Zero(method.Type().In(k)))
			}
			func() {
				defer func() { _ = recover() }() // an empty question that an area does not expect
				answer := method.Call(in)
				if err, _ := answer[1].Interface().(error); err != nil {
					return
				}
				if path, ok := says(answer[0], text, 0); ok {
					out[name+"."+called] = path
				}
			}()
		}
	}
	return out
}

// exact returns a record as it is saved.
func exact[T any](u *undoing, c kernel.Collection[T], id string) string {
	u.t.Helper()
	raw, err := kernel.Query(u.ctx, u.h.Kernel, func(r kernel.Reader) ([]byte, error) {
		v, err := kernel.Require(r, c, id)
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	})
	u.ok(err)
	return string(raw)
}

func (u *undoing) books() string {
	u.t.Helper()
	raw, err := u.app.ExportJSON()
	u.ok(err)
	var file map[string]any
	u.ok(json.Unmarshal(raw, &file))
	for _, left := range []string{"auditEntries", "exportedAt"} {
		delete(file, left)
	}
	raw, err = json.Marshal(file)
	u.ok(err)
	return string(raw)
}

// withPast is a household with a bill and a budget that a month that is over counts. Both amounts are waiting for
// somebody to say their currency, the leftover rule takes from the budget, and a view is saved for each.
func withPast(t *testing.T) *undoing {
	u := newUndoing(t)
	u.now = u.now.AddDate(0, -2, 0)
	day := u.now
	added, err := u.h.Budgets.Add(u.ctx, budgets.Draft{ID: "old-budget", Name: "Zyxwvut budget", OwnerID: budgets.Shared, CategoryIDs: []string{"c-food"}, Period: budgets.Monthly, Amount: dollars(500_00), Day: day})
	u.done(added.Receipt, err)
	due := time.Date(2026, time.February, 20, 0, 0, 0, 0, time.UTC)
	u.done(u.h.Recurring.Add(u.ctx, recurring.Draft{ID: "old-bill", Name: "Power", Amount: dollars(-30_00), Cadence: domain.CadenceMonthly, NextDue: due, AccountID: "a", CategoryID: "c-food"}))
	u.now = u.now.AddDate(0, 0, 5)
	paid, err := u.h.Recurring.Pay(u.ctx, recurring.Payment{ID: "old-bill", Due: due, Amount: dollars(30_00), AccountID: "a"})
	u.done(paid.Receipt, err)
	u.now = u.now.AddDate(0, 2, 0)
	u.done(u.h.Kernel.Do(u.ctx, kernel.Command{Name: "test.assumed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		bill, err := kernel.Require(tx, kernel.Recurring, "old-bill")
		if err != nil {
			return err
		}
		budget, err := kernel.Require(tx, kernel.Budgets, "old-budget")
		if err != nil {
			return err
		}
		bill.Label = "Zyxwvut bill" // its payment has the earlier name
		bill.Assumed, budget.Assumed = &bill.Amount, &budget.Limit
		if err := kernel.Put(tx, kernel.Budgets, budget); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Recurring, bill)
	}}))
	_, err = u.goal("roof", "a")
	u.done(kernel.Receipt{}, err)
	u.done(u.h.Budgets.SetLeftoverRule(u.ctx, budgets.LeftoverRule{On: true, GoalID: "roof", BudgetIDs: []string{"old-budget"}}))
	u.done(u.h.Transactions.SaveView(u.ctx, "of-bill", "Of the bill", transactions.View{BillID: "old-bill"}))
	u.done(u.h.Transactions.SaveView(u.ctx, "of-budget", "Of the budget", transactions.View{BudgetID: "old-budget"}))
	return u
}

func (u *undoing) removeBill(id string) kernel.Receipt {
	u.t.Helper()
	return u.done(u.h.Recurring.Remove(u.ctx, id))
}

// stillThere fails unless the removal kept the record, because then the test shows nothing.
func (u *undoing) stillThere() {
	u.t.Helper()
	exact(u, kernel.Recurring, "old-bill")
	exact(u, kernel.Budgets, "old-budget")
}

func TestARemovedBillOrBudgetIsNowhere(t *testing.T) {
	u := withPast(t)
	if there := u.namedBy("zyxwvut"); len(there) < 10 || there["Search.Names"] == "" || there["Settings.Assumed"] == "" {
		t.Fatalf("the search does not see what is there: %v", there)
	}
	u.removeBill("old-bill")
	u.removeBudget("old-budget")
	u.stillThere()
	for range 2 {
		for where, path := range u.namedBy("zyxwvut") {
			t.Errorf("on %s %s still names what was removed, at %s", u.now.Format(time.DateOnly), where, path)
		}
		u.now = u.now.AddDate(0, 1, 0)
	}
	if left, err := u.h.Budgets.Leftover(u.ctx, ""); err != nil || left.Rule.On || len(left.Rule.BudgetIDs) > 0 {
		t.Errorf("the leftover rule still takes from the budget: %+v, %v", left.Rule, err)
	}
	views, err := kernel.Query(u.ctx, u.h.Kernel, func(r kernel.Reader) (string, error) {
		raw, _, err := kernel.Stored(r, kernel.SettingValues, "cashflux:saved-txn-views")
		return raw, err
	})
	if u.ok(err); !strings.Contains(views, "Of the bill") || strings.Contains(views, "old-b") {
		t.Errorf("the saved views are %s", views)
	}
	page, err := u.h.Transactions.Page(u.ctx, transactions.View{BillID: "old-bill"})
	if u.ok(err); page.About != nil {
		t.Errorf("a page is about %+v", *page.About)
	}
	u.budget("new", "Zyxwvut budget", "c-food") // the name and the spending are free again
}

// The payment of a removed bill says what it was for, without a link that leads nowhere. A new one of the same name belongs to nobody.
func TestThePaymentsOfARemovedBill(t *testing.T) {
	u := withPast(t)
	u.removeBill("old-bill")
	amount := dollars(30_00)
	u.done(u.h.Transactions.Add(u.ctx, transactions.Draft{ID: "later", AccountID: "a", CategoryID: "c-food", Payee: "Zyxwvut bill", Amount: &amount, Day: aprilDay(20)}))
	all, err := kernel.Query(u.ctx, u.h.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) { return kernel.List(r, kernel.Transactions) })
	u.ok(err)
	named := 0
	for _, payment := range all {
		detail, err := u.h.Transactions.Transaction(u.ctx, payment.ID)
		u.ok(err)
		if detail.HasBill && payment.ID == "later" {
			t.Error("a new payment counts as one of the removed bill, so nobody can make a bill of it")
		}
		for _, b := range detail.Belongs {
			if b.Kind != transactions.LinkBill {
				continue
			}
			named++
			if b.Name != "Zyxwvut bill" || b.RecordID != "" {
				t.Errorf("the payment of %s belongs to %+v, want the name without a link", payment.Date.Format(time.DateOnly), b)
			}
		}
	}
	if named != 1 {
		t.Errorf("%d payments name the bill, want the one that paid it", named)
	}
	refs, err := u.h.Transactions.Refs(u.ctx, []string{"later"})
	u.ok(err)
	if _, err := u.h.Transactions.Link(u.ctx, transactions.Link{Transaction: refs[0], Kind: transactions.LinkBill, RecordID: "old-bill", Due: aprilDay(20)}); err == nil {
		t.Error("a payment can be linked to a bill that is gone")
	}
}

// Undo and Redo of a removal are exact, by the message and from Activity, right away and a month later.
func TestARemovalIsUndoneToTheLetter(t *testing.T) {
	for name, remove := range map[string]func(*undoing) kernel.Receipt{
		"bill":   func(u *undoing) kernel.Receipt { return u.removeBill("old-bill") },
		"budget": func(u *undoing) kernel.Receipt { return u.removeBudget("old-budget") },
	} {
		t.Run(name, func(t *testing.T) {
			u := withPast(t)
			before := u.books()
			gone := remove(u)
			after := u.books()
			u.stillThere()
			same := func(when, want string) {
				t.Helper()
				if got := u.books(); got != want {
					t.Errorf("%s: not the same books", when)
				}
			}
			back, err := u.h.Kernel.Undo(u.ctx, gone)
			u.done(back, err)
			same("undone", before)
			u.done(u.h.Kernel.Undo(u.ctx, back))
			same("put back", after)
			for _, days := range []int{0, 31} {
				u.now = u.now.AddDate(0, 0, days)
				for _, want := range []string{before, after} {
					if problem := u.undo(gone.EntryID); problem != "" {
						t.Fatalf("%d days later: %s", days, problem)
					}
					same(fmt.Sprintf("from Activity, %d days later", days), want)
				}
			}
		})
	}
}

// Activity calls it a removal, and what comes back is added again.
func TestActivityCallsItARemoval(t *testing.T) {
	u := withPast(t)
	for _, gone := range []kernel.Receipt{u.removeBill("old-bill"), u.removeBudget("old-budget")} {
		detail, err := u.h.Activity.Change(u.ctx, gone.EntryID)
		u.ok(err)
		if detail.Change.Action != activity.Removed || detail.Open != (activity.Ref{}) {
			t.Errorf("Activity says %+v, and leads to %+v", detail.Change, detail.Open)
		}
		plan, err := u.h.Activity.Plan(u.ctx, gone.EntryID)
		u.ok(err)
		if plan.Effect != activity.Added {
			t.Errorf("undoing it is %q", plan.Effect)
		}
	}
}

// A bill is paid from an account that somebody deletes later, and its payment is on another one. The months that are over
// count the bill as before, no page has it any more, and Undo gives back the same books.
func TestDeletingAnAccountLeavesTheMonthsOfItsBill(t *testing.T) {
	u := newUndoing(t)
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	u.now = on(time.January, 2).Add(18 * time.Hour)
	u.account("old", "Zyxwvut account", domain.TypeChecking, 0)
	added, err := u.h.Budgets.Add(u.ctx, budgets.Draft{ID: "food", Name: "Food", OwnerID: budgets.Shared, CategoryIDs: []string{"c-food"}, Period: budgets.Monthly, Amount: dollars(900_00), Day: on(time.January, 1)})
	u.done(added.Receipt, err)
	due := on(time.February, 20)
	u.done(u.h.Recurring.Add(u.ctx, recurring.Draft{ID: "ins", Name: "Power", Amount: dollars(-600_00), Cadence: domain.CadenceYearly, NextDue: due, AccountID: "old", CategoryID: "c-food", SetAside: true}))
	u.done(u.h.Recurring.Add(u.ctx, recurring.Draft{ID: "new", Name: "Zyxwvut new", Amount: dollars(-10_00), Cadence: domain.CadenceMonthly, NextDue: on(time.April, 20), AccountID: "old", CategoryID: "c-food"}))
	u.now = due.Add(18 * time.Hour)
	paid, err := u.h.Recurring.Pay(u.ctx, recurring.Payment{ID: "ins", Due: due, Amount: dollars(600_00), AccountID: "a"})
	u.done(paid.Receipt, err)
	u.now = on(time.March, 15).Add(18 * time.Hour)
	form, err := u.h.Recurring.Form(u.ctx, "ins")
	u.ok(err)
	form.Name = "Zyxwvut bill" // its payment has the earlier name
	u.done(u.h.Recurring.Edit(u.ctx, form))

	counted := func() (out string) {
		for _, m := range []time.Month{time.January, time.February} {
			page, err := u.h.Budgets.Page(u.ctx, budgets.View{From: on(m, 1), To: on(m+1, 0)})
			u.ok(err)
			out += fmt.Sprintf("%s: %d spent, %d put aside. ", m, page.Budgets[0].Spent.Amount/100, page.Budgets[0].SetAside.Amount/100)
		}
		return out
	}
	const want = "January: 0 spent, 300 put aside. February: 0 spent, 300 put aside. "
	if got := counted(); got != want {
		t.Fatalf("before: %s", got)
	}
	before := u.books()
	gone := u.done(u.h.Accounts.Remove(u.ctx, "old"))
	if got := counted(); got != want {
		t.Errorf("once the account is deleted: %s", got)
	}
	if places := u.namedBy("zyxwvut"); len(places) > 0 {
		t.Errorf("a page still has it: %v", places)
	}
	if found, err := kernel.Query(u.ctx, u.h.Kernel, func(r kernel.Reader) (bool, error) {
		_, found, err := kernel.Get(r, kernel.Recurring, "new")
		return found, err
	}); err != nil || found {
		t.Errorf("a bill that was never paid stays in the books: %v, %v", found, err)
	}
	if problem := u.undo(gone.EntryID); problem != "" {
		t.Fatal(problem)
	}
	if u.books() != before {
		t.Error("Undo does not give back the same books")
	}
}

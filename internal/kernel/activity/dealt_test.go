// SPDX-License-Identifier: MIT

package activity_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Somebody marked a late bill as paid, and Activity said "Setting added". Now it says which bill, also for the first
// mark ever, for one that a later one follows, and for an Undo.
func TestAMarkSaysWhichBill(t *testing.T) {
	f := kerneltest.New(t)
	due := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	for _, name := range []string{"Gym", "Water", "Phone"} {
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: name, Label: name, Amount: money.New(-45_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: due})
	}
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "loan", Name: "Student Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: money.New(-900_00, "USD"), MinPayment: money.New(30_00, "USD"), DueDayOfMonth: 1})
	page := activity.New(f.Kernel)
	// mark does what the commands of Bills do, which an area does not call.
	mark := func(name string, with func(raw, billID string, due, at time.Time) (string, error), due time.Time, ids ...string) kernel.Receipt {
		t.Helper()
		receipt, err := f.Do(t.Context(), kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			raw, _, err := kernel.Value(tx, kernel.Values, bills.PaidKey)
			for _, id := range ids {
				if err == nil {
					raw, err = with(raw, id, due, tx.Now())
				}
			}
			if err != nil {
				return err
			}
			return kernel.SetValue(tx, kernel.Values, bills.PaidKey, raw)
		}})
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	first := mark("recurring.markPaid", bills.MarkPaid, due, "recurring:Gym")
	mark("recurring.markPaid", bills.MarkPaid, due, "loan")
	mark("recurring.markPaid", bills.MarkPaid, due, "recurring:Phone", "recurring:Water")
	if _, err := f.Undo(t.Context(), mark("recurring.skip", bills.MarkSkipped, due.AddDate(0, 1, 0), "recurring:Gym")); err != nil {
		t.Fatal(err)
	}
	want := []string{"undid bill Gym 1", "changed bill Gym 1", "changed bill Phone 2", "changed bill Student Loan 1", "added bill Gym 1"}
	list := func(words string) (got []string) {
		read, err := page.Page(t.Context(), activity.View{Search: words})
		if err != nil {
			t.Fatal(err)
		}
		for _, day := range read.Days {
			for _, c := range day.Changes {
				got = append(got, fmt.Sprintf("%s %s %s %d", c.Action, c.Kind, c.Name, c.Records))
			}
		}
		return got
	}
	if got := list(""); !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if got := list("water"); !slices.Equal(got, want[2:3]) {
		t.Errorf("the search finds %q", got)
	}
	// "Gym will be back" sounded as if the bill had been deleted.
	marked, err := page.Plan(t.Context(), first.EntryID)
	if err != nil || marked.Effect != activity.Changed || marked.Change.Name != "Gym" {
		t.Errorf("the Undo of the first mark says %q about %q, %v", marked.Effect, marked.Change.Name, err)
	}
	// What somebody else wrote over the list says nothing about the last mark any more, and nothing breaks.
	f.Store.Write(t, "appkv", "cashflux:occurrences:paid", "{")
	if got := list(""); len(got) != len(want) || got[1] != "changed bill Gym 1" {
		t.Errorf("with a damaged list %q", got)
	}
}

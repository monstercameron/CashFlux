// SPDX-License-Identifier: MIT

package accounts_test

import (
	"context"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// takeBack undoes a change right away or later from the history.
var takeBack = map[string]func(context.Context, *kerneltest.Fixture, kernel.Receipt) (kernel.Receipt, error){
	"right away": func(ctx context.Context, f *kerneltest.Fixture, receipt kernel.Receipt) (kernel.Receipt, error) {
		return f.Kernel.Undo(ctx, receipt)
	},
	"in Activity": func(ctx context.Context, f *kerneltest.Fixture, receipt kernel.Receipt) (kernel.Receipt, error) {
		return f.Kernel.Reverse(ctx, receipt.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil })
	},
}

// A monthly transfer that somebody undid does not come again in that month. It can be put back, and the
// next month comes.
func TestAMonthlyTransferThatWasTakenBack(t *testing.T) {
	works := map[string]func(accounts.API, context.Context, string) (accounts.AutomaticMove, error){
		"the sweep": accounts.API.RunMonthlySweep, "the round-up": accounts.API.RunMonthlyRoundUp,
	}
	for work, run := range works {
		for way, undo := range takeBack {
			t.Run(work+" "+way, func(t *testing.T) {
				f, api := automatic(t, monthly+`,"roundUpLastPeriod":"2026-01"}`)
				kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "february", AccountID: "checking", Date: kerneltest.Now.AddDate(0, -1, 0), Amount: usd(-3_25), Desc: "February"},
					domain.Transaction{ID: "march", AccountID: "checking", Date: kerneltest.Now, Amount: usd(-4_25), Desc: "March"},
					domain.Transaction{ID: "april", AccountID: "checking", Date: kerneltest.Now.AddDate(0, 1, 0), Amount: usd(40_00), Desc: "Bonus"}) // something to sweep again
				rows := func() int { return len(kerneltest.All(t, f, kernel.Transactions)) }
				before := rows()
				again := func(want int, when string) accounts.AutomaticMove {
					t.Helper()
					moved, err := run(api, t.Context(), "")
					if err != nil || rows() != before+want {
						t.Fatalf("%s there are %d rows more, want %d: %+v, %v", when, rows()-before, want, moved, err)
					}
					return moved
				}
				first := again(2, "at first")
				undone, err := undo(t.Context(), f, first.Receipt)
				if err != nil {
					t.Fatal(err)
				}
				for range 2 {
					if moved := again(0, "after undoing"); moved.Changed() {
						t.Errorf("it writes something: %+v", moved.Changes)
					}
				}
				if _, err := f.Kernel.Undo(t.Context(), undone); err != nil {
					t.Fatalf("it cannot be put back: %v", err)
				}
				again(2, "after putting it back")
				f.Clock.Set(kerneltest.Now.AddDate(0, 1, 0))
				again(4, "a month later")
			})
		}
	}
}

// A reminder that somebody undid or deleted does not come back by itself. For the document that is attached
// again, it does.
func TestAReminderThatWasTakenBack(t *testing.T) {
	remove := func(ctx context.Context, f *kerneltest.Fixture, receipt kernel.Receipt) (kernel.Receipt, error) {
		return f.Do(ctx, kernel.Command{Name: "test.delete", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			for _, change := range receipt.Changes {
				if change.Table == kernel.Tasks.Table() {
					if _, err := kernel.Delete(tx, kernel.Tasks, change.ID); err != nil {
						return err
					}
				}
			}
			return nil
		}})
	}
	ways := map[string]func(context.Context, *kerneltest.Fixture, kernel.Receipt) (kernel.Receipt, error){"deleted": remove}
	for way, undo := range takeBack {
		ways[way] = undo
	}
	for way, undo := range ways {
		t.Run(way, func(t *testing.T) {
			f, api := household(t)
			tasks := func(want int, when string) {
				t.Helper()
				if got := len(kerneltest.All(t, f, kernel.Tasks)); got != want {
					t.Fatalf("%s there are %d tasks, want %d", when, got, want)
				}
			}
			before := len(kerneltest.All(t, f, kernel.Tasks))
			must := func(_ kernel.Receipt, err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			// It runs out in a year, so nothing reminds of it yet.
			due := day(30).AddDate(1, 0, 0)
			must(api.AttachDocument(t.Context(), pdf("spare", "policy", due), renewal))
			tasks(before, "a year before")
			f.Clock.Set(due.AddDate(0, 0, -10))
			receipt, err := api.RemindOfRenewals(t.Context(), renewal)
			must(receipt, err)
			tasks(before+1, "ten days before")
			must(undo(t.Context(), f, receipt))
			for range 2 {
				must(api.RemindOfRenewals(t.Context(), renewal))
				tasks(before, "after it was taken back")
			}
			another := pdf("spare", "other", due)
			another.Label = "Contract"
			must(api.AttachDocument(t.Context(), another, renewal))
			tasks(before+1, "with another document")

			if _, err := api.RemoveDocument(t.Context(), "spare", "policy", renewal); err != nil {
				t.Fatal(err)
			}
			tasks(before+1, "after removing the document")
			must(api.AttachDocument(t.Context(), pdf("spare", "policy again", due), renewal))
			tasks(before+2, "after attaching it again")
		})
	}
}

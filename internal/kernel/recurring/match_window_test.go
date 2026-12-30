// SPDX-License-Identifier: MIT

package recurring

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// R7-specialist-11-5: matching must include payments exactly on both ends of the ±4 day window
// (including end-of-day timestamps and moved due dates) and exclude payments 5 days out.
func TestMatchExactWindowBoundaries(t *testing.T) {
	due := day(3, 15)
	for name, tc := range map[string]struct {
		on        time.Time
		wantMatch bool
	}{
		"exactly 4 days before":       {due.AddDate(0, 0, -billmatch.DateWindowDays), true},
		"exactly 4 days after":        {due.AddDate(0, 0, billmatch.DateWindowDays), true},
		"4 days after at end of day":  {due.AddDate(0, 0, billmatch.DateWindowDays).Add(23*time.Hour + 59*time.Minute), true},
		"4 days after in west offset": {time.Date(2026, time.March, 19, 23, 30, 0, 0, time.FixedZone("UTC-5", -5*3600)), true},
		"5 days before":               {due.AddDate(0, 0, -(billmatch.DateWindowDays + 1)), false},
		"5 days after":                {due.AddDate(0, 0, billmatch.DateWindowDays+1), false},
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := setup(t, bill("gym", due))
			arrive(t, f, "p1", tc.on, "GYM", -3000)
			got := links(t, f)
			matched := got["gym|2026-03-15"] == "p1"
			if matched != tc.wantMatch {
				t.Fatalf("date %s: matched = %t, want %t (links=%v)", tc.on.Format(time.RFC3339), matched, tc.wantMatch, got)
			}
		})
	}

	// Moved due date: bill scheduled Mar 15, moved to Mar 25; payment 4 days after Mar 25 matches.
	t.Run("moved due date +4 days", func(t *testing.T) {
		f, api := setup(t, bill("gym", due))
		if _, err := api.Move(t.Context(), "gym", due, day(3, 25)); err != nil {
			t.Fatal(err)
		}
		arrive(t, f, "p-moved", day(3, 29), "GYM", -3000)
		if got := links(t, f); got["gym|2026-03-15"] != "p-moved" {
			t.Fatalf("moved bill did not match +4d after moved day: %v", got)
		}
	})
}

// R7-specialist-11-5: with 3,000 transactions spanning ten years, Match must only resolve names for
// payments near the open bills rather than scanning all ten years on every save.
func TestMatchSkipsTenYearHistoryOutsideWindow(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	kerneltest.Seed(t, f, kernel.PayeeAliases,
		domain.PayeeAlias{ID: "pa-1", RawPayee: "COFFEE SHOP", Display: "Coffee Shop"},
		domain.PayeeAlias{ID: "pa-2", RawPayee: "GROCERY MART", Display: "Grocery Mart"},
	)
	old := make([]domain.Transaction, 3000)
	start := day(3, 18).AddDate(-10, 0, 0)
	for i := range old {
		// Spread 3,000 transactions across 10 years, stopping 60 days before today (well outside the open bill window).
		on := start.AddDate(0, 0, i)
		if on.After(day(1, 1)) {
			on = day(1, 1).AddDate(0, 0, -(i % 300))
		}
		old[i] = domain.Transaction{
			ID: fmt.Sprintf("hist-%d", i), AccountID: "chk", Date: on,
			Payee: fmt.Sprintf("COFFEE SHOP #%d", i), Desc: "Card purchase",
			Amount: usd(-500), Source: domain.TxnSourceImported,
		}
	}
	kerneltest.Seed(t, f, kernel.Transactions, old...)

	// Warm caches/pools once, then compare Match allocations against a plain Transactions read.
	if _, err := api.Match(t.Context()); err != nil {
		t.Fatal(err)
	}
	listAllocs := testing.AllocsPerRun(5, func() {
		if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
			txns, err := kernel.List(r, kernel.Transactions)
			return len(txns), err
		}); err != nil {
			t.Fatal(err)
		}
	})
	matchAllocs := testing.AllocsPerRun(5, func() {
		if _, err := api.Match(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
	// Without date-window filtering, resolving 3,000 payees adds ~6,000+ extra allocations over reading the table.
	if extra := matchAllocs - listAllocs; extra > 500 {
		t.Fatalf("Match added %.0f allocations beyond listing 3,000 transactions (match=%.0f, list=%.0f); expected window filtering to skip old history", extra, matchAllocs, listAllocs)
	}
}

// A payment of the new amount does not fit an older due date that is open and asked for the old one, and is not taken
// for a later one before that is settled. As soon as the older one is skipped or marked as paid, it pays the later one,
// and Undo puts both back.
func TestAPaymentIsFoundOnceTheOlderDueDateIsSettled(t *testing.T) {
	for name, settle := range map[string]func(api API, due time.Time) (kernel.Receipt, error){
		"skipped": func(api API, due time.Time) (kernel.Receipt, error) { return api.Skip(t.Context(), "gym", due) },
		"marked": func(api API, due time.Time) (kernel.Receipt, error) {
			return api.MarkPaid(t.Context(), "recurring:gym", due)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, bill("gym", day(1, 28)))
			f.Clock.Set(day(2, 20).Add(12 * time.Hour))
			form, err := api.Form(t.Context(), "gym")
			if err != nil {
				t.Fatal(err)
			}
			form.Amount.Amount = -2500
			if _, err := api.Edit(t.Context(), form); err != nil {
				t.Fatal(err)
			}
			f.Clock.Set(day(3, 18).Add(12 * time.Hour))
			arrive(t, f, "p1", day(3, 10), "GYM", -2500)
			if got := links(t, f); len(got) != 0 {
				t.Fatalf("the payment is taken before the older due date is settled: %v", got)
			}
			receipt, err := settle(api, day(1, 28))
			if err != nil {
				t.Fatal(err)
			}
			if got := links(t, f); got["gym|2026-02-28"] != "p1" || len(got) != 1 {
				t.Errorf("the payment lies unused: %v", got)
			}
			if _, err := f.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			if got := links(t, f); len(got) != 0 {
				t.Errorf("after Undo: %v", got)
			}
		})
	}
}

// SPDX-License-Identifier: MIT

package randomtest

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

type monthSnap struct {
	sharedGone money.Money
	sharedPaid money.Money
	aliceGone  money.Money
	yearShared money.Money
}

func takeTransferSnap(t *testing.T, bAPI budgets.API, m int) monthSnap {
	t.Helper()
	from := in2026(time.Month(m), 1)
	to := in2026(time.Month(m+1), 0)
	sp, err := bAPI.Page(t.Context(), budgets.View{From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	sl := budgetLine(t, sp, "transport")
	ap, err := bAPI.Page(t.Context(), budgets.View{From: from, To: to, MemberID: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	al := budgetLine(t, ap, "alice-transport")
	yr, err := bAPI.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	var yShared money.Money
	for _, row := range yr.Budgets {
		if row.ID == "transport" {
			yShared = row.Months[m-1].Spent
		}
	}
	return monthSnap{
		sharedGone: sl.Gone(),
		sharedPaid: sl.PaidByTransfer,
		aliceGone:  al.Gone(),
		yearShared: yShared,
	}
}

func assertTransferSnaps(t *testing.T, bAPI budgets.API, snaps map[int]monthSnap, step string) {
	t.Helper()
	for m, want := range snaps {
		got := takeTransferSnap(t, bAPI, m)
		if got != want {
			t.Fatalf("after %s: month %d changed from %+v to %+v", step, m, want, got)
		}
	}
}

// TestRandomTransferBillsKeepEndedMonths snapshots every ended month for bills paid by transfer
// and verifies that cancel, uncancel, pause, resume, remove, recategorize, account/owner change,
// price change, and Undo/Redo never alter any month that is already over (including legacy records).
//
// Set CASHFLUX_SPREAD_SEEDS to override the default 40 seeds.
func TestRandomTransferBillsKeepEndedMonths(t *testing.T) {
	first, count := spreadSeeds(1, 40)
	seen := map[string]int{}
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) {
			runTransferBillSeed(t, seed, seen)
		})
	}
	t.Log(seen)
}

func runTransferBillSeed(t *testing.T, seed int, seen map[string]int) {
	rng := rand.New(rand.NewPCG(uint64(seed), 73))
	f := kerneltest.New(t, func(cfg *kernel.Config) {
		cfg.Reactions = append(recurring.Reactions(), budgets.Reactions()...)
		cfg.Invariants = append(recurring.Invariants(), budgets.Invariants()...)
	})
	f.Clock.Set(in2026(time.January, 2).Add(12 * time.Hour))
	kerneltest.Seed(t, f, kernel.Members,
		domain.Member{ID: "alice", Name: "Alice"},
		domain.Member{ID: "bob", Name: "Bob"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "transport", Name: "Transport", Kind: domain.KindExpense},
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "alice-chk", Name: "Alice Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OwnerID: "alice", Scope: domain.ScopeIndividual, OpeningBalance: usd(900000)},
		domain.Account{ID: "bob-chk", Name: "Bob Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OwnerID: "bob", Scope: domain.ScopeIndividual, OpeningBalance: usd(900000)},
		domain.Account{ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
			LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: usd(-900000)},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "transport", Name: "Transport", CategoryID: "transport", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			Period: domain.PeriodMonthly, Limit: usd(200000), EffectiveFrom: in2026(time.January, 1)},
		domain.Budget{ID: "home", Name: "Home", CategoryID: "home", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			Period: domain.PeriodMonthly, Limit: usd(200000), EffectiveFrom: in2026(time.January, 1)},
		domain.Budget{ID: "alice-transport", Name: "Alice Transport", CategoryID: "transport", OwnerID: "alice", Scope: domain.ScopeIndividual,
			Period: domain.PeriodMonthly, Limit: usd(200000), EffectiveFrom: in2026(time.January, 1)},
	)

	bAPI := budgets.New(f.Kernel)
	rAPI := recurring.New(f.Kernel)

	billAmt := int64(30000 + rng.IntN(90000))
	legacy := rng.IntN(2) == 0
	if legacy {
		seen["legacy"]++
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "rec-car", Label: "Car payment", Amount: usd(-billAmt), Cadence: domain.CadenceMonthly,
			NextDue: in2026(time.January, 10), AccountID: "alice-chk", PaysAccountID: "loan", CategoryID: "transport",
		})
	} else {
		seen["added"]++
		if _, err := rAPI.Add(t.Context(), recurring.Draft{
			ID: "rec-car", Name: "Car payment", Amount: usd(-billAmt), Cadence: domain.CadenceMonthly,
			NextDue: in2026(time.January, 10), AccountID: "alice-chk", PaysAccountID: "loan", CategoryID: "transport",
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Pay Jan, Feb, and Mar by transfer, advancing month by month.
	snaps := map[int]monthSnap{}
	for m := 1; m <= 3; m++ {
		due := in2026(time.Month(m), 10)
		f.Clock.Set(due.Add(12 * time.Hour))
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: fmt.Sprintf("car-out-%d", m), AccountID: "alice-chk", TransferAccountID: "loan",
				TransferGroupID: fmt.Sprintf("g-%d", m), Date: due, Payee: "Auto Loan", Amount: usd(-billAmt)},
			domain.Transaction{ID: fmt.Sprintf("car-in-%d", m), AccountID: "loan", TransferAccountID: "alice-chk",
				TransferGroupID: fmt.Sprintf("g-%d", m), Date: due, Payee: "Alice Checking", Amount: usd(billAmt)},
		)
		// Advance NextDue so future payments sit after the paid month.
		rec := kerneltest.All(t, f, kernel.Recurring)[0]
		rec.NextDue = in2026(time.Month(m+1), 10)
		kerneltest.Seed(t, f, kernel.Recurring, rec)

		// Move past the end of month m and snapshot it.
		f.Clock.Set(in2026(time.Month(m+1), 2).Add(12 * time.Hour))
		snaps[m] = takeTransferSnap(t, bAPI, m)
	}

	// Run 5 random lifecycle operations across April..August; ended months 1..3 must never change.
	cancelled := false
	paused := false
	removed := false
	curCat := "transport"
	curAcct := "alice-chk"
	for step := 0; step < 5 && !removed; step++ {
		f.Clock.Set(in2026(time.Month(4+step), 12).Add(12 * time.Hour))
		var (
			opName string
			rec    kernel.Receipt
			err    error
		)
		switch rng.IntN(7) {
		case 0: // cancel or uncancel
			if !cancelled {
				opName = "cancel"
				rec, err = rAPI.Cancel(t.Context(), "Car payment")
				cancelled = true
				seen["cancel"]++
			} else {
				opName = "uncancel"
				rec, err = rAPI.Uncancel(t.Context(), "Car payment")
				cancelled = false
				seen["uncancel"]++
			}
		case 1: // pause or resume
			if !paused {
				opName = "pause"
				rec, err = rAPI.Pause(t.Context(), "rec-car", true)
				paused = true
				seen["pause"]++
			} else {
				opName = "resume"
				rec, err = rAPI.Pause(t.Context(), "rec-car", false)
				paused = false
				seen["resume"]++
			}
		case 2: // recategorize
			form, ferr := rAPI.Form(t.Context(), "rec-car")
			if ferr != nil {
				t.Fatal(ferr)
			}
			if curCat == "transport" {
				curCat = "home"
			} else {
				curCat = "transport"
			}
			form.CategoryID = curCat
			opName = "recategorize:" + curCat
			rec, err = rAPI.Edit(t.Context(), form)
			seen["recategorize"]++
		case 3: // change account owner
			form, ferr := rAPI.Form(t.Context(), "rec-car")
			if ferr != nil {
				t.Fatal(ferr)
			}
			if curAcct == "alice-chk" {
				curAcct = "bob-chk"
			} else {
				curAcct = "alice-chk"
			}
			form.AccountID = curAcct
			opName = "account:" + curAcct
			rec, err = rAPI.Edit(t.Context(), form)
			seen["account"]++
		case 4: // change amount
			form, ferr := rAPI.Form(t.Context(), "rec-car")
			if ferr != nil {
				t.Fatal(ferr)
			}
			form.Amount = usd(-(billAmt + int64(5000*(step+1))))
			opName = "price"
			rec, err = rAPI.Edit(t.Context(), form)
			seen["price"]++
		case 5: // remove (soft-remove)
			opName = "remove"
			rec, err = rAPI.Remove(t.Context(), "rec-car")
			removed = true
			seen["remove"]++
		default: // add another bill mid-year
			opName = "add-other"
			rec, err = rAPI.Add(t.Context(), recurring.Draft{
				ID: fmt.Sprintf("other-%d", step), Name: fmt.Sprintf("Other %d", step),
				Amount: usd(-15000), Cadence: domain.CadenceMonthly, NextDue: in2026(time.Month(5+step), 10),
				AccountID: "bob-chk", CategoryID: "home",
			})
			seen["add-other"]++
		}
		if err != nil {
			t.Fatalf("seed %d step %d (%s): %v", seed, step, opName, err)
		}
		assertTransferSnaps(t, bAPI, snaps, opName)
		checkUndoRedo(t, f, bAPI, rec)
		assertTransferSnaps(t, bAPI, snaps, opName+"+undo+redo")
	}
}

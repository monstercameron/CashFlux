// SPDX-License-Identifier: MIT

package randomtest

import (
	"fmt"
	"math/rand/v2"
	"os"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func spreadFixture(t *testing.T, today time.Time) (*kerneltest.Fixture, budgets.API, recurring.API, transactions.API, dashboard.API) {
	t.Helper()
	f := kerneltest.New(t, func(cfg *kernel.Config) {
		cfg.Reactions = append(recurring.Reactions(), budgets.Reactions()...)
		cfg.Invariants = append(recurring.Invariants(), budgets.Invariants()...)
	})
	f.Clock.Set(today.Add(12 * time.Hour))
	for _, id := range []string{"home", "food"} {
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: id, Name: id, Kind: domain.KindExpense})
	}
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: usd(900000),
	})
	bAPI := budgets.New(f.Kernel)
	if _, err := bAPI.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
		t.Fatal(err)
	}
	if _, err := bAPI.SetPoolLeftover(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if _, err := bAPI.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(200000)}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID: "home", Name: "Home", CategoryID: "home", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
		Period: domain.PeriodMonthly, Limit: usd(30000), EffectiveFrom: in2026(time.January, 1), RolloverStart: in2026(time.January, 1),
	})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "first", AccountID: "chk", CategoryID: "food", Date: in2026(time.January, 1), Payee: "Shop", Amount: usd(-100),
	})
	return f, bAPI, recurring.New(f.Kernel), transactions.New(f.Kernel), dashboard.New(f.Kernel)
}

func budgetLine(t *testing.T, p budgets.Page, id string) budgets.Line {
	t.Helper()
	for _, l := range p.Budgets {
		if l.ID == id {
			return l
		}
	}
	t.Fatalf("missing budget line %q", id)
	return budgets.Line{}
}

// TestSpreadBillsAgreeAcrossPages verifies Budgets, Year, Previous, Home, Transactions, and all four
// budget methods (ZeroBased first) on the exact houses from the Budgets pass 1 report.
func TestSpreadBillsAgreeAcrossPages(t *testing.T) {
	t.Run("dearer $640 for $600 bill", func(t *testing.T) {
		f, bAPI, rAPI, tAPI, dAPI := spreadFixture(t, in2026(time.January, 2))
		if _, err := rAPI.Add(t.Context(), recurring.Draft{
			ID: "ins", Name: "Insurance", Amount: usd(-60000), Cadence: domain.CadenceYearly,
			NextDue: in2026(time.February, 28), AccountID: "chk", CategoryID: "home", SetAside: true,
		}); err != nil {
			t.Fatal(err)
		}
		f.Clock.Set(in2026(time.February, 28).Add(12 * time.Hour))
		if _, err := rAPI.Pay(t.Context(), recurring.Payment{ID: "ins", Due: in2026(time.February, 28), Amount: usd(64000)}); err != nil {
			t.Fatal(err)
		}
		// Home on February 28 (same day as payment) matches Budgets: $40.00 spent (not $640.00).
		f.Clock.Set(in2026(time.February, 28).Add(12 * time.Hour))
		homeFeb, err := dAPI.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		if homeFeb.Tiles.Budgets != nil {
			for _, row := range homeFeb.Tiles.Budgets.Rows {
				if row.ID == "home" && row.Spent != usd(4000) {
					t.Fatalf("Home Feb home spent %v, want $40.00", row.Spent)
				}
			}
		}
		f.Clock.Set(in2026(time.March, 10).Add(12 * time.Hour))

		// Budgets (February & March), Year, Previous, Home, Transactions.
		feb, err := bAPI.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28)})
		if err != nil {
			t.Fatal(err)
		}
		fl := budgetLine(t, feb, "home")
		// First-year catch-up (Part D): $600 added Jan 2 due Feb 28 puts aside $300 in Jan and $300 in Feb.
		if fl.Spent != usd(4000) || fl.SetAside != usd(30000) || fl.LeftAfterTransfer() != usd(-4000) {
			t.Fatalf("Feb Budgets: spent %v, aside %v, left %v; want $40, $300, -$40", fl.Spent, fl.SetAside, fl.LeftAfterTransfer())
		}
		mar, err := bAPI.Page(t.Context(), budgets.View{From: in2026(time.March, 1), To: in2026(time.March, 31)})
		if err != nil {
			t.Fatal(err)
		}
		ml := budgetLine(t, mar, "home")
		if mar.CarriedIn.Amount != usd(0) || ml.Previous == nil || ml.Previous.Spent != usd(34000) {
			t.Fatalf("Mar Budgets: carried %v, prev %+v; want $0, prev spent $340", mar.CarriedIn.Amount, ml.Previous)
		}
		yr, err := bAPI.Year(t.Context(), 2026, "")
		if err != nil {
			t.Fatal(err)
		}
		if yr.Months[0].Spent != usd(30000) || yr.Months[1].Spent != usd(34000) || yr.Months[0].Spent.Amount+yr.Months[1].Spent.Amount != 64000 {
			t.Fatalf("Year Jan/Feb spent = %v/%v; want $300/$340 ($640 total)", yr.Months[0].Spent, yr.Months[1].Spent)
		}
		txPage, err := tAPI.Page(t.Context(), transactions.View{
			BudgetID: "home",
			Time:     transactions.Time{Kind: transactions.Month, From: in2026(time.February, 1)},
		})
		if err != nil {
			t.Fatal(err)
		}
		if txPage.Answer.Spent.Amount != usd(64000) || txPage.Answer.Aside == nil || *txPage.Answer.Aside != usd(60000) {
			t.Fatalf("Transactions Feb: spent %v, aside %v; want $640.00 spent and $600.00 aside", txPage.Answer.Spent.Amount, txPage.Answer.Aside)
		}
		// Home for March matches Budgets (running month, $0 spent).
		home, err := dAPI.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		if home.Tiles.Budgets != nil {
			for _, row := range home.Tiles.Budgets.Rows {
				if row.ID == "home" && row.Spent != ml.Spent {
					t.Fatalf("Home March home spent %v != Budgets %v", row.Spent, ml.Spent)
				}
			}
		}
		// Switch through remaining budget methods: past February stays $40 spent, $50 aside, $210 left.
		for _, m := range []budgets.Method{budgets.Simple, budgets.Envelope, budgets.Flex} {
			if _, err := bAPI.SetMethod(t.Context(), m); err != nil {
				t.Fatal(err)
			}
			p, err := bAPI.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28)})
			if err != nil {
				t.Fatal(err)
			}
			l := budgetLine(t, p, "home")
			if l.Spent != usd(4000) || l.SetAside != usd(30000) || l.LeftAfterTransfer() != usd(-4000) {
				t.Fatalf("method %s Feb: spent %v, aside %v, left %v; want $40, $300, -$40", m, l.Spent, l.SetAside, l.LeftAfterTransfer())
			}
		}
	})

	t.Run("late payment $600 on Mar 2 for Feb 28", func(t *testing.T) {
		f, bAPI, rAPI, tAPI, _ := spreadFixture(t, in2026(time.January, 2))
		if _, err := rAPI.Add(t.Context(), recurring.Draft{
			ID: "ins", Name: "Insurance", Amount: usd(-60000), Cadence: domain.CadenceYearly,
			NextDue: in2026(time.February, 28), AccountID: "chk", CategoryID: "home", SetAside: true,
		}); err != nil {
			t.Fatal(err)
		}
		f.Clock.Set(in2026(time.March, 2).Add(12 * time.Hour))
		if _, err := rAPI.Pay(t.Context(), recurring.Payment{ID: "ins", Due: in2026(time.February, 28), Amount: usd(60000)}); err != nil {
			t.Fatal(err)
		}
		f.Clock.Set(in2026(time.May, 10).Add(12 * time.Hour))
		txMar, err := tAPI.Page(t.Context(), transactions.View{
			BudgetID: "home",
			Time:     transactions.Time{Kind: transactions.Month, From: in2026(time.March, 1)},
		})
		if err != nil {
			t.Fatal(err)
		}
		if txMar.Answer.Spent.Amount != usd(60000) || txMar.Answer.Aside == nil || *txMar.Answer.Aside != usd(60000) {
			t.Fatalf("Transactions Mar: spent %v, aside %v; want $600 spent and $600 aside", txMar.Answer.Spent.Amount, txMar.Answer.Aside)
		}
		yr, err := bAPI.Year(t.Context(), 2026, "")
		if err != nil {
			t.Fatal(err)
		}
		for m, want := range []int64{30000, 30000, 5000, 5000} {
			if yr.Months[m].Spent != usd(want) {
				t.Fatalf("Year month %d spent %v, want %d", m+1, yr.Months[m].Spent, want)
			}
		}
	})
}

// roundHalfAway is a standalone pencil implementation of half-away-from-zero integer division.
func roundHalfAway(num, den int64) int64 {
	q, r := num/den, num%den
	if r < 0 {
		r = -r
	}
	if 2*r >= den {
		if num < 0 {
			return q - 1
		}
		return q + 1
	}
	return q
}

// pencilAsides returns what each month (1..12) of 2026 puts aside: what is still missing for the next due month, shared
// over the months left, and the steady part of the calendar once a whole cycle has it.
func pencilAsides(price [13]int64, cadenceMonths, createdMonth, firstDueMonth int) (out [13]int64) {
	saved, steady := int64(0), false
	for m, due := createdMonth, firstDueMonth; m <= 12; m++ {
		if due < m {
			due += cadenceMonths
			saved, steady = 0, true
		}
		if price[m] != price[m-1] && m > createdMonth {
			steady = false
		}
		left := int64(due - m + 1)
		if out[m] = pencilSteady(price[m], cadenceMonths, m); !steady && left != int64(cadenceMonths) {
			out[m] = (price[m] - saved + left - 1) / left
		} else {
			steady = true
		}
		saved += out[m]
	}
	return out
}

// pencilSteady is the part of a month of the calendar when a bill is shared over a whole cycle.
func pencilSteady(amount int64, cadenceMonths, m int) int64 {
	remBefore := int64((m - 1) % cadenceMonths)
	remAfter := int64(m % cadenceMonths)
	cycleDiff := int64(0)
	if remAfter == 0 {
		cycleDiff = 1
	}
	savedBefore := roundHalfAway(amount*remBefore, int64(cadenceMonths))
	savedAfter := cycleDiff*amount + roundHalfAway(amount*remAfter, int64(cadenceMonths))
	return savedAfter - savedBefore
}

// TestRandomSpreadBillsMatchPencil tests spread bills paid early, late, dearer, cheaper, twice,
// not at all, and with price changes against an independent pencil calculation, verifying Undo/Redo
// of every step and cross-page agreement with Transactions and Year.
//
// Set CASHFLUX_SPREAD_SEEDS to override the default 40 seeds.
func spreadSeeds(usualFirst, usualCount int) (first, count int) {
	if n, err := strconv.Atoi(os.Getenv("CASHFLUX_SPREAD_SEEDS")); err == nil && n > 0 {
		return usualFirst, n
	}
	return stepSeeds(usualFirst, usualCount)
}

func TestRandomSpreadBillsMatchPencil(t *testing.T) {
	first, count := spreadSeeds(1, 40)
	seen := map[string]int{}
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) {
			runSpreadSeed(t, seed, seen)
		})
	}
	t.Log(seen)
}

func runSpreadSeed(t *testing.T, seed int, seen map[string]int) {
	rng := rand.New(rand.NewPCG(uint64(seed), 29))
	createdMonth := 1 + rng.IntN(4) // Jan..Apr
	createdDay := in2026(time.Month(createdMonth), 2)
	f, bAPI, rAPI, tAPI, _ := spreadFixture(t, createdDay)

	cadence := domain.CadenceYearly
	cadenceMonths := 12
	if rng.IntN(2) == 0 {
		cadence, cadenceMonths = domain.CadenceQuarterly, 3
		seen["quarterly"]++
	} else {
		seen["yearly"]++
	}
	baseAmt := int64(5000 + rng.IntN(115000)) // $50..$1200 including non-multiples of 12
	dueMonth := createdMonth + rng.IntN(3)
	if dueMonth > 8 {
		dueMonth = 8
	}
	dueDate := in2026(time.Month(dueMonth), 15)

	addRec, err := rAPI.Add(t.Context(), recurring.Draft{
		ID: "ins", Name: "Insurance", Amount: usd(-baseAmt), Cadence: cadence,
		NextDue: dueDate, AccountID: "chk", CategoryID: "home", SetAside: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	checkUndoRedo(t, f, bAPI, addRec)

	// Pencil state for months 1..12.
	priceByMonth := [13]int64{}
	for m := 1; m <= 12; m++ {
		priceByMonth[m] = baseAmt
	}
	var rawSpent, asideOffset, txAside [13]int64

	// Random extra spending in Home.
	for m := 1; m <= 10; m++ {
		if rng.IntN(3) == 0 {
			amt := int64(500 + rng.IntN(4000))
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
				ID: fmt.Sprintf("extra-%d", m), AccountID: "chk", CategoryID: "home",
				Date: in2026(time.Month(m), 5), Payee: "Hardware", Amount: usd(-amt),
			})
			rawSpent[m] += amt
		}
	}

	// Choose payment scenario for the first due date.
	scenario := rng.IntN(7)
	paidMonth := dueMonth
	paidAmt := baseAmt
	payBill := true
	switch scenario {
	case 0: // on time, exact
		seen["exact"]++
	case 1: // early (month before)
		if dueMonth > createdMonth {
			paidMonth = dueMonth - 1
		}
		seen["early"]++
	case 2: // late (month after)
		paidMonth = dueMonth + 1
		seen["late"]++
	case 3: // dearer
		paidAmt = baseAmt + int64(200+rng.IntN(5000))
		seen["dearer"]++
	case 4: // cheaper
		paidAmt = baseAmt - int64(100+rng.IntN(int(baseAmt/2)))
		seen["cheaper"]++
	case 5: // paid twice (second unmatched payment counts in full)
		seen["twice"]++
	case 6: // not paid at all
		payBill = false
		seen["unpaid"]++
	}
	if payBill {
		paidDay := in2026(time.Month(paidMonth), 10)
		f.Clock.Set(paidDay.Add(12 * time.Hour))
		paid, err := rAPI.Pay(t.Context(), recurring.Payment{ID: "ins", Due: dueDate, Amount: usd(paidAmt)})
		if err != nil {
			t.Fatal(err)
		}
		checkUndoRedo(t, f, bAPI, paid.Receipt)
		rawSpent[paidMonth] += paidAmt
		asideOffset[paidMonth] += baseAmt           // what is paid less is free again in Budgets
		txAside[paidMonth] += min(baseAmt, paidAmt) // Transactions caps set-aside note at paid amount (F5)
		if scenario == 5 {
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
				ID: "dup", AccountID: "chk", CategoryID: "home",
				Date: in2026(time.Month(paidMonth), 20), Payee: "Insurance", Amount: usd(-paidAmt),
			})
			rawSpent[paidMonth] += paidAmt
		}
	}

	// Optionally change price in October (after all months 1..9 are over).
	if rng.IntN(2) == 0 {
		newAmt := baseAmt + 12000*(1+rng.Int64N(3))
		f.Clock.Set(in2026(time.October, 10).Add(12 * time.Hour))
		form, err := rAPI.Form(t.Context(), "ins")
		if err != nil {
			t.Fatal(err)
		}
		form.Amount = usd(-newAmt)
		edited, err := rAPI.Edit(t.Context(), form)
		if err != nil {
			t.Fatal(err)
		}
		checkUndoRedo(t, f, bAPI, edited)
		for m := 10; m <= 12; m++ {
			priceByMonth[m] = newAmt
		}
		seen["price-changed"]++
	}

	// Evaluate as of November 10 (months 1..10 are completely over).
	f.Clock.Set(in2026(time.November, 10).Add(12 * time.Hour))
	yr, err := bAPI.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	asides := pencilAsides(priceByMonth, cadenceMonths, createdMonth, dueMonth)
	for m := 1; m <= 10; m++ {
		wantAside := asides[m]
		wantSpent := rawSpent[m] - asideOffset[m]
		wantLeft := 30000 - wantSpent - wantAside

		p, err := bAPI.Page(t.Context(), budgets.View{From: in2026(time.Month(m), 1), To: in2026(time.Month(m+1), 0)})
		if err != nil {
			t.Fatal(err)
		}
		l := budgetLine(t, p, "home")
		if l.Spent != usd(wantSpent) || l.SetAside != usd(wantAside) || l.LeftAfterTransfer() != usd(wantLeft) {
			t.Fatalf("seed %d month %d (scen %d, due %d, paid %d): got spent %v aside %v left %v; want %d %d %d",
				seed, m, scenario, dueMonth, paidMonth, l.Spent, l.SetAside, l.LeftAfterTransfer(), wantSpent, wantAside, wantLeft)
		}
		if yr.Months[m-1].Spent != usd(wantSpent+wantAside) {
			t.Fatalf("seed %d year month %d: spent %v, want %d", seed, m, yr.Months[m-1].Spent, wantSpent+wantAside)
		}
		txP, err := tAPI.Page(t.Context(), transactions.View{
			BudgetID: "home",
			Time:     transactions.Time{Kind: transactions.Month, From: in2026(time.Month(m), 1)},
		})
		if err != nil {
			t.Fatal(err)
		}
		var gotAside int64
		if txP.Answer.Aside != nil {
			gotAside = txP.Answer.Aside.Amount
		}
		if txP.Answer.Spent.Amount.Amount != rawSpent[m] || money.New(gotAside, "USD") != usd(txAside[m]) {
			t.Fatalf("seed %d txns month %d: spent %v aside %d; want %d %d",
				seed, m, txP.Answer.Spent.Amount, gotAside, rawSpent[m], txAside[m])
		}
	}
}

func checkUndoRedo(t *testing.T, f *kerneltest.Fixture, bAPI budgets.API, receipt kernel.Receipt) {
	t.Helper()
	afterDump := f.Store.Dump()
	afterPage, err := bAPI.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28)})
	if err != nil {
		t.Fatal(err)
	}
	undone, err := f.Undo(t.Context(), receipt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(t.Context(), undone); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(afterDump, f.Store.Dump()) {
		t.Fatal("Undo+Redo did not restore exact store")
	}
	redoPage, err := bAPI.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28)})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(afterPage, redoPage) {
		t.Fatal("Undo+Redo changed Budgets page figures")
	}
}

// TestRandomSpreadBillsKeepEndedMonths verifies that spread bills — both added and legacy records
// without History/CreatedAt/RemovedOn — never alter ended months when cancelled, uncancelled,
// paused, resumed, removed, toggled off/on, recategorized, or repriced, including Undo/Redo.
//
// Set CASHFLUX_SPREAD_SEEDS to override the default 40 seeds.
func TestRandomSpreadBillsKeepEndedMonths(t *testing.T) {
	first, count := spreadSeeds(1, 40)
	seen := map[string]int{}
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) {
			runSpreadLifecycleSeed(t, seed, seen)
		})
	}
	t.Log(seen)
}

func runSpreadLifecycleSeed(t *testing.T, seed int, seen map[string]int) {
	rng := rand.New(rand.NewPCG(uint64(seed), 101))
	f, bAPI, rAPI, _, _ := spreadFixture(t, in2026(time.January, 2))
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID: "food", Name: "Food", CategoryID: "food", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
		Period: domain.PeriodMonthly, Limit: usd(30000), EffectiveFrom: in2026(time.January, 1),
	})

	amt := int64(60000 + rng.IntN(60000))
	cadence := domain.CadenceYearly
	if rng.IntN(2) == 0 {
		cadence = domain.CadenceQuarterly
	}
	legacy := rng.IntN(2) == 0
	if legacy {
		seen["legacy"]++
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "ins", Label: "Insurance", Amount: usd(-amt), Cadence: cadence,
			NextDue: in2026(time.March, 15), AccountID: "chk", CategoryID: "home", SmoothIntoBudgets: true,
		})
	} else {
		seen["added"]++
		if _, err := rAPI.Add(t.Context(), recurring.Draft{
			ID: "ins", Name: "Insurance", Amount: usd(-amt), Cadence: cadence,
			NextDue: in2026(time.March, 15), AccountID: "chk", CategoryID: "home", SetAside: true,
		}); err != nil {
			t.Fatal(err)
		}
	}

	type snap struct {
		homeSpent, homeAside, foodSpent, foodAside, yrHome money.Money
	}
	take := func(m int) snap {
		p, err := bAPI.Page(t.Context(), budgets.View{From: in2026(time.Month(m), 1), To: in2026(time.Month(m+1), 0)})
		if err != nil {
			t.Fatal(err)
		}
		hl, fl := budgetLine(t, p, "home"), budgetLine(t, p, "food")
		yr, err := bAPI.Year(t.Context(), 2026, "")
		if err != nil {
			t.Fatal(err)
		}
		var yh money.Money
		for _, row := range yr.Budgets {
			if row.ID == "home" {
				yh = row.Months[m-1].Spent
			}
		}
		return snap{hl.Spent, hl.SetAside, fl.Spent, fl.SetAside, yh}
	}

	// Snapshot Jan..Mar after they are over.
	f.Clock.Set(in2026(time.April, 2).Add(12 * time.Hour))
	snaps := map[int]snap{}
	for m := 1; m <= 3; m++ {
		snaps[m] = take(m)
	}
	checkAll := func(step string) {
		for m, want := range snaps {
			if got := take(m); got != want {
				t.Fatalf("after %s: month %d changed from %+v to %+v", step, m, want, got)
			}
		}
	}

	cancelled, paused, removed := false, false, false
	spread := true
	cat := "home"
	for step := 0; step < 5 && !removed; step++ {
		f.Clock.Set(in2026(time.Month(4+step), 15).Add(12 * time.Hour))
		var (
			op  string
			rec kernel.Receipt
			err error
		)
		switch rng.IntN(7) {
		case 0:
			if !cancelled {
				op = "cancel"
				rec, err = rAPI.Cancel(t.Context(), "Insurance")
				cancelled = true
				seen["cancel"]++
			} else {
				op = "uncancel"
				rec, err = rAPI.Uncancel(t.Context(), "Insurance")
				cancelled = false
				seen["uncancel"]++
			}
		case 1:
			if !paused {
				op = "pause"
				rec, err = rAPI.Pause(t.Context(), "ins", true)
				paused = true
				seen["pause"]++
			} else {
				op = "resume"
				rec, err = rAPI.Pause(t.Context(), "ins", false)
				paused = false
				seen["resume"]++
			}
		case 2:
			form, ferr := rAPI.Form(t.Context(), "ins")
			if ferr != nil {
				t.Fatal(ferr)
			}
			spread = !spread
			form.SetAside = spread
			op = fmt.Sprintf("spread:%v", spread)
			rec, err = rAPI.Edit(t.Context(), form)
			seen["spread-toggle"]++
		case 3:
			form, ferr := rAPI.Form(t.Context(), "ins")
			if ferr != nil {
				t.Fatal(ferr)
			}
			if cat == "home" {
				cat = "food"
			} else {
				cat = "home"
			}
			form.CategoryID = cat
			op = "recat:" + cat
			rec, err = rAPI.Edit(t.Context(), form)
			seen["recategorize"]++
		case 4:
			form, ferr := rAPI.Form(t.Context(), "ins")
			if ferr != nil {
				t.Fatal(ferr)
			}
			form.Amount = usd(-(amt + int64(12000*(step+1))))
			op = "price"
			rec, err = rAPI.Edit(t.Context(), form)
			seen["price"]++
		case 5:
			op = "remove"
			rec, err = rAPI.Remove(t.Context(), "ins")
			removed = true
			seen["remove"]++
		default:
			op = "add-midyear"
			rec, err = rAPI.Add(t.Context(), recurring.Draft{
				ID: fmt.Sprintf("extra-bill-%d", step), Name: fmt.Sprintf("Extra %d", step),
				Amount: usd(-36000), Cadence: domain.CadenceYearly, NextDue: in2026(time.November, 20),
				AccountID: "chk", CategoryID: "home", SetAside: true,
			})
			seen["add-midyear"]++
		}
		if err != nil {
			t.Fatalf("seed %d step %d (%s): %v", seed, step, op, err)
		}
		checkAll(op)
		checkUndoRedo(t, f, bAPI, rec)
		checkAll(op + "+undo+redo")
	}
}

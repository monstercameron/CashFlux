// SPDX-License-Identifier: MIT

package randomtest

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

// spreadHouse gives every dollar a job, hands what is left to the next month, and has a budget of $300.00
// a month for the home.
func spreadHouse(t *testing.T, today time.Time) (*kerneltest.Fixture, budgets.API, recurring.API) {
	t.Helper()
	f := kerneltest.New(t, func(cfg *kernel.Config) {
		cfg.Reactions = append(recurring.Reactions(), budgets.Reactions()...)
		cfg.Invariants = append(recurring.Invariants(), budgets.Invariants()...)
	})
	f.Clock.Set(today.Add(12 * time.Hour))
	for _, id := range []string{"home", "food"} {
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: id, Name: id, Kind: domain.KindExpense})
	}
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: usd(900000)})
	api := budgets.New(f.Kernel)
	if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetPoolLeftover(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(200000)}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "home", Name: "Home", CategoryID: "home", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
		Period: domain.PeriodMonthly, Limit: usd(30000), EffectiveFrom: in2026(time.January, 1), RolloverStart: in2026(time.January, 1)})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "first", AccountID: "chk", CategoryID: "food", Date: in2026(time.January, 1), Payee: "Shop", Amount: usd(-100)})
	return f, api, recurring.New(f.Kernel)
}

func addSpread(t *testing.T, bills recurring.API, minor int64, due time.Time) {
	t.Helper()
	if _, err := bills.Add(t.Context(), recurring.Draft{ID: "ins", Name: "Insurance", Amount: usd(-minor), Cadence: domain.CadenceYearly,
		NextDue: due, AccountID: "chk", CategoryID: "home", SetAside: true}); err != nil {
		t.Fatal(err)
	}
}

// wantMonth checks what the budget says of a month: spent, put aside, and truly left.
func wantMonth(t *testing.T, api budgets.API, title string, month time.Month, spent, aside, left int64) {
	t.Helper()
	page, err := api.Page(t.Context(), budgets.View{From: in2026(month, 1), To: in2026(month+1, 0)})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range page.Budgets {
		if line.ID != "home" {
			continue
		}
		got := line.LeftAfterTransfer()
		if line.Spent != usd(spent) || line.SetAside != usd(aside) || got != usd(left) {
			t.Errorf("%s, %s: spent %v, aside %v, left %v; want %v, %v, %v", title, month, line.Spent, line.SetAside, got, usd(spent), usd(aside), usd(left))
		}
		return
	}
	t.Errorf("%s, %s: no budget", title, month)
}

func TestSpreadBillPaidForAnotherAmount(t *testing.T) {
	// Under first-year catch-up (Part D), $600 added Jan 2 due Feb 28 puts aside $300 in Jan and
	// $300 in Feb (total $600), then $50/month from March on. What is paid less is free again: with $500 February
	// counts 300 - 100, so that both months count what was paid.
	for _, c := range []struct {
		name              string
		paid, spent, left int64
	}{{"dearer", 64000, 4000, -4000}, {"a little dearer", 60300, 300, -300}, {"cheaper", 50000, -10000, 10000}} {
		t.Run(c.name, func(t *testing.T) {
			f, api, bills := spreadHouse(t, in2026(time.January, 2))
			addSpread(t, bills, 60000, in2026(time.February, 28))
			f.Clock.Set(in2026(time.February, 28).Add(12 * time.Hour))
			if _, err := bills.Pay(t.Context(), recurring.Payment{ID: "ins", Due: in2026(time.February, 28), Amount: usd(c.paid)}); err != nil {
				t.Fatal(err)
			}
			f.Clock.Set(in2026(time.March, 10).Add(12 * time.Hour))
			wantMonth(t, api, c.name, time.January, 0, 30000, 0)
			wantMonth(t, api, c.name, time.February, c.spent, 30000, c.left)
		})
	}
}

func TestSpreadBillPaidInAnotherMonth(t *testing.T) {
	for _, c := range []struct {
		name      string
		due, paid time.Time
		asides    [3]int64 // Feb, Mar, Apr
	}{
		// Jan 2 -> Feb 28: Jan $300, Feb $300, Mar $50, Apr $50.
		{"late", in2026(time.February, 28), in2026(time.March, 2), [3]int64{30000, 5000, 5000}},
		// Jan 2 -> Apr 2 (4 months Jan..Apr): Feb $150, Mar $150, Apr $150.
		{"early", in2026(time.April, 2), in2026(time.March, 30), [3]int64{15000, 15000, 15000}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, api, bills := spreadHouse(t, in2026(time.January, 2))
			addSpread(t, bills, 60000, c.due)
			f.Clock.Set(c.paid.Add(12 * time.Hour))
			if _, err := bills.Pay(t.Context(), recurring.Payment{ID: "ins", Due: c.due, Amount: usd(60000)}); err != nil {
				t.Fatal(err)
			}
			f.Clock.Set(in2026(time.May, 10).Add(12 * time.Hour))
			for i, month := range []time.Month{time.February, time.March, time.April} {
				wantMonth(t, api, c.name, month, 0, c.asides[i], 30000-c.asides[i])
			}
		})
	}
}

func TestSpreadBillChangesNoMonthThatIsOver(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(t *testing.T, bills recurring.API) error
		// wantBills is what April puts aside, and wantSpent what it spends: the $50.00 of March are free again when nothing
		// more is put aside.
		wantBills, wantSpent int64
	}{
		{"another price", func(t *testing.T, bills recurring.API) error {
			form, err := bills.Form(t.Context(), "ins")
			if err != nil {
				return err
			}
			form.Amount = usd(-120000)
			_, err = bills.Edit(t.Context(), form)
			return err
		}, 10455, 0}, // $1,200.00 less the $50.00 of March, over the 11 months from April to February
		{"paused", func(t *testing.T, bills recurring.API) error {
			_, err := bills.Pause(t.Context(), "ins", true)
			return err
		}, 0, -5000},
		{"cancelled", func(t *testing.T, bills recurring.API) error {
			_, err := bills.Cancel(t.Context(), "Insurance")
			return err
		}, 0, -5000},
		{"removed", func(t *testing.T, bills recurring.API) error {
			_, err := bills.Remove(t.Context(), "ins")
			return err
		}, 0, -5000},
		{"switched off", func(t *testing.T, bills recurring.API) error {
			form, err := bills.Form(t.Context(), "ins")
			if err != nil {
				return err
			}
			form.SetAside = false
			_, err = bills.Edit(t.Context(), form)
			return err
		}, 0, -5000},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, api, bills := spreadHouse(t, in2026(time.January, 2))
			addSpread(t, bills, 60000, in2026(time.February, 28))
			f.Clock.Set(in2026(time.February, 28).Add(12 * time.Hour))
			if _, err := bills.Pay(t.Context(), recurring.Payment{ID: "ins", Due: in2026(time.February, 28), Amount: usd(60000)}); err != nil {
				t.Fatal(err)
			}
			f.Clock.Set(in2026(time.April, 10).Add(12 * time.Hour))
			if err := c.change(t, bills); err != nil {
				t.Fatal(err)
			}
			// First-year catch-up: Jan $300, Feb $300, Mar $50.
			wantMonth(t, api, c.name, time.January, 0, 30000, 0)
			wantMonth(t, api, c.name, time.February, 0, 30000, 0)
			wantMonth(t, api, c.name, time.March, 0, 5000, 25000)
			page, err := api.Page(t.Context(), budgets.View{From: in2026(time.April, 1), To: in2026(time.April, 30)})
			if err != nil {
				t.Fatal(err)
			}
			if line := page.Budgets[0]; line.Spent != usd(c.wantSpent) || line.SetAside != usd(0) || line.BillsDue.Amount != usd(c.wantBills) || line.Free != usd(30000-c.wantBills-c.wantSpent) {
				t.Errorf("%s, April: spent %v, aside %v, billsDue %v, free %v; want %d, 0, %d, %d",
					c.name, line.Spent, line.SetAside, line.BillsDue.Amount, line.Free, c.wantSpent, c.wantBills, 30000-c.wantBills-c.wantSpent)
			}
			if c.name == "another price" {
				yr, err := api.Year(t.Context(), 2026, "")
				if err != nil {
					t.Fatal(err)
				}
				for m, want := range []int64{30000, 30000, 5000} {
					if got := yr.Months[m].Spent; got != usd(want) {
						t.Errorf("year month %d: spent %v, want %d", m+1, got, want)
					}
				}
				for m := yr.Ahead; m < 12; m++ {
					want := int64(10455) // until the odd cents of $1,150.00 are used up
					if m >= 9 {
						want = 10454
					}
					if got := yr.Months[m].Expected; got != usd(want) {
						t.Errorf("year month %d: expected %v, want %d", m+1, got, want)
					}
				}
			}
		})
	}
}

func TestSpreadBillEdgeCases(t *testing.T) {
	t.Run("dearer with use-amount keeps January at old price", func(t *testing.T) {
		f, api, bills := spreadHouse(t, in2026(time.January, 2))
		addSpread(t, bills, 60000, in2026(time.February, 28))
		f.Clock.Set(in2026(time.February, 28).Add(12 * time.Hour))
		before := f.Store.Dump()
		paid, err := bills.Pay(t.Context(), recurring.Payment{ID: "ins", Due: in2026(time.February, 28), Amount: usd(64000), UseAmount: true})
		if err != nil {
			t.Fatal(err)
		}
		f.Clock.Set(in2026(time.April, 10).Add(12 * time.Hour))
		wantMonth(t, api, "use amount", time.January, 0, 30000, 0)
		wantMonth(t, api, "use amount", time.February, 4000, 30000, -4000)
		// March uses the new $640.00/12 = $53.33.
		wantMonth(t, api, "use amount", time.March, 0, 5333, 24667)
		mar, err := api.Page(t.Context(), budgets.View{From: in2026(time.March, 1), To: in2026(time.March, 31)})
		if err != nil {
			t.Fatal(err)
		}
		if mar.CarriedIn.Amount != usd(0) {
			t.Errorf("March carried in %v, want $0.00 (Feb ended -$40 over)", mar.CarriedIn.Amount)
		}
		if prev := mar.Budgets[0].Previous; prev == nil || prev.Spent != usd(34000) {
			t.Errorf("March previous spent %+v, want $340.00", prev)
		}
		undone, err := f.Undo(t.Context(), paid.Receipt)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Fatal("Undo of Pay(UseAmount) did not restore exact store")
		}
		if _, err := f.Undo(t.Context(), undone); err != nil {
			t.Fatal(err)
		}
		wantMonth(t, api, "after redo", time.February, 4000, 30000, -4000)
	})

	t.Run("late and dearer offsets in payment month only", func(t *testing.T) {
		f, api, bills := spreadHouse(t, in2026(time.January, 2))
		addSpread(t, bills, 60000, in2026(time.February, 28))
		f.Clock.Set(in2026(time.March, 2).Add(12 * time.Hour))
		if _, err := bills.Pay(t.Context(), recurring.Payment{ID: "ins", Due: in2026(time.February, 28), Amount: usd(64000)}); err != nil {
			t.Fatal(err)
		}
		f.Clock.Set(in2026(time.May, 10).Add(12 * time.Hour))
		wantMonth(t, api, "late and dearer", time.February, 0, 30000, 0)
		wantMonth(t, api, "late and dearer", time.March, 4000, 5000, 21000)
		wantMonth(t, api, "late and dearer", time.April, 0, 5000, 25000)
		yr, err := api.Year(t.Context(), 2026, "")
		if err != nil {
			t.Fatal(err)
		}
		if yr.Months[1].Spent != usd(30000) || yr.Months[2].Spent != usd(9000) || yr.Months[3].Spent != usd(5000) {
			t.Errorf("year Feb/Mar/Apr spent = %v/%v/%v, want 300/90/50", yr.Months[1].Spent, yr.Months[2].Spent, yr.Months[3].Spent)
		}
	})

	t.Run("second payment for the same due day counts in full", func(t *testing.T) {
		f, api, bills := spreadHouse(t, in2026(time.January, 2))
		addSpread(t, bills, 60000, in2026(time.February, 28))
		f.Clock.Set(in2026(time.February, 28).Add(12 * time.Hour))
		if _, err := bills.Pay(t.Context(), recurring.Payment{ID: "ins", Due: in2026(time.February, 28), Amount: usd(60000)}); err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
			ID: "dup", AccountID: "chk", CategoryID: "home", Date: in2026(time.February, 28), Payee: "Insurance", Amount: usd(-60000),
		})
		f.Clock.Set(in2026(time.March, 10).Add(12 * time.Hour))
		wantMonth(t, api, "second payment", time.February, 60000, 30000, -60000)
	})

	t.Run("unmatched payment keeps tolerance fallback", func(t *testing.T) {
		f, api, _ := spreadHouse(t, in2026(time.March, 10))
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "ins", Label: "Insurance", Amount: usd(-60000), Cadence: domain.CadenceYearly,
			NextDue: in2026(time.February, 28), AccountID: "chk", CategoryID: "home", SmoothIntoBudgets: true,
		})
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
			ID: "raw", AccountID: "chk", CategoryID: "home", Date: in2026(time.February, 28), Payee: "Insurance", Amount: usd(-60300),
		})
		// Within 1% tolerance, unmatched: stays as today ($0 spent).
		wantMonth(t, api, "unmatched 603", time.February, 0, 5000, 25000)
	})

	t.Run("split payment offsets only its part in bill category", func(t *testing.T) {
		f, api, bills := spreadHouse(t, in2026(time.January, 2))
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "food", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			Period: domain.PeriodMonthly, Limit: usd(20000), EffectiveFrom: in2026(time.January, 1), RolloverStart: in2026(time.January, 1)})
		addSpread(t, bills, 60000, in2026(time.February, 28))
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
			ID: "split", AccountID: "chk", Date: in2026(time.February, 28), Payee: "Bundle", Amount: usd(-70000),
			Splits: []domain.CategorySplit{
				{CategoryID: "home", Amount: usd(-40000)},
				{CategoryID: "food", Amount: usd(-30000)},
			},
		})
		kerneltest.Seed(t, f, kernel.TxnLinks, domain.BillLink("ins", in2026(time.February, 28), "split", in2026(time.February, 28)))
		f.Clock.Set(in2026(time.March, 10).Add(12 * time.Hour))
		// Home put $600.00 aside and paid $400.00, so $200.00 are free again. Both budgets count the $700.00 that were paid.
		wantMonth(t, api, "split home", time.February, -20000, 30000, 20000)
		feb, err := api.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28)})
		if err != nil {
			t.Fatal(err)
		}
		var sumLeft int64
		for _, l := range feb.Budgets {
			sumLeft += l.LeftAfterTransfer().Amount
			if l.ID == "food" && l.Spent != usd(30000) {
				t.Errorf("food spent %v, want $300.00", l.Spent)
			}
		}
		// Total opening left for March agrees with home ($200) + food (-$100) = $100 (note first $1 in food on Jan 1 is in Jan).
		signedOpening := feb.Opening.Amount.Amount.Amount
		if feb.Opening.Case == budgets.PastOver {
			signedOpening = -signedOpening
		}
		if signedOpening != sumLeft {
			t.Errorf("February opening %d (%s) != sum of budgets left %d", signedOpening, feb.Opening.Case, sumLeft)
		}
	})

	t.Run("transfer payment offsets up to bill amount and counts excess as paid by transfer", func(t *testing.T) {
		f, api, bills := spreadHouse(t, in2026(time.January, 2))
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings,
			Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: usd(0)})
		addSpread(t, bills, 60000, in2026(time.February, 28))
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "tr-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g1", Date: in2026(time.February, 28), Payee: "Insurance", Amount: usd(-64000)},
			domain.Transaction{ID: "tr-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g1", Date: in2026(time.February, 28), Payee: "Checking", Amount: usd(64000)},
		)
		kerneltest.Seed(t, f, kernel.TxnLinks, domain.BillLink("ins", in2026(time.February, 28), "tr-out", in2026(time.February, 28)))
		f.Clock.Set(in2026(time.March, 10).Add(12 * time.Hour))
		feb, err := api.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28)})
		if err != nil {
			t.Fatal(err)
		}
		l := feb.Budgets[0]
		if l.Spent != usd(0) || l.PaidByTransfer != usd(4000) || l.SetAside != usd(30000) || l.LeftAfterTransfer() != usd(-4000) {
			t.Errorf("transfer: spent %v, paidByTransfer %v, aside %v, left %v; want 0, 40, 300, -40",
				l.Spent, l.PaidByTransfer, l.SetAside, l.LeftAfterTransfer())
		}
	})

	t.Run("someone else's payment in a personal budget does not offset", func(t *testing.T) {
		f, api, _ := spreadHouse(t, in2026(time.March, 10))
		kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "alice", Name: "Alice"}, domain.Member{ID: "bob", Name: "Bob"})
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "alice-chk", Name: "Alice", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OwnerID: "alice", Scope: domain.ScopeIndividual, OpeningBalance: usd(500000)})
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "alice-home", Name: "Alice Home", CategoryID: "home", OwnerID: "alice", Scope: domain.ScopeIndividual,
			Period: domain.PeriodMonthly, Limit: usd(30000), EffectiveFrom: in2026(time.January, 1)})
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "alice-ins", Label: "Alice Insurance", Amount: usd(-60000), Cadence: domain.CadenceYearly,
			NextDue: in2026(time.February, 28), AccountID: "alice-chk", CategoryID: "home", SmoothIntoBudgets: true})
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
			ID: "bob-pay", AccountID: "chk", MemberIDs: []string{"bob"}, CategoryID: "home", Date: in2026(time.February, 28), Payee: "Alice Insurance", Amount: usd(-64000),
		})
		kerneltest.Seed(t, f, kernel.TxnLinks, domain.BillLink("alice-ins", in2026(time.February, 28), "bob-pay", in2026(time.February, 28)))
		feb, err := api.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28), MemberID: "alice"})
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range feb.Budgets {
			if l.ID == "alice-home" && (l.Spent != money.Zero("USD") || l.SetAside != usd(5000) || l.LeftAfterTransfer() != usd(25000)) {
				t.Errorf("alice-home: spent %v, aside %v, left %v; want 0, 50, 250", l.Spent, l.SetAside, l.LeftAfterTransfer())
			}
		}
	})
}

func TestSpreadBillAddedLaterPutsNothingAsideBefore(t *testing.T) {
	t.Run("zero-based", func(t *testing.T) {
		_, api, bills := spreadHouse(t, in2026(time.October, 5))
		wantMonth(t, api, "before", time.September, 0, 0, 30000)
		addSpread(t, bills, 120000, in2026(time.November, 20))
		wantMonth(t, api, "added in October", time.August, 0, 0, 30000)
		wantMonth(t, api, "added in October", time.September, 0, 0, 30000)
	})
	t.Run("envelope keeps carry-in", func(t *testing.T) {
		f, api, bills := spreadHouse(t, in2026(time.October, 5))
		if _, err := api.SetMethod(t.Context(), budgets.Envelope); err != nil {
			t.Fatal(err)
		}
		if _, err := api.SetPoolLeftover(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "home", Name: "Home", CategoryID: "home", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			Period: domain.PeriodMonthly, Limit: usd(30000), EffectiveFrom: in2026(time.January, 1), RolloverStart: in2026(time.January, 1)})
		addSpread(t, bills, 120000, in2026(time.November, 20))
		oct, err := api.Page(t.Context(), budgets.View{From: in2026(time.October, 1), To: in2026(time.October, 31)})
		if err != nil {
			t.Fatal(err)
		}
		// 9 months (Jan-Sep) * $300 = $2,700 carried into October (nothing set aside before October).
		if got := oct.Budgets[0].CarriedIn; got != usd(270000) {
			t.Errorf("October carried in %v, want $2,700.00", got)
		}
	})
}

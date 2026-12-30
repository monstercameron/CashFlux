// SPDX-License-Identifier: MIT

package randomtest

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
)

func stoppedBillHouse(t *testing.T, today time.Time, billDay time.Time, limitAmt, billAmt int64, rollover bool) (*kerneltest.Fixture, budgets.API, recurring.API) {
	t.Helper()
	f := kerneltest.New(t, func(cfg *kernel.Config) {
		cfg.Reactions = append(recurring.Reactions(), budgets.Reactions()...)
		cfg.Invariants = append(recurring.Invariants(), budgets.Invariants()...)
	})
	f.Clock.Set(today.Add(12 * time.Hour))
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "transport", Name: "Transport", Kind: domain.KindExpense},
		domain.Category{ID: "rent", Name: "Rent", Kind: domain.KindExpense},
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: usd(1000000)},
		domain.Account{ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
			LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: usd(-1000000)},
	)
	if billAmt > 0 {
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "rec-car", Label: "Car payment", Amount: usd(-billAmt), Cadence: domain.CadenceMonthly,
			NextDue: billDay.AddDate(0, 1, 0), AccountID: "chk", PaysAccountID: "loan", CategoryID: "transport",
		})
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "car-out", AccountID: "chk", TransferAccountID: "loan", TransferGroupID: "g-car", Date: billDay, Payee: "Auto Loan", Amount: usd(-billAmt)},
			domain.Transaction{ID: "car-in", AccountID: "loan", TransferAccountID: "chk", TransferGroupID: "g-car", Date: billDay, Payee: "Checking", Amount: usd(billAmt)},
		)
	}
	b := domain.Budget{
		ID: "transport", Name: "Transport", CategoryID: "transport", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
		Period: domain.PeriodMonthly, Limit: usd(limitAmt), EffectiveFrom: in2026(time.February, 1),
	}
	if rollover {
		b.Rollover = true
		b.RolloverStart = in2026(time.February, 1)
	}
	kerneltest.Seed(t, f, kernel.Budgets, b)
	return f, budgets.New(f.Kernel), recurring.New(f.Kernel)
}

var stopWays = []struct {
	name string
	stop func(t *testing.T, api recurring.API, id, label string) error
}{
	{"goes on", func(*testing.T, recurring.API, string, string) error { return nil }},
	{"cancelled", func(t *testing.T, api recurring.API, _, label string) error {
		_, err := api.Cancel(t.Context(), label)
		return err
	}},
	{"paused", func(t *testing.T, api recurring.API, id, _ string) error {
		_, err := api.Pause(t.Context(), id, true)
		return err
	}},
	{"removed", func(t *testing.T, api recurring.API, id, _ string) error {
		_, err := api.Remove(t.Context(), id)
		return err
	}},
}

// F0b: A bill of $1,000 paid on Mar 3 plus $100 spent on two other days is on track inside $1,500.
// Stopping the bill afterwards must not turn that paid bill into daily spending pace.
func TestABillThatStopsAfterItsPaymentIsNoPace(t *testing.T) {
	for _, tt := range stopWays {
		t.Run(tt.name, func(t *testing.T) {
			f, api, bills := stoppedBillHouse(t, in2026(time.March, 18), in2026(time.February, 10), 130000, 0, false)
			kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
				ID: "rent", Name: "Rent", CategoryID: "rent", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
				Period: domain.PeriodMonthly, Limit: usd(150000), EffectiveFrom: in2026(time.March, 1),
			})
			bill := domain.Recurring{
				ID: "bill-rent", Label: "Rent", Amount: usd(-100000), Cadence: domain.CadenceMonthly,
				NextDue: in2026(time.April, 3), AccountID: "chk", CategoryID: "rent",
			}
			kerneltest.Seed(t, f, kernel.Recurring, bill)
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "bill", AccountID: "chk", CategoryID: "rent", Date: in2026(time.March, 3), Payee: "Rent", Amount: usd(-100000)},
				domain.Transaction{ID: "a", AccountID: "chk", CategoryID: "rent", Date: in2026(time.March, 5), Payee: "Shop", Amount: usd(-5000)},
				domain.Transaction{ID: "b", AccountID: "chk", CategoryID: "rent", Date: in2026(time.March, 12), Payee: "Shop", Amount: usd(-5000)},
			)
			kerneltest.Seed(t, f, kernel.TxnLinks, domain.BillLink(bill.ID, in2026(time.March, 3), "bill", f.Clock.Now()))
			if err := tt.stop(t, bills, bill.ID, bill.Label); err != nil {
				t.Fatal(err)
			}
			got, err := api.Page(t.Context(), budgets.View{From: in2026(time.March, 1), To: in2026(time.March, 31)})
			if err != nil {
				t.Fatal(err)
			}
			row := budgetLine(t, got, "rent")
			if row.ProjectedOver.IsPositive() {
				t.Errorf("%s: heads over by %v", tt.name, row.ProjectedOver)
			}
		})
	}
}

// F0: A bill paid by transfer that stops afterwards stays in the months that are over.
func TestABillPaidByTransferThatStopsLeavesTheMonthsBefore(t *testing.T) {
	for _, tt := range stopWays {
		t.Run(tt.name, func(t *testing.T) {
			f, api, bills := stoppedBillHouse(t, in2026(time.March, 18), in2026(time.February, 10), 130000, 140000, false)
			beforePage, err := api.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28)})
			if err != nil {
				t.Fatal(err)
			}
			before := budgetLine(t, beforePage, "transport")
			if err := tt.stop(t, bills, "rec-car", "Car payment"); err != nil {
				t.Fatal(err)
			}
			afterPage, err := api.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28)})
			if err != nil {
				t.Fatal(err)
			}
			after := budgetLine(t, afterPage, "transport")
			yr, err := api.Year(t.Context(), 2026, "")
			if err != nil {
				t.Fatal(err)
			}
			if before.Gone() != after.Gone() || before.Standing != after.Standing || yr.Budgets[0].Months[1].Spent != before.Gone() {
				t.Errorf("%s: Feb before %v (%s), after %v (%s), year Feb %v",
					tt.name, before.Gone(), before.Standing, after.Gone(), after.Standing, yr.Budgets[0].Months[1].Spent)
			}
			_ = f
		})
	}
}

// F0: The same in a budget that carries over: March begins with what February left.
func TestABillPaidByTransferThatStopsLeavesWhatIsCarriedOver(t *testing.T) {
	stops := append(stopWays[:len(stopWays):len(stopWays)], struct {
		name string
		stop func(t *testing.T, api recurring.API, id, label string) error
	}{"loan archived", nil})
	for _, tt := range stops {
		t.Run(tt.name, func(t *testing.T) {
			f, api, bills := stoppedBillHouse(t, in2026(time.March, 18), in2026(time.February, 10), 150000, 140000, true)
			beforePage, err := api.Page(t.Context(), budgets.View{From: in2026(time.March, 1), To: in2026(time.March, 31)})
			if err != nil {
				t.Fatal(err)
			}
			before := budgetLine(t, beforePage, "transport")
			if tt.stop == nil {
				kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
					ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
					LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Archived: true,
				})
			} else if err := tt.stop(t, bills, "rec-car", "Car payment"); err != nil {
				t.Fatal(err)
			}
			afterPage, err := api.Page(t.Context(), budgets.View{From: in2026(time.March, 1), To: in2026(time.March, 31)})
			if err != nil {
				t.Fatal(err)
			}
			after := budgetLine(t, afterPage, "transport")
			if before.CarriedIn != after.CarriedIn {
				t.Errorf("%s: carried in %v, want %v", tt.name, after.CarriedIn, before.CarriedIn)
			}
		})
	}
}

// F0: Archiving a loan keeps its payment of this month.
func TestALoanThatIsArchivedKeepsThePaymentOfThisMonth(t *testing.T) {
	f, api, _ := stoppedBillHouse(t, in2026(time.March, 18), in2026(time.March, 10), 130000, 140000, false)
	beforePage, err := api.Page(t.Context(), budgets.View{From: in2026(time.March, 1), To: in2026(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	before := budgetLine(t, beforePage, "transport")
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Archived: true,
	})
	afterPage, err := api.Page(t.Context(), budgets.View{From: in2026(time.March, 1), To: in2026(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	after := budgetLine(t, afterPage, "transport")
	if before.Gone() != after.Gone() || before.Standing != after.Standing {
		t.Errorf("March before %v (%s), after %v (%s)", before.Gone(), before.Standing, after.Gone(), after.Standing)
	}
}

// F0: A budget without EffectiveFrom whose only bill was paid by transfer and stopped still lists
// its earlier months in Why.
func TestStoppedBillKeepsEarlierMonthsInWhy(t *testing.T) {
	f, api, bills := stoppedBillHouse(t, in2026(time.March, 18), in2026(time.February, 10), 130000, 140000, false)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "first", AccountID: "chk", CategoryID: "food", Date: in2026(time.February, 1), Payee: "Shop", Amount: usd(-100),
	})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID: "transport", Name: "Transport", CategoryID: "transport", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
		Period: domain.PeriodMonthly, Limit: usd(130000),
	})
	before, err := api.Why(t.Context(), "transport", in2026(time.March, 1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bills.Cancel(t.Context(), "Car payment"); err != nil {
		t.Fatal(err)
	}
	after, err := api.Why(t.Context(), "transport", in2026(time.March, 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Earlier) == 0 || len(after.Earlier) != len(before.Earlier) {
		t.Errorf("Why earlier months before=%d after=%d", len(before.Earlier), len(after.Earlier))
	}
}

func TestFlexKeepsCancelledFixedBillPaidThisMonth(t *testing.T) {
	f, api, bills := stoppedBillHouse(t, in2026(time.March, 18), in2026(time.March, 3), 130000, 140000, false)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "transport", Name: "Transport", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed})
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	if _, err := bills.Cancel(t.Context(), "Car payment"); err != nil {
		t.Fatal(err)
	}
	p, err := api.Page(t.Context(), budgets.View{From: in2026(time.March, 1), To: in2026(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if p.Pool == nil || len(p.Pool.Fixed) == 0 {
		t.Fatalf("missing flex fixed rows: %+v", p.Pool)
	}
	row := p.Pool.Fixed[0]
	if row.Expected != usd(140000) || row.Paid != usd(140000) || !row.Done {
		t.Errorf("Flex fixed after cancel: expected %v, paid %v, done %v; want $1400, $1400, true", row.Expected, row.Paid, row.Done)
	}
}

func TestSoftRemovedBillIsHiddenAndUndoable(t *testing.T) {
	f, api, bills := stoppedBillHouse(t, in2026(time.March, 18), in2026(time.February, 10), 130000, 140000, false)
	// Add an unused bill: Remove hard-deletes it.
	if _, err := bills.Add(t.Context(), recurring.Draft{
		ID: "unused", Name: "Unused", Amount: usd(-2000), Cadence: domain.CadenceMonthly,
		NextDue: in2026(time.April, 1), AccountID: "chk", CategoryID: "food",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := bills.Remove(t.Context(), "unused"); err != nil {
		t.Fatal(err)
	}
	for _, it := range kerneltest.All(t, f, kernel.Recurring) {
		if it.ID == "unused" {
			t.Error("unused bill should be hard-deleted")
		}
	}

	// Soft-remove the used car bill: Undo restores exact record, Redo hides it again.
	rec, err := bills.Remove(t.Context(), "rec-car")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bills.Form(t.Context(), "rec-car"); err == nil {
		t.Error("Form should refuse soft-removed bill")
	}
	page, err := bills.Page(t.Context(), recurring.View{})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range page.Items {
		if it.ID == "rec-car" {
			t.Error("soft-removed bill still listed on Bills page")
		}
	}
	// Adding a bill with the same name later creates a new bill.
	if _, err := bills.Add(t.Context(), recurring.Draft{
		ID: "rec-car-2", Name: "Car payment", Amount: usd(-50000), Cadence: domain.CadenceMonthly,
		NextDue: in2026(time.April, 10), AccountID: "chk", CategoryID: "transport",
	}); err != nil {
		t.Fatalf("add same name after remove: %v", err)
	}
	// Past February stays intact.
	feb, err := api.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28)})
	if err != nil {
		t.Fatal(err)
	}
	if got := budgetLine(t, feb, "transport").Gone(); got != usd(140000) {
		t.Errorf("Feb gone %v, want $1,400.00", got)
	}
	// Remove new unused bill and undo soft-remove.
	if _, err := bills.Remove(t.Context(), "rec-car-2"); err != nil {
		t.Fatal(err)
	}
	undone, err := f.Undo(t.Context(), rec)
	if err != nil {
		t.Fatal(err)
	}
	afterUndo := kerneltest.All(t, f, kernel.Recurring)
	if len(afterUndo) != 1 || !afterUndo[0].RemovedOn.IsZero() {
		t.Errorf("after Undo of Remove: %+v", afterUndo)
	}
	if _, err := f.Undo(t.Context(), undone); err != nil {
		t.Fatal(err)
	}
	afterRedo := kerneltest.All(t, f, kernel.Recurring)
	if len(afterRedo) != 1 || afterRedo[0].RemovedOn.IsZero() {
		t.Errorf("after Redo of Remove: %+v", afterRedo)
	}
}

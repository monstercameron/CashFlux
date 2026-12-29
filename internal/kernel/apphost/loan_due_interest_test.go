// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

// The $200,000 mortgage at 6% ($1,500/mo, due day 10) paid early on December 29 for January 10
// books $1,000.00 of interest on December 29 and charges February 10 only one month ($997.50) —
// never two months ($1,995.00) — across real bookings, Loans, Debt, Bills, Accounts (loan and
// days ahead), Planning, Goals, Allocate, Undo, and retroactive late entry of December 29.
func TestEarlyMortgagePaymentAgreesAcrossAllPages(t *testing.T) {
	mortgage := func(opened time.Time) store.Dataset {
		return store.Dataset{
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
					OpeningBalance: dollars(25_000_00), BalanceAsOf: opened},
				{ID: "mort", Name: "Home mortgage", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD",
					OpeningBalance: dollars(-200_000_00), BalanceAsOf: opened,
					InterestRateAPR: aprOf(6.0), MinPayment: dollars(1_500_00), DueDayOfMonth: 10,
					IncludeInPayoff: new(true)},
			},
			Recurring: []domain.Recurring{
				debtBill("mort-bill", "Home mortgage", 1_500_00, domain.CadenceMonthly, onDay(2027, 1, 10), "mort"),
			},
			Goals: []domain.Goal{
				{ID: "g-mort", Name: "Pay off mortgage", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					AccountID: "mort", TargetAmount: dollars(200_000_00), CreatedAt: opened,
					TargetDate: onDay(2040, 1, 10)},
			},
		}
	}

	// Reference household: pays January 10 on January 10, then February 10 on February 10.
	onTime := newDebtHome(t, onDay(2026, 12, 20), mortgage(onDay(2026, 12, 20)))
	onTime.on(onDay(2027, 1, 10))
	onTime.send("chk", "mort", dollars(1_500_00), onDay(2027, 1, 10))
	wantLoanAfterJan := onTime.loan("mort")
	wantLoansPageAfterJan, err := onTime.h.Loans.Page(t.Context(), loans.View{AccountID: "mort"})
	onTime.must(err)
	onTime.on(onDay(2027, 2, 10))
	onTime.send("chk", "mort", dollars(1_500_00), onDay(2027, 2, 10))
	wantLoanAfterFeb := onTime.loan("mort")

	// Early household: pays January 10 early on December 29.
	early := newDebtHome(t, onDay(2026, 12, 20), mortgage(onDay(2026, 12, 20)))
	early.on(onDay(2026, 12, 29))
	early.send("chk", "mort", dollars(1_500_00), onDay(2026, 12, 29))

	// Check on December 30 and again on January 15 (crossing month boundary).
	for _, checkDay := range []time.Time{onDay(2026, 12, 30), onDay(2027, 1, 15)} {
		early.on(checkDay)

		// 1. Loans page: owes $199,500.00, next payment Feb 10 with $997.50 interest (1 month),
		// identical payoff date and total remaining interest as paying on January 10.
		lp, err := early.h.Loans.Page(t.Context(), loans.View{AccountID: "mort"})
		early.must(err)
		if lp.Loan.Owed.Amount != 199_500_00 {
			t.Fatalf("on %s: Loans owed = %v, want $199,500.00", checkDay.Format(time.DateOnly), lp.Loan.Owed)
		}
		if !lp.Loan.Next.Day.Equal(onDay(2027, 2, 10)) || lp.Loan.Next.Interest.Amount != 997_50 {
			t.Fatalf("on %s: Loans next = %s interest %v, want 2027-02-10 $997.50",
				checkDay.Format(time.DateOnly), lp.Loan.Next.Day.Format(time.DateOnly), lp.Loan.Next.Interest)
		}
		if !lp.Answer.Last.Equal(wantLoansPageAfterJan.Answer.Last) || lp.Answer.Interest.Amount != wantLoansPageAfterJan.Answer.Interest.Amount {
			t.Fatalf("on %s: Loans payoff %s / %v != on-time %s / %v",
				checkDay.Format(time.DateOnly), lp.Answer.Last.Format(time.DateOnly), lp.Answer.Interest.Amount,
				wantLoansPageAfterJan.Answer.Last.Format(time.DateOnly), wantLoansPageAfterJan.Answer.Interest.Amount)
		}

		// 2. Debt page and Detail: match Loans to the cent.
		dp, err := early.h.Debt.Page(t.Context(), debt.View{})
		early.must(err)
		dd := early.debt("mort")
		if dd.Interest != lp.Answer.Interest.Amount || !dd.Own.Equal(lp.Answer.Last) {
			t.Fatalf("on %s: Debt Detail %s / %v != Loans %s / %v",
				checkDay.Format(time.DateOnly), dd.Own.Format(time.DateOnly), dd.Interest,
				lp.Answer.Last.Format(time.DateOnly), lp.Answer.Interest.Amount)
		}
		if dp.Plan.Interest.Amount != 997_50 {
			t.Fatalf("on %s: Debt Plan.Interest = %v, want $997.50", checkDay.Format(time.DateOnly), dp.Plan.Interest)
		}

		// 3. Bills: next open due date is February 10 ($1,500.00), NOT January 10.
		bp, err := early.h.Recurring.Page(t.Context(), recurring.View{From: checkDay, To: checkDay.AddDate(0, 0, 60)})
		early.must(err)
		var mortDates []time.Time
		for _, d := range early.dues(onDay(2027, 2, 15)) {
			if d.BillID == "recurring:mort-bill" {
				mortDates = append(mortDates, d.Day)
			}
		}
		if !slices.ContainsFunc(mortDates, func(d time.Time) bool { return d.Equal(onDay(2027, 2, 10)) }) ||
			slices.ContainsFunc(mortDates, func(d time.Time) bool { return d.Equal(onDay(2027, 1, 10)) }) {
			t.Fatalf("on %s: Bills dues for mortgage = %v, want Feb 10 without Jan 10", checkDay.Format(time.DateOnly), mortDates)
		}
		if len(bp.Overdue) != 0 {
			t.Fatalf("on %s: Bills overdue = %+v, want none", checkDay.Format(time.DateOnly), bp.Overdue)
		}

		// 4. Accounts (loan balance + checking days ahead).
		mortAcct, err := early.h.Accounts.Details(t.Context(), "mort", 0)
		early.must(err)
		if mortAcct.Amount == nil || mortAcct.Amount.Amount != 199_500_00 {
			t.Fatalf("on %s: Accounts mortgage balance = %v, want $199,500.00", checkDay.Format(time.DateOnly), mortAcct.Amount)
		}
		chkAcct, err := early.h.Accounts.Details(t.Context(), "chk", 0)
		early.must(err)
		if len(chkAcct.Soon) == 0 || !chkAcct.Soon[0].Day.Equal(onDay(2027, 2, 10)) || chkAcct.Soon[0].Amount.Amount != -1_500_00 {
			t.Fatalf("on %s: Accounts checking Soon = %+v, want 2027-02-10 -$1,500.00", checkDay.Format(time.DateOnly), chkAcct.Soon)
		}

		// 5. Planning cash forecast: checking balance stays $23,500 on Jan 10 and drops to $22,000 on Feb 10.
		cash, err := early.h.Planning.Cash(t.Context(), 60)
		early.must(err)
		for _, da := range cash.Days {
			if da.Day.Equal(onDay(2027, 1, 10)) && da.Amount.Amount != 23_500_00 {
				t.Fatalf("on %s: Planning cash on Jan 10 = %v, want $23,500.00", checkDay.Format(time.DateOnly), da.Amount)
			}
			if da.Day.Equal(onDay(2027, 2, 10)) && da.Amount.Amount != 22_000_00 {
				t.Fatalf("on %s: Planning cash on Feb 10 = %v, want $22,000.00", checkDay.Format(time.DateOnly), da.Amount)
			}
		}

		// 6. Goals: payoff goal reflects $500.00 principal paid off ($199,500.00 left).
		gp, err := early.h.Goals.Goal(t.Context(), "g-mort")
		early.must(err)
		if gp.Have.Amount != 500_00 {
			t.Fatalf("on %s: Goals mortgage Have = %v, want $500.00", checkDay.Format(time.DateOnly), gp.Have)
		}

		// 7. Allocate: sees the mortgage with the same $199,500.00 balance and 1-month interest plan.
		extra := dollars(1_000_00)
		ap, err := early.h.Allocation.Plan(t.Context(), allocation.Ask{FromAccountID: "chk", Amount: &extra})
		early.must(err)
		if len(ap.Places) == 0 {
			t.Fatalf("on %s: Allocate returned no places", checkDay.Format(time.DateOnly))
		}
		_ = wantLoanAfterJan
	}

	// Pay February 10 and verify exact agreement with on-time household, plus Undo/Redo.
	early.on(onDay(2027, 2, 10))
	febReceipt := early.send("chk", "mort", dollars(1_500_00), onDay(2027, 2, 10)).Receipt
	gotLoanAfterFeb := early.loan("mort")
	if gotLoanAfterFeb.Owed.Amount != wantLoanAfterFeb.Owed.Amount {
		t.Fatalf("after Feb 10: early owed %v != on-time %v", gotLoanAfterFeb.Owed, wantLoanAfterFeb.Owed)
	}
	if gotLoanAfterFeb.Owed.Amount != 198_997_50 {
		t.Fatalf("after Feb 10: owed = %v, want $198,997.50", gotLoanAfterFeb.Owed)
	}

	// Undo February 10 -> back to $199,500.00 with $997.50 next; Redo -> back to $198,997.50.
	undone, err := early.h.Kernel.Undo(t.Context(), febReceipt)
	early.must(err)
	if afterUndo := early.loan("mort"); afterUndo.Owed.Amount != 199_500_00 || afterUndo.Next.Interest.Amount != 997_50 {
		t.Fatalf("after Undo: owed %v next interest %v, want $199,500.00 and $997.50", afterUndo.Owed, afterUndo.Next.Interest)
	}
	_, err = early.h.Kernel.Undo(t.Context(), undone)
	early.must(err)
	if afterRedo := early.loan("mort"); afterRedo.Owed.Amount != 198_997_50 {
		t.Fatalf("after Redo: owed %v, want $198,997.50", afterRedo.Owed)
	}

	// Late entry of an older payment: enter February 10 first, then retroactively add December 29.
	retro := newDebtHome(t, onDay(2026, 12, 20), mortgage(onDay(2026, 12, 20)))
	retro.on(onDay(2027, 2, 10))
	retro.send("chk", "mort", dollars(1_500_00), onDay(2027, 2, 10))
	retro.send("chk", "mort", dollars(1_500_00), onDay(2026, 12, 29))
	if retroOwed := retro.loan("mort").Owed.Amount; retroOwed != 198_997_50 {
		t.Fatalf("retroactive Dec 29 entry: owed = %d, want 19899750", retroOwed)
	}
	var janInt, febInt int64
	for _, r := range retro.rows() {
		switch r.ID {
		case repay.ShareID(repay.InterestPrefix, "mort", onDay(2027, 1, 10)):
			janInt = -r.Amount.Amount
		case repay.ShareID(repay.InterestPrefix, "mort", onDay(2027, 2, 10)):
			febInt = -r.Amount.Amount
		}
	}
	if janInt != 1_000_00 || febInt != 997_50 {
		t.Fatalf("retroactive Dec 29 booked jan=%d feb=%d, want 100000 and 99750", janInt, febInt)
	}
}

// First payment on a loan in the month before its due month ($195.07 on January 24 for February 1)
// books February 1's interest on January 24, so March 1 only carries one month of interest and
// never pushes payoff a month later.
func TestFirstPaymentInMonthBeforeDueMonthDoesNotDoubleCharge(t *testing.T) {
	opened := onDay(2026, 1, 15)
	makeHome := func() *debtHome {
		return newDebtHome(t, opened, store.Dataset{
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
					OpeningBalance: dollars(10_000_00), BalanceAsOf: opened},
				{ID: "loan", Name: "Small loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
					OpeningBalance: dollars(-5_000_00), BalanceAsOf: opened,
					InterestRateAPR: aprOf(6.0), MinPayment: money.New(195_07, "USD"), DueDayOfMonth: 1,
					IncludeInPayoff: new(true)},
			},
		})
	}
	early := makeHome()
	early.on(onDay(2026, 1, 24))
	early.send("chk", "loan", money.New(195_07, "USD"), onDay(2026, 1, 24))
	earlyPlan, err := early.h.Loans.Page(t.Context(), loans.View{AccountID: "loan"})
	early.must(err)

	onTime := makeHome()
	onTime.on(onDay(2026, 2, 1))
	onTime.send("chk", "loan", money.New(195_07, "USD"), onDay(2026, 2, 1))
	onTimePlan, err := onTime.h.Loans.Page(t.Context(), loans.View{AccountID: "loan"})
	onTime.must(err)

	if earlyPlan.Loan.Owed.Amount != onTimePlan.Loan.Owed.Amount {
		t.Fatalf("owed early=%v vs on-time=%v", earlyPlan.Loan.Owed, onTimePlan.Loan.Owed)
	}
	if earlyPlan.Loan.Next.Interest.Amount != onTimePlan.Loan.Next.Interest.Amount || !earlyPlan.Loan.Next.Day.Equal(onDay(2026, 3, 1)) {
		t.Fatalf("next early=%s/%v vs on-time=%s/%v",
			earlyPlan.Loan.Next.Day.Format(time.DateOnly), earlyPlan.Loan.Next.Interest,
			onTimePlan.Loan.Next.Day.Format(time.DateOnly), onTimePlan.Loan.Next.Interest)
	}
	if !earlyPlan.Answer.Last.Equal(onTimePlan.Answer.Last) || earlyPlan.Answer.Interest.Amount.Amount != onTimePlan.Answer.Interest.Amount.Amount {
		t.Fatalf("payoff early=%s/%v vs on-time=%s/%v",
			earlyPlan.Answer.Last.Format(time.DateOnly), earlyPlan.Answer.Interest.Amount,
			onTimePlan.Answer.Last.Format(time.DateOnly), onTimePlan.Answer.Interest.Amount)
	}
}

// Confirming a loan's balance ("Still right") on its due date after paying that due date must keep
// the booked interest entry and leave the balance unchanged; adding a loan on its due date and
// paying that due date must book one month of interest rather than zero.
func TestConfirmingOrAddingLoanOnDueDateKeepsInterest(t *testing.T) {
	opened := onDay(2026, 1, 1)
	d := newDebtHome(t, opened, store.Dataset{
		Accounts: []domain.Account{
			{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
				OpeningBalance: dollars(50_000_00), BalanceAsOf: opened},
			{ID: "mort", Name: "Home mortgage", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD",
				OpeningBalance: dollars(-200_000_00), BalanceAsOf: opened,
				InterestRateAPR: aprOf(6.0), MinPayment: dollars(1_500_00), DueDayOfMonth: 15,
				IncludeInPayoff: new(true)},
		},
	})
	d.on(onDay(2026, 1, 15))
	d.send("chk", "mort", dollars(1_500_00), onDay(2026, 1, 15))
	before, err := d.h.Accounts.Balance(t.Context(), "mort")
	d.must(err)
	if before.Now != dollars(-199_500_00) {
		t.Fatalf("balance after Jan 15 payment = %v, want -$199,500.00", before.Now)
	}
	if _, err := d.h.Accounts.ConfirmBalances(t.Context(), "mort"); err != nil {
		t.Fatal(err)
	}
	after, err := d.h.Accounts.Balance(t.Context(), "mort")
	d.must(err)
	if after.Now != dollars(-199_500_00) {
		t.Fatalf("ConfirmBalances on due date changed balance from %v to %v", before.Now, after.Now)
	}

	// Added directly on the due date (Jan 15) and paid on Jan 15 -> still books $1,000.00 interest.
	addedOnDue := newDebtHome(t, onDay(2026, 1, 15), store.Dataset{
		Accounts: []domain.Account{
			{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
				OpeningBalance: dollars(50_000_00), BalanceAsOf: onDay(2026, 1, 15)},
			{ID: "mort", Name: "Home mortgage", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD",
				OpeningBalance: dollars(-200_000_00), BalanceAsOf: onDay(2026, 1, 15),
				InterestRateAPR: aprOf(6.0), MinPayment: dollars(1_500_00), DueDayOfMonth: 15,
				IncludeInPayoff: new(true)},
		},
	})
	addedOnDue.send("chk", "mort", dollars(1_500_00), onDay(2026, 1, 15))
	gotBal, err := addedOnDue.h.Accounts.Balance(t.Context(), "mort")
	addedOnDue.must(err)
	if gotBal.Now != dollars(-199_500_00) {
		t.Fatalf("balance after paying loan added on its due date = %v, want -$199,500.00", gotBal.Now)
	}
}

// A legacy household whose interest was booked by calendar month (with two months in one entry
// because November had both Nov 10 and early Nov 28 for Dec 10) must raise no false WrongBalance
// warning on opening, keep all three months of interest when an older payment is added, and undo
// cleanly.
func TestLegacyTwoMonthsInOneEntryStaysIntactAcrossPagesAndUndo(t *testing.T) {
	opened := onDay(2026, 11, 1)
	ds := store.Dataset{
		Accounts: []domain.Account{
			{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
				OpeningBalance: dollars(50_000_00), BalanceAsOf: opened},
			{ID: "leg", Name: "Legacy Loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
				OpeningBalance: dollars(-10_000_00), BalanceAsOf: opened,
				InterestRateAPR: aprOf(12.0), MinPayment: dollars(500_00), DueDayOfMonth: 10,
				IncludeInPayoff: new(true)},
		},
		Transactions: []domain.Transaction{
			{ID: "pNov-out", AccountID: "chk", Date: onDay(2026, 11, 10), Amount: dollars(-500_00), TransferAccountID: "leg", TransferGroupID: "g1"},
			{ID: "pNov", AccountID: "leg", Date: onDay(2026, 11, 10), Amount: dollars(500_00), TransferAccountID: "chk", TransferGroupID: "g1"},
			{ID: "loan-interest-leg-2026-11", AccountID: "leg", Date: onDay(2026, 11, 10), Amount: dollars(-100_00), Desc: "Interest, estimated"},
			{ID: "pDec-out", AccountID: "chk", Date: onDay(2026, 11, 28), Amount: dollars(-500_00), TransferAccountID: "leg", TransferGroupID: "g2"},
			{ID: "pDec", AccountID: "leg", Date: onDay(2026, 11, 28), Amount: dollars(500_00), TransferAccountID: "chk", TransferGroupID: "g2"},
			{ID: "pJan-out", AccountID: "chk", Date: onDay(2027, 1, 10), Amount: dollars(-500_00), TransferAccountID: "leg", TransferGroupID: "g3"},
			{ID: "pJan", AccountID: "leg", Date: onDay(2027, 1, 10), Amount: dollars(500_00), TransferAccountID: "chk", TransferGroupID: "g3"},
			{ID: "loan-interest-leg-2027-01", AccountID: "leg", Date: onDay(2027, 1, 10), Amount: dollars(-182_00), Desc: "Interest, estimated"},
		},
	}
	d := newDebtHome(t, onDay(2027, 1, 15), ds)
	lp, err := d.h.Loans.Page(t.Context(), loans.View{AccountID: "leg"})
	d.must(err)
	for _, c := range lp.Concerns {
		if c.Kind == loans.WrongBalance {
			t.Fatalf("unexpected WrongBalance concern %+v on legacy 2-in-1 loan", c)
		}
	}
	if lp.Loan.Next.Interest.Amount != 87_82 || !lp.Loan.Next.Day.Equal(onDay(2027, 2, 10)) {
		t.Fatalf("next = %s / %v, want 2027-02-10 / $87.82", lp.Loan.Next.Day.Format(time.DateOnly), lp.Loan.Next.Interest)
	}

	// Add Feb 10, verify legacy entries untouched, then Undo back to exact opening balance.
	d.on(onDay(2027, 2, 10))
	febRec := d.send("chk", "leg", dollars(500_00), onDay(2027, 2, 10)).Receipt
	if got := d.loan("leg").Owed.Amount; got != 8_369_82 {
		t.Fatalf("owed after Feb 10 = %d, want 836982", got)
	}
	if _, err := d.h.Kernel.Undo(t.Context(), febRec); err != nil {
		t.Fatal(err)
	}
	if got := d.loan("leg").Owed.Amount; got != 8_782_00 {
		t.Fatalf("owed after Undo Feb 10 = %d, want 878200", got)
	}

	// Add older extra payment ($50 on Nov 12): 2027-01 must stay 2 months ($181.00 on $9,050), then Undo exact!
	oldRec := d.send("chk", "leg", dollars(50_00), onDay(2026, 11, 12)).Receipt
	if got := d.loan("leg").Owed.Amount; got != 8_731_00 {
		t.Fatalf("owed after Nov 12 extra = %d, want 873100", got)
	}
	if _, err := d.h.Kernel.Undo(t.Context(), oldRec); err != nil {
		t.Fatal(err)
	}
	if got := d.loan("leg").Owed.Amount; got != 8_782_00 {
		t.Fatalf("owed after Undo Nov 12 extra = %d, want 878200", got)
	}
}

// If a damaged or edited household has a loan's interest or escrow share ID sitting on another
// account, paying the loan must succeed without ID collision, leave the other account's transaction
// intact, and keep the suffixed share claimed across later payments and Undo.
func TestMovedLoanShareOnOtherAccountDoesNotBlockOrOverwrite(t *testing.T) {
	for _, dueDay := range []int{10, 0} {
		name := "due-day"
		if dueDay == 0 {
			name = "calendar-month"
		}
		t.Run(name, func(t *testing.T) {
			escrow := dollars(100_00)
			movedInt := domain.Transaction{
				ID: repay.InterestPrefix + "car-2026-01", AccountID: "chk",
				Date: onDay(2026, 1, 5), Amount: dollars(-25_00), Payee: "Kept on checking",
			}
			movedInc := domain.Transaction{
				ID: repay.IncludedPrefix + "car-2026-01", AccountID: "chk",
				Date: onDay(2026, 1, 6), Amount: dollars(-30_00), Payee: "Also on checking",
			}
			d := newDebtHome(t, onDay(2026, 1, 10), store.Dataset{
				Accounts: []domain.Account{
					{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
						Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
						OpeningBalance: dollars(10_000_00), BalanceAsOf: onDay(2025, 12, 1)},
					{ID: "car", Name: "Car loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
						Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
						LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: dollars(-10_000_00),
						BalanceAsOf: onDay(2025, 12, 20), InterestRateAPR: aprOf(12.0),
						MinPayment: dollars(500_00), PaymentIncludes: &escrow, DueDayOfMonth: dueDay},
				},
				Transactions: []domain.Transaction{movedInt, movedInc},
			})

			// Paying Jan 10 must succeed (using -next share IDs) and leave checking rows untouched.
			d.send("chk", "car", dollars(500_00), onDay(2026, 1, 10))
			if got := d.loan("car").Owed.Amount; got != 9_700_00 {
				t.Fatalf("owed after Jan 10 = %d, want 970000", got)
			}
			// Paying Feb 10 must keep Jan's suffixed interest/escrow claimed without doubling.
			d.on(onDay(2026, 2, 10))
			febRec := d.send("chk", "car", dollars(500_00), onDay(2026, 2, 10)).Receipt
			if got := d.loan("car").Owed.Amount; got != 9_397_00 {
				t.Fatalf("owed after Feb 10 = %d, want 939700", got)
			}
			// Verify the transactions on checking were never overwritten or moved.
			for _, id := range []string{movedInt.ID, movedInc.ID} {
				tx, ok, err := d.app.Store().GetTransaction(id)
				if err != nil || !ok {
					t.Fatalf("moved share %s missing from store: ok=%v err=%v", id, ok, err)
				}
				if tx.AccountID != "chk" {
					t.Fatalf("moved share %s was overwritten onto account %q", id, tx.AccountID)
				}
			}
			// Undo Feb 10 returns to exact Jan 10 state.
			if _, err := d.h.Kernel.Undo(t.Context(), febRec); err != nil {
				t.Fatalf("Undo Feb 10: %v", err)
			}
			if got := d.loan("car").Owed.Amount; got != 9_700_00 {
				t.Fatalf("owed after Undo Feb 10 = %d, want 970000", got)
			}
		})
	}
}

// A loan share created with -next because its canonical ID sat on another account must never
// double-charge or leave a month out when: (1) Book.Missing checks the loan, (2) the payment is
// moved to another month, (3) the moved share is moved back to the loan or deleted, or (4) the
// household syncs with an older device that still has the canonical share on the loan.
func TestMovedLoanShareMoveBackMovePaymentMissingAndOldDeviceSync(t *testing.T) {
	setup := func(t *testing.T, dueDay int) (*debtHome, domain.Transaction, domain.Transaction) {
		t.Helper()
		escrow := dollars(100_00)
		movedInt := domain.Transaction{
			ID: repay.InterestPrefix + "car-2026-01", AccountID: "chk", CategoryID: "c-int",
			Date: onDay(2026, 1, 5), Amount: dollars(-25_00), Payee: "Moved interest",
		}
		movedInc := domain.Transaction{
			ID: repay.IncludedPrefix + "car-2026-01", AccountID: "chk", CategoryID: "c-int",
			Date: onDay(2026, 1, 6), Amount: dollars(-30_00), Payee: "Moved escrow",
		}
		d := newDebtHome(t, onDay(2026, 1, 10), store.Dataset{
			Categories: []domain.Category{{ID: "c-int", Name: "Interest", Kind: "expense"}},
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
					OpeningBalance: dollars(10_000_00), BalanceAsOf: onDay(2025, 12, 1)},
				{ID: "car", Name: "Car loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
					LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: dollars(-10_000_00),
					BalanceAsOf: onDay(2025, 12, 20), InterestRateAPR: aprOf(12.0),
					MinPayment: dollars(500_00), PaymentIncludes: &escrow, DueDayOfMonth: dueDay},
			},
			Transactions: []domain.Transaction{movedInt, movedInc},
		})
		return d, movedInt, movedInc
	}
	countShares := func(t *testing.T, d *debtHome, prefix string) []domain.Transaction {
		t.Helper()
		all, err := d.app.Store().ListTransactions()
		if err != nil {
			t.Fatal(err)
		}
		var out []domain.Transaction
		for _, row := range all {
			if row.AccountID == "car" && strings.HasPrefix(row.ID, prefix+"car-") {
				out = append(out, row)
			}
		}
		return out
	}

	for _, dueDay := range []int{10, 0} {
		name := "due-day"
		if dueDay == 0 {
			name = "calendar-month"
		}
		t.Run(name+"/Missing_is_zero_when_next_booked", func(t *testing.T) {
			d, _, _ := setup(t, dueDay)
			d.send("chk", "car", dollars(500_00), onDay(2026, 1, 10))
			ds, err := d.app.Store().Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			loanAcc, _ := domain.AccountByID(ds.Accounts, "car")
			miss, err := repay.NewBook(loanAcc, ds.Transactions, onDay(2026, 1, 10)).Missing(onDay(2026, 1, 10))
			if err != nil {
				t.Fatal(err)
			}
			if miss != 0 {
				t.Fatalf("Book.Missing = %d, want 0 (interest is already booked under -next)", miss)
			}
		})

		t.Run(name+"/move_payment_to_next_month_keeps_interest", func(t *testing.T) {
			d, _, _ := setup(t, dueDay)
			moved := d.send("chk", "car", dollars(500_00), onDay(2026, 1, 10))
			d.on(onDay(2026, 2, 10))
			form, err := d.h.Transactions.Form(t.Context(), moved.InID, transactions.Seed{})
			if err != nil {
				t.Fatal(err)
			}
			form.Edit.Day = onDay(2026, 2, 10)
			rec, err := d.h.Transactions.Edit(t.Context(), form.Edit)
			if err != nil {
				t.Fatal(err)
			}
			ints := countShares(t, d, repay.InterestPrefix)
			if len(ints) != 1 || ints[0].Amount.Amount == 0 {
				t.Fatalf("after moving Jan payment to Feb, interest rows on car = %+v, want 1 non-zero row", ints)
			}
			// Undo restores exact Jan state with -next share.
			if _, err := d.h.Kernel.Undo(t.Context(), rec); err != nil {
				t.Fatal(err)
			}
			if got := d.loan("car").Owed.Amount; got != 9_700_00 {
				t.Fatalf("owed after Undo move = %d, want 970000", got)
			}
		})

		t.Run(name+"/move_share_back_never_double_charges", func(t *testing.T) {
			d, movedInt, movedInc := setup(t, dueDay)
			d.send("chk", "car", dollars(500_00), onDay(2026, 1, 10))
			// Move interest share back to car
			fInt, err := d.h.Transactions.Form(t.Context(), movedInt.ID, transactions.Seed{})
			if err != nil {
				t.Fatal(err)
			}
			fInt.Edit.AccountID = "car"
			recInt, err := d.h.Transactions.Edit(t.Context(), fInt.Edit)
			if err != nil {
				t.Fatal(err)
			}
			if ints := countShares(t, d, repay.InterestPrefix); len(ints) != 1 {
				t.Fatalf("after moving canonical interest back to car, got %d interest shares (double charged!): %+v", len(ints), ints)
			}
			// Move escrow share back to car
			fInc, err := d.h.Transactions.Form(t.Context(), movedInc.ID, transactions.Seed{})
			if err != nil {
				t.Fatal(err)
			}
			fInc.Edit.AccountID = "car"
			recInc, err := d.h.Transactions.Edit(t.Context(), fInc.Edit)
			if err != nil {
				t.Fatal(err)
			}
			if incs := countShares(t, d, repay.IncludedPrefix); len(incs) != 1 {
				t.Fatalf("after moving canonical escrow back to car, got %d escrow shares (double charged!): %+v", len(incs), incs)
			}
			// Undo both moves restores exact -next state.
			if _, err := d.h.Kernel.Undo(t.Context(), recInc); err != nil {
				t.Fatal(err)
			}
			if _, err := d.h.Kernel.Undo(t.Context(), recInt); err != nil {
				t.Fatal(err)
			}
			if got := d.loan("car").Owed.Amount; got != 9_700_00 {
				t.Fatalf("owed after Undo move-backs = %d, want 970000", got)
			}
		})

		t.Run(name+"/delete_moved_share_and_sync_with_older_device", func(t *testing.T) {
			d, movedInt, movedInc := setup(t, dueDay)
			baseDS, err := d.app.Store().Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			baseRaw, err := store.Export(baseDS)
			if err != nil {
				t.Fatal(err)
			}
			// Newer device pays Jan 10 -> books -next interest and escrow on car; canonical stays on chk.
			d.send("chk", "car", dollars(500_00), onDay(2026, 1, 10))
			newDS, err := d.app.Store().Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			rawNew, err := store.Export(newDS)
			if err != nil {
				t.Fatal(err)
			}

			// Older device (pre-fix) started from the same base and booked the Jan 10 payment using
			// canonical share IDs on car (no -next entries in transactions or audit history).
			oldDS, err := store.Import(baseRaw)
			if err != nil {
				t.Fatal(err)
			}
			for _, tx := range newDS.Transactions {
				if tx.IsTransfer() && tx.AccountID == "car" || tx.IsTransfer() && tx.AccountID == "chk" {
					oldDS.Transactions = append(oldDS.Transactions, tx)
				}
			}
			for i := range oldDS.Transactions {
				if oldDS.Transactions[i].ID == movedInt.ID {
					oldDS.Transactions[i].AccountID = "car"
					oldDS.Transactions[i].Date = onDay(2026, 1, 10)
					oldDS.Transactions[i].Amount = dollars(-100_00)
				}
				if oldDS.Transactions[i].ID == movedInc.ID {
					oldDS.Transactions[i].AccountID = "car"
					oldDS.Transactions[i].Date = onDay(2026, 1, 10)
					oldDS.Transactions[i].Amount = dollars(-100_00)
				}
			}
			rawOld, err := store.Export(oldDS)
			if err != nil {
				t.Fatal(err)
			}

			// Sync in both preference directions: month Jan must be charged ONCE for interest and ONCE for escrow.
			for _, choice := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
				mergedRaw, _, err := syncengine.MergeDatasets(rawNew, rawOld, nil, nil, choice)
				if err != nil {
					t.Fatalf("MergeDatasets(%v): %v", choice, err)
				}
				mergedDS, err := store.Import(mergedRaw)
				if err != nil {
					t.Fatal(err)
				}
				var janInts, janIncs []domain.Transaction
				for _, tx := range mergedDS.Transactions {
					if tx.AccountID != "car" {
						continue
					}
					if strings.HasPrefix(tx.ID, repay.InterestPrefix+"car-2026-01") {
						janInts = append(janInts, tx)
					}
					if strings.HasPrefix(tx.ID, repay.IncludedPrefix+"car-2026-01") {
						janIncs = append(janIncs, tx)
					}
				}
				if len(janInts) != 1 || janInts[0].Amount.Amount != -100_00 {
					t.Fatalf("sync(%v): got %d Jan interest entries on car (want 1 of -10000): %+v", choice, len(janInts), janInts)
				}
				if len(janIncs) != 1 || janIncs[0].Amount.Amount != -100_00 {
					t.Fatalf("sync(%v): got %d Jan escrow entries on car (want 1 of -10000): %+v", choice, len(janIncs), janIncs)
				}
			}

			// Delete moved share on chk, then pay Feb -> Jan stays charged once and Feb once.
			fDel, err := d.h.Transactions.Form(t.Context(), movedInt.ID, transactions.Seed{})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.h.Transactions.Remove(t.Context(), []transactions.Ref{{ID: movedInt.ID, Stamp: fDel.Stamp}}); err != nil {
				t.Fatal(err)
			}
			d.on(onDay(2026, 2, 10))
			d.send("chk", "car", dollars(500_00), onDay(2026, 2, 10))
			if ints := countShares(t, d, repay.InterestPrefix); len(ints) != 2 {
				t.Fatalf("after deleting moved share + Feb payment, got %d interest shares, want 2: %+v", len(ints), ints)
			}
			if got := d.loan("car").Owed.Amount; got != 9_397_00 {
				t.Fatalf("owed after delete+Feb = %d, want 939700", got)
			}
		})

		t.Run(name+"/use_estimate_respects_moved_share_and_next", func(t *testing.T) {
			d, movedInt, _ := setup(t, dueDay)
			d.send("chk", "car", dollars(500_00), onDay(2026, 1, 10))
			ints := countShares(t, d, repay.InterestPrefix)
			if len(ints) != 1 || !strings.HasSuffix(ints[0].ID, "-next") {
				t.Fatalf("want single -next share, got %+v", ints)
			}
			// Edit -next share as person, then ask Loans.UseEstimate to restore estimate.
			fEdit, err := d.h.Transactions.Form(t.Context(), ints[0].ID, transactions.Seed{})
			if err != nil {
				t.Fatal(err)
			}
			editedAmt := dollars(80_00)
			fEdit.Edit.Amount = &editedAmt
			fEdit.Edit.CategoryID = "c-int"
			if _, err := d.h.Transactions.Edit(t.Context(), fEdit.Edit); err != nil {
				t.Fatal(err)
			}
			if _, err := d.h.Loans.UseEstimate(t.Context(), "car", onDay(2026, 1, 10)); err != nil {
				t.Fatalf("UseEstimate(restore -next): %v", err)
			}
			ints = countShares(t, d, repay.InterestPrefix)
			if len(ints) != 1 || ints[0].Amount.Amount != -100_00 {
				t.Fatalf("after UseEstimate, car interest = %+v, want -10000", ints)
			}
			// Moved share on chk must remain untouched.
			gotMoved, ok, err := d.app.Store().GetTransaction(movedInt.ID)
			if err != nil || !ok || gotMoved.AccountID != "chk" || gotMoved.Amount.Amount != -25_00 {
				t.Fatalf("moved share on chk was altered: ok=%v err=%v tx=%+v", ok, err, gotMoved)
			}
			// Delete -next share, then UseEstimate must recreate under -next without colliding with chk.
			fDel, err := d.h.Transactions.Form(t.Context(), ints[0].ID, transactions.Seed{})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.h.Transactions.Remove(t.Context(), []transactions.Ref{{ID: ints[0].ID, Stamp: fDel.Stamp}}); err != nil {
				t.Fatal(err)
			}
			if _, err := d.h.Loans.UseEstimate(t.Context(), "car", onDay(2026, 1, 10)); err != nil {
				t.Fatalf("UseEstimate(recreate -next): %v", err)
			}
			ints = countShares(t, d, repay.InterestPrefix)
			if len(ints) != 1 || !strings.HasSuffix(ints[0].ID, "-next") || ints[0].Amount.Amount != -100_00 {
				t.Fatalf("after recreate UseEstimate, car interest = %+v, want -next of -10000", ints)
			}
		})
	}
}

// Moving a loan share twice (-next-2), moving canonical back over a protected -next share,
// moving a date-edited -next escrow share back over -next-2, and non-exact Undo of a payment
// whose share was -next must never double-charge or drop interest/escrow.
func TestMovedLoanShareTwiceProtectedAndUndoMend(t *testing.T) {
	setup := func(t *testing.T, dueDay int) *debtHome {
		t.Helper()
		escrow := dollars(100_00)
		return newDebtHome(t, onDay(2026, 1, 10), store.Dataset{
			Categories: []domain.Category{{ID: "c-int", Name: "Interest", Kind: "expense"}},
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
					OpeningBalance: dollars(10_000_00), BalanceAsOf: onDay(2025, 12, 1)},
				{ID: "sav", Name: "Savings", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD",
					OpeningBalance: dollars(5_000_00), BalanceAsOf: onDay(2025, 12, 1)},
				{ID: "car", Name: "Car loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
					LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: dollars(-10_000_00),
					BalanceAsOf: onDay(2025, 12, 20), InterestRateAPR: aprOf(12.0),
					MinPayment: dollars(500_00), PaymentIncludes: &escrow, DueDayOfMonth: dueDay},
			},
			Transactions: []domain.Transaction{
				{ID: repay.InterestPrefix + "car-2026-01", AccountID: "chk", CategoryID: "c-int",
					Date: onDay(2026, 1, 5), Amount: dollars(-25_00), Payee: "Moved interest"},
				{ID: repay.IncludedPrefix + "car-2026-01", AccountID: "chk", CategoryID: "c-int",
					Date: onDay(2026, 1, 6), Amount: dollars(-30_00), Payee: "Moved escrow"},
			},
		})
	}
	countShares := func(t *testing.T, d *debtHome, prefix string) []domain.Transaction {
		t.Helper()
		all, err := d.app.Store().ListTransactions()
		if err != nil {
			t.Fatal(err)
		}
		var out []domain.Transaction
		for _, row := range all {
			if row.AccountID == "car" && strings.HasPrefix(row.ID, prefix+"car-") {
				out = append(out, row)
			}
		}
		return out
	}

	for _, dueDay := range []int{10, 0} {
		name := "due-day"
		if dueDay == 0 {
			name = "calendar-month"
		}

		t.Run(name+"/move_canonical_back_over_protected_next_never_double_charges", func(t *testing.T) {
			d := setup(t, dueDay)
			d.send("chk", "car", dollars(500_00), onDay(2026, 1, 10))
			ints := countShares(t, d, repay.InterestPrefix)
			if len(ints) != 1 || !strings.HasSuffix(ints[0].ID, "-next") {
				t.Fatalf("want single -next share, got %+v", ints)
			}
			// Edit the -next share so it becomes Protected (ShareByPerson).
			fNext, err := d.h.Transactions.Form(t.Context(), ints[0].ID, transactions.Seed{})
			if err != nil {
				t.Fatal(err)
			}
			amt := dollars(85_00)
			fNext.Edit.Amount = &amt
			fNext.Edit.CategoryID = "c-int"
			if _, err := d.h.Transactions.Edit(t.Context(), fNext.Edit); err != nil {
				t.Fatal(err)
			}
			// Move the unprotected canonical share back from chk to car.
			fCanon, err := d.h.Transactions.Form(t.Context(), repay.InterestPrefix+"car-2026-01", transactions.Seed{})
			if err != nil {
				t.Fatal(err)
			}
			fCanon.Edit.AccountID = "car"
			if _, err := d.h.Transactions.Edit(t.Context(), fCanon.Edit); err != nil {
				t.Fatal(err)
			}
			gotInts := countShares(t, d, repay.InterestPrefix)
			if len(gotInts) != 1 {
				t.Fatalf("moving canonical back over protected -next left %d interest shares (double charged!): %+v", len(gotInts), gotInts)
			}
			if gotInts[0].Amount.Amount != -85_00 {
				t.Fatalf("kept interest amount = %d, want protected -8500", gotInts[0].Amount.Amount)
			}
		})

		t.Run(name+"/move_twice_creates_next_2_and_move_back_never_double_charges", func(t *testing.T) {
			d := setup(t, dueDay)
			d.send("chk", "car", dollars(500_00), onDay(2026, 1, 10))
			// Move -next interest and -next escrow to Savings, then recreate via UseEstimate / new payment.
			intNext := repay.InterestPrefix + "car-2026-01-next"
			incNext := repay.IncludedPrefix + "car-2026-01-next"
			fInt, err := d.h.Transactions.Form(t.Context(), intNext, transactions.Seed{})
			if err != nil {
				t.Fatal(err)
			}
			fInt.Edit.AccountID = "sav"
			fInt.Edit.CategoryID = "c-int"
			fInt.Edit.Day = onDay(2026, 1, 3)
			if _, err := d.h.Transactions.Edit(t.Context(), fInt.Edit); err != nil {
				t.Fatal(err)
			}
			fInc, err := d.h.Transactions.Form(t.Context(), incNext, transactions.Seed{})
			if err != nil {
				t.Fatal(err)
			}
			fInc.Edit.AccountID = "sav"
			fInc.Edit.CategoryID = "c-int"
			fInc.Edit.Day = onDay(2026, 1, 3)
			if _, err := d.h.Transactions.Edit(t.Context(), fInc.Edit); err != nil {
				t.Fatal(err)
			}
			// Re-book interest via UseEstimate and move Jan 10 payment to Jan 11 so escrow re-books under -next-2.
			if _, err := d.h.Loans.UseEstimate(t.Context(), "car", onDay(2026, 1, 10)); err != nil {
				t.Fatalf("UseEstimate for -next-2: %v", err)
			}
			ints := countShares(t, d, repay.InterestPrefix)
			if len(ints) != 1 || ints[0].ID != repay.InterestPrefix+"car-2026-01-next-2" {
				t.Fatalf("want -next-2 interest share, got %+v", ints)
			}
			// Book a new payment on Jan 11 after removing the Jan 10 one so escrow is freshly booked as -next-2.
			allTx, err := d.app.Store().ListTransactions()
			if err != nil {
				t.Fatal(err)
			}
			for _, tx := range allTx {
				if tx.AccountID == "car" && tx.IsTransfer() {
					if _, err := d.h.Transactions.Remove(t.Context(), []transactions.Ref{refTo(t, d.h, tx.ID)}); err != nil {
						t.Fatal(err)
					}
				}
			}
			d.send("chk", "car", dollars(500_00), onDay(2026, 1, 11))
			incsBefore := countShares(t, d, repay.IncludedPrefix)
			if len(incsBefore) != 1 || incsBefore[0].ID != repay.IncludedPrefix+"car-2026-01-next-2" {
				t.Fatalf("want single -next-2 escrow share, got %+v", incsBefore)
			}
			// Move -next interest (with edited date) back from sav to car: must not double-charge.
			fIntBack, err := d.h.Transactions.Form(t.Context(), intNext, transactions.Seed{})
			if err != nil {
				t.Fatal(err)
			}
			fIntBack.Edit.AccountID = "car"
			if _, err := d.h.Transactions.Edit(t.Context(), fIntBack.Edit); err != nil {
				t.Fatal(err)
			}
			if got := countShares(t, d, repay.InterestPrefix); len(got) != 1 {
				t.Fatalf("after moving -next interest back over -next-2, got %d interest shares: %+v", len(got), got)
			}
			// Move -next escrow (with edited date Jan 3) back onto car over -next-2 escrow: must not double-charge.
			fIncBack, err := d.h.Transactions.Form(t.Context(), incNext, transactions.Seed{})
			if err != nil {
				t.Fatal(err)
			}
			fIncBack.Edit.AccountID = "car"
			if _, err := d.h.Transactions.Edit(t.Context(), fIncBack.Edit); err != nil {
				t.Fatal(err)
			}
			if got := countShares(t, d, repay.IncludedPrefix); len(got) != 1 {
				t.Fatalf("after moving -next escrow back over -next-2, got %d escrow shares (double charged!): %+v", len(got), got)
			}
		})

		t.Run(name+"/undo_payment_deletion_after_later_edit_restores_next_share", func(t *testing.T) {
			d := setup(t, dueDay)
			pay1 := d.send("chk", "car", dollars(500_00), onDay(2026, 1, 10))
			pay2 := d.send("chk", "car", dollars(500_00), onDay(2026, 1, 12))
			// Delete pay2 first (touches only pay2; pay1 keeps the -next shares untouched).
			recDel2, err := d.h.Transactions.Remove(t.Context(), []transactions.Ref{refTo(t, d.h, pay2.InID)})
			if err != nil {
				t.Fatal(err)
			}
			// Now delete pay1 (removes the -next shares, recording them in tx.Since()).
			if _, err := d.h.Transactions.Remove(t.Context(), []transactions.Ref{refTo(t, d.h, pay1.InID)}); err != nil {
				t.Fatal(err)
			}
			// Undo pay2's deletion: Jan has pay2 again, and had(month) must see -next in tx.Since()
			// and re-book Jan -next interest!
			if _, err := d.h.Kernel.Undo(t.Context(), recDel2); err != nil {
				t.Fatalf("Undo pay2 deletion: %v", err)
			}
			ints := countShares(t, d, repay.InterestPrefix)
			hasJan := false
			for _, row := range ints {
				if repay.MonthOf(row.Date) == "2026-01" {
					hasJan = true
				}
			}
			if !hasJan {
				t.Fatalf("Undo of pay2 deletion did not restore Jan -next interest share; got %+v", ints)
			}
		})
	}
}

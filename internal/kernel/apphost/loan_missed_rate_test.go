// SPDX-License-Identifier: MIT

package apphost

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
)

// familyLoan is a loan that is paid on the 15th, on which $9,000.00 were owed after the payment of 15 February. Its yearly
// rate was before until a day, and is after since then.
func familyLoan(t *testing.T, before, after float64, since time.Time, change func(*domain.Account), txns ...domain.Transaction) (*Host, *time.Time) {
	t.Helper()
	now := utcOn(2026, 2, 15).Add(12 * time.Hour)
	home := domain.Account{ID: "home", Name: "Family loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability,
		Type: domain.TypeLoan, Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: money.New(-9000_00, "USD"), BalanceAsOf: now,
		MinPayment: money.New(400_00, "USD"), DueDayOfMonth: 15, InterestRateAPR: domain.APR(after),
		RateHistory: []domain.RateChange{{APR: before}, {From: since, APR: after}}, IncludeInPayoff: new(true)}
	if change != nil {
		change(&home)
	}
	h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{home, {ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(50_000_00, "USD")}}, txns, nil)
	return h, &now
}

// The interest of a month in which nothing was paid was worked out at the rate of the day on which somebody paid again: a loan
// at 0 % until March and 6 % from April was charged $90.00 on 15 April for the two months, and not $45.00.
func TestAMissedMonthCostsTheRateOfItsOwnDueDate(t *testing.T) {
	for _, c := range []struct {
		name          string
		before, after float64
		since, pays   time.Time
		interest      int64
	}{
		// $9,000.00 at 6 % is $45.00 a month.
		{"free until March", 0, 6, utcOn(2026, 4, 1), utcOn(2026, 4, 15), 45_00},
		{"free since April", 6, 0, utcOn(2026, 4, 1), utcOn(2026, 4, 15), 45_00},
		{"a higher rate", 6, 9, utcOn(2026, 4, 1), utcOn(2026, 4, 15), 45_00 + 67_50},
		{"two missed months", 6, 9, utcOn(2026, 4, 1), utcOn(2026, 5, 15), 45_00 + 2*67_50},
		// The due date of March says which rate March has, and the day of the payment which one April has.
		{"since the due date", 6, 9, utcOn(2026, 3, 15), utcOn(2026, 4, 15), 2 * 67_50},
		{"since the day after it", 6, 9, utcOn(2026, 3, 16), utcOn(2026, 4, 15), 45_00 + 67_50},
		// $9,000.00 at 7 % and 8 % is $52.50 and $60.00; at 7.77 % and 8.33 % it is 58.275 and 62.475, rounded once.
		{"rounded once", 7.77, 8.33, utcOn(2026, 4, 1), utcOn(2026, 4, 15), 120_75},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, now := familyLoan(t, c.before, c.after, c.since, nil)
			*now = c.pays.Add(12 * time.Hour)
			next := payWhatIsShown(t, h, now)
			if next.Interest.Amount != c.interest {
				t.Errorf("%v of interest, want %d", next.Interest, c.interest)
			}
		})
	}
}

// Undo takes the payment back with that interest, and Redo books the same again.
func TestUndoAndRedoOfAPaymentAfterAMissedMonth(t *testing.T) {
	h, now := familyLoan(t, 0, 6, utcOn(2026, 4, 1), nil)
	*now = utcOn(2026, 4, 15).Add(12 * time.Hour)
	before := transactionsOf(t, h)
	paid, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: "april", FromAccountID: "checking", ToAccountID: "home", Amount: money.New(400_00, "USD"), Day: utcOn(2026, 4, 15)})
	if err != nil {
		t.Fatal(err)
	}
	after := transactionsOf(t, h)
	undone, err := h.Kernel.Undo(t.Context(), paid.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if got := transactionsOf(t, h); !reflect.DeepEqual(got, before) {
		t.Errorf("undone to %+v, was %+v", got, before)
	}
	if _, err := h.Kernel.Undo(t.Context(), undone); err != nil {
		t.Fatal(err)
	}
	if got := transactionsOf(t, h); !reflect.DeepEqual(got, after) {
		t.Errorf("redone to %+v, was %+v", got, after)
	}
}

// Where the lender charged the missed month, only the month of the payment is left, whatever its rate.
func TestAMissedMonthThatTheLenderChargedIsLeftOut(t *testing.T) {
	h, now := familyLoan(t, 6, 12, utcOn(2026, 4, 1), nil, domain.Transaction{ID: "bank", AccountID: "home", Date: utcOn(2026, 3, 31), Desc: "Interest charged", Amount: money.New(-30_00, "USD")})
	*now = utcOn(2026, 4, 15).Add(12 * time.Hour)
	// $45.00 at the rate of March. At that of April it would be $90.00, and $30.00 would not look like the charge of March.
	if next := payWhatIsShown(t, h, now); next.Interest.Amount != 90_30 { // 1 % of $9,030.00
		t.Errorf("%v of interest", next.Interest)
	}
}

// Every due date costs the rate that counts on that due date: an unpaid March 15 paid late on April 14
// costs March 15's 6% ($45.00), while an early payment on April 14 for April 15 (once March 15 is paid)
// costs April 15's 9%, not April 14's 6%.
func TestAPaymentBeforeTheNewRateHasTheDueDatesRate(t *testing.T) {
	h, now := familyLoan(t, 6, 9, utcOn(2026, 4, 15), nil)
	*now = utcOn(2026, 4, 14).Add(12 * time.Hour)
	payHome(t, h, utcOn(2026, 4, 14), money.New(400_00, "USD"))
	if interest, _ := bookedShares(t, h); interest != 45_00 {
		t.Errorf("late March 15 payment on April 14: %d of interest, want 4500", interest)
	}
	h2, now2 := familyLoan(t, 6, 9, utcOn(2026, 4, 15), nil)
	*now2 = utcOn(2026, 3, 15).Add(12 * time.Hour)
	payHome(t, h2, utcOn(2026, 3, 15), money.New(400_00, "USD"))
	// Owed after March 15: $9,000 + $45 - $400 = $8,645.00 -> April 15 at 9% is $64.84 (not 6% = $43.23).
	*now2 = utcOn(2026, 4, 14).Add(12 * time.Hour)
	payHome(t, h2, utcOn(2026, 4, 14), money.New(400_00, "USD"))
	if interest, _ := bookedShares(t, h2); interest != 45_00+64_84 {
		t.Errorf("early April 15 payment on April 14: %d of interest, want %d", interest, 45_00+64_84)
	}
}

// A new rate changes only what was charged since its day, also for a payment that covers months before it.
func TestANewRateLeavesTheMissedMonthsBeforeIt(t *testing.T) {
	h, now := familyLoan(t, 0, 0, utcOn(2026, 1, 1), nil)
	*now = utcOn(2026, 4, 15).Add(12 * time.Hour)
	payHome(t, h, utcOn(2026, 4, 15), money.New(400_00, "USD"))
	if interest, _ := bookedShares(t, h); interest != 0 {
		t.Fatalf("%d of interest at 0 %%", interest)
	}
	form, err := h.Loans.Form(t.Context(), "home")
	if err != nil {
		t.Fatal(err)
	}
	rate, edit := mustPercent(t, 6), form.Edit
	edit.Rate, edit.RateKind, edit.RateFrom = &rate, loans.RateChanged, utcOn(2026, 4, 1)
	if _, err := h.Loans.SetTerms(t.Context(), edit); err != nil {
		t.Fatal(err)
	}
	if interest, _ := bookedShares(t, h); interest != 45_00 {
		t.Errorf("%d of interest since April", interest)
	}
}

// A payment that is worked out from the term pays the loan off in it, also when its first month has another rate than
// the missed one.
func TestAWorkedOutPaymentCountsTheRatesOfMissedMonths(t *testing.T) {
	h, now := familyLoan(t, 0, 6, utcOn(2026, 4, 1), func(a *domain.Account) {
		a.MinPayment, a.OriginationDate, a.TermMonths = money.Money{}, utcOn(2026, 2, 15), 26
	})
	*now = utcOn(2026, 4, 10).Add(12 * time.Hour)
	page := loanPage(t, h)
	// $9,000.00 with one month at 0.5 % and 24 payments from April on: 9000 × 0.005 / (1 − 1.005⁻²⁴) = 398.885… .
	if got := page.Loan.Payment.Amount; got != 398_89 {
		t.Errorf("%d a month", got)
	}
	detail, err := h.Debt.Detail(t.Context(), "home", debt.View{})
	if err != nil {
		t.Fatal(err)
	}
	if !detail.Own.Equal(page.Answer.Last) || detail.Interest != page.Answer.Interest.Amount {
		t.Errorf("Debt says %s and %v, Loans %s and %v", detail.Own, detail.Interest, page.Answer.Last, page.Answer.Interest)
	}
}

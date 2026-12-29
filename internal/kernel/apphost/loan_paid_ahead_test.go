// SPDX-License-Identifier: MIT

package apphost

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// carLoanDueOnThird is a loan of $16,200 at 7.4% that asks for $700 on the 3rd, and an account to pay from.
func carLoanDueOnThird(t *testing.T, now *time.Time, rows ...domain.Transaction) *Host {
	t.Helper()
	apr := 7.4
	h, _, _ := openLoanApp(t, func() time.Time { return *now }, []domain.Account{
		{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(20_000_00, "USD")},
		{ID: "home", Name: "Car loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLoan,
			Currency: "USD", OpeningBalance: money.New(-16_200_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(700_00, "USD"), DueDayOfMonth: 3},
	}, rows, nil)
	return h
}

func payCarLoan(t *testing.T, h *Host, id string, day time.Time) {
	t.Helper()
	if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{
		ID: id, FromAccountID: "checking", ToAccountID: "home", Amount: money.New(700_00, "USD"), Day: day,
	}); err != nil {
		t.Fatal(err)
	}
}

// interestOf is the booked interest of a month, as a positive amount.
func interestOf(t *testing.T, h *Host, day time.Time) int64 {
	t.Helper()
	for _, row := range transactionsOf(t, h) {
		if row.ID == repay.ShareID(repay.InterestPrefix, "home", day) {
			return max(row.Amount.Amount, -row.Amount.Amount)
		}
	}
	return 0
}

// The payment of April 3 made early on March 30 books April 3's interest ($96.20), so May 3 carries only
// May 3's one month of interest ($92.48) on Loans, Debt, and when booked — identical to paying on April 3.
func TestAPaymentAtTheEndOfTheMonthBeforeOwesItsMonth(t *testing.T) {
	now := utcOn(2026, 3, 3).Add(12 * time.Hour)
	h := carLoanDueOnThird(t, &now)
	payCarLoan(t, h, "mar", utcOn(2026, 3, 3))
	now = utcOn(2026, 3, 30).Add(12 * time.Hour)
	payCarLoan(t, h, "apr", utcOn(2026, 3, 30))
	if got := interestOf(t, h, utcOn(2026, 4, 3)); got != 96_20 {
		t.Fatalf("April 3 interest booked on March 30 = %d, want 9620", got)
	}

	shown, total := int64(0), int64(0)
	for _, day := range []time.Time{utcOn(2026, 3, 30), utcOn(2026, 4, 2), utcOn(2026, 4, 3), utcOn(2026, 4, 4), utcOn(2026, 4, 20), utcOn(2026, 5, 2), utcOn(2026, 5, 3)} {
		now = day.Add(12 * time.Hour)
		page := loanPage(t, h)
		next := page.Loan.Next
		if !next.Day.Equal(utcOn(2026, 5, 3)) || next.Interest.Amount != 92_48 {
			t.Errorf("on %s: %v of interest with the payment of %s, want $92.48 (one month) with May 3", day.Format(time.DateOnly), next.Interest, next.Day.Format(time.DateOnly))
		}
		if shown != 0 && (next.Interest.Amount != shown || page.Answer.Interest.Amount.Amount != total) {
			t.Errorf("on %s: %v next and %v to go, before that %d and %d", day.Format(time.DateOnly), next.Interest, page.Answer.Interest.Amount, shown, total)
		}
		shown, total = next.Interest.Amount, page.Answer.Interest.Amount.Amount
		detail, err := h.Debt.Detail(t.Context(), "home", debt.View{})
		if err != nil {
			t.Fatal(err)
		}
		if detail.Interest.Amount != total {
			t.Errorf("on %s: %v of interest to go on Debt and %d on Loans", day.Format(time.DateOnly), detail.Interest, total)
		}
	}
	payCarLoan(t, h, "may", utcOn(2026, 5, 3))
	if got := interestOf(t, h, now); got != shown {
		t.Errorf("%d of interest was booked in May, and %d was shown", got, shown)
	}
}

// Without a payment ahead one month is owed, also when the due date of April is past: it is open, so it comes next. Once that
// of May is due as well, nothing was paid in April, and the payment is charged for both.
func TestAPaymentInItsOwnMonthOwesOneMonth(t *testing.T) {
	now := utcOn(2026, 3, 3).Add(12 * time.Hour)
	h := carLoanDueOnThird(t, &now)
	payCarLoan(t, h, "mar", utcOn(2026, 3, 3))
	shown := int64(0)
	for _, c := range []struct {
		day    time.Time
		months int64
	}{{utcOn(2026, 3, 4), 1}, {utcOn(2026, 4, 2), 1}, {utcOn(2026, 4, 10), 1}, {utcOn(2026, 5, 3), 2}} {
		now = c.day.Add(12 * time.Hour)
		if shown = loanPage(t, h).Loan.Next.Interest.Amount; shown < c.months*95_00 || shown > c.months*97_00 {
			t.Errorf("on %s: %d of interest with the next payment, want %d months", c.day.Format(time.DateOnly), shown, c.months)
		}
	}
	payCarLoan(t, h, "may", utcOn(2026, 5, 3))
	if got := interestOf(t, h, now); got != shown {
		t.Errorf("%d of interest was booked in May, and %d was shown", got, shown)
	}
}

// A month for which the lender's own charge is on record was charged again with the next payment, when nothing
// was paid in it.
func TestTheChargeOfTheLenderIsNotOwedAgain(t *testing.T) {
	now := utcOn(2026, 3, 3).Add(12 * time.Hour)
	h := carLoanDueOnThird(t, &now, domain.Transaction{ID: "bank", AccountID: "home", Date: utcOn(2026, 4, 5), Desc: "Interest charged", Amount: money.New(-91_88, "USD")})
	payCarLoan(t, h, "mar", utcOn(2026, 3, 3))
	now = utcOn(2026, 3, 30).Add(12 * time.Hour)
	payCarLoan(t, h, "apr", utcOn(2026, 3, 30))
	now = utcOn(2026, 5, 3).Add(12 * time.Hour)
	shown := loanPage(t, h).Loan.Next.Interest.Amount
	payCarLoan(t, h, "may", utcOn(2026, 5, 3))
	if got := interestOf(t, h, now); got != shown || got > 93_00 || got < 92_00 {
		t.Errorf("%d of interest was booked in May after the charge of April, and %d was shown", got, shown)
	}
}

// With April and May both dealt with, the next payment is June's. Loans had named May's.
func TestTheNextPaymentIsTheFirstOneThatIsOpen(t *testing.T) {
	now := utcOn(2026, 3, 3).Add(12 * time.Hour)
	h := carLoanDueOnThird(t, &now)
	payCarLoan(t, h, "mar", utcOn(2026, 3, 3))
	now = utcOn(2026, 3, 30).Add(12 * time.Hour)
	for _, due := range []time.Time{utcOn(2026, 4, 3), utcOn(2026, 5, 3)} {
		if _, err := h.Recurring.MarkPaid(t.Context(), "home", due); err != nil {
			t.Fatal(err)
		}
	}
	next := loanPage(t, h).Loan.Next
	if !next.Day.Equal(utcOn(2026, 6, 3)) || next.Interest.Amount < 280_00 || next.Interest.Amount > 295_00 {
		t.Errorf("the next payment is on %s with %v of interest, want June 3 with that of three months", next.Day.Format(time.DateOnly), next.Interest)
	}
}

// End-to-end check of S/accounts-7/for-numbers.md: a mortgage with taxes and insurance paid on
// Dec 29 for Jan 15 and again on Jan 15 books neither interest nor taxes a second time on Jan 15,
// and Move money preview matches what Accounts.Transfer books.
func TestMortgagePaidEarlyThenOnDueDateBooksTaxesOnce(t *testing.T) {
	dec29 := utcOn(2026, 12, 29)
	jan15 := utcOn(2027, 1, 15)
	now := dec29.Add(12 * time.Hour)
	apr := 6.0
	escrow := money.New(200_00, "USD")
	h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{
		{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(20_000_00, "USD")},
		{ID: "home", Name: "Home Mortgage", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeMortgage,
			Currency: "USD", OpeningBalance: money.New(-200_000_00, "USD"), BalanceAsOf: dec29,
			InterestRateAPR: &apr, MinPayment: money.New(1_400_00, "USD"), PaymentIncludes: &escrow, DueDayOfMonth: 15},
	}, nil, nil)

	p1 := accounts.Transfer{ID: "p1", FromAccountID: "checking", ToAccountID: "home", Amount: money.New(1_400_00, "USD"), Day: dec29}
	prev1, err := h.Accounts.PreviewTransfer(t.Context(), p1)
	if err != nil {
		t.Fatal(err)
	}
	if prev1.To.Interest != money.New(1_000_00, "USD") || prev1.To.Included != money.New(200_00, "USD") || prev1.To.After != money.New(-199_800_00, "USD") {
		t.Fatalf("Dec 29 preview = int %v inc %v after %v; want $1,000, $200, -$199,800", prev1.To.Interest, prev1.To.Included, prev1.To.After)
	}
	if _, err := h.Accounts.Transfer(t.Context(), p1); err != nil {
		t.Fatal(err)
	}

	p2 := accounts.Transfer{ID: "p2", FromAccountID: "checking", ToAccountID: "home", Amount: money.New(1_400_00, "USD"), Day: jan15}
	prev2, err := h.Accounts.PreviewTransfer(t.Context(), p2)
	if err != nil {
		t.Fatal(err)
	}
	if !prev2.To.Interest.IsZero() || !prev2.To.Included.IsZero() || prev2.To.After != money.New(-198_400_00, "USD") {
		t.Fatalf("Jan 15 preview = int %v inc %v after %v; want $0, $0, -$198,400", prev2.To.Interest, prev2.To.Included, prev2.To.After)
	}
	if _, err := h.Accounts.Transfer(t.Context(), p2); err != nil {
		t.Fatal(err)
	}
	var intCount, taxCount int
	for _, row := range transactionsOf(t, h) {
		if row.AccountID != "home" {
			continue
		}
		if strings.HasPrefix(row.ID, repay.InterestPrefix) {
			intCount++
		}
		if strings.HasPrefix(row.ID, repay.IncludedPrefix) {
			taxCount++
		}
	}
	if intCount != 1 || taxCount != 1 {
		t.Fatalf("after Dec 29 + Jan 15: %d interest and %d taxes entries, want 1 and 1", intCount, taxCount)
	}
	now = jan15.Add(12 * time.Hour)
	if got := loanPage(t, h).Loan.Owed; got == nil || *got != money.New(198_400_00, "USD") {
		t.Fatalf("Loans owed on Jan 15 = %v, want $198,400", got)
	}
}

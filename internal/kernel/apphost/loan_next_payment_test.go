// SPDX-License-Identifier: MIT

package apphost

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// bookedShares is the interest, and the taxes and insurance, that are booked on the loan "home".
func bookedShares(t *testing.T, h *Host) (interest, taxes int64) {
	t.Helper()
	for _, row := range transactionsOf(t, h) {
		switch {
		case strings.HasPrefix(row.ID, repay.InterestPrefix+"home-"):
			interest -= row.Amount.Amount
		case strings.HasPrefix(row.ID, repay.IncludedPrefix+"home-"):
			taxes -= row.Amount.Amount
		}
	}
	return interest, taxes
}

// payWhatIsShown pays what Loans and Debt show for the next payment on "home" on its day, and holds what is booked
// against what they said. It returns what was shown.
func payWhatIsShown(t *testing.T, h *Host, now *time.Time) loans.Month {
	t.Helper()
	page := loanPage(t, h)
	next := page.Loan.Next
	if next == nil {
		t.Fatalf("no next payment: %+v", page.Loan)
	}
	total := next.Payment.Amount + next.Includes.Amount
	if next.Interest.Amount+next.Principal.Amount+next.Includes.Amount != total {
		t.Errorf("%v of interest, %v of taxes and %v off the loan are not %d", next.Interest, next.Includes, next.Principal, total)
	}
	detail, err := h.Debt.Detail(t.Context(), "home", debt.View{})
	if err != nil {
		t.Fatal(err)
	}
	if got := detail.Next; got.Amount.Amount+got.Includes.Amount != total || !got.Day.Equal(next.Day) {
		t.Errorf("Debt says %v and %v for taxes by %s, Loans %d by %s", got.Amount, got.Includes, got.Day.Format(time.DateOnly), total, next.Day.Format(time.DateOnly))
	}
	if page.Loan.State == loans.Ends && detail.Interest != page.Answer.Interest.Amount {
		t.Errorf("%v of interest to go on Debt and %v on Loans", detail.Interest, page.Answer.Interest.Amount)
	}
	if next.Day.After(*now) {
		*now = next.Day.Add(12 * time.Hour)
	}
	interest, taxes := bookedShares(t, h)
	if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: "shown", FromAccountID: "checking", ToAccountID: "home", Amount: money.New(total, "USD"), Day: now.Truncate(24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	interestAfter, taxesAfter := bookedShares(t, h)
	if got := interestAfter - interest; got != next.Interest.Amount {
		t.Errorf("%d of interest was booked on %s, and %v was shown", got, next.Day.Format(time.DateOnly), next.Interest)
	}
	if got := taxesAfter - taxes; got != next.Includes.Amount {
		t.Errorf("%d for taxes and insurance was booked on %s, and %v was shown", got, next.Day.Format(time.DateOnly), next.Includes)
	}
	if got := loanPage(t, h).Loan.Owed.Amount; got != next.Left.Amount {
		t.Errorf("%d is owed after the payment, and %v was shown", got, next.Left)
	}
	return *next
}

// Loans had $184.33 for two months of which $183.76 were booked, a whole payment when a part of it was there, and
// Debt took off $300.00 for taxes that nobody had booked (fault 10 of the check of round 7).
func TestTheNextPaymentIsWhatIsLeftAndWhatIsBooked(t *testing.T) {
	type pay struct {
		id     string
		day    time.Time
		amount int64
	}
	for name, c := range map[string]struct {
		paid            []pay
		today           time.Time
		change          func(account *domain.Account)
		total, includes int64 // of the next payment, or -1 for any
		day             time.Time
	}{
		"nothing paid":                {nil, utcOn(2026, 3, 10), nil, 1_500_00, 200_00, utcOn(2026, 3, 15)},
		"a part without taxes":        {[]pay{{"a", utcOn(2026, 3, 9), 600_00}}, utcOn(2026, 3, 10), nil, 900_00, 200_00, utcOn(2026, 3, 15)},
		"only taxes are left":         {[]pay{{"a", utcOn(2026, 3, 9), 1_400_00}}, utcOn(2026, 3, 10), nil, 100_00, 200_00, utcOn(2026, 3, 15)},
		"a cent is left":              {[]pay{{"a", utcOn(2026, 3, 9), 1_499_99}}, utcOn(2026, 3, 10), nil, 1, 200_00, utcOn(2026, 3, 15)},
		"paid in time":                {[]pay{{"a", utcOn(2026, 3, 9), 1_500_00}}, utcOn(2026, 3, 10), nil, 1_500_00, 200_00, utcOn(2026, 4, 15)},
		"paid a month before":         {[]pay{{"a", utcOn(2026, 2, 15), 1_500_00}, {"b", utcOn(2026, 2, 27), 1_500_00}}, utcOn(2026, 2, 28), nil, 1_500_00, 200_00, utcOn(2026, 4, 15)},
		"two months before":           {[]pay{{"a", utcOn(2026, 1, 15), 1_500_00}}, utcOn(2026, 3, 1), nil, 1_500_00, 200_00, utcOn(2026, 2, 15)}, // February is open
		"something extra":             {[]pay{{"a", utcOn(2026, 3, 2), 1_500_00}, {"b", utcOn(2026, 3, 9), 200_00}}, utcOn(2026, 3, 10), nil, 1_300_00, 200_00, utcOn(2026, 4, 15)},
		"extra after the day":         {[]pay{{"a", utcOn(2026, 3, 2), 1_500_00}, {"b", utcOn(2026, 3, 25), 200_00}}, utcOn(2026, 3, 26), nil, 1_300_00, 200_00, utcOn(2026, 4, 15)},
		"a part in the month before":  {[]pay{{"a", utcOn(2026, 2, 27), 700_00}}, utcOn(2026, 3, 10), nil, 800_00, 200_00, utcOn(2026, 3, 15)},
		"the last one":                {[]pay{{"a", utcOn(2026, 2, 15), 1_500_00}}, utcOn(2026, 3, 10), func(a *domain.Account) { a.OpeningBalance.Amount = -1_800_00 }, -1, 200_00, utcOn(2026, 3, 15)},
		"the rest is the last one":    {[]pay{{"a", utcOn(2026, 3, 9), 600_00}}, utcOn(2026, 3, 10), func(a *domain.Account) { a.OpeningBalance.Amount = -900_00 }, -1, 200_00, utcOn(2026, 3, 15)},
		"worked out from the term":    {[]pay{{"a", utcOn(2026, 2, 27), 700_00}}, utcOn(2026, 3, 10), workedOut, -1, 200_00, utcOn(2026, 4, 15)}, // nobody said how much, so any payment does
		"worked out, two months":      {[]pay{{"a", utcOn(2026, 1, 15), 700_00}}, utcOn(2026, 3, 10), workedOut, -1, 200_00, utcOn(2026, 3, 15)},
		"the payment is no help":      {nil, utcOn(2026, 3, 10), func(a *domain.Account) { a.OpeningBalance.Amount = -500_000_00 }, 1_500_00, 200_00, utcOn(2026, 3, 15)},
		"the payment is no help, two": {[]pay{{"a", utcOn(2026, 1, 9), 1_500_00}}, utcOn(2026, 3, 10), func(a *domain.Account) { a.OpeningBalance.Amount = -500_000_00 }, 1_500_00, 200_00, utcOn(2026, 2, 15)},
	} {
		t.Run(name, func(t *testing.T) {
			now := utcOn(2026, 1, 1).Add(12 * time.Hour)
			h := mortgageWithTaxes(t, &now, 15)
			if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				account, err := kernel.Require(tx, kernel.Accounts, "home")
				if err != nil {
					return err
				}
				yes := true
				account.IncludeInPayoff = &yes
				if c.change != nil {
					c.change(&account)
				}
				return kernel.Put(tx, kernel.Accounts, account)
			}}); err != nil {
				t.Fatal(err)
			}
			for _, p := range c.paid {
				now = p.day.Add(12 * time.Hour)
				payPart(t, h, p.id, p.day, p.amount)
			}
			now = c.today.Add(12 * time.Hour)
			next := payWhatIsShown(t, h, &now)
			if total := next.Payment.Amount + next.Includes.Amount; c.total >= 0 && total != c.total || next.Includes.Amount != c.includes || !next.Day.Equal(c.day) {
				t.Errorf("the next payment is %d with %v for taxes on %s, want %d with %d on %s", total, next.Includes, next.Day.Format(time.DateOnly), c.total, c.includes, c.day.Format(time.DateOnly))
			}
		})
	}
}

// workedOut leaves the payment to the 60 months from January 15 on.
func workedOut(a *domain.Account) {
	a.MinPayment.Amount, a.OriginationDate, a.TermMonths = 0, utcOn(2026, 1, 15), 60
}

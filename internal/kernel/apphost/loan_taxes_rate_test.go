// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A loan with $50.00 for taxes in each payment of $400.00 gets a higher rate in April, and its payments are missed, late or in
// parts. It comes out the same whether the rate was entered in time or after the payments, on Loans, Debt and in the books.
func TestLatePaymentsWithTaxesAndANewRate(t *testing.T) {
	type payment struct {
		month  time.Month
		day    int
		amount int64
		owed   int64 // after it
	}
	const whole = 400_00
	for name, payments := range map[string][]payment{
		// $9,000.00 costs $45.00 at 6 % and $67.50 at 9 %; $8,762.50 costs 65.71875.
		"March is missed": {{4, 15, whole, 9000_00 + 45_00 + 67_50 + 50_00 - whole}, {5, 15, whole, 8762_50 + 65_72 + 50_00 - whole}},
		// $8,695.00 costs 65.2125.
		"March is late": {{3, 30, whole, 9000_00 + 45_00 + 50_00 - whole}, {4, 15, whole, 8695_00 + 65_21 + 50_00 - whole}},
		// 3 April pays March 15 (6% = $45.00 + $50 taxes -> $8,695.00), then 15 April pays April 15 (9% = $65.21 + $50 taxes).
		"March is paid in April": {{4, 3, whole, 9000_00 + 45_00 + 50_00 - whole}, {4, 15, whole, 8695_00 + 65_21 + 50_00 - whole}},
		// 3 April ($150) is late for March 15 (6% = $45.00); 14 April ($250) completes March 15 ($50 taxes, $0 extra interest).
		"April in two parts": {{4, 3, 150_00, 9000_00 + 45_00 - 150_00}, {4, 14, 250_00, 8895_00 + 50_00 - 250_00}},
	} {
		for _, late := range []bool{false, true} {
			t.Run(name+map[bool]string{false: "", true: ", the rate is entered later"}[late], func(t *testing.T) {
				rate := 9.0
				if late {
					rate = 6
				}
				h, now := familyLoan(t, 6, rate, utcOn(2026, 4, 1), func(a *domain.Account) {
					a.PaymentIncludes = new(money.New(50_00, "USD"))
				})
				for _, p := range payments {
					*now = utcOn(2026, p.month, p.day).Add(12 * time.Hour)
					payHome(t, h, utcOn(2026, p.month, p.day), money.New(p.amount, "USD"))
					if owed := loanPage(t, h).Loan.Owed.Amount; !late && owed != p.owed {
						t.Errorf("%d owed after %d/%d, want %d", owed, p.month, p.day, p.owed)
					}
				}
				last := payments[len(payments)-1]
				if late {
					form, err := h.Loans.Form(t.Context(), "home")
					if err != nil {
						t.Fatal(err)
					}
					edit := form.Edit
					edit.Rate, edit.RateKind, edit.RateFrom = new(mustPercent(t, 9)), loans.RateChanged, utcOn(2026, 4, 1)
					if _, err := h.Loans.SetTerms(t.Context(), edit); err != nil {
						t.Fatal(err)
					}
				}
				page := loanPage(t, h)
				if page.Loan.Owed.Amount != last.owed {
					t.Errorf("%v owed in the end, want %d", page.Loan.Owed, last.owed)
				}
				detail, err := h.Debt.Detail(t.Context(), "home", debt.View{})
				if err != nil {
					t.Fatal(err)
				}
				if !detail.Own.Equal(page.Answer.Last) || detail.Interest != page.Answer.Interest.Amount {
					t.Errorf("Debt says %s and %v, Loans %s and %v", detail.Own, detail.Interest, page.Answer.Last, page.Answer.Interest)
				}
				payWhatIsShown(t, h, now)
			})
		}
	}
}

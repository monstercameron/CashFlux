// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// It is 18 March. The home budget allows $2,000, $200 is spent, and the rent of $1,500 is entered for the 28th.
// Until then it is still to be paid: with $100 to set aside for the insurance, $200 are free and not $1,700. The
// insurance of $1,200 is paid from what was set aside and entered for the 30th. It hides nothing of what was
// spent before that.
func TestABillThatIsPaidLaterIsStillToBePaid(t *testing.T) {
	f, api := small(t, limit("home", 200000))
	paid := func(id string, day int, amount int64) domain.Transaction {
		out := spend(id, "home", date(time.March, day), amount)
		out.Desc, out.Payee = id, id
		return out
	}
	rent, insurance := due("home", date(time.March, 28), 150000), due("home", date(time.March, 30), 120000)
	rent.ID, rent.Label = "rent", "rent"
	insurance.ID, insurance.Label, insurance.Cadence, insurance.SmoothIntoBudgets = "insurance", "insurance", domain.CadenceYearly, true
	kerneltest.Seed(t, f, kernel.Recurring, rent, insurance)
	kerneltest.Seed(t, f, kernel.Transactions, paid("shop", 5, 20000), paid("rent", 28, 150000), paid("insurance", 30, 120000))
	billsPaid(t, f)
	for _, tt := range []struct {
		today              int
		spent, bills, free int64
	}{{18, 20000, 160000, 20000}, {28, 170000, 10000, 20000}, {30, 170000, 10000, 20000}} {
		f.Clock.Set(date(time.March, tt.today).Add(12 * time.Hour))
		got := page(t, api, monthView(time.March, ""))
		row := line(t, got, "home")
		if row.Spent != usd(tt.spent) || row.BillsDue.Amount != usd(tt.bills) || row.Free != usd(tt.free) {
			t.Errorf("on the %dth: spent %v, still to pay %v, free %v, want %v, %v, %v", tt.today, row.Spent, row.BillsDue.Amount, row.Free, usd(tt.spent), usd(tt.bills), usd(tt.free))
		}
		if w := got.Whole; w.Spent.Amount != row.Spent || w.Bills.Amount != row.BillsDue.Amount {
			t.Errorf("on the %dth all budgets say %v and %v", tt.today, w.Spent.Amount, w.Bills.Amount)
		}
	}
}

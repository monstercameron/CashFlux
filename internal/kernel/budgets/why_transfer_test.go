// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

type transferBillSeed struct {
	id, label string
	amount    int64
}

func seedTransferOverHousehold(t *testing.T, day time.Time, limitAmt, spendAmt int64, bills []transferBillSeed) (*kerneltest.Fixture, budgets.API) {
	t.Helper()
	b := limit("transport", limitAmt)
	b.EffectiveFrom = date(time.January, 1)
	f, api := small(t, b)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OwnerID: budgets.Shared,
	})
	if spendAmt > 0 {
		kerneltest.Seed(t, f, kernel.Transactions, spend("exp-1", "transport", day, spendAmt))
	}
	for _, bill := range bills {
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: bill.id, Label: bill.label, Amount: usd(-bill.amount),
			Cadence: domain.CadenceMonthly, NextDue: day, AccountID: "checking",
			CategoryID: "transport", Autopost: true,
		})
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{
				ID: "tx-out-" + bill.id, AccountID: "checking", TransferAccountID: "loan",
				Date: day, Desc: bill.label, Amount: usd(-bill.amount), Source: domain.TxnSourceRecurring,
			},
			domain.Transaction{
				ID: "tx-in-" + bill.id, AccountID: "loan", TransferAccountID: "checking",
				Date: day, Desc: bill.label, Amount: usd(bill.amount), Source: domain.TxnSourceRecurring,
			},
		)
	}
	billsPaid(t, f)
	return f, api
}

func TestWhyExplainsBudgetOverByTransferPaidBills(t *testing.T) {
	for _, tc := range []struct {
		name      string
		now       time.Time
		day       time.Time
		spend     int64
		bills     []transferBillSeed
		wantNames []string
	}{
		{
			name:      "early in month, only transfer-paid bill ($1,300 limit, $0 spent, $1,400 transfer)",
			now:       date(time.March, 3),
			day:       date(time.March, 2),
			bills:     []transferBillSeed{{"rec-car", "Car payment", 140000}},
			wantNames: []string{"Car payment"},
		},
		{
			name:      "mid month, only transfer-paid bill",
			now:       date(time.March, 18),
			day:       date(time.March, 10),
			bills:     []transferBillSeed{{"rec-car", "Car payment", 140000}},
			wantNames: []string{"Car payment"},
		},
		{
			name:      "ended month, only transfer-paid bill",
			now:       date(time.March, 18),
			day:       date(time.February, 10),
			bills:     []transferBillSeed{{"rec-car", "Car payment", 140000}},
			wantNames: []string{"Car payment"},
		},
		{
			name:      "multiple transfer-paid bills sorted largest first",
			now:       date(time.March, 18),
			day:       date(time.March, 10),
			bills:     []transferBillSeed{{"rec-stu", "Student loan", 60000}, {"rec-car", "Car payment", 80000}},
			wantNames: []string{"Car payment", "Student loan"},
		},
		{
			name:      "mixed expenses and transfer-paid bill ($300 spent + $1,100 transfer)",
			now:       date(time.March, 18),
			day:       date(time.March, 10),
			spend:     30000,
			bills:     []transferBillSeed{{"rec-car", "Car payment", 110000}},
			wantNames: []string{"Car payment"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, api := seedTransferOverHousehold(t, tc.day, 130000, tc.spend, tc.bills)
			f.Clock.Set(tc.now)
			why, err := api.Why(t.Context(), "transport", tc.day)
			if err != nil {
				t.Fatalf("Why: %v", err)
			}
			if why.Reason != budgets.BillsPaidByTransfer || why.By != usd(10000) {
				t.Fatalf("Why = (reason=%q, by=%v), want (%q, $100.00)", why.Reason, why.By, budgets.BillsPaidByTransfer)
			}
			if len(why.TransferBills) != len(tc.wantNames) {
				t.Fatalf("TransferBills = %+v, want %v", why.TransferBills, tc.wantNames)
			}
			for i, name := range tc.wantNames {
				if why.TransferBills[i].Name != name {
					t.Errorf("TransferBills[%d].Name = %q, want %q", i, why.TransferBills[i].Name, name)
				}
			}
		})
	}
}

// TestStateAndPercentCountBillsPaidByTransfer keeps the bar of a budget in step with what the page
// says beside it: over by $5.14 is never drawn at 15 percent.
func TestStateAndPercentCountBillsPaidByTransfer(t *testing.T) {
	for _, tc := range []struct {
		name     string
		limit    int64
		state    budgets.State
		standing budgets.Standing
		percent  int
	}{
		{"over", 130000, budgets.Over, budgets.OverLimit, 100},
		{"nearly used", 150000, budgets.Near, budgets.NearlyUsed, 87},
		{"in order", 300000, budgets.OnTrack, budgets.Fine, 43},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, api := seedTransferOverHousehold(t, date(time.March, 18), tc.limit, 20514, []transferBillSeed{{"rec-car", "Car payment", 110000}})
			f.Clock.Set(date(time.March, 31))
			page, err := api.Page(t.Context(), budgets.View{})
			if err != nil {
				t.Fatal(err)
			}
			line := page.Budgets[0]
			if line.State != tc.state || line.Standing != tc.standing || line.Percent != tc.percent {
				t.Errorf("%s %s %d%%, want %s %s %d%%", line.State, line.Standing, line.Percent, tc.state, tc.standing, tc.percent)
			}
			if line.Spent != usd(20514) || line.PaidByTransfer != usd(110000) {
				t.Errorf("spent %v and paid by transfer %v must stay apart", line.Spent, line.PaidByTransfer)
			}
		})
	}
}

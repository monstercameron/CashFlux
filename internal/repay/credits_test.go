// SPDX-License-Identifier: MIT

package repay

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// boughtRef is the previous implementation before cheap guards moved ahead of payee(row).
func boughtRef(account domain.Account, rows []domain.Transaction) purchases {
	out := purchases{}
	convention := reconcile.ConventionFor(account)
	for _, row := range rows {
		from := payee(row)
		if from == "" || row.AccountID != account.ID || row.IsTransfer() || corrects(row) {
			continue
		}
		if in := reconcile.Stated(row.Amount.Amount, convention); in < 0 {
			out[from] = append(out[from], move{day: dateutil.CalendarDayUTC(row.Date), in: in})
		}
	}
	return out
}

func TestBoughtMatchesReference(t *testing.T) {
	rows := []domain.Transaction{
		{ID: "p1", AccountID: "visa", Date: day(2026, 1, 5), Payee: "AMZN Mktp US*2K4RT0", Amount: money.New(-120_00, "USD")},
		{ID: "p2", AccountID: "visa", Date: day(2026, 1, 6), Payee: "", Desc: "STARBUCKS #1234", Amount: money.New(-6_50, "USD")},
		{ID: "p3", AccountID: "visa", Date: day(2026, 1, 7), Payee: "   ", Desc: "   ", Amount: money.New(-15_00, "USD")},
		{ID: "p4", AccountID: "visa", Date: day(2026, 1, 8), Payee: "AMAZON PRIME*9X", Amount: money.New(40_00, "USD")},
		{ID: "p5", AccountID: "checking", Date: day(2026, 1, 9), Payee: "SHELL OIL #4471", Amount: money.New(-50_00, "USD")},
		{ID: "p6", AccountID: "visa", TransferAccountID: "checking", Date: day(2026, 1, 10), Payee: "Payment", Amount: money.New(200_00, "USD")},
		{ID: "p7", AccountID: "visa", TransferAccountID: "checking", Date: day(2026, 1, 11), Payee: "Cash Advance", Amount: money.New(-100_00, "USD")},
		{ID: reconcile.AdjustmentPrefix + "1", AccountID: "visa", Date: day(2026, 1, 12), Payee: "Adjustment", Amount: money.New(-5_00, "USD")},
		{ID: "p8", AccountID: "visa", BalanceCheckpointAt: day(2026, 1, 13), Date: day(2026, 1, 13), Payee: "Checkpoint", Amount: money.New(-5_00, "USD")},
		{ID: "p9", AccountID: "visa", Date: day(2026, 1, 14), Payee: "DD DOORDASH WINGSTOP 855-431-0459", Amount: money.New(-28_00, "USD")},
	}
	for name, acc := range map[string]domain.Account{
		"negative owed": {ID: "visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed},
		"positive owed": {ID: "visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", LiabilitySign: domain.LiabilityPositiveOwed},
	} {
		t.Run(name, func(t *testing.T) {
			got := bought(acc, rows)
			want := boughtRef(acc, rows)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("bought() = %#v, want %#v", got, want)
			}
		})
	}
}

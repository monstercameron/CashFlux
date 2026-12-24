// SPDX-License-Identifier: MIT

package cashflow

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func refPaymentsBetween(transactions []domain.Transaction, accounts []domain.Account, start, end time.Time) []domain.Transaction {
	var loans map[string]bool
	for _, account := range accounts {
		if account.Type == domain.TypeLoan {
			if loans == nil {
				loans = map[string]bool{}
			}
			loans[account.ID] = true
		}
	}
	var out []domain.Transaction
	for i := range transactions {
		date := transactions[i].Date
		if date.Before(start) || !date.Before(end) {
			continue
		}
		txn := transactions[i]
		if loans[txn.AccountID] {
			continue
		}
		if loans[txn.TransferAccountID] && txn.Amount.IsNegative() {
			txn.TransferAccountID = ""
		}
		out = append(out, txn)
	}
	return out
}

func TestPaymentsBetweenParity(t *testing.T) {
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }
	accounts := []domain.Account{
		{ID: "chk", Type: domain.TypeChecking},
		{ID: "loan", Type: domain.TypeLoan},
		{ID: "card", Type: domain.TypeCreditCard},
	}
	txns := []domain.Transaction{
		{ID: "old", AccountID: "chk", Date: d(2026, 1, 31), Amount: money.New(-1000, "USD")},
		{ID: "spend", AccountID: "chk", Date: d(2026, 2, 1), Amount: money.New(-500, "USD")},
		{ID: "loan-own", AccountID: "loan", Date: d(2026, 2, 2), Amount: money.New(-200, "USD")},
		{ID: "loan-pay", AccountID: "chk", TransferAccountID: "loan", Date: d(2026, 2, 3), Amount: money.New(-3000, "USD")},
		{ID: "loan-draw", AccountID: "chk", TransferAccountID: "loan", Date: d(2026, 2, 3), Amount: money.New(1000, "USD")},
		{ID: "card-pay", AccountID: "chk", TransferAccountID: "card", Date: d(2026, 2, 4), Amount: money.New(-800, "USD")},
		{ID: "end-excl", AccountID: "chk", Date: d(2026, 3, 1), Amount: money.New(-900, "USD")},
		{ID: "damaged", AccountID: "chk", Date: time.Time{}, Amount: money.Money{}},
	}
	for _, r := range [][2]time.Time{
		{d(2026, 2, 1), d(2026, 3, 1)},
		{d(2020, 1, 1), d(2020, 2, 1)},
		{d(2026, 2, 1), d(2026, 2, 1)},
	} {
		got := paymentsBetween(txns, accounts, r[0], r[1])
		want := refPaymentsBetween(txns, accounts, r[0], r[1])
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("range %v..%v differ:\ngot:  %v\nwant: %v", r[0], r[1], got, want)
		}
	}
}

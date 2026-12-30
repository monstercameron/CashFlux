// SPDX-License-Identifier: MIT

package repay

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

func refNewPayments(account domain.Account, rows []domain.Transaction, refunds map[string]bool, stated int64, known bool, today time.Time, settled func(due time.Time) (bool, error)) (*Payments, error) {
	p := &Payments{account: account, today: today, known: known, settled: settled}
	if known {
		var err error
		if p.owed, err = money.Neg(stated); err != nil {
			return nil, err
		}
	}
	convention, buys := reconcile.ConventionFor(account), bought(account, rows)
	for _, row := range rows {
		m := move{id: row.ID, day: time.Date(row.Date.Year(), row.Date.Month(), row.Date.Day(), 0, 0, 0, 0, time.UTC)}
		if m.day.After(p.today) {
			continue
		}
		switch {
		case row.AccountID == account.ID:
			m.in = reconcile.Stated(row.Amount.Amount, convention)
			switch {
			case m.in <= 0 || corrects(row):
			case row.IsTransfer():
				m.pay = m.in
			case !refunds[row.ID] && !buys.refunds(row, m):
				m.unsure = &Credit{ID: row.ID, Day: m.day, Amount: m.in, Name: name(row)}
			}
		case row.BillAccountID == account.ID:
			m.pay = row.Amount.Abs().Amount
		default:
			continue
		}
		p.moves = append(p.moves, m)
		if !m.day.IsZero() && !dateutil.Mistyped(m.day) && (p.first.IsZero() || m.day.Before(p.first)) {
			p.first = m.day
		}
	}
	return p, nil
}

func TestNewPaymentsParityLazyBought(t *testing.T) {
	today := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	card := domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", DueDayOfMonth: 15}
	rows := []domain.Transaction{
		{ID: "buy1", AccountID: "card", Date: today.AddDate(0, 0, -20), Payee: "Shop A", Amount: money.New(-5000, "USD")},
		{ID: "ref-auto", AccountID: "card", Date: today.AddDate(0, 0, -10), Payee: "Shop A", Amount: money.New(2000, "USD")},
		{ID: "ref-link", AccountID: "card", Date: today.AddDate(0, 0, -10), Payee: "Shop B", Amount: money.New(1500, "USD")},
		{ID: "unsure", AccountID: "card", Date: today.AddDate(0, 0, -5), Payee: "Unknown", Amount: money.New(3000, "USD")},
		{ID: "xfer", AccountID: "card", TransferAccountID: "chk", Date: today.AddDate(0, 0, -5), Amount: money.New(10000, "USD")},
		{ID: "bill", AccountID: "chk", BillAccountID: "card", Date: today.AddDate(0, 0, -5), Amount: money.New(-2500, "USD")},
		{ID: "split", AccountID: "card", Date: today.AddDate(0, 0, -3), Payee: "Mart", Amount: money.New(-4000, "USD"), Splits: []domain.CategorySplit{{CategoryID: "a", Amount: money.New(-2000, "USD")}, {CategoryID: "b", Amount: money.New(-2000, "USD")}}},
		{ID: "adj", AccountID: reconcile.AdjustmentPrefix + "1", Date: today.AddDate(0, 0, -2), Amount: money.New(100, "USD")},
		{ID: "future", AccountID: "card", Date: today.AddDate(0, 0, 5), Payee: "Future", Amount: money.New(9000, "USD")},
		{ID: "other-cur", AccountID: "card", Date: today.AddDate(0, 0, -1), Payee: "FX", Amount: money.New(500, "EUR")},
		{ID: "damaged", AccountID: "card", Date: time.Time{}, Payee: "", Amount: money.Money{}},
	}
	refunds := map[string]bool{"ref-link": true}
	got, err := NewPayments(card, rows, refunds, -15000, true, today, nil)
	if err != nil {
		t.Fatal(err)
	}
	want, err := refNewPayments(card, rows, refunds, -15000, true, today, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.moves, want.moves) || !got.first.Equal(want.first) || got.owed != want.owed {
		t.Fatalf("lazy NewPayments differs from reference:\ngot:  %+v\nwant: %+v", got, want)
	}
}

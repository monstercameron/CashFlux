// SPDX-License-Identifier: MIT

package engineenv

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCreditOnTimeUsesRefundsAndDealtNotSettled(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	card := domain.Account{
		ID: "card", Name: "Rewards", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		Currency: "USD", OpeningBalance: usd(-500_00), CreditLimit: usd(5000_00),
		DueDayOfMonth: 15, MinPayment: usd(50_00),
	}
	item := domain.Recurring{
		ID: "card-pay", Label: "Rewards payment", AccountID: "checking",
		Amount: usd(-50_00), Cadence: domain.CadenceMonthly, NextDue: day(time.April, 15),
	}
	buy := domain.Transaction{ID: "buy", AccountID: "card", Date: day(time.January, 5), Payee: "AMZN Mktp", Amount: usd(-100_00)}
	refund := domain.Transaction{ID: "ref", AccountID: "card", Date: day(time.May, 14), Payee: "Refund Dept", Amount: usd(50_00)}
	late := domain.Transaction{ID: "late", AccountID: "card", TransferAccountID: "checking", Date: day(time.June, 25), Amount: usd(50_00)}

	// April is marked paid via its recurring item; May is a linked refund; June is 10 days late.
	// Settled returns true for June to prove CreditInputs reads Dealt, never Settled.
	d := Data{
		Accounts:     []domain.Account{card},
		Recurring:    []domain.Recurring{item},
		Transactions: []domain.Transaction{buy, refund, late},
		Refunds:      map[string]bool{"ref": true},
		Dealt: func(billID string, due time.Time) (bool, error) {
			return billID == bills.RecurringBill("card-pay") && due.Equal(day(time.April, 15)), nil
		},
		Settled: func(billID string, due time.Time) (bool, error) {
			return due.Equal(day(time.June, 15)) || (billID == bills.RecurringBill("card-pay") && due.Equal(day(time.April, 15))), nil
		},
		Rates: currency.Rates{Base: "USD"},
		Now:   day(time.July, 10),
	}
	v := Vars(d)
	if got := v["credit_ontime_score"]; got != 33 {
		t.Errorf("credit_ontime_score = %v, want 33 (1 of 3 paid)", got)
	}
	if v["credit_ontime_weight"] == 0 {
		t.Error("credit_ontime_weight = 0, want non-zero")
	}
}

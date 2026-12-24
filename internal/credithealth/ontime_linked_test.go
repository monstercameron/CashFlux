// SPDX-License-Identifier: MIT

package credithealth_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/credithealth"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestEvaluateSeesLinkedRefundsAndBillsDealt(t *testing.T) {
	now := on(time.July, 10)
	card := makeCard("card", "Card", 100000, 12, 15, 0)
	card.MinPayment = money.New(5000, "USD")
	item := domain.Recurring{
		ID: "card-pay", Label: "Card payment", AccountID: "checking",
		Amount: money.New(-5000, "USD"), Cadence: domain.CadenceMonthly, NextDue: on(time.April, 15),
	}
	buy := makeTxn("card", on(time.January, 5), -50000)
	buy.TransferAccountID, buy.Payee = "", "AMZN Mktp"
	refund := makeTxn("card", on(time.May, 14), 5000)
	refund.TransferAccountID, refund.Payee = "", "Refund Dept"
	rows := []domain.Transaction{buy, refund}

	in := credithealth.Inputs{
		Accounts:     []domain.Account{card},
		Balances:     map[string]int64{"card": -45000},
		Transactions: rows,
		Recurring:    []domain.Recurring{item},
		Refunds:      map[string]bool{refund.ID: true},
		Dealt: func(billID string, due time.Time) (bool, error) {
			return billID == bills.RecurringBill("card-pay") && due.Equal(on(time.April, 15)), nil
		},
		Now: now,
	}
	got := credithealth.Evaluate(in)
	// April marked paid, May linked refund (missed), June no payment (missed) -> 1 of 3 = 33.
	if got.OnTimeScore != 33 {
		t.Errorf("OnTimeScore = %d, want 33", got.OnTimeScore)
	}
}

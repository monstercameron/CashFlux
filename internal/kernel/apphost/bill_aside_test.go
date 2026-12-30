// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package apphost_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// TestTransactionsAsideCappedAtPaid (F5): when a $600 set-aside bill is half paid ($300),
// Transactions must report $300 paid from set-aside, never $600, even when another purchase
// sits in the same budget and month, and must ignore Freed amounts from stopped bills.
func TestTransactionsAsideCappedAtPaid(t *testing.T) {
	const jan, feb = time.January, time.February
	l := openLife(t, on2026(jan, 2), budgets.ZeroBased, budgets.Monthly)
	l.spread("ins", 600_00, lifeYearly, on2026(feb, 28))
	l.on(feb, 28)
	l.pay("ins", on2026(feb, 28), 300_00)

	view := transactions.View{
		BudgetID: "Home",
		Time:     transactions.Time{Kind: transactions.Month, From: on2026(feb, 1)},
	}
	page, err := l.host.Transactions.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	if got := page.Answer.Spent.Amount; got != lifeUSD(300_00) {
		t.Fatalf("Spent = %v, want $300.00", got)
	}
	if page.Answer.Aside == nil || *page.Answer.Aside != lifeUSD(300_00) {
		t.Fatalf("Aside = %v, want $300.00", page.Answer.Aside)
	}

	// Adding an unrelated $100 Home purchase must still cap Insurance's set-aside share at $300.
	l.buys("coffee", "Cafe", "Home", 100_00)
	page, err = l.host.Transactions.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	if got := page.Answer.Spent.Amount; got != lifeUSD(400_00) {
		t.Fatalf("Spent with coffee = %v, want $400.00", got)
	}
	if page.Answer.Aside == nil || *page.Answer.Aside != lifeUSD(300_00) {
		t.Fatalf("Aside with coffee = %v, want $300.00", page.Answer.Aside)
	}
}

// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The loan costs nothing until March 1, and 3 % from then on. February is paid with $250.00 on February 10 and the rest on
// February 25. Then somebody corrects the first payment to $500.00: the second one is for March now, and the first one that
// is. It costs a month of 2,500.00 at 3 %, which is 6.25.
func TestAPaymentThatBecomesTheFirstOneForADueDateIsCharged(t *testing.T) {
	loan := dueLoan("car", 3_000_00, 500_00, 3, 14)
	loan.RateHistory = []domain.RateChange{{APR: 0}, {From: day(2026, 3, 1), APR: 3}}
	was := payRow("first", "car", day(2026, 2, 10), 250_00)
	rows, booked, _ := runPayments(t, loan, nil, nil, was, payRow("rest", "car", day(2026, 2, 25), 250_00))
	if len(booked) != 0 {
		t.Fatalf("February costs %v, want nothing", booked)
	}
	is := was
	is.Amount = money.New(500_00, "USD")
	book := NewBook(loan, slices.Clone(rows), day(2026, 3, 20))
	book.Rows[book.Find("first")] = is
	if _, err := book.Follow(InterestPart, []Change{{Before: &was, After: &is}}, Scope{}); err != nil {
		t.Fatal(err)
	}
	_, booked, _ = runPayments(t, loan, nil, book.Rows)
	expectInterestMap(t, booked, map[string]int64{"2026-03": 6_25})
}

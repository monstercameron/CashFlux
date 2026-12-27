// SPDX-License-Identifier: MIT

package repay

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The vectors are from payOff in formal/lean/CashFlux/LoanPages.lean.
func TestOpenBillsMatchTheProvedModel(t *testing.T) {
	seen := 0
	for _, line := range leanvectors.Lines(t, "loan-pages-payments.tsv") {
		if !strings.HasPrefix(line, "2\t") {
			continue
		}
		seen++
		var f []int64
		for _, field := range strings.Split(line, "\t") {
			n, err := strconv.ParseInt(field, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			f = append(f, n)
		}
		card := domain.Account{ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", DueDayOfMonth: 10}
		h := household(time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC), -f[1], nil, nil, nil, card)
		var list []bills.Bill
		for i, ask := range []int64{f[2], f[3], f[4], f[4]} {
			list = append(list, bills.Bill{AccountID: "card", Amount: money.New(ask, "USD"), DueDate: time.Date(2026, time.Month(3+i), 10, 0, 0, 0, 0, time.UTC)})
		}
		got, err := h.payOff(h.Accounts[0], list)
		if err != nil {
			t.Fatal(err)
		}
		for i, want := range f[5:9] {
			if got.bills[i].Amount.Amount != want {
				t.Errorf("%s: bill %d asks for %d, want %d", line, i+1, got.bills[i].Amount.Amount, want)
			}
		}
	}
	if seen < 60 {
		t.Fatalf("%d vectors", seen)
	}
}

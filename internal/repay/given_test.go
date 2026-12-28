// SPDX-License-Identifier: MIT

package repay

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// numbersOf reads the numbers of a line of test vectors.
func numbersOf(t *testing.T, line string) (out []int64) {
	t.Helper()
	for _, field := range strings.Split(line, "\t") {
		n, err := strconv.ParseInt(field, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

// paidCard is a card with some bills, and what three payments on it, from the 6th of a month on, paid of them until the 9th.
func paidCard(t *testing.T, itself int64, last time.Month, paid []int64, items ...domain.Recurring) map[string]Given {
	t.Helper()
	on := func(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }
	card := domain.Account{ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", DueDayOfMonth: 5, MinPayment: money.New(itself, "USD"),
		OpeningBalance: money.New(-8_999_900-paid[0]-paid[1]-paid[2], "USD")}
	byAccount := map[string][]domain.Transaction{"card": {{ID: "bought", AccountID: "card", Date: on(1, 1), Amount: money.New(-100, "USD")}}} // so that the records begin before the bills
	for j, amount := range paid {
		id, day := strconv.Itoa(j), on(last, 6+j)
		byAccount["checking"] = append(byAccount["checking"], domain.Transaction{ID: "out" + id, AccountID: "checking", TransferAccountID: "card", TransferGroupID: id, Date: day, Amount: money.New(-amount, "USD")})
		byAccount["card"] = append(byAccount["card"], domain.Transaction{ID: "in" + id, AccountID: "card", TransferAccountID: "checking", TransferGroupID: id, Date: day, Amount: money.New(amount, "USD")})
	}
	given, err := Household{
		Accounts: []domain.Account{{ID: "checking", Type: domain.TypeChecking, Currency: "USD"}, card},
		Rows:     func(id string) []domain.Transaction { return byAccount[id] },
		Stated:   func(domain.Account) (int64, bool) { return -9_000_000, true },
		Items:    items, Today: on(last, 9), Now: on(last, 9), Rates: currency.Rates{Base: "USD"},
	}.Given()
	if err != nil {
		t.Fatal(err)
	}
	return given
}

// billOn is a bill for that card, from a day of January on.
func billOn(day int, size int64) domain.Recurring {
	return domain.Recurring{ID: "bill", Label: "Bill", Amount: money.New(-size, "USD"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC),
		CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), CategoryID: "debt", AccountID: "checking", PaysAccountID: "card"}
}

// A card asks for the same bill on the 5th of up to four months, and then three payments come in, on the 6th, 7th and 8th of
// the last one. What each of them pays of the bills is what the proved model says: CashFlux.BillParts.settle in formal/lean.
func TestPaymentsOnACardPayTheBillsThatTheModelSays(t *testing.T) {
	rows := leanvectors.Lines(t, "card-bills.tsv")
	for i, line := range rows {
		v := numbersOf(t, line)
		given := paidCard(t, v[0], time.Month(v[1]), v[2:5], billOn(5, v[0]))
		for j, want := range v[5:8] {
			if got := given["out"+strconv.Itoa(j)]; got.Bills["bill"] != want || got.Came != v[2+j] {
				t.Errorf("line %d (%v): payment %d came to %+v, want %d for the bills", i+1, v, j+1, got, want)
			}
		}
	}
	if len(rows) < 200 {
		t.Errorf("only %d lines", len(rows))
	}
}

// A card asks for a payment itself on the 5th, beside a smaller bill on the 3rd or the 7th. What three payments pay of the bill is
// what the proved model says: CashFlux.BillParts.settleAsks.
func TestThePaymentOfTheCardItselfPaysNoExtraBill(t *testing.T) {
	rows := leanvectors.Lines(t, "card-extra.tsv")
	for i, line := range rows {
		v := numbersOf(t, line)
		given := paidCard(t, v[0], time.January, v[3:6], billOn(7-4*int(v[2]), v[1]))
		for j, want := range v[6:9] {
			if got := given["out"+strconv.Itoa(j)]; got.Bills["bill"] != want || got.Came != v[3+j] {
				t.Errorf("line %d (%v): payment %d came to %+v, want %d for the bill", i+1, v, j+1, got, want)
			}
		}
	}
	if len(rows) < 200 {
		t.Errorf("only %d lines", len(rows))
	}
}

// SPDX-License-Identifier: MIT

package repay

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestTransfersToComePayTheBillsOfTheProvedModel compares what transfers to a card leave of its bills on their days with
// CashFlux.CardAhead: bills of several months, some that the app books. Nothing here says which bill a transfer pays; the
// household is asked on each day. The card asks for one cent itself on the first of each month, so that every month has its days.
func TestTransfersToComePayTheBillsOfTheProvedModel(t *testing.T) {
	number := func(s string) int64 {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	start, paid := time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC), 0
	card := domain.Account{ID: "visa", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
		MinPayment: money.New(1, "USD"), DueDayOfMonth: 1}
	opening := domain.Transaction{ID: "opening", AccountID: "visa", Date: start.AddDate(-1, 0, 0), Amount: money.New(-1_000_000_00, "USD")}
	for i, line := range leanvectors.Lines(t, "card-ahead.tsv") {
		f := strings.Split(line, "\t")
		if len(f) != 3 {
			t.Fatalf("line %d has %d fields", i+1, len(f))
		}
		h := Household{Accounts: []domain.Account{card, {ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}},
			Rows:   func(string) []domain.Transaction { return []domain.Transaction{opening} },
			Stated: func(domain.Account) (int64, bool) { return -1_000_000_00, true },
			Dealt:  func(string, time.Time) (bool, error) { return false, nil },
			Today:  start.AddDate(0, 0, -5), Rates: currency.Rates{Base: "USD"}}
		var open []bills.Bill
		last := -1
		own := func(until int) {
			for ; last < until; last++ {
				open = append(open, bills.Bill{AccountID: "visa", Amount: card.MinPayment, DueDate: start.AddDate(0, last+1, 0)})
			}
		}
		var places []int
		for k, text := range strings.Fields(f[1]) {
			e := strings.Split(text, ":")
			month, id := int(number(e[1])), fmt.Sprint("bill", k)
			due, amount := start.AddDate(0, month, 2+k), money.New(number(e[2]), "USD")
			own(month)
			places = append(places, len(open))
			open = append(open, bills.Bill{AccountID: bills.RecurringBill(id), Amount: amount, DueDate: due})
			h.Items = append(h.Items, domain.Recurring{ID: id, Label: id, Amount: money.New(-amount.Amount, "USD"), Cadence: domain.CadenceYearly, NextDue: due,
				AccountID: "chk", PaysAccountID: "visa", Autopost: e[0] == "1"})
		}
		var added []domain.Transaction
		for k, text := range strings.Fields(f[0]) {
			month, amount, _ := strings.Cut(text, ":")
			added = append(added, domain.Transaction{ID: fmt.Sprint("transfer", k), AccountID: "visa", TransferAccountID: "chk", Date: start.AddDate(0, int(number(month)), 1),
				Amount: money.New(number(amount), "USD")})
		}
		rest, err := h.OnTheirDays(card, open, added)
		if err != nil {
			t.Fatal(err)
		}
		left := make([]string, len(places))
		for k, at := range places {
			left[k] = fmt.Sprint(rest[at].Amount)
			if rest[at].IsZero() {
				paid++
			}
		}
		if got := strings.Join(left, " "); got != f[2] {
			t.Errorf("line %d: %s leaves %s of %s, want %s", i+1, f[0], got, f[1], f[2])
		}
	}
	if paid < 50 {
		t.Errorf("only %d bills are paid in full", paid)
	}
}

// SPDX-License-Identifier: MIT

package repay

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// #765: a minimum payment that nobody made was on no list from the day after it was due. The card asks for
// $220.00 on the 10th, and $900.00 are owed.
func TestAMissedPaymentStaysOpen(t *testing.T) {
	on := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }
	card := domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", DueDayOfMonth: 10,
		MinPayment: money.New(220_00, "USD"), OpeningBalance: money.New(-900_00, "USD")}
	in := func(when time.Time, amount int64) domain.Transaction {
		return domain.Transaction{ID: when.String(), AccountID: "card", TransferAccountID: "checking", Date: when, Amount: money.New(amount, "USD")}
	}
	unknown := in(on(12, 9), 220_00) // money that came in, and nobody said from where
	unknown.TransferAccountID = ""
	later := unknown
	later.Date = on(12, 18)
	november := in(on(11, 8), 220_00)
	purchase := in(on(10, 2), -50_00)
	purchase.TransferAccountID = ""
	item := domain.Recurring{ID: "x", Label: "Card payment", AccountID: "checking", Amount: money.New(-220_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: on(12, 10)}
	noDay, noMinimum := card, card
	noDay.DueDayOfMonth, noMinimum.MinPayment = 0, money.Money{}
	type rows = []domain.Transaction
	for name, c := range map[string]struct {
		account domain.Account
		today   time.Time
		owed    int64
		rows    rows
		marked  string
		items   []domain.Recurring
		rest    int64
		waiting bool // also when a part came in
	}{
		"missed":                                {card, on(12, 22), -900_00, rows{november}, "", nil, 220_00, false},
		"missed, and the balance is unknown":    {card, on(12, 22), 1, rows{november}, "", nil, 220_00, false},
		"the first day after it":                {card, on(12, 11), -900_00, rows{november}, "", nil, 220_00, true},
		"the last day that is waited for":       {card, on(12, 15), -900_00, rows{november}, "", nil, 220_00, true},
		"the day after that":                    {card, on(12, 16), -900_00, rows{november}, "", nil, 220_00, false},
		"on the day itself it is a coming bill": {card, on(12, 10), -900_00, rows{november}, "", nil, 0, false},
		"a part was paid":                       {card, on(12, 22), -900_00, rows{november, in(on(12, 8), 100_00)}, "", nil, 120_00, true},
		"a part was paid much later":            {card, on(12, 22), -900_00, rows{november, in(on(12, 20), 100_00)}, "", nil, 120_00, true},
		"a part before and one after":           {card, on(12, 22), -900_00, rows{november, in(on(12, 8), 100_00), in(on(12, 20), 120_00)}, "", nil, 0, false},
		"paid in parts":                         {card, on(12, 22), -900_00, rows{november, in(on(12, 2), 100_00), in(on(12, 9), 120_00)}, "", nil, 0, false},
		"paid within the five days":             {card, on(12, 22), -900_00, rows{november, in(on(12, 15), 220_00)}, "", nil, 0, false},
		"paid after them":                       {card, on(12, 22), -900_00, rows{november, in(on(12, 18), 220_00)}, "", nil, 0, false},
		"covered by a larger payment":           {card, on(12, 22), -900_00, rows{november, in(on(11, 20), 1050_00)}, "", nil, 0, false},
		"no payment was ever entered":           {card, on(12, 22), -900_00, rows{purchase}, "", nil, 0, false},
		"nothing was ever entered":              {card, on(12, 22), -900_00, nil, "", nil, 0, false},
		"only marked before":                    {card, on(12, 22), -900_00, rows{purchase}, "card 11-10", nil, 220_00, false},
		"marked":                                {card, on(12, 22), -900_00, rows{november}, "card 12-10", nil, 0, false},
		"money came in that may be it":          {card, on(12, 22), -900_00, rows{november, unknown}, "", nil, 0, false},
		"it came in later":                      {card, on(12, 22), -900_00, rows{november, later}, "", nil, 0, false},
		"nothing is owed":                       {card, on(12, 22), 0, rows{november}, "", nil, 0, false},
		"less is owed than the minimum":         {card, on(12, 22), -80_00, rows{november}, "", nil, 80_00, false},
		"an item stands for it":                 {card, on(12, 22), -900_00, rows{november}, "", []domain.Recurring{item}, 0, false},
		"no payment day":                        {noDay, on(12, 22), -900_00, rows{november}, "", nil, 0, false},
		"no minimum":                            {noMinimum, on(12, 22), -900_00, rows{november}, "", nil, 0, false},
	} {
		h := household(c.today, c.owed, map[string]bool{c.marked: true}, c.rows, c.items, c.account)
		got, err := h.Behind(h.Accounts)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.rest == 0 {
			if len(got) != 0 {
				t.Errorf("%s: %+v", name, got)
			}
			continue
		}
		if len(got) != 1 || got[0].Amount != money.New(c.rest, "USD") || got[0].Waiting != c.waiting || got[0].Part != (c.rest == 120_00) || !got[0].DueDate.Equal(on(12, 10)) ||
			got[0].AccountID != "card" || got[0].Name != "Card" || got[0].DaysUntil != 10-c.today.Day() {
			t.Errorf("%s: %+v, want %d open", name, got, c.rest)
		}
	}
	broken := errors.New("unreadable")
	h := household(on(12, 22), -900_00, nil, rows{november}, nil, card)
	h.Dealt = func(string, time.Time) (bool, error) { return false, broken }
	if _, err := h.Behind(h.Accounts); !errors.Is(err, broken) {
		t.Error(err)
	}
	// Marks of before that cannot be read say nothing about whether a payment is missing.
	h.Rows = func(string) []domain.Transaction { return rows{purchase} }
	h.Dealt = func(_ string, due time.Time) (bool, error) {
		if due.Before(on(12, 1)) {
			return false, broken
		}
		return false, nil
	}
	if _, err := h.Behind(h.Accounts); !errors.Is(err, broken) {
		t.Error(err)
	}
}

func TestUtilityAccountProducesNoBehindBill(t *testing.T) {
	on := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }
	power := domain.Account{
		ID: "power", Name: "City Power", Currency: "USD",
		Class: domain.ClassLiability, Type: domain.TypeUtilities,
		DueDayOfMonth: 15, MinPayment: money.New(150_00, "USD"),
		OpeningBalance: money.New(-150_00, "USD"),
	}
	prior := domain.Transaction{
		ID: "prior", AccountID: "power", TransferAccountID: "checking",
		Date: on(11, 15), Amount: money.New(150_00, "USD"),
	}
	if hasBill(power) {
		t.Errorf("hasBill(TypeUtilities) = true, want false")
	}
	h := household(on(12, 22), -150_00, nil, []domain.Transaction{prior}, nil, power)
	got, err := h.Behind(h.Accounts)
	if err != nil {
		t.Fatalf("Behind() error = %v", err)
	}
	if len(got) != 0 {
		t.Errorf("Behind() = %+v, want none", got)
	}
}

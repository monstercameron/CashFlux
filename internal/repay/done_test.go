// SPDX-License-Identifier: MIT

package repay

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func household(today time.Time, stated int64, dealt map[string]bool, rows []domain.Transaction, items []domain.Recurring, accounts ...domain.Account) Household {
	return Household{Accounts: accounts, Items: items, Today: today,
		Rows:   func(id string) []domain.Transaction { return rows },
		Stated: func(domain.Account) (int64, bool) { return stated, stated != 1 },
		Dealt:  func(id string, due time.Time) (bool, error) { return dealt[id+due.Format(" 01-02")], nil }}
}

// The card asks for $220.00 on December 22.
func TestAPaymentDayIsDone(t *testing.T) {
	on := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }
	card := domain.Account{ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", DueDayOfMonth: 22, MinPayment: money.New(220_00, "USD"), OpeningBalance: money.New(-900_00, "USD")}
	stated := card
	stated.StatementDay = 5
	any := card
	any.MinPayment = money.Money{}
	in := func(when time.Time, amount int64) domain.Transaction {
		return domain.Transaction{ID: when.String(), AccountID: "card", TransferAccountID: "checking", Date: when, Amount: money.New(amount, "USD")}
	}
	refund := in(on(12, 20), 220_00)
	refund.TransferAccountID = ""
	purchase := refund
	purchase.Amount = money.New(-220_00, "USD")
	other := in(on(12, 20), 220_00)
	other.TransferAccountID = "another card"
	out := in(on(12, 20), -220_00) // this card pays the other one
	out.TransferAccountID = "another card"
	for name, c := range map[string]struct {
		account domain.Account
		owed    int64
		rows    []domain.Transaction
		dealt   map[string]bool
		want    bool
	}{
		"nothing came in":              {card, -900_00, nil, nil, false},
		"more than the minimum, early": {card, -900_00, []domain.Transaction{in(on(12, 2), 1050_00)}, nil, true},
		"before the statement":         {stated, -900_00, []domain.Transaction{in(on(12, 5), 1050_00)}, nil, false},
		"after the statement":          {stated, -900_00, []domain.Transaction{in(on(12, 6), 1050_00)}, nil, true},
		"for the bill before":          {card, -900_00, []domain.Transaction{in(on(11, 27), 1050_00)}, nil, false},
		"too little":                   {card, -900_00, []domain.Transaction{in(on(12, 20), 219_99)}, nil, false},
		"in two parts":                 {card, -900_00, []domain.Transaction{in(on(12, 2), 100_00), in(on(12, 20), 120_00)}, nil, true},
		"a purchase for that amount":   {card, -900_00, []domain.Transaction{purchase}, nil, false},
		"a refund for that amount":     {card, -900_00, []domain.Transaction{refund}, nil, false},
		"from another card":            {card, -900_00, []domain.Transaction{other}, nil, true},
		"to another card":              {card, -900_00, []domain.Transaction{out}, nil, false},
		"marked":                       {card, -900_00, nil, map[string]bool{"card 12-22": true}, true},
		"another one is marked":        {card, -900_00, nil, map[string]bool{"card 11-22": true}, false},
		"nothing is owed":              {card, 0, nil, nil, true},
		"more was paid than owed":      {card, 5_00, nil, nil, true},
		"the balance is not known":     {card, 1, nil, nil, false},
		"no minimum is saved":          {any, -900_00, []domain.Transaction{in(on(12, 2), 1_00)}, nil, true},
		"no minimum, and no payment":   {any, -900_00, nil, nil, false},
	} {
		h := household(on(12, 22), c.owed, c.dealt, c.rows, nil, c.account)
		if got, err := h.Done(c.account, on(12, 22)); err != nil || got != c.want {
			t.Errorf("%s: %v, %v", name, got, err)
		}
		if c.account.MinPayment.IsZero() {
			continue
		}
		if got, err := h.Settled("card", on(12, 22)); err != nil || got != c.want {
			t.Errorf("%s: the bill says %v, %v", name, got, err)
		}
	}
	parts := household(on(12, 22), -900_00, nil, []domain.Transaction{in(on(12, 21), 5_00), in(on(12, 20), 120_00), in(on(12, 2), 100_00)}, nil, card)
	for due, want := range map[time.Time]time.Time{on(12, 22): on(12, 20), on(11, 22): {}} {
		payments, err := parts.Payments(card)
		if err != nil {
			t.Fatal(err)
		}
		if day, err := payments.PaidOn(due); err != nil || !day.Equal(want) {
			t.Errorf("the bill of %s was paid on %s, want %s, %v", due, day, want, err)
		}
	}
	// A day that has passed is not done because nothing is owed today.
	if got, _ := household(on(12, 22), 0, nil, nil, nil, card).Done(card, on(11, 22)); got {
		t.Error("November was paid because nothing is owed in December")
	}
}

// The item for the same amount on the same day is the bill of the debt. One that posts itself is done
// when it is posted.
func TestTheItemOfADebt(t *testing.T) {
	due := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	loan := func(id string) domain.Account {
		return domain.Account{ID: id, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", DueDayOfMonth: 22, MinPayment: money.New(220_00, "USD"), OpeningBalance: money.New(-900_00, "USD")}
	}
	item := func(id string) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, AccountID: "checking", Amount: money.New(-220_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: due}
	}
	paid := []domain.Transaction{{ID: "t", AccountID: "a", TransferAccountID: "checking", Date: due.AddDate(0, 0, -10), Amount: money.New(300_00, "USD")}}
	items := []domain.Recurring{item("y"), item("x")}
	dealt := map[string]bool{"recurring:x 12-22": true}
	h := household(due, -900_00, dealt, nil, items, loan("b"), loan("a"), loan("c"))
	for id, want := range map[string]bool{"a": true, "b": false, "c": false, "recurring:x": true, "recurring:y": false, "recurring:none": false} {
		if got, err := h.Settled(id, due); err != nil || got != want {
			t.Errorf("%s: %v, %v", id, got, err)
		}
	}
	h = household(due, -900_00, nil, paid, items[1:], loan("a"))
	if got, err := h.Settled("recurring:x", due); err != nil || !got {
		t.Errorf("the payment that was found does not settle the item: %v", err)
	}
	h.Items[0].Autopost = true
	for _, id := range []string{"a", "recurring:x"} {
		if got, err := h.Settled(id, due); err != nil || got {
			t.Errorf("%s is settled before the app has booked it: %v", id, err)
		}
	}
	h.Dealt = func(id string, _ time.Time) (bool, error) { return id == bills.RecurringBill("x"), nil }
	if got, err := h.Done(loan("a"), due); err != nil || !got {
		t.Errorf("a booked payment is not done: %v", err)
	}
	broken := errors.New("unreadable")
	h.Dealt = func(string, time.Time) (bool, error) { return false, broken }
	if _, err := h.Settled("a", due); !errors.Is(err, broken) {
		t.Error(err)
	}
	if _, err := h.Done(loan("a"), due); !errors.Is(err, broken) {
		t.Error(err)
	}
}

// A payment that came more than five days after the due date was late, and pays it all the same until the
// next due date comes.
func TestALatePaymentPaysItsDueDate(t *testing.T) {
	due := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	card := domain.Account{ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", DueDayOfMonth: 22, MinPayment: money.New(220_00, "USD"), OpeningBalance: money.New(-900_00, "USD")}
	in := func(days int, amount int64) domain.Transaction {
		return domain.Transaction{ID: string(rune('a' + days)), AccountID: "card", TransferAccountID: "checking", Date: due.AddDate(0, 0, days), Amount: money.New(amount, "USD")}
	}
	for name, c := range map[string]struct {
		rows []domain.Transaction
		done bool
		rest int64
	}{
		"six days after":                {[]domain.Transaction{in(6, 220_00)}, true, 0},
		"the day before the next":       {[]domain.Transaction{in(30, 220_00)}, true, 0},
		"on the next due date":          {[]domain.Transaction{in(31, 220_00)}, false, 220_00},
		"a part on time, the rest late": {[]domain.Transaction{in(0, 100_00), in(12, 120_00)}, true, 0},
		"a part, late":                  {[]domain.Transaction{in(12, 100_00)}, false, 120_00},
	} {
		h := household(due.AddDate(0, 0, 45), -900_00, nil, c.rows, nil, card)
		if done, err := h.Done(card, due); err != nil || done != c.done {
			t.Errorf("%s: %v, %v", name, done, err)
		}
		if c.done {
			continue
		}
		if rest, err := h.Rest(bills.Bill{AccountID: "card", Amount: money.New(220_00, "USD"), DueDate: due}); err != nil || rest.Amount != c.rest {
			t.Errorf("%s: %v is left, %v, want %d", name, rest, err, c.rest)
		}
	}
}

// The app books the payment of a loan by itself. Once somebody has undone a booking, the app leaves that due
// date alone (#779), and a payment made in another way pays it.
func TestABookingThatWasTakenBack(t *testing.T) {
	due := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	loan := domain.Account{ID: "loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", DueDayOfMonth: 22, MinPayment: money.New(220_00, "USD"), OpeningBalance: money.New(-900_00, "USD")}
	item := domain.Recurring{ID: "x", Label: "x", AccountID: "checking", Amount: money.New(-220_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: due, Autopost: true}
	bill := bills.Bill{AccountID: "recurring:x", AnchorAccountID: "loan", Amount: money.New(220_00, "USD"), DueDate: due}
	paid := func(amount int64) Household {
		rows := []domain.Transaction{{ID: "t", AccountID: "loan", TransferAccountID: "savings", Date: due.AddDate(0, 0, 3), Amount: money.New(amount, "USD")}}
		return household(due.AddDate(0, 0, 5), -900_00, nil, rows, []domain.Recurring{item}, loan)
	}
	broken := errors.New("unreadable")
	for name, c := range map[string]struct {
		amount int64
		back   func(string, time.Time) (bool, error)
		done   bool
		rest   int64
		err    error
	}{
		"nobody can say":             {220_00, nil, false, 220_00, nil},
		"it will be booked":          {220_00, func(string, time.Time) (bool, error) { return false, nil }, false, 220_00, nil},
		"taken back, paid":           {220_00, func(id string, on time.Time) (bool, error) { return id == "x" && on.Equal(due), nil }, true, 0, nil},
		"taken back, a part is paid": {100_00, func(string, time.Time) (bool, error) { return true, nil }, false, 120_00, nil},
		"the history is unreadable":  {220_00, func(string, time.Time) (bool, error) { return false, broken }, false, 0, broken},
	} {
		h := paid(c.amount)
		h.TakenBack = c.back
		if done, err := h.Settled("recurring:x", due); !errors.Is(err, c.err) || done != c.done {
			t.Errorf("%s: %v, %v", name, done, err)
		}
		if c.done {
			continue
		}
		if rest, err := h.Rest(bill); !errors.Is(err, c.err) || err == nil && rest.Amount != c.rest {
			t.Errorf("%s: %v is left, %v, want %d", name, rest, err, c.rest)
		}
	}
}

// What is left of a bill of $220.00 due on December 22.
func TestTheRestOfAPayment(t *testing.T) {
	due := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	apr, taxes := 12.0, money.New(30_00, "USD")
	card := domain.Account{ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", DueDayOfMonth: 22, MinPayment: money.New(220_00, "USD"), InterestRateAPR: &apr, OpeningBalance: money.New(-900_00, "USD")}
	loan := card
	loan.Type, loan.PaymentIncludes = domain.TypeLoan, &taxes
	part := []domain.Transaction{{ID: "t", AccountID: "card", TransferAccountID: "checking", Date: due.AddDate(0, 0, -2), Amount: money.New(100_00, "USD")}}
	item := domain.Recurring{ID: "x", Label: "x", AccountID: "checking", Amount: money.New(-220_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: due}
	itself := item
	itself.Autopost = true
	bill := bills.Bill{AccountID: "card", Amount: money.New(220_00, "USD"), DueDate: due}
	merged, later := bill, bill
	merged.AccountID, merged.AnchorAccountID = "recurring:x", "card"
	later.DueDate = due.AddDate(0, 1, 0)
	for name, c := range map[string]struct {
		account domain.Account
		owed    int64
		rows    []domain.Transaction
		items   []domain.Recurring
		bill    bills.Bill
		want    int64
	}{
		"nothing was paid":            {card, -900_00, nil, nil, bill, 220_00},
		"a part was paid":             {card, -900_00, part, nil, bill, 120_00},
		"a part, with an item":        {card, -900_00, part, []domain.Recurring{item}, merged, 120_00},
		"the app books it":            {card, -900_00, part, []domain.Recurring{itself}, merged, 220_00},
		"the month after":             {card, -900_00, part, nil, later, 220_00},
		"less is owed":                {card, -50_00, nil, nil, bill, 50_00},
		"less is owed, a month later": {card, -50_00, nil, nil, later, 220_00},
		"the last payment of a loan":  {loan, -100_00, nil, nil, bill, 131_00},
		"the balance is not known":    {card, 1, part, nil, bill, 120_00},
		"no debt":                     {card, -900_00, part, nil, bills.Bill{AccountID: "recurring:gym", Amount: money.New(5_00, "USD"), DueDate: due}, 5_00},
	} {
		h := household(due, c.owed, nil, c.rows, c.items, c.account)
		if got, err := h.Rest(c.bill); err != nil || got != money.New(c.want, "USD") {
			t.Errorf("%s: %v, %v, want %d", name, got, err, c.want)
		}
	}
}

// A loan of $1,200.00 at 12% whose payment was made early costs the interest of that month all the same.
func TestLater(t *testing.T) {
	apr := 12.0
	first := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	account := domain.Account{ID: "a", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", InterestRateAPR: &apr, MinPayment: money.New(400_00, "USD")}
	terms, err := Later(account, -1200_00, 0, first, 31)
	if err != nil || terms.Owed != 1200_00 || terms.Passed != 12_00 || !terms.First.Equal(first.AddDate(0, 0, 31)) {
		t.Fatalf("%+v, %v", terms, err)
	}
	plan, err := terms.With(0)
	if err != nil || !plan.Clears {
		t.Fatal(err)
	}
	row, principal, interest := plan.Rows[0], int64(0), int64(0)
	if row.InterestMinor != 24_12 || row.PrincipalMinor != 375_88 || row.BalanceMinor != 824_12 {
		t.Errorf("%+v", row)
	}
	for _, r := range plan.Rows {
		principal, interest = principal+r.PrincipalMinor, interest+r.InterestMinor
	}
	if principal != 1200_00 || interest != plan.Interest || plan.Paid != principal+interest {
		t.Errorf("%d and %d, but %d and %d in all", principal, interest, plan.Interest, plan.Paid)
	}
	if none, err := Later(account, 0, 0, first, 31); err != nil || none.Standing != PaidOff {
		t.Errorf("%+v, %v", none, err)
	}
}

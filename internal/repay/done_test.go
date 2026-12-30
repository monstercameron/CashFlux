// SPDX-License-Identifier: MIT

package repay

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func household(today time.Time, stated int64, dealt map[string]bool, rows []domain.Transaction, items []domain.Recurring, accounts ...domain.Account) Household {
	if stated != 1 {
		// The entries and the opening balance come to what is stated.
		accounts = slices.Clone(accounts)
		for i := range accounts {
			accounts[i].OpeningBalance = money.New(stated, "USD")
			for _, row := range rows {
				if row.AccountID == accounts[i].ID && !row.Date.After(today) {
					accounts[i].OpeningBalance.Amount -= row.Amount.Amount
				}
			}
		}
	}
	for _, item := range items { // from which they are paid
		if _, there := domain.AccountByID(accounts, item.AccountID); !there && item.AccountID != "" {
			accounts = append(slices.Clone(accounts), domain.Account{ID: item.AccountID, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
		}
	}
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
	// A debt on which nothing is owed has nothing due, on a day that has passed as on one that comes.
	if got, _ := household(on(12, 22), 0, nil, nil, nil, card).Done(card, on(11, 22)); !got {
		t.Error("November is still asked for, and nothing is owed")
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
// next due date comes — and does not also pay the next due date.
func TestALatePaymentPaysItsDueDate(t *testing.T) {
	due := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	nextDue := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
	card := domain.Account{ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", DueDayOfMonth: 22, MinPayment: money.New(220_00, "USD"), OpeningBalance: money.New(-900_00, "USD")}
	prior := domain.Transaction{ID: "open", AccountID: "card", Date: due.AddDate(0, -1, -20), Amount: money.New(-900_00, "USD")}
	in := func(days int, amount int64) domain.Transaction {
		return domain.Transaction{ID: string(rune('a' + days)), AccountID: "card", TransferAccountID: "checking", Date: due.AddDate(0, 0, days), Amount: money.New(amount, "USD")}
	}
	for name, c := range map[string]struct {
		rows     []domain.Transaction
		done     bool
		nextDone bool
		rest     int64
	}{
		"six days after":                {[]domain.Transaction{prior, in(6, 220_00)}, true, false, 0},
		"the day before the next":       {[]domain.Transaction{prior, in(30, 220_00)}, true, false, 0},
		"on the next due date":          {[]domain.Transaction{prior, in(31, 220_00)}, false, true, 220_00},
		"a part on time, the rest late": {[]domain.Transaction{prior, in(0, 100_00), in(12, 120_00)}, true, false, 0},
		"a part, late":                  {[]domain.Transaction{prior, in(12, 100_00)}, false, false, 120_00},
	} {
		h := household(due.AddDate(0, 0, 45), -900_00, nil, c.rows, nil, card)
		if done, err := h.Done(card, due); err != nil || done != c.done {
			t.Errorf("%s: %v, %v", name, done, err)
		}
		if nextDone, err := h.Done(card, nextDue); err != nil || nextDone != c.nextDone {
			t.Errorf("%s: nextDue done=%v, want %v, %v", name, nextDone, c.nextDone, err)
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
		"less is owed, a month later": {card, -50_00, nil, nil, later, 0},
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

// A loan of $1,200.00 at 12% with one uncharged missed month (`MoreMonths: 1`) charges two months on its next payment,
// while one whose due date was paid early (and already carried its interest) charges one month (`MoreMonths: 0`).
func TestAMonthThatIsPaidAlreadyIsChargedLater(t *testing.T) {
	apr := 12.0
	first := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	account := domain.Account{ID: "a", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", InterestRateAPR: &apr, MinPayment: money.New(400_00, "USD"), DueDayOfMonth: 31}
	// Missed-month schedule arithmetic (`MoreMonths: 1`): $1,200 at 12% charges two months ($24) on Jan 31.
	open := Open{Due: bills.NextDue(31, first.AddDate(0, 0, 1)), Day: 31, MoreMonths: 1}
	terms, _, err := OfSummary(account, -1200_00, 0, open)
	if err != nil || terms.Owed != 1200_00 || terms.MoreMonths != 1 || !terms.First.Equal(first.AddDate(0, 0, 31)) {
		t.Fatalf("%+v, %v", terms, err)
	}
	plan, err := terms.With(0)
	if err != nil || !plan.Clears {
		t.Fatal(err)
	}
	row, principal, interest := plan.Rows[0], int64(0), int64(0)
	if row.InterestMinor != 24_00 || row.PrincipalMinor != 376_00 || row.BalanceMinor != 824_00 {
		t.Errorf("%+v", row)
	}
	for _, r := range plan.Rows {
		principal, interest = principal+r.PrincipalMinor, interest+r.InterestMinor
	}
	if principal != 1200_00 || interest != plan.Interest || plan.Paid != principal+interest {
		t.Errorf("%d and %d, but %d and %d in all", principal, interest, plan.Interest, plan.Paid)
	}
	if none, _, err := OfSummary(account, 0, 0, open); err != nil || none.Standing != PaidOff {
		t.Errorf("%+v, %v", none, err)
	}
	// Paying Jan 31 early on Jan 24 (after Jan 1 confirmation) books Jan 31's interest ($12), so Feb 28 has MoreMonths == 0.
	account.OpeningBalance = money.New(-1200_00, "USD")
	account.BalanceAsOf = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	earlyRows, err := PreviewAdded(account, nil, []domain.Transaction{
		{ID: "p1", AccountID: "a", TransferAccountID: "checking", Date: time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC), Amount: money.New(400_00, "USD")},
	}, time.Date(2027, 1, 24, 12, 0, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatal(err)
	}
	h := household(time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC), -812_00, nil, earlyRows, nil, account)
	nextOpen, ok, err := h.Begin(account, account.MinPayment)
	if err != nil || !ok || !nextOpen.Due.Equal(time.Date(2027, 2, 28, 0, 0, 0, 0, time.UTC)) || nextOpen.MoreMonths != 0 {
		t.Fatalf("after early payment: ok=%v open=%+v err=%v", ok, nextOpen, err)
	}
}

// Covers all once-per-cent oldest-first assignment cases: single late payment, late every month for
// a year, $440/$300 split, early payers (complete history and starting in the middle), day 31,
// StatementDay, yen, linked expense, refund & unsure credit in overlap zone, no saved minimum,
// autopost items unchanged, and self-healing (mark paid / pay on due date).
func TestOncePerCentPaymentAssignment(t *testing.T) {
	on := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	mkCard := func(cur string, dueDay, stmtDay int, minAmt int64) domain.Account {
		return domain.Account{
			ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: cur,
			DueDayOfMonth: dueDay, StatementDay: stmtDay,
			MinPayment:     money.New(minAmt, cur),
			OpeningBalance: money.New(-900_00, cur),
		}
	}
	payTx := func(id string, when time.Time, cur string, amt int64) domain.Transaction {
		return domain.Transaction{
			ID: id, AccountID: "card", TransferAccountID: "checking", TransferGroupID: id,
			Date: when, Amount: money.New(amt, cur),
		}
	}

	t.Run("case 1: late $220 on Dec 18 pays Dec 10 only; $440 pays both; $300 leaves $140", func(t *testing.T) {
		card := mkCard("USD", 10, 0, 220_00)
		nov := payTx("nov", on(2026, 11, 8), "USD", 220_00)
		dec10, jan10, today := on(2026, 12, 10), on(2027, 1, 10), on(2026, 12, 22)

		for _, tc := range []struct {
			name      string
			amt       int64
			decDone   bool
			janDone   bool
			janPaid   int64
			janRest   int64
			janPaidOn time.Time
		}{
			{"$220 late", 220_00, true, false, 0, 220_00, time.Time{}},
			{"$440 late", 440_00, true, true, 220_00, 0, on(2026, 12, 18)},
			{"$300 late", 300_00, true, false, 80_00, 140_00, time.Time{}},
		} {
			h := household(today, -900_00, nil, []domain.Transaction{nov, payTx("late", on(2026, 12, 18), "USD", tc.amt)}, nil, card)
			p, err := h.Payments(card)
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := p.Done(dec10); got != tc.decDone {
				t.Errorf("%s: Done(Dec 10)=%v, want %v", tc.name, got, tc.decDone)
			}
			if got, _ := p.Done(jan10); got != tc.janDone {
				t.Errorf("%s: Done(Jan 10)=%v, want %v", tc.name, got, tc.janDone)
			}
			if got, _ := p.PaidToward(jan10); got != tc.janPaid {
				t.Errorf("%s: PaidFor(Jan 10)=%d, want %d", tc.name, got, tc.janPaid)
			}
			if got, _ := p.PaidOn(jan10); !got.Equal(tc.janPaidOn) {
				t.Errorf("%s: PaidOn(Jan 10)=%s, want %s", tc.name, got, tc.janPaidOn)
			}
			if !tc.janDone {
				rest, err := h.Rest(bills.Bill{AccountID: "card", Amount: money.New(220_00, "USD"), DueDate: jan10})
				if err != nil || rest.Amount != tc.janRest {
					t.Errorf("%s: Rest(Jan 10)=%v, want %d, err=%v", tc.name, rest, tc.janRest, err)
				}
			}
		}
	})

	t.Run("late every month for a year: each payment pays exactly one due date", func(t *testing.T) {
		card := mkCard("USD", 10, 0, 220_00)
		// Start records in Dec 2025, then pay 8 days late every month Jan..Dec 2026 (12 payments).
		rows := []domain.Transaction{
			{ID: "open", AccountID: "card", Date: on(2025, 12, 1), Amount: money.New(-5000_00, "USD")},
		}
		for m := time.January; m <= time.December; m++ {
			rows = append(rows, payTx(fmt.Sprintf("p-%d", m), on(2026, m, 18), "USD", 220_00))
		}
		h := household(on(2026, 12, 22), -2000_00, nil, rows, nil, card)
		p, err := h.Payments(card)
		if err != nil {
			t.Fatal(err)
		}
		// Jan 10 .. Dec 10 (12 due dates) are each paid by the 18th of their own month; Jan 2027 is NOT done!
		var sum int64
		for m := time.January; m <= time.December; m++ {
			d := on(2026, m, 10)
			if done, _ := p.Done(d); !done {
				t.Errorf("2026-%02d-10 should be done", m)
			}
			paid, _ := p.PaidToward(d)
			sum += paid
			if paid != 220_00 {
				t.Errorf("2026-%02d-10 PaidFor=%d, want 22000", m, paid)
			}
		}
		if done, _ := p.Done(on(2027, 1, 10)); done {
			t.Errorf("2027-01-10 must NOT be done from Dec 18's late payment")
		}
		if sum != 12*220_00 {
			t.Errorf("total assigned=%d, want %d", sum, 12*220_00)
		}
	})

	t.Run("early payer (20 days before): complete records and starting in the middle", func(t *testing.T) {
		card := mkCard("USD", 10, 0, 220_00)
		// Complete records: purchase Oct 1 (Oct 10 is Unjudged because Oct 1 >= opens(Oct 10)=Sep 16),
		// pays 20 days early on Oct 20 (for Nov 10), Nov 20 (for Dec 10), Dec 20 (for Jan 10).
		complete := []domain.Transaction{
			{ID: "open", AccountID: "card", Date: on(2026, 10, 1), Amount: money.New(-2000_00, "USD")},
			payTx("p1", on(2026, 10, 20), "USD", 220_00),
			payTx("p2", on(2026, 11, 20), "USD", 220_00),
			payTx("p3", on(2026, 12, 20), "USD", 220_00),
		}
		// Starting in the middle: no opening transaction, only Nov 20 & Dec 20 payments.
		middle := []domain.Transaction{
			payTx("p2", on(2026, 11, 20), "USD", 220_00),
			payTx("p3", on(2026, 12, 20), "USD", 220_00),
		}
		for _, tc := range []struct {
			name string
			rows []domain.Transaction
			dues []time.Time
		}{
			{"complete records", complete, []time.Time{on(2026, 11, 10), on(2026, 12, 10), on(2027, 1, 10)}},
			{"records start in middle", middle, []time.Time{on(2026, 12, 10), on(2027, 1, 10)}},
		} {
			h := household(on(2026, 12, 22), -1200_00, nil, tc.rows, nil, card)
			p, err := h.Payments(card)
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range tc.dues {
				if done, _ := p.Done(d); !done {
					t.Errorf("%s: %s should be done (nothing shifts)", tc.name, d.Format(time.DateOnly))
				}
				if paidOn, _ := p.PaidOn(d); paidOn.IsZero() {
					t.Errorf("%s: %s should have PaidOn set", tc.name, d.Format(time.DateOnly))
				}
			}
		}
	})

	t.Run("day 31, StatementDay, yen, linked expense, refund and unsure credit in overlap zone", func(t *testing.T) {
		// Day 31 across leap Feb 29 (2028) + StatementDay = 20 + JPY (0 decimals).
		yenCard := mkCard("JPY", 31, 20, 15000)
		rows := []domain.Transaction{
			{ID: "open", AccountID: "card", Date: on(2028, 1, 1), Amount: money.New(-200000, "JPY"), Payee: "Shop"},
			// Jan 31 paid on time; Feb 29 missed; Mar 15 (before StatementDay=20, so Band 2 exclusively for Feb 29!) pays 5000;
			// Mar 25 (in overlap zone [Mar 21, Mar 30]) pays 10000 via linked bill expense -> finishes Feb 29 (15000), 0 for Mar 31!
			// Plus a refund (same payee Shop, 15000) and an unsure credit (15000) in the overlap zone: neither counts as payment!
			payTx("jan", on(2028, 1, 31), "JPY", 15000),
			payTx("feb-late-band2", on(2028, 3, 15), "JPY", 5000),
			{ID: "feb-late-linked", AccountID: "checking", BillAccountID: "card", Date: on(2028, 3, 25), Amount: money.New(-10000, "JPY")},
			{ID: "refund", AccountID: "card", Date: on(2028, 3, 26), Amount: money.New(15000, "JPY"), Payee: "Shop"},
			{ID: "unsure", AccountID: "card", Date: on(2028, 3, 27), Amount: money.New(15000, "JPY"), Desc: "Mystery"},
		}
		h := household(on(2028, 3, 29), -140000, nil, rows, nil, yenCard)
		p, err := h.Payments(yenCard)
		if err != nil {
			t.Fatal(err)
		}
		if done, _ := p.Done(on(2028, 1, 31)); !done {
			t.Error("Jan 31 should be done")
		}
		if done, _ := p.Done(on(2028, 2, 29)); !done {
			t.Error("Feb 29 (leap day) should be done from Mar 15 (5000) + Mar 25 linked expense (10000)")
		}
		if done, _ := p.Done(on(2028, 3, 31)); done {
			t.Error("Mar 31 must NOT be done (refund and unsure credit do not count, and Mar 25 finished Feb 29)")
		}
		if paid, _ := p.PaidToward(on(2028, 3, 31)); paid != 0 {
			t.Errorf("Mar 31 PaidFor=%d, want 0", paid)
		}
	})

	t.Run("no saved payment (MinPayment=0): first late payment goes whole to unpaid d(k)", func(t *testing.T) {
		anyCard := mkCard("USD", 10, 0, 0)
		rows := []domain.Transaction{
			{ID: "open", AccountID: "card", Date: on(2026, 10, 1), Amount: money.New(-900_00, "USD")},
			payTx("nov", on(2026, 11, 10), "USD", 100_00),
			payTx("late1", on(2026, 12, 18), "USD", 50_00),
		}
		h := household(on(2026, 12, 22), -750_00, nil, rows, nil, anyCard)
		p, _ := h.Payments(anyCard)
		if done, _ := p.Done(on(2026, 12, 10)); !done {
			t.Error("Dec 10 should be done from first late payment")
		}
		if done, _ := p.Done(on(2027, 1, 10)); done {
			t.Error("Jan 10 must NOT be done when only one late payment came in")
		}
		// A second payment in the same overlap zone goes whole to Jan 10.
		rows2 := append(rows, payTx("late2", on(2026, 12, 20), "USD", 30_00))
		h2 := household(on(2026, 12, 22), -720_00, nil, rows2, nil, anyCard)
		p2, _ := h2.Payments(anyCard)
		if paid, _ := p2.PaidToward(on(2026, 12, 10)); paid != 50_00 {
			t.Errorf("Dec 10 PaidFor=%d, want 5000", paid)
		}
		if paid, _ := p2.PaidToward(on(2027, 1, 10)); paid != 30_00 {
			t.Errorf("Jan 10 PaidFor=%d, want 3000", paid)
		}
		if paidOn, _ := p2.PaidOn(on(2027, 1, 10)); !paidOn.Equal(on(2026, 12, 20)) {
			t.Errorf("Jan 10 PaidOn=%s, want 2026-12-20", paidOn)
		}
	})

	t.Run("self-healing: marking a due date as paid or paying on/after due date ends shift", func(t *testing.T) {
		card := mkCard("USD", 10, 0, 220_00)
		baseRows := []domain.Transaction{
			payTx("nov", on(2026, 11, 8), "USD", 220_00),
			payTx("dec18", on(2026, 12, 18), "USD", 220_00),
		}
		// 1. Mark Dec 10 paid -> Dec 18 goes to Jan 10.
		hMark := household(on(2026, 12, 22), -900_00, map[string]bool{"card 12-10": true}, baseRows, nil, card)
		if done, _ := hMark.Done(card, on(2027, 1, 10)); !done {
			t.Error("marking Dec 10 paid should free Dec 18 for Jan 10")
		}
		// 2. Pay Jan 10 on Jan 10 -> next early payment Jan 20 goes to Feb 10.
		rowsHeal := append(baseRows,
			payTx("jan10", on(2027, 1, 10), "USD", 220_00),
			payTx("jan20", on(2027, 1, 20), "USD", 220_00),
		)
		hHeal := household(on(2027, 1, 25), -900_00, nil, rowsHeal, nil, card)
		pHeal, _ := hHeal.Payments(card)
		if done, _ := pHeal.Done(on(2027, 1, 10)); !done {
			t.Error("Jan 10 should be done")
		}
		if done, _ := pHeal.Done(on(2027, 2, 10)); !done {
			t.Error("Feb 10 should be done after Jan 10 healed the shift")
		}
		if paidOn, _ := pHeal.PaidOn(on(2027, 2, 10)); !paidOn.Equal(on(2027, 1, 20)) {
			t.Errorf("Feb 10 PaidOn=%s, want 2027-01-20", paidOn)
		}
	})

	t.Run("autopost item (booksItself) unchanged", func(t *testing.T) {
		loan := mkCard("USD", 10, 0, 220_00)
		loan.Type = domain.TypeLoan
		jan10 := on(2027, 1, 10)
		item := domain.Recurring{
			ID: "auto", Label: "Loan", AccountID: "checking",
			Amount: money.New(-220_00, "USD"), Cadence: domain.CadenceMonthly,
			NextDue: jan10, Autopost: true,
		}
		rows := []domain.Transaction{
			payTx("nov", on(2026, 11, 8), "USD", 220_00),
			payTx("late", on(2026, 12, 18), "USD", 440_00),
		}
		h := household(on(2026, 12, 22), -900_00, nil, rows, []domain.Recurring{item}, loan)
		if done, err := h.Done(loan, jan10); err != nil || done {
			t.Errorf("autopost Jan 10 should stay not done before app books it: done=%v err=%v", done, err)
		}
		if rest, err := h.Rest(bills.Bill{AccountID: "recurring:auto", AnchorAccountID: "card", Amount: money.New(220_00, "USD"), DueDate: jan10}); err != nil || rest.Amount != 220_00 {
			t.Errorf("autopost Jan 10 Rest=%v, want 22000, err=%v", rest, err)
		}
	})
}

// Fixed-seed random property test: across 250 random payment histories, the sum of money given to
// all due dates never exceeds total payment inflow, and nothing is ever given twice.
func TestRandomPaymentAssignmentConservesMoney(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261227, 991177))
	dueDays := []int{1, 5, 10, 15, 22, 28, 29, 30, 31}
	stmtDays := []int{0, 0, 1, 15, 20, 25, 31}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	for trial := range 250 {
		dueDay := dueDays[rng.IntN(len(dueDays))]
		stmtDay := stmtDays[rng.IntN(len(stmtDays))]
		minPay := int64(0)
		if rng.IntN(5) != 0 {
			minPay = int64((rng.IntN(50) + 1) * 1000)
		}
		card := domain.Account{
			ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
			DueDayOfMonth: dueDay, StatementDay: stmtDay,
			MinPayment: money.New(minPay, "USD"), OpeningBalance: money.New(-500000, "USD"),
		}
		today := start.AddDate(0, 0, 200+rng.IntN(400))
		var rows []domain.Transaction
		if rng.IntN(3) != 0 {
			rows = append(rows, domain.Transaction{
				ID: "open", AccountID: "card", Date: start.AddDate(0, 0, rng.IntN(20)),
				Amount: money.New(-500000, "USD"),
			})
		}
		var totalInflow int64
		nPays := rng.IntN(25)
		for i := range nPays {
			day := start.AddDate(0, 0, rng.IntN(int(today.Sub(start)/(24*time.Hour))+1))
			amt := int64((rng.IntN(80) + 1) * 500)
			totalInflow += amt
			rows = append(rows, domain.Transaction{
				ID: fmt.Sprintf("p-%d", i), AccountID: "card", TransferAccountID: "chk",
				TransferGroupID: fmt.Sprintf("g-%d", i), Date: day, Amount: money.New(amt, "USD"),
			})
		}
		marked := map[time.Time]bool{}
		for m := range 24 {
			d := bills.NextDue(dueDay, time.Date(2026, time.Month(1+m), 1, 0, 0, 0, 0, time.UTC))
			if rng.IntN(8) == 0 {
				marked[d] = true
			}
		}
		stated := int64(-200000)
		if rng.IntN(7) == 0 {
			stated = 0
		}
		known := rng.IntN(6) != 0
		p, err := NewPayments(card, rows, nil, stated, known, today, func(d time.Time) (bool, error) {
			return marked[d], nil
		})
		if err != nil {
			t.Fatalf("trial %d: NewPayments: %v", trial, err)
		}
		var assignedSum int64
		for m := -2; m <= 30; m++ {
			d := bills.NextDue(dueDay, time.Date(2026, time.Month(1+m), 1, 0, 0, 0, 0, time.UTC))
			paid, err := p.PaidToward(d)
			if err != nil {
				t.Fatalf("trial %d due %s: PaidFor: %v", trial, d, err)
			}
			if paid < 0 {
				t.Fatalf("trial %d due %s: negative PaidFor %d", trial, d, paid)
			}
			assignedSum += paid
			paidOn, err := p.PaidOn(d)
			if err != nil {
				t.Fatalf("trial %d due %s: PaidOn: %v", trial, d, err)
			}
			if !paidOn.IsZero() {
				onWin, err := p.On(d)
				if err != nil {
					t.Fatalf("trial %d due %s: On: %v", trial, d, err)
				}
				if paidOn.Before(previous(dueDay, previous(dueDay, d))) || paidOn.After(onWin.To) {
					t.Fatalf("trial %d due %s: PaidOn %s outside [%s, %s]", trial, d, paidOn, onWin.From, onWin.To)
				}
				if paid == 0 || (minPay > 0 && paid < minPay) {
					t.Fatalf("trial %d due %s: PaidOn=%s but PaidFor=%d < minPay=%d", trial, d, paidOn, paid, minPay)
				}
			}
		}
		if assignedSum > totalInflow {
			t.Fatalf("trial %d: assignedSum(%d) > totalInflow(%d) — money was counted twice!", trial, assignedSum, totalInflow)
		}
		if assignedSum != totalInflow {
			t.Fatalf("trial %d: assignedSum(%d) != totalInflow(%d) — money was lost!", trial, assignedSum, totalInflow)
		}
	}
}

// The app books a bill only in the currency of the account that pays it, and one that it cannot book holds up those after it
// until somebody deals with it.
func TestTheAppBooksOnlyWhatItCan(t *testing.T) {
	due := time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC)
	loan := domain.Account{ID: "loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", DueDayOfMonth: 14, MinPayment: money.New(220_00, "USD")}
	item := domain.Recurring{ID: "x", Label: "x", AccountID: "checking", PaysAccountID: "loan", Amount: money.New(-220_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: due, Autopost: true}
	euro := item
	euro.PastAmounts = []domain.PastAmount{{Until: due, Amount: money.New(-200_00, "EUR")}}
	for why, c := range map[string]struct {
		item         domain.Recurring
		dealt        bool
		archived     bool
		march, april bool
	}{
		"in its currency":        {item: item, march: true, april: true},
		"March was in euros":     {item: euro},
		"March is dealt with":    {item: euro, dealt: true, march: true, april: true},
		"the account is archive": {item: item, archived: true},
	} {
		h := household(due.AddDate(0, 1, 5), -900_00, map[string]bool{"recurring:x 03-14": c.dealt}, nil, []domain.Recurring{c.item}, loan)
		if c.archived {
			h.Accounts = h.Accounts[:1]
		}
		for month, want := range []bool{c.march, c.april} {
			got, err := h.itself(bills.Bill{AccountID: "recurring:x", DueDate: due.AddDate(0, month, 0)})
			if err != nil || got != want {
				t.Errorf("%s: the app books month %d: %v, %v", why, 3+month, got, err)
			}
		}
	}
}

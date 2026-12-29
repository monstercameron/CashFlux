// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package credit_test

import (
	"cmp"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/credit"
)

func on(month time.Month, day int) time.Time {
	return time.Date(2025, month, day, 0, 0, 0, 0, time.UTC)
}

func cameIn(id, name string, month time.Month, day int, cents int64) credit.Credit {
	return credit.Credit{TransactionID: id, Name: name, Day: on(month, day), Amount: usd(cents)}
}

func TestTheNextDueDate(t *testing.T) {
	doubt := []credit.Credit{cameIn("e1", "Corner Shop", time.December, 21, 50_00)}
	for _, test := range []struct {
		name      string
		card      credit.Card
		want, not string
	}{
		{"paid before today, due today", credit.Card{Due: on(time.December, 22), DuePaid: true, PaidOn: on(time.December, 2)}, "Paid Dec 2, due today", "not paid yet"},
		{"paid yesterday", credit.Card{Due: on(time.December, 30), DuePaid: true, PaidOn: on(time.December, 21)}, "Paid yesterday, due Dec 30", "on yesterday"},
		{"marked without an entry", credit.Card{Due: on(time.December, 22), DuePaid: true}, "Marked as paid, due today", "Jan 1"},
		{"due today", credit.Card{Due: on(time.December, 22)}, "Due today, not paid yet", "Next payment"},
		{"due today, with money nobody explained", credit.Card{Due: on(time.December, 22), DueUnsure: doubt}, "Next payment due today", "not paid yet"},
		{"nothing owed, and a payment the app books", credit.Card{Due: on(time.December, 22), DueLeast: new(usd(0)), Limit: usd(500_00), State: credit.Within}, "a payment is still recorded automatically today", "$0 due"},
		{"a balance nobody can work out", credit.Card{Due: on(time.December, 22), State: credit.Unbalanced}, "Due today, not paid yet", "Nothing owed"},
		{"what came in", credit.Card{Due: on(time.December, 22), DueUnsure: doubt}, "We can't tell if this was a payment or a refund: Corner Shop, $50, yesterday", "Marked"},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.card.AccountID, test.card.Name, test.card.State, test.card.Owed = "one", "One Card", cmp.Or(test.card.State, credit.NoLimit), usd(80_00)
			if test.card.State != credit.NoLimit {
				test.card.Owed = usd(0)
			}
			s := open(t, changed(t, "", func(p *credit.Page) { p.Cards, p.Payments = []credit.Card{test.card}, credit.Payments{} }), "")
			s.WaitFor(test.want, has(s, test.want))
			if strings.Contains(s.Text(), test.not) {
				t.Errorf("says %q", test.not)
			}
			if len(test.card.DueUnsure) > 0 && !leadsTo(s, "/transactions?open=e1") {
				t.Error("nothing leads to the money that came in")
			}
		})
	}
}

func TestDueDatesNobodyCanTell(t *testing.T) {
	line := credit.CardPayments{AccountID: "one", Name: "One Card", HasDay: true, Unsure: []credit.Unsure{
		{Due: on(time.November, 5), Credits: []credit.Credit{cameIn("e2", "", time.November, 3, 40_00)}},
		{Due: on(time.October, 5), Credits: []credit.Credit{cameIn("e1", "Corner Shop", time.October, 1, 50_00)}},
	}}
	s := open(t, changed(t, "", func(p *credit.Page) {
		p.Payments = credit.Payments{Unsure: 2, Cards: []credit.CardPayments{line}}
	}), "")
	s.WaitFor("how many there are", has(s, "We can't tell for 2 due dates"))
	s.WaitFor("the last of them", has(s, "We can't tell if these 2 were payments or refunds. The last one: $40, Nov 3"))
	if strings.Contains(s.Text(), "0 of 0") || strings.Contains(s.Text(), "No due dates to check yet") {
		t.Error("speaks as if there was nothing to check")
	}
	if href := "/transactions?account=one&from=2025-10-01&to=2025-11-03"; !leadsTo(s, href) {
		t.Errorf("nothing leads to %s", href)
	}
}

func TestAMissingPaymentComesBeforeWhatNobodyCanTell(t *testing.T) {
	line := credit.CardPayments{AccountID: "one", Name: "One Card", HasDay: true, Paid: 2, Judged: 3,
		Missed: []credit.Missed{{Due: on(time.August, 5), From: on(time.July, 16), To: on(time.August, 10)}},
		After:  []credit.After{{Due: on(time.October, 5), Booked: on(time.October, 6), Days: 1}, {Due: on(time.September, 5), Booked: on(time.September, 9), Days: 4}},
		Unsure: []credit.Unsure{{Due: on(time.November, 5), Credits: []credit.Credit{cameIn("e2", "Corner Shop", time.November, 3, 40_00)}}}}
	s := open(t, changed(t, "", func(p *credit.Page) {
		p.Payments = credit.Payments{Months: 5, Paid: 2, Judged: 3, Unsure: 1, Cards: []credit.CardPayments{line}}
	}), "")
	for _, want := range []string{"No payment found for Aug 5", "2 payments recorded after the due date, the last one 1 day after Oct 5",
		"We can't tell if this was a payment or a refund: Corner Shop, $40, Nov 3"} {
		s.WaitFor(want, has(s, want))
	}
	for _, href := range []string{"/transactions?account=one&from=2025-07-16&to=2025-08-10", "/transactions?open=e2"} {
		if !leadsTo(s, href) {
			t.Errorf("nothing leads to %s", href)
		}
	}
}

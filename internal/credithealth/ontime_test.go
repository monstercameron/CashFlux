// SPDX-License-Identifier: MIT

package credithealth_test

import (
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/credithealth"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func on(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func TestPaymentsJudgeEachDueDate(t *testing.T) {
	// The bills of April, May and June are judged. Amounts are money into the card.
	now := on(time.July, 10)
	type row struct {
		at     time.Time
		amount int64
	}
	spent := row{on(time.January, 5), -100000}
	monthly := []row{spent, {on(time.April, 10), 5000}, {on(time.May, 10), 5000}, {on(time.June, 10), 5000}}
	cases := []struct {
		name         string
		due, closing int
		rows         []row
		paid, judged int
	}{
		{"paid each month", 15, 0, monthly, 3, 3},
		{"purchases are not payments", 15, 0, []row{spent, {on(time.April, 15), -5000}, {on(time.May, 15), -5000}, {on(time.June, 15), -5000}}, 0, 3},
		{"paid eleven days early", 21, 0, monthly, 3, 3},
		{"due on the 1st, paid at the end of the month before", 1, 0, []row{spent, {on(time.March, 28), 5000}, {on(time.April, 28), 5000}, {on(time.May, 28), 5000}}, 3, 3},
		{"due on the 31st, booked on the 2nd", 31, 0, []row{spent, {on(time.May, 2), 5000}, {on(time.June, 2), 5000}, {on(time.July, 2), 5000}}, 3, 3},
		{"one bill missed", 15, 0, []row{spent, {on(time.April, 10), 5000}, {on(time.June, 10), 5000}}, 2, 3},
		{"two payments for one bill do not cover the next", 15, 0, []row{spent, {on(time.April, 10), 5000}, {on(time.April, 12), 5000}, {on(time.June, 10), 5000}}, 2, 3},
		{"always ten days late, as the statement day shows", 15, 28, []row{spent, {on(time.April, 25), 5000}, {on(time.May, 25), 5000}, {on(time.June, 25), 5000}}, 0, 3},
		{"a new card", 15, 0, []row{{on(time.May, 25), -100000}, {on(time.June, 10), 5000}}, 1, 1},
		{"paid off in April", 15, 0, []row{spent, {on(time.April, 10), 100000}}, 1, 1},
		{"nothing recorded", 15, 0, nil, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// The answer is the same whichever sign the account stores a debt with.
			for _, stored := range []domain.LiabilitySign{domain.LiabilityNegativeOwed, domain.LiabilityPositiveOwed} {
				card := makeCard("card", "Card", 1000000, 12, c.due, 0)
				card.LiabilitySign, card.StatementDay = stored, c.closing
				var rows []domain.Transaction
				balance := int64(0)
				for _, r := range c.rows {
					amount := r.amount * card.InflowSign()
					made := makeTxn("card", r.at, amount)
					made.TransferAccountID = map[bool]string{true: "checking"}[r.amount > 0]
					rows = append(rows, made)
					balance += amount
				}
				got := credithealth.Payments([]domain.Account{card}, rows, map[string]int64{"card": balance}, now)
				if got.Paid != c.paid || got.Judged != c.judged {
					t.Errorf("%s: %d of %d paid in time, want %d of %d", stored, got.Paid, got.Judged, c.paid, c.judged)
				}
			}
		})
	}
}

func TestOneMissedCardIsNotHiddenByAnother(t *testing.T) {
	now := on(time.July, 10)
	good, bad := makeCard("good", "Good", 100000, 12, 15, 0), makeCard("bad", "Bad", 100000, 12, 15, 0)
	rows := []domain.Transaction{makeTxn("good", on(time.January, 5), -50000), makeTxn("bad", on(time.January, 5), -50000)}
	for _, month := range []time.Month{time.April, time.May, time.June} {
		rows = append(rows, makeTxn("good", on(month, 10), 5000))
	}
	got := credithealth.Payments([]domain.Account{good, bad}, rows, map[string]int64{"good": -35000, "bad": -50000}, now)
	if got.Score() != 50 {
		t.Errorf("score = %d (%+v), want 50", got.Score(), got)
	}
}

func TestCorrectionsAreNotPayments(t *testing.T) {
	now := on(time.July, 10)
	card := makeCard("card", "Card", 100000, 12, 15, 0)
	checkpoint := makeTxn("card", on(time.May, 14), 5000)
	checkpoint.BalanceCheckpointAt = checkpoint.Date
	matched := makeTxn("card", on(time.June, 14), 5000)
	checkpoint.TransferAccountID, matched.TransferAccountID = "", ""
	matched.ID = "reconcile-adjust-1"
	// A payment that is only recorded on the checking account still counts.
	linked := domain.Transaction{ID: "l", AccountID: "checking", BillAccountID: "card", Date: on(time.April, 14), Amount: money.New(-5000, "USD")}
	rows := []domain.Transaction{makeTxn("card", on(time.January, 5), -50000), checkpoint, matched, linked}
	got := credithealth.Payments([]domain.Account{card}, rows, map[string]int64{"card": -40000}, now)
	if got.Paid != 1 || got.Judged != 3 {
		t.Errorf("got %+v, want 1 of 3", got)
	}
}

// A refund is no payment, and money that nothing explains decides nothing.
func TestMoneyThatIsNoPayment(t *testing.T) {
	now := on(time.July, 10)
	card := makeCard("card", "Card", 100000, 12, 15, 0)
	buy, refund, unsure := makeTxn("card", on(time.January, 5), -50000), makeTxn("card", on(time.May, 14), 5000), makeTxn("card", on(time.June, 14), 5000)
	refund.TransferAccountID, unsure.TransferAccountID = "", ""
	buy.Payee, refund.Payee, unsure.Payee = "Shoe Shop", "Shoe Shop", "Somebody else"
	later := makeTxn("card", on(time.July, 11), 45000)
	rows := []domain.Transaction{buy, makeTxn("card", on(time.April, 14), 5000), refund, unsure, later}
	got := credithealth.Payments([]domain.Account{card}, rows, map[string]int64{"card": -35000}, now) // what is entered for tomorrow is not in it
	if got.Paid != 1 || got.Judged != 2 {
		t.Errorf("got %+v, want 1 of 2", got)
	}
}

// Five days after the end of June are not over yet on July 3.
func TestADueDateThatMayStillBePaid(t *testing.T) {
	card := makeCard("card", "Card", 100000, 12, 30, 0)
	rows := []domain.Transaction{makeTxn("card", on(time.January, 5), -50000)}
	for day, want := range map[int]int{3: 2, 6: 3} {
		if got := credithealth.Payments([]domain.Account{card}, rows, map[string]int64{"card": -50000}, on(time.July, day)); got.Judged != want {
			t.Errorf("July %d: %+v, want %d judged", day, got, want)
		}
	}
}

func TestACardThatCannotBeAddedUpIsNotJudged(t *testing.T) {
	card := makeCard("card", "Card", 100000, 12, 15, 0)
	for name, rows := range map[string][]domain.Transaction{
		"balance": nil,
		"later":   {makeTxn("card", on(time.July, 11), 5)},
		"rows":    {makeTxn("card", on(time.May, 11), math.MaxInt64), makeTxn("card", on(time.May, 12), math.MaxInt64)},
	} {
		if got := credithealth.Payments([]domain.Account{card}, rows, map[string]int64{"card": math.MinInt64}, on(time.July, 10)); got.Judged != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestConfirmingABalanceDoesNotMakeACardNew(t *testing.T) {
	card := makeCard("card", "Card", 100000, 0, 15, 0) // the balance was confirmed today
	rows := []domain.Transaction{makeTxn("card", baseNow.AddDate(0, -42, 0), -5000)}
	got := credithealth.Evaluate(credithealth.Inputs{Accounts: []domain.Account{card}, Balances: map[string]int64{"card": -5000}, Transactions: rows, Now: baseNow})
	if got.AgeScore != 50 {
		t.Errorf("age score = %d, want 50 for a card in use for 42 months", got.AgeScore)
	}
}

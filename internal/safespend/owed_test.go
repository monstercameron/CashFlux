// SPDX-License-Identifier: MIT

package safespend

import (
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func march(day int) time.Time { return time.Date(2026, 3, day, 0, 0, 0, 0, time.UTC) }

// Late bills are taken off, paid ones and those charged to a card are not (#537).
func TestOwe(t *testing.T) {
	accounts := []domain.Account{
		{ID: "checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"},
		{ID: "visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD", DueDayOfMonth: 25, MinPayment: money.New(3500, "USD")},
	}
	item := func(id, account string, cadence domain.RecurringCadence, day int) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, AccountID: account, Amount: money.New(-1000, "USD"), Cadence: cadence, NextDue: march(day)}
	}
	recurring := []domain.Recurring{
		item("late", "checking", domain.CadenceMonthly, 10),
		item("late twice", "", domain.CadenceWeekly, 6), // the 6th and the 13th have passed, the 20th and the 27th come
		item("paid", "checking", domain.CadenceMonthly, 24),
		item("last day", "checking", domain.CadenceMonthly, 31),
		item("on the card", "visa", domain.CadenceMonthly, 22),
		item("late on the card", "visa", domain.CadenceMonthly, 12),
	}
	settled := func(id string, due time.Time) (bool, error) {
		return id == bills.RecurringBill("paid") && due.Equal(march(24)), nil
	}
	owed, err := Owe(accounts, recurring, nil, settled, march(18))
	if err != nil {
		t.Fatal(err)
	}
	names := func(list []bills.Bill) (out []string) {
		for _, bill := range list {
			out = append(out, bill.AccountID+" "+bill.DueDate.Format("02"))
		}
		slices.Sort(out)
		return out
	}
	if got, want := names(owed.Late), []string{"recurring:late 10", "recurring:late twice 06"}; !slices.Equal(got, want) {
		t.Errorf("late: %q, want %q", got, want)
	}
	if got, want := names(owed.Open), []string{"recurring:last day 31", "recurring:late twice 20", "recurring:late twice 27", "visa 25"}; !slices.Equal(got, want) {
		t.Errorf("open: %q, want %q", got, want)
	}
	broken := errors.New("unreadable")
	if _, err := Owe(accounts, recurring, nil, func(string, time.Time) (bool, error) { return false, broken }, march(18)); !errors.Is(err, broken) {
		t.Errorf("what is paid cannot be read: %v", err)
	}
}

// The sample household has not paid its gym, 50 dollars due on the 3rd, and nothing else is late.
func TestTheLateBillsOfTheSampleHousehold(t *testing.T) {
	for _, now := range []time.Time{
		march(1), march(3), march(4), march(18), march(31),
		time.Date(2028, time.February, 29, 0, 0, 0, 0, time.UTC), time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC),
	} {
		lateInTheSample(t, now)
	}
}

func lateInTheSample(t *testing.T, today time.Time) {
	t.Helper()
	var want int64
	count := 0
	if today.Day() > 3 {
		want, count = 5000, 1
	}
	sample := store.SampleDatasetAt(today)
	h := Household{
		Accounts: sample.Accounts, Transactions: sample.Transactions, Recurring: sample.Recurring, Goals: sample.Goals, Today: today,
		Rates:   currency.Rates{Base: sample.Settings.BaseCurrency, Rates: sample.Settings.FXRates},
		Settled: bills.SettledBy(nil, sample.TxnLinks, func(string) (bool, error) { return false, nil }),
	}
	owed, err := Owe(h.Accounts, h.Recurring, h.Transactions, h.Settled, h.Today)
	if err != nil || len(owed.Late) != count {
		t.Fatalf("on %s: %d are late, %v", today.Format(time.DateOnly), len(owed.Late), err)
	}
	got, err := h.Answer()
	if err != nil || got.Late != want || got.Left != got.Cash-want-got.Bills-got.Goals {
		t.Errorf("on %s: %+v, %v", today.Format(time.DateOnly), got, err)
	}
}

// The lines of the explanation add up to the cash, to the cent, whatever the amounts are.
func TestTheLinesAddUpToTheCash(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 37))
	for range 2000 {
		p := Parts{Cash: random.Int64N(1e9) - 1e8, Late: random.Int64N(1e8), Bills: random.Int64N(1e9), Goals: random.Int64N(1e8)}
		if random.IntN(4) == 0 {
			p.Cash = p.Late + p.Bills + p.Goals
		}
		verdict, left, lacking, err := p.Judge()
		if err != nil || left+p.Late+p.Bills+p.Goals != p.Cash {
			t.Fatalf("%+v: %d is left, %v", p, left, err)
		}
		if (verdict == Free) != (left > 0) || (verdict == Short) != (p.Late+p.Bills > p.Cash) || (lacking == 0) != (left >= 0) {
			t.Fatalf("%+v: %s, %d left, %d missing", p, verdict, left, lacking)
		}
	}
	if _, _, _, err := (Parts{Late: math.MaxInt64, Bills: 1}).Judge(); err == nil {
		t.Error("a total that does not fit was not refused")
	}
}

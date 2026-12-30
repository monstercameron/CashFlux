// SPDX-License-Identifier: MIT

package safespend

import (
	"errors"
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
	owed, err := Owe(accounts, recurring, settled, march(18), currency.Rates{})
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
	if _, err := Owe(accounts, recurring, func(string, time.Time) (bool, error) { return false, broken }, march(18), currency.Rates{}); !errors.Is(err, broken) {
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
	owed, err := Owe(h.Accounts, h.Recurring, h.Settled, h.Today, currency.Rates{})
	if err != nil || len(owed.Late) != count {
		t.Fatalf("on %s: %d are late, %v", today.Format(time.DateOnly), len(owed.Late), err)
	}
	got, err := h.Answer()
	if err != nil || got.Late != want || got.Left != got.Cash-want-got.Bills-got.Aside-got.Goals {
		t.Errorf("on %s: %+v, %v", today.Format(time.DateOnly), got, err)
	}
}

// A minimum payment whose day has passed is still taken off (#765): one that is missing as late, and one
// that can still be booked, or of which a part came in, as a bill.
func TestThePaymentsOfDebtsThatAreBehind(t *testing.T) {
	behind := []bills.Bill{
		{AccountID: "visa", Amount: money.New(2000, "USD"), DueDate: march(9), DaysUntil: -9},
		{AccountID: "loan", Amount: money.New(500, "USD"), DueDate: march(15), DaysUntil: -3, Waiting: true},
	}
	h := Household{Today: march(18), Settled: func(string, time.Time) (bool, error) { return false, nil },
		Recurring: []domain.Recurring{
			{ID: "late", Label: "late", Amount: money.New(-1000, "USD"), Cadence: domain.CadenceMonthly, NextDue: march(12)},
			{ID: "rent", Label: "rent", Amount: money.New(-9000, "USD"), Cadence: domain.CadenceMonthly, NextDue: march(30)}},
		Behind: func([]domain.Account) ([]bills.Bill, error) { return behind, nil }}
	owed, err := h.Owed()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, bill := range owed.All() {
		got = append(got, bill.AccountID)
	}
	if want := []string{"visa", "recurring:late", "loan", "recurring:rent"}; len(owed.Late) != 2 || !slices.Equal(got, want) {
		t.Errorf("%d are late of %q, want 2 of %q", len(owed.Late), got, want)
	}
	broken := errors.New("unreadable")
	h.Behind = func([]domain.Account) ([]bills.Bill, error) { return nil, broken }
	if _, err := h.Owed(); !errors.Is(err, broken) {
		t.Error(err)
	}
}

// R7-S8-1: Next lists unpaid cash-paid bills in the 7 days after Until(today).
func TestNextAfterPeriod(t *testing.T) {
	dec := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	jan := func(d int) time.Time { return time.Date(2027, 1, d, 0, 0, 0, 0, time.UTC) }
	accounts := []domain.Account{
		{ID: "checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"},
		{ID: "visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD"},
	}
	item := func(id, acct string, due time.Time) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, AccountID: acct, Amount: money.New(-90000, "USD"), Cadence: domain.CadenceMonthly, NextDue: due}
	}
	h := Household{
		Accounts: accounts,
		Recurring: []domain.Recurring{
			item("this-month", "checking", dec(31)),
			item("rent", "checking", jan(1)),
			item("paid", "checking", jan(2)),
			item("on-card", "visa", jan(3)),
			item("day-seven", "checking", jan(7)),
			item("day-eight", "checking", jan(8)),
		},
		Settled: func(id string, due time.Time) (bool, error) {
			return id == bills.RecurringBill("paid") && due.Equal(jan(2)), nil
		},
		Today: dec(27),
	}
	got, err := h.Next()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, b := range got {
		ids = append(ids, b.AccountID+" "+b.DueDate.Format("2006-01-02"))
	}
	want := []string{"recurring:rent 2027-01-01", "recurring:day-seven 2027-01-07"}
	if !slices.Equal(ids, want) {
		t.Errorf("Next() = %q, want %q", ids, want)
	}
}

// SPDX-License-Identifier: MIT

package repay

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

func entry(id string, on time.Time, amount int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "loan", Date: on, Amount: money.New(amount, "USD")}
}

// paid is a payment that came from another account.
func paid(id string, on time.Time, amount int64) domain.Transaction {
	row := entry(id, on, amount)
	row.TransferAccountID = "checking"
	return row
}

func payments(t *testing.T, account domain.Account, stated int64, rows ...domain.Transaction) *Payments {
	t.Helper()
	p, err := NewPayments(account, rows, stated, true, day(2026, 6, 20), nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWindowOfADueDate(t *testing.T) {
	account := loan(20, 5000)
	p := payments(t, account, -100000, entry("start", day(2026, 1, 1), -100000))
	got, err := p.On(day(2026, 6, 15))
	if err != nil || !got.From.Equal(day(2026, 5, 21)) || !got.To.Equal(day(2026, 6, 20)) {
		t.Errorf("%+v, %v", got, err)
	}
	account.StatementDay = 25
	p = payments(t, account, -100000)
	if got, _ = p.On(day(2026, 6, 15)); !got.From.Equal(day(2026, 5, 26)) {
		t.Errorf("after the statement: %+v", got)
	}
	// A statement day right after the due date closes before the days of grace are over.
	account.StatementDay = 17
	p = payments(t, account, -100000)
	if got, _ = p.On(day(2026, 6, 15)); !got.From.Equal(day(2026, 5, 21)) {
		t.Errorf("after the days of grace: %+v", got)
	}
}

func TestVerdicts(t *testing.T) {
	start := entry("start", day(2026, 1, 1), -100000)
	due := day(2026, 5, 15)
	linked := domain.Transaction{ID: "bill", AccountID: "checking", BillAccountID: "loan", Date: day(2026, 5, 14), Amount: money.New(-5000, "USD")}
	checkpoint := entry("reconcile-adjust-x", day(2026, 5, 10), 5000)
	for name, c := range map[string]struct {
		stated int64
		rows   []domain.Transaction
		due    time.Time
		want   Verdict
		amount int64
	}{
		"paid":               {-95000, []domain.Transaction{start, paid("a", day(2026, 5, 12), 5000)}, due, Paid, 5000},
		"posted late":        {-95000, []domain.Transaction{start, paid("a", day(2026, 5, 20), 5000)}, due, Paid, 5000},
		"after the grace":    {-95000, []domain.Transaction{start, paid("a", day(2026, 5, 21), 5000)}, due, Missed, 0},
		"in two parts":       {-95000, []domain.Transaction{start, paid("a", day(2026, 5, 2), 2000), paid("b", day(2026, 5, 12), 3000)}, due, Paid, 5000},
		"linked bill":        {-100000, []domain.Transaction{start, linked}, due, Paid, 5000},
		"a refund":           {-95000, []domain.Transaction{start, entry("back", day(2026, 5, 12), 5000)}, due, Missed, 0},
		"a correction":       {-95000, []domain.Transaction{start, checkpoint}, due, Missed, 0},
		"missed":             {-100000, []domain.Transaction{start}, due, Missed, 0},
		"nothing was owed":   {0, []domain.Transaction{entry("start", day(2026, 1, 1), 0)}, due, Unjudged, 0},
		"owed only later":    {-3000, []domain.Transaction{entry("start", day(2026, 1, 1), 0), entry("buy", day(2026, 6, 1), -3000)}, due, Unjudged, 0},
		"before the records": {-100000, []domain.Transaction{entry("start", day(2026, 5, 1), -100000)}, due, Unjudged, 0},
		"no records":         {-100000, nil, due, Unjudged, 0},
		"still time":         {-100000, []domain.Transaction{start}, day(2026, 7, 15), Unjudged, 0},
		"a payment to come":  {-100000, []domain.Transaction{start, paid("a", day(2026, 7, 10), 5000)}, day(2026, 7, 15), Unjudged, 0},
		"of another account": {-100000, []domain.Transaction{start, {AccountID: "other", Date: due, Amount: money.New(9, "USD")}}, due, Missed, 0},
	} {
		got, err := payments(t, loan(20, 5000), c.stated, c.rows...).On(c.due)
		if err != nil || got.Verdict != c.want || got.Amount != c.amount {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

func TestADebtStoredAsAPositiveNumber(t *testing.T) {
	account := loan(20, 5000)
	account.OpeningBalance = money.New(100000, "USD")
	if reconcile.ConventionFor(account) != reconcile.PositiveOwed {
		t.Skip("old card balances were converted")
	}
	p := payments(t, account, -95000, entry("start", day(2026, 1, 1), 0), paid("a", day(2026, 5, 12), -5000))
	if got, err := p.On(day(2026, 5, 15)); err != nil || got.Verdict != Paid || got.Amount != 5000 {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestADueDateSomebodyMarkedAsPaid(t *testing.T) {
	due := day(2026, 5, 15)
	p, err := NewPayments(loan(20, 5000), []domain.Transaction{entry("start", day(2026, 1, 1), -100000)}, -100000, true, day(2026, 6, 20),
		func(d time.Time) (bool, error) { return d.Equal(due), nil })
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.On(due); got.Verdict != Paid || err != nil {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err := p.On(day(2026, 4, 15)); got.Verdict != Missed || err != nil {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestPast(t *testing.T) {
	account := loan(20, 5000)
	account.DueDayOfMonth = 31
	p := payments(t, account, -90000, entry("start", day(2026, 1, 1), -100000), paid("a", day(2026, 5, 30), 5000), paid("b", day(2026, 3, 2), 5000))
	got, err := p.Past(4)
	if err != nil || len(got) != 4 {
		t.Fatalf("%v, %v", got, err)
	}
	for i, want := range []struct {
		day     time.Time
		verdict Verdict
	}{{day(2026, 5, 31), Paid}, {day(2026, 4, 30), Missed}, {day(2026, 3, 31), Missed}, {day(2026, 2, 28), Paid}} {
		if !got[i].Day.Equal(want.day) || got[i].Verdict != want.verdict {
			t.Errorf("%d: %+v, want %+v", i, got[i], want)
		}
	}
	account.DueDayOfMonth = 0
	if got, err := payments(t, account, -1).Past(12); got != nil || err != nil {
		t.Errorf("without a payment day: %v, %v", got, err)
	}
}

func TestPaymentsThatCannotBeRead(t *testing.T) {
	if _, err := NewPayments(loan(20, 1), nil, math.MinInt64, true, day(2026, 6, 20), nil); err == nil {
		t.Error("a balance that has no opposite was taken")
	}
	broken := errors.New("broken")
	p, err := NewPayments(loan(20, 1), nil, -5, true, day(2026, 6, 20), func(time.Time) (bool, error) { return false, broken })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Past(1); !errors.Is(err, broken) {
		t.Error(err)
	}
	huge := payments(t, loan(20, 1), -5, paid("a", day(2026, 5, 15), math.MaxInt64), paid("b", day(2026, 5, 15), math.MaxInt64))
	if _, err := huge.On(day(2026, 5, 15)); err == nil {
		t.Error("payments that do not fit were added up")
	}
}

// SPDX-License-Identifier: MIT

package repay

import (
	"errors"
	"math"
	"slices"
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

// from is an entry with somebody.
func from(id, payee string, on time.Time, amount int64) domain.Transaction {
	row := entry(id, on, amount)
	row.Payee = payee
	return row
}

func payments(t *testing.T, account domain.Account, stated int64, rows ...domain.Transaction) *Payments {
	t.Helper()
	p, err := NewPayments(account, rows, nil, stated, true, day(2026, 6, 20), nil)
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
		"a refund":           {-95000, []domain.Transaction{start, from("shoes", "SHOE SHOP #12", day(2026, 4, 2), -5000), from("back", "Shoe Shop", day(2026, 5, 12), 5000)}, due, Missed, 0},
		"part of a refund":   {-95000, []domain.Transaction{start, from("shoes", "Shoe Shop", day(2026, 5, 12), -5000), from("back", "Shoe Shop", day(2026, 5, 12), 1)}, due, Missed, 0},
		"a payment and more": {-95000, []domain.Transaction{start, entry("in", day(2026, 5, 11), 9), paid("a", day(2026, 5, 12), 5000)}, due, Paid, 5000},
		"not explained":      {-95000, []domain.Transaction{start, entry("in", day(2026, 5, 12), 5000)}, due, Unsure, 0},
		"more than bought":   {-95000, []domain.Transaction{start, from("interest", "The Bank", day(2026, 5, 1), -1900), from("in", "The Bank", day(2026, 5, 12), 5000)}, due, Unsure, 0},
		"bought only later":  {-95000, []domain.Transaction{start, from("in", "Shoe Shop", day(2026, 5, 12), 5000), from("shoes", "Shoe Shop", day(2026, 5, 13), -5000)}, due, Unsure, 0},
		"in for nothing":     {5000, []domain.Transaction{entry("start", day(2026, 1, 1), 0), entry("in", day(2026, 5, 12), 5000)}, due, Unjudged, 0},
		"in for the next":    {-95000, []domain.Transaction{start, entry("in", day(2026, 5, 21), 5000)}, due, Missed, 0},
		"days left":          {-100000, []domain.Transaction{start}, day(2026, 6, 15), Waiting, 0},
		"days left, unsure":  {-95000, []domain.Transaction{start, entry("in", day(2026, 6, 18), 5000)}, day(2026, 6, 15), Unsure, 0},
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

func TestTheDaysAreOverOnTheSixth(t *testing.T) {
	for today, want := range map[int]Verdict{15: Unjudged, 16: Waiting, 20: Waiting, 21: Missed} {
		p, err := NewPayments(loan(20, 5000), []domain.Transaction{entry("start", day(2026, 1, 1), -100000)}, nil, -100000, true, day(2026, 6, today), nil)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := p.On(day(2026, 6, 15)); err != nil || got.Verdict != want {
			t.Errorf("on the %dth: %s, want %s, %v", today, got.Verdict, want, err)
		}
	}
}

func TestWhenAPaymentWasBooked(t *testing.T) {
	due := day(2026, 5, 15)
	start := entry("start", day(2026, 1, 1), -100000)
	for name, c := range map[string]struct {
		rows   []domain.Transaction
		booked time.Time
		after  int
	}{
		"early":        {[]domain.Transaction{start, paid("a", day(2026, 5, 2), 5000)}, day(2026, 5, 2), 0},
		"on the day":   {[]domain.Transaction{start, paid("a", due, 5000)}, due, 0},
		"three later":  {[]domain.Transaction{start, paid("a", day(2026, 5, 18), 5000)}, day(2026, 5, 18), 3},
		"in two parts": {[]domain.Transaction{start, paid("b", day(2026, 5, 18), 2000), paid("a", day(2026, 5, 14), 3000)}, day(2026, 5, 14), 0},
		"none":         {[]domain.Transaction{start}, time.Time{}, 0},
	} {
		got, err := payments(t, loan(20, 5000), -95000, c.rows...).On(due)
		if err != nil || !got.Booked.Equal(c.booked) || got.DaysAfter() != c.after {
			t.Errorf("%s: booked %v, %d days after, %v", name, got.Booked, got.DaysAfter(), err)
		}
	}
}

func TestMoneyThatNothingExplainsIsNamed(t *testing.T) {
	named := from("x", " Someone ", day(2026, 5, 12), 5000)
	noted := entry("y", day(2026, 5, 13), 700)
	noted.Desc = "came back"
	rows := []domain.Transaction{entry("start", day(2026, 1, 1), -100000), named, noted}
	got, err := payments(t, loan(20, 5000), -94300, rows...).On(day(2026, 5, 15))
	want := []Credit{{ID: "x", Day: day(2026, 5, 12), Amount: 5000, Name: "Someone"}, {ID: "y", Day: day(2026, 5, 13), Amount: 700, Name: "came back"}}
	if err != nil || got.Verdict != Unsure || !slices.Equal(got.Unsure, want) {
		t.Errorf("%+v, %v", got, err)
	}
	// Somebody linked both to what they give back.
	p, err := NewPayments(loan(20, 5000), rows, map[string]bool{"x": true, "y": true}, -94300, true, day(2026, 6, 20), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.On(day(2026, 5, 15)); err != nil || got.Verdict != Missed || got.Unsure != nil {
		t.Errorf("%+v, %v", got, err)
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
	p, err := NewPayments(loan(20, 5000), []domain.Transaction{entry("start", day(2026, 1, 1), -100000)}, nil, -100000, true, day(2026, 6, 20),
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
	if _, err := NewPayments(loan(20, 1), nil, nil, math.MinInt64, true, day(2026, 6, 20), nil); err == nil {
		t.Error("a balance that has no opposite was taken")
	}
	broken := errors.New("broken")
	p, err := NewPayments(loan(20, 1), nil, nil, -5, true, day(2026, 6, 20), func(time.Time) (bool, error) { return false, broken })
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

// A second payment for one due date is only for the next one when it is known that the first was enough and that the
// next one asks for something already. Otherwise a month in which nothing came would look paid.
func TestASecondPaymentIsNotForTheNextDueDateOfACard(t *testing.T) {
	pay := func(id string, month time.Month, day int) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "c", TransferAccountID: "chk", Date: time.Date(2026, month, day, 0, 0, 0, 0, time.UTC), Amount: money.New(5000, "USD")}
	}
	rows := []domain.Transaction{pay("a", 3, 16), pay("b", 4, 5)}
	may := time.Date(2026, 5, 8, 0, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		kind       domain.AccountType
		statement  int
		least      int64
		wantPassed bool
	}{
		"a card without a smallest payment":           {domain.TypeCreditCard, 0, 0, false},
		"a card without the day of its statement":     {domain.TypeCreditCard, 0, 5000, false},
		"a card with a statement that is not closed":  {domain.TypeCreditCard, 14, 5000, false},
		"a loan without a payment":                    {domain.TypeLoan, 0, 0, false},
		"a loan of which the first payment is enough": {domain.TypeLoan, 0, 5000, true},
	} {
		account := domain.Account{ID: "c", Class: domain.ClassLiability, Type: c.kind, Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed, DueDayOfMonth: 8, StatementDay: c.statement, MinPayment: money.New(c.least, "USD")}
		p, err := NewPayments(account, rows, nil, -100000, true, time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC), nil)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := p.Done(may); err != nil || got != c.wantPassed {
			t.Errorf("%s: May is paid: %t, %v", name, got, err)
		}
		if on, err := p.On(may); err != nil || (on.Verdict == Missed) != !c.wantPassed {
			t.Errorf("%s: May is %s, %v", name, on.Verdict, err)
		}
	}
}

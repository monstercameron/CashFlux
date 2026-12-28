// SPDX-License-Identifier: MIT

package repay

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

func bookLoan(rate float64) domain.Account {
	return domain.Account{ID: "car", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
		OpeningBalance: money.New(-16200_00, "USD"), InterestRateAPR: &rate, MinPayment: money.New(620_00, "USD")}
}

func payment(id string, on time.Time, amount int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "car", TransferAccountID: "checking", Date: on, Amount: money.New(amount, "USD")}
}

func charged(id string, on time.Time, amount int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "car", Date: on, Amount: money.New(-amount, "USD")}
}

func missing(t *testing.T, account domain.Account, rows ...domain.Transaction) int64 {
	t.Helper()
	got, err := NewBook(account, rows, day(2026, 6, 20)).Missing(day(2026, 6, 20))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// $16,200.00 at 7.4% bears $99.90 a month. After $620.00 on May 5 it is $15,679.90, which bears
// $96.69 (#561).
func TestMissing(t *testing.T) {
	may, june := payment("may", day(2026, 5, 5), 620_00), payment("june", day(2026, 6, 5), 620_00)
	for name, c := range map[string]struct {
		rows []domain.Transaction
		want int64
	}{
		"no payment":                   {nil, 0},
		"one payment":                  {[]domain.Transaction{may}, 99_90},
		"in any order":                 {[]domain.Transaction{june, may}, 99_90 + 96_69},
		"the second one of a month":    {[]domain.Transaction{may, payment("more", day(2026, 5, 9), 50_00)}, 99_90},
		"a payment of a later day":     {[]domain.Transaction{may, payment("later", day(2026, 6, 25), 620_00)}, 99_90},
		"another account":              {[]domain.Transaction{{ID: "x", AccountID: "visa", TransferAccountID: "checking", Date: day(2026, 5, 5), Amount: money.New(620_00, "USD")}}, 0},
		"booked":                       {[]domain.Transaction{may, charged(ShareID(InterestPrefix, "car", day(2026, 5, 5)), day(2026, 5, 5), 99_90)}, 0},
		"charged by the lender":        {[]domain.Transaction{may, charged("fee", day(2026, 5, 31), 95_00)}, 0},
		"half of it is still that":     {[]domain.Transaction{may, charged("fee", day(2026, 5, 31), 49_95)}, 0},
		"less than half is not":        {[]domain.Transaction{may, charged("fee", day(2026, 5, 31), 49_94)}, 99_90},
		"more than double is not":      {[]domain.Transaction{may, charged("fee", day(2026, 5, 31), 199_81)}, 99_90},
		"taxes booked here are not":    {[]domain.Transaction{may, charged(ShareID(IncludedPrefix, "car", day(2026, 5, 5)), day(2026, 5, 5), 99_90)}, 99_90},
		"a corrected balance is not":   {[]domain.Transaction{may, charged(reconcile.AdjustmentPrefix+"1", day(2026, 5, 31), 99_90)}, 99_90},
		"a refund is no charge either": {[]domain.Transaction{may, charged("refund", day(2026, 5, 31), -99_90)}, 99_90},
	} {
		t.Run(name, func(t *testing.T) {
			if got := missing(t, bookLoan(7.4), c.rows...); got != c.want {
				t.Errorf("got %d, want %d", got, c.want)
			}
		})
	}
	if got := missing(t, bookLoan(0), may); got != 0 {
		t.Errorf("at 0%%: %d", got)
	}
	unknown := bookLoan(0)
	unknown.InterestRateAPR = nil
	if got := missing(t, unknown, may); got != 0 {
		t.Errorf("without a rate: %d", got)
	}
}

// Only what came after the lender's own figure can be missing.
func TestMissingSinceTheBalanceWasConfirmed(t *testing.T) {
	loan := bookLoan(7.4)
	loan.BalanceAsOf = time.Date(2026, 5, 5, 12, 0, 0, 0, time.UTC)
	if got := missing(t, loan, payment("may", day(2026, 5, 5), 620_00)); got != 0 {
		t.Errorf("a payment on the day it was confirmed: %d", got)
	}
	// $15,580.00 at 7.4% is $96.0767 a month.
	if got := missing(t, loan, payment("may", day(2026, 5, 5), 620_00), payment("june", day(2026, 6, 5), 620_00)); got != 96_08 {
		t.Errorf("a payment after it: %d", got)
	}
	loan.BalanceAsOf = time.Time{}
	loan.Reconciliations = []domain.Reconciliation{{StatementDate: day(2026, 6, 10)}}
	if got := missing(t, loan, payment("june", day(2026, 6, 5), 620_00)); got != 0 {
		t.Errorf("a payment a statement covers: %d", got)
	}
	// A second payment later in the same month as an already-confirmed payment must not report a
	// second month of missing interest (matches loans/booking.go's once-per-month rule).
	loan = bookLoan(7.4)
	loan.BalanceAsOf = day(2026, 5, 10)
	if got := missing(t, loan, payment("may", day(2026, 5, 5), 620_00), payment("may-extra", day(2026, 5, 20), 100_00)); got != 0 {
		t.Errorf("extra payment in an already-confirmed month: got %d, want 0", got)
	}
	loan.BalanceAsOf = day(2026, 5, 5)
	if got := missing(t, loan, payment("may", day(2026, 5, 5), 620_00), payment("may-extra", day(2026, 5, 20), 100_00)); got != 0 {
		t.Errorf("extra payment in a month confirmed on the payment day: got %d, want 0", got)
	}
}

func TestInterestOfSeveralMonths(t *testing.T) {
	loan := bookLoan(7.4)
	loan.BalanceAsOf = day(2026, 3, 5)
	june := payment("june", day(2026, 6, 5), 620_00)
	got, err := NewBook(loan, []domain.Transaction{june}, day(2026, 6, 20)).Interest(june)
	// Three whole months: 16200 × 7.4% × 3 / 12.
	if err != nil || got != 299_70 {
		t.Errorf("%d, %v", got, err)
	}
}

// Exact $16,200 at 7.4% ($620/month) figures for April/May/June and May-removed June.
func TestCarLoanAprilMayJuneAndRemovedMay(t *testing.T) {
	loan := bookLoan(7.4)
	apr := payment("apr", day(2026, 4, 5), 620_00)
	aprInt := charged(ShareID(InterestPrefix, "car", day(2026, 4, 5)), day(2026, 4, 5), 99_90)
	may := payment("may", day(2026, 5, 5), 620_00)
	mayInt := charged(ShareID(InterestPrefix, "car", day(2026, 5, 5)), day(2026, 5, 5), 96_69)
	jun := payment("jun", day(2026, 6, 5), 620_00)

	withMay, err := NewBook(loan, []domain.Transaction{apr, aprInt, may, mayInt, jun}, day(2026, 6, 20)).Interest(jun)
	if err != nil || withMay != 93_47 {
		t.Errorf("with May: got %d, err %v; want 9347", withMay, err)
	}
	withoutMay, err := NewBook(loan, []domain.Transaction{apr, aprInt, jun}, day(2026, 6, 20)).Interest(jun)
	if err != nil || withoutMay != 193_39 {
		t.Errorf("without May: got %d, err %v; want 19339", withoutMay, err)
	}
}

// taxesAfter are the entries for taxes and insurance of a loan after rows were saved one after the other, each as
// its key and its amount.
func taxesAfter(t *testing.T, loan domain.Account, rows ...domain.Transaction) map[string]int64 {
	t.Helper()
	var err error
	saved := []domain.Transaction{}
	for _, row := range rows {
		if saved, err = PreviewAdded(loan, saved, []domain.Transaction{row}, day(2026, 6, 20), nil); err != nil {
			t.Fatal(err)
		}
	}
	out := map[string]int64{}
	for _, row := range saved {
		if key, ok := strings.CutPrefix(row.ID, IncludedPrefix+"car-"); ok {
			out[key] = -row.Amount.Amount
		}
	}
	return out
}

func TestTaxesAreBookedWithThePaymentThatCompletesADueDate(t *testing.T) {
	part, more := money.New(120_00, "USD"), money.New(150_00, "USD")
	taxed := func(change func(*domain.Account)) domain.Account {
		loan := bookLoan(7.4)
		loan.PaymentIncludes, loan.DueDayOfMonth = &part, 5
		if change != nil {
			change(&loan)
		}
		return loan
	}
	for name, c := range map[string]struct {
		loan domain.Account
		rows []domain.Transaction
		want map[string]int64
	}{
		"nothing is included":        {bookLoan(7.4), []domain.Transaction{payment("a", day(2026, 6, 5), 620_00)}, map[string]int64{}},
		"a regular payment":          {taxed(nil), []domain.Transaction{payment("a", day(2026, 6, 5), 620_00)}, map[string]int64{"2026-06": 120_00}},
		"something extra":            {taxed(nil), []domain.Transaction{payment("a", day(2026, 6, 5), 619_99)}, map[string]int64{}},
		"two halves":                 {taxed(nil), []domain.Transaction{payment("a", day(2026, 6, 3), 310_00), payment("b", day(2026, 6, 5), 310_00)}, map[string]int64{"2026-06": 120_00}},
		"halves in two months":       {taxed(nil), []domain.Transaction{payment("a", day(2026, 5, 28), 310_00), payment("b", day(2026, 6, 5), 310_00)}, map[string]int64{"2026-06": 120_00}},
		"three parts and some extra": {taxed(nil), []domain.Transaction{payment("a", day(2026, 6, 3), 300_00), payment("b", day(2026, 6, 4), 300_00), payment("c", day(2026, 6, 5), 300_00), payment("d", day(2026, 6, 6), 700_00)}, map[string]int64{"2026-06": 120_00}},
		"a late one and its own":     {taxed(nil), []domain.Transaction{payment("a", day(2026, 4, 5), 620_00), payment("b", day(2026, 6, 1), 620_00), payment("c", day(2026, 6, 5), 620_00)}, map[string]int64{"2026-04": 120_00, "2026-06": 120_00, "2026-06-next": 120_00}},
		"one payment for two":        {taxed(nil), []domain.Transaction{payment("a", day(2026, 4, 5), 620_00), payment("b", day(2026, 6, 1), 1240_00)}, map[string]int64{"2026-04": 120_00, "2026-06": 120_00, "2026-06-next": 120_00}},
		"two halves on top":          {taxed(nil), []domain.Transaction{payment("a", day(2026, 5, 5), 620_00), payment("b", day(2026, 5, 5), 310_00), payment("c", day(2026, 5, 6), 310_00)}, map[string]int64{"2026-05": 120_00}},
		"no payment day":             {taxed(func(l *domain.Account) { l.DueDayOfMonth = 0 }), []domain.Transaction{payment("a", day(2026, 6, 1), 310_00), payment("b", day(2026, 6, 30), 310_00), payment("c", day(2026, 7, 1), 310_00)}, map[string]int64{"2026-06": 120_00}},
		"another amount since": {taxed(func(l *domain.Account) {
			l.PastPayments = []domain.PastPayment{{Until: day(2026, 5, 31), Amount: l.MinPayment, Includes: &part}}
			l.MinPayment, l.PaymentIncludes = money.New(650_00, "USD"), &more
		}), []domain.Transaction{payment("a", day(2026, 5, 5), 620_00), payment("b", day(2026, 6, 5), 650_00)}, map[string]int64{"2026-05": 120_00, "2026-06": 150_00}},
	} {
		if got := taxesAfter(t, c.loan, c.rows...); !maps.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestAnEntryIsReadByItsSign(t *testing.T) {
	loan := bookLoan(7.4)
	loan.LiabilitySign, loan.OpeningBalance = domain.LiabilityPositiveOwed, money.New(16200_00, "USD")
	book := NewBook(loan, []domain.Transaction{{ID: "p", AccountID: "car", TransferAccountID: "checking", Date: day(2026, 5, 5), Amount: money.New(-620_00, "USD")}}, day(2026, 6, 20))
	if at := book.Find("p"); at != 0 || !book.IsPayment(&book.Rows[at]) || book.Find("q") != -1 || book.IsPayment(nil) {
		t.Errorf("payment at %d", at)
	}
	if got := book.Stored(-99_90); got != money.New(99_90, "USD") {
		t.Errorf("a charge is stored as %v", got)
	}
	if got, err := book.Missing(day(2026, 6, 20)); err != nil || got != 99_90 {
		t.Errorf("missing %d, %v", got, err)
	}
}

// A confirmed day is stored as midnight UTC, and is no moment: west of Greenwich it was the day before.
func TestTheConfirmedDayWestOfGreenwich(t *testing.T) {
	now := time.Date(2026, 6, 20, 9, 0, 0, 0, time.FixedZone("UTC-5", -5*60*60))
	loan := bookLoan(7.4)
	for at, want := range map[time.Time]time.Time{day(2026, 6, 5): day(2026, 6, 5), time.Date(2026, 6, 6, 3, 0, 0, 0, time.UTC): day(2026, 6, 5), {}: {}} {
		loan.BalanceAsOf = at
		if got := NewBook(loan, nil, now).Confirmed; !got.Equal(want) {
			t.Errorf("%s is the day %s, want %s", at, got, want)
		}
	}
}

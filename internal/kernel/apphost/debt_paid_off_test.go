// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// smallCar is a loan at 6% with a payment of $500.00 on the 15th, and the bill that pays it.
func smallCar(t *testing.T, now *time.Time, owed, taxes int64, change func(bill *domain.Recurring)) *Host {
	t.Helper()
	apr := 6.0
	car := domain.Account{ID: "car", Name: "Car loan", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: money.New(-owed, "USD"), InterestRateAPR: &apr, MinPayment: money.New(500_00, "USD"), DueDayOfMonth: 15}
	if taxes > 0 {
		part := money.New(taxes, "USD")
		car.PaymentIncludes = &part
	}
	bill := domain.Recurring{ID: "bill", Label: "Car loan", Amount: money.New(-500_00, "USD"), Cadence: domain.CadenceMonthly,
		NextDue: utcOn(2026, 3, 15), AccountID: "checking", PaysAccountID: "car", CreatedAt: utcOn(2026, 3, 1)}
	if change != nil {
		change(&bill)
	}
	h, _, _ := openLoanApp(t, func() time.Time { return *now }, []domain.Account{
		{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(5_000_00, "USD")},
		car,
	}, nil, nil)
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.bill", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Recurring, bill)
	}}); err != nil {
		t.Fatal(err)
	}
	return h
}

func homeOf(t *testing.T, h *Host) dashboard.Spendable {
	t.Helper()
	page, err := h.Dashboard.Page(t.Context(), dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	return page.Spendable
}

func billOf(t *testing.T, h *Host) recurring.Item {
	t.Helper()
	page, err := h.Recurring.Page(t.Context(), recurring.View{})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.ID == "bill" {
			return item
		}
	}
	t.Fatal("the bill is gone")
	return recurring.Item{}
}

func carOwes(t *testing.T, h *Host, now time.Time) int64 {
	t.Helper()
	return -actualStatedBalance(t, h, "car", now).Amount
}

// A loan of $100.00 was paid off on March 10 with $100.50. From the 16th on Home held back $500.00 for its bill
// as late, and Bills listed it as next.
func TestAPaidOffDebtHasNothingDue(t *testing.T) {
	now := utcOn(2026, 3, 12).Add(12 * time.Hour)
	h := smallCar(t, &now, 100_00, 0, nil)
	sendToCar(t, h, "payoff", utcOn(2026, 3, 10), 100_50)
	if owed := carOwes(t, h, now); owed != 0 {
		t.Fatalf("%d are owed", owed)
	}
	for _, now = range []time.Time{utcOn(2026, 3, 12), utcOn(2026, 3, 15), utcOn(2026, 3, 16), utcOn(2026, 6, 16)} {
		if home := homeOf(t, h); !home.Late.Amount.IsZero() || !home.Bills.Amount.IsZero() || home.Left.Amount.Amount != 4_899_50 {
			t.Errorf("%s: %v late, %v of bills, %v left", now.Format(time.DateOnly), home.Late.Amount, home.Bills.Amount, home.Left.Amount)
		}
		page, err := h.Recurring.Page(t.Context(), recurring.View{})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Forecast.Events) != 0 || len(page.Overdue) != 0 || !page.Out.Month.Amount.IsZero() {
			t.Errorf("%s: Bills: %+v, late %+v, %v a month", now.Format(time.DateOnly), page.Forecast.Events, page.Overdue, page.Out.Month.Amount)
		}
		if bill := billOf(t, h); bill.Waits != recurring.WaitsPaidOff || !bill.NextDue.IsZero() || bill.Debt != "Car loan" {
			t.Errorf("%s: the bill is next on %s and says %q about %q", now.Format(time.DateOnly), bill.NextDue, bill.Waits, bill.Debt)
		}
		paid, err := h.Recurring.Pay(t.Context(), recurring.Payment{ID: "bill", Due: utcOn(2026, 4, 15)})
		if err != nil || !paid.Already {
			t.Errorf("%s: paid again: %+v, %v", now.Format(time.DateOnly), paid, err)
		}
	}
	// When something is owed again, the bill is back.
	now = utcOn(2026, 6, 16).Add(12 * time.Hour)
	removePayments(t, h)
	if bill := billOf(t, h); bill.Waits != "" || bill.NextDue.IsZero() {
		t.Errorf("the payment is gone, and the bill is next on %s and says %q", bill.NextDue, bill.Waits)
	}
}

// $100.00 are owed, and $500.00 are paid a month. The bill asks for $100.50, also when it is late, and paying it
// leaves nothing. With taxes and insurance in it they are booked with the last payment, too.
func TestNoBillAsksForMoreThanPaysTheDebtOff(t *testing.T) {
	for name, c := range map[string]struct {
		owed, taxes, want int64
		day               time.Time
		next              int64 // of the bill after it
	}{
		"before its day":                  {100_00, 0, 100_50, utcOn(2026, 3, 14), 0},
		"on its day":                      {100_00, 0, 100_50, utcOn(2026, 3, 15), 0},
		"late":                            {100_00, 0, 100_50, utcOn(2026, 3, 16), 0},
		"a month late":                    {100_00, 0, 100_50, utcOn(2026, 4, 16), 0},
		"with taxes and insurance":        {100_00, 120_00, 220_50, utcOn(2026, 3, 14), 0},
		"with taxes, late":                {100_00, 120_00, 220_50, utcOn(2026, 3, 16), 0},
		"the one after it pays it off":    {700_00, 0, 500_00, utcOn(2026, 3, 14), 204_52},
		"and also when the first is late": {700_00, 0, 500_00, utcOn(2026, 3, 16), 204_52},
	} {
		t.Run(name, func(t *testing.T) {
			now := c.day.Add(12 * time.Hour)
			h := smallCar(t, &now, c.owed, c.taxes, nil)
			page, err := h.Recurring.Page(t.Context(), recurring.View{From: c.day, To: utcOn(2026, 5, 31)})
			if err != nil {
				t.Fatal(err)
			}
			var asks []int64
			for _, due := range append(page.Overdue, page.Agenda.Dues...) {
				if due.DebtID == "car" && (due.State == recurring.Overdue && due.Day.Before(c.day) && len(asks) == 0 || due.State == recurring.Open) {
					asks = append(asks, -due.Amount.Amount)
				}
			}
			if len(asks) == 0 || asks[0] != c.want || c.next == 0 && len(asks) != 1 || c.next != 0 && (len(asks) != 2 || asks[1] != c.next) {
				t.Errorf("the bills ask for %v, want %d and %d", asks, c.want, c.next)
			}
			home := homeOf(t, h)
			if held := home.Late.Amount.Amount + home.Bills.Amount.Amount; held != c.want {
				t.Errorf("Home holds back %d, want %d", held, c.want)
			}
			if c.next != 0 {
				return
			}
			if _, err := h.Recurring.Pay(t.Context(), recurring.Payment{ID: "bill", Due: utcOn(2026, 3, 15)}); err != nil {
				t.Fatal(err)
			}
			if owed := carOwes(t, h, now); owed != 0 {
				t.Errorf("%d are owed after it", owed)
			}
			if bill := billOf(t, h); bill.Waits != recurring.WaitsPaidOff {
				t.Errorf("the bill says %q", bill.Waits)
			}
		})
	}
}

// The app books the bill of a debt by itself, but nothing to one that is paid off, and no more than pays it off.
func TestNothingIsBookedByItselfToAPaidOffDebt(t *testing.T) {
	for name, c := range map[string]struct {
		owed, taxes int64
		booked      int
		sent        int64
	}{
		"nothing is owed":      {0, 0, 0, 0},
		"a little is owed":     {100_00, 0, 1, 100_50},
		"taxes are in it":      {100_00, 120_00, 1, 220_50},
		"more than one is due": {700_00, 0, 2, 704_52},
		"every one is needed":  {9_000_00, 0, 3, 1_500_00},
	} {
		t.Run(name, func(t *testing.T) {
			now := utcOn(2026, 5, 20).Add(12 * time.Hour)
			h := smallCar(t, &now, c.owed, c.taxes, func(bill *domain.Recurring) { bill.Autopost = true })
			posted, err := h.Recurring.PostDue(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			sent := 5_000_00 - actualStatedBalance(t, h, "checking", now).Amount
			if posted.Count != c.booked || sent != c.sent {
				t.Errorf("%d booked with %d, want %d with %d", posted.Count, sent, c.booked, c.sent)
			}
			if owed := carOwes(t, h, now); c.owed < 1_000_00 && owed != 0 {
				t.Errorf("%d are owed", owed)
			}
			if again, err := h.Recurring.PostDue(t.Context()); err != nil || again.Count != 0 {
				t.Errorf("booked again: %d, %v", again.Count, err)
			}
		})
	}
}

// $500.00 were sent to the loan on March 10. "Mark as paid" on the bill of the 15th then booked $500.00 more.
func TestMarkAsPaidBooksNothingAfterATransfer(t *testing.T) {
	now := utcOn(2026, 3, 12).Add(12 * time.Hour)
	h := smallCar(t, &now, 5_000_00, 0, nil)
	sendToCar(t, h, "sent", utcOn(2026, 3, 10), 500_00)
	for _, payment := range []recurring.Payment{
		{ID: "bill", Due: utcOn(2026, 3, 15)},
		{ID: "bill", Due: utcOn(2026, 3, 15), Amount: money.New(500_00, "USD")},
	} {
		paid, err := h.Recurring.Pay(t.Context(), payment)
		if err != nil {
			t.Fatal(err)
		}
		if left := actualStatedBalance(t, h, "checking", now); !paid.Already || left.Amount != 4_500_00 {
			t.Errorf("already paid: %v, and checking has %v", paid.Already, left)
		}
	}
	// A part leaves the rest, and the rest is booked once.
	h = smallCar(t, &now, 5_000_00, 0, nil)
	sendToCar(t, h, "part", utcOn(2026, 3, 10), 200_00)
	for i, already := range []bool{false, true} {
		paid, err := h.Recurring.Pay(t.Context(), recurring.Payment{ID: "bill", Due: utcOn(2026, 3, 15)})
		if err != nil {
			t.Fatal(err)
		}
		if left := actualStatedBalance(t, h, "checking", now); paid.Already != already || left.Amount != 4_500_00 {
			t.Errorf("%d: already paid: %v, and checking has %v", i, paid.Already, left)
		}
	}
}

// $500.00 for March 20 were paid on March 1. The next day is April 20, fifty days away, and the loan was gone from
// the bills that come back and from what they cost.
func TestABillThatWasPaidEarlyStaysInTheList(t *testing.T) {
	now := utcOn(2026, 3, 1).Add(12 * time.Hour)
	apr := 6.0
	h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{
		{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(20_000_00, "USD")},
		{ID: "car", Name: "Car loan", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
			OpeningBalance: money.New(-10_000_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(500_00, "USD"), DueDayOfMonth: 20},
	}, nil, nil)
	want := func(why string, next time.Time) {
		t.Helper()
		page, err := h.Recurring.Page(t.Context(), recurring.View{})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 1 || page.Out.Month.Amount.Amount != 500_00 || page.Out.Year.Amount.Amount != 6_000_00 {
			t.Errorf("%s: %d bills, %v a month and %v a year", why, len(page.Items), page.Out.Month.Amount, page.Out.Year.Amount)
			return
		}
		if !page.Items[0].NextDue.Equal(next) {
			t.Errorf("%s: next on %s, want %s", why, page.Items[0].NextDue, next)
		}
	}
	want("nothing is paid", utcOn(2026, 3, 20))
	sendToCar(t, h, "early", utcOn(2026, 3, 1), 500_00)
	want("paid early", utcOn(2026, 4, 20))
	for i := range 3 {
		if _, err := h.Recurring.MarkPaid(t.Context(), "car", utcOn(2026, time.Month(4+i), 20)); err != nil {
			t.Fatal(err)
		}
	}
	want("marked far ahead", utcOn(2026, 7, 20))
	if page, err := h.Loans.Page(t.Context(), loans.View{AccountID: "car"}); err != nil || page.Loan.State != loans.Ends {
		t.Errorf("the loan: %+v, %v", page.Loan, err)
	}
}

// removePayments deletes everything that was sent to the car.
func removePayments(t *testing.T, h *Host) {
	t.Helper()
	for _, row := range transactionsOf(t, h) {
		if row.AccountID != "car" || !row.IsTransfer() {
			continue
		}
		if _, err := h.Transactions.Remove(t.Context(), []transactions.Ref{refTo(t, h, row.ID)}); err != nil {
			t.Fatal(err)
		}
	}
}

// SPDX-License-Identifier: MIT

package loans_test

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
)

// taxedLoan asks for $1,500.00 a month on the 14th, with $200.00 of taxes and insurance in it.
func taxedLoan(owed int64, rate float64) domain.Account {
	loan := carLoan()
	loan.OpeningBalance, loan.InterestRateAPR, loan.MinPayment, loan.DueDayOfMonth = usd(-owed), &rate, usd(1_500_00), 14
	loan.PaymentIncludes = ptr(usd(200_00))
	return loan
}

func reverse(t *testing.T, f *kerneltest.Fixture, receipt kernel.Receipt) {
	t.Helper()
	if _, err := f.Reverse(t.Context(), receipt.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil }); err != nil {
		t.Fatal(err)
	}
}

// Two halves paid for March. One is removed, then the other, and the first removal is taken back: half a payment has no
// taxes, although it had them when it was removed.
func TestAnUndoBringsNoTaxesBackForHalfAPayment(t *testing.T) {
	f := household(t, taxedLoan(20_000_00, 0))
	change(t, f, pays("one", "car", on(3, 10), 750_00))
	change(t, f, pays("two", "car", on(3, 12), 750_00))
	expect(t, f, "both halves", map[string]int64{"loan-included-car-2026-03": -200_00})
	removed := change(t, f, nil, "one", "one-out")
	change(t, f, nil, "two", "two-out")
	reverse(t, f, removed)
	expect(t, f, "only the first half is back", map[string]int64{})
}

// Another device paid for May as well, and a sync brought that here. The payment of this device is undone at once: the
// other one still pays the taxes of May, on a loan that costs no interest too.
func TestAnUndoLeavesTheTaxesOfAPaymentThatASyncBrought(t *testing.T) {
	f := household(t, taxedLoan(20_000_00, 0))
	own := change(t, f, pays("own", "car", on(5, 9), 1_500_00))
	kerneltest.Seed(t, f, kernel.Transactions, pays("other", "car", on(5, 12), 1_500_00)...)
	reverse(t, f, own)
	rows := kerneltest.All(t, f, kernel.Transactions)
	i := slices.IndexFunc(rows, func(row domain.Transaction) bool { return row.ID == "loan-included-car-2026-05" })
	if i < 0 || rows[i].Amount != usd(-200_00) || !rows[i].Date.Equal(on(5, 12)) {
		t.Errorf("the taxes of May are missing or on the wrong day: %+v", rows)
	}
}

// The first of three payments is removed. What it had booked is not owed any more when the later ones are looked at, so the
// taxes stand where they do for a household that never made it, and the message names no taxes that did not stay.
func TestTaxesAfterARemovalAreThoseWithoutThePayment(t *testing.T) {
	sent := []struct {
		id     string
		day    time.Time
		amount int64
	}{{"a", on(4, 22), 1_800_00}, {"b", on(5, 12), 1_800_00}, {"c", on(5, 23), 750_00}}
	loan := taxedLoan(3_300_00, 0)
	f, never := household(t, loan), household(t, loan)
	for i, p := range sent {
		change(t, f, pays(p.id, "car", p.day, p.amount))
		if i > 0 {
			change(t, never, pays(p.id, "car", p.day, p.amount))
		}
	}
	before := extras(t, f, "car")
	receipt := change(t, f, nil, "a", "a-out")
	want := map[string]int64{"loan-included-car-2026-05": -200_00}
	expect(t, f, "after the removal", want)
	expect(t, never, "without the payment", want)
	for _, notice := range receipt.Notices {
		if notice.Code == loans.NoticeIncluded {
			t.Errorf("the message says that taxes were booked, and there were %v and are %v", before, extras(t, f, "car"))
		}
	}
}

// Whoever pays exactly what the page names gets the interest, the taxes and the rest that it named, until nothing is owed.
func TestTheNextPaymentIsBookedAsShown(t *testing.T) {
	f := household(t, taxedLoan(6_000_00, 6))
	api := loans.New(f.Kernel)
	f.Clock.Set(on(1, 2).Add(12 * time.Hour))
	booked := func() (sum int64) {
		for id, amount := range extras(t, f, "car") {
			if strings.HasPrefix(id, "loan-interest-") {
				sum -= amount
			}
		}
		return sum
	}
	for n := range 12 {
		page, err := api.Page(t.Context(), loans.View{AccountID: "car"})
		if err != nil {
			t.Fatal(err)
		}
		if page.Loan.State == loans.PaidOff {
			if n != 5 {
				t.Errorf("$6,000.00 at $1,300.00 a month is paid with %d payments", n)
			}
			return
		}
		next, was := page.Loan.Next, booked()
		f.Clock.Set(next.Day.Add(12 * time.Hour))
		change(t, f, pays("p"+next.Day.Format("01"), "car", next.Day, next.Payment.Amount+next.Includes.Amount))
		after, err := api.Page(t.Context(), loans.View{AccountID: "car"})
		if err != nil {
			t.Fatal(err)
		}
		if got := booked() - was; got != next.Interest.Amount || *after.Loan.Owed != next.Left {
			t.Fatalf("payment %d: %d of interest is booked and %v is left, and the page said %v and %v", n+1, got, after.Loan.Owed, next.Interest, next.Left)
		}
	}
	t.Error("the loan is never paid off")
}

// A record that cannot be read may hold a payment, a bill or a rate. So a page says that it failed instead of showing a
// figure without it, and a command saves nothing at all, not the payment without its interest and taxes either.
func TestNothingIsShownOrSavedPastAnUnreadableRecord(t *testing.T) {
	type home struct {
		f       *kerneltest.Fixture
		api     loans.API
		form    loans.Form
		removed kernel.Receipt
	}
	open := func(t *testing.T) home {
		f := household(t, taxedLoan(20_000_00, 6))
		f.Unreadable("a page and a command meet a record that cannot be read")
		change(t, f, pays("march", "car", on(3, 14), 1_500_00))
		change(t, f, pays("april", "car", on(4, 14), 1_500_00))
		removed := change(t, f, nil, "march", "march-out")
		change(t, f, pays("may", "car", on(5, 14), 1_500_00))
		change(t, f, nil, "loan-interest-car-2026-04")
		api := loans.New(f.Kernel)
		form, err := api.Form(t.Context(), "car")
		if err != nil {
			t.Fatal(err)
		}
		rate, err := money.Percent(9)
		if err != nil {
			t.Fatal(err)
		}
		form.Edit.Rate, form.Edit.RateKind = &rate, loans.RateWasWrong
		return home{f, api, form, removed}
	}
	transactions, accounts, bills := kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.Recurring.Table()
	for name, does := range map[string]struct {
		run    func(t *testing.T, h home) error
		tables []string
	}{
		"the page": {func(t *testing.T, h home) error {
			_, err := h.api.Page(t.Context(), loans.View{AccountID: "car"})
			return err
		}, []string{transactions, accounts, bills}},
		"the form": {func(t *testing.T, h home) error {
			_, err := h.api.Form(t.Context(), "car")
			return err
		}, []string{transactions}},
		"what new terms change": {func(t *testing.T, h home) error {
			_, err := h.api.PreviewTerms(t.Context(), h.form.Edit.Terms)
			return err
		}, []string{transactions}},
		"new terms": {func(t *testing.T, h home) error {
			_, err := h.api.SetTerms(t.Context(), h.form.Edit)
			return err
		}, []string{transactions, accounts, bills}},
		"the estimate": {func(t *testing.T, h home) error {
			_, err := h.api.UseEstimate(t.Context(), "car", on(4, 14))
			return err
		}, []string{transactions, accounts, bills}},
		"a payment": {func(t *testing.T, h home) error {
			_, err := h.f.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				for _, row := range pays("june", "car", on(6, 14), 1_500_00) {
					if err := kernel.Put(tx, kernel.Transactions, row); err != nil {
						return err
					}
				}
				return nil
			}})
			return err
		}, []string{transactions, accounts, bills}},
		"an Undo": {func(t *testing.T, h home) error {
			_, err := h.f.Reverse(t.Context(), h.removed.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil })
			return err
		}, []string{transactions, accounts, bills}},
		"payments of the earlier app": {func(t *testing.T, h home) error {
			_, err := loans.NewOld(h.f.Kernel).Settle(t.Context(), []string{"may"})
			return err
		}, []string{transactions, accounts, bills}},
	} {
		if err := does.run(t, open(t)); err != nil {
			t.Errorf("%s fails when every record can be read: %v", name, err)
		}
		for _, table := range does.tables {
			h := open(t)
			h.f.Store.Write(t, table, "broken", "{")
			before := h.f.Store.Dump()
			if err := does.run(t, h); err == nil {
				t.Errorf("%s: an unreadable record in %s was hidden", name, table)
			}
			if !reflect.DeepEqual(h.f.Store.Dump(), before) {
				t.Errorf("%s: something was saved past an unreadable record in %s", name, table)
			}
		}
	}
}

// Two loans together, or a loan and its interest, can be more than an amount can hold. The page says so instead of showing
// a sum that wrapped around.
func TestASumThatNoAmountCanHoldIsAnError(t *testing.T) {
	huge := func(id string, owed int64, rate float64) domain.Account {
		loan := carLoan()
		loan.ID, loan.OpeningBalance, loan.InterestRateAPR = id, usd(-owed), &rate
		return loan
	}
	for name, home := range map[string][]domain.Account{
		"two loans":               {huge("car", math.MaxInt64-1, 0), huge("boat", math.MaxInt64-1, 0)},
		"a loan and its interest": {huge("car", math.MaxInt64-1, 90)},
	} {
		f := household(t, home...)
		if len(home) > 1 {
			f.Broken("net worth is no amount either", integrity.CheckNetWorth)
		}
		if page, err := loans.New(f.Kernel).Page(t.Context(), loans.View{}); err == nil {
			t.Errorf("%s: owed %v, %+v", name, page.Owed, page.Answer)
		}
	}
}

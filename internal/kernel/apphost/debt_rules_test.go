// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// noDeviceSettings is all that the settings need for an exchange rate.
type noDeviceSettings struct{ settings.Host }

func (noDeviceSettings) Service(context.Context) (settings.Service, error) {
	return settings.Service{}, nil
}
func (noDeviceSettings) SyncStatus(context.Context) (settings.SyncStatus, error) {
	return settings.SyncStatus{}, nil
}
func (noDeviceSettings) LockStatus(context.Context) (settings.LockStatus, error) {
	return settings.LockStatus{}, nil
}
func (noDeviceSettings) Books(context.Context) (settings.Books, error) { return settings.Books{}, nil }
func (noDeviceSettings) Outside(context.Context) (settings.Permission, error) {
	return settings.PermissionRefused, nil
}
func (noDeviceSettings) Guard(settings.Guard) {}

// debtHome is a household with a clock that the test moves.
type debtHome struct {
	t   testing.TB
	h   *Host
	app *appstate.App
	now time.Time
	n   int
}

func onDay(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
func aprOf(v float64) *float64                   { return &v }

func newDebtHome(t testing.TB, now time.Time, ds store.Dataset) *debtHome {
	t.Helper()
	c := &debtHome{t: t, now: now.Add(12 * time.Hour)}
	app, err := appstate.New(io.Discard, false)
	c.must(err)
	app.SetClock(func() time.Time { return c.now })
	if ds.Settings.BaseCurrency == "" {
		ds.Settings.BaseCurrency = "USD"
	}
	if len(ds.Accounts) > 0 {
		ds.Categories = append(ds.Categories, domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense})
	}
	c.must(app.Store().Load(ds))
	c.app = app
	c.h, err = New(app, Options{Settings: noDeviceSettings{}})
	c.must(err)
	return c
}

func (c *debtHome) must(err error) {
	c.t.Helper()
	if err != nil {
		c.t.Fatal(err)
	}
}

func (c *debtHome) on(day time.Time) *debtHome { c.now = day.Add(12 * time.Hour); return c }

// send is a transfer by hand.
func (c *debtHome) send(from, to string, amount money.Money, day time.Time) accounts.Transferred {
	c.t.Helper()
	c.n++
	out, err := c.h.Accounts.Transfer(c.t.Context(), accounts.Transfer{ID: fmt.Sprint("hand", c.n), FromAccountID: from, ToAccountID: to, Amount: amount, Day: day})
	c.must(err)
	return out
}

func (c *debtHome) loan(id string) *loans.Loan {
	c.t.Helper()
	p, err := c.h.Loans.Page(c.t.Context(), loans.View{AccountID: id})
	c.must(err)
	if p.Loan == nil {
		c.t.Fatalf("no loan %s: %+v", id, p)
	}
	return p.Loan
}

func (c *debtHome) debt(id string) debt.Detail {
	c.t.Helper()
	d, err := c.h.Debt.Detail(c.t.Context(), id, debt.View{})
	c.must(err)
	return d
}

func (c *debtHome) home() dashboard.Page {
	c.t.Helper()
	p, err := c.h.Dashboard.Page(c.t.Context(), dashboard.View{})
	c.must(err)
	return p
}

func (c *debtHome) dues(to time.Time) []dues.Due {
	c.t.Helper()
	out, err := kernel.Query(c.t.Context(), c.h.Kernel, func(r kernel.Reader) ([]dues.Due, error) {
		b, err := dues.Read(r, c.now)
		if err != nil {
			return nil, err
		}
		return b.Ahead(to)
	})
	c.must(err)
	return out
}

func (c *debtHome) show(list []dues.Due) string {
	s := ""
	for _, d := range list {
		s += fmt.Sprintf("[%s %s %s %v missed=%d]", d.BillID, d.Day.Format("01-02"), d.State, d.Amount, d.Missed)
	}
	return s
}

func (c *debtHome) rows() []domain.Transaction {
	c.t.Helper()
	rows, err := kernel.Query(c.t.Context(), c.h.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) { return kernel.List(r, kernel.Transactions) })
	c.must(err)
	return rows
}

func (c *debtHome) print() {
	for _, r := range c.rows() {
		c.t.Logf("  %s %s %s %v", r.Date.Format("2006-01-02"), r.AccountID, r.ID, r.Amount)
	}
}

func checkingOf() domain.Account {
	return domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: dollars(20_000_00)}
}

func carLoan(id string, owed, pay int64, rate float64, day int) domain.Account {
	return domain.Account{ID: id, Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: dollars(-owed), InterestRateAPR: aprOf(rate), MinPayment: dollars(pay), DueDayOfMonth: day}
}

func debtBill(id, label string, amount int64, cadence domain.RecurringCadence, next time.Time, pays string) domain.Recurring {
	return domain.Recurring{ID: id, Label: label, Amount: dollars(-amount), Cadence: cadence, NextDue: next, AccountID: "chk", PaysAccountID: pays}
}

func rateOfText(t testing.TB, s string) money.Rate {
	r, err := money.ParseRate(s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// dump is every record without the history.
func (c *debtHome) dump() string {
	c.t.Helper()
	ds, err := c.app.Store().Snapshot()
	c.must(err)
	ds.AuditEntries = nil
	b, err := json.Marshal(ds)
	c.must(err)
	return string(b)
}

// book is what is booked on a debt, without the ids of what the app made.
func (c *debtHome) book(ids ...string) string {
	var out []string
	for _, r := range c.rows() {
		if slices.Contains(ids, r.AccountID) {
			out = append(out, fmt.Sprintf("%s %s %d", r.AccountID, r.Date.Format("2006-01-02"), r.Amount.Amount))
		}
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}

func (c *debtHome) setRate(code, worth string) kernel.Receipt {
	c.t.Helper()
	cur, err := c.h.Settings.Currencies(c.t.Context())
	c.must(err)
	var stamp kernel.Stamp
	for _, r := range cur.Rates {
		if r.Code == code {
			stamp = r.Stamp
		}
	}
	r, err := c.h.Settings.SetRate(c.t.Context(), settings.RateEdit{RateDraft: settings.RateDraft{Code: code, Worth: worth, Day: c.now}, Stamp: stamp})
	c.must(err)
	return r
}

func isAsked(s dues.State) bool { return s == dues.Open || s == dues.Waiting || s == dues.Overdue }

// asked is what Bills asks for a debt until a day, by due date.
func (c *debtHome) asked(debtID string, to time.Time) (out []string, sum int64) {
	c.t.Helper()
	for _, due := range c.dues(to) {
		if (due.DebtID == debtID || due.ItemID != "") && isAsked(due.State) { // every item of these households pays the debt
			out = append(out, fmt.Sprintf("%s %d", due.Day.Format("01-02"), -due.Value.Amount))
			sum -= due.Value.Amount
		}
	}
	return out, sum
}

// $250.00 is owed without interest and $100.00 is paid each week: 100, 100 and then 50.
func TestEachWeekOfADebtHasItsOwnAmount(t *testing.T) {
	c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 250_00, 400_00, 0, 28)},
		Recurring: []domain.Recurring{debtBill("w", "Car weekly", 100_00, domain.CadenceWeekly, onDay(2026, 3, 3), "car")}})
	if list, sum := c.asked("car", onDay(2026, 3, 31)); sum != 250_00 {
		t.Errorf("Bills asks for %d until March 31, and 25000 is owed: %v", sum, list)
	}
	b := debtBill("w", "Car weekly", 100_00, domain.CadenceWeekly, onDay(2026, 3, 3), "car")
	b.Autopost = true
	c = newDebtHome(t, onDay(2026, 3, 25), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 250_00, 400_00, 0, 28)}, Recurring: []domain.Recurring{b}})
	_, err := c.h.Recurring.PostDue(t.Context())
	c.must(err)
	if l := c.loan("car"); !l.Favor.IsZero() {
		t.Errorf("the app itself paid %v too much:\n%s", l.Favor, c.book("car"))
	}
}

// A due date that was skipped asks for nothing, and lends its amount to no other one of its month.
func TestASkippedWeekOfADebtLeavesTheOthersTheirAmounts(t *testing.T) {
	c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 250_00, 400_00, 0, 28)},
		Recurring: []domain.Recurring{debtBill("w", "Car weekly", 100_00, domain.CadenceWeekly, onDay(2026, 3, 3), "car")}})
	_, err := c.h.Recurring.Skip(t.Context(), "w", onDay(2026, 3, 10))
	c.must(err)
	list, _ := c.asked("car", onDay(2026, 3, 31))
	if got, want := strings.Join(list, ", "), "03-03 10000, 03-17 10000, 03-24 5000"; got != want {
		t.Errorf("Bills asks for %s, want %s", got, want)
	}
}

// $1,500.00 was entered by mistake on a loan of $1,000.00 at 12 %, and is taken back from Activity after the next payment.
// That one has a month of interest, $10.00, as when the wrong payment is removed on Transactions or never came.
func TestUndoFromActivityKeepsTheInterestOfLaterMonths(t *testing.T) {
	c := newDebtHome(t, onDay(2026, 3, 10), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 1_000_00, 400_00, 12, 15)}})
	wrong := c.send("chk", "car", dollars(1_500_00), onDay(2026, 3, 10))
	c.on(onDay(2026, 5, 6)).send("chk", "car", dollars(300_00), onDay(2026, 5, 6))
	c.on(onDay(2026, 5, 20))
	p, err := c.h.Activity.Plan(t.Context(), wrong.EntryID)
	c.must(err)
	_, err = c.h.Activity.Undo(t.Context(), wrong.EntryID, p.Stamp)
	c.must(err)
	if owed := c.loan("car").Owed.Amount; owed != 710_00 {
		t.Errorf("owed %d, by hand 1000.00 + 10.00 - 300.00 = 71000:\n%s", owed, c.book("car"))
	}
}

// A loan at 6 % was free of interest in March. On April 20 somebody enters that it costs 6 % again since April 1. The
// payment of April 15 has interest then, as it gets when the rate of March was 0.01 % instead of 0 %.
func TestARateCountsForPaymentsMadeAtZero(t *testing.T) {
	for _, march := range []string{"0.0001", "0"} {
		c := newDebtHome(t, onDay(2026, 2, 15), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 10_000_00, 1_000_00, 6, 15)}})
		c.send("chk", "car", dollars(1_000_00), onDay(2026, 2, 15))
		c.on(onDay(2026, 3, 1))
		_, _ = c.setTerms("car", march, loans.RateChanged, onDay(2026, 3, 1))
		for _, m := range []time.Month{3, 4} {
			c.on(onDay(2026, m, 15)).send("chk", "car", dollars(1_000_00), onDay(2026, m, 15))
		}
		c.on(onDay(2026, 4, 20))
		said, _ := c.setTerms("car", "0.06", loans.RateChanged, onDay(2026, 4, 1))
		// 10000.00 + 50.00 - 1000.00 - 1000.00 = 8050.00, and + 40.25 - 1000.00 = 7090.25. With 0.01 % March costs 8 cents.
		want := map[string]int64{"0": 7_090_25, "0.0001": 7_090_33}[march]
		if owed := c.loan("car").Owed.Amount; owed != want {
			t.Errorf("%s in March: owed %d, by hand %d; the form said %d months and %v:\n%s", march, owed, want, said.Months, said.OwedChange, c.book("car"))
		}
	}
}

// undoLater takes a change back from Activity after something else happened, so that it is no exact Undo.
func (c *debtHome) undoLater(receipt kernel.Receipt) {
	c.t.Helper()
	p, err := c.h.Activity.Plan(c.t.Context(), receipt.EntryID)
	c.must(err)
	_, err = c.h.Activity.Undo(c.t.Context(), receipt.EntryID, p.Stamp)
	c.must(err)
}

// setTerms gives a loan a rate through its form and returns what the form said and the change.
func (c *debtHome) setTerms(id, rate string, kind loans.RateKind, from time.Time) (loans.TermsPreview, kernel.Receipt) {
	c.t.Helper()
	form, err := c.h.Loans.Form(c.t.Context(), id)
	c.must(err)
	if !form.HasBookedInterest && !form.PaidAtZero {
		c.t.Errorf("the form of %s does not ask since when the rate counts", id)
	}
	e := form.Edit
	r := rateOfText(c.t, rate)
	e.Rate, e.RateKind, e.RateFrom = &r, kind, from
	said, err := c.h.Loans.PreviewTerms(c.t.Context(), e.Terms)
	c.must(err)
	receipt, err := c.h.Loans.SetTerms(c.t.Context(), e)
	c.must(err)
	return said, receipt
}

// A loan was free of interest from its start. Somebody enters in May that it costs 6 % since April 1, or only that it
// costs 6 %, and takes that back later.
func TestALoanThatWasFreeOfInterestGetsARate(t *testing.T) {
	free := func() *debtHome {
		c := newDebtHome(t, onDay(2026, 2, 15), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 10_000_00, 1_000_00, 0, 15)}})
		for _, m := range []time.Month{2, 3, 4} {
			c.on(onDay(2026, m, 15)).send("chk", "car", dollars(1_000_00), onDay(2026, m, 15))
		}
		return c.on(onDay(2026, 5, 2))
	}
	c := free()
	said, change := c.setTerms("car", "0.06", loans.RateChanged, onDay(2026, 4, 1))
	// 8000.00 is owed before the payment of April, so it costs 40.00.
	if owed := c.loan("car").Owed.Amount; owed != 7_040_00 || said.Months != 1 || said.OwedChange != dollars(40_00) {
		t.Errorf("6%% since April 1: owed %d, by hand 704000; the form said %d months and %v", owed, said.Months, said.OwedChange)
	}
	c.send("chk", "car", dollars(1_000_00), onDay(2026, 5, 2))
	c.undoLater(change)
	if got, want := c.book("car"), "car 2026-02-15 100000\ncar 2026-03-15 100000\ncar 2026-04-15 100000\ncar 2026-05-02 100000"; got != want {
		t.Errorf("after the Undo of the rate:\n%s\nwant only the payments", got)
	}
	c = free()
	said, _ = c.setTerms("car", "0.06", loans.RateUnchosen, time.Time{})
	if owed := c.loan("car").Owed.Amount; owed != 7_000_00 || said.Months != 0 {
		t.Errorf("6%% without a day: owed %d and %d months changed, want nothing booked to change", owed, said.Months)
	}
}

// A rate of zero since March was a mistake and is taken back from Activity: March and April cost what they cost
// without it, 47.75 on 9550.00 and so on.
func TestUndoOfAZeroRateBooksTheInterestOfThePaymentsSince(t *testing.T) {
	run := func(mistake bool) string {
		c := newDebtHome(t, onDay(2026, 2, 15), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 10_000_00, 1_000_00, 6, 15)}})
		c.send("chk", "car", dollars(1_000_00), onDay(2026, 2, 15))
		var change kernel.Receipt
		if c.on(onDay(2026, 3, 1)); mistake {
			_, change = c.setTerms("car", "0", loans.RateChanged, onDay(2026, 3, 1))
		}
		for _, m := range []time.Month{3, 4} {
			c.on(onDay(2026, m, 15)).send("chk", "car", dollars(1_000_00), onDay(2026, m, 15))
		}
		if mistake {
			c.undoLater(change)
		}
		return c.book("car")
	}
	if got, want := run(true), run(false); got != want {
		t.Errorf("after the Undo:\n%s\nwithout the mistake:\n%s", got, want)
	}
}

// A payment on a loan at 0 % is removed. Then somebody enters that it costs 6 % since April 1, and takes the removal back
// from Activity: the payment of April 15 costs 40.00 on 8000.00, as when it was never removed, and that of March nothing.
func TestAPaymentThatComesBackCostsTheRateOfNow(t *testing.T) {
	run := func(removed bool) string {
		c := newDebtHome(t, onDay(2026, 3, 15), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 9_000_00, 1_000_00, 0, 15)}})
		c.send("chk", "car", dollars(1_000_00), onDay(2026, 3, 15))
		c.on(onDay(2026, 4, 15)).send("chk", "car", dollars(1_000_00), onDay(2026, 4, 15))
		var removal kernel.Receipt
		if removed {
			refs, err := c.h.Transactions.Refs(t.Context(), []string{transfer.RowID("hand2", "out")})
			c.must(err)
			removal, err = c.h.Transactions.Remove(t.Context(), refs)
			c.must(err)
		}
		c.on(onDay(2026, 5, 2)).setTerms("car", "0.06", loans.RateChanged, onDay(2026, 4, 1))
		if removed {
			c.undoLater(removal)
		}
		return c.book("car")
	}
	got, want := run(true), run(false)
	if got != want || !strings.Contains(want, "-4000") {
		t.Errorf("after the Undo:\n%s\nwhen it was never removed:\n%s", got, want)
	}
}

// Debt names one yen less than Loans and Bills.
func TestDebtNamesTheAmountOfTheAccount(t *testing.T) {
	yen := carLoan("yen", 0, 0, 3, 20)
	yen.Currency, yen.OpeningBalance, yen.MinPayment = "JPY", money.New(-2_820_895, "JPY"), money.New(119_402, "JPY")
	c := newDebtHome(t, onDay(2026, 3, 10), store.Dataset{Settings: store.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"JPY": 0.0067})}, Accounts: []domain.Account{checkingOf(), yen}})
	l, d := c.loan("yen"), c.debt("yen")
	if l.Next.Payment != d.Next.Amount || l.Interest != d.Interest {
		t.Errorf("next payment: Loans %v, Debt %v; all interest: Loans %v, Debt %v", l.Next.Payment, d.Next.Amount, l.Interest, d.Interest)
	}
}

// One loan with one bill is asked for once.
func TestABillThatIsATinyBitShortStandsForTheLoan(t *testing.T) {
	yen := carLoan("yen", 0, 0, 3, 20)
	yen.Currency, yen.OpeningBalance, yen.MinPayment = "JPY", money.New(-1_000_000, "JPY"), money.New(50_000, "JPY")
	c := newDebtHome(t, onDay(2026, 3, 12), store.Dataset{Settings: store.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"JPY": 0.0067})},
		Accounts: []domain.Account{checkingOf(), yen}, Recurring: []domain.Recurring{debtBill("y", "Yen", 335_00, domain.CadenceMonthly, onDay(2026, 3, 20), "yen")}})
	before := c.home().Spendable
	c.setRate("JPY", "0.00671")
	if after := c.home().Spendable; after.BillsTotal.Amount > 336_00 {
		list, _ := c.asked("yen", onDay(2026, 3, 31))
		t.Errorf("a yen is 0.15%% dearer: bills on Home %v became %v, you can spend %v became %v; Bills %v", before.BillsTotal, after.BillsTotal, before.Left.Amount, after.Left.Amount, list)
	}
	c = newDebtHome(t, onDay(2026, 3, 10), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 10_000_00, 500_32, 6, 15)},
		Recurring: []domain.Recurring{debtBill("x", "Car", 500_31, domain.CadenceMonthly, onDay(2026, 3, 15), "car")}})
	if list, sum := c.asked("car", onDay(2026, 3, 31)); sum > 500_32 {
		t.Errorf("a bill of $500.31 for a payment of $500.32: Bills asks for %d: %v", sum, list)
	}
}

// A bill that was the payment of its loan stays that when a yen gets a fifth dearer or the lender asks for 5 % more, and
// one of $50.00 beside a payment of $500.00 is something extra.
func TestABillStaysThePaymentThatItWasMeantToBe(t *testing.T) {
	yen := carLoan("yen", 0, 0, 3, 20)
	yen.Currency, yen.OpeningBalance, yen.MinPayment = "JPY", money.New(-1_000_000, "JPY"), money.New(50_000, "JPY")
	bill := debtBill("y", "Yen", 335_00, domain.CadenceMonthly, onDay(2026, 3, 20), "yen")
	bill.CreatedAt = onDay(2026, 3, 1)
	c := newDebtHome(t, onDay(2026, 3, 12), store.Dataset{Settings: store.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"JPY": 0.0067})},
		Accounts: []domain.Account{checkingOf(), yen}, Recurring: []domain.Recurring{bill}})
	c.setRate("JPY", "0.0080")
	if list, _ := c.asked("yen", onDay(2026, 3, 31)); len(list) != 1 {
		t.Errorf("a yen is a fifth dearer, and Bills asks for %v", list)
	}
	if pays := c.loan("yen").Payment; pays != money.New(41_875, "JPY") {
		t.Errorf("Loans says %v each month, and $335.00 are 41,875 yen", pays)
	}

	car := func(amount int64) *debtHome {
		bill := debtBill("b", "Car", amount, domain.CadenceMonthly, onDay(2026, 3, 15), "car")
		bill.CreatedAt = onDay(2026, 3, 1)
		return newDebtHome(t, onDay(2026, 3, 2), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 10_000_00, 500_00, 6, 15)}, Recurring: []domain.Recurring{bill}})
	}
	c = car(500_00)
	form, err := c.h.Loans.Form(t.Context(), "car")
	c.must(err)
	more := dollars(525_00)
	form.Edit.Payment = &more
	_, err = c.h.Loans.SetTerms(t.Context(), form.Edit)
	c.must(err)
	if list, _ := c.asked("car", onDay(2026, 3, 31)); len(list) != 1 {
		t.Errorf("the lender asks for $525.00 now, and Bills asks for %v", list)
	}
	if list, sum := car(50_00).asked("car", onDay(2026, 3, 31)); sum != 550_00 {
		t.Errorf("$50.00 beside $500.00: Bills asks for %v", list)
	}
}

// Every bill of the debt is paid by a transfer by hand, on its day and with its amount.
func TestTransfersPayEveryBillOfADebt(t *testing.T) {
	month := func(id string, amount int64, day int) domain.Recurring {
		return debtBill(id, "Car "+id, amount, domain.CadenceMonthly, onDay(2026, 3, day), "car")
	}
	for name, bills := range map[string][]domain.Recurring{
		"two halves":      {month("a", 500_00, 1), month("b", 500_00, 15)},
		"payment, extra":  {month("extra", 50_00, 15)},
		"every two weeks": {debtBill("two", "Car", 500_00, domain.CadenceBiweekly, onDay(2026, 3, 6), "car")},
	} {
		t.Run(name, func(t *testing.T) {
			c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 20_000_00, 1_000_00, 6, 15)}, Recurring: bills})
			pay := map[int]int64{1: 500_00, 15: 500_00}
			switch name {
			case "payment, extra":
				pay = map[int]int64{15: 1_050_00}
			case "every two weeks":
				pay = map[int]int64{6: 500_00, 20: 500_00}
			}
			for day := 1; day <= 20; day++ {
				if amount := pay[day]; amount == 1_050_00 {
					c.on(onDay(2026, 3, day)).send("chk", "car", dollars(1_000_00), onDay(2026, 3, day))
					c.send("chk", "car", dollars(50_00), onDay(2026, 3, day))
				} else if amount > 0 {
					c.on(onDay(2026, 3, day)).send("chk", "car", dollars(amount), onDay(2026, 3, day))
				}
			}
			c.on(onDay(2026, 3, 26))
			if next := c.loan("car").Next; next.Day.Month() != time.April {
				t.Errorf("Loans names %s", next.Day.Format("01-02"))
			}
			if list, sum := c.asked("car", onDay(2026, 3, 31)); sum != 0 {
				t.Errorf("Loans says March is paid, and Bills still asks for %d: %v; Home counts %v as late", sum, list, c.home().Spendable.Late.Amount)
			}
		})
	}
}

// A bill is due on the 1st and its loan on the 28th. The first payment comes on the day of the bill, and nothing is late.
func TestABillOnAnotherDayThanItsLoanIsPaidOnItsDay(t *testing.T) {
	for _, days := range []struct{ bill, loan int }{{1, 28}, {28, 1}, {3, 25}, {25, 3}} {
		b := debtBill("a", "Car", 1_000_00, domain.CadenceMonthly, onDay(2026, 3, days.bill), "car")
		b.CreatedAt = onDay(2026, 2, 10)
		c := newDebtHome(t, onDay(2026, 2, 10), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 20_000_00, 1_000_00, 6, days.loan)}, Recurring: []domain.Recurring{b}})
		for _, m := range []time.Month{3, 4} {
			day := onDay(2026, m, days.bill)
			c.on(day).send("chk", "car", dollars(1_000_00), day)
			if list, sum := c.asked("car", day.AddDate(0, 0, 20)); sum != 0 {
				t.Errorf("bill on the %d, loan on the %d, paid on %s: Bills still asks for %v", days.bill, days.loan, day.Format("01-02"), list)
			}
		}
	}
}

// Nothing was paid in March. On April 16 come $2,000.00, for March and April, and nobody is asked for them again; $1,000.00
// are for March, so April is what is open.
func TestWhoIsTwoMonthsBehindPaysTheOldestFirst(t *testing.T) {
	for paid, want := range map[int64]string{2_000_00: "", 1_000_00: "04-15 100000", 1_400_00: "04-15 60000", 300_00: "03-15 70000"} {
		c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 20_000_00, 1_000_00, 6, 15)},
			Recurring: []domain.Recurring{debtBill("a", "Car", 1_000_00, domain.CadenceMonthly, onDay(2026, 3, 15), "car")}})
		c.on(onDay(2026, 4, 16)).send("chk", "car", dollars(paid), onDay(2026, 4, 16))
		list, _ := c.on(onDay(2026, 4, 18)).asked("car", onDay(2026, 4, 30))
		if got := strings.Join(list, ", "); got != want {
			t.Errorf("after %d Bills asks for %q, want %q", paid, got, want)
		}
	}
}

// $1,400.00 is owed without interest, $900.00 is paid a month, and June was missed.
func TestTheNextPaymentStartsWithWhatIsLate(t *testing.T) {
	c := newDebtHome(t, onDay(2026, 6, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 1_400_00, 900_00, 0, 28)}, Recurring: []domain.Recurring{debtBill("x", "Car", 900_00, domain.CadenceMonthly, onDay(2026, 6, 28), "car")}})
	c.on(onDay(2026, 7, 10))
	l := c.loan("car")
	next := l.Next
	if !next.Day.Equal(onDay(2026, 6, 28)) || next.Payment != dollars(900_00) || !l.Ends.Equal(onDay(2026, 7, 28)) {
		t.Errorf("Loans starts with %v on %s and ends %s, by hand 900.00 on 06-28 and 500.00 on 07-28", next.Payment, next.Day.Format("01-02"), l.Ends.Format("01-02"))
	}
	if d := c.debt("car"); d.Next.Amount != next.Payment || !d.Next.Day.Equal(next.Day) || !d.Done.Equal(l.Ends) || len(d.Years) != 1 || len(d.Years[0].Months) != 2 ||
		d.Years[0].Months[0].Paid != dollars(900_00) || d.Years[0].Months[1].Paid != dollars(500_00) {
		t.Errorf("Debt starts with %+v and has %+v", d.Next, d.Years)
	}
	for _, due := range c.dues(onDay(2026, 7, 31)) {
		if due.DebtID == "car" && due.Day.Equal(next.Day) && -due.Amount.Amount != next.Payment.Amount {
			list, _ := c.asked("car", onDay(2026, 7, 31))
			t.Errorf("July 28: Loans says %v, Bills %v (all: %v); Loans ends %s", next.Payment, due.Amount, list, c.loan("car").Ends.Format("2006-01-02"))
		}
	}
}

// A payment is behind, a part of it came, and the bill is paid twice a month: whatever Bills lists first is what Loans and
// Debt name next, on its day and with its amount. $300.00 of the $500.00 of March 1 came, and it is March 10.
func TestTheNextPaymentIsTheFirstLineOfBills(t *testing.T) {
	c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 20_000_00, 1_000_00, 6, 15)}, Recurring: []domain.Recurring{
		debtBill("a", "First half", 500_00, domain.CadenceMonthly, onDay(2026, 3, 1), "car"), debtBill("b", "Second half", 500_00, domain.CadenceMonthly, onDay(2026, 3, 15), "car")}})
	for _, step := range []struct {
		today, day time.Time
		pays       int64
		next       int64
	}{
		{onDay(2026, 3, 1), onDay(2026, 3, 1), 300_00, 200_00},
		{onDay(2026, 3, 10), onDay(2026, 3, 15), 200_00, 500_00},
		{onDay(2026, 3, 10), onDay(2026, 3, 15), 400_00, 100_00},
		{onDay(2026, 3, 20), onDay(2026, 4, 1), 100_00, 500_00},
	} {
		c.on(step.today).send("chk", "car", dollars(step.pays), step.today)
		l, d := c.loan("car"), c.debt("car")
		if next := l.Next; !next.Day.Equal(step.day) || next.Payment != dollars(step.next) {
			t.Errorf("on %s after %d: Loans names %v on %s, by hand %d on %s", step.today.Format("01-02"), step.pays, next.Payment, next.Day.Format("01-02"), step.next, step.day.Format("01-02"))
		}
		if !d.Next.Day.Equal(l.Next.Day) || d.Next.Amount != l.Next.Payment || !d.Done.Equal(l.Ends) || d.Interest != l.Interest {
			t.Errorf("Debt has %+v until %s with %v, Loans %+v until %s with %v", d.Next, d.Done, d.Interest, l.Next, l.Ends, l.Interest)
		}
	}
}

// A payment that was put on another day is due on that day on every page.
func TestAMovedPaymentIsDueOnItsNewDayEverywhere(t *testing.T) {
	c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 20_000_00, 1_000_00, 6, 15)},
		Recurring: []domain.Recurring{debtBill("a", "Car", 1_000_00, domain.CadenceMonthly, onDay(2026, 3, 15), "car")}})
	_, err := c.h.Recurring.Move(t.Context(), "a", onDay(2026, 3, 15), onDay(2026, 3, 25))
	c.must(err)
	list, _ := c.asked("car", onDay(2026, 3, 31))
	l, d := c.loan("car"), c.debt("car")
	if got := strings.Join(list, ", "); got != "03-25 100000" || !l.Next.Day.Equal(onDay(2026, 3, 25)) || !d.Next.Day.Equal(onDay(2026, 3, 25)) {
		t.Errorf("Bills %s, Loans %s, Debt %s, want March 25", got, l.Next.Day.Format("01-02"), d.Next.Day.Format("01-02"))
	}
}

// $200.00 are owed on a card with a bill of $250.00. That is what is due, on Bills and on Debt; the interest that is
// still to come is only in the estimate of what the card costs.
func TestACardIsDueWithWhatIsOwed(t *testing.T) {
	card := carLoan("visa", 200_00, 50_00, 18, 15)
	card.Type = domain.TypeCreditCard
	c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), card},
		Recurring: []domain.Recurring{debtBill("v", "Visa", 250_00, domain.CadenceMonthly, onDay(2026, 3, 15), "visa")}})
	_, sum := c.asked("visa", onDay(2026, 3, 31))
	if d := c.debt("visa"); sum != 200_00 || d.Next.Amount != dollars(200_00) {
		t.Errorf("Bills asks for %d and Debt for %v, and 200.00 are owed", sum, d.Next.Amount)
	}
}

// The first payment that the app knows of came on March 28 for March 15, as the bill says, with $400.00 of April; the
// rest of April came on its day. Loans says that both are paid, so both have their $200.00 of taxes.
func TestTaxesAreBookedForTheDueDateThatIsPaid(t *testing.T) {
	a := carLoan("car", 20_000_00, 1_000_00, 6, 15)
	in := dollars(200_00)
	a.PaymentIncludes = &in
	c := newDebtHome(t, onDay(2026, 3, 10), store.Dataset{Accounts: []domain.Account{checkingOf(), a}, Recurring: []domain.Recurring{debtBill("x", "Car", 1_000_00, domain.CadenceMonthly, onDay(2026, 3, 15), "car")}})
	c.on(onDay(2026, 3, 28)).send("chk", "car", dollars(1_000_00), onDay(2026, 3, 28))
	c.send("chk", "car", dollars(400_00), onDay(2026, 3, 28))
	c.on(onDay(2026, 4, 15)).send("chk", "car", dollars(600_00), onDay(2026, 4, 15))
	if next := c.loan("car").Next.Day; !next.Equal(onDay(2026, 5, 15)) {
		t.Fatalf("next %s", next)
	}
	// March 28 $1,000 pays March 15 (+100.00 interest + 200.00 taxes -> 19300.00); March 28 $400 opens April 15
	// (+96.50 interest -> 18996.50); April 15 $600 completes April 15 (+200.00 taxes, $0 interest -> 18596.50).
	if owed := c.loan("car").Owed.Amount; owed != 18_596_50 {
		t.Errorf("owed %d, by hand 1859650:\n%s", owed, c.book("car"))
	}
}

// A card asks for $50.00 at least, and the household pays $200.00 on it each month by a bill on the 3rd. $60.00 came in.
// Credit does not say "paid" while Bills has $140.00 open: both have the same day and the same rest.
func TestCreditIsPaidWhenTheBillIs(t *testing.T) {
	card := carLoan("visa", 2_000_00, 50_00, 18, 15)
	card.Type, card.CreditLimit = domain.TypeCreditCard, dollars(5_000_00)
	c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), card},
		Recurring: []domain.Recurring{debtBill("v", "Visa", 200_00, domain.CadenceMonthly, onDay(2026, 3, 3), "visa")}})
	for _, step := range []struct {
		today time.Time
		pays  int64
		due   time.Time
		paid  bool
		rest  int64
	}{
		{onDay(2026, 3, 2), 60_00, onDay(2026, 3, 3), false, 140_00},
		{onDay(2026, 3, 5), 40_00, onDay(2026, 3, 3), false, 100_00}, // two days late
		{onDay(2026, 3, 6), 100_00, onDay(2026, 4, 3), false, 200_00},
	} {
		c.on(step.today).send("chk", "visa", dollars(step.pays), step.today)
		page, err := c.h.Credit.Page(t.Context(), credit.View{})
		c.must(err)
		got := page.Cards[0]
		if !got.Due.Equal(step.due) || got.DuePaid != step.paid || got.DueLeast == nil || *got.DueLeast != dollars(step.rest) {
			t.Errorf("on %s: Credit has %s, paid %v, %v; want %s with %d", step.today.Format("01-02"), got.Due.Format("01-02"), got.DuePaid, got.DueLeast, step.due.Format("01-02"), step.rest)
		}
		if list, _ := c.asked("visa", step.due); len(list) != 1 || list[0] != fmt.Sprintf("%s %d", step.due.Format("01-02"), step.rest) {
			t.Errorf("on %s: Bills has %v", step.today.Format("01-02"), list)
		}
	}
}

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
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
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
	t   *testing.T
	h   *Host
	app *appstate.App
	now time.Time
	n   int
}

func onDay(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
func aprOf(v float64) *float64                   { return &v }

func newDebtHome(t *testing.T, now time.Time, ds store.Dataset) *debtHome {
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

func rateOfText(t *testing.T, s string) money.Rate {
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

func (c *debtHome) rate(id, rate string, kind loans.RateKind, from time.Time) loans.TermsPreview {
	c.t.Helper()
	form, err := c.h.Loans.Form(c.t.Context(), id)
	c.must(err)
	e := form.Edit
	r := rateOfText(c.t, rate)
	e.Rate, e.RateKind, e.RateFrom = &r, kind, from
	pre, err := c.h.Loans.PreviewTerms(c.t.Context(), e.Terms)
	c.must(err)
	_, err = c.h.Loans.SetTerms(c.t.Context(), e)
	c.must(err)
	return pre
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

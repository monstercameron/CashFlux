// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/duedate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func read[T any](t *testing.T, f *kerneltest.Fixture, load func(kernel.Reader) (T, error)) T {
	t.Helper()
	value, err := kernel.Query(t.Context(), f.Kernel, load)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func day(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }

func seeded(t *testing.T) *kerneltest.Fixture {
	f := kerneltest.New(t)
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "EUR", FXRates: currency.Quotes(map[string]float64{"USD": 0.5}), FreshnessOverrides: map[string]int{"checking": 3}})
	f.Store.Write(t, "settingskv", kernelread.PreferencesKey, `{"weekStart":"monday","payCycleAnchor":"2026-03-06"}`)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodWeekly, Limit: money.New(1000, "EUR")})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "euro", OwnerID: "bob", Name: "Euro", Currency: "EUR"}, domain.Account{ID: "dollar", OwnerID: "bob", Name: "Dollar", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "sunday", AccountID: "euro", CategoryID: "food", Date: day(15), Amount: money.New(-900, "EUR")},
		domain.Transaction{ID: "tuesday", AccountID: "dollar", CategoryID: "food", Date: day(17), Amount: money.New(-800, "USD")},
		domain.Transaction{ID: "refund", AccountID: "dollar", CategoryID: "food", Date: day(18), Amount: money.New(200, "USD")})
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "pair", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"tuesday", "refund"}, Amount: money.New(200, "USD")})
	kerneltest.Seed(t, f, kernel.Molecules, domain.Molecule{Name: "double_food", Formula: "budget_food_spent * 2"})
	return f
}

// Conditions and budgets agree on what was spent: this week only, converted, refunds taken off.
func TestConditionsAndBudgetsAgree(t *testing.T) {
	f := seeded(t)
	in := read(t, f, func(r kernel.Reader) (budgeting.ViewInput, error) { return kernelread.Budgets(r, kerneltest.Now) })
	view := budgeting.EvaluateViewBudget(kerneltest.All(t, f, kernel.Budgets)[0], in)
	if !view.Valid || view.Status.Spent != money.New(300, "EUR") {
		t.Fatalf("the budget says %+v (%v), want 3.00 EUR", view.Status.Spent, view.Error)
	}
	if want, _ := time.Parse(time.DateOnly, "2026-03-06"); !in.Period.PayCycleAnchor.Equal(want) || in.Base != "EUR" {
		t.Errorf("got %+v", in.Period)
	}
	data, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (map[string]float64, error) {
		d, err := kernelread.Conditions(r, kerneltest.Now)
		return d.Vars, err
	})
	if err != nil || data["budget_food_spent"] != 3 || data["double_food"] != 6 {
		t.Errorf("a condition sees %v and %v, want 3 and 6 (%v)", data["budget_food_spent"], data["double_food"], err)
	}
}

func TestDefaultsAndDamagedPreferences(t *testing.T) {
	f := kerneltest.New(t)
	if p := read(t, f, kernelread.Preferences); p.PayCycleAnchor != "" {
		t.Errorf("got %+v", p)
	}
	for _, raw := range []string{"{", `{"payCycleAnchor":"soon"}`} {
		f.Store.Write(t, "settingskv", kernelread.PreferencesKey, raw)
		_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (budgeting.ViewInput, error) { return kernelread.Budgets(r, kerneltest.Now) })
		if raw == "{" && err == nil {
			t.Errorf("damaged preferences were read as if nothing was wrong")
		}
	}
}

func TestFreshnessWindows(t *testing.T) {
	household := read(t, seeded(t), kernel.Settings)
	if got := kernelread.FreshnessWindows(household)[domain.TypeChecking]; got != 3 {
		t.Errorf("the household's own window is ignored: %d days", got)
	}
}

func TestBudgetsLoadsAccounts(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
		domain.Account{ID: "loan", Name: "Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b-car", Name: "Car", CategoryID: "cat-car", Period: domain.PeriodMonthly, Limit: money.New(50000, "USD")},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "r-car", Label: "Car payment", AccountID: "chk", CategoryID: "cat-car", Amount: money.New(-40000, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(15)},
	)
	// Transfer to savings (non-liability) with matching label must NOT count as PaidByTransfer when Accounts are loaded.
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tx-sav-out", AccountID: "chk", TransferAccountID: "sav", Date: day(15), Desc: "Car payment", Amount: money.New(-40000, "USD")},
		domain.Transaction{ID: "tx-sav-in", AccountID: "sav", TransferAccountID: "chk", Date: day(15), Desc: "Car payment", Amount: money.New(40000, "USD")},
	)
	in := read(t, f, func(r kernel.Reader) (budgeting.ViewInput, error) { return kernelread.Budgets(r, kerneltest.Now) })
	if len(in.Accounts) != 3 {
		t.Fatalf("len(in.Accounts) = %d, want 3", len(in.Accounts))
	}
	view := budgeting.EvaluateViewBudget(kerneltest.All(t, f, kernel.Budgets)[0], in)
	if !view.Valid {
		t.Fatalf("EvaluateViewBudget: %v", view.Error)
	}
	if view.Committed.PaidByTransfer.Amount != 0 {
		t.Errorf("PaidByTransfer for checking->savings transfer = %v, want 0", view.Committed.PaidByTransfer)
	}
}

// Whoever has a style of their own sees days in it, and everybody else in the one of the household.
func TestDateStyleOfAPerson(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ann", Prefs: domain.MemberPrefs{DateStyle: "iso"}}, domain.Member{ID: "ben"},
		domain.Member{ID: "cy", Prefs: domain.MemberPrefs{DateStyle: "roman"}})
	of := func(member string) prefs.DateStyle {
		return read(t, f, func(r kernel.Reader) (prefs.DateStyle, error) { return kernelread.DateStyle(r, member) })
	}
	for _, household := range []prefs.DateStyle{prefs.DateLong, prefs.DateEU} {
		f.Store.Write(t, "settingskv", kernelread.PreferencesKey, `{"dateStyle":"`+string(household)+`"}`)
		for member, want := range map[string]prefs.DateStyle{"ann": prefs.DateISO, "ben": household, "cy": household, "nobody": household, "": household} {
			if got := of(member); got != want {
				t.Errorf("the household has %s: %q sees %s, want %s", household, member, got, want)
			}
		}
	}
	f.Store.Write(t, "settingskv", kernelread.PreferencesKey, "{")
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (prefs.DateStyle, error) { return kernelread.DateStyle(r, "ann") }); err == nil {
		t.Error("damaged preferences were read as if nothing was wrong")
	}
}

// A day that somebody types is read in the order in which the app writes it for them.
func TestTypedDays(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ann", Prefs: domain.MemberPrefs{DateStyle: "eu"}}, domain.Member{ID: "ben"})
	for _, c := range []struct {
		household prefs.DateStyle
		language  string
		member    string
		want      duedate.Order
	}{
		{prefs.DateLong, "", "ben", duedate.MonthFirst}, {prefs.DateLong, "en", "ben", duedate.MonthFirst}, {prefs.DateLong, "es", "ben", duedate.EitherWay},
		{prefs.DateISO, "es", "ben", duedate.EitherWay}, {prefs.DateUS, "es", "ben", duedate.MonthFirst}, {prefs.DateEU, "es", "ben", duedate.DayFirst},
		{prefs.DateEU, "en", "ben", duedate.DayFirst}, {prefs.DateUS, "en", "ann", duedate.DayFirst},
	} {
		f.Store.Write(t, "settingskv", kernelread.PreferencesKey, `{"dateStyle":"`+string(c.household)+`"}`)
		f.Store.Write(t, "settingskv", kernelread.LanguageKey, c.language)
		got := read(t, f, func(r kernel.Reader) (duedate.How, error) { return kernelread.TypedDays(r, c.member) })
		if got.Order != c.want {
			t.Errorf("%+v: got %d", c, got.Order)
		}
	}
	for start, want := range map[string]time.Weekday{"monday": time.Monday, "saturday": time.Saturday, "": time.Sunday} {
		f.Store.Write(t, "settingskv", kernelread.PreferencesKey, `{"weekStart":"`+start+`"}`)
		if got := read(t, f, func(r kernel.Reader) (duedate.How, error) { return kernelread.TypedDays(r, "ann") }); got.WeekStart != want {
			t.Errorf("a week that starts on %q: got %v", start, got.WeekStart)
		}
	}
	f.Store.Write(t, "settingskv", kernelread.PreferencesKey, "{")
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (duedate.How, error) { return kernelread.TypedDays(r, "ann") }); err == nil {
		t.Error("damaged preferences were read as if nothing was wrong")
	}
}

// SPDX-License-Identifier: MIT

package setup_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// smallSample is a sample household with one account, one purchase and a rate.
func smallSample(tx *kernel.Tx) (settings.Settings, error) {
	return settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.08}), FlexBudget: 50000}, errors.Join(
		kernel.Put(tx, kernel.Members, domain.Member{ID: "m-marcus", Name: "Marcus", Role: domain.RoleOwner}),
		kernel.Put(tx, kernel.Accounts, account("sample-checking", "Sample checking", domain.TypeChecking)),
		kernel.Put(tx, kernel.Transactions, purchase("sample-coffee", "sample-checking", tx.Today())),
	)
}

func account(id, name string, kind domain.AccountType) domain.Account {
	return domain.Account{ID: id, Name: name, Type: kind, Class: kind.Class(), Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.Zero("USD")}
}

func purchase(id, accountID string, day time.Time) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: accountID, Date: day, Payee: "Coffee", Desc: "Coffee", Amount: money.New(-450, "USD")}
}

func item(id, name string, amount int64, days int) domain.Recurring {
	return domain.Recurring{ID: id, Label: name, Amount: money.New(amount, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(days)}
}

// day is a day of the household, counted from today.
func day(days int) time.Time { return time.Date(2026, time.March, 18+days, 0, 0, 0, 0, time.UTC) }

func open(t *testing.T) (*kerneltest.Fixture, setup.API) {
	t.Helper()
	f := kerneltest.New(t)
	return f, setup.New(f.Kernel, smallSample)
}

func read(t *testing.T, area setup.API, languages ...string) setup.Page {
	t.Helper()
	page, err := area.Page(t.Context(), setup.View{Languages: languages})
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func problem(t *testing.T, err error, field, code string) {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || !slices.ContainsFunc(invalid.Problems, func(p kernel.Problem) bool { return p.Field == field && p.Code == code }) {
		t.Errorf("err = %v, want %s at %q", err, code, field)
	}
}

// add stores records with a command, as the areas do that the setup sends people to.
func add(t *testing.T, f *kerneltest.Fixture, needs kernel.Access, plan func(tx *kernel.Tx) error) kernel.Receipt {
	t.Helper()
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.add", Needs: needs, Plan: plan})
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func TestANewHousehold(t *testing.T) {
	f, area := open(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m-you", Name: "You", IsDefault: true})
	page := read(t, area, "de", "en-GB")
	if page.Today != day(0) || !page.CanEdit || page.Sample || page.CurrencyFixed || page.Own != (setup.Own{}) {
		t.Errorf("page = %+v", page)
	}
	if page.Currency != "GBP" || page.WeekStart != prefs.WeekMonday || page.Currencies[0] != "GBP" || len(page.Currencies) != len(currency.Codes()) {
		t.Errorf("currency = %q, weeks start on %q, choices %q", page.Currency, page.WeekStart, page.Currencies)
	}
	if !slices.IsSorted(page.Currencies[1:]) {
		t.Errorf("not by code: %q", page.Currencies)
	}
	want := []setup.StepState{{Step: setup.Currency}, {Step: setup.Accounts}, {Step: setup.Bills}, {Step: setup.Pay}, {Step: setup.Categories}, {Step: setup.People}}
	if !slices.Equal(page.Steps, want) || page.Next != setup.Currency {
		t.Errorf("steps = %+v, next %q", page.Steps, page.Next)
	}
	if len(page.People) != 0 || page.Unnamed != "m-you" {
		t.Errorf("people = %+v, unnamed %q", page.People, page.Unnamed)
	}
	if !slices.Equal(page.Ahead, []setup.FirstStep{setup.FirstTransaction, setup.FirstBudget, setup.FirstGoal}) {
		t.Errorf("ahead = %q", page.Ahead)
	}
	if page := read(t, area, "de"); page.Currency != "" || page.WeekStart != prefs.WeekSunday || !slices.IsSorted(page.Currencies) {
		t.Errorf("without a region: %q, %q", page.Currency, page.WeekStart)
	}
	// Antarctica has no currency, and its weeks start on Monday all the same.
	if page := read(t, area, "en-AQ"); page.Currency != "" || page.WeekStart != prefs.WeekMonday {
		t.Errorf("a region without a currency: %q, %q", page.Currency, page.WeekStart)
	}
}

// The ids are not in the order in which the people were added.
func TestPeopleAreInTheOrderTheyWereAdded(t *testing.T) {
	f, area := open(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "r10", Name: "Third", Order: 3}, domain.Member{ID: "r9", Name: "Second", Order: 2}, domain.Member{ID: "z", Name: "First"})
	want := []setup.Person{{ID: "z", Name: "First"}, {ID: "r9", Name: "Second"}, {ID: "r10", Name: "Third"}}
	if page := read(t, area); !slices.Equal(page.People, want) {
		t.Errorf("people = %+v, want %+v", page.People, want)
	}
}

func TestStepsAreDoneWhereverTheyWereAnswered(t *testing.T) {
	f, area := open(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "maya", Name: "Maya"}, domain.Member{ID: "tom", Name: "Tom"})
	old := account("old", "Old", domain.TypeSavings)
	old.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, old)
	paused := item("gym", "Gym", -3000, 1)
	paused.Paused = true
	kerneltest.Seed(t, f, kernel.Recurring, item("rent", "Rent", -140000, 14), item("phone", "phone", -4000, 14), item("late", "Water", -2000, -3),
		item("job", "Paycheck", 215000, 2), paused, item("free", "Free", 0, 2))
	page := read(t, area)
	want := []setup.StepState{
		{Step: setup.Currency, Done: true},
		{Step: setup.Accounts}, // an archived account pays nothing
		{Step: setup.Bills, Done: true, Count: 3},
		{Step: setup.Pay, Done: true, Count: 1},
		{Step: setup.Categories},
		{Step: setup.People, Done: true, Count: 2},
	}
	if !slices.Equal(page.Steps, want) || page.Next != setup.Accounts {
		t.Errorf("steps = %+v, next %q", page.Steps, page.Next)
	}
	var names []string
	for _, bill := range page.Bills {
		names = append(names, bill.Name)
		if !bill.Amount.IsPositive() {
			t.Errorf("%s costs %v", bill.Name, bill.Amount)
		}
	}
	if !slices.Equal(names, []string{"Water", "phone", "Rent"}) {
		t.Errorf("bills = %q", names)
	}
	if want := (setup.Regular{ID: "job", Name: "Paycheck", Amount: money.New(215000, "USD"), Next: day(2), Every: domain.CadenceMonthly}); page.Pay[0] != want {
		t.Errorf("pay = %+v", page.Pay[0])
	}
}

// Nobody has chosen the preset of a new household, until an amount stands in it.
func TestThePresetCountsOnceAnAmountIsRecorded(t *testing.T) {
	f, area := open(t)
	kerneltest.Seed(t, f, kernel.Recurring, item("rent", "Rent", -140000, 14))
	page := read(t, area, "de-DE")
	if !page.CurrencyFixed || page.Currency != "USD" || page.WeekStart != prefs.WeekSunday || !page.Steps[0].Done {
		t.Errorf("fixed %v, %q, %q, %+v", page.CurrencyFixed, page.Currency, page.WeekStart, page.Steps[0])
	}
	_, err := area.SetCurrency(t.Context(), "EUR", prefs.WeekMonday)
	problem(t, err, "currency", setup.ProblemCurrencyFixed)
	if _, err := area.SetCurrency(t.Context(), "USD", prefs.WeekMonday); err != nil {
		t.Errorf("the same currency: %v", err)
	}
	if got := read(t, area).WeekStart; got != prefs.WeekMonday {
		t.Errorf("weeks start on %q", got)
	}
}

// An income typed as a plain number is an amount in the household's currency too.
func TestATypedIncomeFixesTheCurrency(t *testing.T) {
	f, area := open(t)
	f.Store.Write(t, "settingskv", prefs.StorageKey, `{"monthlyIncomeMinor":430000}`)
	if !read(t, area).CurrencyFixed {
		t.Error("the income would become an amount in another currency")
	}
	_, err := area.LoadSample(t.Context())
	problem(t, err, "", setup.ProblemNotEmpty)
}

func TestSetCurrency(t *testing.T) {
	f, area := open(t)
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.08}), OpenAIModel: "some-model"})
	f.Store.Write(t, "settingskv", prefs.StorageKey, `{"theme":"dark","fromTheFuture":[1]}`)
	_, err := area.SetCurrency(t.Context(), "EUR", prefs.WeekMonday)
	problem(t, err, "currency", setup.ProblemCurrencyFixed) // the rate would mean something else
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", OpenAIModel: "some-model"})
	before := f.Store.Dump()
	receipt, err := area.SetCurrency(t.Context(), "EUR", prefs.WeekMonday)
	if err != nil {
		t.Fatal(err)
	}
	page := read(t, area, "en-US")
	if page.Currency != "EUR" || page.WeekStart != prefs.WeekMonday || !page.Steps[0].Done || page.Next != setup.Accounts {
		t.Errorf("page = %+v", page)
	}
	stored, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (settings.Settings, error) { return kernel.Settings(r) })
	if err != nil || stored.BaseCurrency != "EUR" || len(stored.FXRates) != 0 || stored.OpenAIModel != "some-model" {
		t.Errorf("settings = %+v, %v", stored, err)
	}
	if kept := f.Store.Dump()["settingskv"][prefs.StorageKey]; !strings.Contains(kept, `fromTheFuture\":[1]`) || !strings.Contains(kept, `dark`) {
		t.Errorf("preferences = %s", kept)
	}
	if again, err := area.SetCurrency(t.Context(), "EUR", prefs.WeekMonday); err != nil || again.Changed() {
		t.Errorf("again: %+v, %v", again, err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Errorf("undo: %v, left %v", err, f.Store.Dump())
	}
}

func TestSetCurrencyRefuses(t *testing.T) {
	_, area := open(t)
	for _, code := range []string{"", "usd", "XXX", "Dollar"} {
		_, err := area.SetCurrency(t.Context(), code, prefs.WeekSunday)
		problem(t, err, "currency", setup.ProblemCurrency)
	}
	_, err := area.SetCurrency(t.Context(), "nothing", "tuesday")
	problem(t, err, "currency", setup.ProblemCurrency)
	problem(t, err, "weekStart", setup.ProblemWeekStart)
}

func TestSkip(t *testing.T) {
	f, area := open(t)
	next := func(step, want setup.Step) {
		t.Helper()
		if _, err := area.Skip(t.Context(), step); err != nil {
			t.Fatal(err)
		}
		if got := read(t, area).Next; got != want {
			t.Errorf("after %q comes %q, want %q", step, got, want)
		}
	}
	next(setup.Bills, setup.Currency)
	next(setup.Currency, setup.Accounts)
	next(setup.Accounts, setup.Accounts) // without an account Home has nothing to say
	if receipt, err := area.Skip(t.Context(), setup.Bills); err != nil || receipt.Changed() {
		t.Errorf("twice: %+v, %v", receipt, err)
	}
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "Checking", domain.TypeChecking))
	page := read(t, area)
	if page.Next != setup.Pay || !page.Steps[2].Skipped || page.Steps[1].Skipped || !page.Steps[0].Done {
		t.Errorf("steps = %+v, next %q", page.Steps, page.Next)
	}
	next(setup.Pay, setup.Categories)
	next(setup.Categories, setup.People)
	next(setup.People, "")
	if receipt, err := area.Skip(t.Context(), setup.Accounts); err != nil || receipt.Changed() {
		t.Errorf("a step that is done: %+v, %v", receipt, err)
	}
	_, err := area.Skip(t.Context(), "income")
	problem(t, err, "", setup.ProblemStep)
}

func TestWhoMayDoWhat(t *testing.T) {
	f, area := open(t)
	f.Identity.Become(domain.RoleViewer)
	page := read(t, area)
	if page.CanEdit || page.Steps != nil || page.Next != "" {
		t.Errorf("a viewer: %+v", page)
	}
	before := f.Store.Dump()
	for name, do := range commands(area) {
		if _, err := do(t); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s by a viewer: %v", name, err)
		}
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("something was written")
	}
	f.Identity.Become(domain.RoleAdmin)
	page = read(t, area)
	if !page.CanEdit || len(page.Steps) != 5 || page.Steps[4].Step != setup.Categories {
		t.Errorf("somebody who may not add people: %+v", page.Steps)
	}
	_, err := area.Skip(t.Context(), setup.People)
	problem(t, err, "", setup.ProblemStep)
}

func commands(area setup.API) map[string]func(*testing.T) (kernel.Receipt, error) {
	return map[string]func(*testing.T) (kernel.Receipt, error){
		"SetCurrency": func(t *testing.T) (kernel.Receipt, error) {
			return area.SetCurrency(t.Context(), "CAD", prefs.WeekMonday)
		},
		"Skip": func(t *testing.T) (kernel.Receipt, error) { return area.Skip(t.Context(), setup.Pay) },
		"AddCategories": func(t *testing.T) (kernel.Receipt, error) {
			return area.AddCategories(t.Context(), []setup.Starter{{Key: "travel", Name: "Travel"}, {Key: "salary", Name: "Salary"}})
		},
		"LoadSample": func(t *testing.T) (kernel.Receipt, error) { return area.LoadSample(t.Context()) },
	}
}

func TestEveryCommandIsAllOrNothing(t *testing.T) {
	full := errors.New("the disk is full")
	for name := range commands(nil) {
		t.Run(name, func(t *testing.T) {
			f, area := open(t)
			kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m-you", Name: "You"})
			before := f.Store.Dump()
			f.Store.FailCommits(full)
			if _, err := commands(area)[name](t); !errors.Is(err, full) || !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Errorf("a save that failed: %v", err)
			}
			f.Store.FailCommits(nil)
			receipt, err := commands(area)[name](t)
			if err != nil || !receipt.Changed() {
				t.Fatalf("receipt = %+v, %v", receipt, err)
			}
			if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Errorf("undo: %v, left %v", err, f.Store.Dump())
			}
		})
	}
}

func TestADamagedRecordIsAnError(t *testing.T) {
	for _, tt := range []struct{ table, id string }{
		{"settings", "app"}, {"settingskv", prefs.StorageKey}, {"appkv", "cashflux:setup:skipped"}, {"budgets", "x"}, {"accounts", "x"},
		{"recurring", "x"}, {"members", "x"}, {"subcancellations", "x"},
	} {
		t.Run(tt.table, func(t *testing.T) {
			f, area := open(t)
			f.Unreadable("a record is damaged on purpose")
			f.Store.Write(t, tt.table, tt.id, 7)
			if _, err := area.Page(t.Context(), setup.View{}); err == nil {
				t.Error("the page says nothing")
			}
			for name, do := range commands(area) {
				if _, err := do(t); err == nil {
					t.Errorf("%s says nothing", name)
				}
			}
		})
	}
	f, area := open(t)
	f.Unreadable("the preferences are damaged on purpose")
	f.Store.Write(t, "settingskv", prefs.StorageKey, "{")
	if _, err := area.SetCurrency(t.Context(), "CAD", prefs.WeekMonday); err == nil {
		t.Error("damaged preferences were written over")
	}
}

func TestWhatAFormOffers(t *testing.T) {
	f, area := open(t)
	other := account("euro", "Zürich", domain.TypeSavings)
	other.Currency, other.OpeningBalance = "EUR", money.Zero("EUR")
	kerneltest.Seed(t, f, kernel.Accounts, account("card", "Card", domain.TypeCreditCard), account("wallet", "wallet", domain.TypeCash), other,
		account("a2", "Same", domain.TypeChecking), account("a1", "Same", domain.TypeChecking), account("house", "House", domain.TypeProperty), account("loan", "Loan", domain.TypeLoan))
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", DefaultAccountID: "wallet"})
	page := read(t, area)
	ids := func(list []setup.Choice) (out []string) {
		for _, c := range list {
			out = append(out, c.AccountID)
		}
		return out
	}
	if got := ids(page.PaidInto); !slices.Equal(got, []string{"wallet", "a1", "a2", "euro"}) {
		t.Errorf("paid into %q", got)
	}
	if got := ids(page.PaidFrom); !slices.Equal(got, []string{"wallet", "a1", "a2", "euro", "card"}) {
		t.Errorf("paid from %q", got)
	}
	if got := page.PaidInto[3]; got.Currency != "EUR" || got.Name != "Zürich" {
		t.Errorf("choice = %+v", got)
	}
	if !slices.Equal(page.PayRhythms, []setup.Rhythm{"biweekly", "weekly", "semimonthly", "every-4-weeks", "monthly", "quarterly", "twice-a-year", "yearly"}) {
		t.Errorf("pay comes %q", page.PayRhythms)
	}
	if !slices.Equal(page.BillRhythms, []setup.Rhythm{"monthly", "weekly", "biweekly", "semimonthly", "every-4-weeks", "quarterly", "twice-a-year", "yearly"}) {
		t.Errorf("bills come %q", page.BillRhythms)
	}
	kinds := make(map[domain.AccountType]setup.Kind)
	for _, kind := range page.Kinds {
		kinds[kind.Type] = kind
	}
	if page.Kinds[0].Type != domain.TypeChecking || len(kinds) != len(domain.AllAccountTypes) {
		t.Errorf("kinds = %+v", page.Kinds)
	}
	for _, want := range []setup.Kind{
		{Type: domain.TypeCash, Asks: setup.AsksHeld, Turns: true},
		{Type: domain.TypeCreditCard, Asks: setup.AsksOwed, Turns: true},
		{Type: domain.TypeMortgage, Asks: setup.AsksOwed, Turns: true},
		{Type: domain.TypeRetirement, Asks: setup.AsksHeld},
		{Type: domain.TypeProperty, Asks: setup.AsksWorth},
		{Type: domain.TypeOther, Asks: setup.AsksWorth},
	} {
		if kinds[want.Type] != want {
			t.Errorf("%s = %+v, want %+v", want.Type, kinds[want.Type], want)
		}
	}
}

func TestLoadSample(t *testing.T) {
	f, area := open(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m-you", Name: "You"})
	if _, err := area.SetCurrency(t.Context(), "CAD", prefs.WeekMonday); err != nil {
		t.Fatal(err)
	}
	if _, err := area.LoadSample(t.Context()); err != nil {
		t.Fatal(err)
	}
	page := read(t, area)
	if !page.Sample || page.Own.Added+page.Own.Changed != 0 || page.Own.Unknown || page.Currency != "USD" || len(page.People) != 1 || page.Unnamed != "" || page.WeekStart != prefs.WeekMonday {
		t.Errorf("page = %+v", page)
	}
	_, err := area.LoadSample(t.Context())
	problem(t, err, "", setup.ProblemNotEmpty)
}

// The sample never takes the place of something that somebody entered.
func TestLoadSampleNeedsAnEmptyHousehold(t *testing.T) {
	for name, seed := range map[string]func(t *testing.T, f *kerneltest.Fixture){
		"an account": func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Accounts, account("a", "A", domain.TypeCash))
		},
		"a name": func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m-you", Name: "Maya"})
		},
		"a second name": func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "tom", Name: "You"})
		},
		"an owner and an editor": func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m-you", Name: "You", Role: domain.RoleOwner}, domain.Member{ID: "ben", Name: "Ben", Role: domain.RoleAdmin})
			f.Identity.Become(domain.RoleAdmin)
		},
		"a task": func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Tasks, domain.Task{ID: "t", Title: "Call the bank"})
		},
		"a category": func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "c", Name: "Food"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, area := open(t)
			seed(t, f)
			before := f.Store.Dump()
			_, err := area.LoadSample(t.Context())
			problem(t, err, "", setup.ProblemNotEmpty)
			if !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Error("something was written")
			}
		})
	}
	broken := errors.New("no sample")
	f := kerneltest.New(t)
	area := setup.New(f.Kernel, func(*kernel.Tx) (settings.Settings, error) { return settings.Settings{}, broken })
	if _, err := area.LoadSample(t.Context()); !errors.Is(err, broken) || len(f.Store.Dump()) != 0 {
		t.Errorf("err = %v, left %v", err, f.Store.Dump())
	}
}

// Whatever a person added goes with the sample only after they were told how much it is, and an undo
// brings all of it back exactly.
func TestStartOwn(t *testing.T) {
	f, area := open(t)
	_, err := area.StartOwn(t.Context(), "")
	problem(t, err, "", setup.ProblemNoSample)
	if _, err := area.LoadSample(t.Context()); err != nil {
		t.Fatal(err)
	}
	add(t, f, kernel.EditRecords, func(tx *kernel.Tx) error { // an own purchase on a sample account, and an own account
		return errors.Join(kernel.Put(tx, kernel.Transactions, purchase("own-lunch", "sample-checking", tx.Today())),
			kernel.Put(tx, kernel.Accounts, account("own", "Own", domain.TypeCash)))
	})
	add(t, f, kernel.Automatic, func(tx *kernel.Tx) error { // the app books by itself
		return kernel.Put(tx, kernel.Transactions, purchase("booked", "sample-checking", tx.Today()))
	})
	rename := func(name string) kernel.Receipt {
		return add(t, f, kernel.EditRecords, func(tx *kernel.Tx) error {
			mine, err := kernel.Require(tx, kernel.Accounts, "sample-checking")
			mine.Name = name
			return errors.Join(err, kernel.Put(tx, kernel.Accounts, mine))
		})
	}
	if _, err := f.Undo(t.Context(), rename("A try")); err != nil {
		t.Fatal(err)
	}
	if own := read(t, area).Own; own.Added != 2 || own.Changed != 0 {
		t.Errorf("a change that was undone counts: %+v", own)
	}
	rename("My bank")
	gone := add(t, f, kernel.EditRecords, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, purchase("mistake", "own", tx.Today()))
	})
	if _, err := f.Undo(t.Context(), gone); err != nil {
		t.Fatal(err)
	}
	removed := add(t, f, kernel.EditRecords, func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Transactions, "sample-coffee")
		return err
	})
	if _, err := f.Undo(t.Context(), removed); err != nil { // brought back, not added
		t.Fatal(err)
	}
	f.Store.Write(t, "settingskv", "cashflux:theme", "dark")
	f.Store.Write(t, "settingskv", "cashflux:look", `{"accent":"#123456","scale":125}`)
	f.Store.Write(t, "settingskv", "cashflux:taxes", "{}")
	f.Store.Write(t, "settingskv", "cashflux:not-known-here", "1")
	f.Store.Write(t, "appkv", "cashflux:layout", "[]")
	f.Store.Write(t, "settingskv", prefs.StorageKey, `{"accent":"#123456","budgetIncomeMode":"average","monthlyIncomeMinor":1,"weekStart":"monday"}`)
	told := read(t, area).Own
	if told.Added != 2 || told.Changed != 1 || told.Unknown {
		t.Fatalf("own = %+v, want 2 added and 1 changed", told)
	}
	// On another device one entry is added and one removed: as many as before, and not the same.
	add(t, f, kernel.EditRecords, func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Transactions, "own-lunch")
		return errors.Join(err, kernel.Put(tx, kernel.Transactions, purchase("own-dinner", "sample-checking", tx.Today())))
	})
	_, err = area.StartOwn(t.Context(), told.Mark)
	problem(t, err, "", setup.ProblemOwn)
	if now := read(t, area).Own; now.Added != 2 || now.Mark == told.Mark {
		t.Errorf("own = %+v", now)
	} else {
		told = now
	}

	before := f.Store.Dump()
	f.Store.FailCommits(errors.New("the disk is full"))
	if _, err := area.StartOwn(t.Context(), told.Mark); err == nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Errorf("a save that failed: %v", err)
	}
	f.Store.FailCommits(nil)
	receipt, err := area.StartOwn(t.Context(), told.Mark)
	if err != nil {
		t.Fatal(err)
	}
	after := f.Store.Dump()
	if len(after) != 2 || len(after["settings"]) != 1 || len(after["settingskv"]) != 3 || after["settingskv"]["cashflux:look"] != before["settingskv"]["cashflux:look"] {
		t.Errorf("left %v", after)
	}
	var kept string
	if err := json.Unmarshal([]byte(after["settingskv"][prefs.StorageKey]), &kept); err != nil || kept != `{"accent":"#123456","weekStart":"monday"}` {
		t.Errorf("preferences = %s, %v", kept, err)
	}
	if page := read(t, area); page.Sample || page.CurrencyFixed || page.Currency != "" || page.Next != setup.Currency || len(page.People) != 0 {
		t.Errorf("page = %+v", page)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatalf("undo: %v", err)
	}
	if page := read(t, area); !page.Sample || page.Own != told {
		t.Errorf("after the undo: sample %v, own %+v", page.Sample, page.Own)
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := area.StartOwn(t.Context(), told.Mark); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer: %v", err)
	}
}

// What the app writes beside a purchase is not another thing that somebody added, and a link that somebody makes is one.
func TestWhatTheAppAddsIsNotCountedAsTheirs(t *testing.T) {
	f, area := open(t)
	if _, err := area.LoadSample(t.Context()); err != nil {
		t.Fatal(err)
	}
	link := func(tx *kernel.Tx, id string) error {
		return kernel.Put(tx, kernel.TxnLinks, domain.EventLink(id, "own-lunch", tx.Now()))
	}
	add(t, f, kernel.EditRecords, func(tx *kernel.Tx) error {
		return errors.Join(kernel.Put(tx, kernel.Transactions, purchase("own-lunch", "sample-checking", tx.Today())), link(tx, "bill"),
			kernel.Put(tx, kernel.BalanceSnapshots, domain.BalanceSnapshot{ID: "today", AccountID: "sample-checking", BalanceMinor: 100, Currency: "USD", AsOf: tx.Now()}))
	})
	if own := read(t, area).Own; own.Added != 1 || own.Changed != 0 {
		t.Errorf("of one purchase it counts %+v", own)
	}
	add(t, f, kernel.EditRecords, func(tx *kernel.Tx) error { return link(tx, "trip") })
	if own := read(t, area).Own; own.Added != 2 || own.Changed != 0 {
		t.Errorf("with a link that somebody made it counts %+v", own)
	}
}

// The people of a household that is not the sample stay, whoever asks.
func TestStartOwnKeepsARealHousehold(t *testing.T) {
	f, area := open(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana", Role: domain.RoleOwner}, domain.Member{ID: "ben", Name: "Ben", Role: domain.RoleAdmin})
	kerneltest.Seed(t, f, kernel.Accounts, account("a", "A", domain.TypeCash))
	before := f.Store.Dump()
	for _, role := range []domain.MemberRole{domain.RoleAdmin, domain.RoleOwner} {
		f.Identity.Become(role)
		_, err := area.StartOwn(t.Context(), read(t, area).Own.Mark)
		problem(t, err, "", setup.ProblemNoSample)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("something is gone")
	}
}

// A sample from before the history, or from longer ago than it reaches, cannot say what is in it.
func TestOwnIsUnknownWithoutTheDayItWasLoaded(t *testing.T) {
	f, area := open(t)
	f.Store.Write(t, "appkv", "cashflux:sampleActive", "1")
	kerneltest.Seed(t, f, kernel.Accounts, account("maybe-own", "Checking", domain.TypeChecking))
	own := read(t, area).Own
	if !own.Unknown || own.Mark == "" {
		t.Errorf("own = %+v", own)
	}
	if _, err := area.StartOwn(t.Context(), own.Mark); err != nil || len(kerneltest.All(t, f, kernel.Accounts)) != 0 {
		t.Errorf("err = %v", err)
	}
}

// Every preference is either about the device or about the household's money.
func TestEveryPreferenceIsSorted(t *testing.T) {
	stays := strings.Fields("weekStart dateStyle theme accent compact scale rememberAiKey backendDisabled aiDisabled aiProxyDisabled " +
		"serverMode serverUrl serverToken serverCsrf connectionSegment motion")
	f, area := open(t)
	fields := make(map[string]any)
	for field := range reflect.TypeFor[prefs.Prefs]().Fields() {
		if name, _, _ := strings.Cut(field.Tag.Get("json"), ","); name != "" && name != "-" {
			fields[name] = reflect.Zero(field.Type).Interface()
		}
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := area.LoadSample(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.Store.Write(t, "settingskv", prefs.StorageKey, string(raw))
	if _, err := area.StartOwn(t.Context(), read(t, area).Own.Mark); err != nil {
		t.Fatal(err)
	}
	var text string
	left := make(map[string]any)
	if err := errors.Join(json.Unmarshal([]byte(f.Store.Dump()["settingskv"][prefs.StorageKey]), &text), json.Unmarshal([]byte(text), &left)); err != nil {
		t.Fatal(err)
	}
	for name := range left {
		if !slices.Contains(stays, name) {
			t.Errorf("%q stays when the sample goes. Say in ofHousehold whether it is about the household, or here that it is not", name)
		}
	}
	for _, name := range stays {
		if _, ok := left[name]; !ok {
			t.Errorf("%q was lost", name)
		}
	}
}

func TestStartOwnClearsSampleActivityHistoryAndUndoRestoresIt(t *testing.T) {
	f, area := open(t)
	if _, err := area.LoadSample(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Simulate sample activity history entries from Marcus/Priya.
	add(t, f, kernel.EditRecords, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, purchase("marcus-edit", "sample-checking", tx.Today()))
	})
	historyCount := func() int {
		entries, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]string, error) {
			all, err := kernel.List(r, kernel.History)
			var cmds []string
			for _, e := range all {
				cmds = append(cmds, e.Command)
			}
			return cmds, err
		})
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, cmd := range entries {
			if cmd == "test.add" {
				count++
			}
		}
		return count
	}
	if got := historyCount(); got != 1 {
		t.Fatalf("sample activity entries before StartOwn = %d, want 1", got)
	}
	told := read(t, area).Own
	receipt, err := area.StartOwn(t.Context(), told.Mark)
	if err != nil {
		t.Fatal(err)
	}
	if got := historyCount(); got != 0 {
		t.Fatalf("sample activity entries after StartOwn = %d, want 0", got)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if got := historyCount(); got != 1 {
		t.Fatalf("sample activity entries after Undo(StartOwn) = %d, want 1", got)
	}
}

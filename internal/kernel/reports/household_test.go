// SPDX-License-Identifier: MIT

package reports_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func on(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func usd(amount int64) money.Money { return money.New(amount, "USD") }

func do(t *testing.T, f *kerneltest.Fixture, plan func(*kernel.Tx) error) {
	t.Helper()
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test", Needs: kernel.EditRecords, Plan: plan}); err != nil {
		t.Fatal(err)
	}
}

func value(t *testing.T, f *kerneltest.Fixture, space kernel.Keyspace, key, raw string) {
	t.Helper()
	do(t, f, func(tx *kernel.Tx) error { return kernel.SetValue(tx, space, key, raw) })
}

// must returns a result that cannot fail.
func must[T any](t *testing.T) func(T, error) T {
	return func(out T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
}

func empty(t *testing.T, base string) (*kerneltest.Fixture, reports.API) {
	f := kerneltest.New(t)
	do(t, f, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: base, FXRates: currency.Quotes(map[string]float64{"EUR": 2})})
	})
	return f, reports.New(f.Kernel)
}

func account(id, currency, bank string, kind domain.AccountType) domain.Account {
	out := domain.Account{ID: id, Name: id, Class: domain.ClassAsset, Type: kind, Currency: currency, OpeningBalance: money.New(900000, currency), InstitutionID: bank}
	if kind == domain.TypeCreditCard {
		out.Class, out.LiabilitySign, out.OpeningBalance.Amount = domain.ClassLiability, domain.LiabilityNegativeOwed, -50000
	}
	return out
}

func paid(id string, date time.Time, amount int64, category string, owners ...string) domain.Transaction {
	out := domain.Transaction{ID: id, AccountID: "checking", Date: date, Payee: id, Amount: usd(amount), CategoryID: category, Reviewed: true}
	out.SetOwners(owners)
	return out
}

// household is seen on the evening of 18 March 2026. A euro is two dollars. Its records begin on 15
// January, and nothing in it lacks an exchange rate.
//
// March: 3,000 came in and 1,145 went out: 1,000 rent for two, 50 at the Mega Mart (30 snacks, 20
// office), 60 for shoes after 40 came back, 5 for an overdraft fee, 10 euro for lunch and 10 tonight.
// February: 3,000 came in, 980 went out by the 18th and 20 later.
func household(t *testing.T) (*kerneltest.Fixture, reports.API) {
	f, api := empty(t, "USD")
	kerneltest.Seed(t, f, kernel.Institutions, domain.Institution{ID: "b1", Name: "First"}, domain.Institution{ID: "b2", Name: "Second"}, domain.Institution{ID: "b3", Name: "Nobody's"})
	kerneltest.Seed(t, f, kernel.Accounts,
		account("checking", "USD", "b1", domain.TypeChecking), account("card", "USD", "b1", domain.TypeCreditCard),
		account("euro", "EUR", "b2", domain.TypeSavings), account("yen", "JPY", "", domain.TypeCash))
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "bo", Name: "Bo"})
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "snacks", Name: "Snacks", Kind: domain.KindExpense, ParentID: "food"},
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed},
		domain.Category{ID: "office", Name: "Office", Kind: domain.KindExpense, Deductible: true, TaxLine: "18"},
		domain.Category{ID: "gifts", Name: "Gifts", Kind: domain.KindExpense, Deductible: true},
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "gigs", Name: "Gigs", Kind: domain.KindIncome})
	kerneltest.Seed(t, f, kernel.CustomFields,
		customfields.Def{ID: "f1", EntityType: "transaction", Key: "project", Label: "Project", Type: customfields.TypeText},
		customfields.Def{ID: "f2", EntityType: "transaction", Key: "work", Label: "Work", Type: customfields.TypeBool},
		customfields.Def{ID: "f3", EntityType: "transaction", Key: "empty", Label: "Empty", Type: customfields.TypeText},
		customfields.Def{ID: "f4", EntityType: "account", Key: "other", Label: "Other", Type: customfields.TypeText})
	rent := paid("rent", on(3, 2), -100000, "home", "ann", "bo")
	rent.Custom = map[string]any{"project": "Garden", "work": true}
	mart := paid("mart", on(3, 5), -5000, "", "ann")
	mart.Payee, mart.Tags = "Mega Mart", []string{"Trip"}
	mart.Splits = []domain.CategorySplit{{CategoryID: "snacks", Amount: usd(-3000)}, {CategoryID: "office", Amount: usd(-2000)}}
	shoes := paid("shoes", on(3, 10), -10000, "")
	shoes.Custom = map[string]any{"project": "garden ", "work": false}
	back := paid("back", on(3, 12), 4000, "")
	lunch := paid("lunch", on(3, 12), -1000, "food", "bo")
	lunch.AccountID, lunch.Amount, lunch.Tags = "euro", money.New(-1000, "EUR"), []string{"trip", "fun"}
	tonight := paid("tonight", on(3, 18), -1000, "food")
	tonight.Payee, tonight.Tags = "MEGA MART", []string{"trip"}
	hidden := paid("hidden", on(3, 14), -900, "food")
	hidden.ExcludeFromReports = true
	kerneltest.Seed(t, f, kernel.Transactions,
		paid("old", on(1, 15), 1000, "gigs"),
		paid("feb-pay", on(2, 1), 300000, "salary"), paid("feb-rent", on(2, 2), -90000, "home", "ann", "bo"),
		paid("feb-food", on(2, 10), -8000, "food"), paid("feb-late", on(2, 20), -2000, "food"),
		paid("pay", on(3, 1), 300000, "salary", "ann"), rent, mart, shoes, back,
		paid("Overdraft fee", on(3, 11), -500, "gifts"), lunch, tonight, hidden,
		paid("next-week", on(3, 25), -7000, "food"))
	kerneltest.Seed(t, f, kernel.Transactions, transfer("move", on(3, 15), 20000)...)
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "refund", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"shoes", "back"}})
	return f, api
}

// transfer pays the card from checking.
func transfer(id string, date time.Time, amount int64) []domain.Transaction {
	from, to := paid(id+"-from", date, -amount, ""), paid(id+"-to", date, amount, "")
	from.TransferAccountID, to.AccountID, to.TransferAccountID = "card", "card", "checking"
	from.TransferGroupID, to.TransferGroupID = id, id
	return []domain.Transaction{from, to}
}

// yen adds a payment without an exchange rate.
func yen(t *testing.T, f *kerneltest.Fixture, date time.Time) {
	t.Helper()
	noodles := paid("noodles-"+date.Format("0102"), date, 0, "food", "ann")
	noodles.AccountID, noodles.Amount = "yen", money.New(-700, "JPY")
	kerneltest.Seed(t, f, kernel.Transactions, noodles)
}

var march = reports.View{Time: reports.Time{Kind: reports.Month}}

func page(t *testing.T, api reports.API, view reports.View) reports.Page {
	t.Helper()
	return must[reports.Page](t)(api.Page(t.Context(), view))
}

// text writes the lines of a list, to compare them at once.
func text(lines []reports.Line) string {
	out := ""
	for _, line := range lines {
		name := line.Name
		if line.Kind != reports.Named {
			name = "<" + string(line.Kind) + ">"
		}
		out += name + " " + money.FormatMinor(line.Amount.Amount, 2)
		if line.Percent != nil {
			out += " " + money.FormatMinor(int64(*line.Percent), 0) + "%"
		}
		if line.Change != nil {
			out += " " + string(line.Change.Way) + " " + money.FormatMinor(line.Change.By.Amount, 2)
		}
		out += "\n"
	}
	return out
}

// A way to list that is not there, from an old or mistyped address, lists by category.
func TestAnUnknownWayListsByCategory(t *testing.T) {
	_, api := household(t)
	want, asked := page(t, api, march), march
	asked.By = "zzz"
	if got := page(t, api, asked); len(got.Went.Lines) == 0 || !reflect.DeepEqual(got.Went, want.Went) {
		t.Errorf("got %+v, want %+v", got.Went, want.Went)
	}
}

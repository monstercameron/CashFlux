// SPDX-License-Identifier: MIT

package dashboard

import (
	"cmp"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// varied fills a kernel with a household of two people: accounts in three currencies, one of them
// without a rate, an archived one, transfers, splits, refunds, records of long ago and of later.
func varied(t *testing.T, seed uint64, count int, oldest int) *kerneltest.Fixture {
	t.Helper()
	k := kerneltest.New(t)
	rng := rand.New(rand.NewPCG(seed, 385))
	today := day(k.Now())
	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", OwnerID: "ann", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(250000, "USD")},
		{ID: "eur", Name: "Euros", OwnerID: "ben", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(90000, "EUR")},
		{ID: "gbp", Name: "Pounds", OwnerID: "ben", Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "GBP"},
		{ID: "arch", Name: "Old", OwnerID: "ann", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", Archived: true},
		{ID: "card", Name: "Card", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD"},
	}
	categories := []domain.Category{{ID: "food", Name: "Food"}, {ID: "out", Name: "Eating out", ParentID: "food"}, {ID: "fun", Name: "Fun"}, {ID: "pay", Name: "Pay", Kind: domain.KindIncome}}
	budgets := []domain.Budget{
		{ID: "b1", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(60000, "USD"), Rollover: true, RolloverStart: today.AddDate(0, -5, 0)},
		{ID: "b2", CategoryID: "fun", Period: domain.PeriodWeekly, Limit: money.New(9000, "USD")},
		{ID: "b3", Name: "Out", CategoryID: "out", Period: domain.PeriodYearly, Limit: money.New(90000, "EUR")},
		{ID: "b4", Name: "Pounds", CategoryID: "fun", Period: domain.PeriodQuarterly, Limit: money.New(5000, "GBP")},
		{ID: "b5", Name: "Two weeks", CategoryID: "fun", Period: domain.PeriodBiweekly, Limit: money.New(5000, "USD")},
	}
	var transactions []domain.Transaction
	var links []domain.TxnLink
	for i := range count {
		account := accounts[rng.IntN(len(accounts))]
		amt := int64(rng.IntN(30000) - 22000)
		catLimit := len(categories) - 1 // "pay" is last and only valid when amt > 0
		if amt > 0 {
			catLimit = len(categories)
		}
		txn := domain.Transaction{ID: fmt.Sprintf("t%04d", i), AccountID: account.ID, Date: today.AddDate(0, 0, 40-rng.IntN(oldest+40)),
			Amount: money.New(amt, account.Currency), CategoryID: categories[rng.IntN(catLimit)].ID, Source: domain.TxnSourceManual}
		switch rng.IntN(9) {
		case 0:
			to := []string{"arch", "card"}[rng.IntN(2)]
			txn.AccountID, txn.TransferAccountID, txn.CategoryID = "chk", to, ""
			txn.Amount = money.New(-1000-int64(i), "USD")
			other := txn
			other.ID, other.AccountID, other.TransferAccountID, other.Amount = txn.ID+"o", to, "chk", money.New(1000+int64(i), "USD")
			transactions = append(transactions, other)
		case 1:
			half := txn.Amount.Amount / 2
			txn.CategoryID = ""
			txn.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: money.New(half, account.Currency)}, {CategoryID: "fun", Amount: money.New(txn.Amount.Amount-half, account.Currency)}}
		case 2:
			txn.Amount.Amount = -5000 - int64(i)
			if txn.CategoryID == "pay" {
				txn.CategoryID = "food"
			}
			back := txn
			back.ID, back.Amount, back.Date = txn.ID+"r", money.New(4000, account.Currency), txn.Date.AddDate(0, 0, rng.IntN(70))
			transactions = append(transactions, back)
			links = append(links, domain.TxnLink{ID: "l" + txn.ID, Kind: domain.TxnLinkRefundPair, TxnIDs: []string{txn.ID, back.ID}})
		}
		transactions = append(transactions, txn)
	}
	kerneltest.Seed(t, k, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, k, kernel.Accounts, accounts...)
	kerneltest.Seed(t, k, kernel.Categories, categories...)
	kerneltest.Seed(t, k, kernel.Budgets, budgets...)
	kerneltest.Seed(t, k, kernel.Transactions, transactions...)
	kerneltest.Seed(t, k, kernel.TxnLinks, links...)
	k.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.1})})
	return k
}

func day(at time.Time) time.Time {
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC)
}

// Home reads only its last months closely. It says the same as when all of the past is read.
func TestHomeSaysTheSameAsWithAllOfThePast(t *testing.T) {
	for seed, size := range [][2]int{{0, 1}, {1, 5}, {40, 20}, {60, 75}, {150, 130}, {600, 900}} {
		for _, member := range []string{"", "ann", "ben"} {
			t.Run(fmt.Sprint(size, member), func(t *testing.T) {
				k := varied(t, uint64(seed), size[0], size[1])
				ask(t, k, func(r kernel.Reader) error {
					quick, err := read(r, k.Now(), day(k.Now()), member)
					if err != nil {
						return err
					}
					slow := *quick
					slow.asked.From, slow.asked.To = time.Time{}, time.Time{}
					if slow.book, err = lookback.New(slow.all, slow.links, slow.rates, slow.today, slow.asked); err != nil {
						return err
					}
					first, some := quick.began()
					wantFirst, wantSome := slow.book.First()
					if some != wantSome || some && !first.Equal(wantFirst) {
						t.Errorf("the records began on %v, %v, want %v, %v", first, some, wantFirst, wantSome)
					}
					same(t, "month", quick.month, slow.month)
					same(t, "last months", quick.lastMonths, slow.lastMonths)
					same(t, "breakdown", func() (*Breakdown, error) { return quick.breakdown(2) }, func() (*Breakdown, error) { return slow.breakdown(2) })
					all := Arrangement{}.NeedOptions()
					same(t, "needs", func() ([]Need, error) { return quick.needs(all) }, func() ([]Need, error) { return slow.needs(all) })
					return nil
				})
			})
		}
	}
}

// Net worth and its line come from one look at the transactions. Each is what it was on its own.
func TestNetWorthIsWhatPositionAndHistorySay(t *testing.T) {
	for seed, size := range [][2]int{{0, 1}, {3, 1}, {30, 20}, {200, 400}} {
		k := varied(t, uint64(seed), size[0], size[1])
		ask(t, k, func(r kernel.Reader) error {
			f, err := read(r, k.Now(), day(k.Now()), "")
			if err != nil {
				return err
			}
			got, err := f.worth(historyMonths)
			if err != nil {
				return err
			}
			now, err := f.position(f.accounts)
			if err != nil {
				return err
			}
			points, _, err := f.history(f.start, historyMonths)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(got.Own, now.Assets) || !reflect.DeepEqual(got.Owe, now.Debts) || !reflect.DeepEqual(got.Net, now.Net) || !slices.Equal(got.NoRate, now.NoRate) {
				t.Errorf("%v: worth is %+v, the position is %+v", size, got, now)
			}
			if !reflect.DeepEqual(got.Points, points) || points[len(points)-1].Amount != got.Net.Amount {
				t.Errorf("%v: the line is %+v, want %+v", size, got.Points, points)
			}
			return nil
		})
	}
}

// Currencies without a rate are looked for once. The answer is what a look at everything for every budget
// says.
func TestBudgetsMissTheSameRates(t *testing.T) {
	for seed, size := range [][2]int{{0, 1}, {30, 20}, {200, 60}, {600, 400}} {
		k := varied(t, uint64(seed), size[0], size[1])
		ask(t, k, func(r kernel.Reader) error {
			f, err := read(r, k.Now(), day(k.Now()), "")
			if err != nil {
				return err
			}
			if got, want := f.budgetsWithoutRate(), eachWithoutRate(f); !slices.Equal(got, want) {
				t.Errorf("%v: no rate for %v, want %v", size, got, want)
			}
			return nil
		})
	}
}

// Every account of the household is added up once, for all who need a balance. Each is what it is when
// only the accounts looked at are added up.
func TestBalancesAreThoseOfTheAccountsLookedAt(t *testing.T) {
	k := varied(t, 7, 300, 200)
	for _, member := range []string{"", "ann", "ben"} {
		ask(t, k, func(r kernel.Reader) error {
			f, err := read(r, k.Now(), day(k.Now()), member)
			if err != nil {
				return err
			}
			got, err := f.balances(false)
			if err != nil {
				return err
			}
			want, err := ledger.BalancesThrough(f.accounts, f.all, f.today)
			if err != nil {
				return err
			}
			for _, account := range f.accounts {
				if got[account.ID] != want[account.ID] {
					t.Errorf("%q: %s holds %v, want %v", member, account.ID, got[account.ID], want[account.ID])
				}
			}
			return nil
		})
	}
}

// What changed since the last visit leaves out what has no rate, and names the records behind a change.
func TestChangesNameWhatIsBehindThem(t *testing.T) {
	k := varied(t, 11, 400, 60)
	ask(t, k, func(r kernel.Reader) error {
		f, err := read(r, k.Now(), day(k.Now()), "")
		if err != nil {
			return err
		}
		_, got, missing, err := f.comparable(f.today.AddDate(0, 0, -30), f.today)
		if err != nil {
			return err
		}
		want := slices.DeleteFunc(slices.Clone(f.all), func(txn domain.Transaction) bool { return !f.rates.Has(txn.Amount.Currency) })
		if len(want) == len(f.all) || !reflect.DeepEqual(got, want) || !slices.Equal(missing, []string{"GBP"}) {
			t.Errorf("%d transactions can be compared and %v cannot, want %d of %d", len(got), missing, len(want), len(f.all))
		}
		out, err := changes(r, ChangesView{}, k.Now().AddDate(0, 0, -30), day(k.Now()))
		if err != nil {
			return err
		}
		behind := 0
		for _, change := range out.Items {
			if len(change.Evidence) != len(change.Item.TxnIDs) {
				t.Fatalf("%d records are named for %v", len(change.Evidence), change.Item.TxnIDs)
			}
			for i, id := range change.Item.TxnIDs {
				behind++
				txn := f.all[slices.IndexFunc(f.all, func(txn domain.Transaction) bool { return txn.ID == id })]
				amount, err := f.rates.Convert(txn.Amount, f.rates.Base)
				if err != nil {
					return err
				}
				if want := (Evidence{Day: txn.Date, Label: cmp.Or(txn.Payee, txn.Desc), Amount: amount}); change.Evidence[i] != want {
					t.Errorf("%s is named as %+v, want %+v", id, change.Evidence[i], want)
				}
			}
		}
		if behind == 0 {
			t.Error("nothing changed, so nothing was compared")
		}
		return nil
	})
}

// eachWithoutRate asks for every budget on its own which of its payments of today's period have no rate.
func eachWithoutRate(f *facts) []string {
	missing := map[string]bool{}
	period := budgeting.ResolveViewPeriod(f.today, f.end, f.now, f.prefs.WeekStartWeekday(), f.prefs.PayAnchor())
	for _, budget := range f.budgets {
		own, begun := period.For(budget, monthAfter(f.end))
		if !begun {
			continue
		}
		if !f.rates.Has(budget.Limit.Currency) {
			missing[budget.Limit.Currency] = true
		}
		covers := categorytree.DescendantsOfAll(f.categories, budget.TrackedCategoryIDs())
		start, _ := budgeting.PeriodRangeAnchored(budget.Period, own.Anchor, own.WeekStart, own.PayCycleAnchor)
		for _, txn := range budgeting.Contributing(budget, budgeting.WithAccountOwners(f.everything, f.household), start, f.tomorrow(), func(id string) bool { return covers[id] }) {
			if !f.rates.Has(txn.Amount.Currency) {
				missing[txn.Amount.Currency] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(missing))
}

func ask(t *testing.T, k *kerneltest.Fixture, look func(kernel.Reader) error) {
	t.Helper()
	if _, err := kernel.Query(t.Context(), k.Kernel, func(r kernel.Reader) (struct{}, error) { return struct{}{}, look(r) }); err != nil {
		t.Fatal(err)
	}
}

func same[T any](t *testing.T, what string, quick, slow func() (T, error)) {
	t.Helper()
	got, err := quick()
	if err != nil {
		t.Errorf("%s: %v", what, err)
	}
	want, err := slow()
	if err != nil {
		t.Errorf("%s, from all of the past: %v", what, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s is\n%+v, want\n%+v", what, got, want)
	}
}

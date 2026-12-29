// SPDX-License-Identifier: MIT

package accounts_test

import (
	"math"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// canOpen fails the test unless everything that shows an account can be read.
func canOpen(t *testing.T, api accounts.API, id string) accounts.Form {
	t.Helper()
	page(t, api, accounts.View{})
	if _, err := api.Checks(t.Context()); err != nil {
		t.Fatalf("Update balances: %v", err)
	}
	for _, each := range []string{id, "spare"} {
		if _, err := api.Details(t.Context(), each, 90); err != nil {
			t.Fatalf("the account %s: %v", each, err)
		}
	}
	form, err := api.Form(t.Context(), id)
	if err != nil {
		t.Fatalf("its form: %v", err)
	}
	return form
}

// canWork fails the test unless money can be moved to the account and its balance be set.
func canWork(t *testing.T, api accounts.API, id string) {
	t.Helper()
	if _, err := api.Transfer(t.Context(), accounts.Transfer{ID: "moved", FromAccountID: "spare", ToAccountID: id, Amount: usd(1_00), Day: day(4)}); err != nil {
		t.Errorf("no money can be moved to it: %v", err)
	}
	if _, err := api.SetBalance(t.Context(), id, accounts.BalanceUpdate{EntryID: "entry", Target: usd(77_00)}); err != nil {
		t.Errorf("no balance can be set: %v", err)
	}
	if got, err := api.Balance(t.Context(), id); err != nil || got.Now != usd(77_00) {
		t.Errorf("it holds %v, %v", got.Now, err)
	}
}

// One damaged number in what was said about a balance refused every entry of its account, for good.
func TestADamagedSaidBalanceStopsNothing(t *testing.T) {
	most := int64(math.MaxInt64)
	for name, said := range map[string]domain.SaidBalance{
		"the largest balance":     {Day: day(5), Minor: most},
		"the smallest balance":    {Day: day(5), Minor: math.MinInt64},
		"entries beyond all sums": {Day: day(5), Minor: 5_00, Entered: &most},
		"known entries":           {Day: day(5), Minor: 5_00, Entered: &most, KnownTxnIDs: []string{"coffee"}},
		"an endless text":         {Day: day(5), Minor: 5_00, Text: strings.Repeat("x", domain.LongestText+1)},
	} {
		for _, id := range []string{"checking", "card"} {
			t.Run(name+" of "+id, func(t *testing.T) {
				f, api := household(t)
				account := record(t, f, kernel.Accounts, id)
				account.SaidBalances = []domain.SaidBalance{said}
				kerneltest.Seed(t, f, kernel.Accounts, account)
				canOpen(t, api, id)
				canWork(t, api, id)
			})
		}
	}
}

// A starting balance beyond every sum closed the page, the account and its form, so nobody could correct it. One in
// another currency than its account left the balance unknown, and the form refused the right one.
func TestADamagedStartingBalanceCanBeCorrected(t *testing.T) {
	for _, opening := range []money.Money{
		usd(math.MaxInt64), usd(math.MinInt64), usd(money.MaxKept + 1), usd(-money.MaxKept - 1), money.New(5_00, "EUR"), {Amount: 5_00, Currency: "usd"},
	} {
		for _, id := range []string{"checking", "card"} {
			f, api := household(t)
			account := record(t, f, kernel.Accounts, id)
			account.OpeningBalance = opening
			kerneltest.Seed(t, f, kernel.Accounts, account)
			form := canOpen(t, api, id)
			_, err := api.SetBalance(t.Context(), id, accounts.BalanceUpdate{EntryID: "entry", Target: usd(1_00)})
			wantProblems(t, err, accounts.ProblemOpening)
			_, err = api.PreviewTransfer(t.Context(), accounts.Transfer{ID: "moved", FromAccountID: "spare", ToAccountID: id, Amount: usd(1_00), Day: day(4)})
			wantProblems(t, err, accounts.ProblemOpening)
			_, err = api.Reconciliation(t.Context(), id, nil)
			wantProblems(t, err, accounts.ProblemOpening)

			form.Edit.Start = &accounts.Start{Amount: usd(5_00)}
			if _, err := api.Edit(t.Context(), form.Edit); err != nil {
				t.Fatalf("%s from %v: it cannot be corrected: %v", id, opening, err)
			}
			canWork(t, api, id)
		}
	}
}

// A damaged recurring bill or debt minimum payment holding math.MinInt64 must never panic when
// opening Accounts, Update balances, Details, or Sweeps.
func TestMinInt64BillOrPaymentDoesNotPanicAccounts(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID: "bill-min", Label: "Damaged Bill", AccountID: "checking",
		Amount: usd(math.MinInt64), Cadence: domain.CadenceMonthly, NextDue: day(20),
	})
	card := record(t, f, kernel.Accounts, "card")
	card.MinPayment = usd(math.MinInt64)
	card.DueDayOfMonth = 15
	kerneltest.Seed(t, f, kernel.Accounts, card)

	ctx := t.Context()
	if _, err := api.Page(ctx, accounts.View{}); err != nil {
		t.Fatalf("Page panicked or failed: %v", err)
	}
	if _, err := api.Checks(ctx); err != nil {
		t.Fatalf("Checks panicked or failed: %v", err)
	}
	for _, id := range []string{"checking", "card"} {
		if _, err := api.Details(ctx, id, 6); err != nil {
			t.Fatalf("Details(%s) panicked or failed: %v", id, err)
		}
	}
	if _, err := api.Sweeps(ctx); err != nil {
		t.Fatalf("Sweeps panicked or failed: %v", err)
	}
}

// A household damaged in three random records at once (300 households) must still open Accounts
// without panicking or mutating anything on read.
func TestThreeRandomDamagesAcross300HouseholdsOpenCleanly(t *testing.T) {
	rng := rand.New(rand.NewPCG(6060, 2026))
	ctx := t.Context()
	for i := range 300 {
		f, api := household(t)
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "r1", Label: "Rent", AccountID: "checking",
			Amount: usd(-1_200_00), Cadence: domain.CadenceMonthly, NextDue: day(25),
		})
		var broken []integrity.Check
		for range 3 {
			if check, ok := applyRandomDamage(t, f, rng.IntN(10)); ok {
				found := false
				for _, existing := range broken {
					if existing == check {
						found = true
						break
					}
				}
				if !found {
					broken = append(broken, check)
				}
			}
		}
		if len(broken) > 0 {
			f.Broken("random damage seeded on purpose", broken...)
		}
		before := f.Store.Dump()
		if _, err := api.Page(ctx, accounts.View{}); err != nil {
			t.Fatalf("seed %d: Page failed: %v", i, err)
		}
		if _, err := api.Checks(ctx); err != nil {
			t.Fatalf("seed %d: Checks failed: %v", i, err)
		}
		if _, err := api.Details(ctx, "checking", 6); err != nil {
			t.Fatalf("seed %d: Details(checking) failed: %v", i, err)
		}
		if _, err := api.Sweeps(ctx); err != nil {
			t.Fatalf("seed %d: Sweeps failed: %v", i, err)
		}
		if !reflect.DeepEqual(f.Store.Dump(), before) {
			t.Fatalf("seed %d: read queries mutated store", i)
		}
	}
}

func applyRandomDamage(t *testing.T, f *kerneltest.Fixture, kind int) (integrity.Check, bool) {
	t.Helper()
	switch kind {
	case 0:
		r := record(t, f, kernel.Recurring, "r1")
		r.Amount = usd(math.MinInt64)
		kerneltest.Seed(t, f, kernel.Recurring, r)
	case 1:
		a := record(t, f, kernel.Accounts, "card")
		a.MinPayment = usd(math.MinInt64)
		a.DueDayOfMonth = 15
		kerneltest.Seed(t, f, kernel.Accounts, a)
	case 2:
		a := record(t, f, kernel.Accounts, "checking")
		a.OpeningBalance = usd(math.MaxInt64)
		kerneltest.Seed(t, f, kernel.Accounts, a)
		return integrity.CheckNetWorth, true
	case 3:
		a := record(t, f, kernel.Accounts, "checking")
		a.Name = "   "
		kerneltest.Seed(t, f, kernel.Accounts, a)
	case 4:
		a := record(t, f, kernel.Accounts, "card")
		a.Type = domain.AccountType("spaceship")
		kerneltest.Seed(t, f, kernel.Accounts, a)
	case 5:
		a := record(t, f, kernel.Accounts, "checking")
		a.Reconciliations = []domain.Reconciliation{{At: day(5), StatementDate: day(5), StatementBalance: usd(100_00), DifferenceMinor: math.MinInt64, Forced: true}}
		kerneltest.Seed(t, f, kernel.Accounts, a)
		return integrity.CheckReconcileDrift, true
	case 6:
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
			ID: "t-dmg", AccountID: "checking", Date: time.Time{}, Amount: money.New(-50_00, "EUR"),
		})
		return integrity.CheckCurrencyMismatch, true
	case 7:
		a := record(t, f, kernel.Accounts, "card")
		a.SaidBalances = []domain.SaidBalance{{Day: day(1), Minor: math.MinInt64}}
		kerneltest.Seed(t, f, kernel.Accounts, a)
	case 8:
		a := record(t, f, kernel.Accounts, "checking")
		a.DocRefs = []domain.AccountDocRef{{ArtifactID: "dup"}, {ArtifactID: "dup"}}
		kerneltest.Seed(t, f, kernel.Accounts, a)
	case 9:
		kerneltest.Seed(t, f, kernel.SweepRules, domain.SweepRule{
			ID: "sw-bad", SourceAccountID: "ghost", DestAccountID: "checking", KeepMinor: math.MinInt64,
		})
	}
	return "", false
}

// A damaged account with a blank or unusable stored currency ("", "$$$", "US", "DOLLARS") that
// still has transactions must be repairable through Edit account instead of locking CurrencyFixed
// and returning ProblemCurrencyFixed.
func TestADamagedBlankCurrencyCanBeRepaired(t *testing.T) {
	for _, bad := range []string{"", "$$$", "US", "DOLLARS"} {
		t.Run("currency_"+bad, func(t *testing.T) {
			f, api := household(t)
			account := record(t, f, kernel.Accounts, "checking")
			account.Currency = bad
			account.OpeningBalance.Currency = bad
			kerneltest.Seed(t, f, kernel.Accounts, account)

			form := canOpen(t, api, "checking")
			if form.CurrencyFixed {
				t.Fatalf("Form marked CurrencyFixed=true on an account whose stored currency is %q", bad)
			}
			if _, err := api.Edit(t.Context(), form.Edit); err != nil {
				t.Fatalf("Edit could not repair currency %q: %v", bad, err)
			}
			if got := record(t, f, kernel.Accounts, "checking").Currency; got != "USD" {
				t.Fatalf("repaired currency from %q = %q, want USD", bad, got)
			}
			canWork(t, api, "checking")
		})
	}
}

// A damaged backup containing mistyped extreme dates such as year 0000 or 9999 must not blow up
// the "All" balance history series into hundreds of thousands of daily points.
func TestMistypedExtremeDatesDoNotBlowUpDetailsHistory(t *testing.T) {
	f, api := household(t)
	f.Broken("year 9999 transaction equals integrity endOfTime cutoff", integrity.CheckNetWorth)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "y0", AccountID: "checking", Date: time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC), Amount: usd(-10_00)},
		domain.Transaction{ID: "y9999", AccountID: "checking", Date: time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC), Amount: usd(-5_00)},
	)
	details, err := api.Details(t.Context(), "checking", 0)
	if err != nil {
		t.Fatalf("Details(0): %v", err)
	}
	if len(details.Past) > 200 {
		t.Fatalf("Details(0).Past has %d points (mistyped year 0/9999 blew up FirstDay)", len(details.Past))
	}
}

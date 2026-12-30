// SPDX-License-Identifier: MIT

package figures

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/money"
)

// oldBalancesReading is the pre-optimization reference calculation via s.measure(w, recorded).
func oldBalancesReading(s *Source, w Window) *Household {
	values, err := s.flows(w)
	if err != nil {
		panic(err)
	}
	out := &Household{Set: newSet(values, s.definitions), BuiltIn: s.builtIn, Decimals: s.decimals}
	out.unread.of = map[string]slot{}
	var others []About
	for _, a := range s.about {
		if _, known := values[a.Name]; !known && !s.defined[a.Name] && !healthNames[a.Name] && !a.ofBudgets() {
			others = append(others, a)
		}
	}
	out.later(others, func() { out.take(others, s.measure(w, recorded)) })
	return out
}

func randomBalancesHousehold(seed uint64) Records {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	allCurrencies := []string{"USD", "EUR", "GBP", "CHF", "JPY"}
	rates := map[string]money.Rate{}
	if seed%5 != 0 {
		for _, code := range allCurrencies[1:] {
			if rng.IntN(2) == 0 {
				rates[code] = currency.Quote(0.01 + rng.Float64()*2.0)
			}
		}
	}
	assetTypes := []domain.AccountType{
		domain.TypeChecking, domain.TypeDebit, domain.TypeSavings, domain.TypeCash,
		domain.TypeInvestment, domain.TypeRetirement, domain.TypeCrypto, domain.TypeProperty, domain.TypeVehicle,
	}
	liabTypes := []domain.AccountType{
		domain.TypeCreditCard, domain.TypeLineOfCredit, domain.TypeLoan, domain.TypePersonalLoan, domain.TypeMortgage,
	}
	owners := []string{"", "ann", "bob", domain.GroupOwnerID}

	nAccts := 3 + rng.IntN(8)
	accts := make([]domain.Account, 0, nAccts)
	for i := range nAccts {
		acctCurr := allCurrencies[rng.IntN(len(allCurrencies))]
		if rng.IntN(10) == 0 {
			acctCurr = " " + acctCurr + " "
		}
		isLiab := rng.IntN(3) == 0
		class := domain.ClassAsset
		aType := assetTypes[rng.IntN(len(assetTypes))]
		if isLiab {
			class = domain.ClassLiability
			aType = liabTypes[rng.IntN(len(liabTypes))]
		}
		openingAmt := int64(rng.IntN(200_000)-50_000) * 10
		if rng.IntN(6) == 0 {
			openingAmt = 0
		}
		a := domain.Account{
			ID:                  fmt.Sprintf("a%d", i),
			Name:                fmt.Sprintf("Acct %d", i),
			OwnerID:             owners[rng.IntN(len(owners))],
			Class:               class,
			Type:                aType,
			Currency:            acctCurr,
			OpeningBalance:      money.New(openingAmt, acctCurr),
			Archived:            rng.IntN(7) == 0,
			ExcludeFromNetWorth: rng.IntN(7) == 0,
		}
		if rng.IntN(8) == 0 {
			a.Scope = domain.ScopeShared
		}
		if isLiab && rng.IntN(2) == 0 {
			a.CreditLimit = money.New(500_000, acctCurr)
		}
		accts = append(accts, a)
	}
	// Guarantee at least one zero-balance and one cancelling unrated account pair when possible.
	if seed%3 == 0 {
		accts = append(accts, domain.Account{
			ID: "zero-chf", Name: "Zero CHF", Class: domain.ClassAsset, Type: domain.TypeSavings,
			Currency: "CHF", OpeningBalance: money.Zero("CHF"),
		})
	}
	if seed%3 == 1 {
		accts = append(accts, domain.Account{
			ID: "cancel-jpy", Name: "Cancel JPY", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "JPY", OpeningBalance: money.New(500, "JPY"),
		})
	}

	locs := []*time.Location{time.UTC, time.FixedZone("EST", -5*3600), time.FixedZone("JST", 9*3600)}
	baseDay := time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	nTxns := 15 + rng.IntN(45)
	txns := make([]domain.Transaction, 0, nTxns+4)
	var links []domain.TxnLink
	for i := range nTxns {
		a := accts[rng.IntN(len(accts))]
		// Cluster dates to exercise equal dates, ties, and future dates.
		dayOff := rng.IntN(90) - 45
		loc := locs[0]
		if rng.IntN(5) == 0 {
			loc = locs[rng.IntN(len(locs))]
		}
		d := baseDay.AddDate(0, 0, dayOff)
		ts := time.Date(d.Year(), d.Month(), d.Day(), rng.IntN(24), rng.IntN(60), 0, 0, loc)
		amt := int64(rng.IntN(40_000) - 20_000)
		tx := domain.Transaction{
			ID:        fmt.Sprintf("t%d", i),
			AccountID: a.ID,
			Payee:     fmt.Sprintf("Payee %d", rng.IntN(8)),
			Date:      ts,
			Amount:    money.New(amt, a.Currency),
		}
		if rng.IntN(6) == 0 {
			tx.CategoryID = "food"
			half := amt / 2
			tx.Splits = []domain.CategorySplit{
				{CategoryID: "food", Amount: money.New(half, a.Currency)},
				{CategoryID: "misc", Amount: money.New(amt-half, a.Currency)},
			}
		} else if rng.IntN(6) == 0 && len(accts) > 1 {
			tx.TransferAccountID = accts[(rng.IntN(len(accts)-1)+1)%len(accts)].ID
		} else {
			tx.CategoryID = []string{"food", "work", "misc"}[rng.IntN(3)]
		}
		txns = append(txns, tx)
		if i > 0 && rng.IntN(10) == 0 {
			links = append(links, domain.TxnLink{
				ID:     fmt.Sprintf("l%d", i),
				Kind:   domain.TxnLinkRefundPair,
				TxnIDs: []string{fmt.Sprintf("t%d", i-1), tx.ID},
			})
		}
	}
	if seed%3 == 1 {
		txns = append(txns, domain.Transaction{
			ID: "cancel-jpy-tx", AccountID: "cancel-jpy", Payee: "Zero out",
			Date: baseDay.AddDate(0, 0, -2), Amount: money.New(-500, "JPY"),
		})
	}
	if seed%4 == 0 {
		// Orphan transaction pointing to a nonexistent account.
		txns = append(txns, domain.Transaction{
			ID: "orphan", AccountID: "missing-acct", Payee: "Ghost",
			Date: baseDay.AddDate(0, 0, -1), Amount: money.New(999, "USD"),
		})
	}

	return Records{
		Data: engineenv.Data{
			Rates:        currency.Rates{Base: "USD", Rates: rates},
			Members:      []domain.Member{{ID: "ann", Name: "Ann"}, {ID: "bob", Name: "Bob"}},
			Accounts:     accts,
			Transactions: txns,
			Categories: []domain.Category{
				{ID: "food", Name: "Food", Kind: domain.KindExpense},
				{ID: "misc", Name: "Misc", Kind: domain.KindExpense},
				{ID: "work", Name: "Work", Kind: domain.KindIncome},
			},
			Budgets: []domain.Budget{{ID: "b1", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(50_000)}},
		},
		Links: links,
	}
}

func TestBalancesParityRandomHouseholds(t *testing.T) {
	check := []string{"assets", "liabilities", "net_worth", "debt_to_asset_pct"}
	windows := []Window{
		MonthOf(time.Date(2026, time.May, 15, 0, 0, 0, 0, time.UTC)),
		MonthOf(time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)),
		MonthOf(time.Date(2026, time.July, 31, 0, 0, 0, 0, time.UTC)),
	}
	for seed := uint64(1); seed <= 40; seed++ {
		r := randomBalancesHousehold(seed)
		for _, member := range []string{"", "ann", "bob"} {
			open := func() (*Source, error) { return Open(r) }
			if member != "" {
				open = func() (*Source, error) { return OpenFor(r, member) }
			}
			newSrc, err := open()
			if err != nil {
				t.Fatalf("seed %d member %q Open: %v", seed, member, err)
			}
			oldSrc, err := open()
			if err != nil {
				t.Fatalf("seed %d member %q old Open: %v", seed, member, err)
			}
			for _, w := range windows {
				gotH, err := newSrc.In(w)
				if err != nil {
					t.Fatalf("seed %d member %q In(%s): %v", seed, member, w.Today, err)
				}
				wantH := oldBalancesReading(oldSrc, w)
				for _, name := range check {
					got := said(gotH, name)
					want := said(wantH, name)
					if got != want {
						t.Errorf("seed %d member %q day %s %s:\n  got:  %s\n  want: %s", seed, member, w.Today.Format(time.DateOnly), name, got, want)
					}
				}
			}
		}
	}
}

func TestBalancesParityEdgeCases(t *testing.T) {
	day := time.Date(2026, time.December, 22, 0, 0, 0, 0, time.UTC)
	w := MonthOf(day)
	base := func() Records {
		r := records()
		r.Data.Rates.Rates = currency.Quotes(map[string]float64{"EUR": 1.25})
		return r
	}
	cases := map[string]func() Records{
		"mismatch_on_active_account": func() Records {
			r := base()
			r.Data.Transactions = append(r.Data.Transactions, entry("bad", "cash", "food", day, money.New(-100, "EUR")))
			return r
		},
		"mismatch_on_archived_account": func() Records {
			r := base()
			r.Data.Accounts = append(r.Data.Accounts, domain.Account{
				ID: "arch", Name: "Old", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "USD", Archived: true, OpeningBalance: usd(100),
			})
			r.Data.Transactions = append(r.Data.Transactions, entry("bad", "arch", "food", day, money.New(-100, "EUR")))
			return r
		},
		"mismatch_on_excluded_account": func() Records {
			r := base()
			r.Data.Accounts = append(r.Data.Accounts, domain.Account{
				ID: "excl", Name: "Excl", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "USD", ExcludeFromNetWorth: true, OpeningBalance: usd(100),
			})
			r.Data.Transactions = append(r.Data.Transactions, entry("bad", "excl", "food", day, money.New(-100, "EUR")))
			return r
		},
		"mismatch_on_unrated_account": func() Records {
			r := base()
			r.Data.Rates.Rates = nil
			r.Data.Transactions = append(r.Data.Transactions, entry("bad", "euro", "food", day, money.New(-100, "USD")))
			return r
		},
		"overpaid_card_and_overdrawn_checking": func() Records {
			r := base()
			r.Data.Accounts[0].OpeningBalance = usd(-50_000)
			r.Data.Transactions = []domain.Transaction{
				entry("paycard", "card", "food", day.AddDate(0, 0, -1), usd(80_000)),
			}
			return r
		},
		"unrated_asset_and_unrated_liability": func() Records {
			r := base()
			r.Data.Rates.Rates = nil
			r.Data.Accounts = append(r.Data.Accounts, domain.Account{
				ID: "eucard", Name: "Euro Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
				Currency: "EUR", OpeningBalance: money.New(-5_000, "EUR"),
			})
			return r
		},
		"near_most_exact_overflow": func() Records {
			r := base()
			r.Data.Transactions = nil
			r.Data.Accounts[0].OpeningBalance = usd(1<<51 + 10)
			return r
		},
		"int64_overflow_on_balance": func() Records {
			r := base()
			big1 := entry("big1", "cash", "food", day, usd(math.MaxInt64))
			big2 := entry("big2", "cash", "food", day, usd(math.MaxInt64))
			big1.ExcludeFromReports, big2.ExcludeFromReports = true, true
			r.Data.Transactions = []domain.Transaction{big1, big2}
			return r
		},
		"household_override_assets": func() Records {
			r := base()
			r.Own = []Definition{{"assets", "1234"}}
			return r
		},
		"empty_currency_account": func() Records {
			r := base()
			r.Data.Accounts = append(r.Data.Accounts, domain.Account{
				ID: "nocurr", Name: "NoCurr", Class: domain.ClassAsset, Type: domain.TypeCash,
				Currency: "", OpeningBalance: money.Money{Amount: 500},
			})
			return r
		},
		"duplicate_account_id": func() Records {
			r := base()
			dup := r.Data.Accounts[0]
			dup.OpeningBalance = usd(500)
			r.Data.Accounts = append(r.Data.Accounts, dup)
			return r
		},
		"zero_opening_currency_mismatch": func() Records {
			r := base()
			r.Data.Accounts[0].OpeningBalance = money.Zero("EUR")
			return r
		},
	}
	check := []string{"assets", "liabilities", "net_worth", "debt_to_asset_pct"}
	for _, name := range slices.Sorted(func(yield func(string) bool) {
		for k := range cases {
			if !yield(k) {
				return
			}
		}
	}) {
		t.Run(name, func(t *testing.T) {
			r := cases[name]()
			gotSrc, err := Open(r)
			if err != nil {
				t.Fatal(err)
			}
			wantSrc, err := Open(r)
			if err != nil {
				t.Fatal(err)
			}
			gotH, err := gotSrc.In(w)
			if err != nil {
				t.Fatal(err)
			}
			wantH := oldBalancesReading(wantSrc, w)
			for _, fig := range check {
				if got, want := said(gotH, fig), said(wantH, fig); got != want {
					t.Errorf("%s:\n  got:  %s\n  want: %s", fig, got, want)
				}
			}
		})
	}
	// Zero Today falls back to s.measure(w, recorded).
	t.Run("zero_today", func(t *testing.T) {
		r := base()
		zw := Window{From: day.AddDate(0, 0, -5), To: day}
		gotSrc, err := Open(r)
		if err != nil {
			t.Fatal(err)
		}
		wantSrc, err := Open(r)
		if err != nil {
			t.Fatal(err)
		}
		gotH, err := gotSrc.In(zw)
		if err != nil {
			t.Fatal(err)
		}
		wantH := oldBalancesReading(wantSrc, zw)
		for _, fig := range check {
			if got, want := said(gotH, fig), said(wantH, fig); got != want {
				t.Errorf("%s:\n  got:  %s\n  want: %s", fig, got, want)
			}
		}
	})
}

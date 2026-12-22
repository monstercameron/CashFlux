// SPDX-License-Identifier: MIT

package networth_test

import (
	"errors"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/attribution"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

const corrected = "Balance adjustment"

func on(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func usd(amount int64) money.Money { return money.New(amount, "USD") }

func owned(id string, kind domain.AccountType, currency string, opening int64) domain.Account {
	return domain.Account{
		ID: id, Name: id, Class: domain.ClassAsset, Type: kind, Currency: currency,
		OpeningBalance: money.New(opening, currency), BalanceAsOf: on(3, 17),
	}
}

func owed(id string, kind domain.AccountType, opening int64) domain.Account {
	account := owned(id, kind, "USD", opening)
	account.Class = domain.ClassLiability
	return account
}

func entry(id, account string, date time.Time, amount money.Money) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: account, Date: date, Payee: id, Amount: amount}
}

func empty(t *testing.T) (*kerneltest.Fixture, networth.API) {
	f := kerneltest.New(t)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: map[string]float64{"EUR": 2}})
	}}); err != nil {
		t.Fatal(err)
	}
	return f, networth.New(f.Kernel)
}

// household is seen on the evening of 18 March 2026. A euro is two dollars and yen have no rate.
func household(t *testing.T) (*kerneltest.Fixture, networth.API) {
	f, api := empty(t)
	home := owned("home", domain.TypeProperty, "USD", 500000)
	home.BalanceAsOf = on(1, 2)
	pocket := owned("pocket", domain.TypeInvestment, "USD", 700)
	pocket.ExcludeFromNetWorth = true
	old := owned("old", domain.TypeChecking, "USD", 999)
	old.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts,
		owned("checking", domain.TypeChecking, "USD", 100000), owned("euros", domain.TypeSavings, "EUR", 5000), home, pocket, old,
		owned("yen", domain.TypeSavings, "JPY", 300), owed("loan", domain.TypeLoan, 200000), owed("card", domain.TypeCreditCard, -3000))
	stated := entry("home-value", "home", on(3, 5), usd(50000))
	stated.Desc, stated.Source = corrected, domain.TxnSourceManual
	kerneltest.Seed(t, f, kernel.Transactions,
		entry("jan-rent", "checking", on(1, 5), usd(-30000)), entry("feb-rent", "checking", on(2, 5), usd(-30000)),
		entry("feb-shoes", "checking", on(2, 6), usd(-9000)), entry("shoes-back", "checking", on(3, 2), usd(9000)),
		entry("pay", "checking", on(3, 1), usd(80000)), stated,
		entry("loan-payment", "loan", on(3, 3), usd(-10000)), entry("loan-interest", "loan", on(3, 4), usd(1000)),
		entry("card-payment", "card", on(3, 6), usd(5000)), entry("yen-spent", "yen", on(3, 7), money.New(-100, "JPY")),
		entry("pocket-money", "pocket", on(3, 8), usd(40000)), entry("planned", "checking", on(3, 25), usd(-70000)))
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "refund", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"feb-shoes", "shoes-back"}})
	return f, api
}

func report(t *testing.T, api networth.API, months int) networth.Page {
	t.Helper()
	out, err := api.Page(t.Context(), networth.View{Months: months, Adjustment: corrected})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func names(accounts []networth.Account) []string {
	var out []string
	for _, account := range accounts {
		out = append(out, account.ID)
	}
	return out
}

func TestFigures(t *testing.T) {
	_, api := household(t)
	r := report(t, api, 1)
	// Checking 120000, euros 10000, home 550000 and 2000 paid too much on the card; the loan is 191000.
	if r.Assets.Amount != usd(682000) || r.Debts.Amount != usd(191000) || r.Net.Amount != usd(491000) {
		t.Errorf("assets %v, debts %v, net %v", r.Assets, r.Debts, r.Net)
	}
	if !slices.Equal(r.Net.Missing, []string{"JPY"}) || !slices.Equal(r.NoRate, []string{"yen"}) || !slices.Equal(r.ByChoice, []string{"pocket"}) {
		t.Errorf("left out: %v, %v, %v", r.Net.Missing, r.NoRate, r.ByChoice)
	}
	if w := r.Window; !w.From.Equal(on(3, 1)) || !w.To.Equal(on(3, 18)) || w.Span != 1 || !r.Today.Equal(on(3, 18)) {
		t.Errorf("window %+v", w)
	}
	b := r.Bridge
	if b.StartMinor != 338000 || b.EndMinor != 491000 || b.Leg(attribution.LegMoneyKept) != 89000 || b.Leg(attribution.LegRevaluation) != 50000 ||
		b.Leg(attribution.LegDebtPaidDown) != 15000 || b.Leg(attribution.LegNewDebt) != -1000 || b.Leg(attribution.LegResidual) != 0 {
		t.Errorf("bridge %+v", b)
	}
	if r.Cause == nil || *r.Cause != (networth.Cause{Leg: attribution.LegMoneyKept, Percent: 57}) {
		t.Errorf("cause %+v", r.Cause)
	}
	// January cost 30000 and February 30000 after the refund: two months are on record.
	if r.Typical.Months != 2 || r.Typical.Spending.Amount != usd(30000) || !r.Typical.Spending.Complete() || r.Cash != usd(130000) {
		t.Errorf("typical %+v, cash %v", r.Typical, r.Cash)
	}
	if h := r.Health; h.LiquidShare.Pct != 19 || h.DebtToAsset.Pct != 28 || h.RunwayTenths != 43 || h.RunwayBand != balancesheet.BandOK {
		t.Errorf("health %+v", h)
	}
}

func TestSidesListEveryAccountInUse(t *testing.T) {
	_, api := household(t)
	r := report(t, api, 1)
	if got := names(r.Own.Accounts); !slices.Equal(got, []string{"home", "checking", "euros", "card", "pocket", "yen"}) {
		t.Errorf("owned: %v", got)
	}
	if got := names(r.Owe.Accounts); !slices.Equal(got, []string{"loan"}) || r.Owe.Accounts[0].Worth != usd(191000) || r.Owe.Accounts[0].Percent != 100 {
		t.Errorf("owed: %+v", r.Owe.Accounts)
	}
	if got := names(r.Movers); !slices.Equal(got, []string{"checking", "home", "loan", "card"}) {
		t.Errorf("movers: %v", got)
	}
	want := []networth.Part{
		{Bucket: balancesheet.BucketCash, Amount: usd(130000), Percent: 19},
		{Bucket: balancesheet.BucketProperty, Amount: usd(550000), Percent: 81},
		{Bucket: balancesheet.BucketOtherAsset, Amount: usd(2000)},
	}
	if !slices.Equal(r.Own.Parts, want) {
		t.Errorf("parts: %+v", r.Own.Parts)
	}
	pocket, yen := r.Own.Accounts[4], r.Own.Accounts[5]
	if yen.Rated || yen.Counted || yen.Percent != 0 || yen.Balance != money.New(200, "JPY") {
		t.Errorf("without a rate: %+v", yen)
	}
	if !pocket.Rated || pocket.Counted || pocket.Percent != 0 || pocket.Worth != usd(40700) {
		t.Errorf("left out by choice: %+v", pocket)
	}
	home := r.Own.Accounts[0]
	if home.Start != usd(500000) || home.End != usd(550000) || home.Move != usd(50000) || home.Adjusted != usd(50000) || !home.Flow.IsZero() || !home.Stated {
		t.Errorf("home: %+v", home)
	}
	if loan := r.Owe.Accounts[0]; loan.Start != usd(-200000) || loan.End != usd(-191000) || loan.Flow != usd(9000) || loan.Stated {
		t.Errorf("loan: %+v", loan)
	}
}

func TestQualityIsAboutTheAccountsInTheFigure(t *testing.T) {
	_, api := household(t)
	q := report(t, api, 1).Quality
	if q.AccountsIncluded != 5 || q.ExcludedByChoice != 1 || q.ExcludedNoRate != 1 || !slices.Equal(q.Converted, []string{"EUR"}) {
		t.Errorf("quality %+v", q)
	}
	if !q.HasOldestManual || q.OldestManual.ID != "home" || !q.HasDominant || q.Dominant.ID != "home" || q.OldestManual.ShareOfSideBips != 8064 {
		t.Errorf("oldest %+v, dominant %+v", q.OldestManual, q.Dominant)
	}
}

func TestWindows(t *testing.T) {
	f, api := household(t)
	if w := report(t, api, networth.AllTime).Window; !w.From.Equal(on(1, 1)) || w.Span != 3 {
		t.Errorf("all time %+v", w)
	}
	r := report(t, api, 6)
	if len(r.Points) != 7 || !r.Points[0].At.Equal(time.Date(2025, 10, 1, 0, 0, 0, 0, time.UTC)) || !r.Points[6].At.Equal(on(3, 19)) {
		t.Errorf("points %+v", r.Points)
	}
	old := entry("first", "checking", time.Date(2010, 5, 3, 0, 0, 0, 0, time.UTC), usd(1))
	kerneltest.Seed(t, f, kernel.Transactions, old)
	r = report(t, api, networth.AllTime)
	if r.Window.Span != 191 || len(r.Points) > 40 || r.Points[0].NetMinor+r.Bridge.DeltaMinor() != r.Net.Amount.Amount {
		t.Errorf("a long history: %+v with %d points", r.Window, len(r.Points))
	}
	var invalid *kernel.InvalidError
	if _, err := api.Page(t.Context(), networth.View{Months: 5}); !errors.As(err, &invalid) || invalid.Problems[0].Code != networth.ProblemWindow {
		t.Errorf("five months: %v", err)
	}
}

func TestNothingToReport(t *testing.T) {
	f, api := empty(t)
	if r := report(t, api, 6); !r.Empty {
		t.Errorf("without accounts: %+v", r)
	}
	old := owned("old", domain.TypeChecking, "USD", 5)
	old.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, old)
	if r := report(t, api, 6); !r.Empty {
		t.Errorf("with an archived account: %+v", r)
	}
	kerneltest.Seed(t, f, kernel.Accounts, owned("yen", domain.TypeSavings, "JPY", 300))
	r := report(t, api, 6)
	if r.Empty || r.Net.Complete() || !r.Net.Amount.IsZero() || r.Cause != nil || r.Typical.Months != 0 || len(r.Own.Accounts) != 1 {
		t.Errorf("with nothing but yen: %+v", r)
	}
}

func TestChoice(t *testing.T) {
	f, api := empty(t)
	read := func() networth.Choice {
		t.Helper()
		choice, err := api.Choice(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return choice
	}
	if got := read(); got != (networth.Choice{Months: 6}) {
		t.Errorf("at first: %+v", got)
	}
	for _, wanted := range []networth.Choice{{Months: 24}, {Months: networth.AllTime, Full: true}, {Months: 12}} {
		if _, err := api.Choose(t.Context(), wanted); err != nil {
			t.Fatal(err)
		}
		if got := read(); got != wanted {
			t.Errorf("chose %+v, got %+v", wanted, got)
		}
	}
	if receipt, err := api.Choose(t.Context(), networth.Choice{Months: 12}); err != nil || len(receipt.Changes) != 0 {
		t.Errorf("the same again: %+v, %v", receipt, err)
	}
	if _, err := api.Choose(t.Context(), networth.Choice{Months: 7}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("seven months: %v", err)
	}
	for _, raw := range []string{"{broken", `{"trendMonths":999}`} {
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.damage", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.SetValue(tx, kernel.Values, "cashflux:networth:config", raw)
		}}); err != nil {
			t.Fatal(err)
		}
		if got := read(); got.Months != 6 {
			t.Errorf("%s: %+v", raw, got)
		}
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.Choose(t.Context(), networth.Choice{Months: 1, Full: true}); err != nil {
		t.Errorf("somebody who may only look: %v", err)
	}
}

func TestWhatCannotBeAddedUpIsAnError(t *testing.T) {
	const most = 1<<63 - 1
	mixed := owned("mixed", domain.TypeChecking, "USD", 0)
	mixed.OpeningBalance.Currency = "EUR"
	for name, seed := range map[string]func(*kerneltest.Fixture){
		"balances": func(f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Accounts, owned("a", domain.TypeChecking, "USD", most), owned("b", domain.TypeChecking, "USD", most))
		},
		"steps": func(f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, entry("a", "checking", on(3, 2), usd(most-1000000)), entry("b", "loan", on(3, 2), usd(most-1000000)))
		},
		"spending": func(f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, entry("a", "checking", on(2, 2), usd(-most)), entry("b", "gone", on(2, 2), usd(-most)))
		},
		"currencies":   func(f *kerneltest.Fixture) { kerneltest.Seed(t, f, kernel.Accounts, mixed) },
		"accounts":     func(f *kerneltest.Fixture) { f.Store.Write(t, kernel.Accounts.Table(), "x", "broken") },
		"transactions": func(f *kerneltest.Fixture) { f.Store.Write(t, kernel.Transactions.Table(), "x", "broken") },
		"links":        func(f *kerneltest.Fixture) { f.Store.Write(t, kernel.TxnLinks.Table(), "x", "broken") },
	} {
		f, api := household(t)
		seed(f)
		if r, err := api.Page(t.Context(), networth.View{Months: 1}); err == nil {
			t.Errorf("%s: net worth %v", name, r.Net)
		}
	}
}

// FuzzFiguresAgree builds random households and checks that no two figures of a report disagree.
func FuzzFiguresAgree(f *testing.F) {
	for seed := range uint64(80) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) {
		random := func(n uint64) int64 {
			seed = seed*6364136223846793005 + 1442695040888963407
			return int64((seed >> 33) % n)
		}
		fixture, api := household(t)
		accounts := []string{"checking", "euros", "home", "pocket", "yen", "loan", "card"}
		currencies := map[string]string{"euros": "EUR", "yen": "JPY"}
		for i := range 30 {
			account := accounts[random(7)]
			currency := currencies[account]
			if currency == "" {
				currency = "USD"
			}
			txn := entry("r"+strconv.Itoa(i), account, on(1, 1+int(random(120))), money.New(random(400001)-200000, currency))
			if random(4) == 0 {
				txn.Desc, txn.Source = corrected, domain.TxnSourceManual
			}
			kerneltest.Seed(t, fixture, kernel.Transactions, txn)
		}
		for _, months := range networth.Windows() {
			agree(t, report(t, api, months))
		}
	})
}

func agree(t *testing.T, r networth.Page) {
	t.Helper()
	for _, p := range r.Points {
		if p.AssetsMinor-p.LiabilitiesMinor != p.NetMinor {
			t.Errorf("%v: %d - %d is not %d", p.At, p.AssetsMinor, p.LiabilitiesMinor, p.NetMinor)
		}
	}
	b := r.Bridge
	if b.StartMinor+b.LegsSumMinor() != b.EndMinor || b.StartMinor != r.Points[0].NetMinor || b.EndMinor != r.Net.Amount.Amount {
		t.Errorf("bridge %+v, points %+v, net %v", b, r.Points, r.Net)
	}
	if net, err := r.Assets.Amount.Sub(r.Debts.Amount); err != nil || net != r.Net.Amount || r.Own.Total != r.Assets.Amount || r.Owe.Total != r.Debts.Amount {
		t.Errorf("%v - %v is not %v; sides %v and %v", r.Assets, r.Debts, r.Net, r.Own.Total, r.Owe.Total)
	}
	var moved int64
	for name, side := range map[string]networth.Side{"own": r.Own, "owe": r.Owe} {
		var parts, accounts, percent int64
		for _, part := range side.Parts {
			parts += part.Amount.Amount
		}
		for _, account := range side.Accounts {
			if account.Start.Amount+account.Flow.Amount+account.Adjusted.Amount != account.End.Amount || account.Move.Amount != account.End.Amount-account.Start.Amount {
				t.Errorf("%s does not add up: %+v", account.ID, account)
			}
			if account.Counted {
				accounts += account.Worth.Amount
				moved += account.Move.Amount
				percent += account.Percent
				if account.Worth.IsNegative() {
					t.Errorf("%s makes %s smaller: %+v", account.ID, name, account)
				}
			}
		}
		if parts != side.Total.Amount || accounts != side.Total.Amount {
			t.Errorf("%s is %v, its parts are %d and its accounts %d", name, side.Total, parts, accounts)
		}
		if side.Total.IsPositive() && percent != 100 {
			t.Errorf("%s adds up to %d percent", name, percent)
		}
	}
	var listed int64
	for _, account := range r.Movers {
		listed += account.Move.Amount
	}
	if moved != b.DeltaMinor() || listed != b.DeltaMinor() {
		t.Errorf("accounts moved %d, those listed %d, net worth %d", moved, listed, b.DeltaMinor())
	}
}

func TestAReportCanBeReadTwice(t *testing.T) {
	_, api := household(t)
	if a, b := report(t, api, 12), report(t, api, 12); !reflect.DeepEqual(a, b) {
		t.Error("the two differ")
	}
}

// SPDX-License-Identifier: MIT

package networth_test

import (
	"errors"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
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
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})})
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

// damaged tells the check of the books, where the fixture has one, that they are damaged on purpose:
// in the given ways, or so that they cannot be read.
func damaged(f *kerneltest.Fixture, why string, checks ...integrity.Check) {
	if known, ok := any(f).(interface {
		Broken(string, ...integrity.Check)
		Unreadable(string)
	}); ok && len(checks) > 0 {
		known.Broken(why, checks...)
	} else if ok {
		known.Unreadable(why)
	}
}

func TestWhatCannotBeAddedUpIsAnError(t *testing.T) {
	const most = 1<<63 - 1
	mixed := owned("mixed", domain.TypeChecking, "USD", 0)
	mixed.OpeningBalance.Currency = "EUR"
	for _, tt := range []struct {
		name string
		// broken is what the check of the books finds, empty when a record cannot even be read.
		broken []integrity.Check
		seed   func(*kerneltest.Fixture)
	}{
		{"balances", []integrity.Check{"net-worth"}, func(f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Accounts, owned("a", domain.TypeChecking, "USD", most), owned("b", domain.TypeChecking, "USD", most))
		}},
		{"spending", []integrity.Check{"net-worth", "orphan-account"}, func(f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, entry("a", "checking", on(2, 2), usd(-most)), entry("b", "gone", on(2, 2), usd(-most)))
		}},
		{"currencies", []integrity.Check{"balance"}, func(f *kerneltest.Fixture) { kerneltest.Seed(t, f, kernel.Accounts, mixed) }},
		{"accounts", nil, func(f *kerneltest.Fixture) { f.Store.Write(t, kernel.Accounts.Table(), "x", "broken") }},
		{"transactions", nil, func(f *kerneltest.Fixture) { f.Store.Write(t, kernel.Transactions.Table(), "x", "broken") }},
		{"links", nil, func(f *kerneltest.Fixture) { f.Store.Write(t, kernel.TxnLinks.Table(), "x", "broken") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, api := household(t)
			damaged(f, "what cannot be read or does not fit is an error and not a wrong total", tt.broken...)
			tt.seed(f)
			if r, err := api.Page(t.Context(), networth.View{Months: 1}); err == nil {
				t.Errorf("net worth %v", r.Net)
			}
			if r, err := api.(networth.OldAPI).OldPage(t.Context(), networth.View{Months: 1}); err == nil {
				t.Errorf("the old screen shows %v", r.Net)
			}
		})
	}
}

func show(t *testing.T, api networth.API, months int) networth.Page {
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

func parts(side networth.Side) []string {
	var out []string
	for _, part := range side.Parts {
		out = append(out, string(part.Kind)+" "+strconv.FormatInt(part.Amount.Amount, 10)+" "+strconv.FormatInt(part.Percent, 10)+"%")
	}
	return out
}

func TestTheAnswerAndItsReasons(t *testing.T) {
	_, api := household(t)
	p := show(t, api, 1)
	// Checking 120000, euros 10000, home 550000 and 2000 paid too much on the card; the loan is 191000.
	if p.Net.Amount != usd(491000) || !slices.Equal(p.Net.Missing, []string{"JPY"}) || p.Start != usd(338000) {
		t.Errorf("net %v, start %v", p.Net, p.Start)
	}
	if a := p.Answer; a.Way != networth.Up || a.Below || a.Amount != usd(491000) || a.Change != usd(153000) || a.Reason == nil ||
		*a.Reason != (networth.Reason{Kind: networth.Kept, Amount: usd(89000)}) {
		t.Errorf("answer %+v, reason %+v", a, a.Reason)
	}
	want := []networth.Step{
		{Kind: networth.Kept, Amount: usd(89000), Accounts: []networth.StepAccount{{AccountID: "checking", Name: "checking", Amount: usd(89000)}}},
		{Kind: networth.Values, Amount: usd(50000), Accounts: []networth.StepAccount{{AccountID: "home", Name: "home", Amount: usd(50000)}}},
		{Kind: networth.Paid, Amount: usd(15000), Accounts: []networth.StepAccount{{AccountID: "loan", Name: "loan", Amount: usd(10000)}, {AccountID: "card", Name: "card", Amount: usd(5000)}}},
		{Kind: networth.Borrowed, Amount: usd(-1000), Accounts: []networth.StepAccount{{AccountID: "loan", Name: "loan", Amount: usd(-1000)}}},
	}
	if !reflect.DeepEqual(p.Steps, want) {
		t.Errorf("steps %+v", p.Steps)
	}
	if got := names(p.Movers); !slices.Equal(got, []string{"checking", "home", "loan", "card"}) {
		t.Errorf("movers %v", got)
	}
	if w := p.Window; !w.From.Equal(on(3, 1)) || !w.To.Equal(on(3, 18)) || !p.Today.Equal(on(3, 18)) || !p.CanEdit {
		t.Errorf("window %+v on %v", w, p.Today)
	}
}

func TestEveryWayItCanGo(t *testing.T) {
	type side = struct{ before, now int64 }
	for name, tt := range map[string]struct {
		side
		way    networth.Way
		below  bool
		reason networth.StepKind
	}{
		"more":            {side{100, 150}, networth.Up, false, networth.Kept},
		"less":            {side{100, 70}, networth.Down, false, networth.Kept},
		"same":            {side{100, 100}, networth.Same, false, ""},
		"nothing left":    {side{100, 0}, networth.Down, false, networth.Kept},
		"overdrawn":       {side{100, -30}, networth.Down, true, networth.Kept},
		"less overdrawn":  {side{-90, -30}, networth.Up, true, networth.Kept},
		"still overdrawn": {side{-30, -30}, networth.Same, true, ""},
	} {
		f, api := empty(t)
		kerneltest.Seed(t, f, kernel.Accounts, owned("a", domain.TypeChecking, "USD", 0))
		kerneltest.Seed(t, f, kernel.Transactions, entry("before", "a", on(1, 3), usd(tt.before)))
		if tt.now != tt.before {
			kerneltest.Seed(t, f, kernel.Transactions, entry("now", "a", on(3, 3), usd(tt.now-tt.before)))
		}
		a := show(t, api, 1).Answer
		if a.Way != tt.way || a.Below != tt.below || a.Amount != usd(max(tt.now, -tt.now)) || a.Change != usd(max(tt.now-tt.before, tt.before-tt.now)) ||
			(a.Reason == nil) != (tt.reason == "") || a.Reason != nil && (a.Reason.Kind != tt.reason || a.Reason.Amount != a.Change) {
			t.Errorf("%s: %+v, reason %+v", name, a, a.Reason)
		}
	}
}

// The reason is the largest step in the direction net worth went, also when another one was larger.
func TestTheReasonPointsTheSameWay(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts, owned("cash", domain.TypeChecking, "USD", 1000), owned("fund", domain.TypeInvestment, "USD", 1000), owned("home", domain.TypeProperty, "USD", 1000))
	loss := entry("loss", "fund", on(3, 4), usd(-500))
	loss.Desc, loss.Source = corrected, domain.TxnSourceManual
	value := entry("value", "home", on(3, 4), usd(300))
	value.Desc, value.Source = corrected, domain.TxnSourceManual
	kerneltest.Seed(t, f, kernel.Transactions, entry("old", "cash", on(2, 1), usd(5)), entry("pay", "cash", on(3, 5), usd(250)), loss, value)
	p := show(t, api, 1)
	if p.Steps[0].Kind != networth.Market || p.Answer.Way != networth.Up || *p.Answer.Reason != (networth.Reason{Kind: networth.Values, Amount: usd(300)}) {
		t.Errorf("steps %+v, reason %+v", p.Steps, p.Answer.Reason)
	}
}

func TestTheTwoSides(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, owned("short", domain.TypeChecking, "USD", -8000), owned("spare", domain.TypeOther, "USD", 0))
	p := show(t, api, 1)
	if got := parts(p.Own); !slices.Equal(got, []string{"cash 130000 19%", "property 550000 81%", "cards 2000 0%"}) || p.Own.Total.Amount != usd(682000) || !slices.Equal(p.Own.Total.Missing, []string{"JPY"}) {
		t.Errorf("owned: %v of %v", got, p.Own.Total)
	}
	if got := parts(p.Owe); !slices.Equal(got, []string{"cash 8000 4%", "loans 191000 96%"}) || p.Owe.Total.Amount != usd(199000) || len(p.Owe.Total.Missing) != 0 {
		t.Errorf("owed: %v of %v", got, p.Owe.Total)
	}
	if p.DebtPercent == nil || *p.DebtPercent != 29 {
		t.Errorf("owed are %v percent", p.DebtPercent)
	}
	cash := p.Own.Parts[0].Accounts
	if got := names(cash); !slices.Equal(got, []string{"checking", "euros"}) || cash[1].Held != money.New(5000, "EUR") || cash[1].Worth != usd(10000) || cash[1].Percent != 1 {
		t.Errorf("cash: %+v", cash)
	}
	loan := p.Owe.Parts[1].Accounts[0]
	if !loan.Owed || loan.Held != usd(191000) || loan.Start != usd(-200000) || loan.End != usd(-191000) || loan.Flow != usd(9000) || loan.Move != usd(9000) || loan.Stated || loan.Percent != 96 {
		t.Errorf("loan: %+v", loan)
	}
	home := p.Own.Parts[1].Accounts[0]
	if home.Adjusted != usd(50000) || !home.Flow.IsZero() || !home.Stated || !home.Checked.Equal(on(1, 2)) {
		t.Errorf("home: %+v", home)
	}
	// An overdrawn account holds nothing to spend. February cost 30000 after the refund; January does
	// not count, for its first record is from the 5th.
	if r := p.Reserve; r.Cash != usd(130000) || r.Spending.Amount != usd(30000) || r.Months != 1 || r.Tenths != 43 || !r.Known {
		t.Errorf("reserve %+v", r)
	}
}

func TestWhatTheFiguresRestOn(t *testing.T) {
	f, api := household(t)
	never := owned("never", domain.TypeSavings, "USD", 1)
	never.BalanceAsOf = time.Time{}
	kerneltest.Seed(t, f, kernel.Accounts, never)
	p := show(t, api, 1)
	if p.Counted != 6 || p.InUse != 8 || !slices.Equal(p.Converted, []string{"EUR"}) {
		t.Errorf("%d of %d, converted %v", p.Counted, p.InUse, p.Converted)
	}
	if got := names(p.LeftOut); !slices.Equal(got, []string{"pocket", "yen"}) || p.LeftOut[0].LeftOut != networth.ByChoice || p.LeftOut[1].LeftOut != networth.NoRate {
		t.Errorf("left out %+v", p.LeftOut)
	}
	if pocket, yen := p.LeftOut[0], p.LeftOut[1]; pocket.Worth != usd(40700) || pocket.Old || yen.Held != money.New(200, "JPY") || yen.Worth.Amount != 0 {
		t.Errorf("left out %+v", p.LeftOut)
	}
	if got := names(p.Old); len(got) == 0 || got[0] != "never" || slices.Contains(got, "checking") {
		t.Errorf("old: %v", got)
	}
	if p.Largest == nil || p.Largest.ID != "home" || p.Largest.Percent != 81 || p.LargestOld != slices.Contains(names(p.Old), "home") {
		t.Errorf("largest %+v, old %v", p.Largest, p.LargestOld)
	}
	f.Identity.Become(domain.RoleViewer)
	if show(t, api, 1).CanEdit {
		t.Error("a member who may only look can edit")
	}
}

func TestTheLargestNeedsOthersBesideIt(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts, owned("a", domain.TypeChecking, "USD", 100))
	if p := show(t, api, 1); p.Largest != nil {
		t.Errorf("the only account: %+v", p.Largest)
	}
	kerneltest.Seed(t, f, kernel.Accounts, owned("b", domain.TypeChecking, "USD", 100), owned("c", domain.TypeChecking, "USD", 101))
	if p := show(t, api, 1); p.Largest == nil || p.Largest.ID != "c" {
		t.Errorf("a third: %+v", p.Largest)
	}
	kerneltest.Seed(t, f, kernel.Accounts, owned("d", domain.TypeChecking, "USD", 100))
	if p := show(t, api, 1); p.Largest != nil {
		t.Errorf("a quarter: %+v", p.Largest)
	}
}

func days(p networth.Page) []time.Time {
	var out []time.Time
	for _, point := range p.Points {
		out = append(out, point.Day)
	}
	return out
}

func TestHistoryBeginsWithTheFirstRecord(t *testing.T) {
	f, api := household(t) // The home was valued on January 2, before the first transaction.
	want := []time.Time{on(1, 2), on(2, 1), on(3, 1), on(3, 18)}
	for _, months := range []int{6, 12, 60, networth.AllTime} {
		p := show(t, api, months)
		if !slices.Equal(days(p), want) || !p.Window.From.Equal(on(1, 2)) || p.Points[0].Net != p.Start || p.Points[3].Net != p.Net.Amount {
			t.Errorf("%d months: %v, %+v, start %v", months, days(p), p.Window, p.Start)
		}
	}
	// This month has a point for every day, and today only one.
	p := show(t, api, 1)
	if len(p.Points) != 18 || !p.Points[0].Day.Equal(on(3, 1)) || !p.Points[16].Day.Equal(on(3, 17)) || !p.Points[17].Day.Equal(on(3, 18)) {
		t.Errorf("days %v", days(p))
	}
	if p.Points[0].Net != usd(338000) || p.Points[1].Net != usd(418000) || p.Points[17].Owe != usd(191000) {
		t.Errorf("points %+v", p.Points)
	}
	kerneltest.Seed(t, f, kernel.Transactions, entry("first", "checking", time.Date(2010, 5, 3, 0, 0, 0, 0, time.UTC), usd(1)))
	p = show(t, api, networth.AllTime)
	if len(p.Points) > 40 || p.Points[0].Net != p.Start || !p.Window.From.Equal(time.Date(2010, 5, 3, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("a long history: %+v with %d points", p.Window, len(p.Points))
	}
	if p = show(t, api, 60); !p.Window.From.Equal(time.Date(2021, 4, 1, 0, 0, 0, 0, time.UTC)) || len(p.Points) != 31 {
		t.Errorf("five years: %+v with %d points", p.Window, len(p.Points))
	}
}

func TestTheMonthThatStartsToday(t *testing.T) {
	f, api := household(t)
	f.Clock.Set(time.Date(2026, 4, 1, 15, 0, 0, 0, time.UTC))
	p := show(t, api, 1)
	if p.Answer.Way != networth.Started || !p.Answer.Change.IsZero() || p.Answer.Reason != nil || p.Answer.Amount != p.Net.Amount || len(p.Points) != 1 {
		t.Errorf("%+v, %d points", p.Answer, len(p.Points))
	}
	if p = show(t, api, 6); p.Answer.Way != networth.Up || !p.Points[len(p.Points)-1].Day.Equal(on(4, 1)) || !p.Points[len(p.Points)-2].Day.Equal(on(3, 1)) {
		t.Errorf("%+v, %v", p.Answer, days(p))
	}
}

// grown has one account with 900 dollars, and 400 more in the middle of each month since the start of 2025.
func grown(t *testing.T) (*kerneltest.Fixture, networth.API) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts, owned("a", domain.TypeSavings, "USD", 90000))
	for month := time.January; month <= time.February+12; month++ {
		kerneltest.Seed(t, f, kernel.Transactions, entry("pay-"+strconv.Itoa(int(month)), "a", time.Date(2025, month, 15, 0, 0, 0, 0, time.UTC), usd(40000)))
	}
	return f, api
}

func TestMilestonesAreAboutTheWholeHistory(t *testing.T) {
	f, api := grown(t)
	p := show(t, api, 1)
	var got []string
	for _, m := range p.Milestones {
		got = append(got, m.Day.Format("2006-01-02 ")+string(m.Kind)+" "+strconv.FormatInt(m.Amount.Amount/100, 10)+" from "+strconv.FormatInt(m.From.Amount/100, 10)+" in "+strconv.Itoa(m.Months))
	}
	want := []string{"2026-02-28 high 6500 from 0 in 0", "2025-11-30 passed 5000 from 2500 in 7", "2025-04-30 passed 2500 from 1000 in 3", "2025-01-31 passed 1000 from 0 in 0"}
	if !slices.Equal(got, want) {
		t.Errorf("milestones\n%q, want\n%q", got, want)
	}
	// 6500 dollars, with 4800 more in the 382 days since the first of March 2025, and twelve months are 365 days.
	if p.Next == nil || *p.Next != (networth.Next{Amount: usd(700000), PerMonth: usd(38120), Months: 2, Average: 12}) || p.Stalled {
		t.Errorf("next %+v", p.Next)
	}
	if all := show(t, api, networth.AllTime); !reflect.DeepEqual(all.Milestones, p.Milestones) || !reflect.DeepEqual(all.Next, p.Next) {
		t.Error("the window changes the milestones")
	}
	kerneltest.Seed(t, f, kernel.Transactions, entry("roof", "a", on(3, 10), usd(-700000)))
	p = show(t, api, 6)
	if m := p.Milestones; m[0].Kind != networth.Fall || m[0].Amount != usd(-50000) || m[0].From != usd(650000) || !m[0].Day.Equal(on(3, 18)) || p.Next != nil || p.Stalled {
		t.Errorf("after the fall: %+v, next %+v", p.Milestones, p.Next)
	}
	for _, kind := range []networth.MilestoneKind{networth.Below, networth.Back} {
		if !slices.ContainsFunc(p.Milestones, func(m networth.Milestone) bool { return m.Kind == kind }) {
			t.Errorf("nothing says %q", kind)
		}
	}
	kerneltest.Seed(t, f, kernel.Transactions, entry("help", "a", on(3, 11), usd(60000)))
	if p = show(t, api, 6); p.Next != nil || !p.Stalled {
		t.Errorf("a household that shrinks: %+v, stalled %v", p.Next, p.Stalled)
	}
}

func TestADebtPaidOffIsATurn(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts, owed("loan", domain.TypeLoan, 5000), owned("a", domain.TypeSavings, "USD", 1000))
	kerneltest.Seed(t, f, kernel.Transactions, entry("x", "a", on(1, 5), usd(1)), entry("pay", "loan", on(2, 5), usd(-5000)))
	p := show(t, api, 1)
	if !slices.ContainsFunc(p.Milestones, func(m networth.Milestone) bool { return m.Kind == networth.Above && m.Day.Equal(on(2, 28)) }) {
		t.Errorf("milestones %+v", p.Milestones)
	}
}

func TestAMonthOfHistoryComesBeforeAPace(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts, owned("a", domain.TypeSavings, "USD", 1000))
	kerneltest.Seed(t, f, kernel.Transactions, entry("x", "a", on(2, 27), usd(1)), entry("y", "a", on(3, 2), usd(500)))
	if p := show(t, api, 6); p.Next != nil || p.Stalled {
		t.Errorf("after three weeks: %+v", p.Next)
	}
}

func TestNothingToSay(t *testing.T) {
	f, api := empty(t)
	if p := show(t, api, 6); !p.Empty || !p.CanEdit {
		t.Errorf("without accounts: %+v", p)
	}
	archived := owned("old", domain.TypeChecking, "USD", 5)
	archived.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, archived)
	if p := show(t, api, 6); !p.Empty {
		t.Errorf("with an archived account: %+v", p)
	}
	apart := owned("apart", domain.TypeSavings, "USD", 5)
	apart.ExcludeFromNetWorth = true
	kerneltest.Seed(t, f, kernel.Accounts, apart)
	if p := show(t, api, 6); p.Empty || p.Answer.Way != networth.NoneCounted || p.Counted != 0 || len(p.LeftOut) != 1 || p.LeftOut[0].Worth != usd(5) ||
		!reflect.DeepEqual(p.Own.Total, kernel.Total{Amount: usd(0)}) || !reflect.DeepEqual(p.Owe.Total, kernel.Total{Amount: usd(0)}) || p.Reserve.Cash != usd(0) {
		t.Errorf("with everything left out: %+v", p)
	}
	kerneltest.Seed(t, f, kernel.Accounts, owned("yen", domain.TypeSavings, "JPY", 300))
	p := show(t, api, 6)
	wantMissing := kernel.Total{Amount: usd(0), Missing: []string{"JPY"}}
	wantZero := kernel.Total{Amount: usd(0)}
	if p.Answer.Way != networth.NoRates || !reflect.DeepEqual(p.Net, wantMissing) ||
		!reflect.DeepEqual(p.Own.Total, wantMissing) || !reflect.DeepEqual(p.Owe.Total, wantZero) || p.Reserve.Cash != usd(0) ||
		len(p.LeftOut) != 2 || len(p.Points) != 0 || p.Next != nil {
		t.Errorf("with nothing but yen: %+v", p)
	}
	var invalid *kernel.InvalidError
	if _, err := api.Page(t.Context(), networth.View{Months: 5}); !errors.As(err, &invalid) || invalid.Problems[0].Code != networth.ProblemWindow {
		t.Errorf("five months: %v", err)
	}
}

func TestABrokenBalanceNamesItsAccount(t *testing.T) {
	f, api := household(t)
	mixed := owned("mixed", domain.TypeChecking, "USD", 0)
	mixed.OpeningBalance.Currency = "EUR"
	damaged(f, "the problem names the account", "balance")
	kerneltest.Seed(t, f, kernel.Accounts, mixed)
	var invalid *kernel.InvalidError
	_, err := api.Page(t.Context(), networth.View{Months: 1})
	if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || !reflect.DeepEqual(invalid.Problems[0], kernel.Problem{Field: "accounts", Code: networth.ProblemBalance, Args: []any{"mixed"}}) {
		t.Errorf("got %v", err)
	}
}

// FuzzEveryFigureAgrees builds random households and checks that no two figures of a page disagree.
func FuzzEveryFigureAgrees(f *testing.F) {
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
			p := show(t, api, months)
			agree(t, p)
			follow(t, api, p)
			old := report(t, api, months)
			if old.Net.Amount != p.Net.Amount || old.Assets.Amount != p.Own.Total.Amount || old.Debts.Amount != p.Owe.Total.Amount ||
				!slices.Equal(old.Net.Missing, p.Net.Missing) || !slices.Equal(old.Assets.Missing, p.Own.Total.Missing) || !slices.Equal(old.Debts.Missing, p.Owe.Total.Missing) {
				t.Errorf("the old screen has %v, %v, %v and the new page %v, %v, %v", old.Net, old.Assets, old.Debts, p.Net, p.Own.Total, p.Owe.Total)
			}
		}
	})
}

func agree(t *testing.T, p networth.Page) {
	t.Helper()
	net, change := p.Net.Amount.Amount, p.Net.Amount.Amount-p.Start.Amount
	var steps, moves int64
	for _, step := range p.Steps {
		var accounts int64
		for _, account := range step.Accounts {
			accounts += account.Amount.Amount
		}
		if step.Amount.IsZero() || step.Kind != networth.Rounding && accounts != step.Amount.Amount {
			t.Errorf("%s is %v and its accounts %d", step.Kind, step.Amount, accounts)
		}
		steps += step.Amount.Amount
	}
	for _, account := range p.Movers {
		moves += account.Move.Amount
	}
	if steps != change || moves != change || p.Answer.Change != usd(max(change, -change)) && p.Answer.Way != networth.Started {
		t.Errorf("changed %d, steps %d, accounts %d, answer %+v", change, steps, moves, p.Answer)
	}
	if p.Own.Total.Amount.Amount-p.Owe.Total.Amount.Amount != net {
		t.Errorf("%v less %v is not %d", p.Own.Total, p.Owe.Total, net)
	}
	for _, point := range p.Points {
		if point.Own.Amount-point.Owe.Amount != point.Net.Amount || point.Own.IsNegative() || point.Owe.IsNegative() {
			t.Errorf("point %+v", point)
		}
	}
	if first, last := p.Points[0], p.Points[len(p.Points)-1]; first.Net != p.Start || last.Net != p.Net.Amount || last.Own != p.Own.Total.Amount || last.Owe != p.Owe.Total.Amount {
		t.Errorf("the history goes from %+v to %+v", first, last)
	}
	for _, side := range []networth.Side{p.Own, p.Owe} {
		var sum, percent int64
		for _, part := range side.Parts {
			var accounts int64
			for _, account := range part.Accounts {
				accounts += account.Worth.Amount
				if account.LeftOut != "" || account.Start.Amount+account.Flow.Amount+account.Adjusted.Amount != account.End.Amount ||
					account.Move.Amount != account.End.Amount-account.Start.Amount || account.Owed != account.End.IsNegative() {
					t.Errorf("%s does not add up: %+v", account.ID, account)
				}
			}
			if accounts != part.Amount.Amount || !part.Amount.IsPositive() {
				t.Errorf("%s is %v and its accounts %d", part.Kind, part.Amount, accounts)
			}
			sum, percent = sum+part.Amount.Amount, percent+part.Percent
		}
		if sum != side.Total.Amount.Amount || sum > 0 && percent != 100 {
			t.Errorf("%v has parts of %d and %d percent", side.Total, sum, percent)
		}
	}
}

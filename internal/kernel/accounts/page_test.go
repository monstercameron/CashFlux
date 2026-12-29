// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func in(currency string, a domain.Account, minor int64) domain.Account {
	a.Currency, a.OpeningBalance = currency, money.New(minor, currency)
	return a
}

// wealthy has accounts of many kinds, in three currencies, one of them without a rate.
func wealthy(t *testing.T) (*kerneltest.Fixture, accounts.API) {
	t.Helper()
	f, api := organised(t)
	locked := in("USD", asset("locked", "Fixed term", domain.TypeSavings), 700_00)
	locked.LockUntil = time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	paidOver := in("USD", debt("visa", "Visa", domain.TypeCreditCard, domain.LiabilityNegativeOwed), 25_00)
	kerneltest.Seed(t, f, kernel.Accounts,
		in("EUR", asset("euro", "Girokonto", domain.TypeChecking), 90_00),
		in("ISK", asset("isk", "Iceland", domain.TypeSavings), 84_000),
		in("USD", asset("fund", "Fund", domain.TypeInvestment), 5_000_00),
		in("USD", debt("power", "Power", domain.TypeUtilities, domain.LiabilityPositiveOwed), 40_00),
		locked, paidOver,
	)
	setRates(t, f, map[string]float64{"EUR": 1.5})
	return f, api
}

func setRates(t *testing.T, f *kerneltest.Fixture, rates map[string]float64) {
	t.Helper()
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(rates)})
	}}); err != nil {
		t.Fatal(err)
	}
}

func page(t *testing.T, api accounts.API, view accounts.View) accounts.Page {
	t.Helper()
	got, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// outline writes the groups of a page as "id: account account".
func outline(p accounts.Page) []string {
	var out []string
	for _, side := range p.Sides {
		for _, group := range side.Groups {
			line := group.ID + ":"
			for _, row := range group.Rows {
				line += " " + row.AccountID
			}
			out = append(out, line)
		}
	}
	return out
}

func wantOutline(t *testing.T, p accounts.Page, want ...string) {
	t.Helper()
	if got := outline(p); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestPageByKind(t *testing.T) {
	_, api := wealthy(t)
	got := page(t, api, accounts.View{By: accounts.ByKind, Archived: true})
	wantOutline(t, got,
		"own:cash: euro held savings spare checking isk", "own:locked: locked", "own:invested: fund", "own:cards: visa",
		"owe:cards: card", "owe:other: power")
	if got.Accounts != 11 || !got.CanSearch || !got.CanEdit || !got.CanTransfer || len(got.Ways) != 3 || !got.Today.Equal(day(18)) {
		t.Errorf("page = %+v", got)
	}
	if len(got.Archived) != 1 || got.Archived[0].AccountID != "old" || got.Archived[0].Old {
		t.Errorf("archived %+v", got.Archived)
	}
	own, owe := got.Sides[0], got.Sides[1]
	// 86 + 100 + 100 + 100 in dollars and 90 euros at 1.50; the krónur have no rate.
	cash := own.Groups[0]
	if cash.Total == nil || cash.Total.Amount != usd(521_00) || !reflect.DeepEqual(cash.Total.Missing, []string{"ISK"}) {
		t.Errorf("cash adds up to %+v", cash.Total)
	}
	if want := []money.Money{usd(386_00), money.New(90_00, "EUR"), money.New(84_000, "ISK")}; !reflect.DeepEqual(cash.Parts, want) {
		t.Errorf("held as %v, want %v", cash.Parts, want)
	}
	if own.Kind != accounts.YouOwn || own.Total.Amount != usd(6_246_00) || own.Total.Complete() {
		t.Errorf("owned %+v", own.Total)
	}
	if owe.Kind != accounts.YouOwe || owe.Total.Amount != usd(140_00) {
		t.Errorf("owed %+v", owe.Total)
	}
	euro, visa := cash.Rows[0], own.Groups[3].Rows[0]
	if *euro.Amount != money.New(90_00, "EUR") || *euro.InBase != usd(135_00) || !euro.Old || !euro.Checked.IsZero() {
		t.Errorf("euro row %+v", euro)
	}
	if *visa.Amount != usd(25_00) || !visa.InFavor || visa.InBase != nil {
		t.Errorf("an overpaid card is %+v", visa)
	}
}

// What is owed most comes first, also among debts in several currencies. Nobody can say how much a debt without an
// exchange rate is, so it comes last, as in the picture of what is owed. Two that are equal keep the order of their names.
func TestTheLargestDebtComesFirstAndOneWithoutARateLast(t *testing.T) {
	f, api := household(t)
	withRates(t, f, map[string]float64{"EUR": 1.5})
	owes := func(id, name, code string, minor int64) domain.Account {
		return in(code, debt(id, name, domain.TypeCreditCard, domain.LiabilityNegativeOwed), -minor)
	}
	kerneltest.Seed(t, f, kernel.Accounts, owes("krona", "A krona card", "ISK", 900_000), owes("small", "Small", "USD", 20_00),
		owes("euro", "Euro", "EUR", 80_00), owes("twin", "Another card", "USD", 100_00))
	got := page(t, api, accounts.View{By: accounts.ByKind})
	wantOutline(t, got, "own:cash: savings spare checking", "owe:cards: euro twin card small krona")
	var drawn []string
	for _, share := range got.Owe {
		drawn = append(drawn, share.AccountID)
	}
	if want := []string{"euro", "twin", "card", "small", "krona"}; !slices.Equal(drawn, want) {
		t.Errorf("the picture has %q, want %q", drawn, want)
	}
}

func TestPageByBankAndByGroup(t *testing.T) {
	_, api := wealthy(t)
	got := page(t, api, accounts.View{By: accounts.ByBank})
	wantOutline(t, got, "bank:bank: held", "bank:: fund locked euro savings spare checking visa power card isk")
	if side := got.Sides[0]; side.Kind != accounts.Everything || side.Total.Amount != usd(6_106_00) || side.Groups[0].Name != "Bank" {
		t.Errorf("by bank %+v", side)
	}
	if got.Archived != nil {
		t.Error("archived accounts are shown without being asked for")
	}
	// The household has groups, so this is how the page starts. Its order of accounts stays.
	got = page(t, api, accounts.View{})
	wantOutline(t, got, "daily: checking", "rest: savings card", ": fund locked euro held spare visa power isk")
	rest := got.Sides[0].Groups[1]
	if got.By != accounts.ByGroup || rest.OwnGroupID != "rest" || rest.Total.Amount != usd(0) || *rest.Rows[1].Amount != usd(-100_00) {
		t.Errorf("by group %+v", rest)
	}
}

// A side of which nothing can be converted would say $0, as if there were nothing.
func TestASideWithoutARateHasNoTotal(t *testing.T) {
	f := kerneltest.New(t)
	api := accounts.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Accounts, in("ISK", asset("isk", "Isk", domain.TypeChecking), 500))
	if side := page(t, api, accounts.View{By: accounts.ByKind}).Sides[0]; side.Total != nil {
		t.Errorf("the side has %+v", side.Total)
	}
	kerneltest.Seed(t, f, kernel.Accounts, in("USD", asset("usd", "Usd", domain.TypeSavings), 7_00))
	want := kernel.Total{Amount: usd(7_00), Missing: []string{"ISK"}}
	if side := page(t, api, accounts.View{By: accounts.ByKind}).Sides[0]; side.Total == nil || !reflect.DeepEqual(*side.Total, want) {
		t.Errorf("the side has %+v, want %+v", side.Total, want)
	}
}

func TestAnAccountLeftOutIsNamed(t *testing.T) {
	f, api := household(t)
	apart := asset("apart", "Apart", domain.TypeSavings)
	apart.ExcludeFromNetWorth = true
	kerneltest.Seed(t, f, kernel.Accounts, apart)
	got := page(t, api, accounts.View{})
	wantOutline(t, got, "own:cash: apart savings spare checking", "owe:cards: card")
	own := got.Sides[0]
	if !reflect.DeepEqual(got.Opening.LeftOut, []string{"Apart"}) || !own.Groups[0].Rows[0].LeftOut || own.Total.Amount != usd(286_00) {
		t.Errorf("owned %+v", own)
	}
	if own.Groups[0].Total.Amount != got.Opening.Cash.Amount {
		t.Errorf("the list has %v in cash and the answer %v", own.Groups[0].Total, got.Opening.Cash)
	}
}

// The side comes from balancesheet, whatever it says, and the two pages cannot disagree.
func TestTheSideIsTheOneOfTheBalanceSheet(t *testing.T) {
	f, api := household(t)
	short := in("USD", asset("short", "Short", domain.TypeChecking), -30_00)
	kerneltest.Seed(t, f, kernel.Accounts, short)
	owned, _ := balancesheet.SideOf(short, -30_00)
	want := accounts.YouOwe
	if owned {
		want = accounts.YouOwn
	}
	got := page(t, api, accounts.View{})
	for _, side := range got.Sides {
		for _, group := range side.Groups {
			for _, row := range group.Rows {
				if row.AccountID == "short" && side.Kind != want {
					t.Errorf("an overdrawn account is on the side %q", side.Kind)
				}
			}
		}
	}
	if got.Opening.Case != accounts.OneOverdrawn || got.Opening.Short != usd(30_00) || got.Opening.Cash.Amount != usd(286_00) {
		t.Errorf("the answer is %+v", got.Opening)
	}
}

func TestSearchLeavesWhatWasAskedFor(t *testing.T) {
	_, api := wealthy(t)
	if _, err := api.SetFolded(t.Context(), "own:cash", true); err != nil {
		t.Fatal(err)
	}
	all := page(t, api, accounts.View{By: accounts.ByKind})
	if !all.Sides[0].Groups[0].Folded || all.Sides[0].Groups[1].Folded {
		t.Error("the folded group is not the one that was asked for")
	}
	got := page(t, api, accounts.View{By: accounts.ByKind, Search: " BANK "})
	wantOutline(t, got, "own:cash: held")
	if got.Sides[0].Groups[0].Folded || got.Sides[0].Total.Amount != usd(100_00) {
		t.Errorf("found %+v", got.Sides[0])
	}
	if !reflect.DeepEqual(got.Opening, all.Opening) || got.Accounts != all.Accounts {
		t.Error("the answer follows the search")
	}
	if got := page(t, api, accounts.View{Search: "nothing"}); len(got.Sides) != 0 {
		t.Errorf("found %q", outline(got))
	}
}

func TestPageOfOneMember(t *testing.T) {
	f, api := household(t)
	hers := asset("hers", "Hers", domain.TypeChecking)
	hers.OwnerID, hers.Scope = "ana", domain.ScopeIndividual
	his := asset("his", "His", domain.TypeChecking)
	his.OwnerID, his.Scope = "ben", domain.ScopeIndividual
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, f, kernel.Accounts, hers, his)
	got := page(t, api, accounts.View{MemberID: "ana"})
	wantOutline(t, got, "own:cash: hers savings spare checking", "owe:cards: card")
	if owner := got.Sides[0].Groups[0].Rows[0].Owner; owner != "Ana" {
		t.Errorf("owner %q", owner)
	}
	if want := []accounts.Owner{{ID: "ana", Name: "Ana"}, {ID: "ben", Name: "Ben"}}; !reflect.DeepEqual(got.Members, want) {
		t.Errorf("members %v", got.Members)
	}
	if len(got.Ways) != 1 || got.By != accounts.ByKind || got.CanSearch {
		t.Errorf("page = %+v", got)
	}
}

func TestOpeningPicksWhatToSay(t *testing.T) {
	card := debt("card", "Card", domain.TypeCreditCard, domain.LiabilityPositiveOwed)
	paid := in("USD", card, 0)
	wallet := asset("wallet", "Wallet", domain.TypeCash)
	huge := in("USD", asset("huge", "Huge", domain.TypeSavings), 1<<63-1)
	apart := asset("apart", "Apart", domain.TypeSavings)
	apart.ExcludeFromNetWorth = true
	for _, tt := range []struct {
		name     string
		accounts []domain.Account
		want     accounts.Opening
	}{
		{"nothing yet", nil, accounts.Opening{}},
		{"cash and a card", []domain.Account{wallet, card}, accounts.Opening{Case: accounts.CashAndCards,
			Cash: whole(100_00), Cards: whole(100_00), Owned: whole(100_00), Owed: whole(100_00), Old: 2, Counted: 2, MostlyOld: true}},
		{"a card that is paid", []domain.Account{wallet, paid}, accounts.Opening{Case: accounts.CashOnly,
			Cash: whole(100_00), Cards: whole(0), Owned: whole(100_00), Owed: whole(0), Old: 2, Counted: 2, MostlyOld: true}},
		{"left out by choice", []domain.Account{wallet, apart}, accounts.Opening{Case: accounts.CashOnly, LeftOut: []string{"Apart"},
			Cash: whole(100_00), Cards: whole(0), Owned: whole(100_00), Owed: whole(0), Old: 2, Counted: 2, MostlyOld: true}},
		{"no cash", []domain.Account{asset("fund", "Fund", domain.TypeInvestment)}, accounts.Opening{Case: accounts.OnlyOwned,
			Cash: whole(0), Cards: whole(0), Owned: whole(100_00), Owed: whole(0), Old: 1, Counted: 1, MostlyOld: true}},
		{"only debts", []domain.Account{card}, accounts.Opening{Case: accounts.OnlyOwed,
			Cash: whole(0), Cards: whole(100_00), Owned: whole(0), Owed: whole(100_00), Old: 1, Counted: 1, MostlyOld: true}},
		{"no rate at all", []domain.Account{in("ISK", wallet, 5)}, accounts.Opening{Case: accounts.NoRates,
			Cash: without("ISK"), Cards: whole(0), Owned: without("ISK"), Owed: whole(0), Old: 1, Counted: 1, MostlyOld: true}},
		{"a balance beyond counting", []domain.Account{wallet, huge}, accounts.Opening{Case: accounts.CashOnly, Unknown: []string{"Huge"},
			Cash: whole(100_00), Cards: whole(0), Owned: whole(100_00), Owed: whole(0), Old: 2, Counted: 2, MostlyOld: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := kerneltest.New(t)
			kerneltest.Seed(t, f, kernel.Accounts, tt.accounts...)
			if slices.Contains(tt.want.Unknown, "Huge") {
				f.Broken("a balance beyond counting", integrity.CheckBalance)
				kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "more", AccountID: "huge", Date: day(2), Amount: usd(1), Desc: "More"})
			}
			if got := page(t, accounts.New(f.Kernel), accounts.View{}).Opening; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// The answer about one member speaks of the household as soon as shared money is in a figure that it names.
func TestTheAnswerKnowsWhetherItsFiguresAreShared(t *testing.T) {
	hers := func(a domain.Account) domain.Account {
		a.OwnerID, a.Scope = "ana", domain.ScopeIndividual
		return a
	}
	wallet, fund := asset("wallet", "Wallet", domain.TypeCash), asset("fund", "Fund", domain.TypeInvestment)
	card := debt("card", "Card", domain.TypeCreditCard, domain.LiabilityPositiveOwed)
	red := hers(in("USD", asset("red", "Red", domain.TypeChecking), -30_00))
	for _, tt := range []struct {
		name     string
		accounts []domain.Account
		want     accounts.Case
		shared   bool
	}{
		{"her cash", []domain.Account{hers(wallet), fund}, accounts.CashOnly, false},
		{"shared cash", []domain.Account{wallet}, accounts.CashOnly, true},
		{"her cash and a shared card", []domain.Account{hers(wallet), card}, accounts.CashAndCards, true},
		{"her fund", []domain.Account{hers(fund)}, accounts.OnlyOwned, false},
		{"a shared fund", []domain.Account{fund}, accounts.OnlyOwned, true},
		{"her debt", []domain.Account{hers(card)}, accounts.OnlyOwed, false},
		{"a shared debt", []domain.Account{card}, accounts.OnlyOwed, true},
		{"overdrawn, and the cash elsewhere is hers", []domain.Account{red, hers(wallet), card}, accounts.OneOverdrawn, false},
		{"overdrawn, and the cash elsewhere is shared", []domain.Account{red, wallet}, accounts.OneOverdrawn, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := kerneltest.New(t)
			kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"})
			kerneltest.Seed(t, f, kernel.Accounts, tt.accounts...)
			api := accounts.New(f.Kernel)
			if got := page(t, api, accounts.View{MemberID: "ana"}).Opening; got.Case != tt.want || got.IncludesShared != tt.shared {
				t.Errorf("case %q, shared %t, want %q, %t", got.Case, got.IncludesShared, tt.want, tt.shared)
			}
			if page(t, api, accounts.View{}).Opening.IncludesShared {
				t.Error("the answer about everybody speaks of the household too")
			}
		})
	}
}

func whole(minor int64) kernel.Total { return kernel.Total{Amount: usd(minor)} }

func without(currency string) kernel.Total {
	return kernel.Total{Amount: usd(0), Missing: []string{currency}}
}

func TestConcernsComeWorstFirst(t *testing.T) {
	f, api := wealthy(t)
	full := in("USD", debt("full", "Full", domain.TypeCreditCard, domain.LiabilityPositiveOwed), 620_00)
	full.CreditLimit = usd(500_00)
	kerneltest.Seed(t, f, kernel.Accounts, full,
		in("USD", asset("less", "Less", domain.TypeChecking), -1_00),
		in("USD", asset("most", "Most", domain.TypeCash), -30_00))
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(500_00), CurrentAmount: usd(150_00),
		Allocations: []domain.GoalAllocation{{AccountID: "savings", Amount: usd(150_00)}}})
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-90_00), Cadence: domain.CadenceMonthly, NextDue: day(27), AccountID: "checking"})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "planned", AccountID: "checking", Date: day(27), Amount: usd(-10_00), Desc: "Gift"})
	if _, err := api.KeepStatement(t.Context(), "spare", statement(1_00, 4)); err != nil {
		t.Fatal(err)
	}
	got := page(t, api, accounts.View{})
	want := []accounts.Concern{
		{Kind: accounts.Overdrawn, AccountID: "most", Account: "Most", Amount: usd(30_00)},
		{Kind: accounts.Overdrawn, AccountID: "less", Account: "Less", Amount: usd(1_00)},
		{Kind: accounts.OverLimit, AccountID: "full", Account: "Full", Amount: usd(120_00), Limit: usd(500_00)},
	}
	if !reflect.DeepEqual(got.Concerns, want) {
		t.Errorf("got  %+v\nwant %+v", got.Concerns, want)
	}
	if got.Opening.Account != "Most" {
		t.Errorf("the answer is about %q", got.Opening.Account)
	}
	for id, want := range map[string]accounts.Concern{
		"checking": {Kind: accounts.WillRunShort, AccountID: "checking", Account: "Checking", Amount: usd(14_00), Day: day(27), Cause: "Rent"},
		"isk":      {Kind: accounts.NoRate, Count: 1, Missing: []string{"ISK"}},
		"savings":  {Kind: accounts.Overbooked, AccountID: "savings", Account: "savings", Amount: usd(150_00), Balance: usd(100_00)},
		"spare":    {Kind: accounts.Unfinished, AccountID: "spare", Account: "Spare", Day: day(4)},
	} {
		one := details(t, api, id, 1)
		if len(one.Concerns) == 0 || !reflect.DeepEqual(one.Concerns[0], want) {
			t.Errorf("%s: got %+v\nwant %+v", id, one.Concerns, want)
		}
	}
	checking := details(t, api, "checking", 1)
	if len(checking.Concerns) != 1 {
		t.Errorf("an account that runs short has something else to say: %+v", checking.Concerns)
	}
	if checking.Worst != accounts.WillRunShort || details(t, api, "savings", 1).Worst != "" {
		t.Error("a row mentions only what puts its balance in question")
	}
}

// Whoever may not edit is told what everybody has to know. What is only work for others does not take its place, not even
// before the list is cut to three.
func TestViewersAreToldNoWork(t *testing.T) {
	f, api := wealthy(t)
	kerneltest.Seed(t, f, kernel.Accounts, in("USD", asset("red", "Red", domain.TypeCash), -30_00))
	over := in("USD", debt("over", "Over", domain.TypeCreditCard, domain.LiabilityPositiveOwed), 620_00)
	over.CreditLimit = usd(500_00)
	kerneltest.Seed(t, f, kernel.Accounts, over)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(500_00), CurrentAmount: usd(150_00),
		Allocations: []domain.GoalAllocation{{AccountID: "savings", Amount: usd(150_00)}}})
	if _, err := api.KeepStatement(t.Context(), "savings", statement(1_00, 4)); err != nil {
		t.Fatal(err)
	}
	kinds := func(all []accounts.Concern) (out []accounts.ConcernKind) {
		for _, c := range all {
			out = append(out, c.Kind)
		}
		return out
	}
	is := func(what string, got []accounts.Concern, want ...accounts.ConcernKind) {
		t.Helper()
		if !slices.Equal(kinds(got), want) {
			t.Errorf("%s: %v, want %v", what, kinds(got), want)
		}
	}
	is("an editor", page(t, api, accounts.View{}).Concerns, accounts.Overdrawn, accounts.OverLimit, accounts.NoRate)
	is("savings, for an editor", details(t, api, "savings", 1).Concerns, accounts.Overbooked, accounts.Unfinished)
	f.Identity.Become(domain.RoleViewer)
	is("a viewer", page(t, api, accounts.View{}).Concerns, accounts.Overdrawn, accounts.OverLimit, accounts.Overbooked)
	is("savings, for a viewer", details(t, api, "savings", 1).Concerns, accounts.Overbooked)
	is("an account without a rate, for a viewer", details(t, api, "isk", 1).Concerns)
}

// Of two accounts that hold less than goals have set aside there, the one that lacks the most is first, and not the one
// with the most set aside.
func TestTheAccountThatLacksTheMostForGoalsIsFirst(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, in("USD", asset("big", "Big", domain.TypeSavings), 890_00), in("USD", asset("small", "Small", domain.TypeSavings), 100_00))
	f.Broken("more is set aside than there is", integrity.CheckReserved)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(2000_00), CurrentAmount: usd(1400_00),
		Allocations: []domain.GoalAllocation{{AccountID: "big", Amount: usd(900_00)}, {AccountID: "small", Amount: usd(500_00)}}})
	var over []string
	for _, c := range page(t, accounts.New(f.Kernel), accounts.View{}).Concerns {
		if c.Kind == accounts.Overbooked {
			over = append(over, c.AccountID)
		}
	}
	if want := []string{"small", "big"}; !slices.Equal(over, want) {
		t.Errorf("got %q, want %q", over, want)
	}
}

func TestHowThePageIsShownBelongsToEverybody(t *testing.T) {
	f, api := organised(t)
	f.Identity.Become(domain.RoleViewer)
	before := f.Store.Dump()
	if _, err := api.SetGrouping(t.Context(), accounts.ByBank); err != nil {
		t.Fatal(err)
	}
	got := page(t, api, accounts.View{})
	if got.By != accounts.ByBank || got.CanEdit || got.CanTransfer {
		t.Errorf("page = %+v", got)
	}
	_, err := api.SetGrouping(t.Context(), "colour")
	wantProblems(t, err, accounts.ProblemUnusable)
	for _, folded := range []bool{true, false} {
		if _, err := api.SetFolded(t.Context(), "daily", folded); err != nil {
			t.Fatal(err)
		}
		if got := page(t, api, accounts.View{By: accounts.ByGroup}); got.Sides[0].Groups[0].Folded != folded {
			t.Errorf("folded is not %v", folded)
		}
	}
	if _, err := api.SetGrouping(t.Context(), accounts.ByGroup); err != nil {
		t.Fatal(err)
	}
	f.Identity.Become(domain.RoleOwner)
	for _, id := range []string{"daily", "rest"} {
		if _, err := api.RemoveGroup(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	if got := page(t, api, accounts.View{}); got.By != accounts.ByKind {
		t.Errorf("without groups the page is by %q", got.By)
	}
	if reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("nothing was kept")
	}
}

func TestChecksGoBankByBank(t *testing.T) {
	f, api := wealthy(t)
	if _, err := api.ConfirmBalances(t.Context(), "savings", "visa"); err != nil {
		t.Fatal(err)
	}
	got, err := api.Checks(t.Context())
	if err != nil || len(got.Banks) != 2 || got.Banks[0].Name != "Bank" || !got.CanEdit {
		t.Fatalf("%+v, %v", got, err)
	}
	rows := map[string]accounts.Check{}
	for i, row := range got.Banks[1].Rows {
		rows[row.AccountID] = row
		if last := len(got.Banks[1].Rows) - 2; (i >= last) != row.CheckedToday {
			t.Errorf("%s is number %d", row.AccountID, i)
		}
	}
	want := map[string]accounts.Check{
		"card": {AccountID: "card", Name: "Card", Old: true, Debt: true, Shown: usd(-100_00), Amount: usd(100_00)},
		"visa": {AccountID: "visa", Name: "Visa", Checked: day(18), CheckedToday: true, Debt: true, Shown: usd(25_00), Amount: usd(25_00)},
		"fund": {AccountID: "fund", Name: "Fund", Old: true, Valued: true, Shown: usd(5_000_00), Amount: usd(5_000_00)},
	}
	for id, row := range want {
		if rows[id] != row {
			t.Errorf("got  %+v\nwant %+v", rows[id], row)
		}
	}
	if _, ok := rows["power"]; ok {
		t.Error("a utility bill has no balance to confirm")
	}
	// What the form sends back is what is owed, without a sign.
	card := rows["card"]
	if _, err := api.SetBalance(t.Context(), "card", accounts.BalanceUpdate{EntryID: "now", Target: usd(70_00), Owed: card.Side() == accounts.StillOwed, Shown: &card.Shown}); err != nil {
		t.Fatal(err)
	}
	if now, err := api.Balance(t.Context(), "card"); err != nil || now.Now != usd(-70_00) {
		t.Errorf("the card is at %v, %v", now.Now, err)
	}
	f.Unreadable("the list of paid bills is damaged at the end")
	f.Store.Write(t, "appkv", "cashflux:occurrences:paid", "{")
	// The form opens as if nothing was marked, and the app names the list on every page. Only saving stops.
	if _, err := api.TransferForm(t.Context(), "", "card"); err != nil {
		t.Errorf("an unreadable list of paid bills closes the form: %v", err)
	}
}

func TestTransferFormOffersTheOpenBill(t *testing.T) {
	f, api := wealthy(t)
	card := debt("card", "Card", domain.TypeCreditCard, domain.LiabilityPositiveOwed)
	card.DueDayOfMonth, card.MinPayment = 28, usd(25_00)
	house := asset("house", "House", domain.TypeProperty)
	kerneltest.Seed(t, f, kernel.Accounts, card, house)
	form := func(from, to string) accounts.TransferForm {
		t.Helper()
		got, err := api.TransferForm(t.Context(), from, to)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := form("checking", "card")
	if want := (accounts.TransferBill{BillDue: accounts.BillDue{ID: "card", Day: day(28)}, Amount: usd(25_00), InDebt: usd(25_00), From: day(6)}); got.Bill == nil || *got.Bill != want {
		t.Fatalf("the bill is %+v", got.Bill)
	}
	if first := got.Accounts[0]; len(got.Accounts) != 11 || first.AccountID != "euro" || first.Kind != accountkind.Cash || !got.Rated || !got.CanEdit {
		t.Errorf("%d accounts, first %+v", len(got.Accounts), first)
	}
	pay := payCard()
	pay.Bill, pay.Amount = &got.Bill.BillDue, got.Bill.Amount
	if _, err := api.Transfer(t.Context(), pay); err != nil {
		t.Fatal(err)
	}
	if again := form("checking", "card"); again.Bill != nil {
		t.Errorf("a paid bill is offered again: %+v", again.Bill)
	}
	// The item that a household keeps for a debt stands for its minimum payment, and what it cancelled
	// does not.
	loan := in("USD", debt("loan", "Loan", domain.TypeLoan, domain.LiabilityNegativeOwed), -5_000_00) // one that owes nothing has no bill
	loan.DueDayOfMonth, loan.MinPayment = 21, usd(50_00)
	kerneltest.Seed(t, f, kernel.Accounts, loan)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "old", Label: "Old", Amount: usd(-50_00), Cadence: domain.CadenceMonthly, NextDue: day(21), AccountID: "checking"},
		domain.Recurring{ID: "rate", Label: "Rate", Amount: usd(-50_00), Cadence: domain.CadenceMonthly, NextDue: day(21), AccountID: "checking"})
	kerneltest.Seed(t, f, kernel.Cancellations, domain.SubscriptionCancellation{ID: "gone", SubName: "Old", CancelledOn: day(2)})
	got = form("checking", "loan")
	if want := (accounts.TransferBill{BillDue: accounts.BillDue{ID: "recurring:rate", Day: day(21)}, Amount: usd(50_00), InDebt: usd(50_00), From: day(-1)}); got.Bill == nil || *got.Bill != want {
		t.Fatalf("the bill of the loan is %+v", got.Bill)
	}
	pay.ID, pay.Bill, pay.Amount, pay.ToAccountID = "pay-loan", &got.Bill.BillDue, got.Bill.Amount, "loan"
	if _, err := api.Transfer(t.Context(), pay); err != nil {
		t.Fatal(err)
	}
	if again := form("checking", "loan"); again.Bill != nil {
		t.Errorf("a paid item is offered again: %+v", again.Bill)
	}
	if !form("checking", "euro").Rated || form("checking", "isk").Rated || !form("", "").Rated {
		t.Error("the form does not know which amounts it can convert")
	}
}

func details(t *testing.T, api accounts.API, id string, months int) accounts.Details {
	t.Helper()
	got, err := api.Details(t.Context(), id, months)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestDetailsOfACashAccount(t *testing.T) {
	f, api := sweeping(t)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "pay", Label: "Salary", Amount: usd(200_00), Cadence: domain.CadenceMonthly, NextDue: day(30), AccountID: "checking"},
		domain.Recurring{ID: "gym", Label: "Gym", Amount: usd(-20_00), Cadence: domain.CadenceMonthly, NextDue: day(25), AccountID: "checking"})
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "owner", Name: "Olu", Prefs: domain.MemberPrefs{DefaultAccountID: "checking"}})
	for _, run := range []func() error{
		func() error { _, err := api.SetHouseholdDefault(t.Context(), "checking"); return err },
		func() error { _, err := api.SetCleared(t.Context(), "checking", true, "coffee", "out"); return err },
		func() error {
			_, err := api.FinishReconciliation(t.Context(), "checking", accounts.Finish{Statement: statement(86_00, 10)})
			return err
		},
	} {
		if err := run(); err != nil {
			t.Fatal(err)
		}
	}
	got := details(t, api, "checking", 0)
	// The first transaction was on the third.
	if len(got.Past) != 16 || got.Past[0] != (accounts.DayBalance{Day: day(3), Amount: usd(96_00)}) || got.Past[15] != (accounts.DayBalance{Day: day(18), Amount: usd(86_00)}) {
		t.Errorf("past %+v", got.Past)
	}
	if len(got.Ahead) != 90 || !got.Ahead[0].Day.Equal(day(19)) || got.Ahead[6].Amount != usd(66_00) {
		t.Errorf("ahead %+v", got.Ahead)
	}
	if want := (accounts.LowPoint{DayBalance: accounts.DayBalance{Day: day(25), Amount: usd(66_00)}, Cause: "Gym"}); got.Low == nil || *got.Low != want {
		t.Errorf("lowest %+v", got.Low)
	}
	if len(got.Soon) != 3 || got.Soon[0] != (accounts.Coming{Name: "Gym", Day: day(25), Amount: usd(-20_00)}) || got.Soon[1].Name != "Salary" {
		t.Errorf("soon %+v", got.Soon)
	}
	if want := []accounts.Aside{{GoalID: "trip", Name: "Trip", Amount: usd(6_00)}, {Amount: usd(1_00)}}; !reflect.DeepEqual(got.Aside, want) {
		t.Errorf("set aside %+v", got.Aside)
	}
	if got.In != usd(0) || got.Out != usd(4_00) || got.Brought != usd(0) || got.Took != usd(10_00) || got.LeftOut != 0 || got.Change != nil || got.LimitUsed != nil || got.Debt {
		t.Errorf("month: in %v, out %v, by transfers %v and %v, left out %d, change %v", got.In, got.Out, got.Brought, got.Took, got.LeftOut, got.Change)
	}
	if !got.Matched.Equal(day(10)) || !got.CanMatch || !got.CanTransfer || !got.Everyones || got.Form.Stamp == "" {
		t.Errorf("details = %+v", got)
	}
	if spare := details(t, api, "spare", 3); len(spare.Past) != 1 || spare.Ahead != nil || spare.Everyones {
		t.Errorf("an account where nothing happens: %+v", spare)
	}
}

func TestDetailsOfDebtsAndThings(t *testing.T) {
	f, api := wealthy(t)
	card := debt("card", "Card", domain.TypeCreditCard, domain.LiabilityPositiveOwed)
	card.CreditLimit = usd(400_00)
	kerneltest.Seed(t, f, kernel.Accounts, card)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "charge", AccountID: "card", Date: day(5), Amount: usd(40_00), Desc: "Shoes"},
		domain.Transaction{ID: "back", AccountID: "card", Date: day(6), Amount: usd(-10_00), Desc: "Refund"},
		domain.Transaction{ID: "gain", AccountID: "fund", Date: day(7), Amount: usd(64_00), Desc: "Gain"})
	got := details(t, api, "card", 1)
	if *got.Amount != usd(130_00) || !got.Debt || got.LimitUsed == nil || *got.LimitUsed != 33 || got.Ahead != nil {
		t.Errorf("card = %+v", got)
	}
	if got.In != usd(10_00) || got.Out != usd(40_00) || len(got.Past) != 14 || got.Past[13].Amount != usd(130_00) || got.Past[0] != (accounts.DayBalance{Day: day(5), Amount: usd(140_00)}) {
		t.Errorf("a charge is money out: in %v, out %v, past %+v", got.In, got.Out, got.Past)
	}
	if fund := details(t, api, "fund", 1); fund.Change != nil {
		t.Errorf("nobody knows what the fund was worth before the seventh: %v", fund.Change)
	}
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "bought", AccountID: "fund", Date: day(-9), Amount: usd(1_00), Desc: "Bought"})
	fund := details(t, api, "fund", 1)
	if fund.Change == nil || *fund.Change != usd(64_00) {
		t.Errorf("the fund gained %v", fund.Change)
	}
	if held := details(t, api, "held", 1); len(held.Documents) != 1 || held.Documents[0].Name != "Title" || held.Bank != "Bank" {
		t.Errorf("held = %+v", held)
	}
	if old := details(t, api, "old", 1); !old.Archived || old.CanMatch || old.CanTransfer || old.Concerns != nil {
		t.Errorf("archived = %+v", old)
	}
	if _, err := api.Details(t.Context(), "gone", 1); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a missing account: %v", err)
	}
}

func TestOtherDebtShowsMonthlyFlowAndCanMatchStatements(t *testing.T) {
	f, api := household(t)
	otherDebt := debt("other-debt", "Private Debt", domain.TypeOther, domain.LiabilityNegativeOwed)
	otherDebt.OpeningBalance = usd(0)
	kerneltest.Seed(t, f, kernel.Accounts, otherDebt)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "old", AccountID: "other-debt", Date: day(-20), Amount: usd(-100_00), Desc: "Prior"},
		domain.Transaction{ID: "buy", AccountID: "other-debt", Date: day(5), Amount: usd(-300_00), Desc: "Charge"},
		domain.Transaction{ID: "pay-out", AccountID: "checking", Date: day(10), Amount: usd(-300_00), TransferAccountID: "other-debt", Desc: "Payment"},
		domain.Transaction{ID: "pay", AccountID: "other-debt", Date: day(10), Amount: usd(300_00), TransferAccountID: "checking", Desc: "Payment"})

	got := details(t, api, "other-debt", 1)
	if !got.Debt {
		t.Fatalf("other-debt Debt = false, want true")
	}
	if !got.CanMatch {
		t.Errorf("other-debt CanMatch = false, want true")
	}
	if got.Change != nil {
		t.Errorf("other-debt Change = %v, want nil (debts report cash flow, not asset valuation change)", got.Change)
	}
	if got.Out != usd(300_00) || got.Brought != usd(300_00) {
		t.Errorf("other-debt flow: out=%v brought=%v, want $300 and $300", got.Out, got.Brought)
	}
}

func TestAnUnfinishedMatchRemembersWhatItDid(t *testing.T) {
	f, api := household(t)
	ctx, s := t.Context(), statement(90_00, 5)
	clean := f.Store.Dump()
	if _, err := api.KeepStatement(ctx, "checking", s); err != nil {
		t.Fatal(err)
	}
	kept := f.Store.Dump()
	if _, err := api.SetCleared(ctx, "checking", true, "coffee", "out"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.AdjustToStatement(ctx, "checking", accounts.Adjustment{EntryID: "rest", Statement: s, Difference: usd(4_00)}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetCleared(ctx, "checking", false, "out"); err != nil {
		t.Fatal(err)
	}
	// Changing the statement keeps what was done.
	if _, err := api.KeepStatement(ctx, "checking", statement(91_00, 5)); err != nil {
		t.Fatal(err)
	}
	got, err := api.Reconciliation(ctx, "checking", nil)
	if err != nil || !got.Resumed || *got.Statement.Balance != usd(91_00) {
		t.Fatalf("%+v, %v", got, err)
	}
	if len(got.Ticked) != 1 || got.Ticked[0].ID != "coffee" || !reflect.DeepEqual(got.BookedIDs, []string{"reconcile-adjust-rest"}) {
		t.Fatalf("ticked %+v, booked %v", got.Ticked, got.BookedIDs)
	}
	if _, err := api.CancelReconciliation(ctx, "checking", []string{"coffee"}, got.BookedIDs); err != nil {
		t.Fatal(err)
	}
	if _, err := api.KeepStatement(ctx, "checking", s); err != nil {
		t.Fatal(err)
	}
	if now := f.Store.Dump(); !reflect.DeepEqual(now, kept) {
		t.Errorf("starting over left something behind: %v\nwant %v\nbefore %v", now, kept, clean)
	}
}

func TestAmountsOwedNeedNoSign(t *testing.T) {
	f, api := household(t)
	owed := func(minor int64) *accounts.Start { return &accounts.Start{Amount: usd(minor), Owed: true} }
	for i, tt := range []struct {
		kind   domain.AccountType
		start  *accounts.Start
		stored int64
		stated int64
	}{
		{domain.TypeCreditCard, owed(75_00), -75_00, -75_00},
		{domain.TypeCreditCard, &accounts.Start{Amount: usd(75_00)}, 75_00, 75_00},
		{domain.TypeChecking, owed(5_00), -5_00, -5_00},
		{domain.TypeChecking, &accounts.Start{Amount: usd(5_00)}, 5_00, 5_00},
	} {
		draft := wallet()
		draft.ID, draft.Name = "a"+strconv.Itoa(i), "A"+strconv.Itoa(i)
		draft.Type, draft.Start = tt.kind, tt.start
		if _, err := api.Add(t.Context(), draft); err != nil {
			t.Fatal(err)
		}
		if got := record(t, f, kernel.Accounts, draft.ID).OpeningBalance; got != usd(tt.stored) {
			t.Errorf("%d: stored %v", i, got)
		}
		if now, err := api.Balance(t.Context(), draft.ID); err != nil || now.Now != usd(tt.stated) {
			t.Errorf("%d: reads %v, %v", i, now.Now, err)
		}
		form, err := api.Form(t.Context(), draft.ID)
		if err != nil || form.Opened != *tt.start {
			t.Errorf("%d: the form starts with %+v, %v", i, form.Opened, err)
		}
		changed := form.Edit
		changed.Start = &accounts.Start{Amount: usd(9_00), Owed: tt.start.Owed}
		if _, err := api.Edit(t.Context(), changed); err != nil {
			t.Fatal(err)
		}
		if form, err := api.Form(t.Context(), draft.ID); err != nil || form.Opened != *changed.Start {
			t.Errorf("%d: changed to %+v, %v", i, form.Opened, err)
		}
	}
	draft := wallet()
	draft.Start = &accounts.Start{Amount: money.New(1, "EUR")}
	_, err := api.Add(t.Context(), draft)
	wantProblems(t, err, accounts.ProblemUnusable)

	bank := accounts.Statement{Balance: &money.Money{Amount: 60_00, Currency: "USD"}, Owed: true, Day: day(5)}
	got := against(t, api, "card", bank)
	if *got.Statement.Balance != usd(-60_00) || got.Statement.Owed || got.Difference != usd(40_00) || bank.Balance.Amount != 60_00 {
		t.Errorf("statement %+v, difference %v", got.Statement, got.Difference)
	}
}

// An account whose entries are too large to add up has no balance. It stands after those that have one, whatever its name.
func TestAnAccountThatCannotBeAddedUpComesLast(t *testing.T) {
	f, api := household(t)
	f.Broken("amounts that are too large to add up", integrity.CheckBalance)
	kerneltest.Seed(t, f, kernel.Accounts, in("USD", asset("vast", "A vast one", domain.TypeChecking), math.MaxInt64))
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "more", AccountID: "vast", Date: day(4), Amount: usd(5_00), Desc: "More"})
	got := page(t, api, accounts.View{By: accounts.ByKind})
	wantOutline(t, got, "own:cash: savings spare checking vast", "owe:cards: card")
	if row := got.Sides[0].Groups[0].Rows[3]; row.Amount != nil {
		t.Errorf("set-up: it can be added up: %+v", row)
	}
}

// Looking an account up is offered from the tenth on.
func TestSearchIsOfferedToAHouseholdWithTenAccounts(t *testing.T) {
	f, api := household(t) // four in use
	for i := range 6 {
		if page(t, api, accounts.View{}).CanSearch {
			t.Errorf("offered with %d accounts", 4+i)
		}
		kerneltest.Seed(t, f, kernel.Accounts, asset(fmt.Sprint("more", i), fmt.Sprint("More ", i), domain.TypeSavings))
	}
	if !page(t, api, accounts.View{}).CanSearch {
		t.Error("not offered with ten accounts")
	}
}

// A bank at which nothing can be confirmed has no heading in the list of balances to confirm.
func TestABankWithoutBalancesToConfirmIsLeftOut(t *testing.T) {
	f, api := household(t)
	power := debt("power", "Power", domain.TypeUtilities, domain.LiabilityPositiveOwed)
	power.Institution = "City works"
	kerneltest.Seed(t, f, kernel.Accounts, power)
	got, err := api.Checks(t.Context())
	if err != nil || len(got.Banks) != 1 || got.Banks[0].Name != "" {
		t.Errorf("the banks are %+v, %v", got.Banks, err)
	}
}

// A bill in another currency is shown as what it takes out of this account.
func TestWhatComesSoonIsInTheCurrencyOfTheAccount(t *testing.T) {
	f, api := household(t)
	setRates(t, f, map[string]float64{"EUR": 1.5})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "abroad", Label: "Abroad", Amount: money.New(-20_00, "EUR"),
		Cadence: domain.CadenceYearly, NextDue: day(25), AccountID: "checking"})
	if got := details(t, api, "checking", 1).Soon; len(got) != 1 || got[0].Amount != usd(-30_00) {
		t.Errorf("soon %+v", got)
	}
}

// What a thing gained this month is said about what is valued, and not about money in the bank.
func TestOnlyWhatIsValuedGains(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, asset("house", "House", domain.TypeProperty))
	for _, id := range []string{"house", "spare"} {
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: id + " before", AccountID: id, Date: day(-9), Amount: usd(1_00), Desc: "Before"},
			domain.Transaction{ID: id + " now", AccountID: id, Date: day(7), Amount: usd(64_00), Desc: "Now"})
	}
	if house, spare := details(t, api, "house", 1).Change, details(t, api, "spare", 1).Change; house == nil || *house != usd(64_00) || spare != nil {
		t.Errorf("the house gained %v and the account %v", house, spare)
	}
}

// The currency of the household is offered first, each one once, and never an empty line.
func TestTheChoiceOfCurrencies(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, in("ISK", asset("isk", "Iceland", domain.TypeSavings), 84_000))
	setRates(t, f, map[string]float64{"EUR": 1.5})
	form, err := api.Form(t.Context(), "isk")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, code := range form.Currencies {
		seen[code]++
	}
	if form.Currencies[0] != "USD" || seen["USD"] != 1 || seen["ISK"] != 1 || seen["EUR"] != 1 || seen[""] != 0 {
		t.Errorf("offered are %q", form.Currencies)
	}
}

// An account that an older version saved without a currency is one in the currency of the household.
func TestAnAccountWithoutACurrencyHasTheOneOfTheHousehold(t *testing.T) {
	f, api := household(t)
	f.Broken("an amount without a currency is not counted", integrity.CheckBalance)
	kerneltest.Seed(t, f, kernel.Accounts, in("", asset("bare", "Bare", domain.TypeChecking), 5_00))
	form, err := api.Form(t.Context(), "bare")
	if err != nil || form.Currency != "USD" || details(t, api, "bare", 1).Form.Currency != "USD" {
		t.Errorf("the form has %q, %v", form.Currency, err)
	}
}

// An account that nobody has confirmed gets the day on which its starting balance was typed.
func TestTheHistoryDatesAStartingBalance(t *testing.T) {
	for _, confirmed := range []time.Time{{}, day(2)} {
		f, api := household(t)
		spare := asset("spare", "Spare", domain.TypeChecking)
		spare.BalanceAsOf = confirmed
		kerneltest.Seed(t, f, kernel.Accounts, spare)
		changed := edit(t, api, "spare")
		changed.Start = &accounts.Start{Amount: usd(500_00)}
		if _, err := api.Edit(t.Context(), changed); err != nil {
			t.Fatal(err)
		}
		points := kerneltest.All(t, f, kernel.BalanceSnapshots)
		want := confirmed
		if want.IsZero() {
			want = f.Now()
		}
		if len(points) != 1 || !points[0].AsOf.Equal(want) {
			t.Errorf("confirmed %v: the points are %+v", confirmed, points)
		}
	}
}

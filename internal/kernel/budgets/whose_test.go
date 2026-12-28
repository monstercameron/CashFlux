// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// couple is a household of Ana and Ben, each with an account of their own and one together. Ben alone has a budget
// for fun, where both pay something every month. Travel is of both.
func couple(t *testing.T) (*kerneltest.Fixture, budgets.API) {
	t.Helper()
	own := func(id, owner string) domain.Account {
		return domain.Account{ID: id, Name: id, Currency: "USD", OwnerID: owner, Scope: domain.ScopeIndividual, Class: domain.ClassAsset, Type: domain.TypeChecking}
	}
	joint := own("joint", domain.GroupOwnerID)
	joint.Scope = domain.ScopeShared
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, f, kernel.Accounts, own("anas", "ana"), own("bens", "ben"), joint)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense}, domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense},
		domain.Category{ID: "medical", Name: "Medical", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "bens-fun", Name: "Ben Fun", CategoryID: "fun", OwnerID: "ben", Scope: domain.ScopeIndividual, Period: domain.PeriodMonthly, Limit: usd(9700)},
		domain.Budget{ID: "travel", Name: "Travel", CategoryID: "travel", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(16100)})
	bill := func(id, from, category string, cents int64, day int) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, AccountID: from, CategoryID: category, Amount: usd(-cents), Cadence: domain.CadenceMonthly, NextDue: date(time.March, day)}
	}
	kerneltest.Seed(t, f, kernel.Recurring, bill("gym", "bens", "fun", 3719, 23), bill("streamly", "anas", "fun", 1799, 24), bill("locker", "bens", "travel", 5905, 28))
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "cinema", Payee: "Cinema", AccountID: "bens", CategoryID: "fun", Date: date(time.March, 7), Amount: usd(-4595)})
	return f, budgets.New(f.Kernel)
}

func TestABudgetOfOnePersonHoldsNothingBackForTheBillsOfAnother(t *testing.T) {
	_, api := couple(t)
	page, err := api.Page(t.Context(), budgets.View{})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range page.Budgets {
		names := []string{}
		for _, bill := range line.Bills {
			names = append(names, bill.Name)
		}
		want := map[string]struct {
			bill string
			free int64
		}{"bens-fun": {"gym", 9700 - 4595 - 3719}, "travel": {"locker", 16100 - 5905}}[line.ID]
		if len(names) != 1 || names[0] != want.bill || line.Free != usd(want.free) {
			t.Errorf("%s holds back for %v and leaves %v; want %s and %d", line.Name, names, line.Free, want.bill, want.free)
		}
	}
	if len(page.Concerns) != 0 {
		t.Errorf("concerns: %+v", page.Concerns)
	}
	if page.Whole == nil || page.Whole.Bills.Amount != usd(3719+5905) {
		t.Errorf("all budgets together hold back %+v; want the gym and the locker", page.Whole)
	}
	offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{})
	if err != nil || len(offer.Moves) != 0 {
		t.Errorf("%+v, %v; no budget is short", offer, err)
	}
}

func TestTheYearOfABudgetOfOnePersonHasOnlyTheirBills(t *testing.T) {
	f, api := couple(t)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "anas-bike", Name: "Bike", OwnerID: "ana", CategoryID: "fun", TargetAmount: usd(120000), MonthlyContribution: usd(1000)},
		domain.Goal{ID: "bens-bass", Name: "Bass", OwnerID: "ben", CategoryID: "fun", TargetAmount: usd(120000), MonthlyContribution: usd(700)})
	year, err := api.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	const month = 5 // June
	for _, line := range year.Budgets {
		if want := map[string]int64{"bens-fun": 3719 + 700, "travel": 5905}[line.ID]; line.Months[month].Expected != usd(want) {
			t.Errorf("%s expects %v in June, want %d", line.Name, line.Months[month].Expected, want)
		}
	}
	if want := usd(3719 + 700 + 5905); year.Months[month].Expected != want {
		t.Errorf("all budgets expect %v in June, want %v", year.Months[month].Expected, want)
	}
}

// The page of one member says of them what Home and Reports say, and leaves the plan for the income of the household
// to the page of everyone.
func TestThePageOfOneMemberIsAboutTheirMoney(t *testing.T) {
	f, api := couple(t)
	pay := func(id, from, category string, cents int64, who ...string) domain.Transaction {
		return domain.Transaction{ID: id, Payee: id, AccountID: from, CategoryID: category, Date: date(time.March, 5), Amount: usd(cents), MemberIDs: who}
	}
	split := pay("warehouse", "joint", "", -900)
	split.Splits = []domain.CategorySplit{{CategoryID: "medical", MemberID: "ben", Amount: usd(-700)}, {CategoryID: "medical", Amount: usd(-200)}}
	earlier := pay("february", "anas", "salary", 400000)
	earlier.Date = date(time.February, 1)
	kerneltest.Seed(t, f, kernel.Transactions, split, earlier,
		pay("anas-pay", "anas", "salary", 300000), pay("bens-pay", "bens", "salary", 45000), pay("gift", "joint", "salary", 1000), pay("ben-gift", "joint", "salary", 50, "ben"),
		pay("doctor", "anas", "medical", -18741), pay("concert", "anas", "fun", -2000), pay("nobodys", "joint", "medical", -3000))
	for member, want := range map[string]struct {
		in, without int64
		planned     bool
	}{
		"":     {300000 + 45000 + 1000 + 50, 900 + 18741 + 2000 + 3000, true},
		"ana":  {300000, 18741 + 2000, false},
		"ben":  {45050, 700, false},
		"gone": {300000 + 45000 + 1000 + 50, 900 + 18741 + 2000 + 3000, true},
	} {
		page, err := api.Page(t.Context(), budgets.View{MemberID: member})
		if err != nil {
			t.Fatal(err)
		}
		if page.Received.Amount != usd(want.in) || page.Unbudgeted.Amount != usd(want.without) {
			t.Errorf("%q: %v came in and %v is without a budget; want %d and %d", member, page.Received, page.Unbudgeted, want.in, want.without)
		}
		if (page.Unassigned != nil) != want.planned || page.Income.Amount.IsPositive() != want.planned || (page.MemberID == "") != want.planned {
			t.Errorf("%q of %q: income %v, not planned %v", member, page.MemberID, page.Income, page.Unassigned)
		}
		for _, concern := range page.Concerns {
			if member != "" && member != "gone" && (concern.Kind == budgets.PlanTooBig || concern.Kind == budgets.IncomeLate) {
				t.Errorf("%q: %+v is about the income of the household", member, concern)
			}
		}
		next, err := api.Page(t.Context(), budgets.View{From: date(time.April, 1), To: date(time.April, 30), MemberID: member})
		if err != nil {
			t.Fatal(err)
		}
		if plain := next.Opening.Case == budgets.NextPlain; plain == want.planned {
			t.Errorf("%q: the next month opens with %s", member, next.Opening.Case)
		}
	}
}

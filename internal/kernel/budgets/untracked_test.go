// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The sample household in December: Shopping is Marcus's budget and all the shopping was Priya's, a
// part of it out of a goal. The budget stands at nothing and the money is under what no budget counts.
func TestAPersonalBudgetSaysWhoseItIs(t *testing.T) {
	f, api := lived(t)
	mine := domain.Budget{ID: "mine", Name: "Shopping", CategoryID: "gifts", OwnerID: "ben", Scope: domain.ScopeIndividual, Period: domain.PeriodMonthly, Limit: usd(20000)}
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "wraps", Name: "Wraps", ParentID: "gifts", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "baby", Name: "Baby", OwnerID: budgets.Shared, TargetAmount: usd(100000), CurrentAmount: usd(0)})
	kerneltest.Seed(t, f, kernel.Budgets, mine)
	bought := func(id, category, who string, cents int64) domain.Transaction {
		row := spend(id, category, date(time.February, 4), cents)
		row.MemberID = who
		return row
	}
	crib := bought("crib", "gifts", "ana", 42000)
	crib.GoalID = "baby"
	paint := bought("paint", "home", "ana", 700)
	paint.GoalID = "baby"
	kerneltest.Seed(t, f, kernel.Transactions, crib, paint, bought("bag", "wraps", "ana", 185000), bought("tie", "gifts", "ben", 1500))

	for _, member := range []string{"", "ana"} {
		p := page(t, api, monthView(time.February, member))
		rows := map[string]budgets.Untracked{}
		var sum int64
		for _, row := range p.Untracked {
			rows[row.CategoryID] = row
			sum += row.Spent.Amount
		}
		// The part of a split receipt in gifts, 30.00, was bought by nobody in particular, and so was what has no
		// category. The page of one member lists what is the member's.
		all, nobodys := int64(45000), int64(1234)
		if member != "" {
			all, nobodys = 42000, 0
		}
		if gifts := rows["gifts"]; gifts.Spent != usd(all) || gifts.FromGoals != usd(42000) || !reflect.DeepEqual(gifts.PassedOver, []budgets.PassedOver{
			{BudgetID: "mine", Name: "Shopping", Why: budgets.OwnersOnly, OwnerName: "Ben"},
			{BudgetID: "later", Name: "later", Why: budgets.StartsLater, From: date(time.April, 1)},
			{BudgetID: "pot", Name: "pot", Why: budgets.SavesUp},
		}) {
			t.Errorf("member %q: gifts are %+v", member, gifts)
		}
		if wraps := rows["wraps"]; wraps.Spent != usd(185000) || !wraps.FromGoals.IsZero() || len(wraps.PassedOver) != 3 {
			t.Errorf("member %q: wraps are %+v", member, wraps)
		}
		if odd := rows[""]; odd.Spent.Amount != nobodys || odd.PassedOver != nil {
			t.Errorf("member %q: without a category there is %+v", member, odd)
		}
		if _, ok := rows["car"]; ok || sum != p.Unbudgeted.Amount.Amount {
			t.Errorf("member %q: no budget counts %v, listed are %+v", member, p.Unbudgeted.Amount, p.Untracked)
		}
		if home := line(t, p, "home"); home.OnlyOwner || home.FromGoals != usd(700) {
			t.Errorf("home counts only its owner's spending: %v, goals paid %v", home.OnlyOwner, home.FromGoals)
		}
	}
	if own := line(t, page(t, api, monthView(time.February, "")), "mine"); !own.OnlyOwner || own.OwnerName != "Ben" || own.Spent != usd(1500) {
		t.Errorf("Ben's budget is %+v", own)
	}
}

// Spending without an exchange rate is named with the sum it is missing from, by the same rules.
func TestUnratedSpendingBelongsToWhoeverCountsIt(t *testing.T) {
	f, api := lived(t)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "mine", Name: "Shopping", CategoryID: "gifts", OwnerID: "ben", Scope: domain.ScopeIndividual, Period: domain.PeriodMonthly, Limit: usd(20000)})
	for code, categories := range map[string][]string{"JPY": {"gifts"}, "SEK": {"food", "gifts"}, "CHF": {"car"}} {
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: code, Name: code, Currency: code})
		row := spend(code, categories[0], date(time.February, 4), 0)
		row.MemberID, row.AccountID, row.Amount = "ana", code, money.New(-900*int64(len(categories)), code)
		if len(categories) > 1 {
			row.CategoryID = ""
			for _, id := range categories {
				row.Splits = append(row.Splits, domain.CategorySplit{CategoryID: id, Amount: money.New(-900, code)})
			}
		}
		kerneltest.Seed(t, f, kernel.Transactions, row)
	}
	for member, want := range map[string][2][]string{
		"":    {{"CHF", "SEK"}, {"JPY", "SEK"}},
		"ana": {{"SEK"}, {"JPY", "SEK"}}, // The car is Ben's budget, and counts everyone's fuel.
	} {
		p := page(t, api, monthView(time.February, member))
		if got := [2][]string{p.Spent.Missing, p.Unbudgeted.Missing}; !reflect.DeepEqual(got, want) {
			t.Errorf("member %q: missing %v, want %v", member, got, want)
		}
	}
}

// Two people have a budget each and share one. Whoever looks, what one of the three counts is not
// listed as counted by none (#684), and what each budget has spent is the same. The page of one member lists what
// is theirs, and everyone's page all of it.
func TestWhatNoBudgetCountsNobodyElsesBudgetCountsEither(t *testing.T) {
	f, api := lived(t)
	want := map[string]map[string]int64{"": {}, "ana": {}, "ben": {}}
	for _, row := range page(t, api, monthView(time.February, "")).Untracked {
		want[""][row.CategoryID] = row.Spent.Amount // All of it is nobody's in particular.
	}
	personal := func(id, owner string) domain.Budget {
		return domain.Budget{ID: id, Name: id, CategoryID: id, OwnerID: owner, Scope: domain.ScopeIndividual, Period: domain.PeriodMonthly, Limit: usd(20000)}
	}
	shared := personal("pets", budgets.Shared)
	shared.Scope = domain.ScopeShared
	kerneltest.Seed(t, f, kernel.Budgets, personal("yarn", "ana"), personal("games", "ben"), shared)
	cents := int64(100)
	for _, category := range []string{"yarn", "games", "pets"} {
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: category, Name: category, Kind: domain.KindExpense})
		for _, who := range []string{"ana", "ben", ""} {
			row := spend(category+who, category, date(time.February, 4), cents)
			row.MemberID = who
			kerneltest.Seed(t, f, kernel.Transactions, row)
			if category == "yarn" && who != "ana" || category == "games" && who != "ben" {
				want[""][category] += cents
				if who != "" {
					want[who][category] += cents
				}
			}
			cents *= 2
		}
	}
	for _, member := range []string{"", "ana", "ben"} {
		p := page(t, api, monthView(time.February, member))
		got := map[string]int64{}
		for _, row := range p.Untracked {
			got[row.CategoryID] = row.Spent.Amount
		}
		if !reflect.DeepEqual(got, want[member]) {
			t.Errorf("member %q: no budget counts %v, want %v", member, got, want[member])
		}
		// 64, 128 and 256 for the pets.
		if pets := line(t, p, "pets"); pets.Spent != usd(44800) {
			t.Errorf("member %q: the shared budget has %v", member, pets.Spent)
		}
	}
	if p := page(t, api, monthView(time.February, "")); line(t, p, "yarn").Spent != usd(100) || line(t, p, "games").Spent != usd(1600) {
		t.Errorf("their own budgets have %v and %v", line(t, p, "yarn").Spent, line(t, p, "games").Spent)
	}
}

func TestEndedBudgetIsNotPassedOver(t *testing.T) {
	f, api := lived(t)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID: "ended", Name: "Gifts ended", CategoryID: "gifts",
		OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly,
		Limit: usd(20000), EndedOn: date(time.February, 1),
	})
	kerneltest.Seed(t, f, kernel.Transactions, spend("gift1", "gifts", date(time.February, 4), 1500))

	p := page(t, api, monthView(time.February, ""))
	for _, row := range p.Untracked {
		if row.CategoryID == "gifts" {
			for _, passed := range row.PassedOver {
				if passed.BudgetID == "ended" {
					t.Fatalf("ended budget appeared in PassedOver: %+v", row.PassedOver)
				}
			}
			return
		}
	}
	t.Fatalf("gifts missing from Untracked: %+v", p.Untracked)
}

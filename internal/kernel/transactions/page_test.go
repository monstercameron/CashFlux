// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

var allDays = transactions.Time{Kind: transactions.AllDays}

func TestPageOfTheMonth(t *testing.T) {
	f, api := household(t)
	p := page(t, api, transactions.View{})
	same(t, "days", []time.Time{p.Today, p.From, p.To}, []time.Time{day(18), day(1), day(31)})
	same(t, "case", []any{p.Answer.Case, p.Answer.Span, p.Count, p.Left, p.Empty, p.Members, p.CanEdit},
		[]any{transactions.SpentAndIn, transactions.SoFar, 16, 0, false, true, true})
	// 42 + 38 + 41 + (80 - 30) + 100 + 11 for ten euros + 12 + 60, and nothing for the francs.
	same(t, "spent, in, moved, back", amounts(p.Answer.Spent, p.Answer.In, p.Answer.Moved, p.Answer.Back), []int64{354_00, 3060_00, 125_00, 0})
	same(t, "missing", []any{p.Answer.Also, p.Answer.Missing, p.Answer.Spent.Missing}, []any{transactions.AlsoNoRate, []string{"CHF"}, []string{"CHF"}})
	same(t, "rows", rowIDs(p), []string{"concert", "whole-4", "card-back", "mystery", "card-out", "shoes-back", "ski", "cafe", "whole-3",
		"lone", "out", "split", "shoes", "lunch", "whole-2", "pay"})
	same(t, "ids", p.IDs, rowIDs(p))
	same(t, "first group", []any{p.Groups[0].ID, p.Groups[0].Total.Amount}, []any{transactions.GroupLater, usd(0)})
	same(t, "second group", []any{p.Groups[1].ID, p.Groups[1].Total.Amount}, []any{"2026-03-16", usd(-41_00)})

	// The page says what every other page says, and its groups add up to it.
	flow, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (lookback.Flow, error) {
		book, err := kernelread.Lookback(r, p.Today, lookback.Asked{})
		if err != nil {
			return lookback.Flow{}, err
		}
		return book.Flow(lookback.Period{From: p.From, To: p.To})
	})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "the same as elsewhere", []int64{flow.Out.Amount.Amount, flow.In.Amount.Amount}, amounts(p.Answer.Spent, p.Answer.In))
	sum := int64(0)
	for _, g := range p.Groups {
		sum += g.Total.Amount.Amount
	}
	same(t, "the groups", sum, flow.Kept.Amount.Amount)

	short := page(t, api, transactions.View{Limit: 3})
	same(t, "limited", []any{len(rowIDs(short)), short.Left, len(short.IDs)}, []any{3, 13, 16})
}

func TestPageWithoutAnything(t *testing.T) {
	f := kerneltest.New(t)
	p := page(t, transactions.New(f.Kernel), transactions.View{})
	same(t, "empty", []any{p.Empty, p.Answer.Case, p.Count, len(p.Groups), len(p.Concerns)}, []any{true, transactions.NothingListed, 0, 0, 0})
}

func TestMarks(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, append(typedAndFiled(), spent("whole-5", "Whole Foods", "groceries", day(17), 95_00))...)
	want := map[string]transactions.Mark{"concert": transactions.MarkLater, "shoes": transactions.MarkBack, "shoes-back": transactions.MarkBack,
		"lone": transactions.MarkUnpaired, "out": transactions.NoMark, "whole-5": transactions.MarkHigh, "lunch": transactions.MarkLeftOut,
		"twice-1": transactions.MarkTwice, "pay": transactions.NoMark, "split": transactions.NoMark}
	p := page(t, api, transactions.View{})
	for _, g := range p.Groups {
		for _, r := range g.Rows {
			if mark, ok := want[r.ID]; ok && mark != r.Mark {
				t.Errorf("%s: got %q, want %q", r.ID, r.Mark, mark)
			}
			switch r.ID {
			case "whole-5":
				same(t, "times", r.Times, 2)
			case "shoes":
				same(t, "back", *r.Back, usd(30_00))
			case "out":
				same(t, "transfer", []any{r.Payee, r.Account, r.Other, r.Amount, r.Flow}, []any{"", "Checking", "Savings", usd(100_00), transactions.Moved})
			case "split":
				same(t, "split", []any{r.Category, r.Parts, r.Amount}, []any{"", 2, usd(-100_00)})
			case "whole-4":
				same(t, "suggested", []any{r.Waiting, r.Suggested.CategoryID, r.Suggested.Sure, r.Suggested.Count}, []any{true, "groceries", true, 4})
			}
		}
	}
	p = page(t, api, transactions.View{Search: "sam"})
	same(t, "found in the note", []any{p.Groups[0].Rows[0].Mark, p.Groups[0].Rows[0].Matched}, []any{transactions.MarkFound, "birthday present for Sam"})
}

func TestFilters(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "budget", Name: "Food", CategoryID: "food", Scope: domain.ScopeShared,
		OwnerID: domain.GroupOwnerID, Period: domain.PeriodMonthly, Limit: usd(300_00)})
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "trip", Name: "Paris", Start: day(9)})
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.EventLink("trip", "cafe", day(10)), domain.EventLink("trip", "shoes-back", day(10)))
	kerneltest.Seed(t, f, kernel.DebtPayments, domain.DebtPaymentLink{ID: "p", DebtAccountID: "card", TransactionIDs: []string{"card-out"}})
	rows := func(ids ...string) []string { return ids }
	tests := map[string]struct {
		view transactions.View
		rows []string
		c    transactions.Case
	}{
		"account":          {transactions.View{AccountIDs: []string{"savings"}}, rows("in"), transactions.OneAccount},
		"debt":             {transactions.View{AccountIDs: []string{"card"}}, rows("card-back", "card-out"), transactions.OneAccount},
		"bank":             {transactions.View{BankID: "bank", Flow: transactions.In}, rows("shoes-back", "pay"), transactions.FoundIn},
		"kind":             {transactions.View{Kind: domain.TypeCreditCard}, rows("card-back"), transactions.FoundIn},
		"category":         {transactions.View{CategoryIDs: []string{"food"}}, rows("whole-3", "split", "whole-2"), transactions.FoundSpent},
		"no category":      {transactions.View{CategoryIDs: []string{transactions.None}}, rows("whole-4", "card-back", "mystery", "card-out", "shoes-back"), transactions.FoundBoth},
		"one person":       {transactions.View{MemberIDs: []string{"ben"}}, rows("split"), transactions.FoundSpent},
		"nobody":           {transactions.View{MemberIDs: []string{transactions.None}, CategoryIDs: []string{"fun"}}, rows("concert", "ski", "cafe", "shoes", "lunch"), transactions.FoundSpent},
		"tag":              {transactions.View{Tags: []string{"gifts"}}, rows("mystery"), transactions.FoundSpent},
		"shop":             {transactions.View{Shop: "whole foods"}, rows("whole-4", "whole-3", "whole-2"), transactions.FoundSpent},
		"budget":           {transactions.View{BudgetID: "budget"}, rows("whole-3", "split", "whole-2"), transactions.OneBudget},
		"event":            {transactions.View{EventID: "trip"}, rows("shoes-back", "cafe"), transactions.OneEvent},
		"cleared":          {transactions.View{State: transactions.Cleared, Time: allDays}, rows("whole-1"), transactions.FoundSpent},
		"left out":         {transactions.View{State: transactions.LeftOut}, rows("lunch"), transactions.Found},
		"without a side":   {transactions.View{State: transactions.Unpaired}, rows("lone"), transactions.Found},
		"with a file":      {transactions.View{State: transactions.WithReceipt}, nil, transactions.NothingListed},
		"imported":         {transactions.View{Source: domain.TxnSourceImported, Time: allDays}, rows("whole-1"), transactions.FoundSpent},
		"one import":       {transactions.View{ImportID: "doc"}, nil, transactions.NothingListed},
		"moved":            {transactions.View{Flow: transactions.Moved}, rows("lone", "out"), transactions.Found},
		"a written amount": {transactions.View{Search: "$3,000"}, rows("pay"), transactions.FoundIn},
		"bank text":        {transactions.View{Search: "wholefds", Time: allDays}, rows("whole-1"), transactions.FoundSpent},
		"other account":    {transactions.View{Search: "savings"}, rows("lone", "out"), transactions.Found},
		"size":             {transactions.View{Min: size(11_00), Max: size(12_00)}, rows("mystery", "cafe"), transactions.FoundSpent},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			p := page(t, api, test.view)
			same(t, "rows", rowIDs(p), test.rows)
			same(t, "case", p.Answer.Case, test.c)
		})
	}
	elsewhere := page(t, api, transactions.View{Search: "wholefds"})
	same(t, "elsewhere", []int{elsewhere.Count, elsewhere.Elsewhere}, []int{0, 1})
}

func TestAnswers(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "budget", Name: "Food", CategoryID: "food", Scope: domain.ScopeShared,
		OwnerID: domain.GroupOwnerID, Period: domain.PeriodMonthly, Limit: usd(300_00)})
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "trip", Name: "Paris", Start: day(9)})
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.EventLink("trip", "cafe", day(10)), domain.EventLink("trip", "shoes", day(10)))

	budget := page(t, api, transactions.View{BudgetID: "budget"})
	same(t, "budget", budget.Answer.Spent.Amount, usd(140_00)) // 42 + 38 + 60 of the split
	same(t, "budget is about", *budget.About, transactions.About{Kind: transactions.AboutBudget, ID: "budget", Name: "Food"})
	same(t, "budget also", budget.Answer.Also, transactions.AlsoParts)
	event := page(t, api, transactions.View{EventID: "trip"})
	same(t, "event", event.Answer.Spent.Amount, usd(61_00)) // 11 + 80 - 30
	same(t, "event is about", event.About.Name, "Paris")

	checking := page(t, api, transactions.View{AccountIDs: []string{"checking"}, Time: allDays})
	a := checking.Answer
	same(t, "account", []any{*a.Balance, a.Owed, a.Span, a.In.Amount, a.Out.Amount}, []any{usd(3477_00), false, transactions.Always, usd(3030_00), usd(553_00)})
	same(t, "balance on a row", *checking.Groups[1].Rows[0].Balance, *a.Balance)
	same(t, "balances", checking.Balances, true)
	card := page(t, api, transactions.View{AccountIDs: []string{"card"}})
	same(t, "card", []any{*card.Answer.Balance, card.Answer.Owed, card.Answer.Favor}, []any{usd(60_00), false, true})

	parts := page(t, api, transactions.View{CategoryIDs: []string{"groceries"}})
	same(t, "part", []any{parts.Groups[1].Rows[0].Amount, *parts.Groups[1].Rows[0].Of, parts.Groups[1].Rows[0].Mark},
		[]any{usd(-60_00), usd(-100_00), transactions.MarkPart})
	left := page(t, api, transactions.View{CategoryIDs: []string{"fun"}, AccountIDs: []string{"checking"}, MemberIDs: []string{transactions.None}})
	same(t, "left out", []any{left.Answer.Also, left.Answer.AlsoCount, left.Answer.Spent.Amount}, []any{transactions.AlsoLeftOut, 1, usd(50_00)})
	later := page(t, api, transactions.View{Shop: "Concert"})
	same(t, "later", []any{later.Answer.Case, later.Answer.Also, later.Answer.AlsoCount}, []any{transactions.Found, transactions.AlsoLater, 1})
	feb := page(t, api, transactions.View{Time: transactions.Time{Kind: transactions.Month, Months: 1}})
	same(t, "february", []any{feb.Answer.Case, feb.Answer.Span, feb.Answer.Spent.Amount}, []any{transactions.OnlySpent, transactions.OneMonth, usd(40_00)})
	one := page(t, api, transactions.View{Time: transactions.Time{Kind: transactions.Days, From: day(12), To: day(12)}})
	same(t, "one day", []any{one.Answer.Case, one.Answer.Span, one.Answer.In.Amount}, []any{transactions.Uncounted, transactions.Between, usd(0)})
	moved := page(t, api, transactions.View{Time: transactions.Time{Kind: transactions.Days, From: day(7), To: day(8)}})
	same(t, "moved", []any{moved.Answer.Case, moved.Answer.Moved.Amount}, []any{transactions.OnlyMoved, usd(125_00)})
	year := page(t, api, transactions.View{Time: transactions.Time{Kind: transactions.Year}})
	same(t, "year", []time.Time{year.From, year.To}, []time.Time{on(time.January, 1), on(time.December, 31)})
	months := page(t, api, transactions.View{Time: transactions.Time{Kind: transactions.Months, Months: 2}})
	same(t, "months", []time.Time{months.From, months.To}, []time.Time{on(time.February, 1), day(31)})
}

func TestGroups(t *testing.T) {
	_, api := household(t)
	names := func(p transactions.Page) []string {
		var out []string
		for _, g := range p.Groups {
			out = append(out, g.ID)
		}
		return out
	}
	p := page(t, api, transactions.View{By: transactions.ByCategory})
	// 3000 salary, 140 groceries, 101 fun, then what has none, and last what needs none.
	same(t, "categories", names(p), []string{"pay", "groceries", "fun", "none", transactions.GroupTransfers})
	same(t, "a split is in both", []any{p.Groups[1].Count, p.Groups[1].Total.Amount, p.Groups[2].Total.Amount, p.Count}, []any{3, usd(-140_00), usd(-101_00), 16})
	same(t, "shops", names(page(t, api, transactions.View{By: transactions.ByShop}))[:3], []string{"employer", "whole foods", "costco"})
	same(t, "accounts", names(page(t, api, transactions.View{By: transactions.ByAccount})), []string{"checking", "card", "euro", "swiss"})
	sized := page(t, api, transactions.View{By: transactions.ByAmount})
	same(t, "amounts", []any{names(sized), rowIDs(sized)[:3], rowIDs(sized)[15]}, []any{[]string{"all"}, []string{"pay", "out", "split"}, "ski"})
}

// What needs no category is not among what lacks one, so that the group and the filter agree.
func TestTransfersAndCorrectionsStandApart(t *testing.T) {
	f, api := household(t)
	fix := spent("fix", "", "", day(3), 7_00)
	fix.BalanceCheckpointAt = day(3)
	kerneltest.Seed(t, f, kernel.Transactions, fix)
	missing := rowIDs(page(t, api, transactions.View{CategoryIDs: []string{transactions.None}}))
	for _, by := range []transactions.By{transactions.ByCategory, transactions.ByShop} {
		groups := map[string][]string{}
		for _, g := range page(t, api, transactions.View{By: by}).Groups {
			for _, row := range g.Rows {
				groups[g.ID] = append(groups[g.ID], row.ID)
			}
		}
		same(t, string(by)+": transfers", groups[transactions.GroupTransfers], []string{"lone", "out"})
		same(t, string(by)+": corrections hidden by default", groups[transactions.GroupCorrections], []string(nil))
		if by == transactions.ByCategory {
			same(t, "without a category", groups[transactions.None], missing)
		}
		corrGroups := map[string][]string{}
		for _, g := range page(t, api, transactions.View{By: by, Flow: transactions.Correction}).Groups {
			for _, row := range g.Rows {
				corrGroups[g.ID] = append(corrGroups[g.ID], row.ID)
			}
		}
		same(t, string(by)+": corrections when filtered", corrGroups[transactions.GroupCorrections], []string{"fix"})
	}
}

// Days that were said the other way round are the same days.
func TestDaysTheOtherWayRound(t *testing.T) {
	_, api := household(t)
	of := func(from, to int) transactions.Page {
		return page(t, api, transactions.View{Time: transactions.Time{Kind: transactions.Days, From: day(from), To: day(to)}})
	}
	right, turned := of(2, 9), of(9, 2)
	same(t, "rows", rowIDs(turned), rowIDs(right))
	same(t, "days", []time.Time{turned.From, turned.To}, []time.Time{day(2), day(9)})
}

func TestConcernsAndChoices(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, typedAndFiled()...)
	p := page(t, api, transactions.View{})
	got := map[transactions.ConcernKind]int{}
	for _, c := range p.Concerns {
		got[c.Kind] = c.Count
	}
	// whole-4, mystery, shoes-back, both sides of the payment to the card, and the lone transfer.
	same(t, "concerns", got, map[transactions.ConcernKind]int{transactions.ConcernWaiting: 6, transactions.ConcernTwice: 1, transactions.ConcernNoRate: 1})
	// Whole Foods is where whole-4 will go, nobody knows the mystery, and the lone transfer has no other side.
	sum := 0
	for _, c := range p.Concerns {
		if c.Kind == transactions.ConcernWaiting {
			for _, tier := range review(t, api, transactions.View{Review: transactions.AllWaiting, Time: allDays}).Tiers {
				sum += tier.Count
				if !slices.Contains(c.Tiers, transactions.TierCount{Kind: tier.Kind, Count: tier.Count}) {
					t.Errorf("Review has %d of %s and the page says %v", tier.Count, tier.Kind, c.Tiers)
				}
			}
			same(t, "the tiers add up", sum, c.Count)
		} else if c.Tiers != nil {
			t.Errorf("%s has tiers", c.Kind)
		}
	}
	same(t, "none in a search", page(t, api, transactions.View{Search: "x"}).Concerns, []transactions.Concern(nil))
	c := p.Choices
	same(t, "choices", []any{len(c.Accounts), c.Banks, c.Categories, c.Tags, len(c.Members), len(c.Sources)},
		[]any{5, []transactions.Choice{{ID: "bank", Name: "First Bank"}}, []transactions.Choice{{ID: "food", Name: "Eating"}, {ID: "groceries", Name: "Groceries"},
			{ID: "fun", Name: "Fun"}, {ID: "pay", Name: "Salary"}}, []string{"Gifts"}, 2, 2})
	f.Identity.Become(domain.RoleViewer)
	same(t, "a viewer", page(t, api, transactions.View{}).CanEdit, false)
}

func TestCalendar(t *testing.T) {
	f, api := household(t)
	c, err := api.Calendar(t.Context(), transactions.View{Days: []time.Time{day(7)}})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "month", []any{c.Month, len(c.Days), c.WeekStart}, []any{day(1), 15, time.Sunday})
	same(t, "chosen", []any{len(c.Chosen), c.Chosen[0].ID, c.ChosenTotal.Amount.Amount, len(c.ChosenDays)}, []any{1, "out", int64(0), 1})
	sum, weeks := int64(0), int64(0)
	for _, d := range c.Days {
		sum += d.Total.Amount.Amount
	}
	for _, w := range c.Weeks {
		weeks += w.Total.Amount.Amount
	}
	same(t, "adds up", []int64{sum, weeks}, []int64{3060_00 - 354_00, 3060_00 - 354_00})
	for _, d := range append(c.Days, c.Weeks...) {
		if d.Spent.Amount.Amount < 0 || d.In.Amount.Amount-d.Spent.Amount.Amount != d.Total.Amount.Amount {
			t.Errorf("%s: %d less %d is not %d", d.Day.Format(time.DateOnly), d.In.Amount.Amount, d.Spent.Amount.Amount, d.Total.Amount.Amount)
		}
	}
	parts := map[int][]any{}
	for _, d := range c.Days {
		parts[d.Day.Day()] = []any{d.Spent.Amount.Amount, d.In.Amount.Amount, d.Spent.Missing}
	}
	same(t, "a purchase", parts[2], []any{int64(42_00), int64(0), []string(nil)})
	same(t, "the salary", parts[1], []any{int64(0), int64(3000_00), []string(nil)})
	same(t, "what came back is off its purchase", [][]any{parts[5], parts[12]}, [][]any{{int64(50_00), int64(0), []string(nil)}, {int64(0), int64(0), []string(nil)}})
	same(t, "no rate", parts[11], []any{int64(0), int64(0), []string{"CHF"}})
	swap := spent("swap", "Costco", "", day(17), 80_00)
	swap.Splits = []domain.CategorySplit{{CategoryID: "groceries", Amount: usd(20_00)}, {CategoryID: "fun", Amount: usd(-100_00)}}
	kerneltest.Seed(t, f, kernel.Transactions, spent("ticket", "Cinema", "fun", day(18), 5_00), spent("returned", "Cinema", "fun", day(18), -20_00), swap)
	on := func(d int, view transactions.View) []int64 {
		t.Helper()
		c, err := api.Calendar(t.Context(), view)
		if err != nil {
			t.Fatal(err)
		}
		for _, sum := range c.Days {
			if sum.Day.Equal(day(d)) {
				return []int64{sum.Spent.Amount.Amount, sum.In.Amount.Amount, sum.Back.Amount.Amount, sum.Total.Amount.Amount}
			}
		}
		return nil
	}
	same(t, "money back that belongs to no purchase is income", on(18, transactions.View{}), []int64{5_00, 20_00, 0, 15_00})
	same(t, "a purchase with something brought back", on(17, transactions.View{}), []int64{80_00, 0, 0, -80_00})
	same(t, "only what was brought back", on(17, transactions.View{CategoryIDs: []string{"groceries"}}), []int64{0, 0, 20_00, 20_00})
	if c, err = api.Calendar(t.Context(), transactions.View{Time: allDays}); err != nil || !c.Month.Equal(day(1)) || c.Chosen != nil {
		t.Errorf("%v %v", c, err)
	}
}

// TestCalendarMultipleDays verifies totals, missing rates, transfers, empty days, ordering, and the 62-day cap.
func TestCalendarMultipleDays(t *testing.T) {
	f, api := household(t)
	// day 2: -$42, day 7: transfer (counts as $0), day 11: CHF (no rate), day 20: empty, day 1: +$3,000.
	c, err := api.Calendar(t.Context(), transactions.View{Days: []time.Time{day(2), day(11), day(7), day(20), day(2), day(1)}})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "chosen total", c.ChosenTotal.Amount, usd(2958_00))
	same(t, "missing rates", c.ChosenTotal.Missing, []string{"CHF"})
	var gotDays []time.Time
	for _, d := range c.ChosenDays {
		gotDays = append(gotDays, d.Day)
	}
	same(t, "chosen days newest first without empty day", gotDays, []time.Time{day(11), day(7), day(2), day(1)})
	same(t, "day 11 missing rate", c.ChosenDays[0].Total.Missing, []string{"CHF"})
	same(t, "day 7 transfer", c.ChosenDays[1].Total.Amount, usd(0))
	same(t, "day 2 purchase", c.ChosenDays[2].Total.Amount, usd(-42_00))
	same(t, "day 1 income", c.ChosenDays[3].Total.Amount, usd(3000_00))
	for i := 1; i < len(c.Chosen); i++ {
		if c.Chosen[i].Day.After(c.Chosen[i-1].Day) {
			t.Errorf("chosen row %d (%s) is after %s", i, c.Chosen[i].Day, c.Chosen[i-1].Day)
		}
	}
	// Cross-month day is included even when viewing another month.
	feb := on(time.February, 10)
	c, err = api.Calendar(t.Context(), transactions.View{Days: []time.Time{feb, day(2)}})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "cross-month total", c.ChosenTotal.Amount, usd(-82_00))
	same(t, "cross-month days", len(c.ChosenDays), 2)
	// More than MaxCalendarDays are capped at MaxCalendarDays.
	beyond := day(1).AddDate(0, 0, transactions.MaxCalendarDays)
	kerneltest.Seed(t, f, kernel.Transactions, spent("too-far", "Far", "fun", beyond, 99_00))
	many := make([]time.Time, 0, transactions.MaxCalendarDays+10)
	for i := range transactions.MaxCalendarDays + 10 {
		many = append(many, day(1).AddDate(0, 0, i))
	}
	c, err = api.Calendar(t.Context(), transactions.View{Days: many})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range c.Chosen {
		if r.ID == "too-far" {
			t.Errorf("day beyond MaxCalendarDays (%s) was included", beyond.Format(time.DateOnly))
		}
	}
	if len(c.Chosen) == 0 {
		t.Fatal("expected chosen rows for capped range")
	}
}

// A row says whom it is for only when that is not plain from the account.
func TestForOthers(t *testing.T) {
	f, api := household(t)
	mine, shares := account("mine", "Mine", domain.TypeChecking, "USD"), account("shares", "Shares", domain.TypeChecking, "USD")
	mine.OwnerID, mine.Scope = "ana", domain.ScopeIndividual
	shares.OwnershipShares = map[string]int{"ben": 100, "ana": 0}
	kerneltest.Seed(t, f, kernel.Accounts, mine, shares)
	for i, tt := range []struct {
		account string
		members []string
		want    bool
	}{
		{"mine", []string{"ana"}, false}, {"mine", nil, false}, {"mine", []string{"ben"}, true}, {"mine", []string{"ana", "ben"}, true}, {"mine", []string{"gone"}, false},
		{"checking", []string{"ana", "ben"}, false}, {"checking", []string{"ana"}, true}, {"shares", []string{"ben"}, false}, {"shares", []string{"ana"}, true},
	} {
		one := spent("for", "Someone", "fun", day(15), 1_00)
		one.AccountID, one.MemberIDs = tt.account, tt.members
		kerneltest.Seed(t, f, kernel.Transactions, one)
		for _, g := range page(t, api, transactions.View{Search: "Someone"}).Groups {
			for _, row := range g.Rows {
				if row.ForOthers != tt.want {
					t.Errorf("%d: %v on %s for %v", i, row.ForOthers, tt.account, row.Members)
				}
			}
		}
	}
	kerneltest.Seed(t, f, kernel.Accounts, account("theirs", "Theirs", domain.TypeSavings, "USD"))
	moved := spent("moved", "Moved over", "", day(15), 1_00)
	moved.AccountID, moved.TransferAccountID, moved.MemberIDs = "mine", "theirs", []string{"ben"}
	kerneltest.Seed(t, f, kernel.Transactions, moved)
	for _, g := range page(t, api, transactions.View{Search: "Moved over"}).Groups {
		same(t, "a transfer", []any{len(g.Rows), g.Rows[0].ForOthers, g.Rows[0].Members}, []any{1, false, []string{"Ben"}})
	}
}

// typedAndFiled is a payment that somebody typed and the bank listed as well.
func typedAndFiled() []domain.Transaction {
	filed := spent("twice-2", "Bakery", "food", day(3), 7_00)
	filed.Source, filed.SourceDocID = domain.TxnSourceImported, "march"
	return []domain.Transaction{spent("twice-1", "Bakery", "food", day(3), 7_00), filed}
}

// What somebody kept as separate is no question any more, on the row, in its details and on top.
func TestKeptApart(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, typedAndFiled()...)
	look := func() []any {
		t.Helper()
		details, err := api.Transaction(t.Context(), "twice-1")
		if err != nil {
			t.Fatal(err)
		}
		asks := slices.ContainsFunc(page(t, api, transactions.View{}).Concerns, func(c transactions.Concern) bool { return c.Kind == transactions.ConcernTwice })
		return []any{details.Twice, details.Mark, asks}
	}
	same(t, "a question", look(), []any{true, transactions.MarkTwice, true})
	for id, other := range map[string]string{"twice-1": "twice-2", "twice-2": "twice-1"} {
		text, err := dedupe.ApartText([]string{other})
		if err != nil {
			t.Fatal(err)
		}
		f.Store.Write(t, "appkv", dedupe.ApartName(id), text)
	}
	same(t, "kept as separate", look(), []any{false, transactions.NoMark, false})
	f.Store.Write(t, "appkv", dedupe.ApartName("twice-1"), "{")
	if _, err := api.Page(t.Context(), transactions.View{}); err == nil {
		t.Error("the page passed over what it cannot read")
	}
	if _, err := api.Transaction(t.Context(), "twice-1"); err == nil {
		t.Error("the details passed over what they cannot read")
	}
}

// TestTransferDirection verifies Arrives is derived from account sign conventions across list
// filters and Details, including a liability account where arriving payments are stored negative.
func TestTransferDirection(t *testing.T) {
	f, api := household(t)
	loan := account("loan", "Loan", domain.TypeLoan, "USD")
	loan.Class, loan.LiabilitySign = domain.ClassLiability, domain.LiabilityPositiveOwed
	kerneltest.Seed(t, f, kernel.Accounts, loan)
	loanOut := domain.Transaction{ID: "loan-out", AccountID: "checking", TransferAccountID: "loan", TransferGroupID: "g-loan", Date: day(15), Amount: usd(-50_00), Source: domain.TxnSourceManual, Reviewed: true}
	loanIn := domain.Transaction{ID: "loan-in", AccountID: "loan", TransferAccountID: "checking", TransferGroupID: "g-loan", Date: day(15), Amount: usd(-50_00), Source: domain.TxnSourceManual, Reviewed: true}
	kerneltest.Seed(t, f, kernel.Transactions, loanOut, loanIn)

	findRow := func(p transactions.Page, id string) transactions.Row {
		t.Helper()
		for _, g := range p.Groups {
			for _, r := range g.Rows {
				if r.ID == id {
					return r
				}
			}
		}
		t.Fatalf("row %q not found in %v", id, rowIDs(p))
		return transactions.Row{}
	}

	// Unfiltered page lists the sending leg with unsigned Amount and Arrives=false.
	outRow := findRow(page(t, api, transactions.View{}), "out")
	same(t, "unfiltered out", []any{outRow.Account, outRow.Other, outRow.Arrives, outRow.Amount}, []any{"Checking", "Savings", false, usd(100_00)})

	// Kind filter matching only the receiving leg reports Arrives=true with unsigned Amount.
	inRow := findRow(page(t, api, transactions.View{Kind: domain.TypeSavings}), "in")
	same(t, "savings filtered in", []any{inRow.Account, inRow.Other, inRow.Arrives, inRow.Amount}, []any{"Savings", "Checking", true, usd(100_00)})

	// Single-account views keep signed amounts and exact Arrives, including LiabilityPositiveOwed.
	chkOut := findRow(page(t, api, transactions.View{AccountIDs: []string{"checking"}}), "out")
	same(t, "checking out", []any{chkOut.Arrives, chkOut.Amount}, []any{false, usd(-100_00)})
	savIn := findRow(page(t, api, transactions.View{AccountIDs: []string{"savings"}}), "in")
	same(t, "savings in", []any{savIn.Arrives, savIn.Amount}, []any{true, usd(100_00)})
	loanRow := findRow(page(t, api, transactions.View{AccountIDs: []string{"loan"}}), "loan-in")
	same(t, "loan positive-owed in", []any{loanRow.Arrives, loanRow.Amount}, []any{true, usd(-50_00)})

	// Details expose exact direction on both Row and OtherSide.
	dOut, err := api.Transaction(t.Context(), "out")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "details out", []any{dOut.Arrives, dOut.OtherSide.Arrives}, []any{false, true})
	dIn, err := api.Transaction(t.Context(), "in")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "details in", []any{dIn.Arrives, dIn.OtherSide.Arrives}, []any{true, false})
}

// TestAccountBalanceErrorPropagated ensures a currency mismatch on an account's opening balance
// returns an error instead of silently omitting the balance (ADR 0002 rule 6).
func TestAccountBalanceErrorPropagated(t *testing.T) {
	f, api := household(t)
	bad := account("bad-bal", "Bad Balance", domain.TypeChecking, "USD")
	bad.OpeningBalance = money.New(100_00, "EUR")
	kerneltest.Seed(t, f, kernel.Accounts, bad)
	f.Broken("intentionally corrupted opening balance currency", integrity.CheckBalance)
	tx := spent("bad-tx", "Shop", "fun", day(10), 10_00)
	tx.AccountID = "bad-bal"
	kerneltest.Seed(t, f, kernel.Transactions, tx)
	if _, err := api.Page(t.Context(), transactions.View{AccountIDs: []string{"bad-bal"}}); err == nil {
		t.Fatal("expected error when account opening balance currency mismatches account currency")
	}
}

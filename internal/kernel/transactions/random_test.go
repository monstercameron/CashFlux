// SPDX-License-Identifier: MIT

package transactions_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func oneOf[T any](r *rand.Rand, from ...T) T { return from[r.IntN(len(from))] }

func sometimes(r *rand.Rand, one int) bool { return r.IntN(one) == 0 }

// randomRows are entries of every kind from February to the end of March: payments and income in three
// currencies, splits, both sides of transfers, balance corrections, later ones and ones that are left out.
func randomRows(r *rand.Rand) []domain.Transaction {
	var out []domain.Transaction
	for i := range 10 + r.IntN(40) {
		minor := 10 * (1 + r.Int64N(20_00))
		if sometimes(r, 4) {
			minor = -minor
		}
		shop := oneOf(r, "Whole Foods", "Cafe Paris", "Shoe Shop", "Employer 12", "")
		cat := oneOf(r, "", "groceries", "food", "fun", "pay", "gone")
		if minor > 0 && cat == "pay" {
			cat = "food"
		}
		row := spent(fmt.Sprintf("r%02d", i), shop, cat, on(time.February, 1+r.IntN(58)), minor)
		row.Cleared, row.ExcludeFromReports, row.Source = sometimes(r, 2), sometimes(r, 6), oneOf(r, domain.TxnSourceManual, domain.TxnSourceImported, "")
		if sometimes(r, 3) {
			row.Tags = []string{oneOf(r, "Gifts", "trip")}
		}
		if sometimes(r, 3) {
			row.SetOwners(oneOf(r, []string{"ana"}, []string{"ben"}, []string{"ana", "ben"}))
		}
		switch r.IntN(8) {
		case 0:
			row.AccountID, row.Amount.Currency = "euro", "EUR"
		case 1:
			row.AccountID, row.Amount.Currency = "swiss", "CHF"
		case 2:
			row.AccountID = "card"
		case 3, 4:
			first := row.Amount.Amount * r.Int64N(100) / 100
			row.CategoryID = ""
			row.Splits = []domain.CategorySplit{{CategoryID: "groceries", Amount: usd(first)}, {CategoryID: oneOf(r, "fun", "food", ""), MemberID: oneOf(r, "", "ben"), Amount: usd(row.Amount.Amount - first)}}
		case 5:
			row.TransferAccountID, row.CategoryID, row.Payee, row.Desc = "savings", "", "", ""
			other := row
			other.ID, other.AccountID, other.TransferAccountID, other.Amount = row.ID+"-other", "savings", "checking", usd(-row.Amount.Amount)
			out = append(out, other)
		case 6:
			if sometimes(r, 3) {
				row.BalanceCheckpointAt, row.CategoryID = row.Date, ""
			}
		}
		out = append(out, row)
	}
	return out
}

func randomView(r *rand.Rand) transactions.View {
	v := transactions.View{Time: oneOf(r, transactions.Time{Kind: transactions.AllDays}, transactions.Time{}, transactions.Time{Kind: transactions.Months, Months: 2},
		transactions.Time{Kind: transactions.Days, From: on(time.February, 1+r.IntN(28))}, transactions.Time{Kind: transactions.Month, From: on(time.February, 1)})}
	for _, set := range []func(){
		func() { v.AccountIDs = oneOf(r, []string{"checking"}, []string{"savings"}, []string{"card", "euro"}) },
		func() {
			v.CategoryIDs = oneOf(r, []string{"food"}, []string{"fun", transactions.None}, []string{"groceries"})
		},
		func() { v.MemberIDs = oneOf(r, []string{"ben"}, []string{"ana", transactions.None}) },
		func() { v.Tags = []string{"gifts"} },
		func() {
			v.Flow = oneOf(r, transactions.Out, transactions.In, transactions.Moved, transactions.Correction)
		},
		func() { v.State = oneOf(r, transactions.Uncleared, transactions.Cleared, transactions.LeftOut) },
		func() { v.Search = oneOf(r, "cafe", "SHOP", "12", "present") },
		func() { v.Shop = "whole foods" },
		func() { v.Kind = domain.TypeChecking },
		func() { v.Source = domain.TxnSourceImported },
		func() { v.Min = size(r.Int64N(100_00)) },
		func() { v.Max = size(r.Int64N(200_00)) },
	} {
		if sometimes(r, 8) {
			set()
		}
	}
	return v
}

// counts is what a row on the page adds to the total, in dollars, by nothing but what the row says of
// itself. A euro is worth $1.10, a franc has no rate.
func counts(t *testing.T, row transactions.Row) int64 {
	if row.Day.After(day(18)) || row.LeftOut || row.Flow != transactions.Out && row.Flow != transactions.In || row.Amount.Currency == "CHF" {
		return 0
	}
	amount := row.Amount.Amount
	if row.Back != nil && amount < 0 {
		amount += row.Back.Amount
	} else if row.Back != nil {
		amount -= row.Back.Amount
	}
	if row.Amount.Currency == "EUR" {
		if amount%10 != 0 {
			t.Fatalf("%+v does not convert to whole cents", row)
		}
		amount = amount / 10 * 11
	}
	return amount
}

// Whatever is filtered, the total is the sum of the rows, and stays the same on every page of the list and in
// every order.
func TestTotalsAreTheSumOfTheRows(t *testing.T) {
	const everything = 10_000
	r := rand.New(rand.NewPCG(304, 3))
	cases, long := map[transactions.Case]int{}, 0
	for range 8 {
		f, api := household(t)
		kerneltest.Seed(t, f, kernel.Transactions, randomRows(r)...)
		for range 40 {
			view := randomView(r)
			view.Limit = everything
			whole := page(t, api, view)
			say := func(what string, got, want any) {
				t.Helper()
				same(t, fmt.Sprintf("%+v: %s", view, what), got, want)
			}
			ids, wentOut, cameIn, moved, left, entered := []string{}, int64(0), int64(0), int64(0), int64(0), int64(0)
			for _, g := range whole.Groups {
				day := int64(0)
				for _, row := range g.Rows {
					ids = append(ids, row.ID)
					n := counts(t, row)
					day += n
					if row.Flow == transactions.Out {
						wentOut -= n
					} else {
						cameIn += n
					}
					if row.Flow == transactions.Moved && !row.LeftOut && !row.Day.After(whole.Today) {
						moved += row.Amount.Abs().Amount
					}
					if row.Flow != transactions.Correction && !row.Day.After(whole.Today) && len(view.AccountIDs) == 1 && row.AccountID == view.AccountIDs[0] {
						left, entered = left-min(0, row.Amount.Amount), entered+max(0, row.Amount.Amount)
					}
				}
				say("the total of "+g.ID, g.Total.Amount.Amount, day)
			}
			answer := whole.Answer
			cases[answer.Case]++
			say("its rows", ids, whole.IDs)
			say("how many", []int{whole.Count, answer.Count, whole.Left}, []int{len(ids), len(ids), 0})
			if answer.Case == transactions.OneAccount {
				say("in and out", amounts(answer.In, answer.Out), []int64{entered, left})
			} else if answer.Case != transactions.NothingListed {
				say("spent, in, moved", []int64{answer.Spent.Amount.Amount - answer.Back.Amount.Amount, answer.In.Amount.Amount, answer.Moved.Amount.Amount}, []int64{wentOut, cameIn, moved})
			}

			view.Limit = 1 + r.IntN(max(1, len(ids)))
			part := page(t, api, view)
			say("the same total", part.Answer, answer)
			if shown := rowIDs(part); len(ids) > 0 && (!slices.Equal(shown, ids[:view.Limit]) || part.Left != len(ids)-view.Limit || !slices.Equal(part.IDs, ids)) {
				t.Errorf("%+v: %d of %d rows, %d left: %v of %v", view, view.Limit, len(ids), part.Left, shown, ids)
			}
			if len(ids) > view.Limit {
				long++
			}
			for _, by := range []transactions.By{transactions.ByCategory, transactions.ByShop, transactions.ByAccount, transactions.ByAmount} {
				view.By = by
				grouped := page(t, api, view)
				say("the same total", grouped.Answer, answer)
				sum := int64(0)
				for _, g := range grouped.Groups {
					sum += g.Total.Amount.Amount
				}
				if by != transactions.ByAmount || view.Limit >= len(ids) { // else its rows are cut, not its total
					say("all groups by "+string(by), sum, cameIn-wentOut)
				}
			}
			if t.Failed() {
				return
			}
		}
	}
	if long < 100 || cases[transactions.OneAccount] < 2 || cases[transactions.FoundBoth] < 15 || cases[transactions.SpentAndIn] < 15 {
		t.Errorf("the views say too little: %d were cut, %v", long, cases)
	}
}

// The days above the list, the sum of chosen rows and the group of what lacks a category say the same as
// the list itself, whatever is filtered.
func TestEveryPartOfThePageSaysTheSame(t *testing.T) {
	const everything = 10_000
	r := rand.New(rand.NewPCG(304, 5))
	months, lacking, chosen := 0, 0, 0
	for range 8 {
		f, api := household(t)
		kerneltest.Seed(t, f, kernel.Transactions, randomRows(r)...)
		for range 40 {
			view := randomView(r)
			view.Limit = everything
			say := func(what string, got, want any) {
				t.Helper()
				same(t, fmt.Sprintf("%+v: %s", view, what), got, want)
			}
			whole := page(t, api, view)
			byID, net := map[string]int64{}, int64(0)
			for _, g := range whole.Groups {
				for _, row := range g.Rows {
					byID[row.ID] = counts(t, row)
					net += byID[row.ID]
				}
			}

			if kind := view.Time.Kind; kind == transactions.ThisMonth || kind == transactions.Month {
				months++
				c, err := api.Calendar(t.Context(), view)
				if err != nil {
					t.Fatal(err)
				}
				monthCount, monthTotal := 0, int64(0)
				gridDaysCount, gridDaysTotal := 0, int64(0)
				for _, sum := range c.Days {
					gridDaysCount, gridDaysTotal = gridDaysCount+sum.Count, gridDaysTotal+sum.Total.Amount.Amount
					if sum.Day.Year() == c.Month.Year() && sum.Day.Month() == c.Month.Month() {
						monthCount, monthTotal = monthCount+sum.Count, monthTotal+sum.Total.Amount.Amount
					}
				}
				say("the month days", []any{monthCount, monthTotal}, []any{whole.Count, net})
				weeksCount, weeksTotal := 0, int64(0)
				for _, sum := range c.Weeks {
					weeksCount, weeksTotal = weeksCount+sum.Count, weeksTotal+sum.Total.Amount.Amount
				}
				say("the 6-week grid", []any{weeksCount, weeksTotal}, []any{gridDaysCount, gridDaysTotal})
			}

			picked, want := []string{}, int64(0)
			for id, n := range byID {
				if sometimes(r, 2) {
					picked, want = append(picked, id), want+n
				}
			}
			sum, err := api.Sum(t.Context(), view, picked)
			if err != nil {
				t.Fatal(err)
			}
			say("how many are chosen", sum.Count, len(picked))
			if sum.Case != transactions.OneAccount && sum.Case != transactions.NothingListed {
				chosen++
				say("what the chosen come to", sum.In.Amount.Amount+sum.Back.Amount.Amount-sum.Spent.Amount.Amount, want)
			}

			// With a category an amount is that of the part of a split that is in it, so amounts stay out here.
			view.CategoryIDs, view.Min, view.Max, view.By = nil, nil, nil, transactions.ByCategory
			for _, g := range page(t, api, view).Groups {
				if g.ID != transactions.None {
					continue
				}
				lacking++
				view.CategoryIDs = []string{transactions.None}
				say("without a category", g.Count, page(t, api, view).Count)
			}
			if t.Failed() {
				return
			}
		}
	}
	if months < 60 || lacking < 60 || chosen < 60 {
		t.Errorf("the views say too little: %d months, %d without a category, %d chosen", months, lacking, chosen)
	}
}

// Undoing a change of many transactions puts every record back, down to the last field.
func TestUndoingAChangeOfManyPutsEverythingBack(t *testing.T) {
	r := rand.New(rand.NewPCG(304, 4))
	changed, widest := 0, 0
	for range 5 {
		f, api := household(t)
		rows := randomRows(r)
		kerneltest.Seed(t, f, kernel.Transactions, rows...)
		for range 40 {
			var ids []string
			for _, at := range r.Perm(len(rows))[:1+r.IntN(len(rows))] {
				ids = append(ids, rows[at].ID)
			}
			chosen := refs(t, api, ids...)
			before := f.Store.Dump()
			receipt, err := randomChange(t, r, api, chosen)
			if invalid := (*kernel.InvalidError)(nil); errors.As(err, &invalid) {
				same(t, "after a refusal", f.Store.Dump(), before)
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(receipt.Changes) == 0 {
				continue
			}
			if reflect.DeepEqual(f.Store.Dump(), before) {
				t.Fatalf("%s says that it changed %d records, and nothing did", receipt.Command, len(receipt.Changes))
			}
			if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Fatalf("%s of %v: not everything is back", receipt.Command, ids)
			}
			changed, widest = changed+1, max(widest, len(receipt.Changes))
		}
	}
	if changed < 100 || widest < 30 {
		t.Errorf("only %d changes, the widest of %d records", changed, widest)
	}
}

func randomChange(t *testing.T, r *rand.Rand, api transactions.API, chosen []transactions.Ref) (kernel.Receipt, error) {
	switch r.IntN(8) {
	case 0:
		return api.Remove(t.Context(), chosen)
	case 1:
		return api.Accept(t.Context(), chosen)
	case 2:
		return api.Snooze(t.Context(), chosen)
	case 3:
		return api.Categorize(t.Context(), transactions.Categorized{Transactions: chosen[:1], CategoryID: oneOf(r, "fun", "groceries", "pay")})
	}
	change := transactions.Change{Transactions: chosen}
	if category := oneOf(r, "", "fun", "pay"); sometimes(r, 2) {
		change.CategoryID = &category
	}
	if sometimes(r, 2) {
		change.MemberIDs = oneOf(r, []string{"ana"}, []string{}, []string{"ben", "ana"})
	}
	if sometimes(r, 2) {
		change.AddTags = []string{oneOf(r, "gifts", "new")}
	}
	if yes := sometimes(r, 2); sometimes(r, 2) {
		change.Cleared = &yes
	}
	if yes := sometimes(r, 2); sometimes(r, 2) {
		change.LeftOut = &yes
	}
	return api.Change(t.Context(), change)
}

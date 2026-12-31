// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// needing are the made-up transactions that wait for a decision.
func (e *example) needing() []transactions.Row {
	e.mu.Lock()
	defer e.mu.Unlock()
	waiting := slices.DeleteFunc(slices.Clone(e.rows), func(r transactions.Row) bool { return !r.Waiting })
	for i, r := range waiting {
		waiting[i] = needing(r)
	}
	return waiting
}

func (e *example) Review(_ context.Context, view transactions.View) (transactions.Review, error) {
	out := transactions.Review{CanEdit: true}
	tiers := map[transactions.TierKind]*transactions.Tier{}
	for _, r := range e.needing() {
		m := transactions.Merchant{
			ID: r.ID, Payee: r.Payee, Transactions: []transactions.Ref{r.Ref}, From: r.Day, To: r.Day,
			Total: kernel.Total{Amount: r.Amount}, Suggested: r.Suggested,
			Accounts: []string{r.Account}, Members: r.Members, ForOthers: r.ForOthers, ForHousehold: r.ForHousehold,
		}
		kind := transactions.TierOpen
		switch {
		case r.Flow == transactions.Moved:
			kind, m.Payee, m.Unpaired = transactions.TierBroken, r.Account, true
		case r.Suggested != nil:
			kind = transactions.TierSure
			out.Ready++
		}
		if tiers[kind] == nil {
			tiers[kind] = &transactions.Tier{Kind: kind}
		}
		tiers[kind].Count++
		tiers[kind].Merchants = append(tiers[kind].Merchants, m)
		out.Count++
	}
	var flat []transactions.ReviewRow
	for _, kind := range []transactions.TierKind{transactions.TierSure, transactions.TierOpen, transactions.TierBroken} {
		if tier := tiers[kind]; tier != nil {
			out.Tiers = append(out.Tiers, *tier)
			for _, m := range tier.Merchants {
				if kind == transactions.TierSure && m.Suggested != nil {
					out.Sure = append(out.Sure, transactions.Categorized{Transactions: m.Transactions, CategoryID: m.Suggested.CategoryID})
					out.SureCount += len(m.Transactions)
				}
				flat = append(flat, transactions.ReviewRow{Merchant: m, Tier: kind})
				out.SeveralPayments = out.SeveralPayments || len(m.Transactions) > 1
				out.Members = out.Members || m.ForOthers
			}
		}
	}
	if out.Count > 0 && out.Tiers[0].Kind != transactions.TierBroken {
		out.FirstID = out.Tiers[0].Merchants[0].Transactions[0].ID
	}
	out.ShopCount = len(flat)
	if view.Limit > 0 && view.Skip < len(flat) {
		out.Skipped = view.Skip
		flat = flat[out.Skipped:min(out.Skipped+view.Limit, len(flat))]
	}
	out.Rows = flat
	return out, nil
}

func (e *example) Calendar(ctx context.Context, view transactions.View) (transactions.Calendar, error) {
	chosen := view.Days
	view.By = transactions.ByDay
	page, err := e.Page(ctx, view)
	out := transactions.Calendar{Month: page.From}
	if out.Month.IsZero() {
		out.Month = e.today.AddDate(0, 0, 1-e.today.Day())
	}
	for _, group := range page.Groups {
		if !group.Day.IsZero() {
			out.Days = append(out.Days, e.daySum(group))
			week := group.Day.AddDate(0, 0, -int(group.Day.Weekday()))
			if i := len(out.Weeks) - 1; i < 0 || !out.Weeks[i].Day.Equal(week) {
				out.Weeks = append(out.Weeks, transactions.DaySum{Day: week, Total: kernel.Total{Amount: money.Zero("USD")}})
			}
			sum := &out.Weeks[len(out.Weeks)-1]
			sum.Count, sum.Total.Amount.Amount = sum.Count+group.Count, sum.Total.Amount.Amount+group.Total.Amount.Amount
			for _, code := range group.Total.Missing {
				if !slices.Contains(sum.Total.Missing, code) {
					sum.Total.Missing = append(sum.Total.Missing, code)
				}
			}
		}
	}
	if len(chosen) > 0 {
		out.Chosen, out.ChosenDays, out.ChosenTotal = e.chosenSummary(view, chosen)
	}
	return out, err
}

func (e *example) chosenSummary(view transactions.View, chosen []time.Time) ([]transactions.Row, []transactions.DaySum, kernel.Total) {
	want := daySet(normalDays(chosen))
	view.Time = transactions.Time{Kind: transactions.AllDays}
	e.mu.Lock()
	matched, _ := e.matching(view)
	e.mu.Unlock()
	total := kernel.Total{Amount: money.Zero("USD")}
	byDay := map[string]*transactions.Group{}
	var order []string
	var rows []transactions.Row
	for _, r := range matched {
		iso := r.Day.Format(time.DateOnly)
		if !want[iso] {
			continue
		}
		rows = append(rows, r)
		g := byDay[iso]
		if g == nil {
			g = &transactions.Group{ID: iso, Day: r.Day, Total: kernel.Total{Amount: money.Zero("USD")}}
			byDay[iso] = g
			order = append(order, iso)
		}
		g.Rows, g.Count = append(g.Rows, r), g.Count+1
		if amount, ok := e.counted(r); ok {
			g.Total.Amount.Amount += amount.Amount
			total.Amount.Amount += amount.Amount
		} else if r.Amount.Currency == "CHF" {
			if !slices.Contains(g.Total.Missing, "CHF") {
				g.Total.Missing = append(g.Total.Missing, "CHF")
			}
			if !slices.Contains(total.Missing, "CHF") {
				total.Missing = append(total.Missing, "CHF")
			}
		}
	}
	slices.SortStableFunc(rows, func(a, b transactions.Row) int { return b.Day.Compare(a.Day) })
	slices.SortFunc(order, func(a, b string) int { return strings.Compare(b, a) })
	days := make([]transactions.DaySum, 0, len(order))
	for _, iso := range order {
		days = append(days, e.daySum(*byDay[iso]))
	}
	return rows, days, total
}

// daySum tells what was spent on a day from what came in.
func (e *example) daySum(group transactions.Group) transactions.DaySum {
	out := transactions.DaySum{Day: group.Day, Count: group.Count, Total: group.Total, Spent: kernel.Total{Amount: money.Zero("USD")}, In: kernel.Total{Amount: money.Zero("USD")}}
	for _, r := range group.Rows {
		amount, counts := e.counted(r)
		switch {
		case r.Amount.Currency == "CHF":
			out.Spent.Missing = []string{"CHF"}
		case counts && amount.IsNegative():
			out.Spent.Amount.Amount -= amount.Amount
		case counts:
			out.In.Amount.Amount += amount.Amount
		}
	}
	return out
}

func (e *example) Refs(_ context.Context, ids []string) ([]transactions.Ref, error) {
	var out []transactions.Ref
	for _, id := range ids {
		if r, err := e.find(id); err == nil {
			out = append(out, r.Ref)
		}
	}
	return out, nil
}

func (e *example) Transaction(_ context.Context, id string) (transactions.Details, error) {
	r, err := e.find(id)
	r = needing(r)
	out := transactions.Details{Row: r, Today: e.today, NextBillDay: e.today.AddDate(0, 1, 0), CanEdit: true, Source: transactions.SourceImported, ImportID: "june", ImportName: "December.csv", ImportForm: transactions.FormTable, BankText: strings.ToUpper(r.Payee) + " 0412"}
	out.CanSplit, out.CanTransfer = payment(r), payment(r)
	out.Twice, out.Unpaired = r.Mark == transactions.MarkTwice, r.Mark == transactions.MarkUnpaired
	switch id {
	case "foods":
		out.Note, out.Tags = "For the party on Saturday", []string{"party"}
		out.Usual = &transactions.Usual{Low: money.New(3800, "USD"), High: money.New(5500, "USD"), Count: 12, Total: money.New(51040, "USD"), Listed: 12}
		out.Similar = &transactions.Similar{ByShop: true, Rows: []transactions.Row{
			{Ref: transactions.Ref{ID: "foods-1"}, Day: e.today.AddDate(0, 0, -7), Payee: r.Payee, Category: "Groceries", CategoryIcon: "groceries", Amount: money.New(-3840, "USD"), Flow: transactions.Out},
			{Ref: transactions.Ref{ID: "foods-2"}, Day: e.today.AddDate(0, 0, -14), Payee: r.Payee, Category: "Groceries", CategoryIcon: "groceries", Amount: money.New(-5120, "USD"), Flow: transactions.Out},
			{Ref: transactions.Ref{ID: "foods-3"}, Day: e.today.AddDate(0, 0, -21), Payee: r.Payee, Category: "Groceries", CategoryIcon: "groceries", Amount: money.New(-4485, "USD"), Flow: transactions.Out},
		}}
		out.Receipts = []transactions.Receipt{{FileID: "receipt", Name: "Greenleaf receipt.jpg"}}
	case "boots":
		back := money.New(3000, "USD")
		out.Belongs = []transactions.Belongs{{Kind: transactions.LinkRefund, RecordID: "pay2", Name: "Summit Outfitters", Amount: &back, CanUnlink: true}}
	case "rainy":
		out.OtherSide = &transactions.Row{Ref: transactions.Ref{ID: "rainy"}, Day: r.Day, Flow: r.Flow, Account: r.Other, Other: r.Account, Amount: r.Amount, Arrives: !r.Arrives}
	}
	if split, amount := e.splitOf(id), r.Amount.Abs(); r.Parts > 0 {
		for i, part := range sharesOf(amount, split).Amounts {
			line := split.Lines[i]
			out.Lines = append(out.Lines, transactions.Line{ID: line.ID, CategoryID: line.CategoryID, Category: exampleCategories[line.CategoryID], Amount: part.Neg()})
		}
	}
	return out, err
}

func (e *example) Form(_ context.Context, id string, seed transactions.Seed) (transactions.Form, error) {
	out := transactions.Form{
		Accounts: []transactions.AccountChoice{{ID: "checking", Name: "Everyday Checking", Currency: "USD"}, {ID: "card", Name: "Rewards Card", Currency: "USD"}, {ID: "savings", Name: "Rainy Day Savings", Currency: "USD"}},
		Spending: choicesOf(exampleCategories), Income: []transactions.Choice{{ID: "income", Name: "Income"}}, Members: choicesOf(exampleMembers), HasTemplates: true,
		Events: []transactions.Choice{{ID: "lisbon", Name: "Lisbon"}}, Tags: []string{"lisbon", "work"},
	}
	e.mu.Lock()
	known := slices.Clone(e.rows)
	e.mu.Unlock()
	for _, r := range known {
		if payment(r) && !slices.ContainsFunc(out.Payees, func(p transactions.Payee) bool { return p.Name == r.Payee }) {
			out.Payees = append(out.Payees, transactions.Payee{Name: r.Payee, CategoryID: r.CategoryID, AccountID: r.AccountID, ComesIn: r.Flow == transactions.In})
		}
	}
	if id == "" {
		out.Draft = transactions.Draft{Day: e.today, AccountID: "checking", Payee: seed.Payee, CategoryID: seed.CategoryID, MemberIDs: seed.MemberIDs}
		if seed.AccountID != "" {
			out.AccountID = seed.AccountID
		}
		if read, _ := e.Read(context.Background(), seed.Line); read.Amount != nil {
			out.Amount, out.Payee, out.Day = read.Amount, read.Payee, read.Day
		}
		if out.Amount == nil && seed.AmountText != "" {
			code := currencyOf(out.Accounts, out.AccountID)
			if minor, err := money.ParseMinor(seed.AmountText, currency.Decimals(code)); err == nil && minor > 0 {
				amount := money.New(minor, code)
				out.Amount = &amount
			}
		}
		return out, nil
	}
	r, err := e.find(id)
	amount := r.Amount.Abs()
	out.Draft = transactions.Draft{ID: id, Amount: &amount, ComesIn: r.Flow == transactions.In, MoneyBack: r.MoneyBack, Payee: r.Payee, CategoryID: r.CategoryID, AccountID: r.AccountID, Day: r.Day, Cleared: r.Cleared, LeftOut: r.LeftOut}
	out.Stamp, out.Transfer, out.OtherAccount, out.Split = r.Stamp, r.Flow == transactions.Moved, r.Other, r.Parts > 0
	return out, err
}

func (e *example) Read(_ context.Context, line string) (transactions.Reading, error) {
	first, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
	out := transactions.Reading{Payee: rest, Day: e.today, Account: "Rewards Card"}
	if before, found := strings.CutSuffix(rest, " yesterday"); found {
		out.Payee, out.Day = before, e.today.AddDate(0, 0, -1)
	}
	if cents, err := money.ParseMinor(first, 2); err == nil && cents > 0 {
		amount := money.New(cents, "USD")
		out.Amount = &amount
	}
	return out, nil
}

func (e *example) Filing(_ context.Context, id string, view transactions.View) (transactions.Filing, error) {
	r, err := e.find(id)
	out := transactions.Filing{Row: needing(r), CanEdit: true, CanRule: r.Payee != "", BankText: strings.ToUpper(r.Payee) + " 0412", Categories: choicesOf(exampleCategories)}
	if view.Review != transactions.NotWaiting {
		waiting := e.needing()
		waiting = slices.DeleteFunc(waiting, func(r transactions.Row) bool { return !payment(r) })
		if i := slices.IndexFunc(waiting, func(other transactions.Row) bool { return other.ID == id }); i >= 0 {
			out.Place, out.Of = i+1, len(waiting)
			if i+1 < len(waiting) {
				out.NextID = waiting[i+1].ID
			}
		}
	}
	return out, err
}

func (e *example) Counterparts(_ context.Context, id string) (transactions.Counterparts, error) {
	r, err := e.find(id)
	r = needing(r)
	near := transactions.Row{Ref: transactions.Ref{ID: "near"}, Payee: "Transfer out", Day: r.Day.AddDate(0, 0, 1), Account: "Rainy Day Savings", Amount: r.Amount.Neg(), Flow: transactions.In}
	return transactions.Counterparts{
		Row: r, CanEdit: true, ComesIn: r.Amount.IsPositive(), Likely: []transactions.Likely{{Row: near, Days: 1, SameAmount: true}},
		Accounts: []transactions.AccountChoice{{ID: "savings", Name: "Rainy Day Savings", Currency: "USD"}, {ID: "swiss", Name: "Swiss Savings", Currency: "CHF"}},
	}, err
}

func (e *example) LinkOffer(_ context.Context, id, search string) ([]transactions.LinkGroup, error) {
	r, err := e.find(id)
	amount := r.Amount.Abs()
	if search != "" && !strings.Contains("city power", strings.ToLower(search)) {
		return nil, err
	}
	return []transactions.LinkGroup{{Kind: transactions.LinkBill, Choices: []transactions.LinkChoice{{RecordID: "power", Name: "City Power", Day: e.today, Amount: &amount, Likely: true}}}}, err
}

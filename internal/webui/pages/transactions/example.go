// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Example answers with made-up records, so that the page can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer.
func Example() transactions.API {
	usd := func(cents int64) *money.Money { m := money.New(cents, "USD"); return &m }
	at := func(day int) time.Time { return time.Date(2026, time.December, day, 0, 0, 0, 0, time.UTC) }
	groceries := &transactions.Suggestion{CategoryID: "groceries", Category: "Groceries", Why: transactions.WhyBefore, Count: 6, Sure: true}
	row := func(id string, day int, payee string, amount int64, currency, category, account string, set ...func(*transactions.Row)) transactions.Row {
		out := transactions.Row{
			Ref: transactions.Ref{ID: id, Stamp: "1"}, Day: at(day), Payee: payee, Amount: money.New(amount, currency), Flow: transactions.Out,
			CategoryID: category, Category: exampleCategories[category], CategoryIcon: exampleIcons[category], AccountID: account, Account: exampleAccounts[account], Waiting: category == "",
		}
		if amount > 0 {
			out.Flow = transactions.In
		}
		for _, change := range set {
			change(&out)
		}
		return out
	}
	mark := func(mark transactions.Mark) func(*transactions.Row) {
		return func(r *transactions.Row) { r.Mark = mark }
	}
	moved := func(other string) func(*transactions.Row) {
		return func(r *transactions.Row) { r.Flow, r.Other, r.Waiting = transactions.Moved, other, other == "" }
	}
	return &example{today: at(22), rows: []transactions.Row{
		row("netflix", 27, "Streamly", -1549, "USD", "fun", "card", mark(transactions.MarkLater)),
		row("foods", 22, "Greenleaf Foods", -4210, "USD", "groceries", "card", func(r *transactions.Row) { r.Members, r.ForOthers = []string{"Maya"}, true }),
		row("corner", 22, "Corner Market", -3175, "USD", "", "card", func(r *transactions.Row) { r.Suggested = groceries }),
		row("rainy", 21, "", 50000, "USD", "", "checking", moved("Rainy Day Savings")),
		row("pay2", 21, "Lakeside Design Studio", 215000, "USD", "income", "checking", func(r *transactions.Row) { r.Cleared = true }),
		row("warehouse", 20, "Harbor Warehouse Club", -18460, "USD", "", "card", func(r *transactions.Row) { r.Parts, r.Waiting = 3, false }),
		row("bern", 19, "Café Marktgasse", -1850, "CHF", "eating", "card"),
		row("coffee1", 18, "Bluebird Coffee", -575, "USD", "eating", "card", mark(transactions.MarkTwice)),
		row("coffee2", 18, "Bluebird Coffee", -575, "USD", "eating", "card", mark(transactions.MarkTwice)),
		row("power", 17, "City Power and Light", -21488, "USD", "home", "checking", mark(transactions.MarkHigh), func(r *transactions.Row) { r.Times = 3 }),
		row("boots", 16, "Summit Outfitters", -8990, "USD", "clothes", "card", mark(transactions.MarkBack), func(r *transactions.Row) { r.Back = usd(3000) }),
		row("dinner", 15, "Trattoria Lucia", -12640, "USD", "eating", "card", mark(transactions.MarkLeftOut), func(r *transactions.Row) { r.LeftOut = true }),
		row("lost", 14, "", 7500, "USD", "", "checking", moved(""), mark(transactions.MarkUnpaired)),
		row("kiosk", 13, "SQ KIOSK 4471", -1290, "USD", "", "card"),
		row("hotel", 12, "Hotel Praça do Comércio", -21000, "EUR", "travel", "card", func(r *transactions.Row) { r.Members = []string{"Maya", "Theo"} }),
		row("pay1", 5, "Lakeside Design Studio", 215000, "USD", "income", "checking", func(r *transactions.Row) { r.Cleared = true }),
		row("rent", 1, "Northgate Property Management and Tenant Services", -145000, "USD", "home", "checking"),
		row("house", -12, "Lakeside Title and Escrow Company", -18425000, "USD", "home", "savings"),
	}, splits: map[string]transactions.Split{"warehouse": {Lines: []transactions.SplitLine{
		{ID: "a", CategoryID: "groceries", Amount: usd(10000)}, {ID: "b", CategoryID: "home", Amount: usd(6460)}, {ID: "c", CategoryID: "clothes"},
	}}}, saved: []transactions.Template{{ID: "lunch", Name: "Lunch at work", Amount: usd(1250), Category: "Eating out"}, {ID: "bus", Name: "Bus pass"}}}
}

var (
	exampleCategories = map[string]string{"groceries": "Groceries", "eating": "Eating out", "home": "Home", "clothes": "Clothes", "travel": "Travel", "fun": "Fun", "income": "Income"}
	exampleIcons      = map[string]string{"groceries": "groceries", "eating": "eating-out", "home": "home", "clothes": "clothes", "travel": "travel", "fun": "films", "income": "salary"}
	exampleAccounts   = map[string]string{"card": "Rewards Card", "checking": "Everyday Checking", "savings": "Rainy Day Savings"}
	exampleMembers    = map[string]string{"maya": "Maya", "theo": "Theo"}
)

type example struct {
	mu      sync.Mutex
	today   time.Time
	rows    []transactions.Row
	saved   []transactions.Template
	splits  map[string]transactions.Split
	views   []transactions.SavedView
	commits *rx.Signal[uint64] // tells the page that something changed, as the kernel would
}

func choicesOf(names map[string]string) []transactions.Choice {
	var out []transactions.Choice
	for id, name := range names {
		out = append(out, transactions.Choice{ID: id, Name: name})
	}
	slices.SortFunc(out, func(a, b transactions.Choice) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

// counted is what a transaction adds to the answer, or false when that is nothing.
func (e *example) counted(r transactions.Row) (money.Money, bool) {
	amount := r.Amount.Amount
	if r.Back != nil {
		amount += r.Back.Amount
	}
	if r.Amount.Currency == "EUR" {
		amount = amount * 108 / 100
	}
	return money.New(amount, "USD"), r.Amount.Currency != "CHF" && !r.LeftOut && r.Flow != transactions.Moved && !r.Day.After(e.today)
}

func (e *example) days(asked transactions.Time) (from, to time.Time) {
	switch asked.Kind {
	case transactions.ThisMonth, transactions.Month:
		from = asked.From
		if from.IsZero() {
			from = e.today.AddDate(0, 0, 1-e.today.Day())
		}
		return from, from.AddDate(0, 1, -1)
	case transactions.Days:
		return asked.From, asked.To
	}
	return time.Time{}, time.Time{}
}

func (e *example) matching(view transactions.View) (rows []transactions.Row, elsewhere int) {
	from, to := e.days(view.Time)
	has := func(all []string, value string) bool { return len(all) == 0 || slices.Contains(all, value) }
	for _, r := range e.rows {
		category := r.CategoryID
		if category == "" && r.Parts == 0 {
			category = transactions.None
		}
		if !has(view.CategoryIDs, category) || !has(view.AccountIDs, r.AccountID) || view.Flow != "" && view.Flow != r.Flow || view.Shop != "" && view.Shop != r.Payee ||
			!strings.Contains(strings.ToLower(r.Payee+" "+r.Other), strings.ToLower(view.Search)) || view.State == transactions.Cleared && !r.Cleared || view.State == transactions.LeftOut && !r.LeftOut {
			continue
		}
		if r.Day.Before(from) || !to.IsZero() && r.Day.After(to) {
			elsewhere++
			continue
		}
		rows = append(rows, needing(r))
	}
	if view.Search == "" {
		elsewhere = 0
	}
	return rows, elsewhere
}

func (e *example) Page(_ context.Context, view transactions.View) (transactions.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, elsewhere := e.matching(view)
	out := transactions.Page{
		Today: e.today, Currency: "USD", CanEdit: true, Members: true, Empty: len(e.rows) == 0, Count: len(rows), Elsewhere: elsewhere, Views: e.views,
		Choices: transactions.Choices{Accounts: choicesOf(exampleAccounts), Categories: choicesOf(exampleCategories), Members: choicesOf(exampleMembers), Tags: []string{"lisbon", "work"}},
	}
	out.From, out.To = e.days(view.Time)
	out.Answer = e.answer(rows, view, out.From, out.To)
	if view.Search == "" && view.Review == transactions.NotWaiting {
		out.Concerns = []transactions.Concern{{Kind: transactions.ConcernWaiting, Count: 3, Tiers: []transactions.TierCount{{Kind: transactions.TierSure, Count: 1}, {Kind: transactions.TierOpen, Count: 1}, {Kind: transactions.TierBroken, Count: 1}}}, {Kind: transactions.ConcernTwice, Count: 1}, {Kind: transactions.ConcernNoRate, Count: 1, Missing: []string{"CHF"}}}
	}
	if view.Table {
		tableOrder(rows, view.Sort, view.Down)
	} else if view.By == transactions.ByAmount {
		slices.SortStableFunc(rows, func(a, b transactions.Row) int { return cmp.Compare(b.Amount.Abs().Amount, a.Amount.Abs().Amount) })
	}
	paged := view.Table || view.By == transactions.ByDay || view.By == transactions.ByAmount
	if paged && view.Skip < len(rows) {
		out.Skipped = view.Skip
	}
	for i, r := range rows {
		out.IDs = append(out.IDs, r.ID)
		if paged && (i < out.Skipped || view.Limit > 0 && i >= out.Skipped+view.Limit) {
			continue
		}
		by := view.By
		if view.Table {
			by = transactions.ByAmount // one group with everything
		}
		group := e.groupOf(by, r)
		i := slices.IndexFunc(out.Groups, func(g transactions.Group) bool { return g.ID == group.ID })
		if i < 0 {
			i, out.Groups = len(out.Groups), append(out.Groups, group)
		}
		to := &out.Groups[i]
		to.Rows, to.Count = append(to.Rows, r), to.Count+1
		if amount, ok := e.counted(r); ok {
			to.Total.Amount.Amount += amount.Amount
		} else if r.Amount.Currency == "CHF" && !slices.Contains(to.Total.Missing, "CHF") {
			to.Total.Missing = append(to.Total.Missing, "CHF")
		}
	}
	return out, nil
}

func (e *example) SavedAnswers(ctx context.Context, viewIDs []string, memberID string) (map[string]transactions.SavedAnswer, error) {
	e.mu.Lock()
	views := slices.Clone(e.views)
	e.mu.Unlock()
	out := map[string]transactions.SavedAnswer{}
	for _, view := range views {
		if !slices.Contains(viewIDs, view.ID) {
			continue
		}
		if memberID != "" && len(view.View.MemberIDs) == 0 {
			view.View.MemberIDs, view.Limit = []string{memberID}, nil
		}
		page, err := e.Page(ctx, view.View)
		if err != nil {
			return nil, err
		}
		out[view.ID] = transactions.SavedAnswer{SavedView: view, Answer: page.Answer}
	}
	return out, nil
}

func (e *example) groupOf(by transactions.By, r transactions.Row) transactions.Group {
	out := transactions.Group{ID: r.Day.Format(time.DateOnly), Day: r.Day, Total: kernel.Total{Amount: money.Zero("USD")}}
	switch by {
	case transactions.ByCategory, transactions.ByShop:
		if r.Flow == transactions.Moved {
			out.ID, out.Day = transactions.GroupTransfers, time.Time{}
			return out
		}
	}
	switch by {
	case transactions.ByCategory:
		out.ID, out.Name, out.Day = cmp.Or(r.CategoryID, transactions.None), r.Category, time.Time{}
	case transactions.ByShop:
		out.ID, out.Name, out.Day = cmp.Or(r.Payee, transactions.None), r.Payee, time.Time{}
	case transactions.ByAccount:
		out.ID, out.Name, out.Day = r.AccountID, r.Account, time.Time{}
	case transactions.ByAmount:
		out.ID, out.Day = transactions.GroupAll, time.Time{}
	default:
		if r.Day.After(e.today) {
			out.ID, out.Day = transactions.GroupLater, time.Time{}
		}
	}
	return out
}

func (e *example) answer(rows []transactions.Row, view transactions.View, from, to time.Time) transactions.Answer {
	spent, in := money.Zero("USD"), money.Zero("USD")
	for _, r := range rows {
		if amount, ok := e.counted(r); ok && amount.IsNegative() {
			spent.Amount -= amount.Amount
		} else if ok {
			in.Amount += amount.Amount
		}
	}
	out := transactions.Answer{Case: transactions.NothingListed, Span: transactions.SoFar, From: from, To: to, Count: len(rows)}
	out.Spent.Amount, out.In.Amount = spent, in
	switch {
	case from.IsZero():
		out.Span = transactions.Always
	case view.Time.Kind == transactions.Days:
		out.Span = transactions.Between
	case from.Month() != e.today.Month():
		out.Span = transactions.OneMonth
	}
	cases := [...]transactions.Case{transactions.Uncounted, transactions.OnlySpent, transactions.OnlyIn, transactions.SpentAndIn}
	if len(view.AccountIDs)+len(view.CategoryIDs) > 0 || view.Search+view.Shop+string(view.Flow)+string(view.State) != "" {
		cases = [...]transactions.Case{transactions.Found, transactions.FoundSpent, transactions.FoundIn, transactions.FoundBoth}
	}
	if len(rows) > 0 {
		which := 0
		if spent.IsPositive() {
			which = 1
		}
		if in.IsPositive() {
			which += 2
		}
		out.Case = cases[which]
		if slices.ContainsFunc(rows, func(r transactions.Row) bool { return r.Amount.Currency == "CHF" }) {
			out.Also, out.Missing = transactions.AlsoNoRate, []string{"CHF"}
		}
	}
	return out
}

func (e *example) find(id string) (transactions.Row, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if i := e.index(id); i >= 0 {
		return e.rows[i], nil
	}
	return transactions.Row{}, kernel.ErrNotFound
}

func (e *example) index(id string) int {
	return slices.IndexFunc(e.rows, func(r transactions.Row) bool { return r.ID == id })
}

// change does something to some records and tells the page.
func (e *example) change(refs []transactions.Ref, do func(*transactions.Row)) (kernel.Receipt, error) {
	e.mu.Lock()
	for _, ref := range refs {
		if i := e.index(ref.ID); i >= 0 {
			do(&e.rows[i])
			e.rows[i].Stamp += "1"
		}
	}
	e.rows = slices.DeleteFunc(e.rows, func(r transactions.Row) bool { return r.ID == "" })
	slices.SortStableFunc(e.rows, func(a, b transactions.Row) int { return b.Day.Compare(a.Day) })
	e.mu.Unlock()
	if e.commits != nil {
		e.commits.Set(e.commits.Peek() + 1)
	}
	return kernel.Receipt{Command: "example", Changes: make([]kernel.Change, 1)}, nil
}

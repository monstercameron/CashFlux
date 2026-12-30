// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
)

// askDays is how soon a bill is due when a page asks somebody to act on it.
const askDays = 7

// searchFrom is from how many items on a page offers a search.
const searchFrom = 10

// register is what the page is about: the records and the items as they are shown.
type register struct {
	records
	view  View
	items map[string]Item
}

// filtered reports whether the view leaves something out.
func (v View) filtered() bool {
	return v.AccountID != "" || v.BudgetID != "" || v.Kind != "" || strings.TrimSpace(v.Search) != ""
}

// shows reports whether an item passes the filters.
func (v View) shows(item Item) bool {
	switch {
	case v.Kind != "" && item.Kind != v.Kind, v.AccountID != "" && item.AccountID != v.AccountID && item.DebtID != v.AccountID:
		return false
	case v.BudgetID == NoBudget && (len(item.Budgets) > 0 || item.Kind == Income),
		v.BudgetID != "" && v.BudgetID != NoBudget && !slices.ContainsFunc(item.Budgets, func(b Choice) bool { return b.ID == v.BudgetID }):
		return false
	}
	wanted := strings.ToLower(strings.TrimSpace(v.Search))
	return wanted == "" || slices.ContainsFunc([]string{item.Name, item.Provider, item.Category, item.Account, item.Debt}, func(text string) bool {
		return strings.Contains(strings.ToLower(text), wanted)
	})
}

// shows reports whether a due passes the filters. A transaction that is entered for later and pays no
// item has no kind but income, and no budget.
func (b register) shows(d dues.Due) bool {
	if !b.view.filtered() {
		return true
	}
	item, ok := b.items[cmp.Or(d.ItemID, d.BillID)]
	if !ok {
		item = Item{Name: d.Name, AccountID: d.AccountID}
		if d.Amount.IsPositive() {
			item.Kind = Income
		}
		if b.view.BudgetID != "" {
			return false
		}
	}
	return b.view.shows(item)
}

// rows describes dues as a page shows them, without those that the filters leave out. The forecast
// says what is left after each day.
func (b register) rows(list []dues.Due, f dues.Forecast) ([]Due, error) {
	var out []Due
	for _, d := range list {
		if !b.shows(d) {
			continue
		}
		row, err := b.row(d)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	left := b.left(f)
	for i := range out {
		if last := i+1 == len(out) || !out[i+1].Day.Equal(out[i].Day); last && out[i].State != Overdue && out[i].State != Waiting {
			out[i].Left = left[out[i].Day]
		}
	}
	return out, nil
}

// left returns the balance of the days from today on. With a filter there is none, because the rows
// would not add up to it, and from the day of an amount without an exchange rate on neither, because
// it would be too high or too low.
func (b register) left(f dues.Forecast) map[time.Time]*money.Money {
	out := map[time.Time]*money.Money{}
	if b.view.filtered() || !f.Known || len(f.Start.Missing)+len(f.Overdrawn.Missing) > 0 {
		return out
	}
	for i, day := range f.Days {
		if slices.ContainsFunc(f.Events, func(d dues.Due) bool { return d.Value == nil && !d.Day.After(day.Day) }) {
			break
		}
		out[day.Day] = &f.Days[i].Amount
	}
	return out
}

// row adds to a due what a page needs to show it and to act on it.
func (b register) row(d dues.Due) (Due, error) {
	item := b.items[cmp.Or(d.ItemID, d.BillID)]
	account, known := b.Account(d.AccountID)
	out := Due{Due: d, Account: account.Name, Dearer: item.Risen > 0, TakenBack: b.unbooked.takenBack(d.ItemID, d.Named())}
	out.Matched = d.TransactionID != "" && b.Matched[billmatch.Key(d.ItemID, d.Named())] == d.TransactionID
	out.Movable = d.ItemID != "" && item.InUse() && (d.State == Open || d.State == Overdue) && !item.NextDue.IsZero() && d.Day.Equal(item.NextDue)
	if d.State == Open || d.State == Waiting || d.State == Overdue {
		switch {
		case d.ItemID == "":
			out.Way = PayTransfer
		case known && !account.Archived && account.Currency == d.Amount.Currency:
			out.Way = PayNow
		default:
			out.Way = PayAsk
		}
		byHand := !d.PaidByBiller && !d.PostsItself
		out.Ask = d.BillID != "" && (d.State == Overdue || byHand && d.State == Open && !d.Day.After(b.Today.AddDate(0, 0, askDays)))
	}
	if d.Paid == nil || d.Paid.Currency != d.Amount.Currency || d.State == Entered {
		return out, nil
	}
	paid, err := d.Paid.AbsChecked()
	if err != nil {
		return out, err
	}
	expected, err := d.Amount.AbsChecked()
	if err != nil {
		return out, err
	}
	if over, err := paid.Sub(expected); err != nil {
		return out, err
	} else if over.IsPositive() {
		out.Over = &over
	}
	return out, nil
}

// stretches splits what is ahead into what is late, what comes before the next income, and the rest,
// which starts with that income.
func (b register) stretches(f dues.Forecast) ([]Stretch, error) {
	listed, err := b.Listed(f.To)
	if err != nil {
		return nil, err
	}
	rows, err := b.rows(listed, f)
	if err != nil {
		return nil, err
	}
	late := Stretch{Kind: StretchLate, From: b.Today, To: b.Today}
	before, after := Stretch{Kind: StretchPlain, From: b.Today, To: f.To}, Stretch{Kind: StretchAfterIncome, To: f.To}
	if at := slices.IndexFunc(f.Events, func(d dues.Due) bool {
		return d.State == Open && d.Amount.IsPositive() && d.Day.After(b.Today)
	}); at >= 0 {
		before.Kind, before.Income, before.To, after.From = StretchUntilIncome, f.Events[at].Name, f.Events[at].Day, f.Events[at].Day
	}
	for _, d := range rows {
		to := &before
		if d.State == Overdue {
			to = &late
		} else if !after.From.IsZero() && !d.Day.Before(after.From) {
			to = &after
		}
		to.Dues = append(to.Dues, d)
	}
	var out []Stretch
	for _, s := range []Stretch{late, before, after} {
		// "Nothing to pay before then" is worth saying, unless it is only because of a filter.
		if len(s.Dues) == 0 && (s.Kind != StretchUntilIncome || b.view.filtered()) {
			continue
		}
		var paying []dues.Due
		for _, d := range s.Dues {
			if d.Amount.IsNegative() && !d.OutsideCash {
				paying = append(paying, d.Due)
				if d.BillID != "" && !d.PostsItself && !d.PaidByBiller {
					s.ByHand++
				}
			}
		}
		if _, s.ToPay, err = b.Sums(paying); err != nil {
			return nil, err
		}
		s.Count = len(paying)
		out = append(out, s)
	}
	return out, nil
}

// groups sorts the items by what they are, the largest first.
func (b register) groups(items []Item) ([]ItemGroup, error) {
	kinds := []Kind{Commitment, Subscription, DebtPayment, Income, Paused, Cancelled}
	byKind := map[Kind][]Item{}
	for _, item := range items {
		if !b.view.shows(item) {
			continue
		}
		kind := item.Kind
		switch {
		case !item.CancelledOn.IsZero():
			kind = Cancelled
		case item.Paused:
			kind = Paused
		}
		byKind[kind] = append(byKind[kind], item)
	}
	size := func(item Item) int64 {
		if item.Year == nil {
			return -1
		}
		abs, err := item.Year.AbsChecked()
		if err != nil {
			return 1<<63 - 1
		}
		return abs.Amount
	}
	var out []ItemGroup
	for _, kind := range kinds {
		group := ItemGroup{Kind: kind, Items: byKind[kind]}
		if len(group.Items) == 0 {
			continue
		}
		slices.SortStableFunc(group.Items, func(a, b Item) int { return cmp.Compare(size(b), size(a)) })
		sums := b.sums()
		for _, item := range group.Items {
			if item.InUse() && !item.counts() {
				continue
			}
			if err := sums.add(item); err != nil {
				return nil, err
			}
		}
		var err error
		group.Regular, err = sums.regular()
		if err != nil {
			return nil, err
		}
		out = append(out, group)
	}
	return out, nil
}

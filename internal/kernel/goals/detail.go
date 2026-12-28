// SPDX-License-Identifier: MIT

package goals

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/tasksort"
)

const (
	mostEntries = 12
	mostAhead   = 120
)

func (s service) Goal(ctx context.Context, goalID string) (Goal, error) {
	return ask(ctx, s, func(in look) (Goal, error) {
		i := slices.IndexFunc(in.All, func(g domain.Goal) bool { return g.ID == goalID })
		if i < 0 {
			return Goal{}, fmt.Errorf("%w (goal %q)", kernel.ErrNotFound, goalID)
		}
		return in.detail(in.All[i])
	})
}

func (in look) detail(goal domain.Goal) (Goal, error) {
	out := Goal{Today: in.Today, CanEdit: in.canEdit}
	var err error
	if out.Row, err = in.row(goal); err != nil {
		return out, err
	}
	if out.Pays != nil && out.Bills != nil && out.Bills.IsPositive() && out.Monthly != nil {
		if extra := out.Monthly.Amount - out.Bills.Amount; extra > 0 {
			out.Extra = ptr(money.New(extra, out.Monthly.Currency))
		}
	}
	stamp, err := kernel.StampOf(in.r, kernel.Goals, goal.ID)
	if err != nil {
		return out, err
	}
	out.Form = formOf(goal, stamp)
	if err := in.names(goal, &out); err != nil {
		return out, err
	}
	if out.Standing == Paused {
		out.PausedUntil = dateutil.CalendarDayUTC(goal.PausedUntil)
	}
	if out.Standing == Finished {
		out.FinishedOn = goal.FinishedOn
	}
	in.steps(goal, &out)
	if !goal.IsFinancial() {
		return out, nil
	}
	if out.Concern, err = in.concern(goal); err != nil {
		return out, err
	}
	in.where(goal, &out)
	g, _ := in.Goal(goal.ID)
	if out.Pays == nil {
		if out.Entries, err = in.entries(goal); err != nil {
			return out, err
		}
		if out.Holders, err = in.holders(g); err != nil {
			return out, err
		}
	} else {
		out.Entries = in.payments(g.Goal)
	}
	if !g.Known() {
		return out, nil
	}
	return out, in.outlook(g, &out)
}

// names fills in what the ids of a goal stand for.
func (in look) names(goal domain.Goal, out *Goal) error {
	out.Account = in.accountName(goal.AccountID)
	if !shared(goal) {
		member, _, err := kernel.Get(in.r, kernel.Members, goal.OwnerID)
		if err != nil {
			return err
		}
		out.Owner = member.Name
	}
	if goal.CategoryID != "" {
		category, _, err := kernel.Get(in.r, kernel.Categories, goal.CategoryID)
		if err != nil {
			return err
		}
		out.Category = category.Name
	}
	if id := billOf(goal); id != "" {
		item, _ := in.Item(id)
		out.Bill = &Choice{ID: id, Name: cmp.Or(item.Label, goal.Name)}
	}
	budgets, err := kernelread.HeldBudgets(in.r)
	if err != nil {
		return err
	}
	for _, b := range budgets {
		if b.LinkedGoalID == goal.ID || slices.Contains(goal.BudgetIDs, b.ID) {
			out.Budgets = append(out.Budgets, Choice{ID: b.ID, Name: b.Name})
		}
	}
	byName(out.Budgets)
	return nil
}

func (in look) steps(goal domain.Goal, out *Goal) {
	for _, t := range tasksort.Order(goals.LinkedTasks(in.tasks, goal.ID)) {
		done := t.Status == domain.StatusDone
		if !done {
			out.OpenSteps++
		}
		if out.Measure == Steps {
			out.Steps = append(out.Steps, Step{TaskID: t.ID, Title: t.Title, Done: done})
		}
	}
}

// where lists the places the money of a goal is in.
func (in look) where(goal domain.Goal, out *Goal) {
	if out.Pays != nil {
		return // What was paid off is in no place.
	}
	for _, a := range goal.Allocations {
		if a.Amount.IsPositive() {
			out.Places = append(out.Places, Held{AccountID: a.AccountID, Account: in.accountName(a.AccountID), Amount: a.Amount})
		}
	}
	slices.SortFunc(out.Places, func(a, b Held) int {
		return cmp.Or(cmp.Compare(a.Account, b.Account), cmp.Compare(a.AccountID, b.AccountID))
	})
	if loose := inPlace(goal, ""); loose.IsPositive() {
		out.Loose = &loose
		out.Places = append(out.Places, Held{Amount: loose})
	}
}

// holders lists the accounts that can hold money for a goal, the likeliest first.
func (in look) holders(g goalplan.Goal) ([]Holder, error) {
	accounts, err := in.likeliest(g)
	if err != nil {
		return nil, err
	}
	var out []Holder
	for _, a := range accounts {
		holder := Holder{AccountID: a.ID, Account: a.Name, Free: a.Free}
		if g.Known() {
			for _, amount := range []struct {
				of money.Money
				to **money.Money
			}{{g.Needs, &holder.Month}, {g.ToGo, &holder.Left}} {
				if converted, err := in.Rates.Convert(amount.of, a.Currency); err == nil && converted.IsPositive() {
					*amount.to = &converted
				}
			}
		}
		out = append(out, holder)
	}
	return out, nil
}

// likeliest returns the accounts that can hold money for a goal: its usual one, then the one with
// most of it, then by what is free, most first.
func (in look) likeliest(g goalplan.Goal) ([]saving.Account, error) {
	value := func(amount money.Money) (int64, error) {
		converted, err := in.Value(amount)
		if err != nil || converted == nil {
			return -1, err // nobody can say how much that is, so it comes after nothing
		}
		return converted.Amount, nil
	}
	accounts := in.Holders()
	free, has := map[string]int64{}, map[string]int64{}
	most, mostOf := int64(0), ""
	for _, a := range accounts {
		var err error
		if free[a.ID], err = value(a.Free); err != nil {
			return nil, err
		}
		if has[a.ID], err = value(inPlace(g.Goal, a.ID)); err != nil {
			return nil, err
		}
		if has[a.ID] > most {
			most, mostOf = has[a.ID], a.ID
		}
	}
	rank := func(a saving.Account) int {
		switch a.ID {
		case g.AccountID:
			return 0
		case mostOf:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(accounts, func(a, b saving.Account) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(free[b.ID], free[a.ID]))
	})
	return accounts, nil
}

// outlook fills in what a goal gets, when it is reached, and how it came to where it is.
func (in look) outlook(g goalplan.Goal, out *Goal) error {
	if left, err := g.TargetAmount.Sub(g.Have); err != nil {
		return err
	} else if left.IsPositive() {
		out.Left = &left
	} else if left.IsNegative() {
		over, err := left.NegChecked()
		if err != nil {
			return err
		}
		out.Over = &over
	}
	var err error
	if out.Past, err = in.past(g); err != nil {
		return err
	}
	if out.MonthsMet, out.Months, err = in.monthsMet(g); err != nil {
		return err
	}
	path, err := in.going(g)
	if err != nil {
		return err
	}
	out.Ahead = in.days(g, path)
	if out.Standing != Behind {
		return nil
	}
	needs, gets := in.needs(g)
	out.Free = &gets
	monthly := needs.Amount
	if in.spentLast(g) { // what was set aside this month comes on top of what is missing
		if monthly, err = money.Add(monthly, max(g.Aside.Amount, 0)); err != nil {
			return err
		}
	}
	needed, err := in.pathOf(g, monthly)
	out.Needed = in.days(g, needed)
	return err
}

// days turns a path into the balances to draw, starting today.
func (in look) days(g goalplan.Goal, p path) []DayAmount {
	if !p.reached {
		return nil
	}
	code := g.TargetAmount.Currency
	out := []DayAmount{{Day: in.Today, Amount: g.Have}}
	for month := dateutil.MonthStart(in.Today); month.Before(p.from); month = dateutil.AddMonths(month, 1) {
		out = append(out, DayAmount{Day: monthEnd(month), Amount: g.Have})
	}
	for i, balance := range p.balances {
		out = append(out, DayAmount{Day: monthEnd(dateutil.AddMonths(p.from, i)), Amount: money.New(balance, code)})
	}
	return out[:min(len(out), mostAhead+1)]
}

// entries returns what was set aside and what left the goal, latest first.
func (in look) entries(goal domain.Goal) ([]Entry, error) {
	type dated struct {
		Entry
		order int
	}
	var all []dated
	for i, c := range goal.Contributions {
		kind := EntryAside
		switch {
		case c.RoundUp:
			kind = EntryRoundUp
		case c.ID == "":
			kind = EntryBefore
		}
		has := inPlace(goal, c.AccountID)
		all = append(all, dated{Entry{
			ID: idOf(c), Kind: kind, Day: dateutil.CalendarDayUTC(c.At), Account: in.accountName(c.AccountID), Amount: c.Amount,
			CanTakeBack: !goal.Archived && c.Amount.IsPositive() && has.Currency == c.Amount.Currency && has.Amount >= c.Amount.Amount,
		}, i})
	}
	kinds := map[domain.GoalMoveKind]EntryKind{domain.GoalMoveOut: EntryOut, domain.GoalMoveSpent: EntrySpent, domain.GoalMoveBack: EntryBack}
	for i, m := range goal.Moves {
		kind, shown := kinds[m.Kind]
		if !shown {
			continue // the goal has as much as before
		}
		amount := m.Amount
		if kind != EntryBack {
			var err error
			if amount, err = amount.NegChecked(); err != nil {
				return nil, err
			}
		}
		all = append(all, dated{Entry{ID: cmp.Or(m.ID, fmt.Sprintf("move-%d-%s-%s", i, m.Kind, m.TransactionID)), Kind: kind,
			Day: m.Day, Account: in.accountName(m.AccountID), Payee: m.Payee, Amount: amount}, i})
	}
	slices.SortStableFunc(all, func(a, b dated) int { return cmp.Or(b.Day.Compare(a.Day), cmp.Compare(b.order, a.order)) })
	var out []Entry
	for _, e := range all[:min(len(all), mostEntries)] {
		out = append(out, e.Entry)
	}
	return out, nil
}

func monthOf(m domain.GoalMonthTotal) time.Time {
	day, err := time.Parse("2006-01", m.Month)
	if err != nil {
		return time.Time{}
	}
	return day
}

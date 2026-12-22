// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

func (e *example) Goal(_ context.Context, id string) (goals.Goal, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	g, err := e.goal(id)
	if err != nil {
		return goals.Goal{}, err
	}
	have, known := e.has(g)
	monthly, open := e.part(g)
	members, categories := exampleNames()
	out := goals.Goal{
		Row: e.row(g), Today: exampleToday, CanEdit: true, Form: goals.Form{Draft: g.Draft, Stamp: "1"}, Bill: g.bill, Entries: slices.Clone(g.entries), Steps: g.steps,
		Owner: named(members, g.OwnerID), Category: named(categories, g.CategoryID), Account: e.account(g.AccountID).name, PausedUntil: g.paused, FinishedOn: g.finished, Concern: e.concern(g),
	}
	if g.ID == "japan" {
		out.OpenSteps, out.MonthsMet, out.Months, out.Budgets = 3, 4, 5, []goals.Choice{{ID: "travel-budget", Name: "Travel"}}
	}
	if g.Measure != goals.Money {
		return out, nil
	}
	for _, a := range e.accounts {
		if amount := g.held[a.id]; amount > 0 {
			out.Places = append(out.Places, goals.Held{AccountID: a.id, Account: a.name, Amount: *amountOf(amount, a.currency)})
		}
		holder := goals.Holder{AccountID: a.id, Account: a.name, Free: *amountOf(e.free(a), a.currency)}
		if minor, ok := convert(open, g.Currency, a.currency); ok && minor > 0 {
			holder.Month = amountOf(minor, a.currency)
		}
		if minor, ok := convert(g.Target.Amount-have, g.Currency, a.currency); ok && known && minor > 0 {
			holder.Left = amountOf(minor, a.currency)
		}
		out.Holders = append(out.Holders, holder)
	}
	slices.SortStableFunc(out.Holders, func(a, b goals.Holder) int {
		if a.AccountID == g.AccountID {
			return -1
		}
		return map[bool]int{true: 1}[b.AccountID == g.AccountID]
	})
	if loose := g.held[""]; loose > 0 {
		out.Loose = amountOf(loose, g.Currency)
		out.Places = append(out.Places, goals.Held{Amount: *out.Loose})
	}
	if left := g.Target.Amount - have; known && left > 0 {
		out.Left = amountOf(left, g.Currency)
	} else if known && left < 0 {
		out.Over = amountOf(-left, g.Currency)
	}
	if monthly > 0 {
		out.Monthly = amountOf(monthly, g.Currency)
		out.Finish = finishIn(out.Left, monthly, exampleToday)
	}
	if out.Standing == goals.Behind {
		out.Free = usd(exampleKitchenFree)
		out.Needed = line(have, monthly, g.Target.Amount, g.Currency)
		out.Finish = finishIn(out.Left, exampleKitchenFree, exampleToday)
		monthly = exampleKitchenFree
	}
	for i := range int64(5) {
		out.Past = append(out.Past, goals.DayAmount{Day: exampleDay(2026, time.August+time.Month(i), 31-int(i%2)), Amount: *amountOf(have*(i+3)/8, g.Currency)})
	}
	out.Past = append(out.Past[:4], goals.DayAmount{Day: exampleToday, Amount: *amountOf(have, g.Currency)})
	if monthly > 0 && out.Left != nil {
		out.Ahead = line(have, monthly, g.Target.Amount, g.Currency)
	}
	return out, nil
}

func named(all []goals.Choice, id string) string {
	for _, c := range all {
		if c.ID == id {
			return c.Name
		}
	}
	return ""
}

func line(have, monthly, target int64, currency string) []goals.DayAmount {
	out := []goals.DayAmount{{Day: exampleToday, Amount: *amountOf(have, currency)}}
	for month := 1; have < target && month <= 120; month++ {
		have = min(have+monthly, target)
		out = append(out, goals.DayAmount{Day: exampleDay(2026, time.December+time.Month(month), 0), Amount: *amountOf(have, currency)})
	}
	return out
}

func finishIn(left *money.Money, monthly int64, from time.Time) time.Time {
	if left == nil || monthly <= 0 {
		return time.Time{}
	}
	return exampleDay(from.Year(), from.Month(), 1).AddDate(0, int((left.Amount+monthly-1)/monthly)-1, 0)
}

func (e *example) Proposal(_ context.Context, ask goals.ProposalAsk) (goals.Proposal, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := goals.Proposal{Case: goals.ProposalFree, Plan: goals.Plan{ID: ask.ID}}
	left := map[string]int64{}
	var free, total int64
	for _, a := range e.accounts {
		left[a.id] = e.free(a)
		inBase, _ := convert(left[a.id], a.currency, "USD")
		free += inBase
	}
	for _, g := range e.goals {
		standing := e.standing(g)
		if g.Measure != goals.Money || standing == goals.Reached || standing == goals.Finished || standing == goals.Paused || standing == goals.Unknown {
			continue
		}
		have, _ := e.has(g)
		_, open := e.part(g)
		a := e.account(g.AccountID)
		row := goals.Proposed{GoalID: g.ID, Goal: g.Name, AccountID: a.id, Account: a.name, Currency: a.currency, ToGo: amountOf(g.Target.Amount-have, g.Currency)}
		if typed, ok := ask.Amounts[g.ID]; ok {
			row.Amount = typed
		} else if amount, _ := convert(open, g.Currency, a.currency); amount > 0 {
			row.Less = amount > left[a.id]
			row.Amount = amountOf(min(amount, left[a.id]), a.currency)
		}
		if row.Amount != nil {
			left[a.id] -= row.Amount.Amount
			inBase, _ := convert(row.Amount.Amount, a.currency, "USD")
			total += inBase
			out.Plan.Parts = append(out.Plan.Parts, goals.PlanPart{GoalID: g.ID, AccountID: a.id, Amount: *row.Amount})
		}
		out.Rows = append(out.Rows, row)
	}
	if e.rule.On && e.jar > 0 {
		out.RoundUp = &goals.RoundUp{GoalID: "japan", Goal: "Japan trip", Amount: *usd(e.jar), Included: !ask.WithoutRoundUps}
		if out.RoundUp.Included {
			total += e.jar
			out.Plan.RoundUp = usd(e.jar)
		}
	}
	out.Free, out.Total, out.Lacking = kernel.Total{Amount: *usd(free)}, kernel.Total{Amount: *usd(total)}, kernel.Total{Amount: *usd(max(total-free, 0))}
	return out, nil
}

// change runs a command on a goal and lets the page read again.
func (e *example) change(id string, do func(*exampleGoal) error) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	g, err := e.goal(id)
	if err == nil {
		err = do(g)
	}
	if err == nil && e.refresh != nil {
		e.refresh()
	}
	return kernel.Receipt{}, err
}

func refuse(field, code string, args ...any) error {
	return &kernel.InvalidError{Problems: []kernel.Problem{{Field: field, Code: code, Args: args}}}
}

func (e *example) put(g *exampleGoal, account string, amount int64, kind goals.EntryKind, day time.Time) {
	if g.held == nil {
		g.held = map[string]int64{}
	}
	g.held[account] += amount
	inGoal := amount
	if account != "" {
		inGoal, _ = convert(amount, e.account(account).currency, g.Currency)
	}
	g.since += inGoal
	g.entries = slices.Insert(g.entries, 0, goals.Entry{ID: kernel.NewID(), Kind: kind, Day: day, Account: e.account(account).name, Amount: *amountOf(inGoal, g.Currency), CanTakeBack: amount > 0})
}

func (e *example) SetAsideAll(_ context.Context, plan goals.Plan) (kernel.Receipt, error) {
	for _, part := range plan.Parts {
		if _, err := e.change(part.GoalID, func(g *exampleGoal) error {
			e.put(g, part.AccountID, part.Amount.Amount, goals.EntryAside, exampleToday)
			return nil
		}); err != nil {
			return kernel.Receipt{}, err
		}
	}
	if plan.RoundUp == nil {
		return kernel.Receipt{}, nil
	}
	return e.change("japan", func(g *exampleGoal) error {
		e.put(g, savings, e.jar, goals.EntryRoundUp, exampleToday)
		e.jar = 0
		return nil
	})
}

func (e *example) SetAside(_ context.Context, a goals.SetAside) (goals.Aside, error) {
	receipt, err := e.change(a.GoalID, func(g *exampleGoal) error {
		if a.Amount == nil || !a.Amount.IsPositive() {
			return refuse("amount", goals.ProblemEmpty)
		}
		to := e.account(a.AccountID)
		if from := e.account(a.FromID); a.FromID != "" {
			from.balance -= a.Amount.Amount
			to.balance += a.Amount.Amount
		} else if can := to.balance - e.asideIn(to.id); a.AccountID != "" && a.Amount.Amount > can {
			return refuse("amount", goals.ProblemTooMuch, to.name, *amountOf(max(can, 0), to.currency))
		}
		e.put(g, a.AccountID, a.Amount.Amount, goals.EntryAside, a.Day)
		return nil
	})
	return goals.Aside{Receipt: receipt}, err
}

func (e *example) PreviewSetAside(_ context.Context, a goals.SetAside) ([]goals.AccountAfter, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	from, to := e.account(a.FromID), e.account(a.AccountID)
	if a.Amount == nil || from.id == "" || to.id == "" || from == to {
		return nil, nil
	}
	leaves, _ := convert(a.Amount.Amount, to.currency, from.currency)
	return []goals.AccountAfter{
		{Name: from.name, Before: *amountOf(from.balance, from.currency), After: *amountOf(from.balance-leaves, from.currency)},
		{Name: to.name, Before: *amountOf(to.balance, to.currency), After: *amountOf(to.balance+a.Amount.Amount, to.currency)},
	}, nil
}

func (e *example) TakeOut(_ context.Context, t goals.TakeOut) (kernel.Receipt, error) {
	return e.change(t.GoalID, func(g *exampleGoal) error {
		if t.Amount == nil || !t.Amount.IsPositive() {
			return refuse("amount", goals.ProblemEmpty)
		}
		if has := g.held[t.AccountID]; t.Amount.Amount > has {
			return refuse("amount", goals.ProblemHasLess, *amountOf(has, t.Amount.Currency))
		}
		e.put(g, t.AccountID, -t.Amount.Amount, goals.EntryOut, exampleToday)
		return nil
	})
}

func (e *example) Locate(_ context.Context, l goals.Locate) (kernel.Receipt, error) {
	return e.change(l.GoalID, func(g *exampleGoal) error {
		if l.Amount == nil || !l.Amount.IsPositive() {
			return refuse("amount", goals.ProblemEmpty)
		}
		converted, _ := convert(l.Amount.Amount, g.Currency, e.account(l.AccountID).currency)
		g.held[""] -= l.Amount.Amount
		g.held[l.AccountID] += converted
		return nil
	})
}

func (e *example) TakeBack(_ context.Context, goalID, entryID string) (kernel.Receipt, error) {
	return e.change(goalID, func(g *exampleGoal) error {
		i := slices.IndexFunc(g.entries, func(x goals.Entry) bool { return x.ID == entryID })
		if i < 0 {
			return kernel.ErrNotFound
		}
		for _, a := range e.accounts {
			if a.name == g.entries[i].Account {
				g.held[a.id] -= g.entries[i].Amount.Amount
			}
		}
		g.entries = slices.Delete(g.entries, i, i+1)
		return nil
	})
}

// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Example answers with made-up records, so that the page can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer.
//
// Its figures are plausible and simpler than the kernel's. It must not be taken for a model of them.
func Example() goals.API {
	return &example{accounts: exampleAccounts(), goals: exampleGoals(), rule: goals.RoundUpRule{On: true, GoalID: "japan"}, jar: 637}
}

type example struct {
	mu       sync.Mutex
	accounts []*exampleAccount
	goals    []*exampleGoal
	rule     goals.RoundUpRule
	jar      int64 // of round-ups, in cents
	refresh  func()
}

// exampleKitchenFree is what is left in a month for the one goal that needs too much.
const exampleKitchenFree = 41_000

// convert knows euros at 1.08 and nothing about francs.
func convert(amount int64, from, to string) (int64, bool) {
	switch {
	case from == to:
		return amount, true
	case from == "EUR" && to == "USD":
		return amount * 108 / 100, true
	case from == "USD" && to == "EUR":
		return amount * 100 / 108, true
	}
	return 0, false
}

func (e *example) account(id string) *exampleAccount {
	i := slices.IndexFunc(e.accounts, func(a *exampleAccount) bool { return a.id == id })
	if i < 0 {
		return &exampleAccount{}
	}
	return e.accounts[i]
}

func (e *example) goal(id string) (*exampleGoal, error) {
	if i := slices.IndexFunc(e.goals, func(g *exampleGoal) bool { return g.ID == id }); i >= 0 {
		return e.goals[i], nil
	}
	return nil, kernel.ErrNotFound
}

// has returns what is set aside for a goal in its currency, and whether that is known.
func (e *example) has(g *exampleGoal) (int64, bool) {
	var sum int64
	for place, amount := range g.held {
		if place != "" {
			converted, ok := convert(amount, e.account(place).currency, g.Currency)
			if !ok {
				return 0, false
			}
			amount = converted
		}
		sum += amount
	}
	return sum, true
}

// asideIn returns what all goals have in an account.
func (e *example) asideIn(account string) (sum int64) {
	for _, g := range e.goals {
		sum += g.held[account]
	}
	return sum
}

func (e *example) free(a *exampleAccount) int64 { return max(a.balance-a.bills-e.asideIn(a.id), 0) }

// part returns the month's part of a goal and what is still missing of it.
func (e *example) part(g *exampleGoal) (monthly, open int64) {
	have, known := e.has(g)
	if g.Measure != goals.Money || !known || (g.Monthly == nil && g.Day.IsZero()) {
		return 0, 0
	}
	missing := max(g.Target.Amount-(have-g.since), 0)
	if monthly = missing; g.Monthly != nil {
		monthly = min(missing, g.Monthly.Amount)
	} else if months := int64(monthsUntil(g.Day)); months > 1 {
		monthly = (missing + months - 1) / months
	}
	return monthly, min(max(monthly-g.since, 0), max(g.Target.Amount-have, 0))
}

func monthsUntil(day time.Time) (months int) {
	for first := exampleDay(2026, 12, 1); first.Before(day); first = first.AddDate(0, 1, 0) {
		months++
	}
	return months
}

func (e *example) standing(g *exampleGoal) goals.Standing {
	have, known := e.has(g)
	monthly, _ := e.part(g)
	done := g.done > 0 && (g.Count == nil || g.done >= *g.Count)
	switch {
	case !g.finished.IsZero():
		return goals.Finished
	case !known:
		return goals.Unknown
	case g.Measure == goals.Money && have >= g.Target.Amount, g.Measure != goals.Money && done:
		return goals.Reached
	case !g.paused.IsZero():
		return goals.Paused
	case g.Day.IsZero():
		return goals.NoDay
	case g.Day.Before(exampleToday):
		return goals.Late
	case g.ID == "kitchen" && monthly > exampleKitchenFree:
		return goals.Behind
	}
	return goals.OnTrack
}

func (e *example) row(g *exampleGoal) goals.Row {
	row := goals.Row{ID: g.ID, Name: g.Name, Measure: g.Measure, Standing: e.standing(g), Day: g.Day, Done: g.done, Count: 1}
	if g.Measure == goals.Money {
		row.Target, row.Count = g.Target, 0
		have, known := e.has(g)
		if known {
			row.Have, row.Percent = amountOf(have, g.Currency), int(min(have*100/g.Target.Amount, 100))
		} else {
			row.Missing = []string{g.Currency}
		}
		if row.Standing == goals.OnTrack || row.Standing == goals.Behind {
			row.Expected = expected(g)
		}
		row.Since = exampleSince[g.ID]
		if monthly, _ := e.part(g); monthly > 0 && row.Standing != goals.Reached && row.Standing != goals.Finished {
			row.Monthly, row.Finish = amountOf(monthly, g.Currency), e.ends(g, monthly)
		}
	}
	if g.Measure == goals.Steps {
		row.Count = len(g.steps)
		for _, step := range g.steps {
			if step.Done {
				row.Done++
			}
		}
	}
	if g.Count != nil {
		row.Count = *g.Count
	}
	if g.Measure != goals.Money {
		row.Percent = row.Done * 100 / max(row.Count, 1)
	}
	row.Reading = e.reading(g, row)
	return row
}

func (e *example) reading(g *exampleGoal, row goals.Row) goals.Reading {
	have, _ := e.has(g)
	monthly, open := e.part(g)
	amount := func(kind goals.ReadingKind, minor int64) goals.Reading {
		return goals.Reading{Kind: kind, Amount: *amountOf(minor, g.Currency)}
	}
	switch {
	case row.Standing == goals.Finished:
		return goals.Reading{Kind: goals.ReadsFinished, Day: g.finished}
	case row.Standing == goals.Paused:
		return goals.Reading{Kind: goals.ReadsUntil, Day: g.paused}
	case row.Standing == goals.Reached:
		return goals.Reading{Kind: goals.ReadsReached}
	case g.streak > 1:
		return goals.Reading{Kind: goals.ReadsStreak, Count: g.streak}
	case g.Measure != goals.Money || row.Standing == goals.Unknown:
		return goals.Reading{Kind: goals.ReadsOpen}
	case row.Standing == goals.Late:
		return amount(goals.ReadsShort, g.Target.Amount-have)
	case row.Standing == goals.Behind:
		return amount(goals.ReadsLacks, monthly-exampleKitchenFree)
	case monthly == 0:
		return amount(goals.ReadsToGo, g.Target.Amount-have)
	case open == 0:
		return goals.Reading{Kind: goals.ReadsDone}
	}
	return amount(goals.ReadsMonth, open)
}

func amountOf(minor int64, currency string) *money.Money {
	return &money.Money{Amount: minor, Currency: currency}
}

func (e *example) Page(ctx context.Context, view goals.View) (goals.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	commits := design.Use(ctx).Commits // what the kernel would raise after a command
	e.refresh = func() { commits.Update(func(n uint64) uint64 { return n + 1 }) }
	members, _ := exampleNames()
	page := goals.Page{Today: exampleToday, CanEdit: true, CanSetAside: true, CanOrder: true, Members: members}
	groups := map[goals.GroupKind][]goals.Row{}
	kinds := map[goals.Standing]goals.GroupKind{
		goals.Late: goals.LookGroup, goals.Behind: goals.LookGroup, goals.Unknown: goals.LookGroup, goals.OnTrack: goals.TrackGroup, goals.NoDay: goals.NoDayGroup,
		goals.Paused: goals.PausedGroup, goals.Reached: goals.ReachedGroup, goals.Finished: goals.FinishedGroup,
	}
	var shown []*exampleGoal
	for _, g := range e.goals {
		mine := view.MemberID == "" || g.OwnerID == view.MemberID || view.MemberID == goals.Household && g.OwnerID == goals.Shared
		if _, there := g.held[view.AccountID]; !mine || view.AccountID != "" && !there {
			continue
		}
		page.HasFinished = page.HasFinished || !g.finished.IsZero()
		if !g.finished.IsZero() && !view.Finished {
			continue
		}
		shown = append(shown, g)
		row := e.row(g)
		groups[kinds[row.Standing]] = append(groups[kinds[row.Standing]], row)
	}
	for _, kind := range []goals.GroupKind{goals.LookGroup, goals.TrackGroup, goals.NoDayGroup, goals.PausedGroup, goals.ReachedGroup, goals.FinishedGroup} {
		if len(groups[kind]) > 0 {
			page.Groups = append(page.Groups, goals.Group{Kind: kind, Rows: groups[kind]})
		}
	}
	page.Places = e.places(shown, view.AccountID)
	page.Opening, page.Concerns = e.opening(shown, view), e.concerns(shown)
	return page, nil
}

func (e *example) opening(shown []*exampleGoal, view goals.View) *goals.Opening {
	if len(shown) == 0 {
		return nil
	}
	if view.AccountID != "" {
		a := e.account(view.AccountID)
		out := &goals.Opening{Case: goals.InAccount, Account: a.name, Amount: kernel.Total{Amount: *amountOf(e.asideIn(a.id), a.currency)}, Free: *amountOf(e.free(a), a.currency), Balance: *amountOf(a.balance, a.currency)}
		if e.asideIn(a.id) > a.balance {
			out.Case = goals.OverAccount
		}
		return out
	}
	out := &goals.Opening{Case: goals.Open, Amount: kernel.Total{Amount: *usd(0)}}
	members, _ := exampleNames()
	for _, m := range members {
		if m.ID == view.MemberID {
			out.Member = m.Name
		}
	}
	for _, a := range e.accounts {
		inBase, _ := convert(e.free(a), a.currency, "USD")
		out.Free.Amount += inBase
	}
	out.Free.Currency = "USD"
	out.Spendable = *usd(max(0, out.Free.Amount-e.asked()))
	var since int64
	for _, g := range shown {
		_, open := e.part(g)
		if standing := e.standing(g); standing == goals.Paused || standing == goals.Finished {
			open = 0
		} else if standing == goals.Unknown {
			out.Amount.Missing = []string{g.Currency}
		}
		inBase, _ := convert(open, g.Currency, "USD")
		out.Amount.Amount.Amount += inBase
		aside, _ := convert(g.since, g.Currency, "USD")
		since += aside
	}
	switch {
	case out.Amount.Amount.IsZero():
		out.Case, out.Amount.Amount = goals.Done, *usd(since)
	case since > 0:
		out.Case = goals.Partly
	}
	return out
}

// asked is what the goals of everybody still ask for this month.
func (e *example) asked() int64 {
	var sum int64
	for _, g := range e.goals {
		if standing := e.standing(g); standing != goals.Paused && standing != goals.Finished {
			_, open := e.part(g)
			inBase, _ := convert(open, g.Currency, "USD")
			sum += inBase
		}
	}
	return sum
}

func (e *example) concerns(shown []*exampleGoal) []goals.Concern {
	var out []goals.Concern
	for _, g := range shown {
		if c := e.concern(g); c != nil {
			out = append(out, *c)
		}
	}
	if a := e.account(club); e.asideIn(club) > a.balance {
		out = slices.Insert(out, min(1, len(out)), goals.Concern{Kind: goals.ConcernOverbooked, AccountID: club, Account: a.name, Amount: *usd(e.asideIn(club)), Free: *usd(a.balance)})
	}
	return out[:min(len(out), 3)]
}

func (e *example) concern(g *exampleGoal) *goals.Concern {
	have, _ := e.has(g)
	monthly, _ := e.part(g)
	switch e.standing(g) {
	case goals.Late:
		return &goals.Concern{Kind: goals.ConcernLate, GoalID: g.ID, Goal: g.Name, Day: g.Day, NewDay: exampleDay(2027, 1, 31), Amount: *amountOf(g.Target.Amount-have, g.Currency)}
	case goals.Behind:
		return &goals.Concern{Kind: goals.ConcernBehind, GoalID: g.ID, Goal: g.Name, Day: g.Day, Amount: *amountOf(monthly, g.Currency), Free: *usd(exampleKitchenFree)}
	}
	return nil
}

func (e *example) places(shown []*exampleGoal, only string) []goals.Place {
	var out []goals.Place
	for _, a := range append(slices.Clone(e.accounts), &exampleAccount{currency: "USD"}) {
		place := goals.Place{AccountID: a.id, Account: a.name, Amount: kernel.Total{Amount: money.Zero(a.currency)}}
		for _, g := range shown {
			if amount := g.held[a.id]; amount > 0 && (only == "" || only == a.id) {
				place.Amount.Amount.Amount += amount
				place.Goals = append(place.Goals, goals.Share{GoalID: g.ID, Goal: g.Name, Amount: *amountOf(amount, a.currency)})
			}
		}
		if a.id != "" {
			place.Free = amountOf(e.free(a), a.currency)
			if over := e.asideIn(a.id) - a.balance; over > 0 {
				place.Over = amountOf(over, a.currency)
			}
		}
		if len(place.Goals) > 0 {
			out = append(out, place)
		}
	}
	return out
}

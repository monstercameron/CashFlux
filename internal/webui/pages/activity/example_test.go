// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package activity_test

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
)

// newExample answers with made-up records, among them every state and every maker a change can have.
// Undoing works in its own memory.
func newExample() activity.API { return &example{changes: exampleChanges()} }

type example struct {
	mu      sync.Mutex
	changes []*exampleChange
	undone  int
}

func (e *example) find(id string) (*exampleChange, error) {
	i := slices.IndexFunc(e.changes, func(c *exampleChange) bool { return c.Change.ID == id })
	if i < 0 {
		return nil, kernel.ErrNotFound
	}
	return e.changes[i], nil
}

// brief is a change as lists show it.
func (c *exampleChange) brief() activity.Change {
	out := c.Change
	out.Fields, out.FieldCount = c.Fields[:min(1, len(c.Fields))], len(c.Fields)
	return out
}

func (e *example) Page(_ context.Context, view activity.View) (activity.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	page := activity.Page{Today: exampleToday, CanEdit: true, Members: []activity.Person{exampleYou, exampleAlex, exampleMia}}
	page.Opening = e.opening(view)
	page.Lately = e.lately(view)
	limit := cmp.Or(view.Limit, 12)
	for _, c := range e.changes {
		if !c.matches(view) {
			continue
		}
		page.Matching++
		last := len(page.Days) - 1
		switch sameDay := last >= 0 && page.Days[last].Day.Equal(c.Change.Day); {
		case sameDay:
			page.Days[last].Changes = append(page.Days[last].Changes, c.brief())
		case page.Matching > limit:
			page.HasOlder = true
		default:
			page.Days = append(page.Days, activity.Day{Day: c.Change.Day, Changes: []activity.Change{c.brief()}})
		}
	}
	return page, nil
}

// lately counts what the list shows for each of the last 28 days.
func (e *example) lately(view activity.View) []activity.DayCount {
	out := make([]activity.DayCount, 28)
	view.Days = 0
	for i := range out {
		view.Day = exampleToday.AddDate(0, 0, i-27)
		out[i].Day = view.Day
		for _, c := range e.changes {
			if c.matches(view) {
				out[i].Count++
				if c.Change.By.You {
					out[i].Mine++
				}
			}
		}
	}
	return out
}

// concerns reports that a change belongs to the member and the record of a view.
func (c *exampleChange) concerns(view activity.View) bool {
	return (view.MemberID == "" || c.Change.By.ID == view.MemberID) &&
		(view.Record.ID == "" || strings.EqualFold(c.Change.Name, view.Record.ID))
}

func (c *exampleChange) matches(view activity.View) bool {
	groups := map[activity.Kind]activity.Group{activity.Rule: activity.Categories, activity.Member: activity.Household, activity.Setting: activity.Household}
	group := cmp.Or(groups[c.Change.Kind], activity.Group(c.Change.Kind))
	source := cmp.Or(activity.SourceGroup(c.Change.Source), activity.Hand)
	return c.concerns(view) && (view.Day.IsZero() || c.Change.Day.Equal(view.Day)) && strings.Contains(strings.ToLower(c.Change.Name), strings.ToLower(view.Search)) &&
		(view.Group == activity.Everything || view.Group == group) && (view.Source == activity.AnySource || view.Source == source) &&
		(view.Days == 0 || c.Change.Day.After(exampleToday.AddDate(0, 0, -view.Days)))
}

func (e *example) opening(view activity.View) activity.Opening {
	people := map[string]activity.Person{exampleYou.ID: exampleYou, exampleAlex.ID: exampleAlex, exampleMia.ID: exampleMia}
	out, all := activity.Opening{Record: view.Record.ID, Person: people[view.MemberID]}, 0
	makers := map[activity.Person]int{}
	for _, c := range e.changes {
		if !c.concerns(view) {
			continue
		}
		if all++; all == 1 {
			out.LastDay = c.Change.Day
		}
		if c.Change.Day.Equal(exampleToday) {
			out.Count++
			makers[c.Change.By]++
		}
	}
	out.Mine = makers[exampleYou]
	switch {
	case all == 0:
		out.Case = activity.Never
	case view.Record.ID != "":
		out.Case, out.Count = activity.OneRecord, all
	case out.Count == 0:
		out.Case = activity.Quiet
	case out.Mine == out.Count:
		out.Case = activity.OnlyYou
	case len(makers) == 1 && makers[activity.Person{}] == 0:
		out.Case = activity.OnlyOne
		for out.Person = range makers {
		}
	case out.Mine > 0:
		out.Case = activity.Mixed
	default:
		out.Case = activity.Others
	}
	return out
}

func (e *example) Change(_ context.Context, id string) (activity.Details, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.find(id)
	if err != nil {
		return activity.Details{}, err
	}
	out := c.Details
	out.Change, out.Today = c.brief(), exampleToday
	for _, later := range e.changes {
		if later == c {
			break
		}
		if later.Change.Name == c.Change.Name {
			out.Later = append(out.Later, later.brief())
		}
	}
	return out, nil
}

func (e *example) Plan(_ context.Context, id string) (activity.Plan, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.plan(id)
}

func (e *example) plan(id string) (activity.Plan, error) {
	c, err := e.find(id)
	if err != nil {
		return activity.Plan{}, err
	}
	out := c.plan
	out.Change, out.Today, out.PutsBack, out.Records = c.brief(), exampleToday, c.Change.State == activity.Undone, c.Change.Records
	out.Stamp = kernel.Stamp(strconv.Itoa(e.undone))
	if c.Change.State != activity.Possible && !out.PutsBack {
		out.Blocked = activity.Unavailable
	}
	out.Effect = c.Change.Action
	if !out.PutsBack {
		out.Effect = map[activity.Action]activity.Action{activity.Added: activity.Removed, activity.Removed: activity.Added, activity.Changed: activity.Changed}[c.Change.Action]
	}
	for _, field := range c.Fields {
		if out.PutsBack {
			field.Now, field.Before = field.Before, field.Now
		}
		out.Fields = append(out.Fields, field)
	}
	if out.PutsBack {
		out.Balances = nil
	}
	for _, id := range c.with {
		if also, err := e.find(id); err == nil && also.Change.State == c.Change.State {
			out.Also = append(out.Also, also.brief())
		}
	}
	return out, nil
}

func (e *example) Undo(_ context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	plan, err := e.plan(id)
	switch {
	case err != nil:
		return kernel.Receipt{}, err
	case plan.Blocked != activity.NotBlocked:
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Code: activity.ProblemBlocked, Args: []any{plan.BlockedBy}}}}
	case plan.Stamp != stamp:
		return kernel.Receipt{}, kernel.ErrConflict
	}
	when, day := at(0, 15, e.undone%60)
	e.undone++
	for _, one := range append(plan.Also, plan.Change) {
		c, _ := e.find(one.ID)
		c.Change.State, c.Change.Undone = activity.Undone, &activity.Undoing{By: exampleYou, At: when, Day: day}
		if plan.PutsBack {
			c.Change.State, c.Change.Undone = activity.Possible, nil
		}
	}
	entry := activity.Change{
		ID: "undo-" + strconv.Itoa(e.undone), At: when, Day: day, By: exampleYou, State: activity.Reversal,
		Action: activity.Undid, Kind: plan.Change.Kind, Name: plan.Change.Name, Records: plan.Change.Records,
	}
	if plan.PutsBack {
		entry.Action = activity.PutBack
	}
	e.changes = append([]*exampleChange{{Details: activity.Details{Change: entry, Reversed: id}}}, e.changes...)
	return kernel.Receipt{}, nil
}

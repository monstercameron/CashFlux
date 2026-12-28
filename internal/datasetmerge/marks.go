// SPDX-License-Identifier: MIT

package datasetmerge

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// A saved formula has names that belong to one record for good (figures.Record.Kept). One of an earlier version has the
// names that people read, and which record such a name is about depends on what else there is. After a join there is more,
// so where a name would be about another record than before, it gets the one that belongs to its own.

// tableOf says where the records of a word are that have a name for good.
var tableOf = map[string]string{
	"account": kernel.Accounts.Table(), "debt": kernel.Accounts.Table(), "budget": kernel.Budgets.Table(), "goal": kernel.Goals.Table(),
	"group": kernel.AccountGroups.Table(), "event": kernel.Events.Table(), "plan": kernel.Plans.Table(), "recurring": kernel.Recurring.Table(),
}

// named are the records that formulas call by a name.
type named struct {
	Accounts  []domain.Account
	Budgets   []domain.Budget
	Goals     []domain.Goal
	Groups    []domain.AccountGroup
	Events    []domain.Event
	Plans     []domain.Plan
	Recurring []domain.Recurring
}

func (h *household) named() named {
	return named{Accounts: h.ds.Accounts, Budgets: h.ds.Budgets, Goals: h.ds.Goals, Groups: h.ds.AccountGroups, Events: h.ds.Events,
		Plans: h.ds.Plans, Recurring: h.ds.Recurring}
}

// namedIn reads them from the records of a household by table.
func namedIn(records map[string][]tree) (named, error) {
	var out named
	for table, to := range map[string]func([]tree) error{
		kernel.Accounts.Table(): reads(&out.Accounts), kernel.Budgets.Table(): reads(&out.Budgets), kernel.Goals.Table(): reads(&out.Goals),
		kernel.AccountGroups.Table(): reads(&out.Groups), kernel.Events.Table(): reads(&out.Events), kernel.Plans.Table(): reads(&out.Plans),
		kernel.Recurring.Table(): reads(&out.Recurring),
	} {
		if err := to(records[table]); err != nil {
			return out, err
		}
	}
	return out, nil
}

func reads[T any](to *[]T) func([]tree) error {
	return func(from []tree) (err error) {
		*to, err = as[[]T](from)
		return err
	}
}

// calls returns what formulas call them.
func (n named) calls() figures.Calls {
	d := engineenv.Data{Accounts: n.Accounts, Budgets: n.Budgets, Goals: n.Goals, Plans: n.Plans, Recurring: n.Recurring}
	for _, g := range n.Groups {
		d.Groups = append(d.Groups, engineenv.AccountGroupDef{ID: g.ID, Name: g.Name, VarName: g.VarName})
	}
	for _, e := range n.Events {
		d.Events = append(d.Events, engineenv.EventDef{ID: e.ID, Name: e.Name, Created: e.CreatedAt})
	}
	return figures.NewCalls(figures.RecordsOf(d))
}

// markedNow returns the name of a record of the source for good. The record may have another id in the target.
func (j *join) markedNow(record figures.Record, field string, note func(key)) string {
	table := tableOf[record.Word]
	note(key{table, record.ID})
	record.ID = j.now(table, record.ID)
	return record.Kept(field)
}

// byMark returns a record with the names that belong to records of the target for good, so that a formula of an earlier
// version is the same as one that says so.
func (j *join) byMark(table string, record tree) tree {
	if !slices.Contains(withFormulas, table) {
		return record
	}
	out := clone(record)
	tiles.RenameIn(out, j.marksThere.Kept)
	return out
}

// settleNames gives every name that is about another record in the joined household the one that belongs to its own.
func (j *join) settleNames(records map[string][]tree) error {
	all, err := namedIn(records)
	if err != nil {
		return err
	}
	now := all.calls()
	keep := func(name string) string {
		was, field, ok := j.marksThere.Record(name)
		if is, _, _ := now.Record(name); !ok || is.ID == was.ID {
			return name
		}
		return was.Kept(field)
	}
	for _, table := range withFormulas {
		for _, record := range records[table] {
			tiles.RenameIn(record, keep)
		}
	}
	return nil
}

// SPDX-License-Identifier: MIT

package kernelread

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Calls returns what formulas call the records of a household, to show a saved formula with the names of today. It reads
// far less than Records.
func Calls(r kernel.Reader) (figures.Calls, error) {
	records, err := Called(r)
	return figures.NewCalls(records), err
}

// Called returns the records that formulas have a name for.
func Called(r kernel.Reader) ([]figures.Record, error) {
	var d engineenv.Data
	var groups []domain.AccountGroup
	var events []domain.Event
	for _, load := range []func() error{
		into(r, kernel.Accounts, &d.Accounts), func() (err error) { d.Budgets, err = LiveBudgets(r); return err }, into(r, kernel.Goals, &d.Goals),
		into(r, kernel.Plans, &d.Plans), func() (err error) { d.Recurring, err = Recurring(r); return err }, into(r, kernel.AccountGroups, &groups),
		into(r, kernel.Events, &events),
	} {
		if err := load(); err != nil {
			return nil, err
		}
	}
	d.Groups, d.Events = groupsOf(groups), eventsOf(events, func(string) []string { return nil })
	return figures.RecordsOf(d), nil
}

func groupsOf(groups []domain.AccountGroup) []engineenv.AccountGroupDef {
	out := make([]engineenv.AccountGroupDef, len(groups))
	for i, g := range groups {
		out[i] = engineenv.AccountGroupDef{ID: g.ID, Name: g.Name, VarName: g.VarName, AccountIDs: g.AccountIDs}
	}
	return out
}

func eventsOf(events []domain.Event, tagged func(id string) []string) []engineenv.EventDef {
	out := make([]engineenv.EventDef, len(events))
	for i, e := range events {
		out[i] = engineenv.EventDef{ID: e.ID, Name: e.Name, Created: e.CreatedAt, TxnIDs: tagged(e.ID)}
	}
	return out
}

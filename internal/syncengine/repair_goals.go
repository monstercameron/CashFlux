// SPDX-License-Identifier: MIT

package syncengine

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
)

func changesTouchGoals(changes []store.RecordChange) bool {
	return slices.ContainsFunc(changes, func(c store.RecordChange) bool {
		return c.Table == transactionTable || c.Table == kernel.TxnLinks.Table() || c.Table == kernel.Goals.Table()
	})
}

// goalSides is what goals are compared with. When only one of the two sides did something that goals follow, all of
// it is as that device left it, also where a goal could not give everything back because another one is gone.
func goalSides(sides []store.Dataset, own, others []auditlog.Entry) []store.Dataset {
	switch {
	case len(sides) < 2 || matters(own) == matters(others):
		return sides
	case matters(own):
		return sides[:1]
	}
	return sides[1:]
}

// goalDay is a moment on the day up to which goals of ds count what has fallen due: that of the latest change,
// in the time zone that is furthest behind, or the latest day on which a goal paid something. It is the
// same on every device. What is due later is worked out when goals are read, so an early day costs nothing.
func goalDay(ds *store.Dataset) time.Time {
	at := maxAuditEntryTime(ds.AuditEntries).UTC().Add(-12 * time.Hour)
	if last := goals.LastDay(ds.Goals); last.After(at) {
		return last
	}
	return at
}

// repairGoals makes goals fit the purchases that they pay for: on one device somebody changed a purchase that
// waited for its day, or linked money back to it, and on the other one the day came first.
func repairGoals(ds *store.Dataset, sides ...store.Dataset) ([]store.RecordChange, error) {
	if !slices.ContainsFunc(ds.Goals, goals.Follows) {
		return nil, nil
	}
	at := make(map[string]int, len(ds.Transactions))
	for i := range ds.Transactions {
		at[ds.Transactions[i].ID] = i
	}
	ledger := goals.NewLedger(ds.TxnLinks, func(id string) (*domain.Transaction, error) {
		if i, there := at[id]; there {
			return &ds.Transactions[i], nil
		}
		return nil, nil
	})
	base := ds.Settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	funds := goals.Funds{
		Goals: ds.Goals, Rates: ds.Settings.RatesIn(base), Today: dateutil.CalendarDayUTC(goalDay(ds)),
		Account: func(id string) bool { _, there := domain.AccountByID(ds.Accounts, id); return there },
	}
	var had []goals.Side
	was := map[string]*domain.Transaction{}
	for _, side := range sides {
		by := make(map[string]*domain.Transaction, len(side.Transactions))
		for i := range side.Transactions {
			t := &side.Transactions[i]
			by[t.ID], was[t.ID] = t, t
		}
		had = append(had, goals.Side{Goals: side.Goals, Transaction: func(id string) *domain.Transaction { return by[id] }})
	}
	var gone []goals.TransactionChange // such as interest that was worked out anew
	for _, id := range slices.Sorted(maps.Keys(was)) {
		if _, there := at[id]; !there {
			gone = append(gone, goals.TransactionChange{Before: was[id]})
		}
	}
	forgotten, err := funds.Apply(gone)
	if err != nil {
		return nil, fmt.Errorf("syncengine: take purchases that are gone out of goals: %w", err)
	}
	funds.Goals = replaced(ds.Goals, forgotten.Goals)
	mended, err := funds.Mend(ds.Transactions, ledger.Booked, had...)
	if err != nil {
		return nil, fmt.Errorf("syncengine: make goals fit their purchases: %w", err)
	}
	mended.Goals = replaced(forgotten.Goals, mended.Goals)
	var out []store.RecordChange
	for _, goal := range mended.Goals {
		i := slices.IndexFunc(ds.Goals, func(g domain.Goal) bool { return g.ID == goal.ID })
		change, err := changeOf(kernel.Goals.Table(), goal.ID, ds.Goals[i], goal)
		if err != nil {
			return nil, err
		}
		if string(change.Before) != string(change.After) {
			out = append(out, change)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	ds.Goals = replaced(ds.Goals, mended.Goals)
	touched, last := recordTimes(ds.AuditEntries), map[string]time.Time{}
	for _, goal := range mended.Goals {
		last[goal.ID] = touched[RecordKey{Table: kernel.Goals.Table(), ID: goal.ID}]
		for _, e := range goal.Spent {
			if paid := touched[RecordKey{Table: transactionTable, ID: e.TransactionID}]; paid.After(last[goal.ID]) {
				last[goal.ID] = paid
			}
		}
	}
	return addRepairEntries(ds, sortedChanges(out), func(k RecordKey) time.Time { return last[k.ID] })
}

// replaced returns goals with others in the place of those with the same id, and the rest of the others after them.
func replaced(all, others []domain.Goal) []domain.Goal {
	out := slices.Clone(all)
	for _, goal := range others {
		if i := slices.IndexFunc(out, func(g domain.Goal) bool { return g.ID == goal.ID }); i >= 0 {
			out[i] = goal
		} else {
			out = append(out, goal)
		}
	}
	return out
}

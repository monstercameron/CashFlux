// SPDX-License-Identifier: MIT

package syncengine

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/store"
)

// repairTurned gives an account back what it was when one side changed its currency or its kind, and the other side,
// which did not know that, recorded something on it. On one device the form refuses such a change, for the amounts would
// mean something else and the balance would leave them out. here and there are the accounts of each side, and whole
// returns everything that they have. When both sides recorded something in different currencies, each gets an account,
// see partSides. formal/sync/Turned.tla has the rule. It returns its changes and which accounts these are.
func repairTurned(ds *store.Dataset, here, there store.Dataset, whole func() (here, there store.Dataset, err error)) ([]store.RecordChange, []PaidTwice, error) {
	turned := slices.DeleteFunc(slices.Clone(ds.Accounts), func(now domain.Account) bool {
		return !turnedOnOneSide(now, here, there)
	})
	if len(turned) == 0 {
		return nil, nil, nil
	}
	here, there, err := whole()
	if err != nil {
		return nil, nil, err
	}
	var changes []store.RecordChange
	for _, now := range turned {
		given := false
		for _, sides := range [][2]store.Dataset{{here, there}, {there, here}} {
			back, err := takesBack(*ds, now, sides[0], sides[1])
			if err != nil {
				return nil, nil, err
			}
			if !back {
				continue
			}
			was, _ := domain.AccountByID(sides[0].Accounts, now.ID)
			repaired, more, err := inKernel(*ds, func(tx *kernel.Tx) error { return accounts.KeepForm(tx, was, sides[0].BalanceSnapshots) })
			if err != nil {
				return nil, nil, err
			}
			ds.Accounts, ds.BalanceSnapshots = repaired.Accounts, repaired.BalanceSnapshots
			changes, given = append(changes, more...), true
			break
		}
		if given {
			continue
		}
		parted, err := partSides(ds, now, here, there)
		if err != nil {
			return nil, nil, err
		}
		changes = append(changes, parted...)
	}
	newest := maxAuditEntryTime(ds.AuditEntries)
	out, err := addRepairEntries(ds, sortedChanges(changes), func(RecordKey) time.Time { return newest })
	did := RepairsIn(out)
	return out, slices.Concat(TurnedBackIn(did), PartedIn(did)), err
}

// turnedOnOneSide reports whether the sides do not agree on what an account of the merged household is. A side that
// removed the account says nothing, and the account can still have come back as that side had turned it before.
func turnedOnOneSide(now domain.Account, here, there store.Dataset) bool {
	mine, known := domain.AccountByID(here.Accounts, now.ID)
	theirs, knownThere := domain.AccountByID(there.Accounts, now.ID)
	if known && knownThere {
		return accounts.Turned(mine, theirs)
	}
	return known && accounts.Turned(mine, now) || knownThere && accounts.Turned(theirs, now)
}

// takesBack reports whether now, an account of ds, has to be what it is for the side that recorded something on it. The
// other side turned it and recorded nothing.
func takesBack(ds store.Dataset, now domain.Account, recorded, other store.Dataset) (bool, error) {
	was, _ := domain.AccountByID(recorded.Accounts, now.ID)
	if !accounts.Turned(was, now) {
		return false, nil
	}
	turned, _ := domain.AccountByID(other.Accounts, now.ID)
	for _, side := range []struct {
		ds            store.Dataset
		account, next domain.Account
		want          bool
	}{{recorded, was, now, true}, {ds, was, now, true}, {other, turned, was, false}} {
		holds, err := holdsForm(side.ds, side.account, side.next)
		if err != nil || holds != side.want {
			return false, err
		}
	}
	return true, nil
}

// wholeSides is sidesOf for every table.
func wholeSides(ds store.Dataset, own, others []store.RecordChange) (here, there store.Dataset, err error) {
	mine, theirs := lastChanges(own), lastChanges(others)
	if here, err = wholeSide(ds, mine, theirs); err != nil {
		return here, there, err
	}
	there, err = wholeSide(ds, theirs, mine)
	return here, there, err
}

func wholeSide(ds store.Dataset, did, didNot map[RecordKey]store.RecordChange) (store.Dataset, error) {
	ds.AuditEntries = nil
	var changes []store.RecordChange
	for _, k := range sortedKeys(did) {
		changes = append(changes, store.RecordChange{Table: k.Table, ID: k.ID, After: did[k].After})
	}
	for _, k := range sortedKeys(didNot) {
		if _, both := did[k]; !both {
			changes = append(changes, store.RecordChange{Table: k.Table, ID: k.ID, After: didNot[k].Before})
		}
	}
	changes = slices.DeleteFunc(changes, func(c store.RecordChange) bool { return c.Table == auditLogTable })
	db, err := store.NewMemory()
	if err != nil {
		return ds, fmt.Errorf("syncengine: open a store for one side: %w", err)
	}
	defer db.Close()
	if err := db.Load(ds); err != nil {
		return ds, fmt.Errorf("syncengine: load the household of one side: %w", err)
	}
	if err := db.ReplayChanges(changes); err != nil {
		return ds, fmt.Errorf("syncengine: work out the household of one side: %w", err)
	}
	return db.Snapshot()
}

// TurnedBackIn finds in the entries of the history which accounts repairTurned gave back what they were, here or on
// another device.
func TurnedBackIn(entries []auditlog.Entry) []PaidTwice {
	forms := []string{"currency", "type", "class", "liabilitySign"}
	var out []PaidTwice
	for _, e := range entries {
		if e.Command != repairCommand {
			continue
		}
		for _, c := range e.Changes {
			if c.Table == accountTable && !c.Added() && !c.Removed() &&
				slices.ContainsFunc(c.Fields, func(f auditlog.FieldValues) bool { return slices.Contains(forms, f.Key) }) {
				out = append(out, PaidTwice{Bill: c.ID, Name: c.Name, What: AccountBack})
			}
		}
	}
	return inOrder(out)
}

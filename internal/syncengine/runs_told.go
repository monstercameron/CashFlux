// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
	transfers "github.com/monstercameron/CashFlux/internal/transfer"
)

// What people are told about the runs of runs.go.

// givenUpRuns returns the transfers of runs of both sides that are not there as one of the sides had them. ds is
// after both.
func givenUpRuns(ds *store.Dataset, own, others []auditlog.Entry, here, there sideReader) ([]PaidTwice, error) {
	var both bothSides
	both.addSameRuns(own, others, here, there)
	var out []PaidTwice
	for k := range unionOfKeys(both.mine, both.theirs) {
		stays, made, err := transferIn(recordIn(*ds), k)
		if err != nil {
			return nil, err
		}
		if !made {
			continue
		}
		for _, side := range []sideReader{here, there} {
			had, made, err := transferIn(side, k)
			if err != nil {
				return nil, err
			}
			if made && !sameMove(had, stays) {
				out = append(out, toldOf(ds, had, RunGone))
			}
		}
	}
	return out, nil
}

// HasRuns reports whether changes from another device have a run of the app.
func HasRuns(changes []store.RecordChange) bool {
	arrived, _ := parseAddedAudits(lastChanges(changes))
	return len(standingRuns(arrived)) > 0
}

// RunsReplacedIn finds the transfers of this device in whose place changes of another device put a run of their own. ds is
// the household before it gets them.
func RunsReplacedIn(changes []store.RecordChange, ds *store.Dataset) []PaidTwice {
	last := lastChanges(changes)
	arrived, _ := parseAddedAudits(last)
	var out []PaidTwice
	for _, e := range standingRuns(arrived) {
		for _, k := range madeBy(e) {
			had, here, err := transferIn(recordIn(*ds), k)
			is, there, unread := transferIn(recordAfter(last), k)
			if err == nil && unread == nil && here && there && !sameMove(had, is) {
				out = append(out, toldOf(ds, had, RunGone))
			}
		}
	}
	return out
}

// transferIn reads the payment with which a transfer left an account.
func transferIn(side sideReader, k RecordKey) (t domain.Transaction, there bool, err error) {
	if k.Table != transactionTable {
		return t, false, nil
	}
	raw, err := side(k)
	if err != nil || raw == nil {
		return t, false, err
	}
	err = json.Unmarshal(raw, &t)
	return t, err == nil && t.IsTransfer() && t.Amount.IsNegative(), err
}

func sameMove(a, b domain.Transaction) bool { return a.Amount == b.Amount && a.Date.Equal(b.Date) }

// toldOf is a PaidTwice about a transfer.
func toldOf(ds *store.Dataset, t domain.Transaction, what Twice) PaidTwice {
	out := PaidTwice{Bill: t.ID, Due: t.Date, Amount: t.Amount.Abs(), What: what}
	if from, there := domain.AccountByID(ds.Accounts, t.AccountID); there {
		out.Name = from.Name
	}
	return out
}

// spareTwice finds the transfers of spare money for different months that two sides made without knowing of each other. How
// much they move depends on what the account held, so the later one can have moved again what the earlier one had. The
// history gets a note of each, by which the other devices find them.
func spareTwice(ds *store.Dataset, own, others []auditlog.Entry) (told []PaidTwice, notes []store.RecordChange, err error) {
	mine, theirs := spareMoves(own), spareMoves(others)
	apart := func(some, others map[RecordKey]auditlog.Entry) []RecordKey {
		return slices.DeleteFunc(sortedKeys(some), func(k RecordKey) bool {
			_, both := others[k]
			_, there, _ := transferIn(recordIn(*ds), k)
			return both || !there
		})
	}
	left, right := apart(mine, theirs), apart(theirs, mine)
	if len(left) == 0 || len(right) == 0 {
		return nil, nil, nil
	}
	for _, k := range slices.Concat(left, right) {
		by, own := mine[k]
		if !own {
			by = theirs[k]
		}
		note := noteOf(by, k)
		if slices.ContainsFunc(ds.AuditEntries, func(e auditlog.Entry) bool { return e.ID == note.ID }) {
			continue
		}
		change, err := changeOf(auditLogTable, note.ID, nil, note)
		if err != nil {
			return nil, nil, err
		}
		ds.AuditEntries, notes = append(ds.AuditEntries, note), append(notes, change)
	}
	for _, k := range slices.Concat(left, right) {
		row, _, err := transferIn(recordIn(*ds), k)
		if err != nil {
			return nil, nil, err
		}
		told = append(told, toldOf(ds, row, SpareTwice))
	}
	return told, notes, nil
}

// spareMoves returns the runs that moved spare money, by the payment with which it left the account.
func spareMoves(entries []auditlog.Entry) map[RecordKey]auditlog.Entry {
	out := map[RecordKey]auditlog.Entry{}
	for _, e := range standingRuns(entries) {
		for _, k := range madeBy(e) {
			for back := -1; back <= 1; back++ { // the day of the device can be another one than that of the history
				month := time.Date(e.At.Year(), e.At.Month()+time.Month(back), 1, 0, 0, 0, 0, time.UTC).Format("2006-01")
				if k.ID == transfers.RowID(transfers.MonthlySweep+"|"+month, "out") {
					out[k] = e
				}
			}
		}
	}
	return out
}

// SpareTwiceIn finds the notes of spareTwice in the entries of the history that came from another device. ds is what the
// household is with them.
func SpareTwiceIn(entries []auditlog.Entry, ds *store.Dataset) []PaidTwice {
	var out []PaidTwice
	for _, e := range entries {
		if e.Command != repairCommand || len(e.Changes) > 0 {
			continue
		}
		if row, there, _ := transferIn(recordIn(*ds), RecordKey{Table: e.EntityType, ID: e.EntityID}); there {
			out = append(out, toldOf(ds, row, SpareTwice))
		}
	}
	return out
}

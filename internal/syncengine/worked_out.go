// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A command of a person can change records that the app works out by itself: the interest, taxes and insurance
// next to a loan payment, what goals gave for a purchase, which payment paid a due date of a bill, and what a balance
// correction has to be for the balance that somebody said. Two devices
// that each enter a payment both write them, and differently. Nobody has to choose between these, and no payment goes with them. They give way to
// what a person did to the same record, and after both sides are together they are worked out again from all
// payments (repairLoans, repairSaid, repairGoals). formal/workflows/SyncWorkedOut.tla has the rule.

// workedOut says what the app did to a record in a command.
type workedOut int

const (
	// dayCame means that what waited for a day was only written down. The other device does that as well.
	dayCame workedOut = iota + 1
	// followed means that the record followed what the command did.
	followed
)

// workedOutChanges returns the records that the app changed by itself in a command. An entry of sync itself is
// none of a person, see repairedKeys.
func workedOutChanges(e auditlog.Entry) map[RecordKey]workedOut {
	if IsUpkeep(e.Command) {
		return nil
	}
	var out map[RecordKey]workedOut
	// Somebody who corrects or deletes the interest of a month changes no payment with it.
	alone := !slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool {
		return c.Table == accountTable || c.Table == transactionTable && !isLoanShare(c.ID)
	})
	for _, c := range e.Changes {
		how := workedOut(0)
		if c.Table == transactionTable && isLoanShare(c.ID) && shareFollows(c, alone) {
			how = followed
		} else if c.Table == goalTable {
			how = goalFollows(c, e)
		} else if c.WorkedOut {
			how = followed
		} else if isBillMatch(RecordKey{Table: c.Table, ID: c.ID}) && c.Added() && e.Command != linkCommand && len(e.Undoes) == 0 {
			how = followed
		}
		if how != 0 {
			if out == nil {
				out = map[RecordKey]workedOut{}
			}
			out[RecordKey{Table: c.Table, ID: c.ID}] = how
		}
	}
	return out
}

var goalTable = kernel.Goals.Table()

// linkCommand is the one with which a person says which due date a payment paid. Everywhere else the app found it.
const linkCommand = "transactions.link"

func isBillMatch(k RecordKey) bool {
	return k.Table == linkTable && strings.HasPrefix(k.ID, domain.BillLinkPrefix)
}

func isLoanShare(id string) bool {
	return strings.HasPrefix(id, repay.InterestPrefix) || strings.HasPrefix(id, repay.IncludedPrefix)
}

// shareFollows reports whether a booked entry of a loan only followed a payment or the terms of the loan.
func shareFollows(c auditlog.RecordChange, alone bool) bool {
	if c.Added() || c.Removed() || len(c.Fields) == 0 {
		return !alone
	}
	amount := false
	for _, f := range c.Fields {
		switch f.Key {
		case "amount", "date":
			amount = true
		case "splits":
		default:
			return false
		}
	}
	return amount
}

// goalFollows says how a goal only followed the purchases that it pays for: what it holds in every place
// changed by what purchases took there and gave back, and nobody moved
// money. It is zero when somebody did. After 90 days the history does not have the values any more. Then the
// command says it: only a purchase makes a goal remember something else.
func goalFollows(c auditlog.RecordChange, e auditlog.Entry) workedOut {
	if c.Added() || c.Removed() || len(c.Fields) == 0 || len(c.Hidden) > 0 {
		return 0
	}
	before, after := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	remembers := false
	for _, f := range c.Fields {
		remembers = remembers || f.Key == "spent"
		switch f.Key {
		case "spent", "moves", "currentAmount", "allocations", "contributions":
		default:
			return 0
		}
		if f.Before != nil {
			before[f.Key] = f.Before
		}
		if f.After != nil {
			after[f.Key] = f.After
		}
	}
	if len(before) == 0 && len(after) == 0 {
		byHand := strings.HasPrefix(e.Command, "goals.") || strings.HasPrefix(e.Command, "accounts.") ||
			slices.ContainsFunc(c.Fields, func(f auditlog.FieldValues) bool { return f.Key == "contributions" })
		if remembers && !byHand {
			return followed
		}
		return 0
	}
	was, okW := goalMoneyOf(before)
	is, okI := goalMoneyOf(after)
	if !okW || !okI || !slices.Equal(was.byPeople, is.byPeople) || movedByPeople(was.moves, is.moves) {
		return 0
	}
	for place := range unionOfKeys(was.holds, is.holds) {
		more := is.holds[place] - was.holds[place]
		if more != 0 && more != was.spent[place]-is.spent[place] {
			return 0
		}
	}
	for id, entries := range was.entries {
		if now, there := is.entries[id]; !there || !slices.Contains(entries, waiting) && !slices.Equal(entries, now) {
			return followed
		}
	}
	for id := range is.entries {
		if _, there := was.entries[id]; !there {
			return followed
		}
	}
	return dayCame
}

// movedByPeople reports whether somebody took money out, said where it is, or took that back. A purchase that gives
// back the same amount at once hides it from what the goal holds.
func movedByPeople(before, after []domain.GoalMove) bool {
	missing := func(from, in []domain.GoalMove) bool {
		return slices.ContainsFunc(from, func(m domain.GoalMove) bool {
			return m.ID != "" && !slices.ContainsFunc(in, func(o domain.GoalMove) bool { return o.ID == m.ID })
		})
	}
	// A long list adds up old moves, which lose their names.
	return missing(after, before) || len(before) < domain.MaxGoalMoves && missing(before, after)
}

// waiting stands for the entry of a purchase whose day has not come.
const waiting = "waiting"

// goalMoney is what the parts of a goal that changed say about its money, by account and currency.
type goalMoney struct {
	holds, spent map[[2]string]int64
	byPeople     []string // what people set aside
	moves        []domain.GoalMove
	entries      map[string][]string // what it remembers of each purchase, see waiting
}

func goalMoneyOf(fields map[string]json.RawMessage) (goalMoney, bool) {
	out := goalMoney{holds: map[[2]string]int64{}, spent: map[[2]string]int64{}, entries: map[string][]string{}}
	raw, err := json.Marshal(fields)
	var g domain.Goal
	if err != nil || json.Unmarshal(raw, &g) != nil {
		return out, false
	}
	out.moves = g.Moves
	if _, there := fields["currentAmount"]; there {
		out.holds[[2]string{"", g.CurrentAmount.Currency}] = g.CurrentAmount.Amount
	}
	for _, a := range g.Allocations {
		out.holds[[2]string{a.AccountID, a.Amount.Currency}] += a.Amount.Amount
	}
	for _, e := range g.Spent {
		if e.Pending {
			out.entries[e.TransactionID] = append(out.entries[e.TransactionID], waiting)
			continue
		}
		kept := e.Kept()
		out.spent[[2]string{e.AccountID, kept.Currency}] += kept.Amount
		out.entries[e.TransactionID] = append(out.entries[e.TransactionID], fmt.Sprintf("%+v", e))
	}
	for _, c := range g.Contributions {
		c.TxnID = "" // goes with the transfer that it names
		one, err := json.Marshal(c)
		if err != nil {
			return out, false
		}
		out.byPeople = append(out.byPeople, string(one))
	}
	return out, true
}

// withoutWorkedOut returns entries without the records that the app worked out in them, and these records by the
// id of the entry. booked is what both sides booked and gives way here. The entries that were given stay as they are.
func withoutWorkedOut(entries []auditlog.Entry, booked map[RecordKey]bool) ([]auditlog.Entry, map[string]map[RecordKey]workedOut) {
	out, of := slices.Clone(entries), map[string]map[RecordKey]workedOut{}
	for i, e := range out {
		keys := givesWay(e, booked)
		if len(keys) == 0 {
			continue
		}
		of[e.ID] = keys
		out[i].Changes = slices.DeleteFunc(slices.Clone(e.Changes), func(c auditlog.RecordChange) bool {
			return keys[RecordKey{Table: c.Table, ID: c.ID}] != 0
		})
	}
	return out, of
}

// givingWay returns the records that these changes hold only because the app worked them out: every command with
// them in its entry left them to the app, or sync itself put them right.
func givingWay(changes []store.RecordChange, booked map[RecordKey]bool) map[RecordKey]workedOut {
	added, _ := parseAddedAudits(lastChanges(changes))
	out, person := map[RecordKey]workedOut{}, map[RecordKey]bool{}
	for _, e := range added {
		keys := givesWay(e, booked)
		for _, c := range e.Changes {
			k := RecordKey{Table: c.Table, ID: c.ID}
			if e.Command == repairCommand && (k.Table == goalTable || c.WorkedOut || k.Table == transactionTable && isLoanShare(k.ID)) {
				out[k] = followed
			} else if keys[k] != 0 {
				out[k] = max(out[k], keys[k])
			} else {
				person[k] = true
			}
		}
	}
	maps.DeleteFunc(out, func(k RecordKey, _ workedOut) bool { return person[k] })
	return out
}

// settleWorkedOut takes the records out of colliding that one side at least left to the app. The other side has
// them then. When both did, this device gives way, unless on the other side only a day had come. It returns the
// changes of the others that are still to be applied, and what becomes of its own.
func settleWorkedOut(local, remote []store.RecordChange, colliding map[RecordKey]struct{}) ([]store.RecordChange, map[RecordKey]*store.RecordChange) {
	var mine, theirs map[RecordKey]workedOut
	var here, there map[RecordKey]store.RecordChange
	rewrite, skip := map[RecordKey]*store.RecordChange{}, map[RecordKey]bool{}
	var booked bothSides
	if len(colliding) > 0 {
		booked = bookedInChanges(local, remote)
	}
	for _, k := range sortedRecordKeys(colliding) {
		if k.Table != goalTable && !isBillMatch(k) && !isRunValue(k) && !booked.mine[k] && !booked.theirs[k] && k.Table != transactionTable {
			continue
		}
		if mine == nil {
			mine, theirs, here, there = givingWay(local, booked.mine), givingWay(remote, booked.theirs), lastChanges(local), lastChanges(remote)
		}
		own, both := here[k]
		switch {
		case !both: // an account that is gone, see lostAccounts
			continue
		case isRunValue(k) && !laterValue(k.ID, own.After, there[k].After):
			rewrite[k] = nil
		case mine[k] != 0 && (theirs[k] != dayCame || mine[k] == dayCame):
			rewrite[k] = nil
		case theirs[k] != 0 || isRunValue(k):
			rewrite[k] = &store.RecordChange{Table: k.Table, ID: k.ID, Before: there[k].After, After: own.After}
			skip[k] = true
		default:
			continue
		}
		delete(colliding, k)
	}
	if len(skip) > 0 {
		remote = slices.DeleteFunc(slices.Clone(remote), func(c store.RecordChange) bool { return skip[RecordKey{Table: c.Table, ID: c.ID}] })
	}
	return remote, rewrite
}

// chooseWorkedOut decides where the records come from that both sides only left to the app: from a side of which
// a command with them stays, and from the server when that is so on both, unless only a day had come there. stale
// are the commands of this device that another choice took away, see droppedElsewhere.
func chooseWorkedOut(choice map[RecordKey]MergePreference, local, server, stale map[string]map[RecordKey]workedOut) {
	kept := map[MergePreference]map[RecordKey]workedOut{PreferLocal: {}, PreferServer: {}}
	read := func(entries map[string]map[RecordKey]workedOut, own, undecided MergePreference) {
		for id, keys := range entries {
			side, decided := choice[RecordKey{Table: auditLogTable, ID: id}]
			if !decided {
				side = undecided
			}
			for k, how := range keys {
				if side != own {
					how = 0
				}
				kept[own][k] = max(kept[own][k], how)
			}
		}
	}
	read(local, PreferLocal, PreferLocal)
	read(stale, PreferLocal, PreferServer)
	read(server, PreferServer, PreferServer)
	sides := map[RecordKey]MergePreference{}
	for k := range unionOfKeys(kept[PreferLocal], kept[PreferServer]) {
		if _, decided := choice[k]; decided {
			continue
		}
		mine, here := kept[PreferLocal][k]
		theirs := kept[PreferServer][k]
		sides[k] = PreferLocal
		if theirs != 0 && theirs >= mine || here && mine == 0 {
			sides[k] = PreferServer
		}
	}
	maps.Copy(choice, sides)
}

// returnBookings brings back the commands of this device that another choice took away because one on the server had booked
// the same, when that one goes as well. Without it the payments would stay and no command would say where they come from.
// Such a command shares no record with any other, for what both booked is in neither of them here, so no choice is about it.
// all are the entries of this device without what the app worked out; mine and theirs have that by entry.
func returnBookings(choice map[RecordKey]MergePreference, lostForGood map[string]bool, all, waiting, server []auditlog.Entry, mine, theirs map[string]map[RecordKey]workedOut) []auditlog.Entry {
	elsewhere := entryIDs(server)
	maps.Copy(elsewhere, entryIDs(waiting))
	undone, _ := netUndoneMap(all)
	went, said := map[RecordKey]bool{}, map[RecordKey]bool{} // booked by a command that goes, and by one that stays
	for _, side := range []struct {
		entries []auditlog.Entry
		booked  map[string]map[RecordKey]workedOut
		loses   MergePreference
	}{{waiting, mine, PreferServer}, {server, theirs, PreferLocal}} {
		for _, e := range side.entries {
			for k := range side.booked[e.ID] {
				if choice[RecordKey{Table: auditLogTable, ID: e.ID}] == side.loses {
					went[k] = true
				} else {
					said[k] = true
				}
			}
		}
	}
	var out []auditlog.Entry
	for _, e := range all {
		key := RecordKey{Table: auditLogTable, ID: e.ID}
		if _, decided := choice[key]; decided || elsewhere[e.ID] || undone[e.ID] || lostForGood[e.ID] {
			continue
		}
		returns := false
		for k := range mine[e.ID] {
			if k.Table == recurringTable { // the date of the bill is decided with what came after
				continue
			}
			if returns = went[k] && !said[k]; !returns {
				break
			}
		}
		if returns {
			choice[key], out = PreferLocal, append(out, e)
		}
	}
	return out
}

// workedOutIn narrows what withoutWorkedOut found to some entries.
func workedOutIn(all map[string]map[RecordKey]workedOut, lists ...[]auditlog.Entry) map[string]map[RecordKey]workedOut {
	out := map[string]map[RecordKey]workedOut{}
	for _, entries := range lists {
		for _, e := range entries {
			if keys := all[e.ID]; len(keys) > 0 {
				out[e.ID] = keys
			}
		}
	}
	return out
}

// asWritten returns entries as they are in the history of a side.
func asWritten(entries []auditlog.Entry, sides ...[]auditlog.Entry) []auditlog.Entry {
	at := make(map[string]int, len(entries))
	for i, e := range entries {
		at[e.ID] = i
	}
	for _, all := range sides {
		for _, e := range all {
			if i, ok := at[e.ID]; ok {
				entries[i] = e
			}
		}
	}
	return entries
}

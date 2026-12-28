// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
	transfers "github.com/monstercameron/CashFlux/internal/transfer"
)

// Bills that book themselves are booked by every device, up to the day that it is there. Two devices can have
// different days: it is past midnight on one of them, they are in two time zones, or a clock is wrong. Then one has
// booked more due dates than the other, and has another next due date. Nobody has to choose between these. What both
// booked is there once, each due date that one of them booked stays, and the bill goes on where the one that is
// further left it. Somebody can also pay a bill by hand before the app does it. That books the same payment, if it is
// for the expected amount, and moves the bill in the same way. formal/workflows/SyncBills.tla has the rule.

// postCommand books the due dates that have come.
const postCommand = "recurring.postDue"

// posting is what a command booked for one bill.
type posting struct {
	entry auditlog.Entry
	days  []time.Time           // the due dates, in order
	made  map[RecordKey]string  // the payments and the notes that they are booked, as they were made
	moved auditlog.RecordChange // of the bill to its next due date
	next  string                // this date, or empty when that stayed
}

// postsBills reports whether an entry has bookings of bills. A workflow books them too, as a part of the command
// that started it.
func postsBills(e auditlog.Entry) bool {
	return len(e.Undoes) == 0 && !IsUpkeep(e.Command) && (e.Command == postCommand || slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool {
		_, _, booked := bills.BookedOf(c.ID)
		return booked && c.Table == valueTable && c.Added()
	}))
}

// postingsOf returns what entries booked, by bill, without those that somebody took back.
func postingsOf(entries []auditlog.Entry) map[string][]posting {
	takenBack := map[string]bool{}
	for _, e := range entries {
		for _, id := range e.Undoes {
			takenBack[id] = true
		}
	}
	out := map[string][]posting{}
	for _, e := range entries {
		if !postsBills(e) || takenBack[e.ID] {
			continue
		}
		made := map[RecordKey]string{}
		of := map[string]*posting{}
		bill := func(id string) *posting {
			if of[id] == nil {
				of[id] = &posting{entry: e, made: map[RecordKey]string{}}
			}
			return of[id]
		}
		for _, c := range e.Changes {
			if c.Added() {
				made[RecordKey{Table: c.Table, ID: c.ID}] = c.After
			}
			if next, only := movedNextDue(c); only {
				bill(c.ID).next, bill(c.ID).moved = next, c
			}
			if id, due, booked := bills.BookedOf(c.ID); booked && c.Table == valueTable && c.Added() {
				bill(id).days = append(bill(id).days, due)
			}
		}
		for id, p := range of {
			slices.SortFunc(p.days, time.Time.Compare)
			for _, due := range p.days {
				for _, k := range bookingKeys(id, due) {
					if after, there := made[k]; there {
						p.made[k] = after
					}
				}
			}
			out[id] = append(out[id], *p)
		}
	}
	return out
}

// bookingKeys are the records that the booking of a due date can make.
func bookingKeys(bill string, due time.Time) []RecordKey {
	id := bills.BookingID(bill, due)
	return []RecordKey{
		{Table: valueTable, ID: bills.BookedKey(bill, due)},
		{Table: transactionTable, ID: transfers.RowID(id, "transaction")},
		{Table: transactionTable, ID: transfers.RowID(id, "out")},
		{Table: transactionTable, ID: transfers.RowID(id, "in")},
	}
}

// movedNextDue returns the next due date that a change gave a bill, and false when it did something else too.
func movedNextDue(c auditlog.RecordChange) (next string, only bool) {
	if c.Table != recurringTable || c.Added() || c.Removed() || len(c.Hidden) > 0 {
		return "", false
	}
	for _, f := range c.Fields {
		switch f.Key {
		case "nextDue":
			var day time.Time
			if json.Unmarshal(f.After, &day) != nil {
				return "", false
			}
			next = day.UTC().Format(time.RFC3339)
		case "paysAccountId": // the app remembers which debt a bill pays
		default:
			return "", false
		}
	}
	return next, next != ""
}

// bothSides are the records that commands of both sides made by themselves, by the side on which they give way.
type bothSides struct{ mine, theirs map[RecordKey]bool }

func (b *bothSides) add(k RecordKey, mine, theirs bool) {
	if b.mine == nil {
		b.mine, b.theirs = map[RecordKey]bool{}, map[RecordKey]bool{}
	}
	if mine {
		b.mine[k] = true
	}
	if theirs {
		b.theirs[k] = true
	}
}

// addPostings adds what both sides booked for the same due dates. A due date that they booked differently, for one
// of them had changed the bill before, is for a person to decide, with everything about this bill.
func (b *bothSides) addPostings(mine, theirs []auditlog.Entry) {
	left := postingsOf(mine)
	if len(left) == 0 {
		return
	}
	right := postingsOf(theirs)
	for bill, ours := range left {
		others := right[bill]
		if len(others) == 0 {
			continue
		}
		made, next := bookedTogether(ours)
		theirMade, theirNext := bookedTogether(others)
		var shared []RecordKey
		same := true
		for k, was := range made {
			if is, both := theirMade[k]; both {
				shared, same = append(shared, k), same && is == was
			}
		}
		if !same {
			continue
		}
		for _, k := range shared {
			b.add(k, true, true)
		}
		if next != "" && theirNext != "" {
			b.add(RecordKey{Table: recurringTable, ID: bill}, next <= theirNext, theirNext <= next)
		}
	}
}

// bookedTogether returns what postings of one side made, and the last next due date.
func bookedTogether(all []posting) (made map[RecordKey]string, next string) {
	made = map[RecordKey]string{}
	for _, p := range all {
		for k, after := range p.made {
			made[k] = after
		}
		next = max(next, p.next)
	}
	return made, next
}

// corrections is what commands that nobody else has got yet say instead, after the others booked the same.
type corrections struct {
	unsent, arrived map[string]bool                                 // the commands, and those of the others
	says            map[string]map[RecordKey]*auditlog.RecordChange // by entry; nil when it does not say it any more
	follows         map[string]auditlog.Entry                       // the last one of the others that an entry goes on from
	marks           map[string][]string                             // by entry, what it added to the list of what is paid
}

// bill corrects what the commands booked for one bill. loan is the account that it pays, if it pays one.
func (c corrections) bill(id, loan string, all []posting) {
	slices.SortFunc(all, func(a, b posting) int { return byTime(a.entry, b.entry) })
	theirs, last := map[time.Time]bool{}, posting{}
	touched := false
	for _, p := range all {
		if !c.arrived[p.entry.ID] {
			continue
		}
		touched = true
		for _, due := range p.days {
			theirs[due] = true
		}
		if p.next > last.next {
			last = p
		}
	}
	before := last.entry
	goesOn := func(p posting) {
		if first, other := c.follows[p.entry.ID]; before.ID != "" && (!other || before.Later(first)) {
			c.follows[p.entry.ID] = before
		}
	}
	for _, p := range all {
		if !c.unsent[p.entry.ID] {
			continue
		}
		left := slices.DeleteFunc(slices.Clone(p.days), func(due time.Time) bool { return theirs[due] })
		booked := c.marks[p.entry.ID]
		for _, due := range left {
			booked = append(booked, domain.OccurrenceKey(bills.RecurringBill(id), due))
		}
		c.marks[p.entry.ID] = booked
		if !touched {
			continue
		}
		if len(left) == len(p.days) && (len(left) > 0 || p.next > last.next) {
			if p.next > last.next {
				goesOn(p)
				last = p
			}
			continue
		}
		says := c.says[p.entry.ID]
		if says == nil {
			says = map[RecordKey]*auditlog.RecordChange{}
			c.says[p.entry.ID] = says
		}
		for _, due := range p.days {
			for _, k := range bookingKeys(id, due) {
				if _, made := p.made[k]; made && theirs[due] {
					says[k] = nil
				}
			}
		}
		switch k := (RecordKey{Table: recurringTable, ID: id}); {
		case p.next != "" && last.next != "": // else the others booked without moving the bill
			if says[k] = nil; p.next > last.next {
				next := goesOnFrom(last.moved, p.moved)
				says[k], last = &next, p
				goesOn(p)
			}
		case p.entry.Dropped && c.didTheSame(p.entry, k, all): // the date is cleared from an old entry
			says[k] = nil
		}
		// The interest next to a payment of a loan is worked out again, whatever is taken back.
		for _, change := range p.entry.Changes {
			if change.Table == transactionTable && repay.IsShare(loan, change.ID) &&
				slices.ContainsFunc(all, func(o posting) bool { return c.arrived[o.entry.ID] && writes(o.entry, change) }) {
				says[RecordKey{Table: change.Table, ID: change.ID}] = nil
			}
		}
	}
}

// didTheSame reports whether one of the others made the same of a record as an entry did. The checks of the record's
// contents say so, which stay in an entry when its values are cleared.
func (c corrections) didTheSame(e auditlog.Entry, k RecordKey, all []posting) bool {
	return slices.ContainsFunc(e.Changes, func(mine auditlog.RecordChange) bool {
		return mine.Table == k.Table && mine.ID == k.ID && slices.ContainsFunc(all, func(o posting) bool {
			return c.arrived[o.entry.ID] && slices.ContainsFunc(o.entry.Changes, func(theirs auditlog.RecordChange) bool {
				return theirs.Table == k.Table && theirs.ID == k.ID && theirs.Before == mine.Before && theirs.After == mine.After
			})
		})
	})
}

// forgetPostings takes out of the commands in own, which nobody else has got yet, what the others booked already.
// Undo needs that: it takes back what a command made, and only one can have made it. What the others have is on the
// server and stays as it is. So a command of own keeps the due dates that nobody else booked, it begins where the
// others left the bill, and it goes when nothing is left of it. theirPaid is the list of what is paid of the others.
func forgetPostings(ds *store.Dataset, own, others []auditlog.Entry, theirPaid string) ([]store.RecordChange, error) {
	if !slices.ContainsFunc(own, postsBills) || !slices.ContainsFunc(others, postsBills) {
		return nil, nil
	}
	loans := map[string]string{} // by the bill that pays one
	for _, r := range ds.Recurring {
		if r.PaysAccountID != "" {
			loans[r.ID] = r.PaysAccountID
		}
	}
	c := corrections{unsent: entryIDs(own), arrived: entryIDs(others), says: map[string]map[RecordKey]*auditlog.RecordChange{},
		follows: map[string]auditlog.Entry{}, marks: map[string][]string{}}
	for id, all := range postingsOf(ds.AuditEntries) {
		c.bill(id, loans[id], all)
	}
	if len(c.says) == 0 {
		return nil, nil
	}
	paid := RecordKey{Table: valueTable, ID: bills.PaidKey}
	times := timesAfter(ds.AuditEntries, c.unsent, c.follows)
	list, now, known := paidSteps(ds, c.unsent, c.marks, theirPaid)
	var out []store.RecordChange
	if was := ds.KV[bills.PaidKey]; known && now != was {
		change, err := changeOf(valueTable, bills.PaidKey, was, now)
		if err != nil {
			return nil, err
		}
		ds.KV[bills.PaidKey], out = now, append(out, change)
	}
	var pressed []auditlog.Entry
	entries, err := rewriteEntries(ds, func(e *auditlog.Entry) bool {
		says, step, at := c.says[e.ID], list[e.ID], times[e.ID]
		if says == nil && !(known && step.other) && at.IsZero() {
			return false
		}
		var changes auditlog.Changes
		for _, change := range e.Changes {
			k := RecordKey{Table: change.Table, ID: change.ID}
			if instead, other := says[k]; other {
				if instead != nil {
					changes = append(changes, *instead)
				} else if _, _, booked := bills.BookedOf(k.ID); booked && e.Command == payCommand {
					pressed = append(pressed, noteOf(*e, k))
				}
			} else if k == paid && known && step.other {
				changes = append(changes, step.changes...)
			} else {
				changes = append(changes, change)
			}
		}
		if len(changes) == 1 && (RecordKey{Table: changes[0].Table, ID: changes[0].ID}) == paid && says != nil && !known {
			changes = nil
		}
		if e.Changes = changes; !at.IsZero() {
			e.At = at
		}
		return true
	})
	out = append(out, entries...)
	if err != nil {
		return out, err
	}
	for _, note := range pressed {
		change, err := changeOf(auditLogTable, note.ID, nil, note)
		if err != nil {
			return out, err
		}
		ds.AuditEntries, out = append(ds.AuditEntries, note), append(out, change)
	}
	return out, nil
}

// noteOf is an entry of sync itself about a record that a command made, for the devices that get it. It changes nothing. That
// somebody pressed Pay for a due date that is booked with the entry of another device is noted, so that giveWay treats it
// as a payment of a person, whichever of the two came to the server first. See also spareTwice.
func noteOf(e auditlog.Entry, k RecordKey) auditlog.Entry {
	return auditlog.Entry{
		ID: repairID(auditlog.RecordChange{Table: k.Table, ID: k.ID, After: e.ID}, 0), At: e.At, Actor: "system", Action: "updated",
		MemberID: e.MemberID, MemberName: e.MemberName, EntityType: k.Table, EntityID: k.ID, Summary: e.Summary,
		Command: repairCommand, Needs: "app",
	}
}

// timesAfter returns new times for entries of own that go on from one of the others and are not later than it: the
// clocks do not agree, or both ran in the same instant. Undo takes the later one back first. What came after such an
// entry on this device still does.
func timesAfter(entries []auditlog.Entry, own map[string]bool, follows map[string]auditlog.Entry) map[string]time.Time {
	if len(follows) == 0 {
		return nil
	}
	mine := slices.DeleteFunc(slices.Clone(entries), func(e auditlog.Entry) bool { return !own[e.ID] })
	slices.SortFunc(mine, byTime)
	out := map[string]time.Time{}
	var last time.Time
	for _, e := range mine {
		at := e.At
		if !last.IsZero() && !at.After(last) {
			at = last.Add(time.Millisecond)
		}
		if other, goesOn := follows[e.ID]; goesOn && !at.After(other.At) {
			at = other.At.Add(time.Millisecond)
		}
		if !at.Equal(e.At) {
			out[e.ID], last = at, at
		}
	}
	return out
}

func entryIDs(entries []auditlog.Entry) map[string]bool {
	ids := make(map[string]bool, len(entries))
	for _, e := range entries {
		ids[e.ID] = true
	}
	return ids
}

// byTime sorts entries of the history, the oldest first.
func byTime(a, b auditlog.Entry) int {
	if b.Later(a) {
		return -1
	}
	return 1
}

// writes reports whether an entry changed the record that c changed.
func writes(e auditlog.Entry, c auditlog.RecordChange) bool {
	return slices.ContainsFunc(e.Changes, func(o auditlog.RecordChange) bool { return o.Table == c.Table && o.ID == c.ID })
}

// goesOnFrom returns what a change of a bill says when another one came before it. Both began with the same bill.
func goesOnFrom(first, change auditlog.RecordChange) auditlog.RecordChange {
	next := change
	next.Before, next.Fields = first.After, nil
	for _, f := range change.Fields {
		if at := slices.IndexFunc(first.Fields, func(o auditlog.FieldValues) bool { return o.Key == f.Key }); at >= 0 {
			f.Before = first.Fields[at].After
		}
		if !bytes.Equal(f.Before, f.After) {
			next.Fields = append(next.Fields, f)
		}
	}
	return next
}

// paidStep is what an entry says of the list of what is paid. other means that it said something else.
type paidStep struct {
	changes auditlog.Changes
	other   bool
}

// paidSteps works out what the entries in own did to the list of what is paid, as if they had begun where the others
// left it. Both had written the list from the same beginning, so that no entry of own fits to what the others left.
// It goes back from the list as it is, in which a due date that the others booked has their time. now is this list.
// known is false when that does not lead to the list of the others; then nothing about it may be changed.
func paidSteps(ds *store.Dataset, own map[string]bool, marks map[string][]string, theirPaid string) (steps map[string]paidStep, now string, known bool) {
	ofList := func(e auditlog.Entry) (auditlog.RecordChange, bool) {
		at := slices.IndexFunc(e.Changes, func(c auditlog.RecordChange) bool { return c.Table == valueTable && c.ID == bills.PaidKey })
		if at < 0 {
			return auditlog.RecordChange{}, false
		}
		return e.Changes[at], true
	}
	list, readable := parseJSONObject(ds.KV[bills.PaidKey])
	theirs, theirsReadable := parseJSONObject(theirPaid)
	var mine []auditlog.Entry
	for _, e := range ds.AuditEntries {
		if _, says := ofList(e); says && own[e.ID] {
			mine = append(mine, e)
		}
	}
	if len(mine) == 0 || !readable || !theirsReadable {
		return nil, "", false
	}
	auditlog.Sort(mine) // newest first
	steps = map[string]paidStep{}
	between := func(before, after map[string]json.RawMessage) auditlog.Changes {
		stored := func(list map[string]json.RawMessage) json.RawMessage {
			if len(list) == 0 && theirPaid == "" {
				return nil
			}
			text, err := json.Marshal(list)
			if err != nil {
				return nil
			}
			raw, err := json.Marshal(string(text))
			if err != nil {
				return nil
			}
			return raw
		}
		return kernel.Describe([]kernel.Change{{Table: valueTable, ID: bills.PaidKey, Before: stored(before), After: stored(after)}})
	}
	booked := map[string]bool{} // by own
	for _, all := range marks {
		for _, mark := range all {
			booked[mark] = true
		}
	}
	list = maps.Clone(list)
	for mark, at := range theirs {
		if _, there := list[mark]; there && !booked[mark] {
			list[mark] = at
		}
	}
	text, err := json.Marshal(list)
	if err != nil {
		return nil, "", false
	}
	now = string(text)
	for _, e := range mine {
		was, _ := ofList(e)
		after := maps.Clone(list)
		if booked, posts := marks[e.ID]; posts {
			for _, mark := range booked {
				if _, there := list[mark]; !there {
					return nil, "", false
				}
				delete(list, mark)
			}
		} else if !takeStepBack(list, was) {
			return nil, "", false
		}
		is := between(list, after)
		steps[e.ID] = paidStep{changes: is, other: len(is) == 0 || !sameTransition(is[0], was)}
	}
	return steps, now, maps.EqualFunc(list, theirs, func(a, b json.RawMessage) bool { return bytes.Equal(a, b) })
}

// takeStepBack takes back what an entry did to the items of a list. It is false when the entry does not say it, or
// when an item is not there any more as the entry left it.
func takeStepBack(list map[string]json.RawMessage, step auditlog.RecordChange) bool {
	if len(step.Fields) != 1 {
		return false
	}
	was, okW := rawToString(step.Fields[0].Before)
	is, okI := rawToString(step.Fields[0].After)
	if !okW || !okI {
		return false
	}
	before, okB := parseJSONObject(was)
	after, okA := parseJSONObject(is)
	if !okB || !okA {
		return false
	}
	for item := range unionOfKeys(before, after) {
		old, had := before[item]
		left, has := after[item]
		if had == has && string(old) == string(left) {
			continue
		}
		if _, there := list[item]; there != has {
			return false
		}
		if had {
			list[item] = old
		} else {
			delete(list, item)
		}
	}
	return true
}

// withoutBookedElsewhere returns the commands that a choice takes away, without those of the app with which nothing
// goes: commands that stay booked the same due dates in the same way, and moved the bills at least as far. waiting
// are the commands of this device that the choice is about.
func withoutBookedElsewhere(dropped []auditlog.Entry, choice map[RecordKey]MergePreference, local, waiting, server []auditlog.Entry) []auditlog.Entry {
	if !slices.ContainsFunc(dropped, postsBills) {
		return dropped
	}
	waits := map[string]bool{}
	for _, e := range waiting {
		waits[e.ID] = true
	}
	stay := func(entries []auditlog.Entry, other MergePreference, asked func(id string) bool) []auditlog.Entry {
		return slices.DeleteFunc(slices.Clone(entries), func(e auditlog.Entry) bool {
			return !asked(e.ID) || choice[RecordKey{Table: auditLogTable, ID: e.ID}] == other
		})
	}
	made, next := map[RecordKey]string{}, map[string]string{}
	for _, entries := range [][]auditlog.Entry{
		stay(local, PreferServer, func(id string) bool { return waits[id] }),
		stay(server, PreferLocal, func(string) bool { return true }),
	} {
		for bill, all := range postingsOf(entries) {
			booked, left := bookedTogether(all)
			maps.Copy(made, booked)
			next[bill] = max(next[bill], left)
		}
	}
	known := knownRecordTables()
	return slices.DeleteFunc(slices.Clone(dropped), func(e auditlog.Entry) bool {
		return postsBills(e) && !slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool {
			if !known[c.Table] || isSavedListKey(c.Table, c.ID) {
				return false
			}
			if left, only := movedNextDue(c); only {
				return next[c.ID] < left
			}
			was, there := made[RecordKey{Table: c.Table, ID: c.ID}]
			return !c.Added() || !there || was != c.After
		})
	})
}

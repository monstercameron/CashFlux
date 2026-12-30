// SPDX-License-Identifier: MIT

package syncengine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	goalmath "github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
)

// What the app works out by itself depends on the order in which things were done: a goal gives what it has when a
// purchase comes, and interest counts what was owed by then. After two devices met it has to be what one device
// gives on which somebody did all of it. So the commands of one side are done again after those of the other one,
// each at its time, by a kernel with the same reactions as in the app. Where the history does not say any more what
// a command did, the repairs of loans and goals work with what both sides had. formal/goals/Meeting.tla has the rule, and
// formal/workflows/SyncReplay.tla that for an Undo, for what a choice gives up and for what an earlier sync worked out.

// errNotRecorded means that the history does not hold what a command did.
var errNotRecorded = errors.New("syncengine: the values of a command are gone")

// errRefused means that the rules do not allow the commands in an order: somebody took out the money that a purchase of
// the other one needed.
var errRefused = errors.New("syncengine: the commands cannot be done in this order")

// replayTables are those whose records decide what is worked out.
var replayTables = map[string]bool{accountTable: true, transactionTable: true, goalTable: true, linkTable: true}

var linkTable = kernel.TxnLinks.Table()

// again is what one command did to the records of replayTables, without what the app worked out.
type again struct {
	id      string
	at      time.Time
	seen    time.Time // the latest day on which a goal paid or got something back by then, on that device
	undoes  []string  // the commands that it takes back, newest first, or the Undo that it takes back
	merges  map[string]string
	changes []store.RecordChange
}

// broughtBack returns the months of which an Undo put a booked entry of a loan back.
func (a again) broughtBack() (months []string, err error) {
	for _, c := range a.changes {
		if len(a.undoes) == 0 || c.Table != transactionTable || !isLoanShare(c.ID) || c.After == nil {
			continue
		}
		var row domain.Transaction
		if err := json.Unmarshal(c.After, &row); err != nil {
			return nil, fmt.Errorf("syncengine: read a booked entry of the history: %w", err)
		}
		months = append(months, repay.MonthOf(row.Date))
	}
	return months, nil
}

// redoing reads from the history what each of these commands did, which is given in any order. last is what the
// records are after all of them, on their own side. Commands that keep does not name are left out.
func redoing(entries []auditlog.Entry, last store.Dataset, keep func(id string) bool) ([]again, error) {
	entries = slices.Clone(entries)
	auditlog.Sort(entries) // newest first
	now := map[RecordKey]json.RawMessage{}
	reader := &recordReader{ds: last}
	defer reader.close()
	var out []again
	for _, e := range entries {
		one, byApp := again{id: e.ID, at: e.At, undoes: e.Undoes}, workedOutChanges(e)
		for _, c := range e.Changes {
			k := RecordKey{Table: c.Table, ID: c.ID}
			if !replayTables[c.Table] {
				continue
			}
			after, read := now[k]
			if !read {
				var err error
				if after, err = reader.get(k); err != nil {
					return nil, err
				}
			}
			if c.Table == goalTable && after != nil {
				var g domain.Goal
				if err := json.Unmarshal(after, &g); err != nil {
					return nil, fmt.Errorf("syncengine: read a goal of the history: %w", err)
				}
				if last := goalmath.LastDay([]domain.Goal{g}); last.After(one.seen) {
					one.seen = last
				}
			}
			before, err := beforeChange(c, after, e.Dropped)
			// The due date that a payment paid is not worked out again. Loans need to know it.
			persons := (byApp[k] == 0 || isBillMatch(k)) && !IsUpkeep(e.Command)
			if err != nil {
				if !persons {
					now[k] = nil
					continue
				}
				return nil, fmt.Errorf("%w: %s in %s", err, k, e.ID)
			}
			now[k] = before
			if !persons {
				continue
			}
			if c.Table == goalTable && !c.Added() && !c.Removed() {
				// The app can have changed the goal in between, so only what this command changed counts.
				if before, after, err = changedParts(c); err != nil {
					return nil, err
				}
			}
			one.changes = append(one.changes, store.RecordChange{Table: k.Table, ID: k.ID, Before: before, After: after})
		}
		if len(one.changes) > 0 && keep(e.ID) {
			out = append(out, one)
		}
	}
	slices.Reverse(out)
	return out, nil
}

// beforeChange returns what a record was before a change, given what it was after it.
func beforeChange(c auditlog.RecordChange, after json.RawMessage, dropped bool) (json.RawMessage, error) {
	switch {
	case c.Removed() != (after == nil) || len(c.Hidden) > 0 || c.Table != goalTable && !is(c, after):
		return nil, errNotRecorded
	case c.Added():
		return nil, nil
	case c.Removed():
		if c.Record == nil {
			return nil, errNotRecorded
		}
		return c.Record, nil
	case dropped || len(c.Fields) == 0:
		return nil, errNotRecorded
	}
	var parts map[string]json.RawMessage
	if err := json.Unmarshal(after, &parts); err != nil {
		return nil, fmt.Errorf("syncengine: read a record of the history: %w", err)
	}
	for _, f := range c.Fields {
		if f.Before == nil {
			delete(parts, f.Key)
		} else {
			parts[f.Key] = f.Before
		}
	}
	raw, err := json.Marshal(parts)
	if err == nil {
		raw, err = asStored(c.Table, raw)
	}
	if err != nil {
		return nil, fmt.Errorf("syncengine: write a record of the history: %w", err)
	}
	return raw, nil
}

// asStored writes a record in the form in which it is saved, which its check depends on.
func asStored(table string, raw json.RawMessage) (json.RawMessage, error) {
	var record any
	switch table {
	case accountTable:
		record = new(domain.Account)
	case transactionTable:
		record = new(domain.Transaction)
	case linkTable:
		record = new(domain.TxnLink)
	default:
		record = new(domain.Goal)
	}
	if err := json.Unmarshal(raw, record); err != nil {
		return nil, err
	}
	return json.Marshal(record)
}

// is reports whether a record is what a change left.
func is(c auditlog.RecordChange, after json.RawMessage) bool {
	if c.Removed() {
		return after == nil
	}
	same := kernel.Describe([]kernel.Change{{Table: c.Table, ID: c.ID, After: after}})
	return len(same) == 1 && same[0].After == c.After
}

// changedParts returns the parts of a record that a change made others, as they were and as they are.
func changedParts(c auditlog.RecordChange) (before, after json.RawMessage, err error) {
	was, is := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	for _, f := range c.Fields {
		if f.Before != nil {
			was[f.Key] = f.Before
		}
		is[f.Key] = f.After // null when it is gone
	}
	if before, err = json.Marshal(was); err != nil {
		return nil, nil, fmt.Errorf("syncengine: write a record of the history: %w", err)
	}
	if after, err = json.Marshal(is); err != nil {
		return nil, nil, fmt.Errorf("syncengine: write a record of the history: %w", err)
	}
	return before, after, nil
}

// redo does commands again on what the other side has, and returns the records after it. At the end the accounts,
// payments and links become those of merged: when both sides changed one, a command can have put back what it was
// for its own side only. An Undo is done again as an Undo, so that a purchase that comes back is none that somebody
// just made, and nothing is left of a command that was taken back.
func redo(ds store.Dataset, commands []again, merged *store.Dataset) (store.Dataset, error) {
	db, err := store.NewMemory()
	if err != nil {
		return ds, fmt.Errorf("syncengine: open a store to redo changes: %w", err)
	}
	defer db.Close()
	earliest := goalDay(&store.Dataset{Goals: ds.Goals})
	day := func(one again) time.Time { return replayDay(one, earliest) }
	past, here := takenBackLater(ds.AuditEntries, commands, day)
	if err := db.Load(replayBase(ds, past)); err != nil {
		return ds, fmt.Errorf("syncengine: load the household to redo changes: %w", err)
	}
	host := &upkeep{db: db}
	k, err := kernel.New(kernel.Config{Storage: host, Clock: host, Identity: host, Reactions: slices.Concat(loans.Reactions(), goals.Reactions())})
	if err != nil {
		return ds, err
	}
	deleted, mergedCats := map[string]deletedGoal{}, categoryMap(merged.Categories)
	do := func(changes []store.RecordChange, merges map[string]string) (string, error) {
		receipt, err := k.Do(context.Background(), kernel.Command{Name: repairCommand, Needs: kernel.ManageMembers, Plan: func(tx *kernel.Tx) error {
			if err := addCategoryMerges(tx, merges, mergedCats); err != nil {
				return err
			}
			for _, c := range changes {
				if err := redoChange(tx, c, deleted); err != nil {
					return fmt.Errorf("%s %s: %w", c.Table, c.ID, err)
				}
			}
			return nil
		}})
		if err != nil {
			return "", fmt.Errorf("syncengine: redo a change: %w", err)
		}
		return receipt.EntryID, nil
	}
	host.at = earliest
	var months []string
	for _, one := range commands {
		host.at = day(one)
		entry, undone, err := undoAgain(k, one, here)
		if err == nil && !undone {
			if entry, err = do(one.changes, one.merges); err != nil {
				return ds, err
			}
			// What an Undo puts back is of then, and no reaction ran that knows it (loans.bookShares does for a real one).
			var back []string
			back, err = one.broughtBack()
			months = append(months, back...)
		}
		if err != nil {
			return ds, err
		}
		here[one.id] = entry
	}
	done, err := db.Snapshot()
	if err != nil {
		return ds, err
	}
	left, err := unlike(done, *merged)
	if err != nil {
		return ds, err
	}
	if len(left) > 0 {
		if _, err := do(left, nil); err != nil {
			return ds, err
		}
		if done, err = db.Snapshot(); err != nil {
			return ds, err
		}
	}
	return done, interestAnew(&done, host.at, months)
}

func replayDay(one again, earliest time.Time) time.Time {
	// Nobody knows which day it was on the device. It was no earlier one than in the time zone that is furthest behind, and
	// none before what its goals had paid by then: a refund of that day was there already for the next purchase.
	at := one.at.UTC().Add(-12 * time.Hour)
	for _, other := range []time.Time{earliest, one.seen} {
		if other.After(at) {
			at = other
		}
	}
	return at
}

func replayBase(ds store.Dataset, past []auditlog.Entry) store.Dataset {
	var kv map[string]string
	if raw := ds.KV[categoryMergesKey]; raw != "" {
		kv = map[string]string{categoryMergesKey: raw}
	}
	return store.Dataset{
		Settings: ds.Settings, Categories: ds.Categories, Accounts: ds.Accounts,
		Transactions: ds.Transactions, TxnLinks: ds.TxnLinks, Goals: ds.Goals, KV: kv, AuditEntries: past,
	}
}

func categoryMap(cats []domain.Category) map[string]domain.Category {
	out := make(map[string]domain.Category, len(cats))
	for _, c := range cats {
		out[c.ID] = c
	}
	return out
}

// takenBackLater returns the entries of a history from the oldest one on that an Undo in commands takes back
// and that is none of commands. They get times before those of commands, for these are done after them. They keep only
// what they did to the records of replayTables: the others are not there, and the kernel takes back nothing that it does
// not find as it was left. here has the id of each, or nothing for one that changed nothing here.
func takenBackLater(entries []auditlog.Entry, commands []again, day func(again) time.Time) (past []auditlog.Entry, here map[string]string) {
	here = map[string]string{}
	undone := map[string]bool{}
	for _, one := range commands {
		for _, id := range one.undoes {
			undone[id] = true
		}
	}
	for _, one := range commands {
		delete(undone, one.id)
	}
	if len(undone) == 0 {
		return nil, here
	}
	entries = slices.Clone(entries)
	auditlog.Sort(entries) // newest first
	last := -1
	for i, e := range entries {
		if undone[e.ID] {
			last = i
		}
	}
	entries = entries[:last+1]
	before := day(commands[0])
	for _, one := range commands {
		if at := day(one); at.Before(before) {
			before = at
		}
	}
	for i := range entries {
		if !entries[i].At.Before(before) {
			entries[i].At = before.Add(-time.Millisecond)
		}
		before = entries[i].At
		entries[i].Changes = slices.DeleteFunc(slices.Clone(entries[i].Changes), func(c auditlog.RecordChange) bool { return !replayTables[c.Table] })
		if here[entries[i].ID] = entries[i].ID; len(entries[i].Changes) == 0 {
			here[entries[i].ID] = ""
		}
	}
	return entries, here
}

// errTakesMore means that an Undo takes back other commands here than on its own device.
var errTakesMore = errors.New("syncengine: an undo takes back something else here")

// undoAgain takes back what the Undo one took back, by the rules of the kernel for an Undo. It is false when it is
// none, or when that is not possible here: the other side changed the same records later. here has the entries of
// the commands that were done before.
func undoAgain(k *kernel.Kernel, one again, here map[string]string) (entry string, undone bool, err error) {
	if len(one.undoes) == 0 {
		return "", false, nil
	}
	var ids []string
	for _, id := range one.undoes {
		at, known := here[id]
		if !known {
			return "", false, nil
		}
		if at != "" {
			ids = append(ids, at)
		}
	}
	if len(ids) == 0 {
		return "", true, nil
	}
	receipt, err := k.Reverse(context.Background(), ids[len(ids)-1], func(_ *kernel.Tx, r kernel.Reversal) error {
		if len(r.Entries) != len(ids) || slices.ContainsFunc(r.Entries, func(e auditlog.Entry) bool { return !slices.Contains(ids, e.ID) }) {
			return errTakesMore
		}
		return nil
	})
	var refused *kernel.InvalidError
	if errors.Is(err, errTakesMore) || errors.Is(err, kernel.ErrConflict) || errors.As(err, &refused) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("syncengine: undo a change again: %w", err)
	}
	return receipt.EntryID, true, nil
}

// unlike returns what makes the accounts, payments and links of is those of want. What the app books next to a
// payment of a loan is left out.
func unlike(is, want store.Dataset) ([]store.RecordChange, error) {
	accounts, errA := unlikeIn(kernel.Accounts, is.Accounts, want.Accounts)
	payments, errP := unlikeIn(kernel.Transactions, is.Transactions, want.Transactions)
	links, errL := unlikeIn(kernel.TxnLinks, is.TxnLinks, want.TxnLinks)
	out := slices.Concat(accounts, payments, links)
	return slices.DeleteFunc(out, func(c store.RecordChange) bool { return c.Table == transactionTable && isLoanShare(c.ID) }), errors.Join(errA, errP, errL)
}

func unlikeIn[T any](in kernel.Collection[T], is, want []T) (out []store.RecordChange, err error) {
	has := make(map[string]json.RawMessage, len(is))
	for _, v := range is {
		if has[in.ID(v)], err = json.Marshal(v); err != nil {
			return nil, fmt.Errorf("syncengine: write %s: %w", in.Table(), err)
		}
	}
	for _, v := range want {
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("syncengine: write %s: %w", in.Table(), err)
		}
		id := in.ID(v)
		if string(has[id]) != string(raw) {
			out = append(out, store.RecordChange{Table: in.Table(), ID: id, Before: has[id], After: raw})
		}
		delete(has, id)
	}
	for _, id := range slices.Sorted(maps.Keys(has)) {
		out = append(out, store.RecordChange{Table: in.Table(), ID: id, Before: has[id]})
	}
	return out, nil
}

func addCategoryMerges(tx *kernel.Tx, add map[string]string, mergedCats map[string]domain.Category) error {
	if len(add) == 0 {
		return nil
	}
	raw, _, err := kernel.Value(tx, kernel.Values, categoryMergesKey)
	if err != nil {
		return err
	}
	merges := map[string]string{}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &merges)
	}
	maps.Copy(merges, add)
	for from, to := range add {
		if _, err := kernel.Delete(tx, kernel.Categories, from); err != nil {
			return err
		}
		if to != "" {
			if _, ok, err := kernel.Get(tx, kernel.Categories, to); err != nil {
				return err
			} else if !ok {
				cat, has := mergedCats[to]
				if !has {
					cat = domain.Category{ID: to, Name: to}
				}
				if err := kernel.Put(tx, kernel.Categories, cat); err != nil {
					return err
				}
			}
		}
	}
	next, err := json.Marshal(merges)
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, categoryMergesKey, string(next))
}

func redoChange(tx *kernel.Tx, c store.RecordChange, deleted map[string]deletedGoal) error {
	switch c.Table {
	case accountTable:
		return redoIn(tx, kernel.Accounts, c)
	case transactionTable:
		return redoIn(tx, kernel.Transactions, c)
	case linkTable:
		return redoIn(tx, kernel.TxnLinks, c)
	}
	return redoGoal(tx, c, deleted)
}

func redoIn[T any](tx *kernel.Tx, in kernel.Collection[T], c store.RecordChange) error {
	if c.After == nil {
		_, err := kernel.Delete(tx, in, c.ID)
		return err
	}
	var v T
	if err := json.Unmarshal(c.After, &v); err != nil {
		return err
	}
	return kernel.Put(tx, in, v)
}

// deletedGoal is a goal that a command deleted: as it was where the command is done again, and on its own side.
type deletedGoal struct {
	here domain.Goal
	own  json.RawMessage
}

// redoGoal changes a goal as somebody did. What purchases took of it in the same command is not theirs: it happens
// again by itself. The money that was set aside, taken out or moved is added to what is there.
func redoGoal(tx *kernel.Tx, c store.RecordChange, deleted map[string]deletedGoal) error {
	if c.After == nil {
		here, there, err := goalbook.Get(tx, c.ID, tx.Today())
		if err != nil || !there {
			return err
		}
		deleted[c.ID] = deletedGoal{here: here, own: c.Before}
		_, err = goalbook.Delete(tx, c.ID)
		return err
	}
	var before, after domain.Goal
	if err := json.Unmarshal(c.After, &after); err != nil {
		return err
	}
	if was, back := deleted[c.ID]; back && c.Before == nil {
		// It comes back as it was here, with what the other side did to it.
		if err := goalbook.Create(tx, was.here); err != nil {
			return err
		}
		c.Before = was.own
	}
	if c.Before == nil {
		// A goal that an Undo brings back knows what it paid for. The purchases that it waits for come by themselves.
		return goalbook.Create(tx, after)
	}
	if err := json.Unmarshal(c.Before, &before); err != nil {
		return err
	}
	now, err := goalbook.Require(tx, c.ID, tx.Today())
	if err != nil {
		return err
	}
	out, err := withParts(now, c.After)
	if err != nil {
		return err
	}
	out.Spent, out.CurrentAmount, out.Allocations, out.Moves = now.Spent, now.CurrentAmount, slices.Clone(now.Allocations), slices.Clone(now.Moves)
	for _, m := range after.Moves {
		if m.ID != "" && !slices.ContainsFunc(before.Moves, func(was domain.GoalMove) bool { return was.ID == m.ID }) {
			out.Moves = append(out.Moves, m)
		}
	}
	for _, m := range before.Moves {
		if m.ID != "" && !slices.ContainsFunc(after.Moves, func(is domain.GoalMove) bool { return is.ID == m.ID }) {
			out.Moves = slices.DeleteFunc(out.Moves, func(own domain.GoalMove) bool { return own.ID == m.ID })
		}
	}
	moved := goalPlaces(after)
	for place, amount := range goalPlaces(before) {
		moved[place] -= amount
	}
	for _, place := range slices.SortedFunc(maps.Keys(moved), func(a, b [2]string) int { return slices.Compare(a[:], b[:]) }) {
		if err := addToGoal(&out, place, moved[place]); err != nil {
			return err
		}
	}
	return goalbook.Put(tx, out)
}

// withParts returns a goal with some parts as they are given. Null takes a part away.
func withParts(g domain.Goal, parts json.RawMessage) (domain.Goal, error) {
	raw, err := json.Marshal(g)
	if err != nil {
		return g, err
	}
	all, changed := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	if err := errors.Join(json.Unmarshal(raw, &all), json.Unmarshal(parts, &changed)); err != nil {
		return g, err
	}
	for key, value := range changed {
		if all[key] = value; value == nil || string(value) == "null" {
			delete(all, key)
		}
	}
	if raw, err = json.Marshal(all); err != nil {
		return g, err
	}
	var out domain.Goal
	err = json.Unmarshal(raw, &out)
	return out, err
}

// goalPlaces is what a goal has by account and currency, with what purchases took there.
func goalPlaces(g domain.Goal) map[[2]string]int64 {
	out := map[[2]string]int64{}
	if g.CurrentAmount.Amount != 0 {
		out[[2]string{"", g.CurrentAmount.Currency}] = g.CurrentAmount.Amount
	}
	for _, a := range g.Allocations {
		out[[2]string{a.AccountID, a.Amount.Currency}] += a.Amount.Amount
	}
	for _, e := range g.Spent {
		if kept := e.Kept(); !e.Pending && kept.Amount != 0 {
			out[[2]string{e.AccountID, kept.Currency}] += kept.Amount
		}
	}
	return out
}

func addToGoal(g *domain.Goal, place [2]string, more int64) error {
	if more == 0 {
		return nil
	}
	amount := money.New(more, place[1])
	if place[0] == "" {
		if g.CurrentAmount.IsZero() {
			g.CurrentAmount = money.Zero(amount.Currency)
		}
		sum, err := g.CurrentAmount.Add(amount)
		if err != nil || sum.IsNegative() {
			return errors.Join(errNotRecorded, err)
		}
		g.CurrentAmount = sum
		return nil
	}
	at := slices.IndexFunc(g.Allocations, func(a domain.GoalAllocation) bool {
		return a.AccountID == place[0] && a.Amount.Currency == amount.Currency
	})
	if at < 0 {
		g.Allocations = append(g.Allocations, domain.GoalAllocation{AccountID: place[0], Amount: money.Zero(amount.Currency)})
		at = len(g.Allocations) - 1
	}
	sum, err := g.Allocations[at].Amount.Add(amount)
	if err != nil || sum.IsNegative() {
		return errors.Join(errNotRecorded, err)
	}
	if g.Allocations[at].Amount = sum; sum.IsZero() {
		g.Allocations = slices.Delete(g.Allocations, at, at+1)
	}
	return nil
}

// takeWorkedOut puts what was worked out in from into ds: the interest, taxes and insurance of loans, and the money
// of goals. It returns the changes.
func takeWorkedOut(ds *store.Dataset, from store.Dataset) ([]store.RecordChange, error) {
	var out []store.RecordChange
	was, is := sharesOf(ds.Transactions), sharesOf(from.Transactions)
	for id := range unionOfKeys(was, is) {
		c := store.RecordChange{Table: transactionTable, ID: id}
		var err error
		if before, there := was[id]; there {
			if c.Before, err = json.Marshal(before); err != nil {
				return nil, fmt.Errorf("syncengine: write loan share %s: %w", id, err)
			}
		}
		if after, there := is[id]; there {
			if c.After, err = json.Marshal(after); err != nil {
				return nil, fmt.Errorf("syncengine: write loan share %s: %w", id, err)
			}
		}
		out = append(out, c)
	}
	for _, g := range ds.Goals {
		i := slices.IndexFunc(from.Goals, func(o domain.Goal) bool { return o.ID == g.ID })
		if i < 0 {
			continue
		}
		next := g
		next.Spent, next.Moves, next.CurrentAmount, next.Allocations = from.Goals[i].Spent, from.Goals[i].Moves, from.Goals[i].CurrentAmount, from.Goals[i].Allocations
		change, err := changeOf(goalTable, g.ID, g, next)
		if err != nil {
			return nil, err
		}
		out = append(out, change)
	}
	out = slices.DeleteFunc(out, func(c store.RecordChange) bool { return string(c.Before) == string(c.After) })
	for _, c := range sortedChanges(out) {
		if err := putRecord(ds, RecordKey{Table: c.Table, ID: c.ID}, c.After); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func sharesOf(rows []domain.Transaction) map[string]domain.Transaction {
	out := map[string]domain.Transaction{}
	for _, row := range rows {
		if isLoanShare(row.ID) {
			out[row.ID] = row
		}
	}
	return out
}

// workOutAgain gives ds what one device would have worked out that did the commands of both sides: first those of the
// others, and then those of this device, or the other way round when that is refused or a choice took one of the first away. It returns what each side is to be compared with after it: one that has
// everything, or both when the history does not say enough. here and there are what the sides had, own and others
// what only they did, and stays says which of these are still there. gone are payments that gave way to another one, so
// that nobody made them, see giveWay.
func workOutAgain(ds *store.Dataset, here, there store.Dataset, own, others []auditlog.Entry, stays func(id string) bool, gone map[RecordKey]bool) (changes []store.RecordChange, sides []store.Dataset, err error) {
	both := []store.Dataset{here, there}
	if !matters(own) || !matters(others) || !slices.ContainsFunc(ds.Goals, goalmath.Follows) && len(installmentAccountSet(ds.Accounts)) == 0 {
		return nil, both, nil
	}
	orders := []doneFirst{{base: there, last: here, first: others, then: own, gone: gone}, {base: here, last: there, first: own, then: others, gone: gone}}
	for i := range orders {
		if err := orders[i].findLost(ds, stays); err != nil {
			return nil, both, err
		}
	}
	// With nothing to take back there is less that the history has to know.
	slices.SortStableFunc(orders, func(a, b doneFirst) int { return cmp.Compare(len(a.again), len(b.again)) })
	var done store.Dataset
	found := false
	for _, order := range orders {
		if done, err = order.run(ds, stays); err == nil {
			found = true
			break
		} else if !errors.Is(err, errRefused) && !errors.Is(err, errNotRecorded) {
			return nil, both, err
		}
	}
	if !found {
		return nil, both, nil
	}
	if changes, err = takeWorkedOut(ds, done); err != nil || len(changes) == 0 {
		return nil, []store.Dataset{done}, err
	}
	newest := maxAuditEntryTime(ds.AuditEntries)
	changes, err = addRepairEntries(ds, changes, func(RecordKey) time.Time { return newest })
	return changes, []store.Dataset{done}, err
}

// doneFirst is an order in which one device can do the commands of both sides: first is what base has, and then comes
// what the other side did, which has last after it.
type doneFirst struct {
	base, last  store.Dataset
	first, then []auditlog.Entry
	again       []auditlog.Entry // those of first from the oldest one on that a choice took away
	gone        map[RecordKey]bool
}

// findLost looks for commands of first that are gone from ds. One is not lost when everything is there as it left
// it: the other side did the same, such as booking a bill on its day, and that stays.
func (o *doneFirst) findLost(ds *store.Dataset, stays func(id string) bool) error {
	o.first = slices.Clone(o.first)
	auditlog.Sort(o.first) // newest first
	reader := &recordReader{ds: *ds}
	defer reader.close()
	for i, e := range o.first {
		if stays(e.ID) {
			if slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return o.gone[RecordKey{Table: c.Table, ID: c.ID}] }) {
				o.again = o.first[:i+1]
			}
			continue
		}
		byApp := workedOutChanges(e)
		for _, c := range e.Changes {
			k := RecordKey{Table: c.Table, ID: c.ID}
			if !replayTables[c.Table] || byApp[k] != 0 {
				continue
			}
			now, err := reader.get(k)
			if err != nil {
				return err
			}
			if !is(c, now) {
				o.again = o.first[:i+1]
			}
		}
	}
	// What an earlier sync worked out is taken back with the rest and comes from the commands before it, so these are done
	// again too.
	repaired := func(c auditlog.RecordChange) bool { return replayTables[c.Table] }
	if slices.ContainsFunc(o.again, func(e auditlog.Entry) bool { return IsUpkeep(e.Command) && slices.ContainsFunc(e.Changes, repaired) }) {
		o.again = o.first
	}
	return nil
}

// run returns what the records are when all commands that stay are done in this order. What a choice took away from
// first never happened then, so base goes back to before it, and what came after it is done again as well.
func (o doneFirst) run(ds *store.Dataset, stays func(id string) bool) (store.Dataset, error) {
	allMerges := mergesOf(ds)
	firstEntries := o.without(o.again)
	kept, err := redoing(firstEntries, o.base, stays)
	if err != nil {
		return o.base, err
	}
	attachMerges(firstEntries, kept, allMerges)
	thenEntries := o.without(o.then)
	commands, err := redoing(thenEntries, o.last, stays)
	if err != nil {
		return o.base, err
	}
	attachMerges(thenEntries, commands, allMerges)
	if err != nil {
		return o.base, err
	}
	if err := takeBack(&o.base, o.again); err != nil {
		return o.base, err
	}
	forgetRolledBackMerges(&o.base, o.again)
	o.base.AuditEntries = onlyIn(onlyIn(ds.AuditEntries, o.then), o.again)
	done, err := redo(o.base, append(kept, commands...), ds)
	if err != nil {
		return done, fmt.Errorf("%w: %w", errRefused, err)
	}
	return done, nil
}

// without returns entries without the payments that are gone.
func (o doneFirst) without(entries []auditlog.Entry) []auditlog.Entry {
	if len(o.gone) == 0 {
		return entries
	}
	entries = slices.Clone(entries)
	for i := range entries {
		entries[i].Changes = slices.DeleteFunc(slices.Clone(entries[i].Changes), func(c auditlog.RecordChange) bool {
			return o.gone[RecordKey{Table: c.Table, ID: c.ID}]
		})
	}
	return entries
}

// takeBack gives a side the accounts, payments, links and goals that it had before entries, its last ones, which are
// given newest first.
func takeBack(ds *store.Dataset, entries []auditlog.Entry) error {
	before := map[RecordKey]json.RawMessage{}
	reader := &recordReader{ds: *ds}
	defer reader.close()
	for _, e := range entries {
		for _, c := range e.Changes {
			if !replayTables[c.Table] {
				continue
			}
			k := RecordKey{Table: c.Table, ID: c.ID}
			after, read := before[k]
			var err error
			if !read {
				if after, err = reader.get(k); err != nil {
					return err
				}
			}
			if before[k], err = beforeChange(c, after, e.Dropped); err != nil {
				return fmt.Errorf("%w: %s in %s", err, k, e.ID)
			}
		}
	}
	// putRecord writes into these.
	ds.Accounts, ds.Transactions, ds.TxnLinks, ds.Goals = slices.Clone(ds.Accounts), slices.Clone(ds.Transactions), slices.Clone(ds.TxnLinks), slices.Clone(ds.Goals)
	for _, k := range sortedKeys(before) {
		if err := putRecord(ds, k, before[k]); err != nil {
			return err
		}
	}
	return nil
}

func attachMerges(entries []auditlog.Entry, out []again, allMerges map[string]string) {
	if len(allMerges) == 0 || len(out) == 0 {
		return
	}
	byID := make(map[string]auditlog.Entry, len(entries))
	for _, e := range entries {
		if e.Command == "categories.merge" {
			byID[e.ID] = e
		}
	}
	if len(byID) == 0 {
		return
	}
	for i := range out {
		e, ok := byID[out[i].id]
		if !ok {
			continue
		}
		for _, c := range e.Changes {
			if c.Table == kernel.Categories.Table() && c.Removed() {
				if to, ok := allMerges[c.ID]; ok {
					if out[i].merges == nil {
						out[i].merges = map[string]string{}
					}
					out[i].merges[c.ID] = to
				}
			}
		}
	}
}

func forgetRolledBackMerges(ds *store.Dataset, entries []auditlog.Entry) {
	raw := ds.KV[categoryMergesKey]
	if raw == "" || len(entries) == 0 {
		return
	}
	var merges map[string]string
	if json.Unmarshal([]byte(raw), &merges) != nil || len(merges) == 0 {
		return
	}
	changed := false
	for _, e := range entries {
		if e.Command != "categories.merge" {
			continue
		}
		for _, c := range e.Changes {
			if c.Table == kernel.Categories.Table() && c.Removed() {
				if _, ok := merges[c.ID]; ok {
					delete(merges, c.ID)
					changed = true
				}
			}
		}
	}
	if !changed {
		return
	}
	nextKV := maps.Clone(ds.KV)
	if len(merges) == 0 {
		delete(nextKV, categoryMergesKey)
	} else if next, err := json.Marshal(merges); err == nil {
		nextKV[categoryMergesKey] = string(next)
	}
	ds.KV = nextKV
}

// matters reports whether commands changed something that the app works things out from.
func matters(entries []auditlog.Entry) bool {
	return slices.ContainsFunc(entries, func(e auditlog.Entry) bool {
		return !IsUpkeep(e.Command) && slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return replayTables[c.Table] })
	})
}

// onlyIn returns the entries of a history that another one does not have.
func onlyIn(entries, other []auditlog.Entry) []auditlog.Entry {
	have := make(map[string]bool, len(other))
	for _, e := range other {
		have[e.ID] = true
	}
	return slices.DeleteFunc(slices.Clone(entries), func(e auditlog.Entry) bool { return have[e.ID] })
}

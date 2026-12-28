// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// This file is the account book that TestRandomHouseholdBooks holds every device against. It knows
// what each command did to the money from its receipt, and works out what a household has to be from
// the commands that count. It shares no code with the merge.

// bookEffect is what one command did to the money, or all the money of a household.
type bookEffect struct {
	accounts map[string]int64
	budgets  int64
	goals    int64
	// steps are the parts of records that the command changed, from which value to which.
	steps []fieldStep
}

// fieldStep is one changed part of a record. A part that is not there has no value.
type fieldStep struct {
	record        recordRef
	field         string
	before, after string
}

type recordRef [2]string // table and id

// fieldSteps gives the parts of a record that differ.
func fieldSteps(t testing.TB, table, id string, before, after json.RawMessage) []fieldStep {
	parts := func(raw json.RawMessage) map[string]json.RawMessage {
		out := map[string]json.RawMessage{}
		if len(raw) == 0 || string(raw) == "null" {
			return out
		}
		tight := json.RawMessage(tightJSON(t, raw))
		if err := json.Unmarshal(tight, &out); err != nil {
			return map[string]json.RawMessage{"": tight} // a saved value is one part
		}
		return out
	}
	a, b := parts(before), parts(after)
	keys := maps.Clone(a)
	maps.Copy(keys, b)
	var out []fieldStep
	for k := range keys {
		if string(a[k]) != string(b[k]) {
			out = append(out, fieldStep{recordRef{table, id}, k, string(a[k]), string(b[k])})
		}
	}
	return out
}

func (e *bookEffect) add(o bookEffect, sign int64) {
	for id, v := range o.accounts {
		e.accounts[id] += sign * v
	}
	e.budgets += sign * o.budgets
	e.goals += sign * o.goals
}

func budgetPlanned(b domain.Budget) int64 {
	v := b.Limit.Amount
	for _, x := range b.PeriodBoosts {
		v += x
	}
	return v
}

func effectOfReceipt(t testing.TB, r kernel.Receipt) bookEffect {
	e := bookEffect{accounts: map[string]int64{}}
	read := func(raw json.RawMessage, into any) {
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatalf("receipt of %s: %v", r.Command, err)
		}
	}
	for _, c := range r.Changes {
		if byLoan(c.Table, c.ID) {
			continue
		}
		// How somebody looks at things is not in Activity, and goes with no command.
		if !joinedList(c.ID) && len(kernel.Describe([]kernel.Change{c})) > 0 {
			e.steps = append(e.steps, fieldSteps(t, c.Table, c.ID, c.Before, c.After)...)
		}
		for sign, raw := range map[int64]json.RawMessage{-1: c.Before, 1: c.After} {
			if len(raw) == 0 || string(raw) == "null" {
				continue
			}
			switch c.Table {
			case "transactions":
				var x domain.Transaction
				read(raw, &x)
				e.accounts[x.AccountID] += sign * x.Amount.Amount
			case "accounts":
				var x domain.Account
				read(raw, &x)
				e.accounts[x.ID] += sign * x.OpeningBalance.Amount
			case "budgets":
				var x domain.Budget
				read(raw, &x)
				e.budgets += sign * budgetPlanned(x)
			case "goals":
				var x domain.Goal
				read(raw, &x)
				e.goals += sign * x.CurrentAmount.Amount
			}
		}
	}
	return e
}

func effectOfHousehold(ds store.Dataset) bookEffect {
	e := bookEffect{accounts: map[string]int64{}}
	for _, x := range ds.Transactions {
		if !byLoan("transactions", x.ID) {
			e.accounts[x.AccountID] += x.Amount.Amount
		}
	}
	for _, x := range ds.Accounts {
		e.accounts[x.ID] += x.OpeningBalance.Amount
	}
	for _, x := range ds.Budgets {
		e.budgets += budgetPlanned(x)
	}
	for _, x := range ds.Goals {
		e.goals += x.CurrentAmount.Amount
	}
	return e
}

// record gives what a device has stored, and nothing when it is not there.
func bookRecord(ctx context.Context, app *appstate.App, k recordRef) json.RawMessage {
	rec, _, err := app.Store().GetRecord(ctx, k[0], k[1])
	if err != nil {
		return nil
	}
	return rec.Data
}

// countsInBooks reports an entry that did something of its own: not a list join and not housekeeping.
func countsInBooks(e auditlog.Entry) bool {
	return len(e.Changes) > 0 && !e.Whole && !strings.HasPrefix(e.Command, "history.") && e.Command != "sync.join"
}

// joinedList reports a saved value whose items of two devices are put together, so that its history is
// no chain of whole values.
func joinedList(id string) bool {
	for _, part := range []string{bills.PaidKey, "billmatch:refused", "saved-txn-views", "alert", "notif", "ismiss", "eclined", "emplate", "category-merges"} {
		if strings.Contains(id, part) {
			return true
		}
	}
	return false
}

// books is what all devices of one run did.
type books struct {
	t       *testing.T
	base    *appstate.App
	start   bookEffect
	effects map[string]bookEffect     // by entry
	receipt map[string]kernel.Receipt // by entry
	says    map[string]auditlog.Entry // the entries of the household that is checked
	whole   map[string]auditlog.Entry // the entries as they were when they still had their values
	seen    map[string]auditlog.Entry // every entry there ever was
	bulk    map[string][]string       // the payments of every bulk change, by its tag
	bulkAt  map[string]time.Time      // when that tag was last given
	server  map[string]bool           // the commands that count in the copy on the server
	counts  map[string]map[string]bool
	known   map[string]bool // contradictions that a person made on one device, not a sync
	names   map[recordRef]map[string]bool
	failed  map[string]int
}

const bulkInPart = "bulk change in part"

func newBooks(t *testing.T, base *appstate.App, ds store.Dataset) *books {
	b := &books{
		t: t, base: base, start: effectOfHousehold(ds), effects: map[string]bookEffect{}, receipt: map[string]kernel.Receipt{}, whole: map[string]auditlog.Entry{}, seen: map[string]auditlog.Entry{},
		bulk: map[string][]string{}, bulkAt: map[string]time.Time{}, server: map[string]bool{}, counts: map[string]map[string]bool{},
		known: map[string]bool{}, names: map[recordRef]map[string]bool{}, failed: map[string]int{},
	}
	b.read(ds)
	b.permit(ds)
	return b
}

// fail reports a problem; of one kind only the first three, because one mistake is found again after every sync.
func (b *books) fail(kind, format string, args ...any) {
	b.t.Helper()
	if b.failed[kind]++; b.failed[kind] <= 3 {
		b.t.Errorf("%s: %s", kind, fmt.Sprintf(format, args...))
	}
}

// read takes note of what a household shows: names, entries and the amounts of interest rows.
func (b *books) read(ds store.Dataset) {
	name := func(table, id string, names ...string) {
		k := recordRef{table, id}
		if b.names[k] == nil {
			b.names[k] = map[string]bool{}
		}
		for _, n := range names {
			b.names[k][n] = true
		}
	}
	cats := map[string]string{}
	for _, x := range ds.Categories {
		name("categories", x.ID, x.Name)
		cats[x.ID] = x.Name
	}
	for _, x := range ds.Transactions {
		name("transactions", x.ID, x.Payee, x.Desc)
	}
	accounts := map[string]string{}
	for _, x := range ds.Accounts {
		name("accounts", x.ID, x.Name)
		accounts[x.ID] = x.Name
	}
	for _, x := range ds.Transactions {
		if x.IsTransfer() && x.Amount.IsNegative() {
			name("transfer to", x.ID, accounts[x.TransferAccountID])
		}
	}
	for _, x := range ds.Budgets {
		name("budgets", x.ID, x.Name, cats[x.CategoryID])
	}
	for _, x := range ds.Goals {
		name("goals", x.ID, x.Name)
	}
	for _, x := range ds.Recurring {
		name("recurring", x.ID, x.Label)
	}
	for _, x := range ds.Documents {
		name("documents", x.ID, x.Filename)
	}
	for _, x := range ds.TxnLinks { // to a person it is a part of its payment
		name("txnlinks", x.ID, slices.Collect(maps.Keys(b.names[recordRef{"transactions", x.Primary()}]))...)
	}
	for _, e := range ds.AuditEntries {
		if was, ok := b.seen[e.ID]; !ok || was.Dropped && !e.Dropped {
			b.seen[e.ID] = e
		}
		for _, c := range e.Changes { // a link that somebody made and removed between two syncs
			var link domain.TxnLink
			if c.Table == "txnlinks" && json.Unmarshal(c.Record, &link) == nil {
				name(c.Table, c.ID, slices.Collect(maps.Keys(b.names[recordRef{"transactions", link.Primary()}]))...)
			}
		}
	}
}

// permit accepts the contradictions of a household before a sync: only what a sync adds is its mistake.
func (b *books) permit(ds store.Dataset) {
	for v := range b.contradictions(ds) {
		b.known[v] = true
	}
}

// did writes down what a device did since the last time.
func (b *books) did(d *reviewDevice) {
	if b.counts[d.devID] == nil {
		b.counts[d.devID] = maps.Clone(b.server)
	}
	d.rec.mu.Lock()
	defer d.rec.mu.Unlock()
	for _, r := range d.rec.list {
		if _, ok := b.effects[r.EntryID]; !ok && r.EntryID != "" {
			b.effects[r.EntryID] = effectOfReceipt(b.t, r)
			b.receipt[r.EntryID] = r
			b.counts[d.devID][r.EntryID] = true
		}
	}
}

// contradictions says what cannot be true together in one household.
func (b *books) contradictions(ds store.Dataset) map[string]bool {
	out := map[string]bool{}
	accounts, cats, txs, months := map[string]bool{}, map[string]bool{}, map[string]domain.Transaction{}, map[string]bool{}
	for _, x := range ds.Accounts {
		accounts[x.ID] = true
	}
	for _, x := range ds.Categories {
		cats[x.ID] = true
	}
	legs, sum := map[string]int{}, map[string]int64{}
	for _, x := range ds.Transactions {
		txs[x.ID] = x
		if x.TransferGroupID != "" {
			legs[x.TransferGroupID]++
			sum[x.TransferGroupID] += x.Amount.Amount
			if x.AccountID == "loan" {
				months[x.Date.UTC().Format("2006-01")] = true
			}
		}
		if !accounts[x.AccountID] || x.TransferAccountID != "" && !accounts[x.TransferAccountID] {
			out["payment without its account: "+x.ID] = true
		}
		if x.CategoryID != "" && !cats[x.CategoryID] {
			out["payment without its category: "+x.ID] = true
		}
		var parts int64
		for _, l := range x.Splits {
			parts += l.Amount.Amount
			if l.CategoryID != "" && !cats[l.CategoryID] {
				out["split line without its category: "+x.ID] = true
			}
		}
		if len(x.Splits) > 0 && parts != x.Amount.Amount {
			out["split that does not add up: "+x.ID] = true
		}
	}
	for g := range legs {
		if legs[g] != 2 || sum[g] != 0 {
			out["transfer not whole: "+g] = true
		}
	}
	for m := range months {
		if _, ok := txs["loan-interest-loan-"+m]; !ok {
			out["loan payment without its interest: "+m] = true
		}
	}
	for id := range txs {
		if m, ok := strings.CutPrefix(id, "loan-interest-loan-"); ok && !months[m] {
			out["loan interest without a payment: "+m] = true
		}
	}
	for _, x := range ds.Accounts {
		if !x.IsInstallment() {
			continue
		}
		loan := repay.NewBook(x, ds.Transactions, testNow())
		for _, month := range loan.PartMonths(repay.InterestPart, "", true) {
			if was, is, err := loan.Restate(repay.InterestPart, month); err != nil {
				out["interest that cannot be worked out: "+month+", "+err.Error()] = true
			} else if was != nil && is != nil {
				out[fmt.Sprintf("interest that is not what the payments make: %s is %d, not %d", month, was.Amount.Amount, is.Amount.Amount)] = true
			} else if was != nil {
				out["interest that the lender charged too: "+month] = true
			}
		}
	}
	for _, x := range ds.Budgets {
		if x.CategoryID != "" && !cats[x.CategoryID] {
			out["budget without its category: "+x.ID] = true
		}
	}
	people, events, tied := map[string]bool{"": true, domain.GroupOwnerID: true}, map[string]bool{"": true}, map[string][]string{}
	for _, x := range ds.Members {
		people[x.ID] = true
	}
	for _, x := range ds.Events {
		events[x.ID] = true
	}
	for _, x := range ds.Goals {
		tied["goal "+x.ID] = []string{x.OwnerID}
	}
	for _, x := range ds.Tasks {
		tied["task "+x.ID] = []string{x.MemberID}
	}
	for _, x := range ds.Transactions {
		tied["payment "+x.ID] = append([]string{x.MemberID}, x.MemberIDs...)
	}
	for what, ids := range tied {
		if slices.ContainsFunc(ids, func(id string) bool { return !people[id] }) {
			out["of somebody who is gone: "+what] = true
		}
	}
	for _, x := range ds.TxnLinks {
		if _, ok := txs[x.Primary()]; !events[x.EventID] || !ok {
			out["link that leads nowhere: "+x.ID] = true
		}
	}
	paid := map[string]json.RawMessage{}
	if raw := ds.KV[bills.PaidKey]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &paid); err != nil {
			out["paid marks cannot be read: "+err.Error()] = true
		}
	}
	for _, x := range ds.Recurring {
		if x.CategoryID != "" && !cats[x.CategoryID] {
			out["bill without its category: "+x.ID] = true
		}
		if x.AccountID != "" && !accounts[x.AccountID] {
			out["bill without its account: "+x.ID] = true
		}
		for back := -40; back <= 20; back++ {
			due := reviewDay(back)
			_, has := txs[transfer.RowID(bills.BookingID(x.ID, due), "transaction")]
			_, mark := paid["recurring:"+x.ID+"|"+due.Format("2006-01-02")]
			if has != mark {
				out[fmt.Sprintf("bill mark that is wrong: %s due %s, payment %v, mark %v", x.ID, due.Format("01-02"), has, mark)] = true
			}
		}
	}
	for tag, ids := range b.bulk {
		with, without := 0, 0
		for _, id := range ids {
			if x, ok := txs[id]; ok && slices.Contains(x.Tags, tag) {
				with++
			} else if ok {
				without++
			}
		}
		if with > 0 && without > 0 {
			out[bulkInPart+": "+tag] = true
		}
	}
	return out
}

// settled works out which commands count on a device after a sync or a choice. Those in Activity do.
// Of the others only those that Activity cleared by their age can: when they counted in the copies this
// one was made of, and what they did is still there.
func (b *books) settled(ds store.Dataset, now time.Time, from ...map[string]bool) map[string]bool {
	out := map[string]bool{}
	for _, e := range ds.AuditEntries {
		if countsInBooks(e) {
			out[e.ID] = true
		}
	}
	for _, m := range from {
		for id := range m {
			if clearedByAge(b.seen[id], now) {
				out[id] = true
			}
		}
	}
	return out
}

func clearedByAge(e auditlog.Entry, now time.Time) bool {
	return !e.At.IsZero() && e.At.Before(now.AddDate(0, -12, 2))
}

// repaired is what an entry of the app's own repairs did. It has no receipt, so its entry says it.
func (b *books) repaired(e auditlog.Entry) (out bookEffect) {
	for _, c := range e.Changes {
		if byLoan(c.Table, c.ID) {
			continue
		}
		if c.Removed() { // it keeps all of the record in place of its parts
			out.steps = append(out.steps, fieldSteps(b.t, c.Table, c.ID, c.Record, nil)...)
		}
		for _, f := range c.Fields {
			out.steps = append(out.steps, fieldStep{recordRef{c.Table, c.ID}, f.Key, tightJSON(b.t, f.Before), tightJSON(b.t, f.After)})
		}
	}
	return out
}

// byLoan reports whether a record is one that the app books next to the payments of a loan. No command decides
// what it is, but all payments together, see contradictions.
func byLoan(table, id string) bool {
	return table == "transactions" && strings.HasPrefix(id, "loan-interest-")
}

// tightJSON takes out the spaces that a record keeps from the file it was imported from.
func tightJSON(t testing.TB, raw json.RawMessage) string {
	var out bytes.Buffer
	if len(raw) == 0 {
		return ""
	}
	if err := json.Compact(&out, raw); err != nil {
		t.Fatalf("value %s: %v", raw, err)
	}
	return out.String()
}

// fieldRef is one part of one record.
type fieldRef struct {
	record recordRef
	field  string
}

// chain counts for each part of a record how often a command leaves a value and how often one arrives at it.
// When every record is what its commands make of it, everything cancels out.
type chain map[fieldRef]map[string]int

func (c chain) add(steps []fieldStep, sign int) {
	for _, x := range steps {
		k := fieldRef{x.record, x.field}
		if c[k] == nil {
			c[k] = map[string]int{}
		}
		c[k][x.before] -= sign
		c[k][x.after] += sign
	}
}

// open is how much does not cancel out in the parts that these steps touch.
func (c chain) open(steps []fieldStep) (n int) {
	seen := map[fieldRef]bool{}
	for _, x := range steps {
		k := fieldRef{x.record, x.field}
		if !seen[k] {
			seen[k] = true
			for _, v := range c[k] {
				n += max(v, -v)
			}
		}
	}
	return n
}

// effect is what a command did, and false when it is from before the run or did nothing of its own.
func (b *books) effect(id string) (bookEffect, bool) {
	e, ok := b.seen[id]
	if !ok || !countsInBooks(e) {
		return bookEffect{}, false
	}
	if e.Command == "sync.repair" {
		return b.repaired(e), true
	}
	effect, ours := b.effects[id]
	if says, here := b.says[id]; ours && here {
		effect = b.asItSays(says, effect)
	}
	return effect, ours
}

// asItSays is the effect of a command as its entry has it now. Two devices that book the same due dates of a bill each
// did it, and in the history only one of the two commands did. The other one goes on from where that left the bill.
func (b *books) asItSays(e auditlog.Entry, all bookEffect) bookEffect {
	r := b.receipt[e.ID]
	has := map[recordRef]auditlog.RecordChange{}
	for _, c := range e.Changes {
		has[recordRef{c.Table, c.ID}] = c
	}
	if e.Dropped { // after 90 days it only says which records it changed
		for _, c := range b.whole[e.ID].Changes {
			if now, there := has[recordRef{c.Table, c.ID}]; there && now.Before == c.Before {
				has[recordRef{c.Table, c.ID}] = c
			}
		}
	}
	given, later := map[recordRef]bool{}, map[recordRef]auditlog.RecordChange{}
	for _, c := range kernel.Describe(r.Changes) {
		k := recordRef{c.Table, c.ID}
		if says, there := has[k]; !there {
			given[k] = true
		} else if c.Table == "recurring" && says.Before != c.Before && !slices.ContainsFunc(says.Fields, func(f auditlog.FieldValues) bool { return f.Before == nil && f.After == nil }) {
			later[k] = says
		}
	}
	if len(given)+len(later) == 0 {
		return all
	}
	r.Changes = slices.DeleteFunc(slices.Clone(r.Changes), func(c kernel.Change) bool { return given[recordRef{c.Table, c.ID}] })
	for i, c := range r.Changes {
		says, other := later[recordRef{c.Table, c.ID}]
		if !other {
			continue
		}
		var before map[string]json.RawMessage
		if err := json.Unmarshal(c.Before, &before); err != nil {
			b.t.Fatal(err)
		}
		for _, f := range says.Fields {
			before[f.Key] = f.Before
		}
		raw, err := json.Marshal(before)
		if err != nil {
			b.t.Fatal(err)
		}
		r.Changes[i].Before = raw
	}
	return effectOfReceipt(b.t, r)
}

// check holds a device against the books: the money, each record and what cannot be true together.
func (b *books) check(ctx context.Context, d *reviewDevice, when string, ds store.Dataset, clock time.Time) {
	b.t.Helper()
	b.read(ds)
	b.says = make(map[string]auditlog.Entry, len(ds.AuditEntries))
	for _, e := range ds.AuditEntries {
		if b.says[e.ID] = e; !e.Dropped {
			b.whole[e.ID] = e
		}
	}
	counts := b.counts[d.devID]
	want := bookEffect{accounts: maps.Clone(b.start.accounts), budgets: b.start.budgets, goals: b.start.goals}
	open := chain{}
	records := map[recordRef]bool{}
	for id := range counts {
		if effect, ok := b.effect(id); ok {
			want.add(effect, 1)
			open.add(effect.steps, 1)
		}
	}
	for k := range open {
		records[k.record] = true
	}
	for id, e := range b.seen { // one that is too old to be in Activity can be the only one that changed a record
		if effect, ok := b.effect(id); ok && !counts[id] && clearedByAge(e, clock) {
			for _, x := range effect.steps {
				records[x.record] = true
			}
		}
	}
	for k := range records {
		open.add(fieldSteps(b.t, k[0], k[1], bookRecord(ctx, d.app, k), bookRecord(ctx, b.base, k)), 1)
	}
	// Activity clears what is older than twelve months on each device by itself, so it does not say whether
	// a command that old counts. It has to count either with everything it did or not at all.
	b.settleOld(counts, open, &want, clock)
	forgotten := b.forgotten(open, clock)
	if len(forgotten) > 0 {
		// The money and the records of this household cannot be worked out. What belongs together still can.
		b.t.Logf("%s on %s: older than Activity, and not to be checked: %v", when, d.devID, forgotten)
		open, want = nil, effectOfHousehold(ds)
	}
	got := effectOfHousehold(ds)
	for _, id := range slices.Sorted(maps.Keys(want.accounts)) {
		if got.accounts[id] != want.accounts[id] {
			b.fail("wrong account total", "%s on %s: %s is %d, its commands make %d", when, d.devID, id, got.accounts[id], want.accounts[id])
		}
	}
	if got.budgets != want.budgets {
		b.fail("wrong budget total", "%s on %s: %d, its commands make %d", when, d.devID, got.budgets, want.budgets)
	}
	if got.goals != want.goals {
		b.fail("wrong goal total", "%s on %s: %d, its commands make %d", when, d.devID, got.goals, want.goals)
	}
	for k, values := range open {
		maps.DeleteFunc(values, func(_ string, n int) bool { return n == 0 })
		if len(values) > 0 && !b.named(ctx, d, k, counts) {
			b.fail("record that its commands do not make", "%s on %s: %s %s %s %v", when, d.devID, k.record[0], k.record[1], k.field, values)
		}
	}
	for v := range b.contradictions(ds) {
		kind, rest, _ := strings.Cut(v, ": ")
		// Nobody has the entry any more that says which payments an old bulk change was about.
		unknown := kind == bulkInPart && clearedByAge(auditlog.Entry{At: b.bulkAt[rest]}, clock) &&
			slices.ContainsFunc(forgotten, func(k recordRef) bool { return slices.Contains(b.bulk[rest], k[1]) })
		if !b.known[v] && !unknown {
			b.fail(kind, "%s on %s: %s", when, d.devID, rest)
		}
	}
}

// settleOld finds out which commands older than twelve months count: those with which more of the records
// cancel out. Two can stand for each other, so they are tried alone and then in pairs.
func (b *books) settleOld(counts map[string]bool, open chain, want *bookEffect, clock time.Time) {
	flip := func(id string) {
		effect, _ := b.effect(id)
		sign := 1
		if counts[id] {
			sign = -1
			delete(counts, id)
		} else {
			counts[id] = true
		}
		open.add(effect.steps, sign)
		want.add(effect, int64(sign))
	}
	better := func(ids ...string) bool {
		var steps []fieldStep
		for _, id := range ids {
			effect, _ := b.effect(id)
			steps = append(steps, effect.steps...)
		}
		was := open.open(steps)
		for _, id := range ids {
			flip(id)
		}
		if open.open(steps) < was {
			return true
		}
		for _, id := range ids {
			flip(id)
		}
		return false
	}
	for changed := true; changed; {
		changed = false
		var unsure []string
		for _, id := range slices.Sorted(maps.Keys(b.seen)) {
			if effect, ok := b.effect(id); ok && clearedByAge(b.seen[id], clock) && open.open(effect.steps) > 0 {
				unsure = append(unsure, id)
			}
		}
		for i, id := range unsure {
			changed = better(id) || changed
			for _, other := range unsure[:i] {
				changed = !changed && better(id, other) || changed
			}
		}
	}
}

// forgotten gives the records that commands older than twelve months left in a way that none of them
// explains. When a device was away for that long, nobody has the entries any more that say which records
// belong together, so sync can only compare record by record.
func (b *books) forgotten(open chain, clock time.Time) (out []recordRef) {
	old := map[recordRef]bool{}
	for id, e := range b.seen {
		if effect, ok := b.effect(id); ok && clearedByAge(e, clock) {
			for _, x := range effect.steps {
				old[x.record] = true
			}
		}
	}
	for k, values := range open {
		if !old[k.record] || slices.Contains(out, k.record) {
			continue
		}
		for _, n := range values {
			if n != 0 {
				out = append(out, k.record)
				break
			}
		}
	}
	return out
}

// named reports the name of a budget that a counting command gave it. A new name stays when the money of
// the budget is taken from the other device, whatever the budget was called before.
func (b *books) named(ctx context.Context, d *reviewDevice, k fieldRef, counts map[string]bool) bool {
	if k.record[0] != "budgets" || k.field != "name" {
		return false
	}
	name := ""
	for _, x := range fieldSteps(b.t, k.record[0], k.record[1], nil, bookRecord(ctx, d.app, k.record)) {
		if x.field == "name" {
			name = x.after
		}
	}
	for id := range counts {
		effect, _ := b.effect(id)
		if slices.ContainsFunc(effect.steps, func(x fieldStep) bool { return x.record == k.record && x.field == "name" && x.after == name }) {
			return true
		}
	}
	return false
}

// lost gives the commands of was that are gone from now. Those in must have to be named to the person.
// Those in may can be: nothing of them is missing, such as a change together with its undo. A command
// that now has under the entry of another device is not gone, but one that was undone may be named.
func (b *books) lost(was, now store.Dataset, clock time.Time) (must, may []auditlog.Entry) {
	have, before := randomEntriesMap(now), randomEntriesMap(was)
	undoneWas, undoneNow := undoneIn(was), undoneIn(now)
	a, z := recordsOf(was), recordsOf(now)
	for _, e := range was.AuditEntries {
		if _, ok := have[e.ID]; ok || !countsInBooks(e) || syncengine.IsUpkeep(e.Command) {
			continue
		}
		if slices.ContainsFunc(now.AuditEntries, func(n auditlog.Entry) bool {
			_, old := before[n.ID]
			return !old && randomSameWork(e, n) && (undoneWas[e.ID] || !undoneNow[n.ID])
		}) {
			if undoneWas[e.ID] || len(e.Undoes) > 0 {
				may = append(may, e)
			}
			continue
		}
		may = append(may, e)
		if !clearedByAge(e, clock) && touchesOther(e, a, z) && !sameUndoStays(e, before, now, undoneNow) && !bookedByOthers(e, now, undoneNow) {
			must = append(must, e)
		}
	}
	// An undo that was put back takes nothing away when both are gone.
	undoes := map[string]string{}
	for _, e := range may {
		if len(e.Undoes) == 1 {
			undoes[e.ID] = e.Undoes[0]
		}
	}
	put := map[string]bool{}
	for id, of := range undoes {
		if undoes[of] != "" {
			put[id], put[of] = true, true
		}
	}
	// Neither does a command with its undo when the device had done the same once more, and that stays.
	for id, of := range undoes {
		e := before[of]
		if slices.ContainsFunc(now.AuditEntries, func(n auditlog.Entry) bool {
			_, old := before[n.ID]
			return old && !undoneWas[n.ID] && !undoneNow[n.ID] && randomSameWork(e, n)
		}) && slices.ContainsFunc(may, func(x auditlog.Entry) bool { return x.ID == of }) {
			put[id], put[of] = true, true
		}
	}
	return slices.DeleteFunc(must, func(e auditlog.Entry) bool { return put[e.ID] }), may
}

// sameUndoStays reports that e took back a command that is gone too, and that now still has the same command
// with the same undo. That happens when a device did, undid, did and undid the same: one of the two pairs
// stands for both, nothing of value is missing and Activity still tells what happened.
func sameUndoStays(e auditlog.Entry, before map[string]auditlog.Entry, now store.Dataset, undoneNow map[string]bool) bool {
	if len(e.Undoes) != 1 {
		return false
	}
	of, ok := before[e.Undoes[0]]
	have := randomEntriesMap(now)
	if _, stays := have[of.ID]; !ok || stays {
		return false
	}
	return slices.ContainsFunc(now.AuditEntries, func(n auditlog.Entry) bool {
		return len(n.Undoes) == 1 && !undoneNow[n.ID] && randomSameWork(e, n) && randomSameWork(of, have[n.Undoes[0]])
	})
}

// bookedByOthers reports whether other commands say of every due date that this one booked that they booked it, in the
// same way, and the bills go on no earlier than where it left them.
func bookedByOthers(e auditlog.Entry, now store.Dataset, undoneNow map[string]bool) bool {
	if e.Command != "recurring.postDue" {
		return false
	}
	made, next := map[string]bool{}, map[string]time.Time{}
	for _, n := range now.AuditEntries {
		for _, c := range n.Changes {
			if !undoneNow[n.ID] && c.Added() {
				made[c.Table+c.ID+c.After] = true
			}
		}
	}
	for _, r := range now.Recurring {
		next[r.ID] = r.NextDue
	}
	return !slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool {
		switch {
		case joinedList(c.ID):
			return false
		case c.Table == "recurring":
			var left time.Time
			at := slices.IndexFunc(c.Fields, func(f auditlog.FieldValues) bool { return f.Key == "nextDue" })
			return at < 0 || json.Unmarshal(c.Fields[at].After, &left) != nil || next[c.ID].Before(left)
		}
		return !made[c.Table+c.ID+c.After]
	})
}

// undoneIn gives the commands whose work is undone. An undo that was undone itself does not count.
func undoneIn(ds store.Dataset) map[string]bool {
	entries := slices.Clone(ds.AuditEntries)
	slices.SortStableFunc(entries, func(a, b auditlog.Entry) int { return b.At.Compare(a.At) })
	out := map[string]bool{}
	for _, e := range entries { // the newest first
		if !out[e.ID] {
			for _, id := range e.Undoes {
				out[id] = true
			}
		}
	}
	return out
}

// touchesOther reports that a record of the command is not the same on both sides, so something of it can be missing.
func touchesOther(e auditlog.Entry, a, b map[recordRef]string) bool {
	return slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool {
		k := recordRef{c.Table, c.ID}
		return !joinedList(c.ID) && a[k] != b[k]
	})
}

func recordsOf(ds store.Dataset) map[recordRef]string {
	out := map[recordRef]string{}
	put := func(table, id string, v any) {
		raw, _ := json.Marshal(v) // the types of a household always encode
		out[recordRef{table, id}] = string(raw)
	}
	for _, x := range ds.Transactions {
		put("transactions", x.ID, x)
	}
	for _, x := range ds.Accounts {
		put("accounts", x.ID, x)
	}
	for _, x := range ds.Budgets {
		put("budgets", x.ID, x)
	}
	for _, x := range ds.Goals {
		put("goals", x.ID, x)
	}
	for _, x := range ds.Recurring {
		put("recurring", x.ID, x)
	}
	for _, x := range ds.Documents {
		put("documents", x.ID, x)
	}
	for _, x := range ds.Categories {
		put("categories", x.ID, x)
	}
	for id, x := range ds.KV {
		out[recordRef{"appkv", id}] = x
	}
	for id, x := range ds.SettingsKV {
		out[recordRef{"settingskv", id}] = x
	}
	return out
}

// calls reports whether a line in the list of what is gone can stand for this command.
func (b *books) calls(line settings.DroppedChange, e auditlog.Entry) bool {
	if line.Kind == "transfer" { // it names the account that got the money, with the amount
		return line.Amount.IsPositive() && slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool {
			return c.Added() && b.names[recordRef{"transfer to", c.ID}][line.Name]
		})
	}
	kinds := []string{e.Action, "updated", "bulk"}
	switch {
	case len(e.Undoes) > 0:
		kinds = []string{e.Action, "undone"}
	case e.Command == "recurring.pay":
		kinds = []string{"paid"}
	case e.Command == "recurring.postDue":
		kinds = []string{"posted-bills"}
	case e.Command == "documents.add":
		kinds = []string{"imported"}
	case e.Command == "budgets.cover":
		kinds = []string{"moved"}
	case e.Command == "accounts.remove":
		kinds = []string{"deleted", "kept-account"}
	}
	if line.Name == "" { // a saved value has a kind of its own and no name
		return !slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return c.Table != "appkv" && c.Table != "settingskv" })
	}
	return slices.Contains(kinds, line.Kind) && slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool {
		return c.Name == line.Name || b.names[recordRef{c.Table, c.ID}][line.Name]
	})
}

// told holds the list a person is shown against what is gone: every loss has a line of its own with a
// right name, and no line names a change that is still there.
func (b *books) told(what, when string, must, may []auditlog.Entry, lines []settings.DroppedChange) {
	b.t.Helper()
	lines = b.ofImports(what, when, may, lines)
	pair := func(n, m int, fits func(i, j int) bool) (alone int) {
		of := map[int]int{}
		var try func(i int, seen map[int]bool) bool
		try = func(i int, seen map[int]bool) bool {
			for j := range m {
				if seen[j] || !fits(i, j) {
					continue
				}
				seen[j] = true
				if was, taken := of[j]; !taken || try(was, seen) {
					of[j] = i
					return true
				}
			}
			return false
		}
		for i := range n {
			if !try(i, map[int]bool{}) {
				return i
			}
		}
		return -1
	}
	if i := pair(len(must), len(lines), func(i, j int) bool { return b.calls(lines[j], must[i]) }); i >= 0 {
		b.fail("loss that is not named", "%s, %s: %s (%s); gone %s, named %s", when, what, must[i].Command, must[i].ID, formatAuditCmds(must), formatDroppedList(lines))
	}
	unknown := 0 // links without their values, whose payment can be gone as well: nobody can say any more what they were
	for _, e := range may {
		if e.Dropped && !slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return c.Table != "txnlinks" }) {
			unknown++
		}
	}
	for _, l := range lines {
		if l.Name == "" && slices.Contains([]string{"added", "updated", "deleted", "undone", "redone", "bulk"}, l.Kind) {
			if unknown--; unknown >= 0 {
				continue
			}
			b.fail("change without a name", "%s, %s: %s; gone %s, named %s", when, what, l.Kind, formatAuditCmds(may), formatDroppedList(lines))
		}
	}
	named := slices.DeleteFunc(slices.Clone(lines), func(l settings.DroppedChange) bool { return l.Name == "" })
	if i := pair(len(named), len(may), func(i, j int) bool { return b.calls(named[i], may[j]) }); i >= 0 {
		b.fail("wrong name", "%s, %s: %s %q; gone %s, named %s", when, what, named[i].Kind, named[i].Name, formatAuditCmds(may), formatDroppedList(lines))
	}
}

// ofImports checks the lines that name the payments of an import, and returns the others. Each has to name a payment of
// its own that one of the imports had added.
func (b *books) ofImports(what, when string, may []auditlog.Entry, lines []settings.DroppedChange) (others []settings.DroppedChange) {
	b.t.Helper()
	used := map[string]bool{}
	for _, l := range lines {
		if l.Kind != "payment" {
			others = append(others, l)
			continue
		}
		found := false
		for _, e := range may {
			for _, c := range e.Changes {
				if !found && e.Command == "documents.add" && c.Table == "transactions" && c.Added() && !used[c.ID] && b.names[recordRef{c.Table, c.ID}][l.Name] {
					used[c.ID], found = true, true
				}
			}
		}
		if !found || l.Amount.IsZero() || l.Day.IsZero() {
			b.fail("wrong payment of an import", "%s, %s: %+v; gone %s", when, what, l, formatAuditCmds(may))
		}
	}
	return others
}

func booksUSD(cents int64) *money.Money {
	m := money.New(cents, "USD")
	return &m
}

// One device did, undid, did and undid the same. One pair of the two is enough in Activity. A pair that is
// gone altogether, or an undo whose command stayed, has to be named.
func TestBooksCountOneOfTwoEqualUndonePairsAsEnough(t *testing.T) {
	entry := func(id, undoes, before, after string) auditlog.Entry {
		e := auditlog.Entry{ID: id, Command: "budgets.cover", Changes: auditlog.Changes{{Table: "budgets", ID: "food", Before: before, After: after}}}
		if undoes != "" {
			e.Command, e.Undoes = "budgets.cover.undo", []string{undoes}
		}
		return e
	}
	do, undo := entry("do", "", "a", "b"), entry("undo", "do", "b", "a")
	again, undoAgain := entry("again", "", "a", "b"), entry("undo-again", "again", "b", "a")
	was := store.Dataset{Budgets: []domain.Budget{{ID: "food"}}, AuditEntries: []auditlog.Entry{do, undo, again, undoAgain}}
	for name, c := range map[string]struct {
		stay []auditlog.Entry
		want bool
	}{
		"one pair stays":          {[]auditlog.Entry{again, undoAgain}, false},
		"no pair stays":           {nil, true},
		"only the command stays":  {[]auditlog.Entry{again}, true},
		"what was undone is back": {[]auditlog.Entry{do, again, undoAgain}, true},
	} {
		now := store.Dataset{Budgets: []domain.Budget{{ID: "food", Name: "changed"}}, AuditEntries: c.stay}
		must, _ := (&books{}).lost(was, now, time.Time{})
		if got := slices.ContainsFunc(must, func(e auditlog.Entry) bool { return e.ID == "undo" }); got != c.want {
			t.Errorf("%s: the undo has to be named: %v, want %v", name, got, c.want)
		}
	}
}

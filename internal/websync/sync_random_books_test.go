// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// booksMode is a kind of random run.
type booksMode struct {
	name    string
	devices int
	// longest is how far the clock may jump in all. Zero means that no time passes.
	longest time.Duration
}

const booksDay = 24 * time.Hour

var booksModes = []booksMode{
	{"four", 4, 0},
	{"two", 2, 0},
	{"days", 4, 330 * booksDay},
	{"year", 4, 5 * 365 * booksDay},
}

// TestRandomHouseholdBooks drives a household with a loan, bills that post themselves and categories
// that get merged through random work on two or four devices whose clocks differ. Connections break in
// the middle of a choice, conflicts stay open while work goes on, a refused choice is followed by
// another one, two devices choose at the same moment, devices reopen, and in two of the modes months
// pass, old history is cleared and the server clears its log. After every sync and choice it holds
// the device against the books of sync_books_test.go:
//   - every total and every record is what the commands that count make of it,
//   - bills, marks, transfers, loan interest, categories and bulk changes fit together,
//   - what is gone was named before the choice and after it, by its right name, and is in a copy, and
//   - in the end every device is the same and none is stuck.
//
// Every test run does two seeds of each mode. For a long one set SYNC_BOOKS_SEEDS, and SYNC_BOOKS_FROM
// and SYNC_BOOKS_MODES (such as "four,days") to split it into parts. SYNC_BOOKS_TRACE=1 tells each step.
func TestRandomHouseholdBooks(t *testing.T) {
	seeds, from := envIntOr("SYNC_BOOKS_SEEDS", 2), envIntOr("SYNC_BOOKS_FROM", 0)
	only := os.Getenv("SYNC_BOOKS_MODES")
	for _, mode := range booksModes {
		if only != "" && !slices.Contains(strings.Split(only, ","), mode.name) {
			continue
		}
		for seed := from; seed < from+seeds; seed++ {
			t.Run(fmt.Sprintf("%s-%03d", mode.name, seed), func(t *testing.T) {
				t.Parallel()
				r2WithTimeout(t, 3*time.Minute, func(ctx context.Context) { newBooksRun(t, ctx, mode, seed).play() })
			})
		}
	}
}

// seedBooksHousehold has a loan, bills that post themselves and categories to merge. A new one has no
// list of paid bills yet, so that several devices can be the first to write one.
func seedBooksHousehold(t *testing.T, isNew bool) []byte {
	t.Helper()
	ds, err := store.Import(seedReviewHouseholdWithAutopost(t))
	if err != nil {
		t.Fatal(err)
	}
	withLoan, err := store.Import(seedReviewHouseholdWithLoan(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range withLoan.Accounts {
		if a.ID == "loan" {
			ds.Accounts = append(ds.Accounts, a)
		}
	}
	for i := range 4 {
		id := fmt.Sprintf("m%d", i)
		ds.Categories = append(ds.Categories, domain.Category{ID: id, Name: "More " + id, Kind: domain.KindExpense})
		ds.Transactions[40+i].CategoryID = id
	}
	ds.Members = []domain.Member{{ID: "owner", Name: "Owner", Role: domain.RoleOwner, IsDefault: true}}
	for i := range 4 {
		ds.Members = append(ds.Members, domain.Member{ID: booksPerson(i), Name: fmt.Sprintf("Person %d", i), Order: i + 1})
	}
	ds.Events = append(ds.Events, domain.Event{ID: "event-trip", Name: "Trip", Start: reviewDay(5), CreatedAt: reviewDay(6)})
	if isNew {
		delete(ds.KV, bills.PaidKey)
	}
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// brokenChoice is a choice whose connection went away. A later sync carries it out.
type brokenChoice struct{ local, server store.Dataset }

type booksRun struct {
	t      *testing.T
	ctx    context.Context
	mode   booksMode
	rng    *rand.Rand
	srv    *r2Server
	books  *books
	devs   []*reviewDevice
	clocks []func() time.Time
	jumped atomic.Int64
	ticks  atomic.Int64
	step   int
	// sides are the two copies that the last choice of each device was made between.
	sides  []brokenChoice
	broken map[int]brokenChoice
	// announced are losses a device was told of in a choice that broke off; it may not hear of them again.
	announced map[string]bool
	server    store.Dataset
}

func newBooksRun(t *testing.T, ctx context.Context, mode booksMode, seed int) *booksRun {
	r := &booksRun{
		t: t, ctx: ctx, mode: mode, rng: rand.New(rand.NewPCG(uint64(seed), 90210)), srv: newR2ServerWay(t, false),
		sides: make([]brokenChoice, mode.devices), broken: map[int]brokenChoice{}, announced: map[string]bool{},
	}
	raw := seedBooksHousehold(t, seed%2 == 1)
	base, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := base.ImportJSON(raw); err != nil {
		t.Fatal(err)
	}
	afternoon := time.Now().UTC().Truncate(booksDay).Add(15 * time.Hour)
	user := fmt.Sprintf("books-%s-%d", mode.name, seed)
	for i := range mode.devices {
		hours := time.Duration([]int{0, 3, -5, 11}[i]) * time.Hour
		r.clocks = append(r.clocks, func() time.Time {
			return afternoon.Add(hours + time.Duration(r.jumped.Load()) + time.Duration(r.ticks.Add(1))*time.Millisecond)
		})
		opts := r.boot(i)
		opts.setPasscode = true
		d := bootR2Device(t, ctx, r.srv, fmt.Sprintf("%s-%c", user, 'a'+i), opts)
		if i == 0 {
			if err := d.app.ImportJSON(raw); err != nil {
				t.Fatal(err)
			}
			d.signInAndStart(ctx, r.srv, user, true, "")
		} else {
			d.signInAndStart(ctx, r.srv, user, false, r2ServerWorkspaceID(t, ctx, r.devs[0].r2Device))
		}
		r.devs = append(r.devs, wrapReviewDevice(t, d))
	}
	for range 2 {
		for _, d := range r.devs {
			d.sync(ctx)
		}
	}
	r.server = r.devs[0].data()
	r.books = newBooks(t, base, r.server)
	for _, d := range r.devs {
		d.rec.list = nil
		r.books.did(d)
	}
	return r
}

func (r *booksRun) boot(i int) r2BootOpts {
	return r2BootOpts{now: r.clocks[i], kept: func(local, server []byte) {
		var both brokenChoice
		var err error
		if both.local, err = store.Import(local); err == nil {
			both.server, err = store.Import(server)
		}
		if err != nil {
			r.t.Errorf("copy of a conflict: %v", err)
		}
		r.sides[i] = both
	}}
}

func (r *booksRun) trace(format string, args ...any) {
	if os.Getenv("SYNC_BOOKS_TRACE") != "" {
		r.t.Logf("step %d "+format, append([]any{r.step}, args...)...)
	}
}

// traceRecord tells the commands that touched the record in SYNC_BOOKS_RECORD, such as "bc0", on one side.
func (r *booksRun) traceRecord(side string, ds store.Dataset) {
	id := os.Getenv("SYNC_BOOKS_RECORD")
	if id == "" {
		return
	}
	entries := slices.Clone(ds.AuditEntries)
	auditlog.Sort(entries)
	for _, e := range entries {
		for _, c := range e.Changes {
			if c.ID == id && r.books.effects[e.ID].accounts != nil {
				r.trace("  %s has %s %.6s undoes %.6s of %s, cleared %v: %.6s>%.6s %d records", side, e.Command, e.ID, strings.Join(e.Undoes, ","), e.At.Format("06-01-02 15:04:05"), e.Dropped, c.Before, c.After, len(e.Changes))
			}
		}
	}
}

func (r *booksRun) play() {
	for range 14 {
		for range 1 + r.rng.IntN(6) {
			r.work(r.rng.IntN(len(r.devs)))
		}
		if r.mode.longest > 0 {
			r.pass()
		}
		switch r.rng.IntN(8) {
		case 0: // a conflict stays open and work goes on
			r.sync(r.rng.IntN(len(r.devs)))
		case 1:
			r.chooseAtOnce()
		case 2: // nobody syncs
		default:
			r.settle(r.rng.IntN(len(r.devs)))
		}
	}
	for range 4 {
		for i := range r.devs {
			r.settle(i)
		}
	}
	r.same()
}

// pass lets months go by now and then, and clears history and the server's log as they are cleared.
func (r *booksRun) pass() {
	if by := time.Duration(30+r.rng.IntN(90)) * booksDay; r.rng.IntN(4) == 0 && time.Duration(r.jumped.Load())+by < r.mode.longest {
		r.jumped.Add(int64(by))
		r.clearServerLog()
	}
	d := r.devs[r.rng.IntN(len(r.devs))]
	r.see(d)
	d.must("save", d.keeper.Save(r.ctx))         // the app saves by itself soon after each change
	if waits, _ := d.syncer.Unsynced(); !waits { // as internal/routines asks before it clears
		_, err := d.host.Kernel.TrimHistory(r.ctx)
		d.must("clear history", err)
	}
}

// clearServerLog does what the server does with changes that are older than thirty days.
func (r *booksRun) clearServerLog() {
	db, err := sql.Open("sqlite3", "file:"+strings.ReplaceAll(r.srv.dbPath, `\`, "/")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		r.t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`INSERT OR REPLACE INTO change_hash(user_id,workspace_id,seq,chain_hash) SELECT user_id,workspace_id,seq,chain_hash FROM change_log WHERE seq<=(SELECT COALESCE(MAX(covers_seq),0) FROM ws_snapshot) AND chain_hash<>''`,
		`DELETE FROM change_log WHERE seq<=(SELECT COALESCE(MAX(covers_seq),0) FROM ws_snapshot)`,
	} {
		if _, err := db.ExecContext(r.ctx, q); err != nil {
			r.t.Fatal(err)
		}
	}
}

// see writes down what a device did and returns what it has.
func (r *booksRun) see(d *reviewDevice) store.Dataset {
	r.books.did(d)
	ds := d.data()
	r.books.read(ds)
	r.books.permit(ds)
	return ds
}

func (r *booksRun) when() string { return fmt.Sprintf("step %d", r.step) }

// arrived writes down that the server and this device have the same.
func (r *booksRun) arrived(d *reviewDevice, now store.Dataset, counts map[string]bool) {
	r.server = now
	r.books.server = counts
	r.books.counts[d.devID] = maps.Clone(counts)
	r.books.permit(now)
}

// sync syncs one device and leaves a conflict open.
func (r *booksRun) sync(i int) (conflict bool) {
	d := r.devs[i]
	was := r.see(d)
	before, err := d.syncer.SyncStatus(r.ctx)
	d.must("status", err)
	state := d.sync(r.ctx)
	now := d.data()
	r.books.read(now)
	st, err := d.syncer.SyncStatus(r.ctx)
	d.must("status", err)
	r.trace("%s syncs: %s", d.devID, state)
	choice, wasBroken := r.broken[i]
	must, may := r.books.lost(was, now, r.clocks[i]())
	if len(may) > 0 {
		for _, e := range may {
			r.trace("  %s loses %s %.6s undoes %.6s", d.devID, e.Command, e.ID, strings.Join(e.Undoes, ","))
		}
		r.traceRecord("this device before", was)
		r.traceRecord("this device after", now)
	}
	// The report of an earlier sync stays until there is a new one.
	if names := st.ReplacedNames; len(must) > 0 || len(names) > 0 && formatDroppedList(names) != formatDroppedList(before.ReplacedNames) {
		r.books.told("the device that receives", r.when()+" "+d.devID, must, may, names)
		r.copied(d, must, was)
	}
	switch state {
	case settings.SyncDone:
		counts := r.books.settled(now, r.clocks[i](), r.books.server)
		if wasBroken {
			counts = r.books.settled(now, r.clocks[i](), r.books.counts[d.devID])
			delete(r.broken, i)
			if st.Settled != nil {
				r.gone(i, "the report of a choice that broke off", choice, now, st.Settled.Dropped)
			}
		}
		r.books.counts[d.devID] = counts
		r.books.check(r.ctx, d, r.when()+" synced", now, r.clocks[i]())
		r.arrived(d, now, counts)
	case settings.SyncConflict:
		delete(r.broken, i)
		// What did not collide may have been combined before.
		r.books.counts[d.devID] = r.books.settled(now, r.clocks[i](), r.books.counts[d.devID])
		r.books.check(r.ctx, d, r.when()+" waiting for a choice", now, r.clocks[i]())
	default:
		r.books.fail("sync that fails", "%s %s: %s %s", r.when(), d.devID, state, st.Reason)
	}
	return state == settings.SyncConflict
}

// gone holds a list against what the two sides of a choice had and the household has not.
func (r *booksRun) gone(i int, what string, sides brokenChoice, now store.Dataset, lines []settings.DroppedChange) (must []auditlog.Entry) {
	d := r.devs[i]
	clock := r.clocks[i]()
	must, may := r.books.lost(sides.server, now, clock)
	there := randomEntriesMap(sides.server)
	mustHere, mayHere := r.books.lost(sides.local, now, clock)
	both := func(e auditlog.Entry) bool { _, ok := there[e.ID]; return ok }
	must = append(must, slices.DeleteFunc(mustHere, both)...)
	may = append(may, slices.DeleteFunc(mayHere, both)...)
	must = slices.DeleteFunc(must, func(e auditlog.Entry) bool { return r.announced[d.devID+e.ID] })
	r.books.told(what, r.when()+" "+d.devID, must, may, lines)
	return must
}

// allGone reports that a payment was not there any more when what a command did to it was lost: somebody split it,
// removed it, and then both are lost. A copy would have nothing that is missing now.
func allGone(e auditlog.Entry, had []store.Dataset) bool {
	return !slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool {
		return c.Table != "transactions" || slices.ContainsFunc(had, func(ds store.Dataset) bool {
			return slices.ContainsFunc(ds.Transactions, func(t domain.Transaction) bool { return t.ID == c.ID })
		})
	})
}

// copied reports losses that no copy on the device has. had is what was there before.
func (r *booksRun) copied(d *reviewDevice, lost []auditlog.Entry, had ...store.Dataset) {
	if len(lost) == 0 {
		return
	}
	safety, err := d.dev.Safety(r.ctx)
	d.must("copies", err)
	have := map[string]bool{}
	for _, c := range safety.Copies {
		f, err := d.dev.CopyFile(r.ctx, c.ID)
		d.must("copy", err)
		ds, err := store.Import(f.Data)
		d.must("read a copy", err)
		for _, e := range ds.AuditEntries {
			have[e.ID] = true
		}
	}
	for _, e := range lost {
		// When only a removal is lost, what was removed is back, and there is nothing to keep.
		removal := !slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return !c.Removed() })
		if !have[e.ID] && !removal && !allGone(e, had) {
			r.books.fail("loss that is in no copy", "%s %s: %s", r.when(), d.devID, e.Command)
		}
	}
}

func (r *booksRun) reopen(i int) *reviewDevice {
	d := r.devs[i]
	d.must("save", d.keeper.Save(r.ctx))
	d.syncer.Close()
	opts := r.boot(i)
	opts.disk, opts.ck, opts.jar = d.disk, d.ck, d.jar
	next := wrapReviewDevice(r.t, bootR2Device(r.t, r.ctx, r.srv, d.devID, opts))
	next.must("unlock", next.syncer.Unlock(r.ctx, r2Passcode))
	next.rec.list = d.rec.list
	r.devs[i] = next
	return next
}

// choose settles the conflict that is open on a device in a random way. It reports whether that worked.
func (r *booksRun) choose(i int) bool {
	if r.rng.IntN(5) == 0 {
		r.reopen(i)
	}
	c, err := r.devs[i].syncer.Conflict(r.ctx)
	r.devs[i].must("conflict", err)
	how := settings.ResolveCombine
	switch n := r.rng.IntN(8); {
	case n == 0 || c.CombineBlocked && n < 4:
		how = settings.ResolveHere
	case n == 1 || c.CombineBlocked:
		how = settings.ResolveServer
	}
	left := -1
	if r.rng.IntN(5) == 0 {
		left = r.rng.IntN(5)
	}
	return r.take(i, how, left)
}

// take makes one choice on a device and reports whether that worked. The connection goes away after this
// many calls; with -1 it stays.
func (r *booksRun) take(i int, how settings.Resolution, calls int) bool {
	d := r.devs[i]
	local := r.see(d)
	c, err := d.syncer.Conflict(r.ctx)
	d.must("conflict", err)
	if c.ID == "" {
		return false
	}
	cut := calls >= 0
	if cut {
		var n atomic.Int64
		d.caller.setHook(func(context.Context, string) error {
			if n.Add(1) > int64(calls) {
				return errors.New("offline")
			}
			return nil
		})
	}
	err = d.syncer.Resolve(r.ctx, c.ID, how)
	d.caller.setHook(nil)
	r.trace("%s chooses %s, broken off %v: %v", d.devID, how, cut, err)
	return r.chosen(i, how, c, local, cut, err)
}

// withoutEntries leaves the commands that Activity of this copy had cleared before the choice. What the
// copy still had and the result has not was dropped by the choice, however old it is.
func withoutEntries(counts map[string]bool, copied store.Dataset) map[string]bool {
	out := maps.Clone(counts)
	for _, e := range copied.AuditEntries {
		delete(out, e.ID)
	}
	return out
}

// chosen checks what a choice did. It reports whether the conflict is over.
func (r *booksRun) chosen(i int, how settings.Resolution, c settings.Conflict, local store.Dataset, cut bool, err error) bool {
	d := r.devs[i]
	now := d.data()
	r.books.read(now)
	left, cerr := d.syncer.Conflict(r.ctx)
	d.must("conflict", cerr)
	// A refused choice leaves the conflict open, renewed under a new name when something had changed.
	if left.ID == c.ID || left.ID != "" && maps.Equal(recordsOf(local), recordsOf(now)) {
		if must, _ := r.books.lost(local, now, r.clocks[i]()); len(must) > 0 {
			r.books.fail("refused choice that changed something", "%s %s: %s", r.when(), d.devID, formatAuditCmds(must))
		}
		same := formatDroppedList(left.CombineDrops) == formatDroppedList(c.CombineDrops) && fmt.Sprintf("%+v", left.Differences) == fmt.Sprintf("%+v", c.Differences) && left.More == c.More
		if !cut && same {
			r.trace("%s is refused although nothing it was shown is different: %v", d.devID, err)
		}
		return false
	}
	st, serr := d.syncer.SyncStatus(r.ctx)
	d.must("status", serr)
	sides := r.sides[i]
	r.traceRecord("this device", sides.local)
	r.traceRecord("the server", sides.server)
	r.traceRecord("the result", now)
	var counts map[string]bool
	switch how {
	case settings.ResolveHere:
		counts = r.books.settled(now, r.clocks[i](), withoutEntries(r.books.counts[d.devID], sides.local))
	default:
		counts = r.books.settled(now, r.clocks[i](), withoutEntries(r.books.server, sides.server))
	}
	r.books.counts[d.devID] = counts
	if how == settings.ResolveCombine {
		must := r.gone(i, "the list before the choice", sides, now, c.CombineDrops)
		if err != nil {
			for _, e := range must {
				r.announced[d.devID+e.ID] = true
			}
		}
	}
	r.books.check(r.ctx, d, r.when()+" chose "+string(how), now, r.clocks[i]())
	if left.ID != "" { // the choice was made, and the server has something new that collides with the result
		return false
	}
	if err != nil {
		r.broken[i] = sides
		if r.rng.IntN(2) == 0 {
			r.reopen(i)
		}
		return true
	}
	if st.Settled == nil {
		r.books.fail("choice without a report", "%s %s: %s", r.when(), d.devID, how)
	} else {
		r.copied(d, r.gone(i, "the report after "+string(how), sides, now, st.Settled.Dropped), sides.local, sides.server)
		if how == settings.ResolveCombine && formatDroppedList(c.CombineDrops) != formatDroppedList(st.Settled.Dropped) {
			r.books.fail("report that is not what was shown before", "%s %s: %s, then %s", r.when(), d.devID, formatDroppedList(c.CombineDrops), formatDroppedList(st.Settled.Dropped))
		}
	}
	r.arrived(d, now, counts)
	return true
}

// settle syncs a device and chooses until nothing waits any more.
func (r *booksRun) settle(i int) {
	for range 8 {
		if !r.sync(i) {
			return
		}
		r.choose(i)
	}
	r.books.fail("device that is stuck", "%s %s", r.when(), r.devs[i].devID)
}

// chooseAtOnce lets two devices choose Combine both at the same moment: the second one does so between
// two of the calls that the first one makes to the server.
func (r *booksRun) chooseAtOnce() {
	i := r.rng.IntN(len(r.devs))
	j := (i + 1 + r.rng.IntN(len(r.devs)-1)) % len(r.devs)
	two := []int{i, j}
	var open [2]settings.Conflict
	for n, k := range two {
		r.sync(k)
		c, err := r.devs[k].syncer.Conflict(r.ctx)
		r.devs[k].must("conflict", err)
		open[n] = c
	}
	if open[0].ID != "" && open[1].ID != "" && !open[0].CombineBlocked && !open[1].CombineBlocked {
		var local [2]store.Dataset
		var errs [2]error
		for n, k := range two {
			local[n] = r.see(r.devs[k])
		}
		second := sync.OnceFunc(func() { errs[1] = r.devs[j].syncer.Resolve(r.ctx, open[1].ID, settings.ResolveCombine) })
		at, calls := int64(r.rng.IntN(6)), atomic.Int64{}
		r.devs[i].caller.setHook(func(context.Context, string) error {
			if calls.Add(1) > at {
				second()
			}
			return nil
		})
		errs[0] = r.devs[i].syncer.Resolve(r.ctx, open[0].ID, settings.ResolveCombine)
		r.devs[i].caller.setHook(nil)
		second()
		r.trace("%s and %s choose at once: %v, %v", r.devs[i].devID, r.devs[j].devID, errs[0], errs[1])
		for n, k := range two {
			r.chosen(k, settings.ResolveCombine, open[n], local[n], false, errs[n])
		}
	}
	r.settle(i)
	r.settle(j)
}

// same holds all devices against each other in the end. What each cleared by age from its history is its own affair.
func (r *booksRun) same() {
	r.t.Helper()
	newest := time.Time{}
	for _, now := range r.clocks {
		if n := now(); n.After(newest) {
			newest = n
		}
	}
	shape := func(d *reviewDevice) map[string]string {
		ds := d.data()
		out := map[string]string{}
		for _, e := range ds.AuditEntries {
			if clearedByAge(e, newest) {
				continue
			}
			e = e.WithoutValues()
			e.Size, e.Dropped = 0, false
			for i := range e.Changes {
				e.Changes[i].Record, e.Changes[i].Fields = nil, nil
			}
			raw, err := json.Marshal(e)
			d.must("entry", err)
			out["entry "+e.ID] = string(raw)
		}
		ds.AuditEntries = nil
		raw, err := store.Export(ds)
		d.must("export", err)
		parts := map[string]json.RawMessage{}
		d.must("read", json.Unmarshal(raw, &parts))
		delete(parts, "exportedAt")
		for k, v := range parts {
			out[k] = string(v)
		}
		return out
	}
	first := shape(r.devs[0])
	for _, d := range r.devs[1:] {
		other := shape(d)
		for k := range other {
			if _, ok := first[k]; !ok {
				first[k] = ""
			}
		}
		for k, v := range first {
			if other[k] != v {
				r.books.fail("devices that are not the same", "%s and %s: %s", r.devs[0].devID, d.devID, k)
			}
		}
	}
}

// work does one random thing on a device. What cannot be done there now is left.
func (r *booksRun) work(i int) {
	d, ctx, rng := r.devs[i], r.ctx, r.rng
	r.step++
	id := fmt.Sprint(r.step)
	did, err := booksWork[rng.IntN(len(booksWork))](r, ctx, d, id)
	r.trace("%s %s: %v", d.devID, did, err)
	if rng.IntN(3) > 0 { // the app saves by itself soon after a change, so most steps wait on their own
		d.must("save", d.keeper.Save(ctx))
	}
}

func (r *booksRun) payment() string { return fmt.Sprintf("x%05d", r.rng.IntN(14)) }

// lastDone is the latest change that a device made to this record, undos left out; with no record, any change.
func lastDone(d *reviewDevice, record string, back int) (kernel.Receipt, bool) {
	d.rec.mu.Lock()
	defer d.rec.mu.Unlock()
	for _, x := range slices.Backward(d.rec.list) {
		if x.EntryID == "" || record != "" && (x.Reverses || !slices.ContainsFunc(x.Changes, func(c kernel.Change) bool { return c.ID == record })) {
			continue
		}
		if back == 0 {
			return x, true
		}
		back--
	}
	return kernel.Receipt{}, false
}

func booksStamp[T any](ctx context.Context, d *reviewDevice, c kernel.Collection[T], id string) (kernel.Stamp, error) {
	return kernel.Query(ctx, d.host.Kernel, func(r kernel.Reader) (kernel.Stamp, error) { return kernel.StampOf(r, c, id) })
}

func booksCover(ctx context.Context, d *reviewDevice, from, to string, cents int64) error {
	stamp, err := booksStamp(ctx, d, kernel.Budgets, to)
	if err != nil {
		return err
	}
	_, err = d.host.Budgets.Cover(ctx, budgets.Cover{Day: d.host.Kernel.Now(), Moves: []budgets.Move{{ToID: to, Stamp: stamp, From: map[string]money.Money{from: money.New(cents, "USD")}}}})
	return err
}

// again does something that every device does in the same way, or takes it back when it is done here
// already. So the same work comes, goes and comes back on several devices.
func again(ctx context.Context, d *reviewDevice, done bool, record string, do func() error) error {
	if !done {
		return do()
	}
	x, ok := lastDone(d, record, 0)
	if !ok {
		return nil
	}
	_, err := d.host.Kernel.Undo(ctx, x)
	return err
}

type booksStep = func(r *booksRun, ctx context.Context, d *reviewDevice, id string) (string, error)

// booksWork is everything the random devices do. What comes often is in here more than once.
var booksWork = []booksStep{
	booksEdit(false), booksEdit(true), booksSplit, booksSplit, booksRemove, booksTransfer, booksTransfer,
	booksLoan, booksLoan, booksMakeTransfer, booksEndTransfer, booksBulk, booksMove, booksMove, booksRaise,
	booksRenameAndMove, booksRenameAndMove, booksCloseMonth, booksCloseMonth, booksMerge, booksRemoveCategory,
	booksSetAside, booksSetAside, booksTakeOut, booksPay, booksPay, booksPost, booksPost, booksImport,
	booksUndo, booksUndo, booksUndoAndBack, booksChangeBill, booksAdd, booksRemoveAccount,
	booksSameMove, booksSameMove, booksSameMove, booksSamePay, booksSamePay, booksSameTag, booksSameTag,
	booksEmptyAccount, booksEmptyAccount,
	booksRemovePerson, booksForPerson, booksForPerson, booksRemoveEvent, booksToEvent,
}

func booksEdit(amount bool) booksStep {
	return func(r *booksRun, ctx context.Context, d *reviewDevice, id string) (string, error) {
		f, err := d.host.Transactions.Form(ctx, r.payment(), transactions.Seed{})
		if err != nil {
			return "edit", err
		}
		f.Note = "n" + id
		if amount {
			f.Amount = booksUSD(int64(1000 + r.step))
		}
		_, err = d.host.Transactions.Edit(ctx, f.Edit)
		return "edit", err
	}
}

func booksSplit(r *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	f, err := d.host.Transactions.SplitForm(ctx, r.payment())
	if err != nil {
		return "split", err
	}
	_, err = d.host.Transactions.Split(ctx, transactions.Split{Ref: f.Ref, Lines: []transactions.SplitLine{
		{ID: "l1", CategoryID: fmt.Sprintf("m%d", r.rng.IntN(4)), Amount: booksUSD(f.Amount.Amount / 3)}, {ID: "l2", CategoryID: "c2"},
	}})
	return "split", err
}

func booksRef(ctx context.Context, d *reviewDevice, id string) (transactions.Ref, error) {
	refs, err := d.host.Transactions.Refs(ctx, []string{id})
	if err == nil && len(refs) == 0 {
		err = kernel.ErrNotFound
	}
	if err != nil {
		return transactions.Ref{}, err
	}
	return refs[0], nil
}

func booksRemove(r *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	ref, err := booksRef(ctx, d, r.payment())
	if err == nil {
		_, err = d.host.Transactions.Remove(ctx, []transactions.Ref{ref})
	}
	return "remove a payment", err
}

func booksTransfer(r *booksRun, ctx context.Context, d *reviewDevice, id string) (string, error) {
	_, err := d.host.Accounts.Transfer(ctx, accounts.Transfer{ID: "tr" + id, FromAccountID: "chk", ToAccountID: "sav", Amount: money.New(int64(100+r.step), "USD"), Description: "t"})
	return "transfer", err
}

func booksLoan(r *booksRun, ctx context.Context, d *reviewDevice, id string) (string, error) {
	_, err := d.host.Accounts.Transfer(ctx, accounts.Transfer{ID: "lo" + id, FromAccountID: "chk", ToAccountID: "loan", Amount: money.New(int64(40000+r.step), "USD"), Description: "loan", Day: reviewDay(r.rng.IntN(70))})
	return "pay off the loan", err
}

func booksMakeTransfer(r *booksRun, ctx context.Context, d *reviewDevice, id string) (string, error) {
	ref, err := booksRef(ctx, d, r.payment())
	if err == nil {
		_, err = d.host.Transactions.MakeTransfer(ctx, transactions.Pairing{Transaction: ref, NewID: "mt" + id, AccountID: "sav"})
	}
	return "make a transfer", err
}

func booksEndTransfer(_ *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	for _, x := range d.data().Transactions {
		if x.TransferGroupID == "" || x.AccountID == "loan" || x.TransferAccountID == "loan" {
			continue
		}
		ref, err := booksRef(ctx, d, x.ID)
		if err == nil {
			_, err = d.host.Transactions.EndTransfer(ctx, ref)
		}
		return "end a transfer", err
	}
	return "end a transfer", kernel.ErrNotFound
}

func (r *booksRun) tag(ctx context.Context, d *reviewDevice, tag string, from int) error {
	var ids []string
	ds := d.data()
	for k := from; len(ids) < 10; k++ {
		if id := fmt.Sprintf("x%05d", k); reviewHasTx(ds, id) {
			ids = append(ids, id)
		}
	}
	refs, err := d.host.Transactions.Refs(ctx, ids)
	if err != nil {
		return err
	}
	if _, err := d.host.Transactions.Change(ctx, transactions.Change{Transactions: refs, AddTags: []string{tag}}); err != nil {
		return err
	}
	r.books.bulk[tag], r.books.bulkAt[tag] = ids, d.host.Kernel.Now()
	return nil
}

func booksBulk(r *booksRun, ctx context.Context, d *reviewDevice, id string) (string, error) {
	return "bulk change", r.tag(ctx, d, "trip"+id, r.rng.IntN(20))
}

func booksMove(r *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	return "move budget money", booksCover(ctx, d, fmt.Sprintf("bc%d", r.rng.IntN(3)), fmt.Sprintf("bc%d", 3+r.rng.IntN(3)), int64(100+r.step))
}

func booksRaise(r *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	id := fmt.Sprintf("bc%d", r.rng.IntN(6))
	stamp, err := booksStamp(ctx, d, kernel.Budgets, id)
	if err == nil {
		_, err = d.host.Budgets.Raise(ctx, budgets.Raise{ID: id, Stamp: stamp, Day: d.host.Kernel.Now(), Amount: money.New(int64(300+r.step), "USD"), ForGood: r.rng.IntN(2) == 0})
	}
	return "raise a budget", err
}

// booksRenameAndMove renames a budget on one device and takes money out of it on another.
func booksRenameAndMove(r *booksRun, ctx context.Context, d *reviewDevice, id string) (string, error) {
	budget := fmt.Sprintf("bc%d", r.rng.IntN(3))
	f, err := d.host.Budgets.Form(ctx, budget, d.host.Kernel.Now())
	if err != nil {
		return "rename a budget", err
	}
	f.Name = "Plan " + id
	if _, err := d.host.Budgets.Edit(ctx, budgets.Edit{Draft: f.Draft, Stamp: f.Stamp}); err != nil {
		return "rename a budget", err
	}
	other := r.devs[r.rng.IntN(len(r.devs))]
	return "rename a budget, and " + other.devID + " moves its money", booksCover(ctx, other, budget, fmt.Sprintf("bc%d", 3+r.rng.IntN(3)), int64(100+r.step))
}

func booksCloseMonth(_ *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	l, err := d.host.Budgets.Leftover(ctx, "")
	if err == nil && !l.Rule.On {
		if _, err = d.host.Budgets.SetLeftoverRule(ctx, budgets.LeftoverRule{On: true, BudgetIDs: []string{"bc0", "bc1", "bc2", "bc3"}, GoalID: "g0"}); err == nil {
			l, err = d.host.Budgets.Leftover(ctx, "")
		}
	}
	if err == nil {
		_, err = d.host.Budgets.MoveLeftover(ctx, budgets.MoveLeftover{Month: l.Month, Amount: l.Amount})
	}
	return "close the month", err
}

func booksPerson(i int) string { return fmt.Sprintf("person-%d", i) }

// booksRemovePerson removes somebody. What is theirs goes to another person or to the household.
func booksRemovePerson(r *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	who, heir := booksPerson(r.rng.IntN(4)), booksPerson(r.rng.IntN(4))
	if heir == who {
		heir = ""
	}
	_, err := d.host.Household.RemovePerson(ctx, who, heir)
	return "remove " + who + " to " + heir, err
}

// booksForPerson adds something that names a person: a goal, a payment or a to-do.
func booksForPerson(r *booksRun, ctx context.Context, d *reviewDevice, id string) (string, error) {
	who, kind := booksPerson(r.rng.IntN(4)), r.rng.IntN(3)
	_, err := d.host.Kernel.Do(ctx, kernel.Command{Name: "test.forPerson", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if _, err := kernel.Require(tx, kernel.Members, who); err != nil {
			return err
		}
		switch kind {
		case 0:
			goal := namedGoal("own" + id)
			goal.OwnerID, goal.Scope = who, domain.ScopeIndividual
			return kernel.Put(tx, kernel.Goals, goal)
		case 1:
			payment := namedPayment("own" + id)
			payment.MemberIDs = []string{who}
			return kernel.Put(tx, kernel.Transactions, payment)
		}
		task := namedTask("own" + id)
		task.MemberID = who
		return kernel.Put(tx, kernel.Tasks, task)
	}})
	return "add something for " + who, err
}

func booksRemoveEvent(_ *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	_, err := d.host.Events.Remove(ctx, "event-trip")
	return "remove the event", err
}

// booksToEvent puts a payment into the event or takes it out.
func booksToEvent(r *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	in := r.rng.IntN(3) > 0
	_, err := d.host.Events.SetTagged(ctx, "event-trip", r.payment(), in)
	return fmt.Sprintf("payment in the event %v", in), err
}

func booksMerge(r *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	from := fmt.Sprintf("m%d", r.rng.IntN(4))
	stamp, err := booksStamp(ctx, d, kernel.Categories, from)
	if err == nil {
		_, err = d.host.Categories.Merge(ctx, categories.Merge{FromID: from, Stamp: stamp, Into: categories.MergeTarget{ID: "c2"}})
	}
	return "merge categories", err
}

func booksRemoveCategory(r *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	_, err := d.host.Categories.RemoveUnused(ctx, []string{fmt.Sprintf("m%d", r.rng.IntN(4))})
	return "remove a category", err
}

func booksSetAside(r *booksRun, ctx context.Context, d *reviewDevice, id string) (string, error) {
	_, err := d.host.Goals.SetAside(ctx, goals.SetAside{ID: "sa" + id, GoalID: fmt.Sprintf("g%d", r.rng.IntN(2)), AccountID: "sav", Amount: booksUSD(int64(1000 + r.step)), Day: reviewDay(0)})
	return "set aside", err
}

func booksTakeOut(r *booksRun, ctx context.Context, d *reviewDevice, id string) (string, error) {
	_, err := d.host.Goals.TakeOut(ctx, goals.TakeOut{ID: "to" + id, GoalID: fmt.Sprintf("g%d", r.rng.IntN(2)), AccountID: "sav", Amount: booksUSD(500)})
	return "take out", err
}

func booksPay(r *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	_, err := d.host.Recurring.Pay(ctx, recurring.Payment{ID: fmt.Sprintf("r%d", r.rng.IntN(3)), Due: reviewDay(-1 - r.rng.IntN(3))})
	return "pay a bill", err
}

func booksPost(_ *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	_, err := d.host.Recurring.PostDue(ctx)
	return "bills post themselves", err
}

func booksImport(r *booksRun, ctx context.Context, d *reviewDevice, id string) (string, error) {
	var b strings.Builder
	b.WriteString("Date,Description,Amount\n")
	for i := range 4 {
		fmt.Fprintf(&b, "%s,CORNER MARKET %d,-%d.13\n", reviewDay(1+r.step/12).Format("01/02/2006"), i, 11+i)
	}
	if _, err := d.host.Documents.Read(ctx, "file"+id, documents.File{Name: fmt.Sprintf("bank%d.csv", r.step/12), AccountID: "chk", Data: []byte(b.String())}); err != nil {
		return "import", err
	}
	if _, err := d.host.Documents.FileRest(ctx, "file"+id, "c1"); err != nil {
		return "import", err
	}
	review, err := d.host.Documents.Review(ctx, "file"+id)
	if err == nil {
		_, err = d.host.Documents.Add(ctx, "file"+id, review.Stamp)
	}
	return "import", err
}

func booksUndo(r *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	x, ok := lastDone(d, "", r.rng.IntN(3))
	if !ok {
		return "undo", kernel.ErrNotFound
	}
	_, err := d.host.Kernel.Undo(ctx, x)
	return "undo " + x.Command, err
}

func booksUndoAndBack(_ *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	x, ok := lastDone(d, "", 0)
	if !ok {
		return "undo and put back", kernel.ErrNotFound
	}
	undone, err := d.host.Kernel.Undo(ctx, x)
	if err == nil {
		_, err = d.host.Kernel.Undo(ctx, undone)
	}
	return "undo and put back " + x.Command, err
}

func booksChangeBill(r *booksRun, ctx context.Context, d *reviewDevice, id string) (string, error) {
	f, err := d.host.Recurring.Form(ctx, fmt.Sprintf("r%d", r.rng.IntN(3)))
	if err == nil {
		f.Name = "Bill " + id
		_, err = d.host.Recurring.Edit(ctx, f)
	}
	return "rename a bill", err
}

func booksAdd(r *booksRun, ctx context.Context, d *reviewDevice, id string) (string, error) {
	account := "chk"
	if r.rng.IntN(3) == 0 {
		account = "spare"
	}
	_, err := d.host.Transactions.Add(ctx, transactions.Draft{ID: "p" + id, Amount: booksUSD(int64(500 + r.step)), Payee: "New " + id, CategoryID: fmt.Sprintf("m%d", r.rng.IntN(4)), AccountID: account, Day: reviewDay(0)})
	return "add a payment to " + account, err
}

func booksRemoveAccount(_ *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	_, err := d.host.Accounts.Remove(ctx, "spare")
	return "remove the account", err
}

// booksEmptyAccount removes an account as a person has to: first its payments go, or move elsewhere.
func booksEmptyAccount(r *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	var ids []string
	for _, x := range d.data().Transactions {
		if x.AccountID == "spare" && x.TransferGroupID == "" {
			ids = append(ids, x.ID)
		}
	}
	if move := r.rng.IntN(2) == 0; move {
		for _, id := range ids {
			f, err := d.host.Transactions.Form(ctx, id, transactions.Seed{})
			if err == nil {
				f.AccountID = "chk"
				_, err = d.host.Transactions.Edit(ctx, f.Edit)
			}
			if err != nil {
				return "empty the account", err
			}
		}
	} else if len(ids) > 0 {
		refs, err := d.host.Transactions.Refs(ctx, ids)
		if err == nil {
			_, err = d.host.Transactions.Remove(ctx, refs)
		}
		if err != nil {
			return "empty the account", err
		}
	}
	_, err := d.host.Accounts.Remove(ctx, "spare")
	return "empty and remove the account", err
}

func booksSameMove(_ *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	done := slices.ContainsFunc(d.data().Budgets, func(b domain.Budget) bool { return b.ID == "bc6" && budgetPlanned(b) != 500_00 })
	return "the same move", again(ctx, d, done, "bc6", func() error { return booksCover(ctx, d, "bc6", "bc7", 1000) })
}

func booksSamePay(_ *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	due := reviewDay(-4)
	row := transfer.RowID(bills.BookingID("r3", due), "transaction")
	return "the same bill", again(ctx, d, reviewHasTx(d.data(), row), row, func() error {
		_, err := d.host.Recurring.Pay(ctx, recurring.Payment{ID: "r3", Due: due})
		return err
	})
}

func booksSameTag(r *booksRun, ctx context.Context, d *reviewDevice, _ string) (string, error) {
	return "the same bulk change", again(ctx, d, taggedCount(d.data(), "same") > 0, "x00025", func() error { return r.tag(ctx, d, "same", 20) })
}

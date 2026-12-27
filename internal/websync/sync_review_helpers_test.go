// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/serverlink"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// Forward the optional snapshot/copy interfaces so review tests exercise the same
// *device.Device paths that the real web app wires into websync.
func (h r2LateHousehold) ApplySyncSnapshotAt(ctx context.Context, book string, waiting func() bool, raw []byte, apply func(uint64) (uint64, error)) (int, error) {
	return (*h.dev).ApplySyncSnapshotAt(ctx, book, waiting, raw, apply)
}

func (c r2LateCopies) KeepDailySyncCopy(ctx context.Context, raw []byte) error {
	return (*c.dev).KeepDailySyncCopy(ctx, raw)
}

func (c r2LateCopies) KeepReplacedSyncCopy(ctx context.Context, raw []byte, n int) error {
	return (*c.dev).KeepReplacedSyncCopy(ctx, raw, n)
}

func (c r2LateCopies) KeepSyncConflictCopies(ctx context.Context, id string, a, b []byte) error {
	if c.kept != nil {
		c.kept(a, b)
	}
	return (*c.dev).KeepSyncConflictCopies(ctx, id, a, b)
}

func reviewDay(back int) time.Time {
	n := time.Now().UTC()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -back)
}

func seedReviewHousehold(t testing.TB, n, audits int) []byte {
	t.Helper()
	ds := store.EmptyDataset()
	ds.Settings.BaseCurrency = "USD"
	ds.Accounts = append(ds.Accounts,
		edgeAccount("chk", "Checking", 9_000_000_00),
		edgeAccount("sav", "Savings", 50_000_00),
		edgeAccount("bill", "Bills", 90_000_00),
	)
	for i := range 8 {
		id := fmt.Sprintf("c%d", i)
		ds.Categories = append(ds.Categories, domain.Category{ID: id, Name: "Cat " + id, Kind: domain.KindExpense})
		ds.Budgets = append(ds.Budgets, domain.Budget{
			ID: "b" + id, Name: "Budget " + id, CategoryID: id, OwnerID: domain.GroupOwnerID,
			Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(500_00, "USD"),
		})
	}
	for i := range 4 {
		ds.Recurring = append(ds.Recurring, domain.Recurring{
			ID: fmt.Sprintf("r%d", i), Label: fmt.Sprintf("Bill %d", i), AccountID: "bill", CategoryID: "c7",
			Amount: money.New(-int64(77_31+i*1000), "USD"), Cadence: domain.CadenceMonthly, NextDue: reviewDay(-i - 1),
		})
	}
	for i := range 2 {
		ds.Goals = append(ds.Goals, domain.Goal{
			ID: fmt.Sprintf("g%d", i), Name: fmt.Sprintf("Goal %d", i), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			TargetAmount: money.New(9000_00, "USD"), CurrentAmount: money.New(0, "USD"), AccountID: "sav",
		})
	}
	for i := range 6 {
		ds.Tasks = append(ds.Tasks, domain.Task{ID: fmt.Sprintf("t%d", i), Title: fmt.Sprintf("Task %d", i), Status: domain.StatusOpen})
	}
	for i := range n {
		ds.Transactions = append(ds.Transactions, domain.Transaction{
			ID: fmt.Sprintf("x%05d", i), AccountID: "chk", Date: reviewDay(3 + i%300),
			Payee: fmt.Sprintf("Shop %d", i%40), CategoryID: fmt.Sprintf("c%d", i%7),
			Amount: money.New(-int64(1000+i%977), "USD"), Reviewed: true,
		})
	}
	for i := range audits {
		id := fmt.Sprintf("x%05d", i%max(n, 1))
		ds.AuditEntries = append(ds.AuditEntries, auditlog.Entry{
			ID: fmt.Sprintf("old-%05d", i), At: reviewDay(5 + i%80), Actor: "user", Action: "updated",
			EntityType: "transaction", EntityID: id, Command: "transactions.edit", Needs: "records",
			Changes: auditlog.Changes{{Table: "transactions", ID: id, Before: "aa", After: "bb"}},
		})
	}
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

type receiptCollector struct {
	mu   sync.Mutex
	list []kernel.Receipt
}

func (r *receiptCollector) Committed(_ context.Context, rec kernel.Receipt) {
	r.mu.Lock()
	r.list = append(r.list, rec)
	r.mu.Unlock()
}

type reviewDevice struct {
	*r2Device
	host *apphost.Host
	rec  *receiptCollector
}

func wrapReviewDevice(t testing.TB, d *r2Device) *reviewDevice {
	t.Helper()
	rec := &receiptCollector{}
	h, err := apphost.New(d.app, apphost.Options{Observers: []kernel.Observer{d.keeper, d.syncer, rec}})
	if err != nil {
		t.Fatal(err)
	}
	return &reviewDevice{r2Device: d, host: h, rec: rec}
}

func reviewCluster(t *testing.T, ctx context.Context, user string, raw []byte, extra ...string) []*reviewDevice {
	t.Helper()
	srv := newR2ServerWay(t, false)
	a := bootR2Device(t, ctx, srv, user+"-a", r2BootOpts{setPasscode: true})
	if err := a.app.ImportJSON(raw); err != nil {
		t.Fatal(err)
	}
	a.signInAndStart(ctx, srv, user, true, "")
	out := []*reviewDevice{wrapReviewDevice(t, a)}
	for _, name := range append([]string{"b"}, extra...) {
		b := bootR2Device(t, ctx, srv, user+"-"+name, r2BootOpts{setPasscode: true})
		b.signInAndStart(ctx, srv, user, false, r2ServerWorkspaceID(t, ctx, a))
		out = append(out, wrapReviewDevice(t, b))
	}
	for _, d := range out {
		d.sync(ctx)
	}
	for _, d := range out {
		d.rec.list = nil
	}
	return out
}

func (d *reviewDevice) sync(ctx context.Context) settings.SyncState {
	d.t.Helper()
	if err := d.keeper.Save(ctx); err != nil {
		d.t.Fatal(err)
	}
	_ = d.syncer.SyncNow(ctx)
	st, err := d.syncer.SyncStatus(ctx)
	if err != nil {
		d.t.Fatal(err)
	}
	return st.State
}

func (d *reviewDevice) data() store.Dataset {
	d.t.Helper()
	raw, err := d.app.ExportJSON()
	if err != nil {
		d.t.Fatal(err)
	}
	ds, err := store.Import(raw)
	if err != nil {
		d.t.Fatal(err)
	}
	return ds
}

func (d *reviewDevice) must(what string, err error) {
	d.t.Helper()
	if err != nil {
		d.t.Fatalf("%s %s: %v", d.devID, what, err)
	}
}

func (d *reviewDevice) pay(ctx context.Context, id, cat string, cents int64) {
	amt := money.New(cents, "USD")
	_, err := d.host.Transactions.Add(ctx, transactions.Draft{
		ID: id, Amount: &amt, Payee: "New " + id, CategoryID: cat, AccountID: "chk", Day: reviewDay(0),
	})
	d.must("pay "+id, err)
}

func (d *reviewDevice) editNote(ctx context.Context, id, note string) {
	f, err := d.host.Transactions.Form(ctx, id, transactions.Seed{})
	d.must("form", err)
	f.Note = note
	_, err = d.host.Transactions.Edit(ctx, f.Edit)
	d.must("edit "+id, err)
}

func (d *reviewDevice) cover(ctx context.Context, from, to string, cents int64) {
	stamp, err := kernel.Query(ctx, d.host.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Budgets, to)
	})
	d.must("stamp", err)
	_, err = d.host.Budgets.Cover(ctx, budgets.Cover{
		Day:   d.host.Kernel.Now(),
		Moves: []budgets.Move{{ToID: to, Stamp: stamp, From: map[string]money.Money{from: money.New(cents, "USD")}}},
	})
	d.must("cover", err)
}

func (d *reviewDevice) bulkTag(ctx context.Context, from, n int, tag string) {
	ids := make([]string, 0, n)
	for i := range n {
		ids = append(ids, fmt.Sprintf("x%05d", from+i))
	}
	refs, err := d.host.Transactions.Refs(ctx, ids)
	d.must("refs", err)
	_, err = d.host.Transactions.Change(ctx, transactions.Change{Transactions: refs, AddTags: []string{tag}})
	d.must("bulkTag", err)
}

func (d *reviewDevice) combine(ctx context.Context) error {
	d.t.Helper()
	c, err := d.syncer.Conflict(ctx)
	if err != nil || c.ID == "" {
		d.t.Fatalf("expected conflict on %s: (%+v, %v)", d.devID, c, err)
	}
	return d.syncer.Resolve(ctx, c.ID, settings.ResolveCombine)
}

func (d *reviewDevice) survived(ds store.Dataset) (kept, all int, lost []string) {
	have := make(map[string]bool, len(ds.AuditEntries))
	for _, e := range ds.AuditEntries {
		have[e.ID] = true
	}
	for _, r := range d.rec.list {
		if r.EntryID == "" {
			continue
		}
		all++
		if have[r.EntryID] {
			kept++
		} else {
			lost = append(lost, r.Command)
		}
	}
	sort.Strings(lost)
	return kept, all, lost
}

func txnNote(ds store.Dataset, id string) string {
	for _, x := range ds.Transactions {
		if x.ID == id {
			return x.Note
		}
	}
	return "(gone)"
}

func taggedCount(ds store.Dataset, tag string) int {
	n := 0
	for _, x := range ds.Transactions {
		if slices.Contains(x.Tags, tag) {
			n++
		}
	}
	return n
}

func alertFeedSummary(d *reviewDevice) []string {
	var items []struct {
		ID   string `json:"id"`
		Read bool   `json:"read"`
	}
	_ = json.Unmarshal([]byte(d.data().KV["cashflux:notify:feed"]), &items)
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, fmt.Sprintf("%s:%v", it.ID, it.Read))
	}
	slices.Sort(out)
	return out
}

func (d *reviewDevice) assertBalancedTransfers() {
	d.t.Helper()
	ds := d.data()
	groups := map[string]int64{}
	counts := map[string]int{}
	for _, tx := range ds.Transactions {
		if tx.TransferGroupID != "" {
			groups[tx.TransferGroupID] += tx.Amount.Amount
			counts[tx.TransferGroupID]++
		}
	}
	for g, sum := range groups {
		if sum != 0 || counts[g] != 2 {
			d.t.Errorf("%s: transfer %s sums to %d across %d legs", d.devID, g, sum, counts[g])
		}
	}
}

func (d *reviewDevice) assertHistoryMatchesRecords(ctx context.Context, devs ...*reviewDevice) {
	d.t.Helper()
	since := map[string]bool{}
	for _, x := range devs {
		for _, r := range x.rec.list {
			if r.EntryID != "" {
				since[r.EntryID] = true
			}
		}
	}
	ds := d.data()
	last := map[[2]string]auditlog.Entry{}
	after := map[[2]string]string{}
	for _, e := range ds.AuditEntries {
		if !since[e.ID] && e.Command != "sync.repair" {
			continue
		}
		for _, c := range e.Changes {
			k := [2]string{c.Table, c.ID}
			if was, ok := last[k]; !ok || e.Later(was) {
				last[k], after[k] = e, c.After
			}
		}
	}
	var bad []string
	for k, e := range last {
		rec, _, err := d.app.Store().GetRecord(ctx, k[0], k[1])
		now := ""
		if err == nil && rec.Data != nil {
			if desc := kernel.Describe([]kernel.Change{{Table: k[0], ID: k[1], After: rec.Data}}); len(desc) > 0 {
				now = desc[0].After
			}
		}
		if now != after[k] {
			bad = append(bad, fmt.Sprintf("%s/%s (last: %s)", k[0], k[1], e.Command))
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		d.t.Errorf("%s: %d records do not match Activity: %s", d.devID, len(bad), strings.Join(bad[:min(len(bad), 8)], "; "))
	}
}

// Finding 3: old history cleared by TrimHistory on one device must never look like new work on
// the other device during Combine both.
func TestTrimmedHistoryDoesNotCoupleUnrelatedEdits(t *testing.T) {
	for _, trimOn := range []string{"server", "local"} {
		t.Run("trimmed-on-"+trimOn, func(t *testing.T) {
			r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
				ds, err := store.Import(seedReviewHousehold(t, 400, 0))
				if err != nil {
					t.Fatal(err)
				}
				var ch auditlog.Changes
				for i := range 120 {
					ch = append(ch, auditlog.RecordChange{Table: "transactions", ID: fmt.Sprintf("x%05d", i), Before: "aa", After: "bb"})
				}
				ds.AuditEntries = append(ds.AuditEntries, auditlog.Entry{
					ID: "ancient", At: time.Now().AddDate(0, -13, 0), Actor: "user", Action: "updated",
					EntityType: "transaction", EntityID: "x00000", Command: "transactions.change",
					Needs: "records", Changes: ch, Dropped: true,
				})
				raw, err := store.Export(ds)
				if err != nil {
					t.Fatal(err)
				}
				devs := reviewCluster(t, ctx, "trim"+trimOn, raw)
				a, b := devs[0], devs[1]
				if trimOn == "server" {
					if _, err := a.host.Kernel.TrimHistory(ctx); err != nil {
						t.Fatal(err)
					}
				} else {
					if _, err := b.host.Kernel.TrimHistory(ctx); err != nil {
						t.Fatal(err)
					}
				}
				a.editNote(ctx, "x00050", "A corrected this")
				a.bulkTag(ctx, 0, 100, "a-trip")
				a.editNote(ctx, "x00300", "from A")
				b.editNote(ctx, "x00300", "from B")
				a.sync(ctx)
				b.sync(ctx)
				if err := b.combine(ctx); err != nil {
					t.Fatal(err)
				}
				a.sync(ctx)
				b.sync(ctx)
				for _, d := range devs {
					f := d.data()
					if got := txnNote(f, "x00050"); got != "A corrected this" {
						t.Errorf("%s: x00050 note = %q, want %q", d.devID, got, "A corrected this")
					}
					if got := taggedCount(f, "a-trip"); got != 100 {
						t.Errorf("%s: a-trip tagged = %d, want 100", d.devID, got)
					}
					if got := txnNote(f, "x00300"); got != "from B" {
						t.Errorf("%s: x00300 note = %q, want %q", d.devID, got, "from B")
					}
				}
				b.assertHistoryMatchesRecords(ctx, a, b)
			})
		})
	}
}

// Finding 2: identical commands executed on both devices (such as automatic recurring.postDue)
// are not collisions and must not pull down unrelated follow-up edits.
func TestIdenticalAutomaticCommandsDoNotTieUnrelatedWork(t *testing.T) {
	setupAutopost := func(t *testing.T) []byte {
		t.Helper()
		ds, err := store.Import(seedReviewHousehold(t, 400, 0))
		if err != nil {
			t.Fatal(err)
		}
		for i := range 2 {
			ds.Recurring[i].Autopost = true
			ds.Recurring[i].NextDue = reviewDay(1)
			ds.Recurring[i].AccountID = "chk"
		}
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}

	t.Run("only-A-works-after-both-autopost", func(t *testing.T) {
		r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "auto1", setupAutopost(t))
			a, b := devs[0], devs[1]
			for _, d := range devs {
				p, err := d.host.Recurring.PostDue(ctx)
				d.must("postdue", err)
				if p.Count != 2 {
					t.Fatalf("%s posted %d bills, want 2", d.devID, p.Count)
				}
				time.Sleep(2 * time.Millisecond) // Activity keeps the earlier of two that are the same, and this one counts by A's
			}
			var posted []string
			for _, x := range a.data().Transactions {
				if !strings.HasPrefix(x.ID, "x") {
					posted = append(posted, x.ID)
				}
			}
			if len(posted) != 2 {
				t.Fatalf("expected 2 autoposted transactions, got %v", posted)
			}
			ids := make([]string, 0, 100)
			for i := range 98 {
				ids = append(ids, fmt.Sprintf("x%05d", i))
			}
			refs, err := a.host.Transactions.Refs(ctx, append(ids, posted...))
			a.must("refs", err)
			_, err = a.host.Transactions.Change(ctx, transactions.Change{Transactions: refs, AddTags: []string{"a-trip"}})
			a.must("bulk", err)
			for i := range 10 {
				a.editNote(ctx, fmt.Sprintf("x%05d", i), "A works")
			}

			a.sync(ctx)
			if b.sync(ctx) == settings.SyncConflict {
				if err := b.combine(ctx); err != nil {
					t.Fatal(err)
				}
			}
			a.sync(ctx)
			b.sync(ctx)

			for _, d := range devs {
				f := d.data()
				kept, all, lost := a.survived(f)
				if kept != all {
					t.Errorf("%s: A kept %d of %d commands (lost %v)", d.devID, kept, all, lost)
				}
				if got := taggedCount(f, "a-trip"); got != 100 {
					t.Errorf("%s: a-trip tagged = %d, want 100", d.devID, got)
				}
				if got := txnNote(f, "x00005"); got != "A works" {
					t.Errorf("%s: x00005 note = %q, want %q", d.devID, got, "A works")
				}
			}
			b.assertHistoryMatchesRecords(ctx, a, b)
		})
	})

	t.Run("collision-on-one-autoposted-txn-does-not-drop-edit-on-the-other", func(t *testing.T) {
		r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "auto2", setupAutopost(t))
			a, b := devs[0], devs[1]
			for _, d := range devs {
				if _, err := d.host.Recurring.PostDue(ctx); err != nil {
					t.Fatal(err)
				}
			}
			var posted []string
			for _, x := range a.data().Transactions {
				if !strings.HasPrefix(x.ID, "x") {
					posted = append(posted, x.ID)
				}
			}
			slices.Sort(posted)
			if len(posted) != 2 {
				t.Fatalf("expected 2 autoposted transactions, got %v", posted)
			}
			// Both edit posted[0] (real collision), only A edits posted[1] (must survive!).
			a.editNote(ctx, posted[0], "A on first")
			a.editNote(ctx, posted[1], "A on second")
			b.editNote(ctx, posted[0], "B on first")

			a.sync(ctx)
			b.sync(ctx)
			if err := b.combine(ctx); err != nil {
				t.Fatal(err)
			}
			a.sync(ctx)
			b.sync(ctx)

			for _, d := range devs {
				f := d.data()
				if got := txnNote(f, posted[0]); got != "B on first" {
					t.Errorf("%s: %s note = %q, want %q", d.devID, posted[0], got, "B on first")
				}
				if got := txnNote(f, posted[1]); got != "A on second" {
					t.Errorf("%s: %s note = %q, want %q (pulled down through identical PostDue)", d.devID, posted[1], got, "A on second")
				}
			}
			b.assertHistoryMatchesRecords(ctx, a, b)
		})
	})
}

// Finding 1: a paid mark (or any saved-list item) added or removed by a losing command must go or
// come back with that command, while unrelated list items still merge.
func TestLosingBillPaymentRemovesItsPaidMark(t *testing.T) {
	assertPaidMatchesPayment := func(t *testing.T, d *reviewDevice, billID string, due time.Time, wantPaid bool) {
		t.Helper()
		ds := d.data()
		isPaidFn, err := bills.IsPaid(ds.KV[bills.PaidKey])
		if err != nil {
			t.Fatalf("%s decode paid marks: %v", d.devID, err)
		}
		isMarked := isPaidFn(bills.RecurringBill(billID), due)
		bookedTxnID := transfer.RowID(bills.BookingID(billID, due), "transaction")
		hasPayment := false
		for _, tx := range ds.Transactions {
			if tx.ID == bookedTxnID {
				hasPayment = true
				break
			}
		}
		if isMarked != hasPayment {
			t.Errorf("%s: invariant broken for %s@%s: markedPaid=%v but hasPayment=%v (paidKV=%q)",
				d.devID, billID, due.Format("2006-01-02"), isMarked, hasPayment, ds.KV[bills.PaidKey])
		}
		if isMarked != wantPaid {
			t.Errorf("%s: %s@%s markedPaid=%v (hasPayment=%v), want %v",
				d.devID, billID, due.Format("2006-01-02"), isMarked, hasPayment, wantPaid)
		}
	}

	t.Run("losing-pay-drops-mark-while-unrelated-mark-survives", func(t *testing.T) {
		r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "paid1", seedReviewHousehold(t, 50, 0))
			a, b := devs[0], devs[1]
			due0, due1 := reviewDay(-1), reviewDay(-2)

			// A pays r0 (will collide with B's rename of r0) AND marks r1 paid independently.
			_, err := a.host.Recurring.Pay(ctx, recurring.Payment{ID: "r0", Due: due0})
			a.must("pay r0", err)
			_, err = a.host.Recurring.MarkPaid(ctx, "r1", due1)
			a.must("mark r1", err)

			// B renames r0.
			f, err := b.host.Recurring.Form(ctx, "r0")
			b.must("form", err)
			f.Name = "Rent (renamed)"
			_, err = b.host.Recurring.Edit(ctx, f)
			b.must("edit r0", err)

			a.sync(ctx)
			b.sync(ctx)
			if err := b.combine(ctx); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				b.sync(ctx)
				a.sync(ctx)
			}

			for _, d := range devs {
				assertPaidMatchesPayment(t, d, "r0", due0, false)
				isPaidFn, err := bills.IsPaid(d.data().KV[bills.PaidKey])
				if err != nil {
					t.Fatal(err)
				}
				if !isPaidFn("r1", due1) {
					t.Errorf("%s: unrelated paid mark for r1 was dropped: %q", d.devID, d.data().KV[bills.PaidKey])
				}
			}
		})
	})

	t.Run("losing-undo-of-pay-restores-paid-mark", func(t *testing.T) {
		r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "paid2", seedReviewHousehold(t, 50, 0))
			a, b := devs[0], devs[1]
			due0 := reviewDay(-1)

			// Seed: A pays r0 and syncs to both devices.
			payRec, err := a.host.Recurring.Pay(ctx, recurring.Payment{ID: "r0", Due: due0})
			a.must("pay r0", err)
			a.sync(ctx)
			b.sync(ctx)

			// Offline: A undoes the payment (removes payment + removes paid mark); B renames r0.
			_, err = a.host.Kernel.Undo(ctx, payRec.Receipt)
			a.must("undo pay", err)
			f, err := b.host.Recurring.Form(ctx, "r0")
			b.must("form", err)
			f.Name = "Rent kept"
			_, err = b.host.Recurring.Edit(ctx, f)
			b.must("edit r0", err)

			a.sync(ctx)
			b.sync(ctx)
			if err := b.combine(ctx); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				b.sync(ctx)
				a.sync(ctx)
			}

			for _, d := range devs {
				assertPaidMatchesPayment(t, d, "r0", due0, true)
			}
		})
	})
}

// Finding 4: when two devices race on auto-merged alerts and saved views in any interleaving order,
// both devices must converge to identical datasets without dropping either side's additions or deletions.
func TestCrossedAutoMergeRaceConvergesIdentically(t *testing.T) {
	for _, order := range []string{"B-between-A-look-and-send", "A-between-B-look-and-send", "both-race"} {
		t.Run(order, func(t *testing.T) {
			r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
				tag := strings.ReplaceAll(strings.ToLower(order), "-", "")
				devs := reviewCluster(t, ctx, "r4"+tag[:min(len(tag), 8)], seedReviewHousehold(t, 20, 0))
				a, b := devs[0], devs[1]

				post := func(d *reviewDevice, id string) {
					_, err := d.host.Notifications.Post(ctx, notifications.Note{ID: id, Severity: notifications.Info, Title: copytext.Plain(id)})
					d.must("post "+id, err)
				}
				saveView := func(d *reviewDevice, id string) {
					_, err := d.host.Transactions.SaveView(ctx, id, "View "+id, transactions.View{Search: id, Time: transactions.Time{Kind: transactions.ThisMonth}})
					d.must("view "+id, err)
				}
				post(a, "shared")
				saveView(a, "vshared")
				saveView(a, "vold")
				a.sync(ctx)
				b.sync(ctx)

				for _, d := range devs {
					_, err := d.host.Transactions.ForgetView(ctx, "vold")
					d.must("forget", err)
					_, err = d.host.Notifications.SetRead(ctx, true, "shared")
					d.must("read", err)
				}
				// B adds extra view and alert (so A's change is a strict subset of B's).
				saveView(b, "vb")
				post(b, "note-b")
				if order == "both-race" {
					// In the third order, A also adds its own view and alert so both sides have unique items.
					saveView(a, "va")
					post(a, "note-a")
				}

				switch order {
				case "B-between-A-look-and-send":
					var once sync.Once
					a.caller.setHook(func(_ context.Context, method string) error {
						if method == backendrpc.MethodBlobSyncAppendChanges {
							once.Do(func() { b.sync(ctx) })
						}
						return nil
					})
					a.sync(ctx)
					a.caller.setHook(nil)
				case "A-between-B-look-and-send":
					var once sync.Once
					b.caller.setHook(func(_ context.Context, method string) error {
						if method == backendrpc.MethodBlobSyncAppendChanges {
							once.Do(func() { a.sync(ctx) })
						}
						return nil
					})
					b.sync(ctx)
					b.caller.setHook(nil)
				case "both-race":
					// Both devices look at the server before either sends, then send concurrently.
					readyA := make(chan struct{})
					readyB := make(chan struct{})
					var onceA, onceB sync.Once
					a.caller.setHook(func(_ context.Context, method string) error {
						if method == backendrpc.MethodBlobSyncAppendChanges {
							onceA.Do(func() {
								close(readyA)
								<-readyB
							})
						}
						return nil
					})
					b.caller.setHook(func(_ context.Context, method string) error {
						if method == backendrpc.MethodBlobSyncAppendChanges {
							onceB.Do(func() {
								close(readyB)
								<-readyA
							})
						}
						return nil
					})
					var wg sync.WaitGroup
					wg.Add(2)
					go func() { defer wg.Done(); a.sync(ctx) }()
					go func() { defer wg.Done(); b.sync(ctx) }()
					wg.Wait()
					a.caller.setHook(nil)
					b.caller.setHook(nil)
				}

				for range 3 {
					a.sync(ctx)
					b.sync(ctx)
				}

				for _, d := range devs {
					st, err := d.syncer.SyncStatus(ctx)
					d.must("status", err)
					if st.State != settings.SyncDone {
						t.Fatalf("%s state = %q, want done", d.devID, st.State)
					}
					views := d.data().SettingsKV["cashflux:saved-txn-views"]
					if !strings.Contains(views, `"vb"`) {
						t.Errorf("%s lost view vb: %s", d.devID, views)
					}
					if strings.Contains(views, `"vold"`) {
						t.Errorf("%s resurrected deleted view vold: %s", d.devID, views)
					}
					feed := alertFeedSummary(d)
					if !slices.Contains(feed, "note-b:false") || !slices.Contains(feed, "shared:true") {
						t.Errorf("%s unexpected alerts %v", d.devID, feed)
					}
					if order == "both-race" {
						if !strings.Contains(views, `"va"`) {
							t.Errorf("%s lost view va: %s", d.devID, views)
						}
						if !slices.Contains(feed, "note-a:false") {
							t.Errorf("%s lost alert note-a: %v", d.devID, feed)
						}
					}
				}
				if !slices.Equal(alertFeedSummary(a), alertFeedSummary(b)) {
					t.Errorf("alerts diverged: A=%v B=%v", alertFeedSummary(a), alertFeedSummary(b))
				}
				if a.data().SettingsKV["cashflux:saved-txn-views"] != b.data().SettingsKV["cashflux:saved-txn-views"] {
					t.Errorf("views diverged:\nA=%s\nB=%s", a.data().SettingsKV["cashflux:saved-txn-views"], b.data().SettingsKV["cashflux:saved-txn-views"])
				}
			})
		})
	}
}

// Finding 5: a conflict stored by the previous app version (e.g. colliding only on visit timestamps)
// must always renew from current unsent changes so later work on B is never dropped on Combine both.
func TestOldVersionConflictPreservesAllLaterWork(t *testing.T) {
	r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "oldver5", seedReviewHousehold(t, 50, 0))
		a, b := devs[0], devs[1]

		// Simulate an older app version on A sending a visit-only batch to the server.
		a.editNote(ctx, "x00001", "aa")
		a.caller.setHook(func(_ context.Context, method string) error {
			if method == backendrpc.MethodBlobSyncAppendChanges {
				return fmt.Errorf("offline")
			}
			return nil
		})
		a.sync(ctx)
		raw, _ := a.drawer.Get("cashflux:websync-outbox")
		var ob []syncengine.OutboxEntry
		if err := json.Unmarshal([]byte(raw), &ob); err != nil || len(ob) != 1 {
			t.Fatalf("outbox of A: %v %d", err, len(ob))
		}
		visitChange := func(val string) store.RecordChange {
			v, _ := json.Marshal(val)
			return store.RecordChange{Table: "appkv", ID: "cashflux:visit:lastOpen", After: v}
		}
		old := ob[0]
		old.ChangeID, old.Changes = "old-visit", []store.RecordChange{visitChange("1000")}
		plain, err := old.ToBatch().Encode()
		if err != nil {
			t.Fatal(err)
		}
		blob, err := a.lck.Close(plain)
		if err != nil {
			t.Fatal(err)
		}
		a.caller.setHook(nil)
		var resp backendrpc.AppendChangesResponse
		if err := (serverlink.Calls{Door: a.tab}).Invoke(ctx, a.tab.Who(), backendrpc.MethodBlobSyncAppendChanges, backendrpc.AppendChangesRequest{
			Workspace: old.WorkspaceID,
			Changes:   []backendrpc.BlobChange{{ChangeID: "old-visit", DeviceID: "old-device", Blob: blob}},
		}, &resp); err != nil {
			t.Fatal(err)
		}

		// Store B's pre-upgrade conflict where visits collided and an early edit waited in the outbox.
		baseRaw, _ := store.Export(b.data())
		b.caller.setHook(func(_ context.Context, _ string) error { return fmt.Errorf("offline") })
		b.editNote(ctx, "x00002", "early on B")
		b.sync(ctx)
		raw, _ = b.drawer.Get("cashflux:websync-outbox")
		ob = nil
		if err := json.Unmarshal([]byte(raw), &ob); err != nil || len(ob) != 1 {
			t.Fatalf("outbox of B: %v %d", err, len(ob))
		}
		ob[0].Changes = append(ob[0].Changes, visitChange("2000"))
		outRaw, _ := json.Marshal(ob)
		localRaw, _ := b.app.ExportJSON()
		scope := conflictcheckpoint.Scope{ServerID: ob[0].ServerID, AccountID: ob[0].AccountID, WorkspaceID: ob[0].WorkspaceID}
		sum := sha256.Sum256([]byte(scope.ServerID + "\x00" + scope.AccountID + "\x00" + scope.WorkspaceID))
		hash := hex.EncodeToString(sum[:12])
		conflictRaw, _ := json.Marshal(syncengine.StoredConflict{
			Checkpoint: conflictcheckpoint.Checkpoint{
				ID: "old-conflict", Scope: scope, State: conflictcheckpoint.StateKept,
				CreatedWallTime: time.Now(), Origin: conflictcheckpoint.OriginRejectedPush,
			},
			LocalJSON: localRaw, ServerJSON: baseRaw, ServerHeadSeq: resp.Head, ServerHeadHash: resp.HeadHash,
			CollidingKeys:  []syncengine.RecordKey{{Table: "appkv", ID: "cashflux:visit:lastOpen"}},
			PendingChanges: ob[0].Changes,
		})
		if err := b.drawer.Set(map[string]string{
			"cashflux:websync-outbox":           string(outRaw),
			"cashflux:websync-conflict:" + hash: string(conflictRaw),
		}); err != nil {
			t.Fatal(err)
		}
		b.caller.setHook(nil)

		// Later work done on B after the update.
		_, err = b.host.Transactions.SaveView(ctx, "later", "Later", transactions.View{Search: "zz", Time: transactions.Time{Kind: transactions.ThisMonth}})
		b.must("view", err)
		_, err = b.host.Recurring.MarkPaid(ctx, "r0", reviewDay(-1))
		b.must("paid", err)
		b.pay(ctx, "later-pay", "c1", 4242)
		_, err = b.host.Tasks.SaveView(ctx, "Later tasks", tasks.View{})
		b.must("task view", err)

		b.sync(ctx)
		if err := b.combine(ctx); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			b.sync(ctx)
			if a.sync(ctx) == settings.SyncConflict {
				if err := a.combine(ctx); err != nil {
					t.Fatal(err)
				}
			}
		}

		for _, d := range devs {
			f := d.data()
			if got := txnNote(f, "x00001"); got != "aa" {
				t.Errorf("%s: A edit x00001 = %q, want %q", d.devID, got, "aa")
			}
			if got := txnNote(f, "x00002"); got != "early on B" {
				t.Errorf("%s: early edit x00002 = %q, want %q", d.devID, got, "early on B")
			}
			if got := txnNote(f, "later-pay"); got == "(gone)" {
				t.Errorf("%s: later payment missing", d.devID)
			}
			if !strings.Contains(f.SettingsKV["cashflux:saved-txn-views"], "Later") {
				t.Errorf("%s: later saved view missing: %q", d.devID, f.SettingsKV["cashflux:saved-txn-views"])
			}
			if f.KV[bills.PaidKey] == "" || f.KV[bills.PaidKey] == "{}" {
				t.Errorf("%s: later bill paid mark missing: %q", d.devID, f.KV[bills.PaidKey])
			}
			if !strings.Contains(f.SettingsKV["cashflux:todo-views"]+f.KV["cashflux:todo-views"], "Later tasks") {
				t.Errorf("%s: later task view missing", d.devID)
			}
		}
		b.assertHistoryMatchesRecords(ctx, b)
	})
}

// Finding 9: when Combine both is overtaken by another device's push (which deleted a view,
// dismissed an alert, edited a payment, and deleted a payment), the second Combine both must still
// know what each side deleted and never resurrect deleted views, alerts, or transactions.
func TestOvertakenCombinePreservesDeletionsFromBothDevices(t *testing.T) {
	r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "over9", seedReviewHousehold(t, 50, 0))
		a, b := devs[0], devs[1]

		_, err := a.host.Transactions.SaveView(ctx, "vold", "Old view", transactions.View{Search: "q", Time: transactions.Time{Kind: transactions.ThisMonth}})
		a.must("view", err)
		_, err = a.host.Notifications.Post(ctx, notifications.Note{ID: "n1", Severity: notifications.Info, Title: copytext.Plain("n1")})
		a.must("post", err)
		_, err = a.host.Recurring.MarkPaid(ctx, "r0", reviewDay(-1))
		a.must("mark", err)
		a.sync(ctx)
		b.sync(ctx)

		a.editNote(ctx, "x00001", "aa")
		b.editNote(ctx, "x00001", "bb")
		b.editNote(ctx, "x00002", "only B")
		refsB, err := b.host.Transactions.Refs(ctx, []string{"x00005"})
		b.must("refsB", err)
		_, err = b.host.Transactions.Remove(ctx, refsB)
		b.must("removeB", err)
		a.sync(ctx)
		b.sync(ctx)

		var once sync.Once
		b.caller.setHook(func(_ context.Context, method string) error {
			if method == backendrpc.MethodBlobSyncAppendChanges {
				once.Do(func() {
					_, err := a.host.Transactions.ForgetView(ctx, "vold")
					a.must("forget", err)
					_, err = a.host.Notifications.Dismiss(ctx, "n1")
					a.must("dismiss", err)
					a.editNote(ctx, "x00003", "A meanwhile")
					refsA, err := a.host.Transactions.Refs(ctx, []string{"x00004"})
					a.must("refsA", err)
					_, err = a.host.Transactions.Remove(ctx, refsA)
					a.must("removeA", err)
					a.sync(ctx)
				})
			}
			return nil
		})

		for range 5 {
			c, _ := b.syncer.Conflict(ctx)
			if c.ID == "" {
				break
			}
			_ = b.syncer.Resolve(ctx, c.ID, settings.ResolveCombine)
		}
		b.caller.setHook(nil)
		for range 2 {
			b.sync(ctx)
			a.sync(ctx)
		}

		for _, d := range devs {
			f := d.data()
			if got := txnNote(f, "x00001"); got != "bb" {
				t.Errorf("%s: x00001 = %q, want bb", d.devID, got)
			}
			if got := txnNote(f, "x00002"); got != "only B" {
				t.Errorf("%s: x00002 = %q, want only B", d.devID, got)
			}
			if got := txnNote(f, "x00003"); got != "A meanwhile" {
				t.Errorf("%s: x00003 = %q, want A meanwhile", d.devID, got)
			}
			if got := txnNote(f, "x00004"); got != "(gone)" {
				t.Errorf("%s: x00004 deleted by A came back: %q", d.devID, got)
			}
			if got := txnNote(f, "x00005"); got != "(gone)" {
				t.Errorf("%s: x00005 deleted by B came back: %q", d.devID, got)
			}
			if strings.Contains(f.SettingsKV["cashflux:saved-txn-views"], `"vold"`) {
				t.Errorf("%s: deleted view vold came back: %q", d.devID, f.SettingsKV["cashflux:saved-txn-views"])
			}
			if len(alertFeedSummary(d)) != 0 {
				t.Errorf("%s: dismissed alert n1 came back: %v", d.devID, alertFeedSummary(d))
			}
		}
		b.assertHistoryMatchesRecords(ctx, a, b)
	})
}

// Finding 6: when a household KV value (such as the bill reserve cashflux:keep) is replaced on
// the losing device by another device's Combine both, the losing device must report Replaced > 0
// and save a safety copy containing its previous value before replacing it.
func TestReplacedHouseholdValueIsToldAndKeptOnLosingDevice(t *testing.T) {
	r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "val6", seedReviewHousehold(t, 50, 0))
		a, b := devs[0], devs[1]
		const key = "cashflux:keep"

		_, err := a.host.Recurring.SetKeep(ctx, money.New(1111_00, "USD"))
		a.must("keep A", err)
		_, err = b.host.Recurring.SetKeep(ctx, money.New(2222_00, "USD"))
		b.must("keep B", err)

		a.sync(ctx)
		b.sync(ctx)
		if err := b.combine(ctx); err != nil {
			t.Fatal(err)
		}
		a.sync(ctx)
		b.sync(ctx)

		st, err := a.syncer.SyncStatus(ctx)
		a.must("status A", err)
		if st.Replaced == 0 {
			t.Errorf("losing device A reported Replaced = 0 after its household value %s was replaced", key)
		}
		safety, err := a.dev.Safety(ctx)
		a.must("safety A", err)
		foundOnA := false
		for _, cp := range safety.Copies {
			f, err := a.dev.CopyFile(ctx, cp.ID)
			a.must("copyFile", err)
			ds, err := store.Import(f.Data)
			a.must("import copy", err)
			if strings.Contains(ds.KV[key], "1111") {
				foundOnA = true
				break
			}
		}
		if !foundOnA {
			t.Errorf("losing device A has no safety copy containing its replaced %s value (1111)", key)
		}
	})
}

// Finding 7: conflict copies of one household must never replace or evict safety copies belonging
// to another household on the same device.
func TestConflictCopiesOfOneHouseholdNeverRemoveAnotherHouseholdsCopies(t *testing.T) {
	r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
		srv := newR2ServerWay(t, false)
		d := bootR2Device(t, ctx, srv, "wsp7", r2BootOpts{setPasscode: true})
		raw := seedReviewHousehold(t, 5, 0)
		if err := d.dev.KeepSyncCopies(ctx, raw, raw); err != nil {
			t.Fatal(err)
		}
		if err := d.dev.AddBook(ctx, "second", "Second"); err != nil {
			t.Fatal(err)
		}
		if err := d.dev.KeepSyncCopies(ctx, raw, raw); err != nil {
			t.Fatal(err)
		}
		s, err := d.dev.Safety(ctx)
		if err != nil {
			t.Fatal(err)
		}
		byBook := map[string]int{}
		for _, c := range s.Copies {
			byBook[c.Workspace]++
		}
		if len(s.Copies) != 4 || byBook["Household"] != 2 || byBook["Second"] != 2 {
			t.Fatalf("copies = %+v (byBook=%v), want 4 copies (2 of Household, 2 of Second)", s.Copies, byBook)
		}
	})
}

// Finding 8: before choosing Combine both, Conflict reports what Combine both will drop (commands,
// not raw records) and labels newly added remote records as NewThere instead of GoneHere; after
// resolving, the deciding device reports what was kept and dropped, and the losing device names
// its dropped changes.
func TestConflictPreviewDeciderSummaryAndLosingDeviceChanges(t *testing.T) {
	r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "tell8", seedReviewHousehold(t, 50, 0))
		a, b := devs[0], devs[1]
		due := reviewDay(-1)

		// A adds a brand-new payment AND pays Rent (r0).
		bakeryAmt := money.New(2500, "USD")
		_, err := a.host.Transactions.Add(ctx, transactions.Draft{
			ID: "tx-new-from-a", AccountID: "chk", CategoryID: "c0", Day: due,
			Amount: &bakeryAmt, Payee: "Fresh Bakery",
		})
		a.must("add tx", err)
		_, err = a.host.Recurring.Pay(ctx, recurring.Payment{ID: "r0", Due: due})
		a.must("pay r0", err)

		// B renames Rent (r0) so A's Pay command collides with B's Edit command.
		f, err := b.host.Recurring.Form(ctx, "r0")
		b.must("form", err)
		f.Name = "Rent (renamed)"
		_, err = b.host.Recurring.Edit(ctx, f)
		b.must("edit r0", err)

		a.sync(ctx)
		if st := b.sync(ctx); st != settings.SyncConflict {
			t.Fatalf("B state = %s, want conflict", st)
		}

		c, err := b.syncer.Conflict(ctx)
		b.must("conflict", err)
		if len(c.CombineDrops) == 0 {
			t.Errorf("Conflict.CombineDrops is empty, want A's dropped Pay command")
		}
		var sawNewBakery bool
		for _, d := range c.Differences {
			if d.Name == "Fresh Bakery" {
				if d.GoneHere {
					t.Errorf("Fresh Bakery marked GoneHere=true, want NewThere=true")
				}
				if d.NewThere {
					sawNewBakery = true
				}
			}
		}
		if !sawNewBakery {
			t.Errorf("Fresh Bakery not marked NewThere in Differences: %+v", c.Differences)
		}

		if err := b.combine(ctx); err != nil {
			t.Fatal(err)
		}
		stB, err := b.syncer.SyncStatus(ctx)
		b.must("status B", err)
		if stB.Settled == nil || len(stB.Settled.Dropped) == 0 {
			t.Errorf("deciding device B SyncStatus.Settled = %+v, want dropped command summary", stB.Settled)
		}

		a.sync(ctx)
		stA, err := a.syncer.SyncStatus(ctx)
		a.must("status A", err)
		if stA.Replaced == 0 || len(stA.ReplacedNames) == 0 {
			t.Errorf("losing device A SyncStatus = (Replaced=%d, ReplacedNames=%+v), want dropped command names", stA.Replaced, stA.ReplacedNames)
		}
	})
}

// Finding 10: joining saved lists across devices writes one deterministic Activity entry
// explaining the joined value on both devices, and Undo of a single joined bill mark stays
// safely refused without disturbing the other device's mark.
func TestJoinedSavedListWritesOneActivityEntry(t *testing.T) {
	r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "join10", seedReviewHousehold(t, 50, 0))
		a, b := devs[0], devs[1]
		due0, due1 := reviewDay(-1), reviewDay(-2)

		ra, err := a.host.Recurring.MarkPaid(ctx, "r0", due0)
		a.must("mark r0", err)
		_, err = b.host.Recurring.MarkPaid(ctx, "r1", due1)
		b.must("mark r1", err)

		a.sync(ctx)
		b.sync(ctx)
		a.sync(ctx)
		b.sync(ctx)

		rawA, err := a.app.ExportJSON()
		a.must("export A", err)
		rawB, err := b.app.ExportJSON()
		b.must("export B", err)
		if string(rawA) != string(rawB) {
			t.Fatalf("devices diverged after list join")
		}

		var sawJoin bool
		for _, e := range a.data().AuditEntries {
			if e.Command == "sync.join" {
				for _, c := range e.Changes {
					if c.Table == "appkv" && c.ID == bills.PaidKey && c.After != "" {
						sawJoin = true
					}
				}
			}
		}
		if !sawJoin {
			t.Errorf("no sync.join Activity entry explaining joined %s", bills.PaidKey)
		}

		// Undo of A's earlier single-mark receipt must still be safely refused without dropping r1.
		if _, err := a.host.Kernel.Undo(ctx, ra); !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("Undo after list join err = %v, want ErrConflict", err)
		}
		isPaid, err := bills.IsPaid(a.data().KV[bills.PaidKey])
		a.must("parse paid", err)
		if !isPaid("r0", due0) || !isPaid("r1", due1) {
			t.Errorf("marks disturbed after refused Undo: %s", a.data().KV[bills.PaidKey])
		}
	})
}

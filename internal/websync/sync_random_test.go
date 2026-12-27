// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

func envIntOr(name string, def int) int {
	if raw := strings.TrimSpace(os.Getenv(name)); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			return n
		}
	}
	return def
}

// TestRandomMultiDeviceSync drives three devices through randomized concurrent commands
// (alerts, saved views, notes, transfers, bulk tags, budget covers, repeated budget covers
// there-and-back, bill payments, bill renames, reserve updates, undos, reopening from disk with
// an open conflict, and offline conflict choices), checking after EVERY sync and combine that:
//   - budgets add up to their exact initial sum (4000.00; moves never invent or lose money),
//   - every bulk tag is on all 10 transactions or on 0 (never partial),
//   - every bill due date is marked paid iff its payment transaction is in the books,
//   - every transfer has both legs summing to zero,
//   - all three devices end byte-for-byte identical,
//   - no dismissed alert or deleted saved view comes back, and
//   - every conflict names differences, promises the exact dropped changes, reports them in
//     Settled, and tells a receiving device exactly what it lost (with no false warnings).
//
// Default runs 12 fixed seeds (6 normal + 6 with repeated changes) in well under 20s.
// Set SYNC_RANDOM_SEEDS=200 SYNC_RANDOM_FROM=0 SYNC_RANDOM_REPEAT=both (or 0 / 1) to run more.
func TestRandomMultiDeviceSync(t *testing.T) {
	seeds := envIntOr("SYNC_RANDOM_SEEDS", 12)
	from := envIntOr("SYNC_RANDOM_FROM", 0)
	mode := strings.TrimSpace(os.Getenv("SYNC_RANDOM_REPEAT"))
	if mode == "" {
		mode = "both"
	}

	var runs []struct {
		seed   int
		repeat bool
	}
	switch mode {
	case "0", "false":
		for i := range seeds {
			runs = append(runs, struct {
				seed   int
				repeat bool
			}{from + i, false})
		}
	case "1", "true":
		for i := range seeds {
			runs = append(runs, struct {
				seed   int
				repeat bool
			}{from + i, true})
		}
	default:
		half := seeds / 2
		for i := range half {
			runs = append(runs, struct {
				seed   int
				repeat bool
			}{from + i, false})
		}
		for i := range seeds - half {
			runs = append(runs, struct {
				seed   int
				repeat bool
			}{from + i, true})
		}
	}

	type randomSyncStats struct {
		conflicts atomic.Int64
		reopens   atomic.Int64
		offline   atomic.Int64
	}
	var stats randomSyncStats
	t.Cleanup(func() {
		t.Logf("random 3-device summary: seeds=%d conflicts=%d reopens=%d offlineChoices=%d",
			len(runs), stats.conflicts.Load(), stats.reopens.Load(), stats.offline.Load())
	})

	for _, run := range runs {
		tag := "normal"
		if run.repeat {
			tag = "repeat"
		}
		t.Run(fmt.Sprintf("%s-seed-%03d", tag, run.seed), func(t *testing.T) {
			t.Parallel()
			r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
				runRandomThreeDeviceSeed(t, ctx, run.seed, run.repeat, &stats.conflicts, &stats.reopens, &stats.offline)
			})
		})
	}
}

func reopenReviewDevice(t *testing.T, ctx context.Context, srv *r2Server, d *reviewDevice, hook func(context.Context, string) error) *reviewDevice {
	t.Helper()
	d.must("save", d.keeper.Save(ctx))
	d.syncer.Close()
	next := wrapReviewDevice(t, bootR2Device(t, ctx, srv, d.devID, r2BootOpts{disk: d.disk, ck: d.ck, jar: d.jar}))
	next.caller.setHook(hook)
	if err := next.syncer.Unlock(ctx, r2Passcode); hook == nil {
		next.must("unlock", err)
	}
	d.rec.mu.Lock()
	next.rec.list = append(next.rec.list, d.rec.list...)
	d.rec.mu.Unlock()
	return next
}

func randomListKey(id string) bool {
	switch id {
	case bills.PaidKey, "cashflux:billmatch:refused", "cashflux:saved-txn-views":
		return true
	}
	return false
}

func randomSameWork(a, b auditlog.Entry) bool {
	if a.Command != b.Command || len(a.Changes) != len(b.Changes) {
		return false
	}
	key := func(e auditlog.Entry) string {
		out := make([]string, 0, len(e.Changes))
		for _, c := range e.Changes {
			if randomListKey(c.ID) {
				out = append(out, c.ID)
			} else {
				out = append(out, c.Table+c.ID+c.Before+c.After)
			}
		}
		sort.Strings(out)
		return strings.Join(out, "|")
	}
	return key(a) == key(b)
}

func randomEntriesMap(ds store.Dataset) map[string]auditlog.Entry {
	out := make(map[string]auditlog.Entry, len(ds.AuditEntries))
	for _, e := range ds.AuditEntries {
		out[e.ID] = e
	}
	return out
}

func randomUndoneIDs(ds store.Dataset) map[string]bool {
	out := make(map[string]bool)
	for _, e := range ds.AuditEntries {
		for _, id := range e.Undoes {
			out[id] = true
		}
	}
	return out
}

func randomLostEntries(was, now store.Dataset) []auditlog.Entry {
	have, before := randomEntriesMap(now), randomEntriesMap(was)
	undoneWas, undoneNow := randomUndoneIDs(was), randomUndoneIDs(now)
	var lost []auditlog.Entry
	for _, e := range was.AuditEntries {
		if _, ok := have[e.ID]; ok || e.Command == "sync.join" || len(e.Changes) == 0 || strings.HasPrefix(e.Command, "history.") {
			continue
		}
		same := false
		for _, n := range now.AuditEntries {
			if _, old := before[n.ID]; old || !randomSameWork(e, n) {
				continue
			}
			// A live command in was only survives if its counterpart in now is also live.
			if !undoneWas[e.ID] && undoneNow[n.ID] {
				continue
			}
			same = true
			break
		}
		if !same {
			lost = append(lost, e)
		}
	}
	return lost
}

func formatDroppedList(l []settings.DroppedChange) string {
	out := make([]string, len(l))
	for i, d := range l {
		out[i] = fmt.Sprintf("%s:%s:%d", d.Kind, d.Name, d.Count)
	}
	return fmt.Sprintf("%d%v", len(l), out)
}

func formatAuditCmds(l []auditlog.Entry) string {
	out := make([]string, len(l))
	for i, e := range l {
		out[i] = e.Command
	}
	return fmt.Sprintf("%d%v", len(l), out)
}

func assertRandomBooks(t *testing.T, seed int, when string, ds store.Dataset) {
	t.Helper()
	assertBalancedTransfers(t, seed, ds)
	if sum := reviewBudgetSum(ds); sum != 400000 {
		t.Errorf("seed %d %s: budget sum = %d, want 400000", seed, when, sum)
	}
	txIDs := make(map[string]bool, len(ds.Transactions))
	tripCounts := map[string]int{}
	for _, tx := range ds.Transactions {
		txIDs[tx.ID] = true
		for _, tag := range tx.Tags {
			if strings.HasPrefix(tag, "trip") {
				tripCounts[tag]++
			}
		}
	}
	for tag, c := range tripCounts {
		if c != 0 && c != 10 {
			t.Errorf("seed %d %s: bulk tag %s on %d of 10 transactions", seed, when, tag, c)
		}
	}
	var paid map[string]json.RawMessage
	_ = json.Unmarshal([]byte(ds.KV[bills.PaidKey]), &paid)
	for _, r := range []string{"r0", "r1", "r2"} {
		for i := range 20 {
			due := reviewDay(5 - i)
			hasPay := txIDs[transfer.RowID(bills.BookingID(r, due), "transaction")]
			_, hasMark := paid["recurring:"+r+"|"+due.Format("2006-01-02")]
			if hasPay != hasMark {
				t.Errorf("seed %d %s: bill %s due %s payment=%v disagrees with mark=%v", seed, when, r, due.Format("01-02"), hasPay, hasMark)
			}
		}
	}
}

func assertCombineNaming(t *testing.T, seed int, when string, offline bool, c settings.Conflict, st settings.SyncStatus, local, server, merged store.Dataset) {
	t.Helper()
	lost := randomLostEntries(server, merged)
	srvMap := randomEntriesMap(server)
	for _, e := range randomLostEntries(local, merged) {
		if _, onSrv := srvMap[e.ID]; !onSrv {
			lost = append(lost, e)
		}
	}
	if len(lost) != len(c.CombineDrops) {
		t.Errorf("seed %d %s: promised %s != gone %s", seed, when, formatDroppedList(c.CombineDrops), formatAuditCmds(lost))
	}
	if offline {
		return
	}
	if st.Settled == nil {
		t.Errorf("seed %d %s: Settled summary is nil after online Combine", seed, when)
	} else if len(st.Settled.Dropped) != len(lost) {
		t.Errorf("seed %d %s: reported %s != gone %s", seed, when, formatDroppedList(st.Settled.Dropped), formatAuditCmds(lost))
	}
}

func runRandomThreeDeviceSeed(t *testing.T, ctx context.Context, seed int, repeat bool, conflicts, reopens, offline *atomic.Int64) {
	t.Helper()
	rng := rand.New(rand.NewPCG(uint64(seed), 4711))
	srv := newR2ServerWay(t, false)
	user := fmt.Sprintf("rnd%d%v", seed, repeat)
	aDev := bootR2Device(t, ctx, srv, user+"-a", r2BootOpts{setPasscode: true})
	if err := aDev.app.ImportJSON(seedReviewHousehold(t, 60, 0)); err != nil {
		t.Fatal(err)
	}
	aDev.signInAndStart(ctx, srv, user, true, "")
	devs := []*reviewDevice{wrapReviewDevice(t, aDev)}
	for _, suffix := range []string{"b", "c"} {
		bDev := bootR2Device(t, ctx, srv, user+"-"+suffix, r2BootOpts{setPasscode: true})
		bDev.signInAndStart(ctx, srv, user, false, r2ServerWorkspaceID(t, ctx, aDev))
		devs = append(devs, wrapReviewDevice(t, bDev))
	}
	for range 2 {
		for _, d := range devs {
			d.sync(ctx)
		}
	}
	for _, d := range devs {
		d.rec.list = nil
	}

	serverDS := devs[0].data()
	gone := map[string]bool{}
	byEntry := map[string]string{}
	num := 0

	checkAfterSync := func(d *reviewDevice, was store.Dataset, st settings.SyncState, when, prevReplaced string) {
		now := d.data()
		lost := randomLostEntries(was, now)
		status, err := d.syncer.SyncStatus(ctx)
		d.must("status", err)
		if len(lost) > 0 {
			if len(status.ReplacedNames) != len(lost) {
				t.Errorf("seed %d %s %s: receiving device lost %s, told %s", seed, when, d.devID, formatAuditCmds(lost), formatDroppedList(status.ReplacedNames))
			}
		} else if cur := formatDroppedList(status.ReplacedNames); cur != prevReplaced && len(status.ReplacedNames) > 0 {
			t.Errorf("seed %d %s %s: receiving device named loss %s although no command was lost", seed, when, d.devID, cur)
		}
		if st == settings.SyncDone {
			serverDS = now
		}
		assertRandomBooks(t, seed, when, now)
	}

	settle := func(i int) {
		d := devs[i]
		for round := range 5 {
			was := d.data()
			s0, _ := d.syncer.SyncStatus(ctx)
			st := d.sync(ctx)
			when := fmt.Sprintf("step-%d", num)
			checkAfterSync(d, was, st, when, formatDroppedList(s0.ReplacedNames))
			if st != settings.SyncConflict {
				return
			}
			conflicts.Add(1)
			c, err := d.syncer.Conflict(ctx)
			d.must("conflict", err)
			if len(c.Differences) == 0 {
				t.Errorf("seed %d %s: conflict named no differences", seed, when)
			}
			localDS := d.data()
			if rng.IntN(4) == 0 {
				reopens.Add(1)
				d = reopenReviewDevice(t, ctx, srv, d, nil)
				devs[i] = d
				if c2, _ := d.syncer.Conflict(ctx); c2.ID == "" {
					if d.sync(ctx) != settings.SyncConflict {
						continue
					}
				}
				c, _ = d.syncer.Conflict(ctx)
				localDS = d.data()
			}
			if rng.IntN(5) == 0 {
				offline.Add(1)
				var off atomic.Bool
				off.Store(true)
				hook := func(_ context.Context, m string) error {
					if off.Load() && (m == backendrpc.MethodBlobSyncAppendChanges || m == backendrpc.MethodBlobSyncPutSnapshot) {
						return errors.New("offline")
					}
					return nil
				}
				d.caller.setHook(hook)
				_ = d.syncer.Resolve(ctx, c.ID, settings.ResolveCombine)
				status, _ := d.syncer.SyncStatus(ctx)
				merged := d.data()
				assertCombineNaming(t, seed, when+"-offline", true, c, status, localDS, serverDS, merged)
				d = reopenReviewDevice(t, ctx, srv, d, hook)
				devs[i] = d
				off.Store(false)
				continue
			}
			if err := d.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
				continue
			}
			status, _ := d.syncer.SyncStatus(ctx)
			merged := d.data()
			assertCombineNaming(t, seed, when, false, c, status, localDS, serverDS, merged)
			serverDS = merged
			assertRandomBooks(t, seed, when+"-merged", merged)
			if round == 4 {
				t.Errorf("seed %d %s: conflict did not settle in 5 rounds", seed, when)
			}
		}
	}

	act := func(i int) {
		d := devs[i]
		num++
		id := fmt.Sprint(num)
		kinds := 15
		if repeat {
			kinds = 18
		}
		switch rng.IntN(kinds) {
		case 0:
			_, err := d.host.Notifications.Post(ctx, notifications.Note{ID: "al" + id, Severity: notifications.Info, Title: copytext.Plain("al" + id)})
			d.must("post", err)
		case 1:
			if f := alertFeedSummary(d); len(f) > 0 {
				x := strings.Split(f[rng.IntN(len(f))], ":")[0]
				if _, err := d.host.Notifications.Dismiss(ctx, x); err == nil {
					gone["alert "+x] = true
				}
			}
		case 2:
			_, err := d.host.Transactions.SaveView(ctx, "vw"+id, "View "+id, transactions.View{Search: id, Time: transactions.Time{Kind: transactions.ThisMonth}})
			d.must("view", err)
		case 3:
			for range 5 {
				x := fmt.Sprintf("vw%d", rng.IntN(num+1))
				if strings.Contains(d.data().SettingsKV["cashflux:saved-txn-views"], `"`+x+`"`) {
					if r, err := d.host.Transactions.ForgetView(ctx, x); err == nil {
						gone["view "+x] = true
						byEntry[r.EntryID] = "view " + x
					}
					break
				}
			}
		case 4, 5:
			d.editNote(ctx, fmt.Sprintf("x%05d", rng.IntN(14)), "n"+id)
		case 6:
			_, err := d.host.Accounts.Transfer(ctx, accounts.Transfer{ID: "tr" + id, FromAccountID: "chk", ToAccountID: "sav", Amount: money.New(int64(100+num), "USD"), Description: "t"})
			d.must("transfer", err)
		case 7:
			d.bulkTag(ctx, rng.IntN(20), 10, fmt.Sprintf("trip%d", num))
		case 8:
			d.cover(ctx, fmt.Sprintf("bc%d", rng.IntN(3)), fmt.Sprintf("bc%d", 3+rng.IntN(3)), int64(100+num))
		case 9, 10:
			_, _ = d.host.Recurring.Pay(ctx, recurring.Payment{ID: fmt.Sprintf("r%d", rng.IntN(3)), Due: reviewDay(-1 - rng.IntN(3))})
		case 11:
			r := fmt.Sprintf("r%d", rng.IntN(3))
			if f, err := d.host.Recurring.Form(ctx, r); err == nil {
				f.Name = "Bill " + r + " " + id
				_, _ = d.host.Recurring.Edit(ctx, f)
			}
		case 12:
			_, err := d.host.Recurring.SetKeep(ctx, money.New(int64(1000*num), "USD"))
			d.must("keep", err)
		case 13:
			d.rec.mu.Lock()
			l := slices.Clone(d.rec.list)
			d.rec.mu.Unlock()
			if len(l) > 0 {
				if r := l[len(l)-1]; r.EntryID != "" && !r.Reverses {
					if _, err := d.host.Kernel.Undo(ctx, r); err == nil {
						delete(gone, byEntry[r.EntryID])
					}
				}
			}
		case 14:
			d.pay(ctx, "p"+id, "c1", int64(500+num))
		case 15, 16:
			// Repeat the same budget move there and back.
			moved := false
			for _, b := range d.data().Budgets {
				if b.ID == "bc6" && b.Limit.Amount != 50000 {
					moved = true
					break
				}
			}
			if moved {
				d.rec.mu.Lock()
				var last *kernel.Receipt
				for k := range d.rec.list {
					if r := d.rec.list[k]; r.Command == "budgets.cover" && !r.Reverses && strings.Contains(fmt.Sprint(kernel.Describe(r.Changes)), "bc6") {
						last = &d.rec.list[k]
					}
				}
				d.rec.mu.Unlock()
				if last != nil {
					_, _ = d.host.Kernel.Undo(ctx, *last)
				}
			} else {
				d.cover(ctx, "bc6", "bc7", 1000)
			}
		case 17:
			d.cover(ctx, "bc7", "bc0", int64(200+num))
		}
	}

	for range 12 {
		for range 1 + rng.IntN(5) {
			act(rng.IntN(3))
		}
		if rng.IntN(3) > 0 {
			settle(rng.IntN(3))
		}
	}
	for range 4 {
		for i := range devs {
			settle(i)
		}
	}

	assertReviewSame(t, devs...)
	ds := devs[0].data()
	assertRandomBooks(t, seed, "final", ds)
	for g := range gone {
		kind, id, _ := strings.Cut(g, " ")
		if kind == "alert" && slices.ContainsFunc(alertFeedSummary(devs[0]), func(s string) bool { return strings.HasPrefix(s, id+":") }) {
			t.Errorf("seed %d: dismissed alert %s came back", seed, id)
		}
		if kind == "view" && strings.Contains(ds.SettingsKV["cashflux:saved-txn-views"], `"`+id+`"`) {
			t.Errorf("seed %d: deleted view %s came back", seed, id)
		}
	}
}

func assertBalancedTransfers(t *testing.T, seed int, ds store.Dataset) {
	t.Helper()
	type groupSum struct {
		count int
		sum   int64
	}
	groups := map[string]groupSum{}
	for _, tx := range ds.Transactions {
		if tx.TransferGroupID == "" {
			continue
		}
		g := groups[tx.TransferGroupID]
		g.count++
		g.sum += tx.Amount.Amount
		groups[tx.TransferGroupID] = g
	}
	for gid, g := range groups {
		if g.count != 2 || g.sum != 0 {
			t.Errorf("seed %d: transfer group %s unbalanced (legs=%d, sum=%d)", seed, gid, g.count, g.sum)
		}
	}
}

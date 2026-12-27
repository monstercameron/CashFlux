// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/domain"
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

func reviewBudgetSum(ds store.Dataset) int64 {
	var sum int64
	for _, b := range ds.Budgets {
		sum += b.Limit.Amount
		for _, boost := range b.PeriodBoosts {
			sum += boost
		}
	}
	return sum
}

func reviewSettleAll(ctx context.Context, devs ...*reviewDevice) {
	for range 3 {
		for _, d := range devs {
			d.sync(ctx)
		}
	}
}

func assertReviewSame(t *testing.T, devs ...*reviewDevice) {
	t.Helper()
	raws := make([]string, len(devs))
	for i, d := range devs {
		raw, err := d.app.ExportJSON()
		d.must("export", err)
		raws[i] = string(raw)
	}
	for i := 1; i < len(raws); i++ {
		if raws[0] != raws[i] {
			t.Fatalf("%s and %s diverged after settle", devs[0].devID, devs[i].devID)
		}
	}
}

// N1: A command done, undone, synced, and done again on A while B edits an overlapping record
// must stay whole on Combine both (never creating budget money or leaving a partial bulk tag)
// and must be named as dropped when B's edit wins.
func TestRepeatedCommandAfterUndoStaysWhole(t *testing.T) {
	type step func(ctx context.Context, d *reviewDevice)
	cases := []struct {
		name               string
		there, back, other step
		check              func(t *testing.T, ds store.Dataset)
	}{
		{
			name:  "budget",
			there: func(ctx context.Context, d *reviewDevice) { d.cover(ctx, "bc0", "bc1", 1000) },
			back: func(ctx context.Context, d *reviewDevice) {
				_, err := d.host.Kernel.Undo(ctx, d.rec.list[len(d.rec.list)-1])
				d.must("undo", err)
			},
			other: func(ctx context.Context, d *reviewDevice) { d.cover(ctx, "bc0", "bc2", 700) },
			check: func(t *testing.T, ds store.Dataset) {
				t.Helper()
				if sum := reviewBudgetSum(ds); sum != 400000 {
					t.Errorf("budget sum = %d, want 400000 (invented/lost money)", sum)
				}
			},
		},
		{
			name:  "bulk",
			there: func(ctx context.Context, d *reviewDevice) { d.bulkTag(ctx, 0, 20, "trip") },
			back: func(ctx context.Context, d *reviewDevice) {
				_, err := d.host.Kernel.Undo(ctx, d.rec.list[len(d.rec.list)-1])
				d.must("undo", err)
			},
			other: func(ctx context.Context, d *reviewDevice) { d.editNote(ctx, "x00003", "B's note") },
			check: func(t *testing.T, ds store.Dataset) {
				t.Helper()
				if n := taggedCount(ds, "trip"); n != 0 && n != 20 {
					t.Errorf("bulk tag count = %d, want 0 or 20", n)
				}
			},
		},
		{
			name: "transfer",
			there: func(ctx context.Context, d *reviewDevice) {
				_, err := d.host.Accounts.Transfer(ctx, accounts.Transfer{
					ID: "tt", FromAccountID: "chk", ToAccountID: "sav",
					Amount: money.New(5000, "USD"), Day: reviewDay(1), Description: "T",
				})
				d.must("transfer", err)
			},
			back: func(ctx context.Context, d *reviewDevice) {
				_, err := d.host.Kernel.Undo(ctx, d.rec.list[len(d.rec.list)-1])
				d.must("undo", err)
			},
			other: func(ctx context.Context, d *reviewDevice) { d.editNote(ctx, "x00003", "B's note") },
			check: func(t *testing.T, ds store.Dataset) {
				t.Helper()
				sides, sum := 0, int64(0)
				for _, tx := range ds.Transactions {
					if tx.TransferGroupID != "" {
						sides++
						sum += tx.Amount.Amount
					}
				}
				if sides != 2 || sum != 0 {
					t.Errorf("transfer sides=%d sum=%d, want 2 and 0", sides, sum)
				}
			},
		},
	}

	for _, tc := range cases {
		for _, first := range []int{0, 1} {
			t.Run(fmt.Sprintf("%s-first-on-%d", tc.name, first), func(t *testing.T) {
				t.Parallel()
				r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
					devs := reviewCluster(t, ctx, fmt.Sprintf("n1%s%d", tc.name[:3], first), seedReviewHousehold(t, 60, 0))
					a, b := devs[0], devs[1]

					// Perform the command, undo it, and sync both devices so the old pair is shared history.
					tc.there(ctx, devs[first])
					tc.back(ctx, devs[first])
					reviewSettleAll(ctx, a, b)
					a.rec.list, b.rec.list = nil, nil

					// Now A repeats the command while B makes an overlapping edit; B combines.
					tc.there(ctx, a)
					if tc.name == "transfer" {
						a.editNote(ctx, "x00003", "A's note")
					}
					tc.other(ctx, b)
					a.sync(ctx)
					if st := b.sync(ctx); st != settings.SyncConflict {
						t.Fatalf("expected conflict on B, got %s", st)
					}
					c, err := b.syncer.Conflict(ctx)
					b.must("conflict", err)
					if len(c.CombineDrops) != 1 {
						t.Errorf("promised CombineDrops = %+v, want 1 dropped command", c.CombineDrops)
					}
					if err := b.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
						t.Fatal(err)
					}
					stB, err := b.syncer.SyncStatus(ctx)
					b.must("status B", err)
					if stB.Settled == nil || len(stB.Settled.Dropped) != 1 {
						t.Errorf("settled summary on B = %+v, want 1 dropped command", stB.Settled)
					}
					reviewSettleAll(ctx, a, b)
					assertReviewSame(t, a, b)

					ds := b.data()
					tc.check(t, ds)
					if tc.name != "transfer" {
						keptA, allA, _ := a.survived(ds)
						if keptA != 0 || allA != 1 {
							t.Errorf("A Activity survived = %d/%d, want 0/1 (repeated command dropped)", keptA, allA)
						}
					}
					stA, err := a.syncer.SyncStatus(ctx)
					a.must("status A", err)
					if len(stA.ReplacedNames) != 1 {
						t.Errorf("A ReplacedNames = %+v, want 1 dropped command", stA.ReplacedNames)
					}
					b.assertHistoryMatchesRecords(ctx, a, b)
				})
			})
		}
	}
}

// N2: When B's budget move and bulk tag reach C, A's Combine drops B's changes on the server,
// and C then moves money and combines, B's dropped commands still on C must stay whole (either
// coming back whole or going whole) so budgets never create money and bulk tags never split.
func TestStaleDroppedCommandOnThirdDeviceStaysWhole(t *testing.T) {
	r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "n2stale", seedReviewHousehold(t, 60, 0), "c")
		a, b, c := devs[0], devs[1], devs[2]

		b.cover(ctx, "bc0", "bc3", 1000)
		b.bulkTag(ctx, 0, 10, "b-trip")
		b.sync(ctx)
		c.sync(ctx)

		a.cover(ctx, "bc1", "bc3", 200)
		a.bulkTag(ctx, 5, 10, "a-trip")
		if st := a.sync(ctx); st == settings.SyncConflict {
			if err := a.combine(ctx); err != nil {
				t.Fatal(err)
			}
		}

		c.cover(ctx, "bc1", "bc4", 30)
		c.editNote(ctx, "x00012", "C")
		if st := c.sync(ctx); st == settings.SyncConflict {
			if err := c.combine(ctx); err != nil {
				t.Fatal(err)
			}
		}

		reviewSettleAll(ctx, a, b, c)
		assertReviewSame(t, a, b, c)

		ds := c.data()
		if sum := reviewBudgetSum(ds); sum != 400000 {
			t.Errorf("budget sum = %d, want 400000", sum)
		}
		if n := taggedCount(ds, "b-trip"); n != 0 && n != 10 {
			t.Errorf("b-trip tagged = %d of 10, want 0 or 10", n)
		}
		if n := taggedCount(ds, "a-trip"); n != 0 && n != 10 {
			t.Errorf("a-trip tagged = %d of 10, want 0 or 10", n)
		}
		c.assertHistoryMatchesRecords(ctx, a, b, c)
	})
}

// N3: When three devices pay different bills so their paid-mark lists join together, and a third
// device's bill rename drops one of those payments, walking back through the history must roll
// back only each entry's delta so the dropped payment's mark is still found and removed.
func TestPaidMarkRemovedWhenPaymentDroppedFromJoinedList(t *testing.T) {
	r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "n3mark", seedReviewHousehold(t, 30, 0), "c")
		a, b, c := devs[0], devs[1], devs[2]

		pay := func(d *reviewDevice, id string, back int) {
			_, err := d.host.Recurring.Pay(ctx, recurring.Payment{ID: id, Due: reviewDay(back)})
			d.must("pay "+id, err)
		}
		mayCombine := func(d *reviewDevice) {
			if d.sync(ctx) == settings.SyncConflict {
				if err := d.combine(ctx); err != nil {
					t.Fatal(err)
				}
			}
		}

		pay(a, "r1", -2)
		a.sync(ctx)
		c.sync(ctx)

		pay(b, "r2", -3)
		a.editNote(ctx, "x00001", "A")
		a.sync(ctx)

		b.editNote(ctx, "x00001", "B")
		pay(a, "r0", -1)
		a.editNote(ctx, "x00002", "A2")

		mayCombine(b)
		mayCombine(a)

		form, err := c.host.Recurring.Form(ctx, "r2")
		c.must("form r2", err)
		form.Name = "Rent, C"
		_, err = c.host.Recurring.Edit(ctx, form)
		c.must("edit r2", err)
		mayCombine(c)

		reviewSettleAll(ctx, a, b, c)
		assertReviewSame(t, a, b, c)

		ds := a.data()
		isPaid, err := bills.IsPaid(ds.KV[bills.PaidKey])
		if err != nil {
			t.Fatal(err)
		}
		txIDs := map[string]bool{}
		for _, tx := range ds.Transactions {
			txIDs[tx.ID] = true
		}
		for _, check := range []struct {
			id   string
			back int
		}{{"r0", -1}, {"r1", -2}, {"r2", -3}} {
			due := reviewDay(check.back)
			hasPay := txIDs[transfer.RowID(bills.BookingID(check.id, due), "transaction")]
			hasMark := isPaid(bills.RecurringBill(check.id), due)
			if hasPay != hasMark {
				t.Errorf("bill %s due %s: hasPayment=%v disagrees with markedPaid=%v (paid=%s)",
					check.id, due.Format("2006-01-02"), hasPay, hasMark, ds.KV[bills.PaidKey])
			}
		}
	})
}

// N4: When B's conflict choice drops A's earlier edit and A then hits a conflict of its own
// before hearing from B, A's conflict preview and settled summary must both name A's dropped edit.
func TestDroppedElsewhereNamedInOwnConflict(t *testing.T) {
	r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "n4told", seedReviewHousehold(t, 60, 0))
		a, b := devs[0], devs[1]

		a.editNote(ctx, "x00001", "first of A")
		b.editNote(ctx, "x00001", "B")
		a.sync(ctx)
		if st := b.sync(ctx); st != settings.SyncConflict {
			t.Fatalf("expected conflict on B, got %s", st)
		}
		if err := b.combine(ctx); err != nil {
			t.Fatal(err)
		}

		// Before hearing of B's choice, A makes another edit and gets its own conflict.
		a.editNote(ctx, "x00002", "second of A")
		if st := a.sync(ctx); st != settings.SyncConflict {
			t.Fatalf("expected conflict on A, got %s", st)
		}
		c, err := a.syncer.Conflict(ctx)
		a.must("conflict A", err)
		if len(c.CombineDrops) != 1 || c.CombineDrops[0].Name != "Shop 1" {
			t.Errorf("A promised CombineDrops = %+v, want 1 item naming Shop 1", c.CombineDrops)
		}
		if err := a.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
			t.Fatal(err)
		}
		stA, err := a.syncer.SyncStatus(ctx)
		a.must("status A", err)
		if stA.Settled == nil || len(stA.Settled.Dropped) != 1 || stA.Settled.Dropped[0].Name != "Shop 1" {
			t.Errorf("A Settled = %+v, want 1 dropped item naming Shop 1", stA.Settled)
		}
		reviewSettleAll(ctx, a, b)
		assertReviewSame(t, a, b)
		if got := txnNote(a.data(), "x00001"); got != "B" {
			t.Errorf("x00001 = %q, want B", got)
		}
		if got := txnNote(a.data(), "x00002"); got != "second of A" {
			t.Errorf("x00002 = %q, want second of A", got)
		}
	})
}

func (d *reviewDevice) setValue(ctx context.Context, kind kernel.Keyspace, key, raw string) {
	d.t.Helper()
	_, err := d.host.Kernel.Do(ctx, kernel.Command{Name: "test.value", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kind, key, raw)
	}})
	d.must("setValue "+key, err)
}

func hasDroppedKind(drops []settings.DroppedChange, kind string) bool {
	for _, dc := range drops {
		if dc.Kind == kind {
			return true
		}
	}
	return false
}

// N5: Household values without an audit entry (such as saved reports or layout) must be named
// before the choice, in the settled summary, and on the losing device — both alone and alongside
// another colliding edit.
func TestUnauditedHouseholdValuesNamedInAllCases(t *testing.T) {
	cases := []struct {
		name     string
		withEdit bool
		key      string
		valA     string
		valB     string
		space    kernel.Keyspace
		wantKind string
	}{
		{"only-saved-reports", false, "cashflux:saved-reports", `{"r":"A"}`, `{"r":"B"}`, kernel.Values, "layout"},
		{"both-saved-reports", true, "cashflux:saved-reports", `{"r":"A"}`, `{"r":"B"}`, kernel.Values, "layout"},
		{"only-theme", false, "cashflux:prefs", `{"theme":"dark","weekStart":1}`, `{"theme":"light","weekStart":1}`, kernel.Values, "prefs"},
		{"both-planning", true, "cashflux:planning:config", `{"x":1}`, `{"x":2}`, kernel.SettingValues, "planning"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
				devs := reviewCluster(t, ctx, "n5"+tc.name[:6], seedReviewHousehold(t, 30, 0))
				a, b := devs[0], devs[1]

				a.setValue(ctx, tc.space, tc.key, tc.valA)
				b.setValue(ctx, tc.space, tc.key, tc.valB)
				if tc.withEdit {
					a.editNote(ctx, "x00001", "A")
					b.editNote(ctx, "x00001", "B")
				}
				a.sync(ctx)
				if st := b.sync(ctx); st != settings.SyncConflict {
					t.Fatalf("expected conflict on B, got %s", st)
				}
				c, err := b.syncer.Conflict(ctx)
				b.must("conflict", err)
				if !hasDroppedKind(c.CombineDrops, tc.wantKind) {
					t.Errorf("promised CombineDrops = %+v, missing %q", c.CombineDrops, tc.wantKind)
				}
				if err := b.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
					t.Fatal(err)
				}
				stB, err := b.syncer.SyncStatus(ctx)
				b.must("status B", err)
				if stB.Settled == nil || !hasDroppedKind(stB.Settled.Dropped, tc.wantKind) {
					t.Errorf("Settled = %+v, missing dropped kind %q", stB.Settled, tc.wantKind)
				}
				reviewSettleAll(ctx, a, b)
				assertReviewSame(t, a, b)
				stA, err := a.syncer.SyncStatus(ctx)
				a.must("status A", err)
				if !hasDroppedKind(stA.ReplacedNames, tc.wantKind) {
					t.Errorf("A ReplacedNames = %+v, missing %q", stA.ReplacedNames, tc.wantKind)
				}
			})
		})
	}
}

// N6: Age-trimmed history entries and commands both devices performed identically must never be
// named as dropped on the receiving device, and Settled.Kept must count commands rather than raw
// record writes.
func TestTrimmedHistoryAndIdenticalCommandsNotNamedAsLost(t *testing.T) {
	r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
		ds, err := store.Import(seedReviewHousehold(t, 60, 0))
		if err != nil {
			t.Fatal(err)
		}
		for i := range 40 {
			ds.AuditEntries = append(ds.AuditEntries, auditlog.Entry{
				ID: fmt.Sprintf("anc%d", i), At: time.Now().AddDate(0, -13, 0),
				Actor: "user", Action: "updated", EntityType: "transaction", EntityID: "x00000",
				Command: "transactions.edit", Needs: "records", Summary: fmt.Sprintf("Old %d", i),
				Changes: auditlog.Changes{{Table: "transactions", ID: "x00040", Name: fmt.Sprintf("Old %d", i), Before: "aa", After: "bb"}},
				Dropped: true,
			})
		}
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		devs := reviewCluster(t, ctx, "n6names", raw)
		a, b := devs[0], devs[1]

		for _, d := range devs {
			_, err := d.host.Recurring.Pay(ctx, recurring.Payment{ID: "r0", Due: reviewDay(-1)})
			d.must("pay r0", err)
		}
		_, err = b.host.Kernel.TrimHistory(ctx)
		b.must("trim", err)
		a.editNote(ctx, "x00001", "A")
		b.editNote(ctx, "x00001", "B")

		a.sync(ctx)
		if st := b.sync(ctx); st != settings.SyncConflict {
			t.Fatalf("expected conflict on B, got %s", st)
		}
		c, err := b.syncer.Conflict(ctx)
		b.must("conflict", err)
		if len(c.CombineDrops) != 1 || c.CombineDrops[0].Name != "Shop 1" {
			t.Errorf("promised CombineDrops = %+v, want 1 item (Shop 1)", c.CombineDrops)
		}
		if err := b.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
			t.Fatal(err)
		}
		stB, err := b.syncer.SyncStatus(ctx)
		b.must("status B", err)
		if stB.Settled == nil || stB.Settled.Kept != 2 || len(stB.Settled.Dropped) != 1 || stB.Settled.Dropped[0].Name != "Shop 1" {
			t.Errorf("Settled = %+v, want Kept=2 (commands, not records) and 1 dropped (Shop 1)", stB.Settled)
		}
		reviewSettleAll(ctx, a, b)
		assertReviewSame(t, a, b)

		stA, err := a.syncer.SyncStatus(ctx)
		a.must("status A", err)
		if len(stA.ReplacedNames) != 1 || stA.ReplacedNames[0].Name != "Shop 1" {
			t.Errorf("A ReplacedNames = %+v (count %d), want only Shop 1", stA.ReplacedNames, len(stA.ReplacedNames))
		}
	})
}

// N7: When both devices edit the same saved view differently, Combine both must drop the losing
// edit's Activity entry and name the dropped saved-view change before, after, and on the other
// device (both alone and alongside another conflict).
func TestSameSavedViewEditedOnBothNamesAndDropsLosingEntry(t *testing.T) {
	for _, withOther := range []bool{false, true} {
		t.Run(fmt.Sprintf("withOther=%v", withOther), func(t *testing.T) {
			t.Parallel()
			r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
				devs := reviewCluster(t, ctx, fmt.Sprintf("n7v%v", withOther), seedReviewHousehold(t, 30, 0))
				a, b := devs[0], devs[1]

				save := func(d *reviewDevice, search string) {
					_, err := d.host.Transactions.SaveView(ctx, "v1", "Mine", transactions.View{
						Search: search, Time: transactions.Time{Kind: transactions.ThisMonth},
					})
					d.must("saveView", err)
				}
				save(a, "old")
				reviewSettleAll(ctx, a, b)
				a.rec.list, b.rec.list = nil, nil

				save(a, "AAA")
				save(b, "BBB")
				if withOther {
					a.editNote(ctx, "x00001", "A")
					b.editNote(ctx, "x00001", "B")
				}
				a.sync(ctx)
				if st := b.sync(ctx); st != settings.SyncConflict {
					t.Fatalf("expected conflict on B, got %s", st)
				}
				c, err := b.syncer.Conflict(ctx)
				b.must("conflict", err)
				if !hasDroppedKind(c.CombineDrops, "saved-views") {
					t.Errorf("promised CombineDrops = %+v, missing saved-views", c.CombineDrops)
				}
				if err := b.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
					t.Fatal(err)
				}
				stB, err := b.syncer.SyncStatus(ctx)
				b.must("status B", err)
				if stB.Settled == nil || !hasDroppedKind(stB.Settled.Dropped, "saved-views") {
					t.Errorf("Settled = %+v, missing saved-views", stB.Settled)
				}
				reviewSettleAll(ctx, a, b)
				assertReviewSame(t, a, b)

				ds := b.data()
				if keptA, allA, _ := a.survived(ds); keptA != 0 {
					t.Errorf("A losing SaveView stayed in Activity: survived=%d/%d", keptA, allA)
				}
				stA, err := a.syncer.SyncStatus(ctx)
				a.must("status A", err)
				if !hasDroppedKind(stA.ReplacedNames, "saved-views") {
					t.Errorf("A ReplacedNames = %+v, missing saved-views", stA.ReplacedNames)
				}
			})
		})
	}
}

// N8: When one device deletes an account and the other device books a payment in it, the account
// and payment must stay, the deletion must leave Activity, and the remover must be told the
// account was not deleted because the other device used it.
func TestDeletedAccountUsedOnOtherDeviceStaysAndTellsRemover(t *testing.T) {
	for _, combineOn := range []int{0, 1} {
		label := []string{"user-combines", "remover-combines"}[combineOn]
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
				ds, err := store.Import(seedReviewHousehold(t, 30, 0))
				if err != nil {
					t.Fatal(err)
				}
				ds.Accounts = append(ds.Accounts, edgeAccount("old", "Old account", 500))
				raw, err := store.Export(ds)
				if err != nil {
					t.Fatal(err)
				}
				devs := reviewCluster(t, ctx, fmt.Sprintf("n8acc%d", combineOn), raw)
				user, remover := devs[0], devs[1]

				amt := money.New(700, "USD")
				_, err = user.host.Transactions.Add(ctx, transactions.Draft{
					ID: "late", Amount: &amt, Payee: "Late", CategoryID: "c1", AccountID: "old", Day: reviewDay(0),
				})
				user.must("add tx", err)
				_, err = remover.host.Accounts.Remove(ctx, "old")
				remover.must("remove acc", err)

				decider, first := devs[combineOn], devs[1-combineOn]
				first.sync(ctx)
				if st := decider.sync(ctx); st != settings.SyncConflict {
					t.Fatalf("expected conflict on %s, got %s", decider.devID, st)
				}
				c, err := decider.syncer.Conflict(ctx)
				decider.must("conflict", err)
				if len(c.CombineDrops) != 1 || c.CombineDrops[0].Kind != "kept-account" || c.CombineDrops[0].Name != "Old account" {
					t.Errorf("promised CombineDrops = %+v, want [{Kind:kept-account Name:Old account}]", c.CombineDrops)
				}
				if err := decider.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
					t.Fatal(err)
				}
				stDecider, err := decider.syncer.SyncStatus(ctx)
				decider.must("status decider", err)
				if stDecider.Settled == nil || stDecider.Settled.Kept != 1 || len(stDecider.Settled.Dropped) != 1 ||
					stDecider.Settled.Dropped[0].Kind != "kept-account" || stDecider.Settled.Dropped[0].Name != "Old account" {
					t.Errorf("decider Settled = %+v, want Kept=1 and 1 kept-account drop (Old account)", stDecider.Settled)
				}

				reviewSettleAll(ctx, user, remover)
				assertReviewSame(t, user, remover)

				final := decider.data()
				hasAcc := false
				for _, a := range final.Accounts {
					if a.ID == "old" {
						hasAcc = true
					}
				}
				if !hasAcc {
					t.Errorf("account old was deleted despite concurrent payment")
				}
				hasTx := false
				for _, tx := range final.Transactions {
					if tx.ID == "late" {
						hasTx = true
					}
				}
				if !hasTx {
					t.Errorf("payment late was lost")
				}
				if keptRem, allRem, _ := remover.survived(final); keptRem != 0 || allRem != 1 {
					t.Errorf("remover Activity survived = %d/%d, want 0/1 (deletion must leave Activity)", keptRem, allRem)
				}
				if combineOn == 0 {
					stRem, err := remover.syncer.SyncStatus(ctx)
					remover.must("status remover", err)
					if len(stRem.ReplacedNames) != 1 || stRem.ReplacedNames[0].Kind != "kept-account" || stRem.ReplacedNames[0].Name != "Old account" {
						t.Errorf("remover ReplacedNames = %+v, want [{Kind:kept-account Name:Old account}]", stRem.ReplacedNames)
					}
				}
			})
		})
	}
}

// N9: When two devices independently join a saved list to the same value at slightly different
// timestamps, the matching sync.join audit entries must auto-merge keeping the earlier timestamp
// rather than triggering a conflict.
func TestSameSyncJoinOnTwoDevicesAutoMergesKeepingEarlierTime(t *testing.T) {
	r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "n9join", seedReviewHousehold(t, 30, 0), "c")
		a, b, c := devs[0], devs[1], devs[2]
		const key = "cashflux:billmatch:refused"

		a.setValue(ctx, kernel.Values, key, `["a"]`)
		b.setValue(ctx, kernel.Values, key, `["b"]`)
		time.Sleep(10 * time.Millisecond)
		c.setValue(ctx, kernel.Values, key, `["b"]`)

		var off atomic.Bool
		off.Store(true)
		b.caller.setHook(func(_ context.Context, m string) error {
			if off.Load() && m == backendrpc.MethodBlobSyncAppendChanges {
				return errors.New("offline")
			}
			return nil
		})
		a.sync(ctx)
		b.sync(ctx) // pulls A's ["a"], joins locally with earlier timestamp, cannot push yet
		var bJoinAt time.Time
		for _, e := range b.data().AuditEntries {
			if e.Command == "sync.join" {
				bJoinAt = e.At
			}
		}
		if bJoinAt.IsZero() {
			t.Fatal("expected B to create a sync.join entry")
		}

		c.sync(ctx) // pulls A's ["a"], joins with later timestamp and pushes
		off.Store(false)

		if st := b.sync(ctx); st != settings.SyncDone {
			cf, _ := b.syncer.Conflict(ctx)
			t.Fatalf("B state = %s (conflict=%+v), want SyncDone with no conflict", st, cf)
		}
		reviewSettleAll(ctx, a, b, c)
		assertReviewSame(t, a, b, c)

		joins := 0
		var finalJoinAt time.Time
		for _, e := range a.data().AuditEntries {
			if e.Command == "sync.join" {
				joins++
				finalJoinAt = e.At
			}
		}
		if joins != 1 {
			t.Fatalf("got %d sync.join entries, want 1", joins)
		}
		if !finalJoinAt.Equal(bJoinAt) {
			t.Errorf("kept sync.join time = %v, want earlier time %v", finalJoinAt, bJoinAt)
		}
	})
}

// N10: Combine preview must never warn about saved views, alerts, or bills that join without loss,
// and a receiving device must never be told "another choice dropped" when another device simply
// edited a record later and then published a snapshot.
func TestNoFalseWarningsForJoinedListsOrLaterEdits(t *testing.T) {
	t.Run("preview-does-not-warn-for-losslessly-joined-views-alerts-or-bills", func(t *testing.T) {
		t.Parallel()
		r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "n10a", seedReviewHousehold(t, 30, 0))
			a, b := devs[0], devs[1]

			// Both post distinct alerts, save distinct views, pay distinct bills, and collide on x00001.
			_, err := a.host.Notifications.Post(ctx, notifications.Note{ID: "al-a", Severity: notifications.Info, Title: copytext.Plain("A")})
			a.must("post A", err)
			_, err = b.host.Notifications.Post(ctx, notifications.Note{ID: "al-b", Severity: notifications.Info, Title: copytext.Plain("B")})
			b.must("post B", err)
			_, err = a.host.Transactions.SaveView(ctx, "va", "View A", transactions.View{Search: "a", Time: transactions.Time{Kind: transactions.ThisMonth}})
			a.must("view A", err)
			_, err = b.host.Transactions.SaveView(ctx, "vb", "View B", transactions.View{Search: "b", Time: transactions.Time{Kind: transactions.ThisMonth}})
			b.must("view B", err)
			_, err = a.host.Recurring.Pay(ctx, recurring.Payment{ID: "r0", Due: reviewDay(-1)})
			a.must("pay A", err)
			_, err = b.host.Recurring.Pay(ctx, recurring.Payment{ID: "r1", Due: reviewDay(-2)})
			b.must("pay B", err)
			a.editNote(ctx, "x00001", "A")
			b.editNote(ctx, "x00001", "B")

			a.sync(ctx)
			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B, got %s", st)
			}
			c, err := b.syncer.Conflict(ctx)
			b.must("conflict B", err)
			if len(c.CombineDrops) != 1 || c.CombineDrops[0].Name != "Shop 1" {
				t.Errorf("CombineDrops = %+v, want only Shop 1 (no false warnings for joined views/alerts/bills)", c.CombineDrops)
			}
		})
	})

	t.Run("receiving-device-not-warned-when-other-device-simply-edited-later", func(t *testing.T) {
		t.Parallel()
		r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "n10b", seedReviewHousehold(t, 30, 0), "c")
			a, b, c := devs[0], devs[1], devs[2]

			// A makes normal changes and syncs to B and C.
			a.editNote(ctx, "x00001", "v1")
			_, err := a.host.Recurring.SetKeep(ctx, money.New(10000, "USD"))
			a.must("keep A", err)
			reviewSettleAll(ctx, a, b, c)

			// B normally updates x00001 and keep (later edits, no loss to A), then resolves an
			// unrelated conflict with C on x00002 so the server receives a snapshot.
			b.editNote(ctx, "x00001", "v2")
			_, err = b.host.Recurring.SetKeep(ctx, money.New(20000, "USD"))
			b.must("keep B", err)
			c.editNote(ctx, "x00002", "C")
			b.editNote(ctx, "x00002", "B")
			c.sync(ctx)
			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B, got %s", st)
			}
			if err := b.combine(ctx); err != nil {
				t.Fatal(err)
			}

			// A now syncs and receives B's snapshot: nothing of A's was dropped!
			a.sync(ctx)
			stA, err := a.syncer.SyncStatus(ctx)
			a.must("status A", err)
			if stA.Replaced != 0 || len(stA.ReplacedNames) != 0 {
				t.Errorf("A falsely told Replaced=%d ReplacedNames=%+v when B only edited later", stA.Replaced, stA.ReplacedNames)
			}
		})
	})
}

// N12: When both devices execute the same budget move at different times and A also makes a later
// follow-up move to the same budget, Combine both must keep the earlier timestamp of the identical
// pair so A's later move stays chronologically last and remains undoable.
func TestUndoAfterIdenticalConcurrentMoveKeepsEarlierTime(t *testing.T) {
	r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "n12pair", seedReviewHousehold(t, 30, 0))
		a, b := devs[0], devs[1]

		a.cover(ctx, "bc6", "bc7", 1000)
		a.sync(ctx)
		a.cover(ctx, "bc0", "bc7", 221)
		laterMove := a.rec.list[len(a.rec.list)-1]

		// B makes the first move later than A's follow-up move.
		time.Sleep(20 * time.Millisecond)
		b.cover(ctx, "bc6", "bc7", 1000)
		a.editNote(ctx, "x00001", "A")
		b.editNote(ctx, "x00001", "B")

		for _, d := range []*reviewDevice{b, a} {
			if d.sync(ctx) == settings.SyncConflict {
				if err := d.combine(ctx); err != nil {
					t.Fatal(err)
				}
			}
		}
		reviewSettleAll(ctx, a, b)
		assertReviewSame(t, a, b)

		if sum := reviewBudgetSum(a.data()); sum != 400000 {
			t.Fatalf("budget sum before undo = %d, want 400000", sum)
		}
		if _, err := a.host.Kernel.Undo(ctx, laterMove); err != nil {
			t.Fatalf("Undo of A's later move failed (later copy of identical pair beat earlier): %v", err)
		}
		reviewSettleAll(ctx, a, b)
		assertReviewSame(t, a, b)
		if sum := reviewBudgetSum(a.data()); sum != 400000 {
			t.Fatalf("budget sum after undo = %d, want 400000", sum)
		}
	})
}

// Low 2: A conflict choice made when the push cannot reach the server must still show its
// Settled summary once the device reconnects and finishes syncing (including after reopening).
func TestOfflineConflictChoiceShowsSummaryOnceSettled(t *testing.T) {
	r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
		srv := newR2ServerWay(t, false)
		aDev := bootR2Device(t, ctx, srv, "offsum-a", r2BootOpts{setPasscode: true})
		if err := aDev.app.ImportJSON(seedReviewHousehold(t, 30, 0)); err != nil {
			t.Fatal(err)
		}
		aDev.signInAndStart(ctx, srv, "offsum", true, "")
		bDev := bootR2Device(t, ctx, srv, "offsum-b", r2BootOpts{setPasscode: true})
		bDev.signInAndStart(ctx, srv, "offsum", false, r2ServerWorkspaceID(t, ctx, aDev))
		a, b := wrapReviewDevice(t, aDev), wrapReviewDevice(t, bDev)
		reviewSettleAll(ctx, a, b)

		a.editNote(ctx, "x00001", "A")
		b.editNote(ctx, "x00001", "B")
		a.sync(ctx)
		if st := b.sync(ctx); st != settings.SyncConflict {
			t.Fatalf("expected conflict on B, got %s", st)
		}
		c, err := b.syncer.Conflict(ctx)
		b.must("conflict B", err)

		var off atomic.Bool
		off.Store(true)
		hook := func(_ context.Context, m string) error {
			if off.Load() && (m == backendrpc.MethodBlobSyncAppendChanges || m == backendrpc.MethodBlobSyncPutSnapshot) {
				return errors.New("offline")
			}
			return nil
		}
		b.caller.setHook(hook)
		// Choice applies locally and queues the merged snapshot, but pushing fails while offline.
		_ = b.syncer.Resolve(ctx, c.ID, settings.ResolveCombine)

		// Close and reopen B from disk, restore connection, and finish syncing.
		b.must("save B", b.keeper.Save(ctx))
		b.syncer.Close()
		bReopened := wrapReviewDevice(t, bootR2Device(t, ctx, srv, b.devID, r2BootOpts{disk: b.disk, ck: b.ck, jar: b.jar}))
		bReopened.caller.setHook(hook)
		off.Store(false)
		bReopened.must("unlock B", bReopened.syncer.Unlock(ctx, r2Passcode))
		bReopened.sync(ctx)

		stB, err := bReopened.syncer.SyncStatus(ctx)
		bReopened.must("status B", err)
		if stB.State != settings.SyncDone {
			t.Fatalf("B state = %s, want SyncDone", stB.State)
		}
		if stB.Settled == nil || len(stB.Settled.Dropped) != 1 || stB.Settled.Dropped[0].Name != "Shop 1" {
			t.Fatalf("B Settled after offline choice = %+v, want 1 dropped item naming Shop 1", stB.Settled)
		}
	})
}

// Regression for 400-seed findings (seeds 185/186/073/105/160): when one device runs a command
// and undoes it while another runs the same command live alongside another conflict, the undone
// entry must not be paired as identical to the live one (which would orphan the undo and leave a
// bill marked paid without its payment). When both devices run and undo the same command, the
// whole command+undo pair stays matched without false loss reports.
func TestPayVersusPayAndUndoBesideConflictKeepsBooksAndNamesExact(t *testing.T) {
	for _, tc := range []struct {
		name         string
		undoerBuilds bool
	}{
		{"payer-combines", false},
		{"undoer-combines", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
				srv := newR2ServerWay(t, false)
				user := "payundo-" + tc.name
				aDev := bootR2Device(t, ctx, srv, user+"-a", r2BootOpts{setPasscode: true})
				if err := aDev.app.ImportJSON(seedReviewHousehold(t, 30, 0)); err != nil {
					t.Fatal(err)
				}
				aDev.signInAndStart(ctx, srv, user, true, "")
				bDev := bootR2Device(t, ctx, srv, user+"-b", r2BootOpts{setPasscode: true})
				bDev.signInAndStart(ctx, srv, user, false, r2ServerWorkspaceID(t, ctx, aDev))
				payer, undoer := wrapReviewDevice(t, aDev), wrapReviewDevice(t, bDev)
				reviewSettleAll(ctx, payer, undoer)

				due := reviewDay(-1)
				_, err := payer.host.Recurring.Pay(ctx, recurring.Payment{ID: "r0", Due: due})
				payer.must("pay payer", err)
				payer.editNote(ctx, "x00001", "payer")

				_, err = undoer.host.Recurring.Pay(ctx, recurring.Payment{ID: "r0", Due: due})
				undoer.must("pay undoer", err)
				_, err = undoer.host.Kernel.Undo(ctx, undoer.rec.list[len(undoer.rec.list)-1])
				undoer.must("undo undoer", err)
				undoer.editNote(ctx, "x00001", "undoer")

				first, combiner := undoer, payer
				if tc.undoerBuilds {
					first, combiner = payer, undoer
				}
				first.sync(ctx)
				if st := combiner.sync(ctx); st != settings.SyncConflict {
					t.Fatalf("expected conflict on combiner, got %s", st)
				}
				c, err := combiner.syncer.Conflict(ctx)
				combiner.must("conflict", err)
				if err := combiner.combine(ctx); err != nil {
					t.Fatal(err)
				}
				stC, err := combiner.syncer.SyncStatus(ctx)
				combiner.must("status combiner", err)
				reviewSettleAll(ctx, payer, undoer)
				assertReviewSame(t, payer, undoer)

				ds := payer.data()
				payTxID := transfer.RowID(bills.BookingID("r0", due), "transaction")
				hasPay := slices.ContainsFunc(ds.Transactions, func(tx domain.Transaction) bool { return tx.ID == payTxID })
				var paid map[string]json.RawMessage
				_ = json.Unmarshal([]byte(ds.KV[bills.PaidKey]), &paid)
				_, hasMark := paid["recurring:r0|"+due.Format("2006-01-02")]
				if hasPay != hasMark {
					t.Fatalf("bill r0 due %s payment=%v disagrees with mark=%v (paid=%s)", due.Format("2006-01-02"), hasPay, hasMark, ds.KV[bills.PaidKey])
				}
				if stC.Settled == nil || len(c.CombineDrops) != len(stC.Settled.Dropped) {
					t.Fatalf("promised=%+v != settled=%+v", c.CombineDrops, stC.Settled)
				}
				// Payer's edit and undoer's undo (or payer's pay) are the exact 2 dropped changes.
				if len(c.CombineDrops) != 2 {
					t.Fatalf("expected 2 dropped changes (note + pay/undo), got %+v", c.CombineDrops)
				}
			})
		})
	}
}
